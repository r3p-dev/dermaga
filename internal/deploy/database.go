package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/host"
	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

// DatabasePort is the port PostgreSQL listens on inside network web.
const DatabasePort = 5432

// DefaultPostgresVersion is the version offered first (DB-1).
const DefaultPostgresVersion = "18"

// PostgresVersion is a built-in version with its image, pinned by multi-arch index digest (docs/DEPENDENCIES.md §3).
type PostgresVersion struct{ Version, Image string }

// PostgresVersions lists the built-in versions, newest first (DB-1).
var PostgresVersions = []PostgresVersion{
	{"19", "docker.io/library/postgres:19@sha256:ffa9a6909478743bc0d0ad74a0540bba05b2986730665aa4ad8b092ec0422553"},
	{"18", "docker.io/library/postgres:18@sha256:768da55bc59463b98ff61568830df30af8bd092a37cd58b96de65ce3ceb8b2a1"},
	{"17", "docker.io/library/postgres:17@sha256:2c8b5bd9fc09bfde001dd6a6f7cd19294a20be098d555b64c945a1de8a233a49"},
	{"16", "docker.io/library/postgres:16@sha256:a58e0deb74f7f4e9241cabc21dc18b9ba9d1e6d311fe099edbfd52fc8692c811"},
}

// PostgresImageRef returns the pinned image of a built-in version, "" for an unknown one.
func PostgresImageRef(version string) string {
	for _, v := range PostgresVersions {
		if v.Version == version {
			return v.Image
		}
	}
	return ""
}

var (
	// ErrDatabaseNotRunning refuses work that needs a running database (DB-7, DB-8).
	ErrDatabaseNotRunning = errors.New("the database is not running; start it first")
	// ErrMajorVersion refuses an image with another PG_MAJOR (DB-8).
	ErrMajorVersion = errors.New("another major version cannot use this data; create a new database and restore a dump there")
)

// Kinds of database work that hold the database's lock (keyed by its ID, like an app's lock).
const (
	LockDBCreate  = "creating"
	LockDBStart   = "starting"
	LockDBStop    = "stopping"
	LockDBRestart = "restarting"
	LockDBRefresh = "updating"
	LockDBDelete  = "deleting"
	LockDBDump    = "dumping"
	LockDBRestore = "restoring"
	LockDBLink    = "linking"
	LockDBChange  = "changing"
	LockDBSecret  = "password"
	LockDBFiles   = "copying"
)

var databaseWork = map[string]string{
	LockDBCreate:  "being created",
	LockDBStart:   "starting",
	LockDBStop:    "stopping",
	LockDBRestart: "restarting",
	LockDBRefresh: "moving to a new image",
	LockDBDelete:  "being deleted",
	LockDBDump:    "being dumped",
	LockDBRestore: "being restored from a dump",
	LockDBLink:    "being linked or unlinked",
	LockDBChange:  "getting its new settings",
	LockDBSecret:  "getting its new password",
	LockDBFiles:   "being copied",
	LockNetwork:   "moving to the network of its project",
}

// DatabaseOperation returns the Lock* kind of the work running on a database, "" when idle.
func (e *Engine) DatabaseOperation(databaseID string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lockHolders[databaseID]
}

// ---- credentials ----

const (
	databaseCredentialsColumn = "databases.credentials_encrypted"
	databaseEnvColumn         = "databases.env_encrypted"
	// databasePasswordEnv carries the password to `podman secret create --env`; never an argument.
	databasePasswordEnv = "DERMAGA_DB_PASSWORD"
)

// DatabaseCredentials are the generated login of a database (DB-3).
type DatabaseCredentials struct{ Username, Password, Database string }

// URL returns the connection string apps get. Every part is URL-safe: names pass
// quadlet.ValidateDatabaseIdent and the password is hex.
func (c DatabaseCredentials) URL(db name.DatabaseUnit) string {
	u := url.URL{
		Scheme: "postgresql",
		User:   url.UserPassword(c.Username, c.Password),
		Host:   name.DatabaseContainerName(db) + ":" + strconv.Itoa(DatabasePort),
		Path:   "/" + c.Database,
	}
	return u.String()
}

// OpenDatabaseCredentials decrypts a database's credentials (DB-4).
func OpenDatabaseCredentials(masterKey []byte, db *store.Database) (DatabaseCredentials, error) {
	m, err := OpenEnvMap(masterKey, databaseCredentialsColumn, db.CredentialsEncrypted)
	if err != nil {
		return DatabaseCredentials{}, err
	}
	c := DatabaseCredentials{Username: m["username"], Password: m["password"], Database: m["database"]}
	if c.Password == "" {
		return c, fmt.Errorf("database %s has no stored password", db.Name)
	}
	return c, nil
}

// OpenDatabaseEnv decrypts a database's extra runtime variables (DB-5).
func OpenDatabaseEnv(masterKey []byte, db *store.Database) (map[string]string, error) {
	return OpenEnvMap(masterKey, databaseEnvColumn, db.EnvEncrypted)
}

