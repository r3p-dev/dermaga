package store_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/store"
)

// openAtSchema creates a database with migrations 0001…upTo applied, the way an older binary left it.
func openAtSchema(t *testing.T, dbPath string, upTo int) *sql.DB {
	t.Helper()
	entries, err := os.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range entries {
		if i >= upTo {
			break
		}
		body, err := os.ReadFile(filepath.Join("migrations", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(body)); err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, i+1); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func useBinaryVersion(t *testing.T, v string) {
	t.Helper()
	old := store.BinaryVersion
	store.BinaryVersion = v
	t.Cleanup(func() { store.BinaryVersion = old })
}

func TestBackupBeforeMigrationUPD2(t *testing.T) {
	useBinaryVersion(t, "v9.9.9")
	dbPath := filepath.Join(t.TempDir(), "dermaga.db")
	raw := openAtSchema(t, dbPath, 6)
	// Held open, so this row lives only in the WAL: a plain file copy of dermaga.db would miss it.
	if _, err := raw.Exec(`INSERT INTO settings (key, value) VALUES ('only-in-wal', 'yes')`); err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := os.Stat(dbPath + "-wal"); err != nil {
		t.Fatalf("expected a WAL file next to the database: %v", err)
	}

	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer s.Close()

	backup := store.BackupPath(dbPath, "v9.9.9")
	schema, err := store.CheckBackup(backup)
	if err != nil {
		t.Fatalf("backup does not pass the check: %v", err)
	}
	if schema != 6 {
		t.Fatalf("backup schema = %d, want 6 (the schema before migrating)", schema)
	}
	b, err := sql.Open("sqlite", "file:"+backup+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var v string
	if err := b.QueryRow(`SELECT value FROM settings WHERE key = 'only-in-wal'`).Scan(&v); err != nil || v != "yes" {
		t.Fatalf("backup lacks the row from the WAL: %q, %v", v, err)
	}
	if info, _ := os.Stat(backup); info.Mode().Perm() != 0600 {
		t.Fatalf("backup mode = %v, want 0600", info.Mode().Perm())
	}
	if ver, _ := s.CurrentVersion(context.Background()); ver != 11 {
		t.Fatalf("database not migrated: schema %d", ver)
	}
}

func TestNoBackupWithoutPendingMigration(t *testing.T) {
	useBinaryVersion(t, "v9.9.9")
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "dermaga.db")
	for range 2 { // fresh database, then a re-open with nothing pending
		s, err := store.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		_ = s.Close()
	}
	matches, _ := filepath.Glob(dbPath + ".before-*")
	if len(matches) != 0 {
		t.Fatalf("unexpected backups: %v", matches)
	}
}

func TestBackupFailureRefusesMigration(t *testing.T) {
	useBinaryVersion(t, "v9.9.9")
	dbPath := filepath.Join(t.TempDir(), "dermaga.db")
	openAtSchema(t, dbPath, 6).Close()
	// A directory where the temporary backup goes makes VACUUM INTO fail.
	trap := store.BackupPath(dbPath, "v9.9.9") + ".tmp"
	if err := os.MkdirAll(filepath.Join(trap, "keep"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(dbPath); err == nil || !strings.Contains(err.Error(), "backing up the database") {
		t.Fatalf("expected the migration to be refused without a backup, got %v", err)
	}
	if schema, err := store.CheckBackup(dbPath); err != nil || schema != 6 {
		t.Fatalf("database must stay at schema 6, got %d (%v)", schema, err)
	}
}

func TestBackupRetentionKeepsThree(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "dermaga.db")
	for i, v := range []string{"v0.1.0", "v0.2.0", "v0.3.0", "v0.4.0"} {
		useBinaryVersion(t, v)
		openAtSchema(t, dbPath, 6).Close()
		if i > 0 { // undo the last migration so the next Open has one pending
			db, _ := sql.Open("sqlite", dbPath)
			_, _ = db.Exec(`DELETE FROM schema_migrations WHERE version = 7`)
			_ = db.Close()
		}
		s, err := store.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		_ = s.Close()
		mt := time.Now().Add(time.Duration(i-10) * time.Minute)
		_ = os.Chtimes(store.BackupPath(dbPath, v), mt, mt)
		_ = os.Remove(dbPath) // the next round starts from a schema-6 database again
		_ = os.Remove(dbPath + "-wal")
		_ = os.Remove(dbPath + "-shm")
	}
	matches, _ := filepath.Glob(dbPath + ".before-*")
	if len(matches) != 3 {
		t.Fatalf("want 3 backups, got %v", matches)
	}
	if _, err := os.Stat(store.BackupPath(dbPath, "v0.1.0")); !os.IsNotExist(err) {
		t.Fatalf("the oldest backup should be gone: %v", err)
	}
}

func TestRestoreBackupReplacesDatabase(t *testing.T) {
	useBinaryVersion(t, "v9.9.9")
	dbPath := filepath.Join(t.TempDir(), "dermaga.db")
	openAtSchema(t, dbPath, 6).Close()
	s, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(context.Background(), "written-after-update", "x"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	if err := store.RestoreBackup(store.BackupPath(dbPath, "v9.9.9"), dbPath); err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	if schema, err := store.CheckBackup(dbPath); err != nil || schema != 6 {
		t.Fatalf("restored database: schema %d, %v", schema, err)
	}
	for _, f := range []string{dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatalf("%s must be removed with the restore: %v", f, err)
		}
	}
	if _, err := store.CheckBackup(store.BackupPath(dbPath, "v9.9.9")); err != nil {
		t.Fatalf("the backup itself must stay usable: %v", err)
	}
}

func TestRestoreBackupRefusesBrokenFile(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "dermaga.db")
	openAtSchema(t, dbPath, 7).Close()
	bad := filepath.Join(dir, "dermaga.db.before-v1")
	if err := os.WriteFile(bad, []byte("not a database"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.RestoreBackup(bad, dbPath); err == nil {
		t.Fatal("a broken backup must be refused")
	}
	if schema, err := store.CheckBackup(dbPath); err != nil || schema != 7 {
		t.Fatalf("database must be untouched: %d, %v", schema, err)
	}
}
