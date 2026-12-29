package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// BinaryVersion names the backup taken before this binary migrates the database; main sets it
// from the build version. A binary always migrates to its newest schema on open, so the backup
// named after the running version holds exactly the schema the previous binary used (UPD-3).
var BinaryVersion = "dev"

const keepBackups = 3

var safeVersion = regexp.MustCompile(`^[0-9A-Za-z.+_-]{1,64}$`)

// BackupPath is where the backup taken before version migrates the database at dbPath lives.
func BackupPath(dbPath, version string) string {
	if !safeVersion.MatchString(version) {
		version = "unknown"
	}
	return dbPath + ".before-" + version
}

// backupBeforeMigration writes a consistent copy with VACUUM INTO (it reads through the WAL,
// unlike a file copy of an open database), proves it, then drops all but the newest backups.
func (s *Store) backupBeforeMigration() error {
	target := BackupPath(s.path, BinaryVersion)
	tmp := target + ".tmp"
	_ = os.Remove(tmp)
	if _, err := s.db.Exec(`VACUUM INTO ?`, tmp); err != nil {
		return fmt.Errorf("backing up the database to %s: %w", tmp, err)
	}
	if err := os.Chmod(tmp, 0600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("backing up the database: %w", err)
	}
	if _, err := CheckBackup(tmp); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("backing up the database: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("backing up the database: %w", err)
	}
	pruneBackups(s.path)
	return nil
}

func pruneBackups(dbPath string) {
	matches, _ := filepath.Glob(dbPath + ".before-*")
	var files []string
	for _, m := range matches {
		if filepath.Ext(m) != ".tmp" {
			files = append(files, m)
		}
	}
	if len(files) <= keepBackups {
		return
	}
	mtime := func(p string) int64 {
		if info, err := os.Stat(p); err == nil {
			return info.ModTime().UnixNano()
		}
		return 0
	}
	sort.Slice(files, func(i, j int) bool { return mtime(files[i]) > mtime(files[j]) })
	for _, old := range files[keepBackups:] {
		_ = os.Remove(old)
	}
}

// CheckBackup opens a database file read-only, runs integrity_check and returns its schema version.
func CheckBackup(path string) (int, error) {
	if _, err := os.Stat(path); err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var result string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&result); err != nil {
		return 0, fmt.Errorf("integrity check of %s: %w", path, err)
	}
	if result != "ok" {
		return 0, fmt.Errorf("integrity check of %s: %s", path, result)
	}
	var schema sql.NullInt64
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&schema); err != nil {
		return 0, fmt.Errorf("reading the schema of %s: %w", path, err)
	}
	if !schema.Valid {
		return 0, errors.New("no schema version in " + path)
	}
	return int(schema.Int64), nil
}

// RestoreBackup replaces the database at dbPath with a proven copy of backup. The daemon must be
// stopped: the old WAL and shared-memory files are removed so SQLite does not replay them.
func RestoreBackup(backup, dbPath string) error {
	if _, err := CheckBackup(backup); err != nil {
		return fmt.Errorf("refusing to restore %s: %w", backup, err)
	}
	data, err := os.ReadFile(backup)
	if err != nil {
		return err
	}
	tmp := dbPath + ".restore.tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	for _, side := range []string{dbPath + "-wal", dbPath + "-shm"} {
		if err := os.Remove(side); err != nil && !os.IsNotExist(err) {
			_ = os.Remove(tmp)
			return fmt.Errorf("removing %s: %w", side, err)
		}
	}
	if err := os.Rename(tmp, dbPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if d, err := os.Open(filepath.Dir(dbPath)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// SchemaVersion reads the schema version of the database at path without migrating it (the daemon
// must be stopped, so a WAL left by a crash is replayed by this open).
func SchemaVersion(path string) (int, error) {
	if _, err := os.Stat(path); err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var schema sql.NullInt64
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&schema); err != nil {
		return 0, fmt.Errorf("reading the schema of %s: %w", path, err)
	}
	return int(schema.Int64), nil
}

// ReadSettings reads settings from the database at path read-only, without migrations, for the
// installer (INST-14). A missing database or key yields no entry.
func ReadSettings(path string, keys ...string) (map[string]string, error) {
	out := map[string]string{}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	for _, k := range keys {
		var v string
		switch err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, k).Scan(&v); {
		case err == nil:
			out[k] = v
		case errors.Is(err, sql.ErrNoRows):
		default:
			return nil, fmt.Errorf("reading %s from %s: %w", k, path, err)
		}
	}
	return out, nil
}

// ReadDomainOwner returns the name of the app that serves domain ("" if none), read-only like
// ReadSettings, so the installer can refuse a panel domain before it changes anything (INST-13).
func ReadDomainOwner(path, domain string) (string, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return "", err
	}
	defer db.Close()
	var name string
	find := func(column string) error {
		return db.QueryRow(`SELECT a.`+column+` FROM domains d JOIN apps a ON a.id = d.app_id WHERE d.domain = ?`, strings.ToLower(domain)).Scan(&name)
	}
	err = find("shown_name")
	if err != nil && strings.Contains(err.Error(), "no such column") { // from before migration 0023
		err = find("name")
	}
	switch {
	case err == nil, errors.Is(err, sql.ErrNoRows):
		return name, nil
	default:
		return "", fmt.Errorf("reading the owner of %s from %s: %w", domain, path, err)
	}
}