// SealDatabaseEnv validates and encrypts extra runtime variables, refusing names the image uses for its setup (DB-5).
func SealDatabaseEnv(masterKey []byte, vars map[string]string) (string, error) {
	for k := range vars {
		if up := strings.ToUpper(k); strings.HasPrefix(up, "POSTGRES_") || strings.HasPrefix(up, "PG") {
			return "", fmt.Errorf("%s is set by dermaga: names starting with POSTGRES_ or PG are not allowed here", k)
		}
	}
	if _, err := FormatEnvFile(vars); err != nil {
		return "", err
	}
	return SealEnvMap(masterKey, databaseEnvColumn, vars)
}

// ---- host files, shared with the startup reconciler ----

// RenderDatabaseUnit renders the Quadlet unit a database's row describes.
func RenderDatabaseUnit(masterKey []byte, envDir string, db *store.Database) ([]byte, error) {
	cred, err := OpenDatabaseCredentials(masterKey, db)
	if err != nil {
		return nil, err
	}
	envFile := ""
	if db.EnvEncrypted != "" {
		envFile = quadlet.DatabaseEnvFilePath(envDir, db.UnitName)
	}
	var cache int64
	if db.CacheMemory != "" {
		if cache, err = parseMemory(db.CacheMemory); err != nil {
			return nil, err
		}
	}
	return quadlet.RenderDatabase(quadlet.DatabaseSpec{
		CacheBytes:     cache,
		MaxConnections: db.MaxConnections,
		LocalPort:      db.LocalPort,
		Name:           db.UnitName,
		Networks:       DatabaseNetworks(db),
		Image:          db.ImageRef + "@" + db.ImageDigest,
		MountPath:      db.MountPath,
		DBName:         cred.Database,
		Username:       cred.Username,
		EnvFile:        envFile,
		Limits:         quadlet.Limits{Memory: db.MemoryLimit, CPUs: db.CPULimit, PidsLimit: db.PidsLimit},
		Autostart:      db.DesiredState == store.DatabaseRunning,
	})
}

// WriteDatabaseEnvFile writes a database's extra variables, or removes the file when it has none.
func WriteDatabaseEnvFile(h host.Host, masterKey []byte, envDir string, db *store.Database) error {
	path := quadlet.DatabaseEnvFilePath(envDir, db.UnitName)
	if db.EnvEncrypted == "" {
		_ = h.Remove(path)
		return nil
	}
	vars, err := OpenDatabaseEnv(masterKey, db)
	if err != nil {
		return err
	}
	data, err := FormatEnvFile(vars)
	if err != nil {
		return err
	}
	if err := h.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("creating the database env folder: %w", err)
	}
	if err := h.WriteFileAtomic(path, data, 0600); err != nil {
		return fmt.Errorf("writing the env file of database %s: %w", db.Name, err)
	}
	return nil
}

// CreateDatabaseSecret stores the password as a Podman secret, replacing an existing one. The value
// travels in the child's environment, never in an argument (DEC-56).
func CreateDatabaseSecret(ctx context.Context, h host.Host, masterKey []byte, db *store.Database) error {
	cred, err := OpenDatabaseCredentials(masterKey, db)
	if err != nil {
		return err
	}
	if _, err := h.RunCommandWithEnv(ctx, []string{databasePasswordEnv + "=" + cred.Password},
		"podman", "secret", "create", "--replace", "--env", name.DatabaseSecretName(db.UnitName), databasePasswordEnv); err != nil {
		return fmt.Errorf("storing the password of database %s as a Podman secret: %w", db.Name, err)
	}
	return nil
}

// DatabaseSecretExists reports whether the Podman secret of a database exists.
func DatabaseSecretExists(ctx context.Context, h host.Host, db name.DatabaseUnit) bool {
	_, err := h.RunCommand(ctx, "podman", "secret", "exists", name.DatabaseSecretName(db))
	return err == nil
}

// ---- lifecycle ----

// NewDatabase is a validated request to create a database (DB-2, DB-3).
type NewDatabase struct {
	EnvironmentID string
	ProjectID     string
	Name          string
	Image         PostgresImage
	IsCustomImage bool
	DBName        string
	Username      string
}

