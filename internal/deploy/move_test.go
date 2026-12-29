package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"dermaga/internal/host"
	"dermaga/internal/store"
)

// setupMove has app web in project shop, connected to database shop-db and to app search, and a project blog.
func setupMove(t *testing.T) (*store.Store, *host.FakeHost, *Engine, []byte, context.Context, *fakeDBHost) {
	t.Helper()
	s, fh, e, f := setupDatabaseEngine(t)
	e.cfg.StabilityWindow = 1
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); e.Wait() })
	_ = e.Start(ctx)
	key := e.cfg.MasterKey
	for _, p := range []string{"shop", "blog"} {
		if err := s.CreateProject(ctx, &store.Project{ID: "prj_" + p, Name: p}); err != nil {
			t.Fatal(err)
		}
	}
	env, _ := s.ProjectEnvironmentID(ctx, "prj_shop")
	nd := newDatabase("main")
	nd.EnvironmentID, nd.ProjectID = env, "prj_shop"
	db, err := e.CreateDatabase(ctx, nd)
	if err != nil {
		t.Fatal(err)
	}
	waitDatabaseIdle(t, s, e, db.ID)
	own, _ := SealEnvMap(key, "env_encrypted", map[string]string{"KEY": "v"})
	for _, a := range []*store.App{
		{ID: "app_web", Name: "web", EnvironmentID: env, RepoOwner: "octo", RepoName: "web", Branch: "main", Port: 3333, HealthType: "none", EnvEncrypted: own},
		{ID: "app_search", Name: "search", EnvironmentID: env, RepoOwner: "octo", RepoName: "web", Branch: "main", Port: 80, HealthType: "none", InternalOnly: true},
	} {
		if err := s.CreateApp(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreateDomain(ctx, &store.Domain{ID: "dom_web", AppID: "app_web", Domain: "web.example.com", IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.LinkDatabase(ctx, "app_web", db.ID); err != nil {
		t.Fatal(err)
	}
	refs := []store.EnvReference{{VarName: "SEARCH_URL", TargetKind: "app", TargetID: "app_search", Field: "address"}}
	if _, err := s.SaveAppEnvTx(ctx, "app_web", nil, func(rt, bt string, _ []store.EnvReference) (string, string, []store.EnvReference, error) {
		return rt, bt, refs, nil
	}); err != nil {
		t.Fatal(err)
	}
	saveProjectVars(t, s, key, "prj_blog", map[string]string{"SHARED": "blog"}, nil)
	return s, fh, e, key, ctx, f
}

func envOf(t *testing.T, s *store.Store, e *Engine, depID string) map[string]string {
	t.Helper()
	d, err := s.GetDeployment(context.Background(), depID)
	if err != nil {
		t.Fatal(err)
	}
	env, err := e.releaseEnv(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func connections(t *testing.T, s *store.Store, appID string) (dbs, refs int) {
	t.Helper()
	d, err := s.ListDatabasesByApp(context.Background(), appID)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.ListEnvReferences(context.Background(), appID)
	if err != nil {
		t.Fatal(err)
	}
	return len(d), len(r)
}

// PRJ-5: the copy runs in the new project's network, with that project's variables and without the old addresses.
func TestMoveApp_PRJ5(t *testing.T) {
	s, fh, e, _, ctx, _ := setupMove(t)
	r1 := deployAndWait(t, s, e, "app_web", "c1", "active")
	if env := envOf(t, s, e, r1.ID); env["DATABASE_URL"] == "" || env["SEARCH_URL"] != "http://search:80" {
		t.Fatalf("before the move: %v", env)
	}
	move, dep, err := e.MoveApp(ctx, "app_web", "prj_blog", "admin")
	if err != nil || dep == nil {
		t.Fatalf("%+v, %v", dep, err)
	}
	if got := move.Lost(); got != "main and search" {
		t.Errorf("lost %q", got)
	}
	live := waitForStatus(t, s, dep.ID, "active")
	waitIdle(t, e, "app_web")
	if live.ImageRef != r1.ImageRef {
		t.Errorf("built again: %s", live.ImageRef)
	}
	unit, _ := fh.ReadFile(filepath.Join(e.cfg.QuadletDir, "app-web-r2.container"))
	if got := networksIn(string(unit)); strings.Join(got, " ") != "dg-net-blog:web web:" {
		t.Errorf("networks %v", got)
	}
	if env := envOf(t, s, e, dep.ID); env["SHARED"] != "blog" || env["KEY"] != "v" || env["DATABASE_URL"] != "" || env["SEARCH_URL"] != "" {
		t.Errorf("variables after the move: %v", env)
	}
	if app, _ := s.GetApp(ctx, "app_web"); app.ProjectID != "prj_blog" {
		t.Errorf("in project %s", app.ProjectID)
	}
	if d, r := connections(t, s, "app_web"); d+r != 0 {
		t.Errorf("%d databases and %d references are left", d, r)
	}
}

// A copy that does not come online undoes the whole move and says which connection was missing.
func TestMoveAppUndone_PRJ5(t *testing.T) {
	s, _, e, _, ctx, f := setupMove(t)
	r1 := deployAndWait(t, s, e, "app_web", "c1", "active")
	f.set(func(line string) bool {
		return strings.Contains(line, "is-active") && strings.Contains(line, "app-web-r2")
	})
	_, dep, err := e.MoveApp(ctx, "app_web", "prj_blog", "admin")
	if err != nil {
		t.Fatal(err)
	}
	failed := waitForStatus(t, s, dep.ID, "failed")
	waitIdle(t, e, "app_web")
	failed, _ = s.GetDeployment(ctx, failed.ID)
	if want := "The app is in shop again, with all its connections. In blog it had no connection to main and search"; !strings.Contains(failed.ErrorMessage, want) {
		t.Errorf("error %q", failed.ErrorMessage)
	}
	app, _ := s.GetApp(ctx, "app_web")
	if app.ProjectID != "prj_shop" || *app.ActiveReleaseID != r1.ID {
		t.Errorf("app in %s with release %s", app.ProjectID, *app.ActiveReleaseID)
	}
	if d, r := connections(t, s, "app_web"); d != 1 || r != 1 {
		t.Errorf("%d databases and %d references came back", d, r)
	}
	if !hasAudit(t, s, "app_web", "app_move_undone", "Moved web back to shop") {
		t.Error("the undone move must be in Activity")
	}
}

// The daemon stops while the copy starts: the next start puts everything back.
func TestMoveAppCutOff_PRJ5(t *testing.T) {
	s, _, e, _, ctx, _ := setupMove(t)
	r1 := deployAndWait(t, s, e, "app_web", "c1", "active")
	move, err := s.MoveAppToProject(ctx, "app_web", "prj_blog", false)
	if err != nil {
		t.Fatal(err)
	}
	app, _ := s.GetApp(ctx, "app_web")
	rc := RuntimeConfigOf(app)
	rc.Moved = move
	if err := s.CreateDeployment(ctx, &store.Deployment{ID: "dep_cut", AppID: app.ID, ReleaseNumber: 2, Status: "starting", Trigger: TriggerCopy,
		ImageRef: r1.ImageRef, EnvVersionID: r1.EnvVersionID, RuntimeConfig: rc.json()}); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if app, _ = s.GetApp(ctx, "app_web"); app.ProjectID != "prj_shop" {
		t.Errorf("in %s", app.ProjectID)
	}
	if d, r := connections(t, s, "app_web"); d != 1 || r != 1 {
		t.Errorf("%d databases and %d references came back", d, r)
	}
}

// Stop, move, connect, start: a stopped app moves without a copy, and starts with what it was given meanwhile.
func TestMoveStoppedApp_PRJ5(t *testing.T) {
	s, fh, e, key, ctx, _ := setupMove(t)
	deployAndWait(t, s, e, "app_web", "c1", "active")
	if err := e.StopApp(ctx, "app_web", "admin"); err != nil {
		t.Fatal(err)
	}
	if _, dep, err := e.MoveApp(ctx, "app_web", "prj_blog", "admin"); err != nil || dep != nil {
		t.Fatalf("%+v, %v", dep, err)
	}
	saveProjectVars(t, s, key, "prj_blog", map[string]string{"SHARED": "later"}, nil)
	if err := e.StartApp(ctx, "app_web", "admin"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, e, "app_web")
	app, _ := s.GetApp(ctx, "app_web")
	live, _ := s.GetDeployment(ctx, *app.ActiveReleaseID)
	if app.Stopped() || app.Moved || live.ReleaseNumber != 2 || live.Status != "active" {
		t.Fatalf("app %+v, live r%d %s", app, live.ReleaseNumber, live.Status)
	}
	if env := envOf(t, s, e, live.ID); env["SHARED"] != "later" || env["DATABASE_URL"] != "" {
		t.Errorf("variables %v", env)
	}
	unit, _ := fh.ReadFile(filepath.Join(e.cfg.QuadletDir, "app-web-r2.container"))
	if got := networksIn(string(unit)); strings.Join(got, " ") != "dg-net-blog:web web:" {
		t.Errorf("networks %v", got)
	}
}

// A part of the other project that needs the app keeps its reference, and its next version says what is wrong.
func TestMoveAppAwayFromUsers_PRJ5(t *testing.T) {
	_, _, e, _, ctx, _ := setupMove(t)
	if _, _, err := e.MoveApp(ctx, "app_search", "prj_blog", "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Enqueue(ctx, "app_web", "manual", "c1", "", ""); err == nil || !strings.Contains(err.Error(), "search, which is in project blog now") {
		t.Errorf("error %v", err)
	}
}

func TestMoveAppNameTaken_PRJ5(t *testing.T) {
	s, _, e, _, ctx, _ := setupMove(t)
	env, _ := s.ProjectEnvironmentID(ctx, "prj_blog")
	if err := s.CreateApp(ctx, &store.App{ID: "app_other", Name: "web", UnitName: "web-2", EnvironmentID: env, Port: 80, HealthType: "none"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.MoveApp(ctx, "app_web", "prj_blog", "admin"); !errors.Is(err, store.ErrNameTaken) {
		t.Fatalf("%v", err)
	}
	if d, r := connections(t, s, "app_web"); d != 1 || r != 1 {
		t.Errorf("a refused move changed something: %d databases, %d references", d, r)
	}
}

// The test before going live asks the name server of the project's network, for a public and a private app.
// A database is asked inside its own container, so it needs none.
func TestHealthCheckAsksTheProjectNetwork_NET1(t *testing.T) {
	s, fh, e, _, ctx, f := setupMove(t)
	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
		if line := strings.Join(args, " "); strings.HasPrefix(line, "network inspect") && strings.HasSuffix(line, "Gateway}} dg-net-shop") {
			return []byte("10.89.7.1\n"), nil
		}
		return f.run(cmd, args...)
	}
	for _, id := range []string{"app_web", "app_search"} {
		app, _ := s.GetApp(ctx, id)
		app.HealthType = "http"
		if err := s.UpdateAppSettings(ctx, app); err != nil {
			t.Fatal(err)
		}
		deployAndWait(t, s, e, id, "c1", "active")
		if want := "-dns 10.89.7.1:53 http://app-" + app.Name + "-r1:"; !ranPart(fh, want) {
			t.Errorf("no health check with %q", want)
		}
	}
	if !ranPart(fh, "podman exec db-main pg_isready") {
		t.Errorf("the database was not asked in its container: %v", commandLines(fh))
	}
}
