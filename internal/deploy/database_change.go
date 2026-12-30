package deploy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/name"
	"dermaga/internal/store"
)

// SlowQueryMS is how long a query takes before PostgreSQL writes it to its log.
const SlowQueryMS = 1000

// logSlowQueries makes PostgreSQL log slow queries, unless its owner already chose a value. It needs no
// restart and stays with the data. Failing it only means that the log says less.
func (e *Engine) logSlowQueries(ctx context.Context, db *store.Database) {
	_ = e.databaseSQL(ctx, db, fmt.Sprintf(`SELECT 'ALTER SYSTEM SET log_min_duration_statement = %d'
FROM pg_settings WHERE name = 'log_min_duration_statement' AND source = 'default' \gexec
SELECT pg_reload_conf();
`, SlowQueryMS))
}

// databaseSQL runs a script inside the container, over the local socket, which needs no password.
func (e *Engine) databaseSQL(ctx context.Context, db *store.Database, script string) error {
	cred, err := OpenDatabaseCredentials(e.cfg.MasterKey, db)
	if err != nil {
		return err
	}
	out := &outputTail{}
	if err := e.host.RunInterruptible(ctx, strings.NewReader(script), out, "podman", "exec", "-i", name.DatabaseContainerName(db.UnitName),
		"psql", "-X", "-q", "-v", "ON_ERROR_STOP=1", "-U", cred.Username, "-d", cred.Database); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(out.Masked([]string{cred.Password})))
	}
	return nil
}

// CountTables counts the tables in a running database.
func (e *Engine) CountTables(ctx context.Context, db *store.Database) (int, error) {
	if db.DesiredState != store.DatabaseRunning {
		return 0, ErrDatabaseNotRunning
	}
	cred, err := OpenDatabaseCredentials(e.cfg.MasterKey, db)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := e.host.RunCommand(ctx, "podman", "exec", name.DatabaseContainerName(db.UnitName), "psql", "-X", "-U", cred.Username, "-d", cred.Database,
		"-qAtc", "SELECT count(*) FROM information_schema.tables WHERE table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema')")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

// AppHasPassword reports whether the version of an app that is online was started with the password.
func (e *Engine) AppHasPassword(ctx context.Context, appID, password string) bool {
	_, live, err := e.liveRelease(ctx, appID)
	if err != nil {
		return false
	}
	env, err := e.releaseEnv(ctx, live)
	if err != nil {
		return false
	}
	for _, v := range env {
		if strings.Contains(v, password) {
			return true
		}
	}
	return false
}

// ---- settings (DB-5, DB-8, DB-12) ----

// ErrImageUnfit refuses an image that cannot use the data as it is.
var ErrImageUnfit = errors.New("this image does not fit your data")

// MaxDatabaseConnections bounds max_connections: each connection is a process.
const MaxDatabaseConnections = 1000

// DatabaseSettings are what the Advanced page of a database changes.
type DatabaseSettings struct {
	MemoryLimit, CPULimit string
	PidsLimit             int
	CacheMemory           string
	MaxConnections        int
	LocalAccess           bool
	Image                 *PostgresImage // nil keeps the image
	CustomImage           bool
}

// ValidateDatabaseTuning checks the PostgreSQL settings against the container's limits, so a database
// is never restarted into settings it cannot start with.
func ValidateDatabaseTuning(memory, cache string, connections, pids int) error {
	if cache != "" {
		c, err := parseMemory(cache)
		if err != nil {
			return err
		}
		m, err := parseMemory(memory)
		if err != nil {
			return err
		}
		if c < 1<<20 || c > m/2 {
			return errors.New("memory for caching must be between 1 MB and half of the memory")
		}
	}
	if connections != 0 && (connections < 10 || connections > MaxDatabaseConnections) {
		return fmt.Errorf("connections at once must be between 10 and %d", MaxDatabaseConnections)
	}
	if connections != 0 && connections+20 > pids {
		return fmt.Errorf("%d connections need at least %d processes", connections, connections+20)
	}
	return nil
}

// ChangeDatabaseSettings gives a database new settings with one restart. A stopped database gets them
// at its next start.
func (e *Engine) ChangeDatabaseSettings(ctx context.Context, id string, s DatabaseSettings) error {
	return e.changeDatabase(ctx, id, LockDBChange, "database_settings_update", func(next *store.Database) error {
		next.MemoryLimit, next.CPULimit, next.PidsLimit = s.MemoryLimit, s.CPULimit, s.PidsLimit
		next.CacheMemory, next.MaxConnections = s.CacheMemory, s.MaxConnections
		if s.Image != nil {
			switch {
			case s.Image.MajorVersion != next.MajorVersion:
				return ErrMajorVersion
			case s.Image.MountPath != next.MountPath:
				return fmt.Errorf("%w: it keeps its data in another folder. Make a new database with it and bring your data in", ErrImageUnfit)
			case strings.Contains(s.Image.ImageRef, "alpine") != strings.Contains(next.ImageRef, "alpine"):
				// another C library sorts text in another order, which breaks the indexes
				return fmt.Errorf("%w: it sorts text in another way. Make a new database with it and bring your data in", ErrImageUnfit)
			}
			next.ImageRef, next.ImageDigest, next.IsCustomImage = s.Image.ImageRef, s.Image.Digest, s.CustomImage
		}
		if !s.LocalAccess {
			next.LocalPort = 0
		} else if next.LocalPort == 0 {
			port, err := e.freeLocalPort(ctx)
			if err != nil {
				return err
			}
			next.LocalPort = port
		}
		return nil
	})
}

const firstLocalPort = 15432

// freeLocalPort finds a port on 127.0.0.1 that no database has and nothing listens on.
func (e *Engine) freeLocalPort(ctx context.Context) (int, error) {
	dbs, err := e.store.ListDatabases(ctx)
	if err != nil {
		return 0, err
	}
	for port := firstLocalPort; port < firstLocalPort+1000; port++ {
		if slices.ContainsFunc(dbs, func(d store.Database) bool { return d.LocalPort == port }) {
			continue
		}
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)))
		if err != nil {
			continue
		}
		_ = l.Close()
		return port, nil
	}
	return 0, errors.New("no free port on this server")
}

