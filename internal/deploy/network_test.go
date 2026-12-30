package deploy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dermaga/internal/host"
	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

// fakePodman remembers which container is in which network, as Podman does.
type fakePodman struct {
	strict     map[string]bool
	containers map[string]map[string]containerNetwork
	next       int
	sockets    map[string]string // what ss shows inside a container
	stuck      map[string]bool   // ss -K does nothing there
	killed     []string          // "<container> <side> <ip>"
	restarted  []string
	left       []string                               // containers taken out of web, in order
	fail       func(name string, args []string) error // nil: the command works
	before     func(line string)                      // runs before every command
}

func (p *fakePodman) run(cmd string, args ...string) ([]byte, error) {
	line := cmd + " " + strings.Join(args, " ")
	if p.before != nil {
		p.before(line)
	}
	if p.fail != nil {
		if err := p.fail(cmd, args); err != nil {
			return nil, err
		}
	}
	last := args[len(args)-1]
	switch {
	case cmd == "systemctl" && strings.Contains(line, "is-active"):
		if _, ok := p.containers[strings.TrimSuffix(last, ".service")]; !ok {
			return []byte("inactive"), errors.New("exit status 3")
		}
		return []byte("active"), nil
	case cmd == "systemctl" && strings.Contains(line, " start ") && strings.HasSuffix(last, "-network.service"):
		p.strict[strings.TrimSuffix(last, "-network.service")] = true
	case cmd == "systemctl" && strings.Contains(line, " restart "):
		p.restarted = append(p.restarted, strings.TrimSuffix(last, ".service"))
	case strings.HasPrefix(line, "podman network inspect"):
		strict, ok := p.strict[last]
		if !ok {
			return nil, errors.New("no such network")
		}
		if strings.Contains(line, "Gateway") {
			return []byte("10.89.7.1\n"), nil
		}
		if strict {
			return []byte("strict\n"), nil
		}
		return []byte("<no value>\n"), nil
	case strings.HasPrefix(line, "podman network connect"):
		network, c := args[len(args)-2], last
		if _, in := p.containers[c][network]; in {
			return nil, errors.New("already connected")
		}
		n := containerNetwork{Aliases: []string{c, "0123456789ab"}}
		for i, a := range args {
			switch a {
			case "--alias":
				n.Aliases = append(n.Aliases, args[i+1])
			case "--ip":
				n.IPAddress = args[i+1]
			}
		}
		if n.IPAddress == "" {
			p.next++
			n.IPAddress = fmt.Sprintf("10.89.1.%d", p.next)
		}
		p.containers[c][network] = n
	case strings.HasPrefix(line, "podman network disconnect"):
		network := args[len(args)-2]
		delete(p.containers[last], network)
		if network == "web" {
			p.left = append(p.left, last)
		}
	case strings.HasPrefix(line, "podman inspect") && strings.Contains(line, "json .NetworkSettings.Networks"):
		var parts []string
		for n, c := range p.containers[last] {
			parts = append(parts, fmt.Sprintf(`%q:{"IPAddress":%q,"Aliases":["%s"]}`, n, c.IPAddress, strings.Join(c.Aliases, `","`)))
		}
		return []byte("{" + strings.Join(parts, ",") + "}"), nil
	case strings.HasPrefix(line, "podman inspect") && strings.Contains(line, "State.Pid"):
		var out strings.Builder
		for _, c := range args[slices.Index(args, "--format")+2:] {
			fmt.Fprintf(&out, "%s %s %s\n", c, c, p.containers[c]["web"].IPAddress) // its pid is its name
		}
		return []byte(out.String()), nil
	case strings.HasPrefix(line, "podman ps") && strings.Contains(line, "network=web"):
		var out []string
		for c, nets := range p.containers {
			if _, in := nets["web"]; in {
				out = append(out, c)
			}
		}
		return []byte(strings.Join(out, "\n")), nil
	case strings.HasPrefix(line, "podman ps") && strings.Contains(line, "{{.Pid}}"):
		var out strings.Builder
		for c := range p.containers {
			fmt.Fprintf(&out, "%s %s\n", c, c)
		}
		return []byte(out.String()), nil
	case strings.HasPrefix(line, "podman unshare nsenter"):
		c := args[3]
		if slices.Contains(args, "-K") {
			p.killed = append(p.killed, c+" "+args[len(args)-2]+" "+last)
			return nil, nil
		}
		if slices.Contains(args, "established") {
			if p.stuck[c] {
				return []byte("ESTAB 0 0 a b\n"), nil
			}
			return nil, nil
		}
		return []byte(p.sockets[c]), nil
	}
	return nil, nil
}

