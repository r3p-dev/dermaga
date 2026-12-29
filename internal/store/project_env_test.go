package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestStoreMigration0015To0016_PreservesBackupData(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "v0171.db")

	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") && (e.Name() < "0016_") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	if len(names) != 15 {
		t.Fatalf("expected 15 migrations up to 0015, got %d: %v", len(names), names)
	}
	for i, name := range names {
		data, err := os.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec(string(data)); err != nil {
			t.Fatalf("applying %s: %v", name, err)
		}
		if _, err := raw.Exec(`INSERT OR IGNORE INTO schema_migrations (version) VALUES (?)`, i+1); err != nil {
			t.Fatal(err)
		}
	}

	// Seed v0.17.1 data: project, app, database, backup destination, schedule, and run history.
	stmts := []string{
		`INSERT INTO projects (id, name, description) VALUES ('prj_keep', 'keep', 'kept project')`,
		`INSERT INTO environments (id, project_id, name) VALUES ('env_keep', 'prj_keep', 'production')`,
		`INSERT INTO apps (id, environment_id, name, repo_owner, repo_name, port, health_type, env_encrypted, build_env_encrypted) VALUES ('app_keep', 'env_keep', 'web', 'acme', 'web', 3000, 'none', 'enc-app', 'enc-build')`,
		`INSERT INTO deployments (id, app_id, release_number, status, trigger, commit_hash, commit_message, build_logs, startup_logs) VALUES ('dep_old', 'app_keep', 1, 'active', 'manual', 'abc123', 'init', '', '')`,
		`INSERT INTO volumes (id, name) VALUES ('vol_keep', 'vol-keep')`,
		`INSERT INTO databases (id, environment_id, name, engine, version, major_version, image_ref, image_digest, volume_id, mount_path, desired_state, credentials_encrypted) VALUES ('db_keep', 'env_keep', 'pg', 'postgres', '16.6', 16, 'docker.io/library/postgres:16', 'sha256:0000000000000000000000000000000000000000000000000000000000000000', 'vol_keep', '/var/lib/postgresql/data', 'running', 'enc-creds')`,
		`INSERT INTO backup_destinations (id, name, kind, endpoint, region, bucket, prefix, credentials_encrypted) VALUES ('bdest_1', 's3-main', 's3', 'https://s3.example.com', 'auto', 'backups', 'pg/', 'enc-s3')`,
		`INSERT INTO database_backup_schedules (database_id, enabled, schedule_kind, daily_time, keep_count, destination_ids) VALUES ('db_keep', 1, 'daily', '03:00', 10, '["bdest_1"]')`,
		`INSERT INTO database_backup_runs (id, database_id, trigger, status, file_name, size_bytes, sha256) VALUES ('brun_1', 'db_keep', 'schedule', 'succeeded', 'pg-2026.dump', 4096, 'deadbeef')`,
		`INSERT INTO database_backup_targets (id, run_id, destination_id, destination_name, destination_kind, status, object_key) VALUES ('btgt_1', 'brun_1', 'bdest_1', 's3-main', 's3', 'succeeded', 'pg/2026.dump')`,
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("seeding %q: %v", stmt, err)
		}
	}
	_ = raw.Close()

	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open upgrading 0015->0016: %v", err)
	}
	defer s.Close()
	ctx := context.Background()

	if ver, err := s.CurrentVersion(ctx); err != nil || ver != 23 {
		t.Fatalf("version = %d (err=%v), want 23", ver, err)
	}

	app, err := s.GetApp(ctx, "app_keep")
	if err != nil || app.EnvEncrypted != "enc-app" || app.BuildEnvEncrypted != "enc-build" {
		t.Fatalf("app did not survive: %+v (err=%v)", app, err)
	}
	dep, err := s.GetDeployment(ctx, "dep_old")
	if err != nil || dep.ProjectEnvVersionID != nil {
		t.Fatalf("pre-0016 deployment should have nil ProjectEnvVersionID: %+v (err=%v)", dep, err)
	}
	dbRow, err := s.GetDatabase(ctx, "db_keep")
	if err != nil || dbRow.Name != "pg" {
		t.Fatalf("database did not survive: %+v (err=%v)", dbRow, err)
	}
	proj, err := s.GetProject(ctx, "prj_keep")
	if err != nil || proj.EnvVersionID != nil {
		t.Fatalf("project should survive with nil EnvVersionID: %+v (err=%v)", proj, err)
	}
	dests, err := s.ListBackupDestinations(ctx)
	if err != nil || len(dests) != 2 {
		t.Fatalf("backup destinations lost (want local + s3-main): %+v (err=%v)", dests, err)
	}
	sched, err := s.GetBackupSchedule(ctx, "db_keep")
	if err != nil || sched == nil || !sched.Enabled || sched.DailyTime != "03:00" || sched.KeepCount != 10 {
		t.Fatalf("backup schedule lost: %+v (err=%v)", sched, err)
	}
	runs, total, err := s.ListBackupRuns(ctx, "db_keep", 10, 0)
	if err != nil || total != 1 || len(runs) != 1 || runs[0].FileName != "pg-2026.dump" {
		t.Fatalf("backup history lost: total=%d runs=%+v (err=%v)", total, runs, err)
	}
}

