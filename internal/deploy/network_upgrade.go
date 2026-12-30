package deploy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

// Before v0.18 every container of the server was in web. Each project moves to a network of its own like
// this, without a restart and without a build:
//
//  1. Every part joins its project's network and stays in web. From here on the parts of a project find
//     each other in both.
//  2. Links between projects are looked for: in the settings, and for networkWatch in the open connections.
//  3. A project without such links leaves web: first its databases and private apps, then its public apps
//     join web again without a name. One project at a time; one that fails goes back into web.
//
// The unit file is written before the container moves, so a restart in the middle gives the state that is
// on its way. Everything can run twice, and the next start of the daemon goes on where this one stopped.

const (
	networkWatch      = 10 * time.Minute
	networkWatchEvery = 15 * time.Second
	// A look can take long on a busy server. Fewer good ones than this prove nothing, so the watch goes on
	// after its time, up to a number of tries.
	networkWatchLooks = 3
	networkWatchTries = 10
	// LockNetwork is held by a part that moves between networks.
	LockNetwork = "network"
)

// networkUpgrade is the state of the one upgrade that can run at a time (Engine.mu guards it).
type networkUpgrade struct {
	running bool
	again   bool // asked for while it ran
}

// UpgradeNetworks moves every project that is not there yet to its own network, in the background.
// settled says whether the update that brought this version has succeeded: until then nothing leaves web,
// because the version from before may come back.
func (e *Engine) UpgradeNetworks(ctx context.Context, settled func(context.Context) bool) {
	e.mu.Lock()
	if e.netUpgrade.running {
		e.netUpgrade.again = true
		e.mu.Unlock()
		return
	}
	e.netUpgrade.running = true
	e.mu.Unlock()
	e.loops.Add(1)
	go func() {
		defer e.loops.Done()
		for {
			if err := e.upgradeNetworks(ctx, settled); err != nil && ctx.Err() == nil {
				fmt.Fprintf(e.stderr, "Warning: project networks: %v\n", err)
			}
			e.mu.Lock()
			if !e.netUpgrade.again || ctx.Err() != nil {
				e.netUpgrade = networkUpgrade{}
				e.mu.Unlock()
				return
			}
			e.netUpgrade.again = false
			e.mu.Unlock()
		}
	}()
}

// RetryNetworks looks again whether the projects that still share web can leave it (the panel's button).
func (e *Engine) RetryNetworks() {
	e.UpgradeNetworks(e.baseCtx, func(context.Context) bool { return true })
}

// NetworksMoving reports whether UpgradeNetworks is at work.
func (e *Engine) NetworksMoving() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.netUpgrade.running
}

