package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"dermaga/internal/name"
)

// EnginePostgres is the only database engine of 0.15.0 (DB-1).
const EnginePostgres = "postgres"

// Desired states of a database (DB-9).
const (
	DatabaseRunning = "running"
	DatabaseStopped = "stopped"
)

var (
	// ErrNameTaken is returned when an app or a database already has the name (DB-3).
	ErrNameTaken = errors.New("another part of this project already has this name")
	// ErrVolumeExists is returned when the volume a new database needs already exists (DB-3).
	ErrVolumeExists = errors.New("volume already exists")
	// ErrVolumeOfDatabase is returned when attaching or deleting the data volume of a database (DB-3).
	ErrVolumeOfDatabase = errors.New("volume holds the data of database")
	// ErrDatabaseLinked is returned when deleting a database that apps are linked to (DB-9).
	ErrDatabaseLinked = errors.New("database is linked to")
	// ErrOtherProject is returned when linking an app to a database of another project (DB-6, NET-1).
	ErrOtherProject = errors.New("an app can only use a database of its own project, because each project has its own network")
	// ErrEngineLinked is returned when an app already has a database of the same engine (DB-6).
	ErrEngineLinked = errors.New("app is already linked to")
)

// Database is one managed database container and its data volume (DB-1..DB-9).
type Database struct {
	ID                   string
	EnvironmentID        string
	ProjectID            string
	ProjectName          string
	Name                 string // shown, and its address inside the project (NET-1)
	UnitName             name.DatabaseUnit
	DisplayName          string // Name, with the project behind it when another project has that name too
	ProjectNetwork       string // how far its project is on its way to its own network (NET-1)
	WebName              bool   // see App.WebName
	Engine               string
	Version              string
	MajorVersion         int
	ImageRef             string
	ImageDigest          string
	IsCustomImage        bool
	VolumeID             string
	VolumeName           string
	MountPath            string
	DesiredState         string
	CredentialsEncrypted string
	EnvEncrypted         string
	MemoryLimit          string
	CPULimit             string
	PidsLimit            int
	CacheMemory          string // shared_buffers; "" = PostgreSQL's default
	MaxConnections       int    // 0 = PostgreSQL's default
	LocalPort            int    // on 127.0.0.1 of the server; 0 = closed
	LastError            string
	CreatedAt            string
	UpdatedAt            string
}

// LinkedApp names an app linked to a database (DB-6).
type LinkedApp struct {
	ID   string
	Name string
}

var databaseSelect = `
	SELECT d.id, d.environment_id, p.id, p.name, d.shown_name, d.name, p.network, d.web_name, ` + nameSQL("d", "p.name") + `, d.engine, d.version, d.major_version,
		d.image_ref, d.image_digest, d.is_custom_image, d.volume_id, v.name, d.mount_path, d.desired_state,
		d.credentials_encrypted, d.env_encrypted, d.memory_limit, d.cpu_limit, d.pids_limit,
		d.cache_memory, d.max_connections, d.local_port, d.last_error,
		d.created_at, d.updated_at
	FROM databases d
	JOIN environments e ON e.id = d.environment_id
	JOIN projects p ON p.id = e.project_id
	JOIN volumes v ON v.id = d.volume_id `

func scanDatabase(row rowScanner) (*Database, error) {
	var d Database
	err := row.Scan(&d.ID, &d.EnvironmentID, &d.ProjectID, &d.ProjectName, &d.Name, &d.UnitName, &d.ProjectNetwork, &d.WebName, &d.DisplayName, &d.Engine, &d.Version, &d.MajorVersion,
		&d.ImageRef, &d.ImageDigest, &d.IsCustomImage, &d.VolumeID, &d.VolumeName, &d.MountPath, &d.DesiredState,
		&d.CredentialsEncrypted, &d.EnvEncrypted, &d.MemoryLimit, &d.CPULimit, &d.PidsLimit,
		&d.CacheMemory, &d.MaxConnections, &d.LocalPort, &d.LastError,
		&d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning database: %w", err)
	}
	return &d, nil
}

