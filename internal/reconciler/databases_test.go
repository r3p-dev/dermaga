package reconciler_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dermaga/internal/deploy"
	"dermaga/internal/host"
	"dermaga/internal/reconciler"
	"dermaga/internal/store"
)

// dermaga's own volume units are not foreign; one without a volume row or marker still is.
func TestReconcile_OwnVolumeUnitsAreNotForeign_VOL1(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	ctx := context.Background()
	if err := st.CreateVolume(ctx, &store.Volume{ID: "vol_1", Name: "uploads"}); err != nil {
		t.Fatal(err)
	}
	rec := reconciler.New(fh, st, cfg)
	if _, err := rec.Reconcile(ctx); err != nil { // writes vol-uploads.volume
		t.Fatal(err)
	}
	_ = fh.WriteFileAtomic(filepath.Join(cfg.QuadletDir, "vol-other.volume"), []byte("[Volume]\n"), 0644)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(report.ForeignFilesReported, []string{"vol-other.volume"}) {
		t.Fatalf("foreign files = %v, want only vol-other.volume", report.ForeignFilesReported)
	}
}

const dbPassword = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func seedDatabase(t *testing.T, st *store.Store, key []byte, dbName, state string) *store.Database {
	t.Helper()
	cred, err := deploy.SealEnvMap(key, "databases.credentials_encrypted", map[string]string{"username": "dermaga", "password": dbPassword, "database": "app"})
	if err != nil {
		t.Fatal(err)
	}
	db := &store.Database{
		ID: "db_" + dbName, EnvironmentID: store.DefaultEnvironmentID, Name: dbName, Engine: store.EnginePostgres,
		Version: "18", MajorVersion: 18, ImageRef: "docker.io/library/postgres:18", ImageDigest: "sha256:" + strings.Repeat("a", 64),
		VolumeID: "vol_" + dbName, VolumeName: "db-" + dbName + "-data", MountPath: "/var/lib/postgresql", DesiredState: state,
		CredentialsEncrypted: cred, MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 256,
	}
	if err := st.CreateDatabase(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func called(fh *host.FakeHost, prefix ...string) bool {
	return slices.ContainsFunc(fh.Calls(), func(c host.CommandCall) bool {
		return strings.HasPrefix(c.Name+" "+strings.Join(c.Args, " "), strings.Join(prefix, " "))
	})
}

func TestReconcile_Databases_DB9(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	cfg.MasterKey = make([]byte, 32)
	ctx := context.Background()
	seedDatabase(t, st, cfg.MasterKey, "main", store.DatabaseRunning)
	seedDatabase(t, st, cfg.MasterKey, "idle", store.DatabaseStopped)
	orphan := filepath.Join(cfg.QuadletDir, "db-lost.container")
	_ = fh.WriteFileAtomic(orphan, []byte("# managed by dermaga; database=lost\n[Container]\n"), 0644)

	secrets := map[string]bool{"dg-db-idle-password": true}
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		cmd := strings.Join(args, " ")
		switch {
		case strings.HasPrefix(cmd, "secret exists "):
			if !secrets[args[2]] {
				return nil, errors.New("no such secret")
			}
		case strings.HasPrefix(cmd, "--user is-active db-"):
			return []byte("inactive\n"), errors.New("exit status 3")
		}
		return []byte("ok"), nil
	}
	rec := reconciler.New(fh, st, cfg)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.DatabaseErrors) > 0 {
		t.Fatalf("database errors: %v", report.DatabaseErrors)
	}
	for _, f := range []string{"db-main.container", "db-idle.container", "vol-db-main-data.volume"} {
		if _, err := fh.ReadFile(filepath.Join(cfg.QuadletDir, f)); err != nil {
			t.Errorf("%s was not rendered", f)
		}
	}
	if !called(fh, "systemctl --user start --no-block db-main.service") {
		t.Error("a database that should run was not started")
	}
	if called(fh, "systemctl --user start --no-block db-idle.service") {
		t.Error("a stopped database was started")
	}
	if _, err := fh.ReadFile(orphan); err != nil || !slices.Contains(report.ForeignFilesReported, "db-lost.container") {
		t.Errorf("a database unit without a row must be reported and kept: %v", report.ForeignFilesReported)
	}

	// the missing secret comes back from the stored credentials, with the value in the environment only
	created := 0
	for _, c := range fh.Calls() {
		if strings.Contains(strings.Join(c.Args, " "), dbPassword) {
			t.Fatalf("password in the arguments of %s", c.Name)
		}
		if len(c.Args) > 1 && c.Args[0] == "secret" && c.Args[1] == "create" {
			created++
			if !slices.Contains(c.Args, "dg-db-main-password") || !slices.Equal(c.Env, []string{"DERMAGA_DB_PASSWORD=" + dbPassword}) {
				t.Errorf("secret create args %v, env set: %v", c.Args, len(c.Env) == 1)
			}
		}
	}
	if created != 1 {
		t.Errorf("%d secrets created, want only the missing one", created)
	}
}

// A crash during a digest change leaves the unit on the new image and the row on the old one (DB-8).
func TestReconcile_DatabaseBackOnRecordedDigest_DB8(t *testing.T) {
	st, fh, cfg := setupTestEnvironment(t)
	cfg.MasterKey = make([]byte, 32)
	ctx := context.Background()
	db := seedDatabase(t, st, cfg.MasterKey, "main", store.DatabaseRunning)
	path := filepath.Join(cfg.QuadletDir, "db-main.container")
	fh.CommandMock = func(name string, args ...string) ([]byte, error) { return []byte("active\n"), nil }

	next := *db
	next.ImageDigest = "sha256:" + strings.Repeat("b", 64)
	unit, err := deploy.RenderDatabaseUnit(cfg.MasterKey, cfg.EnvDir, &next)
	if err != nil {
		t.Fatal(err)
	}
	_ = fh.WriteFileAtomic(path, unit, 0644)
	rec := reconciler.New(fh, st, cfg)
	if _, err := rec.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := fh.ReadFile(path)
	if !strings.Contains(string(got), db.ImageDigest) || !called(fh, "systemctl --user restart --no-block db-main.service") {
		t.Fatalf("the database is not back on its recorded digest:\n%s", got)
	}

	// changed limits wait for the next start: no restart by itself
	fh.Commands = nil
	db.MemoryLimit, db.CPULimit, db.PidsLimit = "1g", "1.0", 256
	if err := st.SetDatabaseSettings(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if called(fh, "systemctl --user restart --no-block db-main.service") {
		t.Fatal("changed limits restarted the database")
	}

	// a unit without the marker is left alone, and one broken database does not stop the rest
	_ = fh.WriteFileAtomic(path, []byte("[Container]\nImage=x\n"), 0644)
	report, err := rec.Reconcile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := fh.ReadFile(path); string(got) != "[Container]\nImage=x\n" || !slices.Contains(report.ForeignFilesReported, "db-main.container") {
		t.Fatalf("foreign unit overwritten or not reported: %v", report.ForeignFilesReported)
	}
}