func (e *Engine) upgradeNetworks(ctx context.Context, settled func(context.Context) bool) error {
	projects, err := e.store.ListProjects(ctx)
	if err != nil {
		return err
	}
	var todo []store.Project
	for _, p := range projects {
		switch {
		case p.Network == store.NetworkOwn:
		case p.Network == store.NetworkShared && p.AppCount+p.DatabaseCount == 0: // nothing to move
			if err := e.store.SetProjectNetwork(ctx, p.ID, store.NetworkOwn, nil); err != nil {
				return err
			}
		default:
			todo = append(todo, p)
		}
	}
	if len(todo) == 0 {
		return nil
	}

	var joined []store.Project
	for _, p := range todo {
		if p.Network == store.NetworkLeaving { // cut off in the middle: every part is in the project's network already
			if err := e.leaveWeb(ctx, p); err != nil && ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		if err := e.joinProject(ctx, p); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			e.keepShared(ctx, p, &store.NetworkNote{Reason: err.Error()})
			continue
		}
		joined = append(joined, p)
	}
	if len(joined) == 0 {
		return nil
	}

	for !settled(ctx) {
		if !e.sleep(ctx, 5*time.Second) {
			return ctx.Err()
		}
	}
	open, err := e.watchConnections(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, p := range joined {
		links, lerr := e.linksAcross(ctx)
		if lerr = cmp.Or(err, lerr); lerr != nil { // without a look at everything nothing is safe to cut
			e.keepShared(ctx, p, &store.NetworkNote{Reason: lerr.Error()})
			continue
		}
		note := &store.NetworkNote{Links: linksOf(p.ID, append(links, open...))}
		if len(note.Links) > 0 {
			e.keepShared(ctx, p, note)
			continue
		}
		if e.leaveWeb(ctx, p) != nil && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return nil
}

func (e *Engine) sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (e *Engine) keepShared(ctx context.Context, p store.Project, note *store.NetworkNote) {
	if err := e.store.SetProjectNetwork(context.WithoutCancel(ctx), p.ID, store.NetworkShared, note); err != nil {
		fmt.Fprintf(e.stderr, "Warning: project %s: %v\n", p.Name, err)
	}
}

// ---- the parts of a project ----

// projectParts lists the IDs of a project's databases, private apps and public apps, in that order: the
// public ones only change their names in web.
func (e *Engine) projectParts(ctx context.Context, projectID string) ([]string, error) {
	dbs, err := e.store.ListDatabasesByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	apps, err := e.store.ListAppsByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range dbs {
		out = append(out, d.ID)
	}
	for _, private := range []bool{true, false} {
		for _, a := range apps {
			if a.InternalOnly == private {
				out = append(out, a.ID)
			}
		}
	}
	return out, nil
}

// partOnHost is what the host has of a part; container is "" when it does not run.
type partOnHost struct {
	unitPath  string
	container string
	joins     []quadlet.NetworkJoin
	old       []string // the names it answers to on a dermaga from before v0.18
	joining   bool     // it stays in web as it is
}

// partNow reads a part again, under its lock: a deploy or a rename may have changed it.
func (e *Engine) partNow(ctx context.Context, id string) (*partOnHost, error) {
	var p partOnHost
	var service string
	app, err := e.store.GetApp(ctx, id)
	switch {
	case err == nil:
		if app.ActiveReleaseID == nil || app.Stopped() {
			return nil, nil // no unit on the host
		}
		live, err := e.store.GetDeployment(ctx, *app.ActiveReleaseID)
		if err != nil {
			return nil, err
		}
		p.unitPath = name.AppQuadletFilename(app.UnitName, live.ReleaseNumber)
		p.container, service = name.AppContainerName(app.UnitName, live.ReleaseNumber), name.AppServiceName(app.UnitName, live.ReleaseNumber)
		p.joins, p.old = AppNetworks(app), webNames(app.WebName, string(app.UnitName))
	case errors.Is(err, store.ErrNotFound):
		db, err := e.store.GetDatabase(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil // deleted meanwhile
		}
		if err != nil {
			return nil, err
		}
		p.unitPath = name.DatabaseQuadletFilename(db.UnitName)
		p.container, service = name.DatabaseContainerName(db.UnitName), name.DatabaseServiceName(db.UnitName)
		p.joins, p.old = DatabaseNetworks(db), webNames(db.WebName, string(db.UnitName))
	default:
		return nil, err
	}
	p.unitPath = filepath.Join(e.cfg.QuadletDir, p.unitPath)
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "is-active", service); err != nil {
		p.container = "" // its next start follows the unit file
	}
	return &p, nil
}

func (e *Engine) writeUnitNetworks(ctx context.Context, path string, change func(string) string) error {
	old, err := e.host.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // the reconciler or the next start writes it, from the same settings
	}
	if err != nil {
		return err
	}
	if next := change(string(old)); next != string(old) {
		if err := e.host.WriteFileAtomic(path, []byte(next), 0644); err != nil {
			return fmt.Errorf("writing %s: %w", filepath.Base(path), err)
		}
		return e.daemonReload(ctx)
	}
	return nil
}

// settlePart brings one part to the networks its project's state asks for: the unit file, then the
// running container.
func (e *Engine) settlePart(ctx context.Context, id string, joining bool) error {
	if err := e.lockAppWait(ctx, id, LockNetwork); err != nil {
		return err
	}
	defer e.unlockApp(id)
	ctx = context.WithoutCancel(ctx)
	p, err := e.partNow(ctx, id)
	if err != nil || p == nil {
		return err
	}
	p.joining = joining
	return e.settleOnHost(ctx, p)
}

