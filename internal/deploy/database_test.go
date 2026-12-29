package deploy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dermaga/internal/host"
	"dermaga/internal/store"
)

// fakeDBHost answers the podman and systemctl calls of database work; fail makes a command fail.
type fakeDBHost struct {
	mu      sync.Mutex
	volumes map[string]bool
	fail    func(cmd string) bool
}

func (f *fakeDBHost) set(fail func(string) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = fail
}

func (f *fakeDBHost) run(cmd string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	line := cmd + " " + strings.Join(args, " ")
	switch {
	case f.fail != nil && f.fail(line):
		return []byte("refused"), errors.New("exit status 1")
	case strings.HasPrefix(line, "podman volume exists ") && !f.volumes[args[2]],
		strings.HasPrefix(line, "systemctl --user is-failed"):
		return nil, errors.New("exit status 1")
	case cmd == "df":
		return []byte("1000000000 100000000 900000000 10%\n"), nil
	case strings.HasPrefix(line, "podman image inspect"):
		_, digest, _ := strings.Cut(args[2], "@")
		return []byte(digest + "\n"), nil
	}
	return []byte("ok"), nil
}

func setupDatabaseEngine(t *testing.T) (*store.Store, *host.FakeHost, *Engine, *fakeDBHost) {
	t.Helper()
	s, fh, e, _ := setupTestEngine(t)
	e.cfg.DatabaseReadyTimeout = 50 * time.Millisecond
	e.cfg.PullBackoffs = []time.Duration{time.Millisecond}
	f := &fakeDBHost{volumes: map[string]bool{}}
	fh.CommandMock = f.run
	return s, fh, e, f
}

func digestOf(c string) string { return "sha256:" + strings.Repeat(c, 64) }

func newDatabase(dbName string) NewDatabase {
	return NewDatabase{
		EnvironmentID: store.DefaultEnvironmentID, ProjectID: store.DefaultProjectID, Name: dbName, DBName: "app", Username: "dermaga",
		Image: PostgresImage{ImageRef: "docker.io/library/postgres:18", Digest: digestOf("a"), MajorVersion: 18, MountPath: "/var/lib/postgresql"},
	}
}

func createDatabase(t *testing.T, s *store.Store, e *Engine, dbName string) *store.Database {
	t.Helper()
	db, err := e.CreateDatabase(context.Background(), newDatabase(dbName))
	if err != nil {
		t.Fatal(err)
	}
	return waitDatabaseIdle(t, s, e, db.ID)
}