// changeDatabase restarts a database with what edit changed. The row keeps the old values until
// PostgreSQL answers with the new ones; when it does not, the old ones are started again.
func (e *Engine) changeDatabase(ctx context.Context, id, lock, event string, edit func(*store.Database) error) error {
	db, err := e.store.GetDatabase(ctx, id)
	if err != nil {
		return err
	}
	probe := *db
	if err := edit(&probe); err != nil { // refused now, not in the background
		return err
	}
	return e.beginDatabaseWork(ctx, id, lock, event, func(ctx context.Context, db *store.Database) error {
		next := *db
		if err := edit(&next); err != nil {
			return err
		}
		if db.DesiredState != store.DatabaseRunning {
			if err := e.store.SetDatabaseSettings(ctx, &next); err != nil {
				return err
			}
			e.auditLocalAccess(ctx, db, &next)
			return e.setDesiredState(ctx, &next, store.DatabaseStopped)
		}
		if err := e.ensureDatabaseImage(ctx, &next); err != nil { // nothing was stopped yet
			return err
		}
		newImage := next.ImageRef != db.ImageRef || next.ImageDigest != db.ImageDigest
		err := e.bringUpDatabase(ctx, &next, "restart")
		if err == nil && next.ImageRef != db.ImageRef {
			err = e.checkExtensions(ctx, &next)
		}
		if err == nil {
			err = e.store.SetDatabaseSettings(ctx, &next)
		}
		if err == nil {
			if newImage {
				e.removeUnusedImage(ctx, db)
			}
			e.auditLocalAccess(ctx, db, &next)
			return nil
		}
		what := "settings"
		if newImage {
			what = "image"
		}
		if healErr := e.bringUpDatabase(ctx, db, "restart"); healErr != nil {
			return fmt.Errorf("the new %s failed (%v) and the previous one did not start again: %w", what, err, healErr)
		}
		if newImage {
			e.removeUnusedImage(ctx, &next)
		}
		return fmt.Errorf("the new %s failed, the previous one is running again: %w", what, err)
	})
}