func (e *Engine) settleLocked(ctx context.Context, id string) error {
	p, err := e.partNow(ctx, id)
	if err != nil || p == nil {
		return err
	}
	return e.settleOnHost(ctx, p)
}

// setNetworks does the same for the settings in app, which may not be saved yet. The caller holds its lock.
func (e *Engine) setNetworks(ctx context.Context, app *store.App) error {
	p, err := e.partNow(ctx, app.ID)
	if err != nil || p == nil {
		return err
	}
	p.joins = AppNetworks(app)
	return e.settleOnHost(ctx, p)
}

func (e *Engine) settleOnHost(ctx context.Context, p *partOnHost) error {
	if err := e.writeUnitNetworks(ctx, p.unitPath, func(u string) string { return quadlet.SetNetworks(u, p.joins) }); err != nil {
		return err
	}
	if p.container == "" {
		return nil
	}
	if p.joining {
		return e.join(ctx, p.container, slices.DeleteFunc(slices.Clone(p.joins), func(j quadlet.NetworkJoin) bool { return j.Name == name.BridgeNetworkName() }))
	}
	return e.attach(ctx, p.container, p.joins)
}

func (e *Engine) joinProject(ctx context.Context, p store.Project) error {
	if err := e.ensureProjectNetwork(ctx, p.ID); err != nil {
		return err
	}
	if ok, err := NetworkIsStrict(ctx, e.host, name.ProjectNetworkName(p.ID)); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("its network %s is not closed to other projects (isolate=strict is missing)", name.ProjectNetworkName(p.ID))
	}
	return e.settleProject(ctx, p.ID, true)
}

// settleProject brings all parts to their networks. joining leaves each one in web exactly as it is: an app
// from an old version can be there without a name, and giving it one would take it away from Traefik for a moment.
func (e *Engine) settleProject(ctx context.Context, projectID string, joining bool) error {
	parts, err := e.projectParts(ctx, projectID)
	if err != nil {
		return err
	}
	for _, id := range parts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := e.settlePart(ctx, id, joining); err != nil {
			return err
		}
	}
	return nil
}

// leaveWeb takes a project out of web. When a part cannot leave, all of them go back and the panel says so.
func (e *Engine) leaveWeb(ctx context.Context, p store.Project) error {
	if err := e.store.SetProjectNetwork(ctx, p.ID, store.NetworkLeaving, nil); err != nil {
		return err
	}
	err := e.settleProject(ctx, p.ID, false)
	if err == nil {
		err = e.store.SetProjectNetwork(ctx, p.ID, store.NetworkOwn, nil)
	}
	if err == nil {
		_ = e.store.RecordAudit(ctx, "daemon", "system", "project_network",
			fmt.Sprintf("Gave project %s its own network.", p.Name), nil, map[string]any{"project_id": p.ID, "name": p.Name})
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err() // the daemon stops: the next start goes on from "leaving"
	}
	note := &store.NetworkNote{Reason: err.Error()}
	e.keepShared(ctx, p, note)
	if backErr := e.settleProject(ctx, p.ID, false); backErr != nil {
		note.Reason += "; going back also failed: " + backErr.Error()
		e.keepShared(ctx, p, note)
	}
	return err
}