// CreateDatabase stores a new database with generated credentials and starts it in the background.
func (e *Engine) CreateDatabase(ctx context.Context, req NewDatabase) (*store.Database, error) {
	sealed, err := SealEnvMap(e.cfg.MasterKey, databaseCredentialsColumn, map[string]string{
		"username": req.Username, "password": randomHex(32), "database": req.DBName,
	})
	if err != nil {
		return nil, err
	}
	free, err := e.store.FreeUnit(ctx, req.Name, name.MaxDatabaseNameLen)
	if err != nil {
		return nil, err
	}
	unit := name.DatabaseUnit(free)
	project, err := e.store.GetProject(ctx, req.ProjectID)
	if err != nil {
		return nil, err
	}
	db := &store.Database{
		ID:                   "db_" + randomHex(12),
		UnitName:             unit,
		ProjectID:            project.ID,
		ProjectName:          project.Name,
		ProjectNetwork:       project.Network,
		EnvironmentID:        req.EnvironmentID,
		Name:                 req.Name,
		Engine:               store.EnginePostgres,
		Version:              strconv.Itoa(req.Image.MajorVersion),
		MajorVersion:         req.Image.MajorVersion,
		ImageRef:             req.Image.ImageRef,
		ImageDigest:          req.Image.Digest,
		IsCustomImage:        req.IsCustomImage,
		VolumeID:             "vol_" + randomHex(12),
		VolumeName:           name.DatabaseVolumeName(unit),
		MountPath:            req.Image.MountPath,
		DesiredState:         store.DatabaseRunning,
		CredentialsEncrypted: sealed,
		MemoryLimit:          "512m",
		CPULimit:             "1.0",
		PidsLimit:            256,
	}
	if _, err := RenderDatabaseUnit(e.cfg.MasterKey, e.cfg.EnvDir, db); err != nil {
		return nil, err
	}
	// Data dermaga has no record of (e.g. after restoring an older store) would be adopted with its old password.
	if _, err := e.host.RunCommand(ctx, "podman", "volume", "exists", name.VolumePodmanName(db.VolumeName)); err == nil {
		if _, err := e.store.GetVolumeByName(ctx, db.VolumeName); errors.Is(err, store.ErrNotFound) {
			return nil, fmt.Errorf("%w: %s (only on the server; remove it there or choose another name)", store.ErrVolumeExists, name.VolumePodmanName(db.VolumeName))
		}
	}
	if err := e.tryLockApp(db.ID, LockDBCreate); err != nil {
		return nil, err
	}
	if err := e.store.CreateDatabase(ctx, db); err != nil {
		e.unlockApp(db.ID)
		return nil, err
	}
	created := *db // the background work changes db
	e.runDatabaseWork(db, "database_create", func(ctx context.Context) error {
		err := e.bringUpDatabase(ctx, db, "start")
		if err != nil {
			// It never worked: do not let systemd retry it at every boot. Start tries again.
			if stopErr := e.bringDownDatabase(ctx, db); stopErr != nil {
				return fmt.Errorf("%w; stopping it also failed: %v", err, stopErr)
			}
		}
		return err
	})
	return &created, nil
}

// StartDatabase, StopDatabase and RestartDatabase change a database's state in the background (DB-9).
func (e *Engine) StartDatabase(ctx context.Context, id string) error {
	return e.beginDatabaseWork(ctx, id, LockDBStart, "database_start", func(ctx context.Context, db *store.Database) error {
		if err := e.bringUpDatabase(ctx, db, "start"); err != nil {
			return err
		}
		return e.settlePassword(ctx, db)
	})
}

func (e *Engine) StopDatabase(ctx context.Context, id string) error {
	return e.beginDatabaseWork(ctx, id, LockDBStop, "database_stop", e.bringDownDatabase)
}

func (e *Engine) RestartDatabase(ctx context.Context, id string) error {
	return e.beginDatabaseWork(ctx, id, LockDBRestart, "database_restart", func(ctx context.Context, db *store.Database) error {
		if err := e.bringUpDatabase(ctx, db, "restart"); err != nil {
			return err
		}
		return e.settlePassword(ctx, db)
	})
}

// RefreshDatabaseImage recreates a running database on a new digest of its tag (DB-8).
func (e *Engine) RefreshDatabaseImage(ctx context.Context, id string, img PostgresImage) error {
	db, err := e.store.GetDatabase(ctx, id)
	if err != nil {
		return err
	}
	if img.MajorVersion != db.MajorVersion {
		return fmt.Errorf("%w (this database is PostgreSQL %d, the image is %d)", ErrMajorVersion, db.MajorVersion, img.MajorVersion)
	}
	if db.DesiredState != store.DatabaseRunning {
		return ErrDatabaseNotRunning
	}
	return e.changeDatabase(ctx, id, LockDBRefresh, "database_image_update", func(next *store.Database) error {
		next.ImageDigest = img.Digest
		return nil
	})
}