func (e *Engine) auditLocalAccess(ctx context.Context, was, is *store.Database) {
	if was.LocalPort == is.LocalPort {
		return
	}
	msg := fmt.Sprintf("Opened database %s on 127.0.0.1:%d of the server", is.Name, is.LocalPort)
	if is.LocalPort == 0 {
		msg = fmt.Sprintf("Closed database %s on 127.0.0.1 of the server", is.Name)
	}
	e.auditDatabase(ctx, is, "database_local_access", msg, map[string]any{"port": is.LocalPort})
}

// checkExtensions refuses an image without an extension that the data uses, such as PostGIS.
func (e *Engine) checkExtensions(ctx context.Context, db *store.Database) error {
	return e.databaseSQL(ctx, db, `DO $$ DECLARE missing text; BEGIN
SELECT string_agg(extname, ', ') INTO missing FROM pg_extension WHERE extname NOT IN (SELECT name FROM pg_available_extensions);
IF missing IS NOT NULL THEN RAISE EXCEPTION 'your data uses %, which this image does not have', missing; END IF; END $$;
`)
}

// ---- raw files ----

// CopyRawFiles stops a database, copies its files into one .tar on the server and starts it again. It
// returns the file, which the caller removes: sending it to a slow browser must not keep the database down.
func (e *Engine) CopyRawFiles(ctx context.Context, id string) (path string, err error) {
	if err := e.tryLockApp(id, LockDBFiles); err != nil {
		return "", err
	}
	defer e.unlockApp(id)
	db, err := e.store.GetDatabase(ctx, id)
	if err != nil {
		return "", err
	}
	mp, err := e.volumeMountpoint(ctx, db.VolumeName)
	if err != nil {
		return "", err
	}
	if err := e.needDisk(ctx, e.VolumeSizeBytes(ctx, db.VolumeName)); err != nil {
		return "", err
	}
	if err := os.MkdirAll(e.cfg.BuildsDir, 0o700); err != nil {
		return "", err
	}
	path = filepath.Join(e.cfg.BuildsDir, "raw-"+db.ID+"-"+randomHex(4)+".tar") // the daemon empties this folder when it starts
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	ctx = context.WithoutCancel(ctx) // a closed browser must not leave the database stopped
	service := name.DatabaseServiceName(db.UnitName)
	if db.DesiredState == store.DatabaseRunning {
		if _, err = e.host.RunCommand(ctx, "systemctl", "--user", "stop", service); err != nil {
			err = fmt.Errorf("stopping the container: %w", err)
		}
	}
	out := &countingWriter{w: f}
	if err == nil {
		err = e.host.StreamOutput(ctx, out, "podman", "unshare", "tar", "--numeric-owner", "-cf", "-", "-C", mp, ".")
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if db.DesiredState == store.DatabaseRunning {
		if startErr := e.bringUpDatabase(ctx, db, "start"); startErr != nil {
			_ = e.store.SetDatabaseError(ctx, db.ID, startErr.Error())
			err = errors.Join(err, fmt.Errorf("the database did not start again: %w", startErr))
		}
	}
	if err != nil {
		_ = os.Remove(path)
		e.auditDatabase(ctx, db, "db_raw_files", fmt.Sprintf("Copying the raw files of database %s failed: %v", db.Name, err), map[string]any{"outcome": "failed"})
		return "", err
	}
	e.auditDatabase(ctx, db, "db_raw_files", fmt.Sprintf("Downloaded the raw files of database %s (%d bytes)", db.Name, out.n), map[string]any{"outcome": "completed", "bytes": out.n})
	return path, nil
}