// BackToWeb puts every part of every project back in web, the way dermaga before v0.18 has them: its
// units are only in web, under one name each. The containers keep their project's network too, so no
// connection is cut. It runs while the daemon is stopped (dermaga update rollback).
func (e *Engine) BackToWeb(ctx context.Context) error {
	projects, err := e.store.ListProjects(ctx)
	if err != nil {
		return err
	}
	for _, p := range projects {
		if err := e.store.SetProjectNetwork(ctx, p.ID, store.NetworkShared, nil); err != nil {
			return err
		}
		parts, err := e.projectParts(ctx, p.ID)
		if err != nil {
			return err
		}
		for _, id := range parts {
			now, err := e.partNow(ctx, id)
			if err != nil {
				return err
			}
			if now == nil {
				continue
			}
			if now.container != "" {
				joins := slices.Clone(now.joins)
				for i := range joins {
					if joins[i].Name == name.BridgeNetworkName() {
						joins[i].Aliases = now.old
					}
				}
				if err := e.attach(ctx, now.container, joins); err != nil {
					return err
				}
			}
			if err := e.writeUnitNetworks(ctx, now.unitPath, func(u string) string { return quadlet.SetOldNetwork(u, now.old) }); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- links between projects ----

type partName struct {
	name, projectID, project string
}

func (p partName) link(to partName, how string) store.NetworkLink {
	return store.NetworkLink{From: p.name, FromProjectID: p.projectID, FromProject: p.project,
		To: to.name, ToProjectID: to.projectID, ToProject: to.project, How: how}
}

// linksOf keeps the links that touch a project, on either side, each pair of parts once.
func linksOf(projectID string, links []store.NetworkLink) []store.NetworkLink {
	var out []store.NetworkLink
	for _, l := range links {
		if (l.FromProjectID == projectID || l.ToProjectID == projectID) && !slices.ContainsFunc(out, func(o store.NetworkLink) bool {
			return o.From == l.From && o.FromProjectID == l.FromProjectID && o.To == l.To && o.ToProjectID == l.ToProjectID
		}) {
			out = append(out, l)
		}
	}
	return out
}

// linksAcross finds what the settings say: linked databases, variable references, and the names of other
// projects' parts in variables and commands.
func (e *Engine) linksAcross(ctx context.Context) ([]store.NetworkLink, error) {
	apps, err := e.store.ListApps(ctx)
	if err != nil {
		return nil, err
	}
	dbs, err := e.store.ListDatabases(ctx)
	if err != nil {
		return nil, err
	}
	parts := map[string]partName{}
	type host struct {
		partName
		names  []string // short names in web, which are also ordinary words
		unique string   // container name, which is nothing else
	}
	var hosts []host
	own := map[[2]string]bool{} // project and name: a short name means the part of the own project
	for _, a := range apps {
		parts[a.ID] = partName{a.Name, a.ProjectID, a.ProjectName}
		hosts = append(hosts, host{parts[a.ID], webNames(a.WebName, string(a.UnitName)), name.AppPrefix + string(a.UnitName) + "-r"})
		own[[2]string{a.ProjectID, a.Name}], own[[2]string{a.ProjectID, string(a.UnitName)}] = true, true
	}
	for _, d := range dbs {
		parts[d.ID] = partName{d.Name, d.ProjectID, d.ProjectName}
		hosts = append(hosts, host{parts[d.ID], webNames(d.WebName, string(d.UnitName)), name.DatabaseContainerName(d.UnitName)})
		own[[2]string{d.ProjectID, d.Name}] = true
	}
	var out []store.NetworkLink
	for i := range apps {
		app := &apps[i]
		me := parts[app.ID]
		linked, err := e.store.ListDatabasesByApp(ctx, app.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range linked {
			if d.ProjectID != app.ProjectID {
				out = append(out, me.link(parts[d.ID], "the connected database"))
			}
		}
		refs, err := e.store.ListEnvReferences(ctx, app.ID)
		if err != nil {
			return nil, err
		}
		for _, r := range refs {
			if to, ok := parts[r.TargetID]; ok && to.projectID != app.ProjectID {
				out = append(out, me.link(to, "the variable "+r.VarName))
			}
		}
		texts, err := e.textsOf(ctx, app)
		if err != nil {
			return nil, err
		}
		for _, t := range texts {
			for _, h := range hosts {
				if h.projectID != app.ProjectID && (namesContainer(t.value, h.unique) || slices.ContainsFunc(h.names, func(n string) bool {
					return !own[[2]string{app.ProjectID, n}] && namesHost(t.key, t.value, n)
				})) {
					out = append(out, me.link(h.partName, t.what))
				}
			}
		}
	}
	return out, nil
}

type appText struct{ key, value, what string }

// textsOf lists everything an app was given that can hold an address: what its live release runs with,
// what the next one gets, and its commands.
func (e *Engine) textsOf(ctx context.Context, app *store.App) ([]appText, error) {
	var out []appText
	add := func(env map[string]string) {
		for k, v := range env {
			out = append(out, appText{k, v, "the variable " + k})
		}
	}
	if app.ActiveReleaseID != nil {
		live, err := e.store.GetDeployment(ctx, *app.ActiveReleaseID)
		if err != nil {
			return nil, err
		}
		env, err := e.releaseEnv(ctx, live)
		if err != nil {
			return nil, fmt.Errorf("reading the variables of %s: %w", app.Name, err)
		}
		add(env)
	}
	if env, _, err := e.EffectiveEnv(ctx, app); err == nil { // it fails on a reference to a deleted part, which is no link
		add(env)
	}
	for what, c := range map[string]*string{"its start command": app.Command, "its command before going live": app.ReleaseCommand, "its health check": app.HealthCmd} {
		if c != nil {
			out = append(out, appText{"", *c, what})
		}
	}
	jobs, err := e.store.ListJobs(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		out = append(out, appText{"", j.Command, "its schedule " + j.Name})
	}
	slices.SortFunc(out, func(a, b appText) int { return strings.Compare(a.what, b.what) })
	return out, nil
}

var hostKey = regexp.MustCompile(`(?i)(HOST|ADDR|SERVER|URL|URI|ENDPOINT|UPSTREAM|BACKEND)`)

// namesHost says whether a text uses n as the name of a host: "http://n", "user@n", "n:5432", "host=n", or
// only n in a variable that is about an address. A name such as "api" is an ordinary word elsewhere.
func namesHost(key, text, n string) bool {
	if text == n {
		return hostKey.MatchString(key)
	}
	for from := 0; ; {
		i := strings.Index(text[from:], n)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(n)
		from = start + 1
		before, after := text[:start], text[end:]
		if end < len(text) && (isHostChar(text[end]) || text[end] == '.') || start > 0 && (isHostChar(text[start-1]) || text[start-1] == '.') {
			continue
		}
		port := len(after) > 1 && after[0] == ':' && after[1] >= '0' && after[1] <= '9'
		if port || strings.HasSuffix(before, "://") || strings.HasSuffix(before, "@") || strings.HasSuffix(strings.ToLower(before), "host=") {
			return true
		}
	}
}

// namesContainer says whether a text has the container name n in it, and not only as a piece of a longer
// one: "db-db" is not "db-db-2". The name of an app's container ends with a release number, "app-web-r12".
func namesContainer(text, n string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], n)
		if i < 0 {
			return false
		}
		start, after := from+i, text[from+i+len(n):]
		from = start + 1
		if strings.HasSuffix(n, "-r") {
			after = strings.TrimLeft(after, "0123456789")
		}
		if (start == 0 || !isHostChar(text[start-1])) && (after == "" || !isHostChar(after[0])) {
			return true
		}
	}
}

func isHostChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
}