// server is one with v0.17's state: every project shares web, every unit is only in web.
type server struct {
	s   *store.Store
	fh  *host.FakeHost
	pod *fakePodman
	cfg Config
	key []byte
	web map[string]string // container -> its address in web at the start
}

func (sv *server) engine() *Engine {
	return NewEngine(sv.s, sv.fh, nil, nil, sv.cfg)
}

func (sv *server) project(t *testing.T, n string) store.Project {
	t.Helper()
	p, err := sv.s.GetProject(context.Background(), "prj_"+n)
	if err != nil {
		t.Fatal(err)
	}
	return *p
}

func (sv *server) addToWeb(container string, aliases ...string) {
	sv.pod.next++
	ip := fmt.Sprintf("10.89.0.%d", sv.pod.next)
	sv.pod.containers[container] = map[string]containerNetwork{"web": {IPAddress: ip, Aliases: append([]string{container}, aliases...)}}
	sv.web[container] = ip
}

// oldDB is the database of oldServer, made once: with -race the migrations take most of a test's time.
var oldDB = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "dermaga-old-server")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "test.db")
	s, err := store.Open(path)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(fillOldServer(s, make([]byte, 32)), s.Close()); err != nil { // Close writes everything to the one file
		return nil, err
	}
	return os.ReadFile(path)
})

func fillOldServer(s *store.Store, key []byte) error {
	ctx := context.Background()
	for _, p := range []string{"blog", "shop"} {
		if err := s.CreateProject(ctx, &store.Project{ID: "prj_" + p, Name: p}); err != nil {
			return err
		}
		env, _ := s.ProjectEnvironmentID(ctx, "prj_"+p)
		sealed, _ := SealEnvMap(key, databaseCredentialsColumn, map[string]string{"username": "u", "password": "p", "database": "app"})
		db := &store.Database{ID: "db_" + p, EnvironmentID: env, Name: p + "-db", Engine: store.EnginePostgres, Version: "18", MajorVersion: 18,
			ImageRef: "docker.io/library/postgres:18", ImageDigest: digestOf("a"), VolumeID: "vol_" + p, VolumeName: "db-" + p + "-db-data",
			MountPath: "/var/lib/postgresql", DesiredState: store.DatabaseRunning, WebName: true, CredentialsEncrypted: sealed, MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 256}
		if err := s.CreateDatabase(ctx, db); err != nil {
			return err
		}
		noEnv, _ := SealEnvMap(key, "env_encrypted", map[string]string{"MODE": "api"})
		for _, n := range []string{p + "-api", p + "-web"} {
			app := &store.App{ID: "app_" + n, EnvironmentID: env, Name: n, RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none", InternalOnly: n == p+"-api", WebName: true, EnvEncrypted: noEnv}
			if err := s.CreateApp(ctx, app); err != nil {
				return err
			}
			dep := &store.Deployment{ID: "dep_" + n, AppID: app.ID, ReleaseNumber: 1, Status: "active", Trigger: "manual", ImageRef: "localhost/x:r1", EnvVersionID: app.EnvVersionID, RuntimeConfig: RuntimeConfigOf(app).json()}
			if err := errors.Join(s.CreateDeployment(ctx, dep), s.SetActiveRelease(ctx, app.ID, dep.ID)); err != nil {
				return err
			}
		}
		if err := s.SetProjectNetwork(ctx, "prj_"+p, store.NetworkShared, nil); err != nil {
			return err
		}
	}
	return nil
}

// oldServer has two projects, each with a database, a private app and a public app.
func oldServer(t *testing.T) *server {
	t.Helper()
	data, err := oldDB()
	if err != nil {
		t.Fatal(err)
	}
	tmp, key, fh := t.TempDir(), make([]byte, 32), host.NewFakeHost()
	path := filepath.Join(tmp, "test.db")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	sv := &server{s: s, fh: fh, cfg: Config{QuadletDir: filepath.Join(tmp, "quadlet"), MasterKey: key}, key: key, web: map[string]string{}, pod: &fakePodman{
		strict: map[string]bool{}, containers: map[string]map[string]containerNetwork{}, sockets: map[string]string{}, stuck: map[string]bool{}}}
	fh.CommandMock = sv.pod.run
	sv.cfg.NetworkWatch = 20 * time.Millisecond
	for _, p := range []string{"blog", "shop"} {
		sv.addUnit(t, "app-"+p+"-api-r1", p+"-api")
		sv.addUnit(t, "app-"+p+"-web-r1", p+"-web")
		sv.addUnit(t, "db-"+p+"-db", p+"-db")
	}
	return sv
}

func (sv *server) unitPath(container string) string {
	return filepath.Join(sv.cfg.QuadletDir, container+".container")
}

func (sv *server) addUnit(t *testing.T, container, alias string) {
	t.Helper()
	unit := "# managed by dermaga\n[Container]\nContainerName=" + container + "\nNetwork=web\nNetworkAlias=" + alias + "\nRunInit=true\n"
	if err := sv.fh.WriteFileAtomic(sv.unitPath(container), []byte(unit), 0644); err != nil {
		t.Fatal(err)
	}
	sv.addToWeb(container, alias)
}

// networksIn lists where a unit file puts its container, as "network:alias,alias".
func networksIn(unit string) []string {
	var out []string
	for line := range strings.Lines(unit) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "Network="); ok {
			n, aliases, _ := strings.Cut(v, ":")
			out = append(out, strings.TrimSuffix(n, ".network")+":"+strings.ReplaceAll(aliases, "alias=", ""))
		} else if a, ok := strings.CutPrefix(strings.TrimSpace(line), "NetworkAlias="); ok {
			out[len(out)-1] += a
		}
	}
	slices.Sort(out)
	return out
}