// DeleteDatabase stops and removes a database no app is linked to; its data volume stays unless
// deleteVolume (DB-9). The row goes last: after a crash midway the reconciler still knows the database.
func (e *Engine) DeleteDatabase(ctx context.Context, id string, deleteVolume bool) error {
	return e.beginDatabaseWork(ctx, id, LockDBDelete, "database_delete", func(ctx context.Context, db *store.Database) error {
		if err := e.bringDownDatabase(ctx, db); err != nil {
			return err
		}
		if err := e.host.Remove(filepath.Join(e.cfg.QuadletDir, name.DatabaseQuadletFilename(db.UnitName))); err != nil {
			return fmt.Errorf("removing the unit: %w", err)
		}
		_ = e.host.Remove(quadlet.DatabaseEnvFilePath(e.cfg.EnvDir, db.UnitName))
		if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
			return fmt.Errorf("systemd daemon-reload: %w", err)
		}
		if _, err := e.host.RunCommand(ctx, "podman", "secret", "rm", name.DatabaseSecretName(db.UnitName)); err != nil && DatabaseSecretExists(ctx, e.host, db.UnitName) {
			return fmt.Errorf("removing the password secret: %w", err)
		}
		if err := e.store.DeleteDatabase(ctx, db.ID); err != nil {
			return err
		}
		if e.cfg.PreRestoreDir != "" {
			_ = os.Remove(e.PreRestoreDumpPath(db.ID)) // DB-10: deleted with the database
		}
		e.removeDatabaseBackupTimer(ctx, db.ID)
		if u, err := e.store.ActiveUpload(ctx, store.UploadRestore, db.ID); err == nil {
			e.endUpload(ctx, u, store.UploadCancelled, "the database was deleted", "Removed the upload of "+u.FileName+": database "+db.Name+" was deleted", nil, map[string]any{"database_id": db.ID})
		}
		e.removeUnusedImage(ctx, db)
		if deleteVolume {
			return e.DeleteVolume(ctx, db.VolumeID)
		}
		return nil
	})
}

func (e *Engine) refuseLinked(ctx context.Context, databaseID string) error {
	apps, err := e.store.ListLinkedApps(ctx, databaseID)
	if err != nil {
		return err
	}
	if len(apps) > 0 {
		return fmt.Errorf("%w %s", store.ErrDatabaseLinked, store.AppNames(apps))
	}
	return e.store.RefuseReferenced(ctx, store.RefTargetDatabase, databaseID) // APP-13
}

// beginDatabaseWork takes the database's lock and runs fn in the background: pulls and stops outlast
// the panel's 15 s request limit (SEC-15).
func (e *Engine) beginDatabaseWork(ctx context.Context, id, kind, event string, fn func(context.Context, *store.Database) error) error {
	if err := e.tryLockApp(id, kind); err != nil {
		return err
	}
	db, err := e.store.GetDatabase(ctx, id) // read under the lock
	if err == nil && kind == LockDBDelete { // linking takes the same lock, so this stays true
		err = e.refuseLinked(ctx, id)
	}
	if err != nil {
		e.unlockApp(id)
		return err
	}
	e.runDatabaseWork(db, event, func(ctx context.Context) error { return fn(ctx, db) })
	return nil
}

// runDatabaseWork runs fn with the lock already held, records its outcome and releases the lock.
func (e *Engine) runDatabaseWork(db *store.Database, event string, fn func(context.Context) error) {
	ctx := e.baseCtx
	go func() {
		defer e.unlockApp(db.ID)
		_ = e.store.SetDatabaseError(ctx, db.ID, "")
		err := fn(ctx)
		what := strings.ReplaceAll(strings.TrimPrefix(event, "database_"), "_", " ")
		msg, outcome := fmt.Sprintf("Database %s: %s completed", db.Name, what), "completed"
		if err != nil {
			_ = e.store.SetDatabaseError(context.WithoutCancel(ctx), db.ID, err.Error())
			msg, outcome = fmt.Sprintf("Database %s: %s failed: %v", db.Name, what, err), "failed"
		}
		e.auditDatabase(ctx, db, event, msg, map[string]any{"outcome": outcome})
	}()
}

func (e *Engine) auditDatabase(ctx context.Context, db *store.Database, event, msg string, details map[string]any) {
	details["database_id"], details["project_id"], details["name"] = db.ID, db.ProjectID, db.Name // the row may be gone when this is read
	_ = e.store.RecordAudit(context.WithoutCancel(ctx), "panel", "admin", event, msg, nil, details)
}

// removeUnusedImage removes db's image unless something still uses it: an image pulled by digest keeps
// a name, so `podman image prune` never takes it.
func (e *Engine) removeUnusedImage(ctx context.Context, db *store.Database) {
	ref := db.ImageRef + "@" + db.ImageDigest
	inUse, err := e.isImageInUse(ctx, "", 0, ref)
	e.noteImageCheck(err)
	if !inUse {
		_, _ = e.host.RunCommand(ctx, "podman", "rmi", "--ignore", ref)
	}
}

func (e *Engine) ensureDatabaseImage(ctx context.Context, db *store.Database) error {
	ref := db.ImageRef + "@" + db.ImageDigest
	if _, err := e.host.RunCommand(ctx, "podman", "image", "exists", ref); err == nil {
		return nil
	}
	return e.pullImageWithRetry(ctx, ref, db.ImageDigest, func(string) {})
}