// watchConnections looks at the open connections in web during networkWatch, for addresses that are not
// in any setting, such as one inside an image. A closed connection stays visible for a minute, so only
// one that is made less often than that watch can be missed; the release notes say so.
func (e *Engine) watchConnections(ctx context.Context) ([]store.NetworkLink, error) {
	watch, every := e.cfg.NetworkWatch, networkWatchEvery
	if watch <= 0 {
		watch = networkWatch
	}
	every = min(every, watch/4)
	var found []store.NetworkLink
	looks := 0
	var lastErr error
	for tries, end := 1, time.Now().Add(watch); ; tries++ {
		links, err := e.connectionsAcross(ctx)
		if err == nil {
			looks++
			for _, l := range links {
				if !slices.Contains(found, l) {
					found = append(found, l)
				}
			}
		} else {
			lastErr = err
		}
		if !time.Now().Before(end) {
			if looks >= networkWatchLooks {
				return found, nil
			}
			if tries >= networkWatchTries { // so there was an error
				return nil, fmt.Errorf("the open connections could be read only %d of %d times: %w", looks, tries, lastErr)
			}
		}
		if !e.sleep(ctx, every) {
			return nil, ctx.Err()
		}
	}
}

var appContainerRe = regexp.MustCompile(`^(app-.+)-r\d+(-release)?$`)