func (sv *server) networksOf(container string) []string {
	var out []string
	for n, c := range sv.pod.containers[container] {
		aliases := slices.DeleteFunc(slices.Clone(c.Aliases), func(a string) bool { return a == container || containerIDAlias.MatchString(a) })
		out = append(out, n+":"+strings.Join(aliases, ","))
	}
	slices.Sort(out)
	return out
}

// checkNetworks compares a container and its unit file with want.
func (sv *server) checkNetworks(t *testing.T, container string, want ...string) {
	t.Helper()
	if got := sv.networksOf(container); !slices.Equal(got, want) {
		t.Errorf("%s runs in %v, want %v", container, got, want)
	}
	unit, _ := sv.fh.ReadFile(sv.unitPath(container))
	if got := networksIn(string(unit)); !slices.Equal(got, want) {
		t.Errorf("the unit of %s says %v, want %v", container, got, want)
	}
}

func (sv *server) checkMoved(t *testing.T, project string) {
	t.Helper()
	own := "dg-net-" + project + ":" + project
	sv.checkNetworks(t, "db-"+project+"-db", own+"-db")
	sv.checkNetworks(t, "app-"+project+"-api-r1", own+"-api")
	sv.checkNetworks(t, "app-"+project+"-web-r1", own+"-web", "web:")
	if ip := sv.pod.containers["app-"+project+"-web-r1"]["web"].IPAddress; ip != sv.web["app-"+project+"-web-r1"] {
		t.Errorf("Traefik lost its connections to %s: address %s, was %s", project, ip, sv.web["app-"+project+"-web-r1"])
	}
	if p := sv.project(t, project); p.Network != store.NetworkOwn || p.NetworkNote != "" {
		t.Errorf("project %s: %s %q", project, p.Network, p.NetworkNote)
	}
}

func (sv *server) checkShared(t *testing.T, project string) {
	t.Helper()
	for _, c := range [][2]string{{"db-" + project + "-db", project + "-db"}, {"app-" + project + "-api-r1", project + "-api"}, {"app-" + project + "-web-r1", project + "-web"}} {
		sv.checkNetworks(t, c[0], "dg-net-"+project+":"+c[1], "web:"+c[1])
	}
	if p := sv.project(t, project); p.Network != store.NetworkShared {
		t.Errorf("project %s: %s", project, p.Network)
	}
}

