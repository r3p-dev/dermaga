package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func testDatabase(n string) *Database {
	return &Database{
		ID: "db_" + n, EnvironmentID: DefaultEnvironmentID, Name: n, Engine: EnginePostgres, Version: "18", MajorVersion: 18,
		ImageRef: "docker.io/library/postgres:18", ImageDigest: "sha256:" + strings.Repeat("a", 64),
		VolumeID: "vol_" + n, VolumeName: "db-" + n + "-data", MountPath: "/var/lib/postgresql",
		DesiredState: DatabaseRunning, CredentialsEncrypted: "sealed", MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 256,
	}
}

func testApp(n string) *App {
	return &App{ID: "app_" + n, Name: n, RepoOwner: "o", RepoName: "r", Port: 80, HealthType: "none"}
}

func TestDatabaseNamesUniqueAcrossAppsAndDatabases_DB3(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	if err := st.CreateApp(ctx, testApp("shop")); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateDatabase(ctx, testDatabase("shop")); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("database named like an app: %v", err)
	}
	if _, err := st.GetVolumeByName(ctx, "db-shop-data"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a refused database left its volume row: %v", err)
	}
	if err := st.CreateDatabase(ctx, testDatabase("main")); err != nil {
		t.Fatal(err)
	}
	again := testDatabase("main")
	again.ID, again.VolumeID = "db_2", "vol_2"
	if err := st.CreateDatabase(ctx, again); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("second database with the name: %v", err)
	}
	if err := st.CreateApp(ctx, testApp("main")); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("app named like a database: %v", err)
	}
	if err := st.CreateVolume(ctx, &Volume{ID: "vol_kept", Name: "db-kept-data"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateDatabase(ctx, testDatabase("kept")); !errors.Is(err, ErrVolumeExists) {
		t.Fatalf("database over a kept volume: %v", err)
	}
}

func TestDatabaseVolumeGuards_DB3(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	db := testDatabase("main")
	if err := errors.Join(st.CreateDatabase(ctx, db), st.CreateApp(ctx, testApp("web"))); err != nil {
		t.Fatal(err)
	}
	err := st.AttachVolume(ctx, &AppVolume{ID: "av", AppID: "app_web", VolumeID: db.VolumeID, MountPath: "/data"})
	if !errors.Is(err, ErrVolumeOfDatabase) || !strings.Contains(err.Error(), "main") {
		t.Fatalf("attaching a database volume: %v", err)
	}
	if err := st.DeleteVolume(ctx, db.VolumeID); !errors.Is(err, ErrVolumeOfDatabase) {
		t.Fatalf("deleting a database volume: %v", err)
	}
	v, err := st.GetVolume(ctx, db.VolumeID)
	if err != nil || v.DatabaseName == nil || *v.DatabaseName != "main" || *v.MountPath != db.MountPath {
		t.Fatalf("volume does not name its database: %+v, %v", v, err)
	}
	if err := st.DeleteDatabase(ctx, db.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteVolume(ctx, db.VolumeID); err != nil {
		t.Fatalf("a kept volume must be deletable: %v", err)
	}
}

func TestDatabaseLinks_DB6_DB9(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	if err := errors.Join(st.CreateDatabase(ctx, testDatabase("one")), st.CreateDatabase(ctx, testDatabase("two")), st.CreateApp(ctx, testApp("web")), st.LinkDatabase(ctx, "app_web", "db_one")); err != nil {
		t.Fatal(err)
	}
	if err := st.LinkDatabase(ctx, "app_web", "db_two"); !errors.Is(err, ErrEngineLinked) || !strings.Contains(err.Error(), "one") {
		t.Fatalf("second link of the engine: %v", err)
	}
	if err := st.LinkDatabase(ctx, "app_web", "db_none"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("link to a missing database: %v", err)
	}
	if err := st.DeleteDatabase(ctx, "db_one"); !errors.Is(err, ErrDatabaseLinked) || !strings.Contains(err.Error(), "web") {
		t.Fatalf("deleting a linked database: %v", err)
	}
	// the link's engine must be the database's
	if _, err := st.db.Exec(`INSERT INTO app_database_links (app_id, database_id, engine) VALUES ('app_web', 'db_two', 'mariadb')`); err == nil {
		t.Fatal("a link with another engine than its database was accepted")
	}
	if err := st.DeleteApp(ctx, "app_web"); err != nil {
		t.Fatal(err)
	}
	if apps, err := st.ListLinkedApps(ctx, "db_one"); err != nil || len(apps) != 0 {
		t.Fatalf("links survive their app: %v, %v", apps, err)
	}
	if err := st.DeleteDatabase(ctx, "db_one"); err != nil {
		t.Fatal(err)
	}
}

func TestDatabaseEngineTrigger_DEC56(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	db := testDatabase("main")
	db.Engine = "mariadb"
	if err := st.CreateDatabase(ctx, db); err == nil {
		t.Fatal("unsupported engine accepted")
	}
	if err := st.CreateDatabase(ctx, testDatabase("main")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE databases SET engine = 'x'`); err == nil {
		t.Fatal("engine changed")
	}
	// what a later migration does: only the trigger is replaced
	if _, err := st.db.Exec(`DROP TRIGGER databases_valid_engine_insert;
		CREATE TRIGGER databases_valid_engine_insert BEFORE INSERT ON databases FOR EACH ROW
		WHEN NEW.engine NOT IN ('postgres', 'mariadb') BEGIN SELECT RAISE(ABORT, 'x'); END;`); err != nil {
		t.Fatal(err)
	}
	second := testDatabase("second")
	second.Engine = "mariadb"
	if err := errors.Join(st.CreateDatabase(ctx, second), st.CreateApp(ctx, testApp("web")),
		st.LinkDatabase(ctx, "app_web", "db_main"), st.LinkDatabase(ctx, "app_web", "db_second")); err != nil {
		t.Fatalf("one database of each engine: %v", err)
	}
}

func TestProjectWithDatabaseIsNotEmpty_PRJ4(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	if err := st.CreateProject(ctx, &Project{ID: "prj_x", Name: "X"}); err != nil {
		t.Fatal(err)
	}
	db := testDatabase("main")
	db.EnvironmentID = "env_x"
	if err := st.CreateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}
	if p, err := st.GetProject(ctx, "prj_x"); err != nil || p.DatabaseCount != 1 || p.AppCount != 0 {
		t.Fatalf("project counts: %+v, %v", p, err)
	}
	if err := st.DeleteProject(ctx, "prj_x"); !errors.Is(err, ErrProjectNotEmpty) {
		t.Fatalf("deleting a project with a database: %v", err)
	}
	if err := errors.Join(st.DeleteDatabase(ctx, db.ID), st.DeleteProject(ctx, "prj_x")); err != nil {
		t.Fatal(err)
	}
}

func TestHasEncryptedSecretsCountsDatabases_SEC9(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	if has, err := st.HasEncryptedSecrets(ctx); err != nil || has {
		t.Fatalf("empty store: %v, %v", has, err)
	}
	if err := st.CreateDatabase(ctx, testDatabase("main")); err != nil {
		t.Fatal(err)
	}
	if has, err := st.HasEncryptedSecrets(ctx); err != nil || !has {
		t.Fatalf("database credentials not counted: a lost master.key would be replaced silently (%v, %v)", has, err)
	}
}