// connectionsAcross lists the connections in web between two containers of different projects now.
func (e *Engine) connectionsAcross(ctx context.Context) ([]store.NetworkLink, error) {
	apps, err := e.store.ListApps(ctx)
	if err != nil {
		return nil, err
	}
	dbs, err := e.store.ListDatabases(ctx)
	if err != nil {
		return nil, err
	}
	owners := map[string]partName{}
	for _, a := range apps {
		owners[name.AppPrefix+string(a.UnitName)] = partName{a.Name, a.ProjectID, a.ProjectName}
	}
	for _, d := range dbs {
		owners[name.DatabaseContainerName(d.UnitName)] = partName{d.Name, d.ProjectID, d.ProjectName}
	}
	ownerOf := func(container string) partName {
		if m := appContainerRe.FindStringSubmatch(container); m != nil {
			container = m[1]
		}
		if o, ok := owners[container]; ok {
			return o
		}
		return partName{name: container} // not dermaga's
	}

	out, err := e.host.RunCommand(ctx, "podman", "ps", "--filter", "network="+name.BridgeNetworkName(), "--format", "{{.Names}}")
	if err != nil {
		return nil, fmt.Errorf("listing the containers in web: %w", err)
	}
	containers := strings.Fields(string(out))
	containers = slices.DeleteFunc(containers, func(c string) bool {
		return name.AliasConflict(c) != "" && !strings.HasPrefix(c, name.AppPrefix) && !strings.HasPrefix(c, name.DatabasePrefix)
	})
	if len(containers) == 0 {
		return nil, nil
	}
	out, err = e.host.RunCommand(ctx, "podman", append([]string{"inspect", "--type", "container",
		"--format", `{{.Name}} {{.State.Pid}} {{(index .NetworkSettings.Networks "` + name.BridgeNetworkName() + `").IPAddress}}`}, containers...)...)
	if err != nil { // one stopped between the two commands: the next look has it right
		return nil, fmt.Errorf("reading the containers in web: %w", err)
	}
	byIP := map[string]string{}
	var list []runningContainer
	for line := range strings.Lines(string(out)) {
		if f := strings.Fields(line); len(f) == 3 && f[1] != "0" {
			list = append(list, runningContainer{f[0], f[1], f[2]})
			byIP[f[2]] = f[0]
		}
	}
	var links []store.NetworkLink
	for _, c := range list {
		text, err := e.ss(ctx, c.pid, "-H", "-t", "-a", "-n")
		if err != nil {
			return nil, fmt.Errorf("reading the connections of %s: %w", c.name, err)
		}
		listening := map[uint16]bool{}
		type conn struct{ local, peer netip.AddrPort }
		var conns []conn
		for line := range strings.Lines(text) {
			f := strings.Fields(line)
			if len(f) < 5 {
				continue
			}
			local := socketAddr(f[3])
			if f[0] == "LISTEN" {
				listening[local.Port()] = true
			} else {
				conns = append(conns, conn{local, socketAddr(f[4])})
			}
		}
		me := ownerOf(c.name)
		for _, k := range conns {
			other, ok := byIP[k.peer.Addr().String()]
			if !ok || other == c.name {
				continue
			}
			to := ownerOf(other)
			if to.projectID == me.projectID {
				continue
			}
			if listening[k.local.Port()] {
				links = append(links, to.link(me, fmt.Sprintf("an open connection to port %d", k.local.Port())))
			} else {
				links = append(links, me.link(to, fmt.Sprintf("an open connection to port %d", k.peer.Port())))
			}
		}
	}
	return links, nil
}

// socketAddr reads an address of ss: "10.89.0.5:5432", "[::ffff:10.89.0.5]:5432", "*:80", "0.0.0.0%eth0:80".
func socketAddr(s string) netip.AddrPort {
	i := strings.LastIndexByte(s, ':')
	if i < 0 {
		return netip.AddrPort{}
	}
	host, _, _ := strings.Cut(strings.Trim(s[:i], "[]"), "%")
	if host == "*" {
		host = "0.0.0.0"
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.AddrPort{}
	}
	port, _ := strconv.ParseUint(s[i+1:], 10, 16) // "*" is 0
	return netip.AddrPortFrom(addr.Unmap(), uint16(port))
}