func TestSaveProjectEnvTx_OptimisticLock(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()

	p := &Project{ID: "prj_shop", Name: "shop"}
	if err := s.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}

	// Initially nil -> version 0.
	zero := 0
	v1, err := s.SaveProjectEnvTx(ctx, p.ID, &zero, func(cur *ProjectEnvVersion) (string, string, error) {
		if cur != nil {
			t.Fatalf("expected nil cur on first save, got %+v", cur)
		}
		return "rt-1", "bt-1", nil
	})
	if err != nil || v1.Version != 1 {
		t.Fatalf("first save: v=%+v err=%v", v1, err)
	}

	// Stale expectedVersion=0 must conflict.
	if _, err := s.SaveProjectEnvTx(ctx, p.ID, &zero, func(_ *ProjectEnvVersion) (string, string, error) {
		t.Fatal("mutate must not run on version conflict")
		return "", "", nil
	}); !errors.Is(err, ErrEnvVersionConflict) {
		t.Fatalf("want ErrEnvVersionConflict, got %v", err)
	}

	// Current expectedVersion=1 succeeds -> version 2.
	one := 1
	v2, err := s.SaveProjectEnvTx(ctx, p.ID, &one, func(cur *ProjectEnvVersion) (string, string, error) {
		if cur == nil || cur.EnvEncrypted != "rt-1" {
			t.Fatalf("unexpected cur: %+v", cur)
		}
		return "rt-2", "bt-2", nil
	})
	if err != nil || v2.Version != 2 {
		t.Fatalf("second save: v=%+v err=%v", v2, err)
	}

	// Nil expectedVersion skips conflict check (legacy caller).
	v3, err := s.SaveProjectEnvTx(ctx, p.ID, nil, func(_ *ProjectEnvVersion) (string, string, error) {
		return "rt-3", "bt-3", nil
	})
	if err != nil || v3.Version != 3 {
		t.Fatalf("nil expectedVersion save: v=%+v err=%v", v3, err)
	}

	// Historical version stays readable by ID.
	got1, err := s.GetProjectEnvVersionByID(ctx, v1.ID)
	if err != nil || got1.EnvEncrypted != "rt-1" {
		t.Fatalf("GetProjectEnvVersionByID: %+v err=%v", got1, err)
	}
}

func TestSaveAppEnvTx_UsesPointerVersionNotMax(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()

	p := &Project{ID: "prj_shop", Name: "shop"}
	if err := s.CreateProject(ctx, p); err != nil {
		t.Fatal(err)
	}
	app := &App{
		ID:                "app_web",
		ProjectID:         p.ID,
		Name:              "web",
		SourceType:        "github",
		RepoOwner:         "acme",
		RepoName:          "web",
		Port:              3000,
		HealthType:        "none",
		EnvEncrypted:      "init",
		BuildEnvEncrypted: "",
	}
	if err := s.CreateApp(ctx, app); err != nil {
		t.Fatal(err)
	}

	// First save produces env_version 1 (or 2 if CreateApp seeded v1) and points apps.env_version_id at it.
	startVer, err := s.GetAppEnvVersionNumber(ctx, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	ver1, err := s.SaveAppEnvTx(ctx, app.ID, &startVer, func(_, _ string, _ []EnvReference) (string, string, []EnvReference, error) {
		return "v1-rt", "v1-bt", nil, nil
	})
	if err != nil {
		t.Fatalf("first SaveAppEnvTx: ver=%d err=%v", ver1, err)
	}

	// Simulate a deploy inserting a resolved snapshot env_version without changing apps.env_version_id.
	if _, err := insertEnvVersion(ctx, s.db, app.ID, "deploy-snapshot-merged"); err != nil {
		t.Fatal(err)
	}

	// App's editable version MUST still be ver1 (the row apps.env_version_id points to), NOT MAX(version).
	curVer, err := s.GetAppEnvVersionNumber(ctx, app.ID)
	if err != nil || curVer != ver1 {
		t.Fatalf("GetAppEnvVersionNumber = %d (err=%v), want %d (pointer, not MAX)", curVer, err, ver1)
	}

	// Saving with expectedVersion=ver1+1 (the deploy snapshot) must conflict.
	snapshotVer := ver1 + 1
	if _, err := s.SaveAppEnvTx(ctx, app.ID, &snapshotVer, func(_, _ string, _ []EnvReference) (string, string, []EnvReference, error) {
		t.Fatal("mutate must not run on stale pointer version")
		return "", "", nil, nil
	}); !errors.Is(err, ErrEnvVersionConflict) {
		t.Fatalf("expected conflict for version %d, got %v", snapshotVer, err)
	}

	// Saving with expectedVersion=ver1 must succeed and advance past the snapshot version.
	ver3, err := s.SaveAppEnvTx(ctx, app.ID, &ver1, func(curRT, curBT string, _ []EnvReference) (string, string, []EnvReference, error) {
		if curRT != "v1-rt" || curBT != "v1-bt" {
			t.Fatalf("unexpected cur: %q %q", curRT, curBT)
		}
		return "v3-rt", "v3-bt", nil, nil
	})
	if err != nil || ver3 != ver1+2 {
		t.Fatalf("second SaveAppEnvTx: ver=%d err=%v (want %d)", ver3, err, ver1+2)
	}
}