// bringUpDatabase writes everything db needs on the host, starts or restarts it and waits until it
// answers. Changed limits and variables take effect here.
func (e *Engine) bringUpDatabase(ctx context.Context, db *store.Database, action string) error {
	if err := e.ensureDatabaseImage(ctx, db); err != nil {
		return err
	}
	if err := CreateDatabaseSecret(ctx, e.host, e.cfg.MasterKey, db); err != nil {
		return err
	}
	if err := WriteDatabaseEnvFile(e.host, e.cfg.MasterKey, e.cfg.EnvDir, db); err != nil {
		return err
	}
	if err := e.setDesiredState(ctx, db, store.DatabaseRunning); err != nil {
		return err
	}
	service := name.DatabaseServiceName(db.UnitName)
	// clears a start limit hit by an earlier crash loop, which would refuse this start
	_, _ = e.host.RunCommand(ctx, "systemctl", "--user", "reset-failed", service)
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", action, service); err != nil {
		return fmt.Errorf("starting the container: %w", err)
	}
	if err := e.waitDatabaseReady(ctx, db.UnitName); err != nil {
		return err
	}
	e.logSlowQueries(ctx, db)
	return nil
}

func (e *Engine) bringDownDatabase(ctx context.Context, db *store.Database) error {
	if err := e.setDesiredState(ctx, db, store.DatabaseStopped); err != nil {
		return err
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "stop", name.DatabaseServiceName(db.UnitName)); err != nil {
		return fmt.Errorf("stopping the container: %w", err)
	}
	return nil
}

// setDesiredState stores the state and writes the unit for it: only a running database starts at boot.
func (e *Engine) setDesiredState(ctx context.Context, db *store.Database, state string) error {
	db.DesiredState = state
	if err := e.store.SetDatabaseDesiredState(ctx, db.ID, state); err != nil {
		return err
	}
	unit, err := RenderDatabaseUnit(e.cfg.MasterKey, e.cfg.EnvDir, db)
	if err != nil {
		return err
	}
	volume, err := quadlet.RenderVolume(quadlet.VolumeSpec{VolumeName: db.VolumeName})
	if err != nil {
		return err
	}
	if err := e.ensureProjectNetwork(ctx, db.ProjectID); err != nil {
		return err
	}
	netFile, netUnit, err := ProjectNetworkUnit(db.ProjectID)
	if err != nil {
		return err
	}
	unitName, volumeFile := name.DatabaseQuadletFilename(db.UnitName), name.VolumeQuadletFilename(db.VolumeName)
	unitPath := filepath.Join(e.cfg.QuadletDir, unitName)
	if old, err := e.host.ReadFile(unitPath); err == nil && !quadlet.HasDatabaseMarker(string(old), db.UnitName) {
		return fmt.Errorf("%s exists without dermaga's marker and is not overwritten", unitName)
	}
	dryDir := filepath.Join(e.cfg.BuildsDir, ".dryrun-"+db.ID)
	defer func() { _ = e.host.RemoveAll(dryDir) }()
	if _, err := quadlet.NewDryRunValidator(e.host, "").ValidateUnitWithDeps(ctx, unitName, unit, map[string][]byte{volumeFile: volume, netFile: netUnit}, dryDir); err != nil {
		return fmt.Errorf("quadlet dry-run failed: %w", err)
	}
	if err := e.host.WriteFileAtomic(filepath.Join(e.cfg.QuadletDir, volumeFile), volume, 0644); err != nil {
		return fmt.Errorf("writing the volume unit: %w", err)
	}
	if err := e.host.WriteFileAtomic(unitPath, unit, 0644); err != nil {
		return fmt.Errorf("writing the unit: %w", err)
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return fmt.Errorf("systemd daemon-reload: %w", err)
	}
	return nil
}

// waitDatabaseReady polls over TCP: the official image's temporary setup server listens only on the
// Unix socket, so the socket answers too early (DEC-56).
func (e *Engine) waitDatabaseReady(ctx context.Context, db name.DatabaseUnit) error {
	ctx, cancel := context.WithTimeout(ctx, e.cfg.DatabaseReadyTimeout)
	defer cancel()
	for {
		if _, err := e.host.RunCommand(ctx, "podman", "exec", name.DatabaseContainerName(db),
			"pg_isready", "-h", "127.0.0.1", "-p", strconv.Itoa(DatabasePort), "-q"); err == nil {
			return nil
		}
		if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "is-failed", "--quiet", name.DatabaseServiceName(db)); err == nil {
			return errors.New("PostgreSQL stopped right after the start; the Logs tab shows why")
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("PostgreSQL did not answer within %s; the Logs tab shows why", e.cfg.DatabaseReadyTimeout)
		case <-time.After(e.cfg.ProbeInterval):
		}
	}
}

// DatabaseRuntimeStatus reads the live state of a database's container (DB-5).
func (e *Engine) DatabaseRuntimeStatus(ctx context.Context, db *store.Database) RuntimeStatus {
	return e.unitStatus(ctx, name.DatabaseServiceName(db.UnitName), name.DatabaseContainerName(db.UnitName), func() []string {
		return DatabaseSecretValues(e.cfg.MasterKey, db)
	})
}