// An app from an old version is in web without a name. Joining leaves it there, or Traefik would lose it for a moment.
func TestUpgradeNetworksJoinTouchesNothing_NET1(t *testing.T) {
	sv := oldServer(t)
	c := sv.pod.containers["app-shop-web-r1"]["web"]
	c.Aliases = []string{"app-shop-web-r1"}
	sv.pod.containers["app-shop-web-r1"]["web"] = c
	ctx, cancel := context.WithCancel(context.Background())
	_ = sv.engine().upgradeNetworks(ctx, func(context.Context) bool { cancel(); return false })
	if len(sv.pod.left) != 0 {
		t.Fatalf("taken out of web while joining: %v", sv.pod.left)
	}
}

func settledNow(context.Context) bool { return true }

func TestUpgradeNetworks_NET1(t *testing.T) {
	sv := oldServer(t)
	if err := sv.engine().upgradeNetworks(context.Background(), settledNow); err != nil {
		t.Fatal(err)
	}
	sv.checkMoved(t, "blog")
	sv.checkMoved(t, "shop")
	// one project at a time, its database and private app before its public app
	want := []string{"db-blog-db", "app-blog-api-r1", "app-blog-web-r1", "db-shop-db", "app-shop-api-r1", "app-shop-web-r1"}
	if !slices.Equal(sv.pod.left, want) {
		t.Errorf("left web in the order %v, want %v", sv.pod.left, want)
	}
	if len(sv.pod.restarted) != 0 {
		t.Errorf("started again without a reason: %v", sv.pod.restarted)
	}
}

// Nothing leaves web while the version from before may still come back.
func TestUpgradeNetworksWaitsForTheUpdate_NET1(t *testing.T) {
	sv := oldServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	_ = sv.engine().upgradeNetworks(ctx, func(context.Context) bool { cancel(); return false })
	if len(sv.pod.left) != 0 {
		t.Fatalf("left web before the update had succeeded: %v", sv.pod.left)
	}
	sv.checkShared(t, "blog")
	sv.checkShared(t, "shop")
}