// CreateDatabase inserts a database and its data volume in one transaction, refusing a name an app
// or a database already has and a volume name that exists (DB-3).
func (s *Store) CreateDatabase(ctx context.Context, d *Database) error {
	now := time.Now().UTC().Format(time.RFC3339)
	d.CreatedAt, d.UpdatedAt = now, now
	if d.UnitName == "" {
		d.UnitName = name.DatabaseUnit(d.Name)
	}
	if err := s.NameTaken(ctx, d.EnvironmentID, d.Name); err != nil {
		return err // before the volume, which would say something else
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `INSERT INTO volumes (id, name, created_at) VALUES (?, ?, ?)`, d.VolumeID, d.VolumeName, now); err != nil {
		if !isUniqueConstraintErr(err) {
			return fmt.Errorf("creating data volume: %w", err)
		}
		// the volume of an existing database says "name taken", a kept volume says so itself
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM databases WHERE name = ?`, d.UnitName).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrNameTaken
		}
		return fmt.Errorf("%w: %s", ErrVolumeExists, d.VolumeName)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO databases (id, environment_id, name, engine, version, major_version, image_ref, image_digest,
			is_custom_image, volume_id, mount_path, desired_state, credentials_encrypted, env_encrypted,
			memory_limit, cpu_limit, pids_limit, created_at, updated_at, shown_name, web_name)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.EnvironmentID, d.UnitName, d.Engine, d.Version, d.MajorVersion, d.ImageRef, d.ImageDigest,
		d.IsCustomImage, d.VolumeID, d.MountPath, d.DesiredState, d.CredentialsEncrypted, d.EnvEncrypted,
		d.MemoryLimit, d.CPULimit, d.PidsLimit, now, now, d.Name, d.WebName); err != nil {
		if isUniqueConstraintErr(err) {
			return ErrNameTaken
		}
		return fmt.Errorf("creating database: %w", err)
	}
	var apps int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM apps WHERE environment_id = ? AND (shown_name = ? OR unit_name = ?)`, d.EnvironmentID, d.Name, d.Name).Scan(&apps); err != nil {
		return err
	}
	if apps > 0 {
		return ErrNameTaken
	}
	if err := refuseNameInWeb(ctx, tx, d.EnvironmentID, d.Name, ""); err != nil {
		return err
	}
	return tx.Commit()
}

// GetDatabase returns one database.
func (s *Store) GetDatabase(ctx context.Context, id string) (*Database, error) {
	return scanDatabase(s.db.QueryRowContext(ctx, databaseSelect+`WHERE d.id = ?`, id))
}

// ListDatabases returns every database ordered by name.
func (s *Store) ListDatabases(ctx context.Context) ([]Database, error) {
	return s.queryDatabases(ctx, `ORDER BY d.shown_name, p.name`)
}

// ListDatabasesByProject returns a project's databases ordered by name.
func (s *Store) ListDatabasesByProject(ctx context.Context, projectID string) ([]Database, error) {
	return s.queryDatabases(ctx, `WHERE p.id = ? ORDER BY d.shown_name`, projectID)
}

// ListDatabasesByApp returns the databases an app is linked to (DB-6).
func (s *Store) ListDatabasesByApp(ctx context.Context, appID string) ([]Database, error) {
	return s.queryDatabases(ctx, `JOIN app_database_links l ON l.database_id = d.id WHERE l.app_id = ? ORDER BY d.engine`, appID)
}

