package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func parityApp(t *testing.T, st *Store, id, name, projectID string) *App {
	t.Helper()
	env, err := st.ProjectEnvironmentID(context.Background(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{ID: id, Name: name, Port: 80, HealthType: "none", EnvironmentID: env}
	if err := st.CreateApp(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	return a
}

// The colour an old project shows is the one the panel gave it before colours were stored: these are
// the tiles of tileNumber() in ui/src/lib/home.ts for the same names (PRJ-3).
func TestProjectColor_PRJ3(t *testing.T) {
	for name, want := range map[string]string{"shop": "orange", "blog": "indigo", "gallery": "teal"} {
		if got := (Project{ID: "p", Name: name}).EffectiveColor(); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	if got := (Project{ID: DefaultProjectID, Name: "shop"}).EffectiveColor(); got != "grey" {
		t.Errorf("Default: %s", got)
	}
	if got := (Project{ID: "p", Name: "shop", Color: "blue"}).EffectiveColor(); got != "blue" {
		t.Errorf("a picked colour: %s", got)
	}
}

// Every filter works in SQL and total counts the filtered rows (UI-9).
func TestDeploymentFilters_UI9(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	for _, p := range []string{"shop", "blog"} {
		if err := st.CreateProject(ctx, &Project{ID: "prj_" + p, Name: p}); err != nil {
			t.Fatal(err)
		}
	}
	web, site := parityApp(t, st, "a1", "webshop", "prj_shop"), parityApp(t, st, "a2", "site", "prj_blog")
	now := time.Now().UTC()
	at := func(days int) string {
		return now.Add(-time.Duration(days)*24*time.Hour - time.Minute).Format(time.RFC3339)
	}
	for i, d := range []Deployment{
		{AppID: web.ID, Status: "inactive", CommitMessage: "First page", StartedAt: at(40)},
		{AppID: web.ID, Status: "failed", CommitMessage: "100% more", StartedAt: at(10)},
		{AppID: web.ID, Status: "active", CommitMessage: "Checkout page", CommitHash: "a3f9c21", TriggeredBy: "acme-dev", StartedAt: at(1)},
		{AppID: web.ID, Status: "cancelled", CommitMessage: "Oops", StartedAt: at(0)},
		{AppID: site.ID, Status: "active", CommitMessage: "Projects", StartedAt: at(2)},
	} {
		d.ID, d.ReleaseNumber, d.Trigger = string(rune('a'+i)), i+1, "push"
		if err := st.CreateDeployment(ctx, &d); err != nil {
			t.Fatal(err)
		}
	}
	appID := site.ID
	if err := st.RecordAudit(ctx, "webhook", "github", "push_ignored", "Push ignored.", &appID,
		map[string]any{"ref": "refs/heads/feature/dark", "commit": "ffff", "message": "Dark mode", "reason": "the app deploys from main", "pushed_by": "acme-dev"}); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		f    DeploymentFilter
		want int
	}{
		"all":            {DeploymentFilter{}, 6},
		"project":        {DeploymentFilter{ProjectID: "prj_shop"}, 4},
		"online":         {DeploymentFilter{Result: ResultOnline}, 2},
		"failed":         {DeploymentFilter{Result: ResultFailed}, 1},
		"skipped":        {DeploymentFilter{Result: ResultSkipped}, 2},
		"7 days":         {DeploymentFilter{Since: now.Add(-7 * 24 * time.Hour)}, 4},
		"30 days":        {DeploymentFilter{Since: now.Add(-30 * 24 * time.Hour)}, 5},
		"search":         {DeploymentFilter{Search: "PAGE"}, 2},
		"search commit":  {DeploymentFilter{Search: "a3f9"}, 1},
		"search app":     {DeploymentFilter{Search: "webshop"}, 4},
		"search percent": {DeploymentFilter{Search: "%"}, 1},
		"combined":       {DeploymentFilter{ProjectID: "prj_shop", Result: ResultOnline, Since: now.Add(-7 * 24 * time.Hour)}, 1},
	} {
		rows, total, err := st.ListGlobalDeploymentsPage(ctx, tc.f, 1, 0)
		if err != nil || total != tc.want || len(rows) != 1 {
			t.Errorf("%s: %d rows, total %d, want %d (%v)", name, len(rows), total, tc.want, err)
		}
	}
	rows, _, _ := st.ListGlobalDeploymentsPage(ctx, DeploymentFilter{}, 10, 0)
	for i := 1; i < len(rows); i++ {
		if rows[i].StartedAt > rows[i-1].StartedAt {
			t.Fatalf("not newest first: %s before %s", rows[i-1].StartedAt, rows[i].StartedAt)
		}
	}
	for _, r := range rows {
		if want := map[bool]string{true: "feature/dark", false: "main"}[r.Status == "skipped"]; r.Branch != want {
			t.Errorf("%s: branch %q, want %q", r.Status, r.Branch, want)
		}
	}
	for result, want := range map[string]int{"": 4, ResultOnline: 1, ResultFailed: 1, ResultSkipped: 1} {
		if deps, total, err := st.ListDeploymentsByAppPage(ctx, web.ID, result, 10, 0); err != nil || total != want || len(deps) != want {
			t.Errorf("app versions %q: %d of %d, want %d (%v)", result, len(deps), total, want, err)
		}
	}
	if ValidResult("nope") {
		t.Error("an unknown result was accepted")
	}
}

// Migration 0020 gives existing apps their name as unit name and leaves them running (APP-17, RUN-4).
func TestStoreMigration0019To0020(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range files[:19] { // Glob sorts
		data, _ := os.ReadFile(f)
		if _, err := raw.Exec(string(data)); err != nil {
			t.Fatalf("applying %s: %v", f, err)
		}
		if _, err := raw.Exec(`INSERT OR IGNORE INTO schema_migrations (version) VALUES (?)`, i+1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := raw.Exec(`INSERT INTO apps (id, environment_id, name, repo_owner, repo_name, port, health_type, env_encrypted, build_env_encrypted)
		VALUES ('a1', ?, 'web', 'acme', 'web', 3000, 'none', 'e', 'b')`, DefaultEnvironmentID); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	got, err := st.GetAppByUnitName(ctx, "web")
	if err != nil || got.ID != "a1" || got.Stopped() || got.EnvEncrypted != "e" {
		t.Fatalf("%+v, %v", got, err)
	}
	if err := st.SetAppDesiredState(ctx, "nope", StateStopped); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown app: %v", err)
	}
	if err := st.SetAppDesiredState(ctx, "a1", "paused"); err == nil {
		t.Fatal("an unknown state was stored")
	}
}

// Links come from variables and from linked databases, each once (APP-13, DB-6).
func TestListServiceLinks_APP13(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	if err := st.CreateProject(ctx, &Project{ID: "prj_shop", Name: "shop"}); err != nil {
		t.Fatal(err)
	}
	web, search := parityApp(t, st, "a1", "webshop", "prj_shop"), parityApp(t, st, "a2", "search", "prj_shop")
	db := testDatabase("main")
	db.EnvironmentID = web.EnvironmentID
	if err := st.CreateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`INSERT INTO env_references (app_id, var_name, target_kind, target_id, field)
		VALUES ('a1', 'SEARCH_URL', 'app', 'a2', 'address'), ('a1', 'SEARCH_HOST', 'app', 'a2', 'host')`); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkDatabase(ctx, web.ID, db.ID); err != nil {
		t.Fatal(err)
	}
	links, err := st.ListServiceLinks(ctx, "prj_shop")
	want := []ServiceLink{{web.ID, RefTargetApp, search.ID, "SEARCH_HOST"}, {web.ID, RefTargetDatabase, db.ID, "DATABASE_URL"}}
	if err != nil || len(links) != 2 || links[0] != want[0] || links[1] != want[1] {
		t.Fatalf("links: %+v, %v", links, err)
	}
	if links, _ := st.ListServiceLinks(ctx, DefaultProjectID); len(links) != 0 {
		t.Fatalf("another project's links: %+v", links)
	}
}

// A push moves a repository's "Updated" time without waiting for the next sync (GHA-5).
func TestSetRepositoryPushed(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	if err := st.ReplaceGitHubInstallationsAndRepos(ctx, []GitHubInstallation{{ID: 1, AccountLogin: "acme", AccountType: "User"}},
		[]GitHubRepository{{ID: 1, InstallationID: 1, FullName: "acme/shop", Owner: "acme", Name: "shop", DefaultBranch: "main", PushedAt: "2026-12-01T00:00:00Z"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetRepositoryPushed(ctx, "acme/shop", time.Date(2026, 12, 23, 9, 2, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	r, err := st.GetGitHubRepositoryByFullName(ctx, "acme/shop")
	if err != nil || r.PushedAt != "2026-12-23T09:02:00Z" {
		t.Fatalf("%+v, %v", r, err)
	}
}

// Home, the bell and the alerts name an app the same way: by its project when it is the only website.
func TestDisplayName_PRJ3(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if err := s.CreateProject(ctx, &Project{ID: "prj_a", Name: "gallery"}); err != nil {
		t.Fatal(err)
	}
	name := func(id string) string {
		t.Helper()
		a, err := s.GetApp(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return a.DisplayName
	}
	add := func(id, app, project string, private bool) {
		t.Helper()
		a := parityApp(t, s, id, app, project)
		if private {
			if _, err := s.db.Exec(`UPDATE apps SET internal_only = 1 WHERE id = ?`, a.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("a1", "front", "prj_a", false)
	add("a2", "worker", "prj_a", true)
	add("a3", "loose", DefaultProjectID, false)
	if name("a1") != "gallery" || name("a2") != "worker" || name("a3") != "loose" {
		t.Fatalf("one website: %q %q %q", name("a1"), name("a2"), name("a3"))
	}
	add("a4", "admin", "prj_a", false)
	if name("a1") != "front in gallery" || name("a4") != "admin in gallery" {
		t.Fatalf("two websites: %q %q", name("a1"), name("a4"))
	}
	if err := s.CreateDeploymentWithNextRelease(ctx, &Deployment{ID: "d1", AppID: "a1", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.ListGlobalDeploymentsPage(ctx, DeploymentFilter{}, 5, 0); err != nil || got[0].DisplayName != "front in gallery" {
		t.Fatalf("list: %+v %v", got, err)
	}
}