// A project that was cut off half out of web goes on at once: it does not wait and look for ten minutes again.
func TestUpgradeNetworksGoesOnFromLeaving_NET1(t *testing.T) {
	sv := oldServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	never := func(context.Context) bool { cancel(); return false }
	if err := sv.engine().upgradeNetworks(ctx, never); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := sv.s.SetProjectNetwork(context.Background(), sv.project(t, "shop").ID, store.NetworkLeaving, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	_ = sv.engine().upgradeNetworks(ctx, never)
	sv.checkMoved(t, "shop")
	sv.checkShared(t, "blog")
}

// The server loses its power at every command of the upgrade in turn. A part is then never without a
// network that the others of its project are in, and the next start of the daemon finishes the job.
func TestUpgradeNetworksCutOffAnywhere_NET1(t *testing.T) {
	total := 0
	sv := oldServer(t)
	sv.pod.before = func(string) { total++ }
	if err := sv.engine().upgradeNetworks(context.Background(), settledNow); err != nil {
		t.Fatal(err)
	}
	type cut struct{}
	for n := 1; n <= total; n++ {
		sv := oldServer(t)
		count, at := 0, ""
		sv.pod.before = func(line string) {
			if count++; count == n {
				at = line
				panic(cut{})
			}
		}
		func() {
			defer func() {
				if r := recover(); r != nil && r != (cut{}) {
					panic(r)
				}
			}()
			_ = sv.engine().upgradeNetworks(context.Background(), settledNow)
		}()
		sv.pod.before = nil

		// A restart of the server now: each container starts as its unit file says.
		for _, p := range []string{"blog", "shop"} {
			units := map[string][]string{}
			for _, c := range []string{"db-" + p + "-db", "app-" + p + "-api-r1", "app-" + p + "-web-r1"} {
				u, _ := sv.fh.ReadFile(sv.unitPath(c))
				units[c] = networksIn(string(u))
			}
			shares := func(network string) bool {
				for c, nets := range units {
					alias := map[string]string{"db-" + p + "-db": p + "-db", "app-" + p + "-api-r1": p + "-api", "app-" + p + "-web-r1": p + "-web"}[c]
					if !slices.Contains(nets, network+":"+alias) {
						return false
					}
				}
				return true
			}
			if !shares("web") && !shares("dg-net-"+p) {
				t.Errorf("cut at %d (%s): the parts of %s cannot find each other after a restart: %v", n, at, p, units)
			}
		}
		if err := sv.engine().upgradeNetworks(context.Background(), settledNow); err != nil {
			t.Fatalf("cut at %d (%s): %v", n, at, err)
		}
		for _, p := range []string{"blog", "shop"} {
			for _, c := range []string{"db-" + p + "-db", "app-" + p + "-api-r1"} {
				if got := sv.networksOf(c); len(got) != 1 || !strings.HasPrefix(got[0], "dg-net-"+p) {
					t.Errorf("cut at %d (%s): %s ends in %v", n, at, c, got)
				}
			}
			sv.checkNetworks(t, "app-"+p+"-web-r1", "dg-net-"+p+":"+p+"-web", "web:")
			if got := sv.project(t, p); got.Network != store.NetworkOwn {
				t.Errorf("cut at %d (%s): project %s is %s", n, at, p, got.Network)
			}
		}
		if t.Failed() {
			return
		}
	}
	t.Logf("cut off at each of %d commands", total)
}

// One project that fails goes back into web and says so; the other one goes on.
func TestUpgradeNetworksOneFails_NET1(t *testing.T) {
	sv := oldServer(t)
	failed := false
	sv.pod.fail = func(cmd string, args []string) error {
		if !failed && strings.Join(args, " ") == "network disconnect web app-blog-api-r1" {
			failed = true
			return errors.New("netavark: no")
		}
		return nil
	}
	if err := sv.engine().upgradeNetworks(context.Background(), settledNow); err != nil {
		t.Fatal(err)
	}
	sv.checkShared(t, "blog")
	sv.checkMoved(t, "shop")
	p := sv.project(t, "blog")
	if note := p.Note(); note == nil || !strings.Contains(note.Reason, "taking app-blog-api-r1 out of network web") {
		t.Errorf("note %+v", note)
	}
	// the panel's button tries again
	if err := sv.engine().upgradeNetworks(context.Background(), settledNow); err != nil {
		t.Fatal(err)
	}
	sv.checkMoved(t, "blog")
}

// A network that Podman already had without isolate=strict protects nothing, so the project does not move.
func TestUpgradeNetworksNeedsStrict_NET1(t *testing.T) {
	sv := oldServer(t)
	sv.pod.fail = func(cmd string, args []string) error {
		sv.pod.strict["dg-net-shop"] = false
		return nil
	}
	if err := sv.engine().upgradeNetworks(context.Background(), settledNow); err != nil {
		t.Fatal(err)
	}
	p := sv.project(t, "shop")
	if note := p.Note(); p.Network != store.NetworkShared || note == nil || !strings.Contains(note.Reason, "isolate=strict") {
		t.Errorf("%s %+v", p.Network, note)
	}
	sv.checkMoved(t, "blog")
}

// Both sides of a connection between projects stay, and the note names them.
func TestUpgradeNetworksKeepsLinkedProjects_NET1(t *testing.T) {
	for how, link := range map[string]func(t *testing.T, sv *server){
		"the variable API_URL": func(t *testing.T, sv *server) {
			setEnv(t, sv, "app_blog-web", map[string]string{"API_URL": "http://shop-api:80/v1"})
		},
		"its start command": func(t *testing.T, sv *server) {
			a, _ := sv.s.GetApp(context.Background(), "app_blog-web")
			cmd := "serve --backend=http://shop-api:80"
			a.Command = &cmd
			if err := sv.s.UpdateAppSettings(context.Background(), a); err != nil {
				t.Fatal(err)
			}
		},
		"an open connection to port 80": func(_ *testing.T, sv *server) {
			sv.pod.sockets["app-blog-web-r1"] = fmt.Sprintf("LISTEN 0 128 *:80 *:*\nESTAB 0 0 [::ffff:%s]:40122 [::ffff:%s]:80\n", sv.web["app-blog-web-r1"], sv.web["app-shop-api-r1"])
		},
	} {
		t.Run(how, func(t *testing.T) {
			sv := oldServer(t)
			link(t, sv)
			if err := sv.engine().upgradeNetworks(context.Background(), settledNow); err != nil {
				t.Fatal(err)
			}
			want := store.NetworkLink{From: "blog-web", FromProjectID: "prj_blog", FromProject: "blog", To: "shop-api", ToProjectID: "prj_shop", ToProject: "shop", How: how}
			for _, p := range []string{"blog", "shop"} {
				sv.checkShared(t, p)
				if note := sv.project(t, p).Note(); note == nil || len(note.Links) != 1 || note.Links[0] != want {
					t.Errorf("%s: %+v, want %+v", p, note, want)
				}
			}
			if len(sv.pod.left) != 0 {
				t.Errorf("a connection was cut: %v left web", sv.pod.left)
			}
		})
	}
}

// The other end of a connection sees the same link, not a second one the other way around.
func TestConnectionsAcrossDirection_NET1(t *testing.T) {
	sv := oldServer(t)
	web, api := sv.web["app-blog-web-r1"], sv.web["app-shop-api-r1"]
	sv.pod.sockets["app-shop-api-r1"] = fmt.Sprintf("LISTEN 0 128 0.0.0.0:80 0.0.0.0:*\nTIME-WAIT 0 0 %s:80 %s:40122\n", api, web)
	links, err := sv.engine().connectionsAcross(context.Background())
	if err != nil || len(links) != 1 || links[0].From != "blog-web" || links[0].To != "shop-api" {
		t.Fatalf("%+v, %v", links, err)
	}
	// connections inside a project, to itself and to the internet are nobody's business
	sv.pod.sockets["app-shop-api-r1"] = fmt.Sprintf("ESTAB 0 0 %s:4000 %s:5432\nESTAB 0 0 %s:4001 %s:80\nESTAB 0 0 %s:4002 93.184.215.14:443\n",
		api, sv.web["db-shop-db"], api, api, api)
	if links, _ := sv.engine().connectionsAcross(context.Background()); len(links) != 0 {
		t.Fatalf("%+v", links)
	}
}

// Without a look at the connections nothing may be cut.
func TestUpgradeNetworksCannotLook_NET1(t *testing.T) {
	sv := oldServer(t)
	sv.pod.fail = func(cmd string, args []string) error {
		if slices.Contains(args, "nsenter") {
			return errors.New("ss: not found")
		}
		return nil
	}
	if err := sv.engine().upgradeNetworks(context.Background(), settledNow); err != nil {
		t.Fatal(err)
	}
	sv.checkShared(t, "blog")
	if note := sv.project(t, "blog").Note(); note == nil || !strings.Contains(note.Reason, "could be read only 0 of ") {
		t.Fatalf("%+v", note)
	}
}

// Only the connections over the address that is gone are closed, and only a part that keeps one is started again.
func TestCloseOldConnections_NET1(t *testing.T) {
	sv := oldServer(t)
	sv.pod.stuck["app-blog-web-r1"] = true
	e := sv.engine()
	if err := e.attach(context.Background(), "db-blog-db", []quadlet.NetworkJoin{{Name: "dg-net-blog", Aliases: []string{"blog-db"}}}); err != nil {
		t.Fatal(err)
	}
	ip := sv.web["db-blog-db"]
	if len(sv.pod.killed) != len(sv.pod.containers) {
		t.Errorf("closed in %v, want every container once", sv.pod.killed)
	}
	for _, k := range sv.pod.killed {
		want := " dst " + ip
		if strings.HasPrefix(k, "db-blog-db ") {
			want = " src " + ip
		}
		if !strings.HasSuffix(k, want) {
			t.Errorf("closed %q, want only %q", k, want)
		}
	}
	if !slices.Equal(sv.pod.restarted, []string{"app-blog-web-r1"}) {
		t.Errorf("started again: %v", sv.pod.restarted)
	}
}

// dermaga update rollback: every part is back in web under the name v0.17 knows, with v0.17's unit file.
func TestBackToWeb_UPD4(t *testing.T) {
	sv := oldServer(t)
	ctx := context.Background()
	if err := sv.engine().upgradeNetworks(ctx, settledNow); err != nil {
		t.Fatal(err)
	}
	before := map[string]string{}
	for c := range sv.pod.containers {
		before[c] = "Network=web\nNetworkAlias=" + strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(c, "app-"), "db-"), "-r1") + "\n"
	}
	sv.pod.left = nil
	if err := sv.engine().BackToWeb(ctx); err != nil {
		t.Fatal(err)
	}
	for c, want := range before {
		unit, _ := sv.fh.ReadFile(sv.unitPath(c))
		if !strings.Contains(string(unit), want) || strings.Contains(string(unit), "dg-net") {
			t.Errorf("unit of %s:\n%s", c, unit)
		}
		if got := sv.networksOf(c); len(got) != 2 || got[1] != "web:"+strings.Split(want, "NetworkAlias=")[1][:len(strings.Split(want, "NetworkAlias=")[1])-1] {
			t.Errorf("%s runs in %v", c, got)
		}
	}

	// a refused rollback starts this version again, which goes on
	if err := sv.engine().upgradeNetworks(ctx, settledNow); err != nil {
		t.Fatal(err)
	}
	sv.checkMoved(t, "blog")

	sv.pod.fail = func(cmd string, args []string) error {
		if strings.HasPrefix(strings.Join(args, " "), "network connect") {
			return errors.New("no")
		}
		return nil
	}
	if err := sv.engine().BackToWeb(ctx); err == nil {
		t.Fatal("a part that could not go back must stop the rollback")
	}
}