// DatabaseSecretValues returns what must be masked in a database's logs.
func DatabaseSecretValues(masterKey []byte, db *store.Database) []string {
	var out []string
	if cred, err := OpenDatabaseCredentials(masterKey, db); err == nil {
		out = append(out, cred.Password)
	}
	vars, _ := OpenDatabaseEnv(masterKey, db)
	for _, v := range vars {
		out = append(out, v)
	}
	return out
}

// ---- links (DB-6) ----

// LinkDatabase links an app to a database; its variables reach the app with the next deploy.
func (e *Engine) LinkDatabase(ctx context.Context, appID, databaseID string) error {
	return e.withDatabaseLock(databaseID, func() error { return e.store.LinkDatabase(ctx, appID, databaseID) })
}

// UnlinkDatabase removes a link; the live release keeps its variables until the next deploy.
func (e *Engine) UnlinkDatabase(ctx context.Context, appID, databaseID string) error {
	return e.withDatabaseLock(databaseID, func() error { return e.store.UnlinkDatabase(ctx, appID, databaseID) })
}

func (e *Engine) withDatabaseLock(databaseID string, fn func() error) error {
	if err := e.tryLockApp(databaseID, LockDBLink); err != nil {
		return err
	}
	defer e.unlockApp(databaseID)
	return fn()
}

// DatabaseLinkVars names the variables a linked PostgreSQL database adds to an app.
var DatabaseLinkVars = []string{"DATABASE_URL", "PGHOST", "PGPORT", "PGUSER", "PGPASSWORD", "PGDATABASE"}

func databaseLinkEnv(masterKey []byte, db *store.Database) (map[string]string, error) {
	c, err := OpenDatabaseCredentials(masterKey, db)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"DATABASE_URL": c.URL(db.UnitName),
		"PGHOST":       name.DatabaseContainerName(db.UnitName),
		"PGPORT":       strconv.Itoa(DatabasePort),
		"PGUSER":       c.Username,
		"PGPASSWORD":   c.Password,
		"PGDATABASE":   c.Database,
	}, nil
}

// EffectiveEnv returns the runtime variables the app's next deploy gets: those of its linked database,
// overridden by its project's shared runtime variables (PRJ-7..PRJ-9), overridden by the user's own,
// and its resolved references (APP-13). The app owns a key in every scope: if the app defines KEY as
// build_time or as a reference, the project's KEY does not leak into the app's runtime either.
// linked is false when the app has no linked database, no reference, and no project runtime variable,
// so the release's env version is all it needs.
func (e *Engine) EffectiveEnv(ctx context.Context, app *store.App) (env map[string]string, linked bool, err error) {
	pv, err := e.loadProjectEnvVersion(ctx, app.ProjectID)
	if err != nil {
		return nil, false, err
	}
	return e.effectiveEnvWithProject(ctx, app, pv)
}

func (e *Engine) effectiveEnvWithProject(ctx context.Context, app *store.App, pv *store.ProjectEnvVersion) (env map[string]string, linked bool, err error) {
	own, err := OpenEnvMap(e.cfg.MasterKey, "env_encrypted", app.EnvEncrypted)
	if err != nil {
		return nil, false, err
	}
	ownBuild, err := OpenEnvMap(e.cfg.MasterKey, "build_env_encrypted", app.BuildEnvEncrypted)
	if err != nil {
		return nil, false, err
	}
	dbs, err := e.store.ListDatabasesByApp(ctx, app.ID)
	if err != nil {
		return nil, false, err
	}
	refs, err := e.store.ListEnvReferences(ctx, app.ID)
	if err != nil {
		return nil, false, err
	}
	var projectRT map[string]string
	if pv != nil {
		projectRT, err = OpenEnvMap(e.cfg.MasterKey, "project_env_encrypted", pv.EnvEncrypted)
		if err != nil {
			return nil, false, err
		}
	}
	if len(dbs)+len(refs)+len(projectRT) == 0 {
		return own, false, nil
	}

	appOwned := appOwnedEnvKeys(own, ownBuild, refs)
	env = make(map[string]string)
	for i := range dbs {
		vars, err := databaseLinkEnv(e.cfg.MasterKey, &dbs[i])
		if err != nil {
			return nil, false, err
		}
		maps.Copy(env, vars)
	}
	for k, v := range projectRT {
		if appOwned[k] {
			continue
		}
		env[k] = v
	}
	maps.Copy(env, own)
	for _, r := range refs {
		v, err := e.ResolveReference(ctx, r)
		if err != nil {
			return nil, false, fmt.Errorf("variable %s: %w", r.VarName, err)
		}
		env[r.VarName] = v
	}
	return env, true, nil
}