func (s *Store) queryDatabases(ctx context.Context, tail string, args ...any) ([]Database, error) {
	rows, err := s.db.QueryContext(ctx, databaseSelect+tail, args...)
	if err != nil {
		return nil, fmt.Errorf("listing databases: %w", err)
	}
	defer rows.Close()
	var out []Database
	for rows.Next() {
		d, err := scanDatabase(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (s *Store) updateDatabase(ctx context.Context, id, set string, args ...any) error {
	args = append(args, time.Now().UTC().Format(time.RFC3339), id)
	res, err := s.db.ExecContext(ctx, `UPDATE databases SET `+set+`, updated_at = ? WHERE id = ?`, args...)
	if err != nil {
		return fmt.Errorf("updating database: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetDatabaseDesiredState records whether a database should run (DB-9).
func (s *Store) SetDatabaseDesiredState(ctx context.Context, id, state string) error {
	return s.updateDatabase(ctx, id, `desired_state = ?`, state)
}

// SetDatabaseError records why the last operation failed; "" clears it.
func (s *Store) SetDatabaseError(ctx context.Context, id, msg string) error {
	return s.updateDatabase(ctx, id, `last_error = ?`, msg)
}

// SetDatabaseSettings stores the image, limits and local port a database now runs with (DB-5, DB-8).
func (s *Store) SetDatabaseSettings(ctx context.Context, d *Database) error {
	return s.updateDatabase(ctx, d.ID, `image_ref = ?, image_digest = ?, is_custom_image = ?, memory_limit = ?,
		cpu_limit = ?, pids_limit = ?, cache_memory = ?, max_connections = ?, local_port = ?`,
		d.ImageRef, d.ImageDigest, d.IsCustomImage, d.MemoryLimit, d.CPULimit, d.PidsLimit, d.CacheMemory, d.MaxConnections, d.LocalPort)
}

// SetDatabaseCredentials stores a database's credentials together with the env versions that carry its
// password, so what a release starts with always fits the database (DB-13).
func (s *Store) SetDatabaseCredentials(ctx context.Context, id, sealed string, envVersions map[string]string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE databases SET credentials_encrypted = ?, updated_at = ? WHERE id = ?`, sealed, time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return fmt.Errorf("updating credentials: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	for env, v := range envVersions {
		if _, err := tx.ExecContext(ctx, `UPDATE env_versions SET env_encrypted = ? WHERE id = ?`, v, env); err != nil {
			return fmt.Errorf("updating env version: %w", err)
		}
	}
	return tx.Commit()
}

// ListEnvVersions returns the env versions of every app.
func (s *Store) ListEnvVersions(ctx context.Context) ([]EnvVersion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, app_id, version, env_encrypted, created_at FROM env_versions`)
	if err != nil {
		return nil, fmt.Errorf("listing env versions: %w", err)
	}
	defer rows.Close()
	var out []EnvVersion
	for rows.Next() {
		var v EnvVersion
		if err := rows.Scan(&v.ID, &v.AppID, &v.Version, &v.EnvEncrypted, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SetDatabaseEnv changes the extra runtime variables used from the next start (DB-5).
func (s *Store) SetDatabaseEnv(ctx context.Context, id, sealed string) error {
	return s.updateDatabase(ctx, id, `env_encrypted = ?`, sealed)
}

// DeleteDatabase removes a database no app is linked to; its volume row stays (DB-9).
func (s *Store) DeleteDatabase(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	apps, err := linkedApps(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(apps) > 0 {
		return fmt.Errorf("%w %s", ErrDatabaseLinked, AppNames(apps))
	}
	if err := refuseReferenced(ctx, tx, RefTargetDatabase, id); err != nil { // APP-13
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM databases WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting database: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// LinkDatabase links an app to a database; an app has at most one database per engine (DB-6).
func (s *Store) LinkDatabase(ctx context.Context, appID, databaseID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var apart int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM apps a, databases d WHERE a.id = ? AND d.id = ?
		AND a.environment_id != d.environment_id`, appID, databaseID).Scan(&apart); err != nil {
		return err
	}
	if apart > 0 {
		return ErrOtherProject
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO app_database_links (app_id, database_id, engine)
		SELECT a.id, d.id, d.engine FROM apps a, databases d WHERE a.id = ? AND d.id = ?`, appID, databaseID)
	if isUniqueConstraintErr(err) {
		var linked string
		if err := tx.QueryRowContext(ctx, `
			SELECT d.shown_name FROM app_database_links l JOIN databases d ON d.id = l.database_id
			WHERE l.app_id = ? AND l.engine = (SELECT engine FROM databases WHERE id = ?)`, appID, databaseID).Scan(&linked); err != nil {
			return err
		}
		return fmt.Errorf("%w %s", ErrEngineLinked, linked)
	}
	if err != nil {
		return fmt.Errorf("linking database: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// UnlinkDatabase removes a link (DB-6).
func (s *Store) UnlinkDatabase(ctx context.Context, appID, databaseID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM app_database_links WHERE app_id = ? AND database_id = ?`, appID, databaseID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListLinkedApps returns the apps linked to a database (DB-9).
func (s *Store) ListLinkedApps(ctx context.Context, databaseID string) ([]LinkedApp, error) {
	return linkedApps(ctx, s.db, databaseID)
}

func linkedApps(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, databaseID string) ([]LinkedApp, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT a.id, a.shown_name FROM app_database_links l JOIN apps a ON a.id = l.app_id
		WHERE l.database_id = ? ORDER BY a.shown_name`, databaseID)
	if err != nil {
		return nil, fmt.Errorf("listing linked apps: %w", err)
	}
	defer rows.Close()
	var out []LinkedApp
	for rows.Next() {
		var a LinkedApp
		if err := rows.Scan(&a.ID, &a.Name); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AppNames joins the names of linked apps for a message.
func AppNames(apps []LinkedApp) string {
	names := make([]string, len(apps))
	for i, a := range apps {
		names[i] = a.Name
	}
	return strings.Join(names, ", ")
}

func databaseOfVolume(ctx context.Context, q execQuerier, volumeID string) error {
	var dbName string
	err := q.QueryRowContext(ctx, `SELECT shown_name FROM databases WHERE volume_id = ?`, volumeID).Scan(&dbName)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%w %s", ErrVolumeOfDatabase, dbName)
}