func setEnv(t *testing.T, sv *server, appID string, env map[string]string) {
	t.Helper()
	sealed, err := SealEnvMap(sv.key, "env_encrypted", env)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sv.s.SaveAppEnvTx(context.Background(), appID, nil, func(_, bt string, refs []store.EnvReference) (string, string, []store.EnvReference, error) {
		return sealed, bt, refs, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestNamesHost_NET1(t *testing.T) {
	for _, c := range []struct {
		key, text string
		want      bool
	}{
		{"API_URL", "http://api", true},
		{"X", "http://api/v1", true},
		{"X", "https://user@api/v1", true},
		{"X", "postgres://u:p@api:5432/x", true},
		{"X", "api:8080", true},
		{"X", "host=api port=1", true},
		{"X", "a,api:9092,b", true},
		{"DB_HOST", "api", true},
		{"MODE", "api", false}, // an ordinary word
		{"X", "https://api.example.com", false},
		{"X", "https://my-api", false},
		{"X", "http://v2.api", false},
		{"X", "/api/v1", false},
		{"X", "api:latest", false},
		{"X", "http://apis", false},
	} {
		if got := namesHost(c.key, c.text, "api"); got != c.want {
			t.Errorf("%s=%s: %v, want %v", c.key, c.text, got, c.want)
		}
	}
}

func TestSocketAddr_NET1(t *testing.T) {
	for in, want := range map[string]string{
		"10.89.0.5:5432": "10.89.0.5:5432", "[::ffff:10.89.0.5]:5432": "10.89.0.5:5432",
		"*:80": "0.0.0.0:80", "0.0.0.0%eth0:80": "0.0.0.0:80", "0.0.0.0:*": "0.0.0.0:0",
	} {
		if got := socketAddr(in).String(); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if socketAddr("nonsense").IsValid() {
		t.Error("nonsense is an address")
	}
}

// A network that "podman network prune" took away from a stopped project is made again.
func TestEnsureProjectNetworkAgain_NET1(t *testing.T) {
	sv := oldServer(t)
	sv.pod.fail = func(_ string, args []string) error {
		if strings.Join(args, " ") == "network exists dg-net-shop" {
			return errors.New("exit status 1")
		}
		return nil
	}
	if err := sv.engine().ensureProjectNetwork(context.Background(), "prj_shop"); err != nil {
		t.Fatal(err)
	}
	if !ran(sv.fh, "systemctl", "--user", "restart", name.NetworkServiceName("dg-net-shop")) {
		t.Fatal("the network was not made again")
	}
}

// A slow server gets fewer looks into the watch than are needed, so it goes on until there are enough.
func TestWatchConnectionsOnASlowServer_NET1(t *testing.T) {
	sv := oldServer(t)
	sv.cfg.NetworkWatch = time.Nanosecond
	looks := 0
	sv.pod.before = func(line string) {
		if strings.HasPrefix(line, "podman ps --filter network=web") {
			looks++
		}
	}
	if _, err := sv.engine().watchConnections(context.Background()); err != nil || looks != 3 {
		t.Fatalf("%d looks, %v", looks, err)
	}

	// It does not go on for ever, and says how often it could not look and why.
	looks = 0
	sv.pod.fail = func(_ string, args []string) error {
		if slices.Contains(args, "nsenter") && looks > 2 {
			return errors.New("ss: not found")
		}
		return nil
	}
	_, err := sv.engine().watchConnections(context.Background())
	if err == nil || !strings.HasPrefix(err.Error(), "the open connections could be read only 2 of 10 times: reading the connections of ") || !strings.HasSuffix(err.Error(), ": ss: not found") {
		t.Fatalf("%v", err)
	}
}

// A project's own part answers to a short name, so it is no link to another project. A container name
// belongs to one part only, also when it is the start of another one (db-db and db-db-2).
func TestLinksAcrossOwnNameWins_NET1(t *testing.T) {
	sv, ctx := oldServer(t), context.Background()
	if err := sv.s.SetProjectNetwork(ctx, "prj_blog", store.NetworkOwn, nil); err != nil { // its names are free again
		t.Fatal(err)
	}
	env, _ := sv.s.ProjectEnvironmentID(ctx, "prj_shop")
	if err := sv.s.CreateApp(ctx, &store.App{ID: "app_own", Name: "blog-api", EnvironmentID: env, Port: 80, HealthType: "none", InternalOnly: true}); err != nil {
		t.Fatal(err)
	}
	own, _ := sv.s.GetApp(ctx, "app_own")
	if own.UnitName != "blog-api-2" {
		t.Fatalf("unit %s", own.UnitName)
	}
	for value, want := range map[string]int{
		"http://blog-api:80":            0,
		"http://app-blog-api-2-r1:80":   0,
		"http://app-blog-api-r1:80":     1,
		"postgres://u:p@db-blog-db/x":   1,
		"postgres://u:p@db-blog-db-2/x": 0,
		"http://blog-web:80":            1,
	} {
		setEnv(t, sv, "app_shop-web", map[string]string{"X_URL": value})
		links, err := sv.engine().linksAcross(ctx)
		if err != nil || len(links) != want {
			t.Errorf("%s: %d links, want %d: %+v, %v", value, len(links), want, links, err)
		}
	}
}

// While a project shares web, only a part from before v0.18 has a name there, also after a rename. A new part
// answers in its project's network, to its name and to the unit name that references hold.
func TestNamesInWeb_NET3(t *testing.T) {
	sv, ctx := oldServer(t), context.Background()
	env, _ := sv.s.ProjectEnvironmentID(ctx, "prj_shop")
	for _, id := range []string{"prj_blog", "prj_shop"} {
		e, _ := sv.s.ProjectEnvironmentID(ctx, id)
		if err := sv.s.CreateApp(ctx, &store.App{ID: "app_new_" + id, Name: "api", EnvironmentID: e, Port: 80, HealthType: "none", InternalOnly: true}); err != nil {
			t.Fatal(err)
		}
	}
	d, _ := sv.s.GetDatabase(ctx, "db_shop")
	d.ID, d.EnvironmentID, d.Name, d.UnitName, d.VolumeID, d.VolumeName, d.WebName = "db_new", env, "main", "main-2", "vol_new", "db-main-2-data", false
	if err := sv.s.CreateDatabase(ctx, d); err != nil {
		t.Fatal(err)
	}
	if err := sv.s.RenameApp(ctx, "app_shop-api", "search", ""); err != nil {
		t.Fatal(err)
	}
	show := func(joins []quadlet.NetworkJoin) string {
		var out []string
		for _, j := range joins {
			out = append(out, j.Name+":"+strings.Join(j.Aliases, ","))
		}
		return strings.Join(out, " ")
	}
	for id, want := range map[string]string{
		"app_new_prj_blog": "dg-net-blog:api web:",
		"app_new_prj_shop": "dg-net-shop:api,api-2 web:",
		"app_shop-api":     "dg-net-shop:search,shop-api web:shop-api",
	} {
		a, err := sv.s.GetApp(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got := show(AppNetworks(a)); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
		ref := store.EnvReference{AppID: "app_shop-web", TargetKind: store.RefTargetApp, TargetID: id, TargetName: a.Name, Field: "host"}
		if host, err := sv.engine().ResolveReference(ctx, ref); err != nil || a.ProjectID == "prj_shop" && !slices.Contains(AppNetworks(a)[0].Aliases, host) {
			t.Errorf("%s: a reference gives %q, %v", id, host, err)
		}
	}
	for id, want := range map[string]string{"db_new": "dg-net-shop:main web:", "db_shop": "dg-net-shop:shop-db web:shop-db"} {
		db, err := sv.s.GetDatabase(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got := show(DatabaseNetworks(db)); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
}