func (e *Engine) loadProjectEnvVersion(ctx context.Context, projectID string) (*store.ProjectEnvVersion, error) {
	if projectID == "" {
		return nil, nil
	}
	pv, err := e.store.GetProjectEnvVersion(ctx, projectID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return pv, nil
}

// EffectiveBuildEnv returns the build-time variables for a deployment: project build variables from
// projectEnvVersionID (frozen at Enqueue time), overridden by the app's own build variables. Any key
// owned by the app in ANY scope (runtime, build_time, or reference) blocks the project variable.
func (e *Engine) EffectiveBuildEnv(ctx context.Context, app *store.App, projectEnvVersionID *string) (map[string]string, error) {
	ownRT, err := OpenEnvMap(e.cfg.MasterKey, "env_encrypted", app.EnvEncrypted)
	if err != nil {
		return nil, err
	}
	ownBT, err := OpenEnvMap(e.cfg.MasterKey, "build_env_encrypted", app.BuildEnvEncrypted)
	if err != nil {
		return nil, err
	}
	refs, err := e.store.ListEnvReferences(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(ownBT))
	if projectEnvVersionID != nil && *projectEnvVersionID != "" {
		pv, err := e.store.GetProjectEnvVersionByID(ctx, *projectEnvVersionID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, fmt.Errorf("project environment version %s is missing; redeploy the app", *projectEnvVersionID)
		}
		if err != nil {
			return nil, err
		}
		if pv != nil {
			projBT, err := OpenEnvMap(e.cfg.MasterKey, "project_build_env_encrypted", pv.BuildEnvEncrypted)
			if err != nil {
				return nil, err
			}
			appOwned := appOwnedEnvKeys(ownRT, ownBT, refs)
			for k, v := range projBT {
				if appOwned[k] {
					continue
				}
				out[k] = v
			}
		}
	}
	maps.Copy(out, ownBT)
	return out, nil
}

func appOwnedEnvKeys(ownRT, ownBT map[string]string, refs []store.EnvReference) map[string]bool {
	owned := make(map[string]bool, len(ownRT)+len(ownBT)+len(refs))
	for k := range ownRT {
		owned[k] = true
	}
	for k := range ownBT {
		owned[k] = true
	}
	for _, r := range refs {
		owned[r.VarName] = true
	}
	return owned
}

// apart says whether two parts cannot reach each other. Projects that both still share web can (NET-1).
func apart(projectA, networkA, projectB, networkB string) bool {
	return projectA != projectB && (networkA != store.NetworkShared || networkB != store.NetworkShared)
}

// ResolveReference returns the current value of a variable reference (APP-13).
func (e *Engine) ResolveReference(ctx context.Context, r store.EnvReference) (string, error) {
	if r.TargetName == "" {
		return "", fmt.Errorf("it refers to a %s that no longer exists", r.TargetKind)
	}
	switch r.TargetKind {
	case store.RefTargetDatabase:
		db, err := e.store.GetDatabase(ctx, r.TargetID)
		if err != nil {
			return "", err
		}
		if from, err := e.store.GetApp(ctx, r.AppID); err != nil {
			return "", err
		} else if apart(from.ProjectID, from.ProjectNetwork, db.ProjectID, db.ProjectNetwork) {
			return "", fmt.Errorf("it refers to %s, which is in project %s; each project has its own network", db.Name, db.ProjectName)
		}
		c, err := OpenDatabaseCredentials(e.cfg.MasterKey, db)
		if err != nil {
			return "", err
		}
		return map[string]string{
			"host":     name.DatabaseContainerName(db.UnitName), // works with or without the NET-1 alias
			"port":     strconv.Itoa(DatabasePort),
			"user":     c.Username,
			"password": c.Password,
			"database": c.Database,
			"url":      c.URL(db.UnitName),
		}[r.Field], nil
	case store.RefTargetApp:
		target, err := e.store.GetApp(ctx, r.TargetID)
		if err != nil {
			return "", err
		}
		if from, err := e.store.GetApp(ctx, r.AppID); err != nil {
			return "", err
		} else if apart(from.ProjectID, from.ProjectNetwork, target.ProjectID, target.ProjectNetwork) {
			return "", fmt.Errorf("it refers to %s, which is in project %s now; each project has its own network", target.Name, target.ProjectName)
		}
		// The unit name never changes, so a release that keeps this value survives a rename (APP-17).
		host := string(target.UnitName)
		if name.AliasConflict(host) != "" {
			host = target.Name
		}
		if why := name.AliasConflict(host); why != "" {
			return "", fmt.Errorf("app %s has no internal address: %s", target.Name, why)
		}
		return map[string]string{
			"address": fmt.Sprintf("http://%s:%d", host, target.Port),
			"host":    host,
			"port":    strconv.Itoa(target.Port),
		}[r.Field], nil
	}
	return "", fmt.Errorf("unknown reference target %q", r.TargetKind)
}

// SecretValues returns the values of a release's environment to mask in logs. The host, port, user and
// database name of a link are no secrets, and masking "5432" or "app" would garble every log.
func SecretValues(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for k, v := range env {
		switch k {
		case "PGHOST", "PGPORT", "PGUSER", "PGDATABASE":
		default:
			out = append(out, v)
		}
	}
	return out
}

// releaseSecrets returns what to mask in a release's own logs: what it was started with.
func (e *Engine) releaseSecrets(ctx context.Context, dep *store.Deployment) []string {
	env, err := e.releaseEnv(ctx, dep)
	if err != nil {
		return nil
	}
	return SecretValues(env)
}

// AppLogSecrets returns what to mask in the runtime log of an app's live release: the app's current
// values, the project build values of the live release's recorded version, and the runtime values
// the release was started with, which include its database's password (DB-4).
func (e *Engine) AppLogSecrets(ctx context.Context, app *store.App, live *store.Deployment) []string {
	out := e.releaseSecrets(ctx, live)
	for column, sealed := range map[string]string{"env_encrypted": app.EnvEncrypted, "build_env_encrypted": app.BuildEnvEncrypted} {
		vars, _ := OpenEnvMap(e.cfg.MasterKey, column, sealed)
		for _, v := range vars {
			out = append(out, v)
		}
	}
	if live != nil && live.ProjectEnvVersionID != nil && *live.ProjectEnvVersionID != "" {
		if pv, err := e.store.GetProjectEnvVersionByID(ctx, *live.ProjectEnvVersionID); err == nil && pv != nil {
			if projRT, err := OpenEnvMap(e.cfg.MasterKey, "project_env_encrypted", pv.EnvEncrypted); err == nil {
				for _, v := range projRT {
					out = append(out, v)
				}
			}
			if projBT, err := OpenEnvMap(e.cfg.MasterKey, "project_build_env_encrypted", pv.BuildEnvEncrypted); err == nil {
				for _, v := range projBT {
					out = append(out, v)
				}
			}
		}
	}
	return out
}

// ---- dump (DB-7) ----

// DatabaseDumpTimeout bounds one dump.
const DatabaseDumpTimeout = 15 * time.Minute

const dumpApplicationName = "dermaga_dump"

// dumpSession ends the connection string of dermaga's own dumps, which are no slow queries of an app.
const dumpSession = " application_name=" + dumpApplicationName + " options='-c log_min_duration_statement=-1'"

// DumpDatabase streams a pg_dump custom-format file to w; nothing is written on the server. Holding the
// database's lock allows one dump at a time and no stop, update or deletion in between. pg_dump uses
// the local socket, which needs no password.
func (e *Engine) DumpDatabase(ctx context.Context, id string, w io.Writer) error {
	if err := e.tryLockApp(id, LockDBDump); err != nil {
		return err
	}
	defer e.unlockApp(id)
	db, err := e.store.GetDatabase(ctx, id)
	if err != nil {
		return err
	}
	cred, err := OpenDatabaseCredentials(e.cfg.MasterKey, db)
	if err != nil {
		return err
	}
	container := name.DatabaseContainerName(db.UnitName)
	if db.DesiredState != store.DatabaseRunning {
		return ErrDatabaseNotRunning
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "is-active", name.DatabaseServiceName(db.UnitName)); err != nil {
		return ErrDatabaseNotRunning
	}
	e.auditDatabase(ctx, db, "db_dump", "Started a dump of database "+db.Name, map[string]any{"outcome": "started"})

	dctx, cancel := context.WithTimeout(ctx, DatabaseDumpTimeout)
	defer cancel()
	out := &countingWriter{w: w}
	err = e.host.StreamOutput(dctx, out, "podman", "exec", container, "pg_dump", "-Fc", "--no-owner", "--no-acl",
		"-U", cred.Username, "-d", "dbname="+cred.Database+dumpSession)
	if err == nil && out.n == 0 {
		err = errors.New("pg_dump wrote nothing")
	}
	if err == nil {
		e.auditDatabase(ctx, db, "db_dump", fmt.Sprintf("Completed a dump of database %s (%d bytes)", db.Name, out.n), map[string]any{"outcome": "completed", "bytes": out.n})
		return nil
	}
	if dctx.Err() != nil && ctx.Err() == nil {
		err = fmt.Errorf("the dump took longer than %s", DatabaseDumpTimeout)
	}
	// Killing `podman exec` can leave pg_dump running in the container, so its server session is ended.
	kctx, kcancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer kcancel()
	_, _ = e.host.RunCommand(kctx, "podman", "exec", container, "psql", "-U", cred.Username, "-d", cred.Database, "-qAtc",
		"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE application_name = '"+dumpApplicationName+"'")
	e.auditDatabase(ctx, db, "db_dump", fmt.Sprintf("Aborted a dump of database %s after %d bytes", db.Name, out.n), map[string]any{"outcome": "aborted", "bytes": out.n})
	return err
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