// waitDatabaseIdle waits for background work; it returns nil when the row is gone.
func waitDatabaseIdle(t *testing.T, s *store.Store, e *Engine, id string) *store.Database {
	t.Helper()
	for range 600 {
		if e.DatabaseOperation(id) == "" {
			db, err := s.GetDatabase(context.Background(), id)
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			if err != nil {
				t.Fatal(err)
			}
			return db
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("database work did not finish")
	return nil
}

func commandLines(fh *host.FakeHost) []string {
	var out []string
	for _, c := range fh.Calls() {
		out = append(out, c.Name+" "+strings.Join(c.Args, " "))
	}
	return out
}

func ranPart(fh *host.FakeHost, part string) bool {
	return slices.ContainsFunc(commandLines(fh), func(l string) bool { return strings.Contains(l, part) })
}

func TestDatabaseCreate_DB3_DB4(t *testing.T) {
	s, fh, e, f := setupDatabaseEngine(t)
	db := createDatabase(t, s, e, "main")
	if db.DesiredState != store.DatabaseRunning || db.LastError != "" {
		t.Fatalf("state %s, error %q", db.DesiredState, db.LastError)
	}
	cred, err := OpenDatabaseCredentials(e.cfg.MasterKey, db)
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(cred.Password) {
		t.Fatalf("the password is not 32 random bytes in hex (err %v)", err)
	}

	secretEnv := 0
	for _, c := range fh.Calls() {
		if strings.Contains(c.Name+strings.Join(c.Args, " "), cred.Password) {
			t.Fatalf("password in the arguments of %s %s", c.Name, c.Args[0])
		}
		if slices.Contains(c.Env, "DERMAGA_DB_PASSWORD="+cred.Password) {
			secretEnv++
			if !slices.Contains(c.Args, "secret") || !slices.Contains(c.Args, "dg-db-main-password") {
				t.Errorf("password in the environment of %v", c.Args)
			}
		}
	}
	if secretEnv != 1 {
		t.Errorf("password handed over %d times, want once", secretEnv)
	}
	for path, data := range fh.Files {
		if bytes.Contains(data, []byte(cred.Password)) {
			t.Errorf("password in %s", path)
		}
	}
	if !ranPart(fh, "pg_isready -h 127.0.0.1") {
		t.Error("readiness must be checked over TCP")
	}

	if _, err := e.CreateDatabase(context.Background(), newDatabase("main")); !errors.Is(err, store.ErrNameTaken) {
		t.Errorf("second database with the name: %v", err)
	}
	f.volumes["dg-vol-db-old-data"] = true
	if _, err := e.CreateDatabase(context.Background(), newDatabase("old")); !errors.Is(err, store.ErrVolumeExists) {
		t.Errorf("leftover Podman volume: %v", err)
	}
}

func TestDatabaseURLRoundTrip_DB3(t *testing.T) {
	for range 50 {
		want := DatabaseCredentials{Username: "dermaga", Password: randomHex(32), Database: "app"}
		raw := want.URL("main")
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal("the URL does not parse")
		}
		pass, _ := u.User.Password()
		got := DatabaseCredentials{Username: u.User.Username(), Password: pass, Database: strings.TrimPrefix(u.Path, "/")}
		if got != want || u.Scheme != "postgresql" || u.Host != "db-main:5432" || strings.Contains(raw, "%") {
			t.Fatal("the URL does not round-trip without escaping")
		}
	}
}

func TestDatabaseFirstStartFails_DB2(t *testing.T) {
	s, fh, e, f := setupDatabaseEngine(t)
	f.set(func(c string) bool { return strings.Contains(c, "pg_isready") })
	db := createDatabase(t, s, e, "main")
	if db.DesiredState != store.DatabaseStopped || !strings.Contains(db.LastError, "did not answer") {
		t.Fatalf("state %s, error %q", db.DesiredState, db.LastError)
	}
	unit, _ := fh.ReadFile(filepath.Join(e.cfg.QuadletDir, "db-main.container"))
	if len(unit) == 0 || strings.Contains(string(unit), "[Install]") {
		t.Fatalf("a database that never worked must not start at boot:\n%s", unit)
	}
	f.set(nil)
	if err := e.StartDatabase(context.Background(), db.ID); err != nil {
		t.Fatal(err)
	}
	if db = waitDatabaseIdle(t, s, e, db.ID); db.DesiredState != store.DatabaseRunning || db.LastError != "" {
		t.Fatalf("after Start: state %s, error %q", db.DesiredState, db.LastError)
	}
}

func TestDatabaseStopStart_DB9(t *testing.T) {
	s, fh, e, f := setupDatabaseEngine(t)
	ctx := context.Background()
	db := createDatabase(t, s, e, "main")

	release := make(chan struct{})
	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) { return f.run(cmd, args...) }
	started := make(chan struct{})
	fh.OutputMock = func(ctx context.Context, w io.Writer, _ string, _ ...string) error {
		close(started)
		<-release
		_, err := w.Write([]byte("PGDMP"))
		return err
	}
	done := make(chan error, 1)
	go func() { done <- e.DumpDatabase(ctx, db.ID, io.Discard) }()
	<-started
	for name, op := range map[string]func() error{
		"second dump": func() error { return e.DumpDatabase(ctx, db.ID, io.Discard) },
		"stop":        func() error { return e.StopDatabase(ctx, db.ID) },
		"delete":      func() error { return e.DeleteDatabase(ctx, db.ID, true) },
	} {
		if err := op(); !errors.Is(err, ErrAppBusy) || !strings.Contains(err.Error(), "being dumped") {
			t.Errorf("%s during a dump: %v", name, err)
		}
	}
	if !strings.Contains(e.Busy(), "being dumped") {
		t.Errorf("an update during a dump must wait: %q", e.Busy())
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if err := e.StopDatabase(ctx, db.ID); err != nil {
		t.Fatal(err)
	}
	db = waitDatabaseIdle(t, s, e, db.ID)
	unit, _ := fh.ReadFile(filepath.Join(e.cfg.QuadletDir, "db-main.container"))
	if db.DesiredState != store.DatabaseStopped || strings.Contains(string(unit), "[Install]") || !ranPart(fh, "systemctl --user stop db-main.service") {
		t.Fatalf("not stopped for good: %s", db.DesiredState)
	}
	if err := e.DumpDatabase(ctx, db.ID, io.Discard); !errors.Is(err, ErrDatabaseNotRunning) {
		t.Errorf("dump of a stopped database: %v", err)
	}
	if inUse, err := e.isImageInUse(ctx, "", 0, db.ImageRef+"@"+db.ImageDigest); inUse != true || err != nil {
		t.Errorf("the image of a stopped database could be removed (%v)", err)
	}

	// changed limits and variables arrive with the next start
	sealed, err := SealDatabaseEnv(e.cfg.MasterKey, map[string]string{"TZ": "Asia/Jakarta"})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.SetDatabaseEnv(ctx, db.ID, sealed)
	db.MemoryLimit, db.CPULimit, db.PidsLimit = "1g", "2.0", 300
	_ = s.SetDatabaseSettings(ctx, db)
	if err := e.RestartDatabase(ctx, db.ID); err != nil {
		t.Fatal(err)
	}
	waitDatabaseIdle(t, s, e, db.ID)
	unit, _ = fh.ReadFile(filepath.Join(e.cfg.QuadletDir, "db-main.container"))
	envPath := filepath.Join(e.cfg.EnvDir, "databases", "main.env")
	env, _ := fh.ReadFile(envPath)
	if !strings.Contains(string(unit), "--memory=1g --cpus=2.0") || !strings.Contains(string(unit), "EnvironmentFile="+envPath) ||
		string(env) != "TZ=Asia/Jakarta\n" || fh.FileModes[envPath] != 0600 {
		t.Fatalf("limits or variables missing after the restart:\n%s\n%s", unit, env)
	}
}

func TestDatabaseEnvRefusesSetupNames_DB5(t *testing.T) {
	for _, k := range []string{"POSTGRES_PASSWORD", "PGDATA", "pgdata", "BAD-NAME"} {
		if _, err := SealDatabaseEnv(make([]byte, 32), map[string]string{k: "x"}); err == nil {
			t.Errorf("%s accepted", k)
		}
	}
}

func TestDatabaseImageRefresh_DB8(t *testing.T) {
	s, fh, e, f := setupDatabaseEngine(t)
	ctx := context.Background()
	db := createDatabase(t, s, e, "main")
	img := PostgresImage{ImageRef: db.ImageRef, Digest: digestOf("b"), MajorVersion: 18, MountPath: db.MountPath}
	unitImage := func() string {
		unit, _ := fh.ReadFile(filepath.Join(e.cfg.QuadletDir, "db-main.container"))
		return string(unit)
	}

	other := img
	other.MajorVersion = 19
	if err := e.RefreshDatabaseImage(ctx, db.ID, other); !errors.Is(err, ErrMajorVersion) {
		t.Fatalf("another major: %v", err)
	}

	// the new image cannot be pulled: the running database is not touched
	fh.Commands = nil
	f.set(func(c string) bool {
		return strings.HasPrefix(c, "podman pull") || strings.HasPrefix(c, "podman image exists") || strings.HasPrefix(c, "podman image inspect")
	})
	if err := e.RefreshDatabaseImage(ctx, db.ID, img); err != nil {
		t.Fatal(err)
	}
	if db = waitDatabaseIdle(t, s, e, db.ID); db.ImageDigest != digestOf("a") || db.LastError == "" || ranPart(fh, "systemctl --user restart") {
		t.Fatalf("failed pull: digest %s, error %q", db.ImageDigest, db.LastError)
	}

	// the new image never answers: back on the old one, and the row never left it
	f.set(func(c string) bool {
		return strings.Contains(c, "pg_isready") && strings.Contains(unitImageUnlocked(fh, e), digestOf("b"))
	})
	if err := e.RefreshDatabaseImage(ctx, db.ID, img); err != nil {
		t.Fatal(err)
	}
	db = waitDatabaseIdle(t, s, e, db.ID)
	if db.ImageDigest != digestOf("a") || !strings.Contains(db.LastError, "previous one is running again") || !strings.Contains(unitImage(), digestOf("a")) {
		t.Fatalf("no self-heal: digest %s, error %q", db.ImageDigest, db.LastError)
	}

	f.set(nil)
	if err := e.RefreshDatabaseImage(ctx, db.ID, img); err != nil {
		t.Fatal(err)
	}
	if db = waitDatabaseIdle(t, s, e, db.ID); db.ImageDigest != digestOf("b") || db.LastError != "" || !strings.Contains(unitImage(), digestOf("b")) {
		t.Fatalf("refresh: digest %s, error %q", db.ImageDigest, db.LastError)
	}

	_ = e.StopDatabase(ctx, db.ID)
	waitDatabaseIdle(t, s, e, db.ID)
	if err := e.RefreshDatabaseImage(ctx, db.ID, img); !errors.Is(err, ErrDatabaseNotRunning) {
		t.Errorf("refresh of a stopped database: %v", err)
	}
}

// unitImageUnlocked reads the unit from inside a command mock, where the fake host's lock is held.
func unitImageUnlocked(fh *host.FakeHost, e *Engine) string {
	return string(fh.Files[filepath.Join(e.cfg.QuadletDir, "db-main.container")])
}

func TestDatabaseDelete_DB9(t *testing.T) {
	s, fh, e, f := setupDatabaseEngine(t)
	ctx := context.Background()
	db := createDatabase(t, s, e, "main")
	if err := s.CreateApp(ctx, &store.App{ID: "app_1", Name: "shop", Port: 80, HealthType: "none"}); err != nil {
		t.Fatal(err)
	}
	if err := e.LinkDatabase(ctx, "app_1", db.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteDatabase(ctx, db.ID, false); !errors.Is(err, store.ErrDatabaseLinked) || !strings.Contains(err.Error(), "shop") {
		t.Fatalf("linked database: %v", err)
	}
	if err := e.UnlinkDatabase(ctx, "app_1", db.ID); err != nil {
		t.Fatal(err)
	}

	// the secret cannot be removed: the row stays, so the owner sees it and can try again
	f.set(func(c string) bool { return strings.HasPrefix(c, "podman secret rm") })
	if err := e.DeleteDatabase(ctx, db.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := waitDatabaseIdle(t, s, e, db.ID); got == nil || !strings.Contains(got.LastError, "secret") {
		t.Fatalf("after a failed removal: %+v", got)
	}

	f.set(nil)
	if err := e.DeleteDatabase(ctx, db.ID, false); err != nil {
		t.Fatal(err)
	}
	if waitDatabaseIdle(t, s, e, db.ID) != nil {
		t.Fatal("the database is still there")
	}
	if !ranPart(fh, "podman secret rm dg-db-main-password") || ranPart(fh, "podman volume rm") {
		t.Fatal("the secret must go and the data volume must stay")
	}
	if _, err := fh.ReadFile(filepath.Join(e.cfg.QuadletDir, "db-main.container")); err == nil {
		t.Fatal("the unit is still there")
	}
	if _, err := s.GetVolumeByName(ctx, "db-main-data"); err != nil {
		t.Fatalf("data volume: %v", err)
	}

	db = createDatabase(t, s, e, "second")
	if err := e.DeleteDatabase(ctx, db.ID, true); err != nil {
		t.Fatal(err)
	}
	waitDatabaseIdle(t, s, e, db.ID)
	if !ranPart(fh, "podman volume rm -f dg-vol-db-second-data") {
		t.Fatal("the data volume was not deleted on request")
	}
}

func TestDatabaseLinkEnv_DB6(t *testing.T) {
	s, _, e, _ := setupDatabaseEngine(t)
	ctx := context.Background()
	db := createDatabase(t, s, e, "main")
	own, _ := SealEnvMap(e.cfg.MasterKey, "env_encrypted", map[string]string{"PGHOST": "mine", "KEY": "v"})
	if err := s.CreateApp(ctx, &store.App{ID: "app_1", Name: "shop", Port: 80, HealthType: "none", EnvEncrypted: own}); err != nil {
		t.Fatal(err)
	}
	releaseEnv := func() map[string]string {
		dep, err := e.Enqueue(ctx, "app_1", "manual", "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		env, err := e.releaseEnv(ctx, dep)
		if err != nil {
			t.Fatal(err)
		}
		return env
	}
	if env := releaseEnv(); len(env) != 2 {
		t.Fatalf("%d variables without a link, want 2", len(env))
	}
	if err := e.LinkDatabase(ctx, "app_1", db.ID); err != nil {
		t.Fatal(err)
	}
	linked, err := e.Enqueue(ctx, "app_1", "manual", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	env := releaseEnv()
	cred, _ := OpenDatabaseCredentials(e.cfg.MasterKey, db)
	if env["DATABASE_URL"] != cred.URL("main") || env["PGPASSWORD"] != cred.Password || env["PGUSER"] != "dermaga" ||
		env["PGPORT"] != "5432" || env["PGDATABASE"] != "app" || env["PGHOST"] != "mine" || env["KEY"] != "v" || len(env) != 7 {
		t.Fatal("linked variables are wrong, or the user's own PGHOST did not win")
	}
	masked := SecretValues(env)
	if !slices.Contains(masked, cred.Password) || !slices.Contains(masked, cred.URL("main")) || slices.Contains(masked, "5432") {
		t.Error("the password and URL must be masked, the port must not")
	}

	// after unlinking, new releases lose the variables and the old release keeps its own for a rollback
	if err := e.UnlinkDatabase(ctx, "app_1", db.ID); err != nil {
		t.Fatal(err)
	}
	if env := releaseEnv(); len(env) != 2 {
		t.Fatalf("%d variables after unlinking, want 2", len(env))
	}
	if env, err := e.releaseEnv(ctx, linked); err != nil || env["PGPASSWORD"] != cred.Password {
		t.Fatalf("the linked release lost its database variables: %v", err)
	}
}

func TestDatabaseDump_DB7(t *testing.T) {
	s, fh, e, _ := setupDatabaseEngine(t)
	ctx := context.Background()
	db := createDatabase(t, s, e, "main")
	cred, _ := OpenDatabaseCredentials(e.cfg.MasterKey, db)

	outcomes := func() []string {
		logs, err := s.ListAuditLogs(ctx, store.AuditFilter{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, l := range slices.Backward(logs) {
			if l.Event == "db_dump" {
				out = append(out, l.Description)
			}
			if strings.Contains(l.Description, cred.Password) {
				t.Fatal("password in the audit log")
			}
		}
		return out
	}

	fh.OutputMock = func(_ context.Context, w io.Writer, _ string, args ...string) error {
		line := strings.Join(args, " ")
		if !strings.HasPrefix(line, "exec db-main pg_dump -Fc --no-owner --no-acl ") || strings.Contains(line, cred.Password) {
			t.Error("unexpected dump command")
		}
		_, err := w.Write([]byte("PGDMP1234"))
		return err
	}
	var out bytes.Buffer
	if err := e.DumpDatabase(ctx, db.ID, &out); err != nil || out.String() != "PGDMP1234" {
		t.Fatalf("dump %q, %v", out.String(), err)
	}
	if ranPart(fh, "pg_terminate_backend") {
		t.Error("a complete dump must not end sessions")
	}

	// the browser goes away after some bytes
	cctx, cancel := context.WithCancel(ctx)
	fh.OutputMock = func(ctx context.Context, w io.Writer, _ string, _ ...string) error {
		_, _ = w.Write([]byte("PGDMP"))
		cancel()
		<-ctx.Done()
		return ctx.Err()
	}
	if err := e.DumpDatabase(cctx, db.ID, io.Discard); err == nil {
		t.Fatal("an aborted dump must return an error")
	}
	if !ranPart(fh, "pg_terminate_backend") {
		t.Error("the aborted dump's server session was not ended")
	}
	fh.OutputMock = nil
	if err := e.DumpDatabase(ctx, db.ID, io.Discard); err == nil {
		t.Error("an empty dump must be an error")
	}
	want := []string{
		"Started a dump of database main", "Completed a dump of database main (9 bytes)",
		"Started a dump of database main", "Aborted a dump of database main after 5 bytes",
		"Started a dump of database main", "Aborted a dump of database main after 0 bytes",
	}
	if got := outcomes(); !slices.Equal(got, want) {
		t.Errorf("audit entries:\n%s", strings.Join(got, "\n"))
	}
}

// A crash loop shows the last log lines; secrets in them are masked (DB-4, DB-5).
func TestCrashLogTailIsMasked_DB4(t *testing.T) {
	s, fh, e, _ := setupDatabaseEngine(t)
	ctx := context.Background()
	db := createDatabase(t, s, e, "main")
	cred, _ := OpenDatabaseCredentials(e.cfg.MasterKey, db)
	if err := s.CreateApp(ctx, &store.App{ID: "app_1", Name: "shop", Port: 80, HealthType: "none"}); err != nil {
		t.Fatal(err)
	}
	_ = e.LinkDatabase(ctx, "app_1", db.ID)
	dep, err := e.Enqueue(ctx, "app_1", "manual", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
		if cmd == "journalctl" {
			return []byte("cannot reach " + cred.URL("main") + "\n"), nil
		}
		return []byte("ActiveState=failed\nResult=start-limit-hit\n"), nil
	}
	app, _ := s.GetApp(ctx, "app_1")
	for name, st := range map[string]RuntimeStatus{"app": e.AppRuntimeStatus(ctx, *app, dep), "database": e.DatabaseRuntimeStatus(ctx, db)} {
		if len(st.LogTail) != 1 || strings.Contains(st.LogTail[0], cred.Password) {
			t.Errorf("%s: log tail missing or not masked", name)
		}
	}
}

func TestPostgresPins_DB1(t *testing.T) {
	for _, v := range PostgresVersions {
		p, err := ParseImageRef(PostgresImageRef(v.Version))
		if err != nil || p.Tag != v.Version || p.Digest == "" || p.Normalized != "docker.io/library/postgres:"+v.Version {
			t.Errorf("%s: %+v, %v", v.Version, p, err)
		}
	}
	if PostgresImageRef(DefaultPostgresVersion) == "" || PostgresImageRef("15") != "" {
		t.Error("the default version must exist and an unknown one must not")
	}
}

// An image pulled by digest is never dangling, so `podman image prune` keeps it for ever: the images a
// database no longer uses go with the change, unless another database, even a stopped one, has them.
func TestDatabaseUnusedImagesAreRemoved_DB8_DB9(t *testing.T) {
	s, fh, e, f := setupDatabaseEngine(t)
	ctx := context.Background()
	main, other := createDatabase(t, s, e, "main"), createDatabase(t, s, e, "other")
	img := PostgresImage{ImageRef: main.ImageRef, Digest: digestOf("b"), MajorVersion: 18, MountPath: main.MountPath}
	removed := func(digest string) bool {
		return ranPart(fh, "podman rmi --ignore "+main.ImageRef+"@"+digestOf(digest))
	}
	work := func(err error, id string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		waitDatabaseIdle(t, s, e, id)
	}

	f.set(func(c string) bool {
		return strings.Contains(c, "pg_isready") && strings.Contains(unitImageUnlocked(fh, e), digestOf("b"))
	})
	work(e.RefreshDatabaseImage(ctx, main.ID, img), main.ID)
	if !removed("b") || removed("a") {
		t.Fatal("after a failed update the new image must go and the old one stay")
	}

	f.set(nil)
	work(e.StopDatabase(ctx, other.ID), other.ID)
	fh.Commands = nil
	work(e.RefreshDatabaseImage(ctx, main.ID, img), main.ID)
	if removed("a") || removed("b") {
		t.Fatal("a stopped database still uses the old image")
	}
	work(e.DeleteDatabase(ctx, other.ID, false), other.ID)
	if !removed("a") || removed("b") {
		t.Fatal("the last database on the old image is gone, so the image must go")
	}
}

// TestDatabaseSlowPullBeforeTheReadyTimer_DB2: a missing image is pulled under the pull's own limit;
// the readiness timer starts only after it, so a pull longer than that timer still starts the database.
func TestDatabaseSlowPullBeforeTheReadyTimer_DB2(t *testing.T) {
	s, fh, e, f := setupDatabaseEngine(t)
	ctx := context.Background()
	db := createDatabase(t, s, e, "main")
	if err := e.StopDatabase(ctx, db.ID); err != nil {
		t.Fatal(err)
	}
	waitDatabaseIdle(t, s, e, db.ID)
	f.set(func(line string) bool {
		return strings.HasPrefix(line, "podman image exists ") || strings.HasPrefix(line, "podman image inspect ")
	})
	pulled := false
	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
		if cmd == "podman" && args[0] == "pull" {
			time.Sleep(4 * e.cfg.DatabaseReadyTimeout)
			pulled = true
			return []byte("ok\n"), nil
		}
		if cmd == "podman" && len(args) >= 2 && args[0] == "image" && args[1] == "inspect" && pulled {
			return []byte(db.ImageDigest + "\n"), nil
		}
		return f.run(cmd, args...)
	}
	if err := e.StartDatabase(ctx, db.ID); err != nil {
		t.Fatal(err)
	}
	db = waitDatabaseIdle(t, s, e, db.ID)
	if db.LastError != "" || db.DesiredState != store.DatabaseRunning || !ranPart(fh, "podman pull docker.io/library/postgres:18@"+db.ImageDigest) {
		t.Fatalf("slow pull: state %s, error %q", db.DesiredState, db.LastError)
	}
}

// TestDatabaseUnitStartLimitCoversThePull_DB2: at boot the reconciler only starts the unit, so
// systemd pulls a missing image within TimeoutStartSec; that limit must not be shorter than the pull's.
func TestDatabaseUnitStartLimitCoversThePull_DB2(t *testing.T) {
	s, _, e, _ := setupDatabaseEngine(t)
	db := createDatabase(t, s, e, "main")
	unit, err := RenderDatabaseUnit(e.cfg.MasterKey, e.cfg.EnvDir, db)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^TimeoutStartSec=(\d+)$`).FindSubmatch(unit)
	if m == nil {
		t.Fatalf("no TimeoutStartSec in:\n%s", unit)
	}
	if sec, _ := strconv.Atoi(string(m[1])); time.Duration(sec)*time.Second < DefaultPullTimeout {
		t.Errorf("TimeoutStartSec=%d is shorter than the pull limit %s", sec, DefaultPullTimeout)
	}
}

// NET-1: a database answers to its name on network web.
func TestDatabaseUnitHasNetworkAlias_NET1(t *testing.T) {
	s, _, e, _ := setupDatabaseEngine(t)
	db := createDatabase(t, s, e, "main")
	unit, err := RenderDatabaseUnit(e.cfg.MasterKey, e.cfg.EnvDir, db)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^Network=dg-net-default\.network:alias=main$`).Match(unit) {
		t.Errorf("not main in its project's network in:\n%s", unit)
	}
}

// APP-13: references resolve at deploy into the release's environment, a rollback keeps the release's own
// values, and a reference whose target is gone stops the deploy with that reason.
func TestEnvReferencesResolveAtDeploy_APP13(t *testing.T) {
	s, _, e, _ := setupDatabaseEngine(t)
	ctx := context.Background()
	db := createDatabase(t, s, e, "db")
	own, _ := SealEnvMap(e.cfg.MasterKey, "env_encrypted", map[string]string{"KEY": "v"})
	for _, a := range []*store.App{
		{ID: "app_web", Name: "shop", Port: 3333, HealthType: "none", EnvEncrypted: own},
		{ID: "app_osrm", Name: "osrm", Port: 5000, HealthType: "none", InternalOnly: true},
	} {
		if err := s.CreateApp(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	web, _ := s.GetApp(ctx, "app_web")
	refs := []store.EnvReference{
		{VarName: "DB_HOST", TargetKind: "database", TargetID: db.ID, Field: "host"},
		{VarName: "DB_PORT", TargetKind: "database", TargetID: db.ID, Field: "port"},
		{VarName: "DB_PASSWORD", TargetKind: "database", TargetID: db.ID, Field: "password"},
		{VarName: "DB_DATABASE", TargetKind: "database", TargetID: db.ID, Field: "database"},
		{VarName: "OSRM_URL", TargetKind: "app", TargetID: "app_osrm", Field: "address"},
	}
	if _, err := s.SaveAppEnvTx(ctx, web.ID, nil, func(rt, bt string, _ []store.EnvReference) (string, string, []store.EnvReference, error) {
		return rt, bt, refs, nil
	}); err != nil {
		t.Fatal(err)
	}
	dep, err := e.Enqueue(ctx, "app_web", "manual", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	env, err := e.releaseEnv(ctx, dep)
	if err != nil {
		t.Fatal(err)
	}
	cred, _ := OpenDatabaseCredentials(e.cfg.MasterKey, db)
	want := map[string]string{"KEY": "v", "DB_HOST": "db-db", "DB_PORT": "5432", "DB_PASSWORD": cred.Password,
		"DB_DATABASE": "app", "OSRM_URL": "http://osrm:5000"}
	if !maps.Equal(env, want) {
		t.Fatalf("release env keys %v, want %v", slices.Sorted(maps.Keys(env)), slices.Sorted(maps.Keys(want)))
	}
	if !slices.Contains(SecretValues(env), cred.Password) {
		t.Error("the referenced password is not masked")
	}

	// The target changes: the old release keeps what it was started with (rollback, DEP-4).
	osrm, _ := s.GetApp(ctx, "app_osrm")
	osrm.Port = 5001
	if err := s.UpdateAppSettings(ctx, osrm); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.releaseEnv(ctx, dep); again["OSRM_URL"] != "http://osrm:5000" {
		t.Errorf("the release's own value changed to %q", again["OSRM_URL"])
	}

	// A target that no longer exists stops the deploy, naming the variable.
	if _, err := s.DB().ExecContext(ctx, `DELETE FROM apps WHERE id = 'app_osrm'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Enqueue(ctx, "app_web", "manual", "", "", ""); err == nil || !strings.Contains(err.Error(), "OSRM_URL") || !strings.Contains(err.Error(), "no longer exists") {
		t.Errorf("enqueue with a missing target: %v", err)
	}
}
