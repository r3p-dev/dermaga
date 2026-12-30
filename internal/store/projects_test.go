package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestStoreMigration0007To0008_PRJ1(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "upgrade0008.db")

	raw, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	pre := []string{
		"0001_init.sql",
		"0002_sessions_metadata.sql",
		"0003_github.sql",
		"0004_m6_apps_deploy.sql",
		"0005_m7_releases.sql",
		"0006_m8_domains.sql",
		"0007_m8_routing.sql",
	}
	for i, name := range pre {
		sqlBytes, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if _, err := raw.Exec(string(sqlBytes)); err != nil {
			t.Fatalf("exec %s: %v", name, err)
		}
		if _, err := raw.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, i+1); err != nil {
			t.Fatalf("record %s: %v", name, err)
		}
	}

	// Populate apps, env_versions, deployments, domains, and audit_logs before 0008.
	stmts := []string{
		`INSERT INTO apps (id, name, repo_owner, repo_name, port, health_type, env_encrypted) VALUES ('app_1', 'alpha', 'o', 'alpha', 8080, 'none', 'enc1')`,
		`INSERT INTO apps (id, name, repo_owner, repo_name, port, health_type, env_encrypted) VALUES ('app_2', 'beta', 'o', 'beta', 3000, 'http', 'enc2')`,
		`INSERT INTO env_versions (id, app_id, version, env_encrypted) VALUES ('env_v1', 'app_1', 1, 'enc1')`,
		`INSERT INTO env_versions (id, app_id, version, env_encrypted) VALUES ('env_v2', 'app_2', 1, 'enc2')`,
		`INSERT INTO deployments (id, app_id, release_number, status, trigger, commit_hash, commit_message, env_snapshot_encrypted, env_version_id) VALUES ('dep_1', 'app_1', 1, 'active', 'manual', 'abc1234', 'init', '', 'env_v1')`,
		`INSERT INTO deployments (id, app_id, release_number, status, trigger, commit_hash, commit_message, env_snapshot_encrypted, env_version_id) VALUES ('dep_2', 'app_2', 1, 'failed', 'push', 'def5678', 'broken', '', 'env_v2')`,
		`INSERT INTO domains (id, app_id, domain, is_primary) VALUES ('dom_1', 'app_1', 'alpha.example.com', 1)`,
		`INSERT INTO domains (id, app_id, domain, is_primary) VALUES ('dom_2', 'app_2', 'beta.example.com', 1)`,
		`INSERT INTO audit_logs (origin, app_id, event, actor, description) VALUES ('panel', 'app_1', 'deploy', 'admin', 'deployed alpha')`,
	}
	for _, s := range stmts {
		if _, err := raw.Exec(s); err != nil {
			t.Fatalf("seed %q: %v", s, err)
		}
	}
	_ = raw.Close()

	// Run 0008 via store.Open.
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open upgrade 0007->0008: %v", err)
	}
	defer func() { _ = st.Close() }()

	wantCounts := map[string]int{
		"apps":         2,
		"env_versions": 2,
		"deployments":  2,
		"domains":      2,
		"audit_logs":   1,
		"projects":     1,
		"environments": 1,
	}
	for tbl, want := range wantCounts {
		var got int
		if err := st.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+tbl).Scan(&got); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
		if got != want {
			t.Fatalf("table %s count = %d, want %d", tbl, got, want)
		}
	}

	fkRows, err := st.db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
	defer func() { _ = fkRows.Close() }()
	if fkRows.Next() {
		t.Fatal("PRAGMA foreign_key_check returned violations after 0008 migration")
	}

	apps, err := st.ListApps(ctx)
	if err != nil {
		t.Fatalf("ListApps: %v", err)
	}
	for _, a := range apps {
		if a.EnvironmentID != DefaultEnvironmentID || a.ProjectID != DefaultProjectID || a.ProjectName != "Default" {
			t.Fatalf("migrated app %s = (%q, %q, %q), want Default", a.Name, a.EnvironmentID, a.ProjectID, a.ProjectName)
		}
	}

	// Triggers must reject NULL or empty environment_id on INSERT and UPDATE.
	if _, err := st.db.ExecContext(ctx, `INSERT INTO apps (id, name, repo_owner, repo_name, port, health_type, environment_id) VALUES ('app_bad', 'bad', 'o', 'bad', 80, 'none', NULL)`); err == nil {
		t.Fatal("expected trigger to reject NULL environment_id on INSERT")
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE apps SET environment_id = '' WHERE id = 'app_1'`); err == nil {
		t.Fatal("expected trigger to reject empty environment_id on UPDATE")
	}
	// ON DELETE RESTRICT must prevent deleting the referenced environment.
	if _, err := st.db.ExecContext(ctx, `DELETE FROM environments WHERE id = ?`, DefaultEnvironmentID); err == nil {
		t.Fatal("expected ON DELETE RESTRICT on environments")
	}
}

func TestStoreProjectsCRUDAndMove(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "projects.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	projects, err := st.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(projects) != 1 || projects[0].ID != DefaultProjectID || projects[0].Name != "Default" {
		t.Fatalf("initial projects = %+v, want [Default]", projects)
	}

	if err := st.CreateProject(ctx, &Project{ID: "prj_umima", Name: "Umimaclean", Description: "Thesis app"}); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if err := st.CreateProject(ctx, &Project{ID: "prj_dup", Name: "Umimaclean"}); !errors.Is(err, ErrDuplicateName) {
		t.Fatalf("duplicate project name err = %v, want ErrDuplicateName", err)
	}

	envUmima, err := st.ProjectEnvironmentID(ctx, "prj_umima")
	if err != nil || envUmima == "" {
		t.Fatalf("ProjectEnvironmentID = (%q, %v)", envUmima, err)
	}

	// Create app in Default (empty EnvironmentID defaults to DefaultEnvironmentID).
	if err := st.CreateApp(ctx, &App{ID: "app_1", Name: "web", RepoOwner: "o", RepoName: "r", Port: 8080, HealthType: "none"}); err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	if _, err := st.MoveAppToProject(ctx, "app_1", "prj_umima", false); err != nil {
		t.Fatalf("MoveAppToProject: %v", err)
	}
	app, err := st.GetApp(ctx, "app_1")
	if err != nil || app.ProjectID != "prj_umima" || app.ProjectName != "Umimaclean" {
		t.Fatalf("moved app = %+v, err=%v", app, err)
	}

	// Non-empty project cannot be deleted (PRJ-4).
	if err := st.DeleteProject(ctx, "prj_umima"); !errors.Is(err, ErrProjectNotEmpty) {
		t.Fatalf("DeleteProject non-empty = %v, want ErrProjectNotEmpty", err)
	}
	// Default cannot be deleted even when empty (PRJ-1, PRJ-4).
	if err := st.DeleteProject(ctx, DefaultProjectID); !errors.Is(err, ErrCannotDeleteDefault) {
		t.Fatalf("DeleteProject Default = %v, want ErrCannotDeleteDefault", err)
	}
	// Default can be renamed (PRJ-1, PRJ-3).
	if err := st.UpdateProject(ctx, DefaultProjectID, "General", "Renamed default", ""); err != nil {
		t.Fatalf("UpdateProject Default: %v", err)
	}
	if err := st.DeleteProject(ctx, DefaultProjectID); !errors.Is(err, ErrCannotDeleteDefault) {
		t.Fatalf("DeleteProject renamed Default = %v, want ErrCannotDeleteDefault", err)
	}

	// Move back and delete empty project.
	if _, err := st.MoveAppToProject(ctx, "app_1", DefaultProjectID, false); err != nil {
		t.Fatalf("MoveAppToProject back: %v", err)
	}
	if err := st.DeleteProject(ctx, "prj_umima"); err != nil {
		t.Fatalf("DeleteProject empty: %v", err)
	}
}
