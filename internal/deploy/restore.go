package deploy

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dermaga/internal/builder"
	"dermaga/internal/name"
	"dermaga/internal/store"
)

// ---- Restore dump (DB-10) ----

// RestoreTimeout bounds one restore.
const RestoreTimeout = 60 * time.Minute

// keptOutput is how much output a restore or a job run keeps (JOB-4).
const keptOutput = 64 << 10

// PreRestoreDumpPath is where the database's last pre-restore dump is kept.
func (e *Engine) PreRestoreDumpPath(databaseID string) string {
	return filepath.Join(e.cfg.PreRestoreDir, databaseID+".dump")
}

// restoreUpload restores a fully received upload into its database: under the database's lock (no dump,
// stop, update or deletion meanwhile), after a dump of the current data, in one transaction, so a
// failure or Cancel (ctx) changes nothing. The upload's file is removed when it ends.
func (e *Engine) restoreUpload(ctx context.Context, u *store.Upload) {
	defer func() {
		e.mu.Lock()
		delete(e.restoreCancel, u.ID)
		e.mu.Unlock()
	}()
	o := uploadOptions(u)
	db, err := e.store.GetDatabase(ctx, u.TargetID)
	if err == nil {
		err = e.tryLockApp(u.TargetID, LockDBRestore)
	}
	if err != nil {
		e.endUpload(ctx, u, store.UploadFailed, err.Error(), fmt.Sprintf("Restore of %s failed: %v", u.FileName, err), nil, map[string]any{"database_id": u.TargetID})
		return
	}
	defer e.unlockApp(db.ID)

	rec := &store.Restore{DatabaseID: db.ID, FileName: u.FileName, FileSize: u.FileSize, Options: u.Options}
	if err := e.store.StartRestore(context.WithoutCancel(ctx), rec); err != nil {
		e.endUpload(ctx, u, store.UploadFailed, err.Error(), fmt.Sprintf("Restore of %s failed: %v", u.FileName, err), nil, map[string]any{"database_id": db.ID})
		return
	}
	e.auditDatabase(ctx, db, "db_restore", fmt.Sprintf("Started restoring %s (%d bytes) into database %s", u.FileName, u.FileSize, db.Name),
		map[string]any{"outcome": "started", "file_name": u.FileName, "bytes": u.FileSize, "restore_id": rec.ID})

	output, preBytes, err := e.runRestore(ctx, db, u, o)
	status := store.RestoreSucceeded
	switch {
	case err == nil:
	case errors.Is(ctx.Err(), context.Canceled):
		status = store.RestoreCancelled
	default:
		status = store.RestoreFailed
	}
	if err != nil {
		output += "\n" + err.Error()
	}
	_ = e.store.FinishRestore(context.WithoutCancel(ctx), rec.ID, status, output, preBytes)
	uploadStatus := map[string]string{store.RestoreSucceeded: store.UploadDone, store.RestoreCancelled: store.UploadCancelled}[status]
	if uploadStatus == "" {
		uploadStatus = store.UploadFailed
	}
	msg := fmt.Sprintf("Restore of %s into database %s: %s", u.FileName, db.Name, status)
	if err != nil && status == store.RestoreFailed {
		msg += ": " + err.Error()
	}
	reason := ""
	if err != nil {
		reason = err.Error()
	}
	e.endUpload(ctx, u, uploadStatus, reason, msg, nil, map[string]any{"database_id": db.ID, "restore_id": rec.ID, "bytes": u.FileSize})
}

// runRestore takes the pre-restore dump, then feeds the file to pg_restore or psql inside the database
// container. It returns the restore's output (passwords masked) and the pre-restore dump's size.
func (e *Engine) runRestore(ctx context.Context, db *store.Database, u *store.Upload, o UploadOptions) (string, int64, error) {
	return e.runRestoreFromPath(ctx, db, e.UploadPath(u.ID), o)
}

// runRestoreFromPath runs the shared pre-restore dump and single-transaction restore from any local file path.
func (e *Engine) runRestoreFromPath(ctx context.Context, db *store.Database, srcPath string, o UploadOptions) (string, int64, error) {
	cred, err := OpenDatabaseCredentials(e.cfg.MasterKey, db)
	if err != nil {
		return "", 0, err
	}
	if db.DesiredState != store.DatabaseRunning {
		return "", 0, ErrDatabaseNotRunning
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "is-active", name.DatabaseServiceName(db.UnitName)); err != nil {
		return "", 0, ErrDatabaseNotRunning
	}
	if err := e.needDisk(ctx, 0); err != nil {
		return "", 0, err
	}
	rctx, cancel := context.WithTimeout(ctx, RestoreTimeout)
	defer cancel()
	container := name.DatabaseContainerName(db.UnitName)

	// The pre-restore dump replaces the last one only once it is complete.
	if err := os.MkdirAll(e.cfg.PreRestoreDir, 0o700); err != nil {
		return "", 0, err
	}
	final := e.PreRestoreDumpPath(db.ID)
	tmp := final + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", 0, err
	}
	out := &countingWriter{w: f}
	err = e.host.StreamOutput(rctx, out, "podman", "exec", container, "pg_dump", "-Fc", "--no-owner", "--no-acl",
		"-U", cred.Username, "-d", "dbname="+cred.Database+dumpSession)
	if err == nil && out.n == 0 {
		err = errors.New("pg_dump wrote nothing")
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, final)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", 0, fmt.Errorf("the pre-restore dump failed, nothing was restored: %w", err)
	}

	src, err := os.Open(srcPath)
	if err != nil {
		return "", out.n, err
	}
	defer src.Close()
	var stdin io.Reader = src
	args := []string{"exec", "-i", "--env", "PGOPTIONS=-c log_min_duration_statement=-1", container}
	switch o.Format {
	case "dump":
		args = append(args, "pg_restore", "--no-owner", "--single-transaction", "-U", cred.Username, "-d", cred.Database)
		if o.Clean {
			args = append(args, "--clean", "--if-exists")
		}
		if o.Schema != "" {
			args = append(args, "-n", o.Schema)
		}
	case "sql", "sql.gz":
		if o.Format == "sql.gz" {
			zr, err := gzip.NewReader(src)
			if err != nil {
				return "", out.n, fmt.Errorf("not a gzip file: %w", err)
			}
			defer zr.Close()
			stdin = zr
		}
		args = append(args, "psql", "-X", "-q", "-v", "ON_ERROR_STOP=1", "--single-transaction", "-U", cred.Username, "-d", cred.Database)
	default:
		return "", out.n, fmt.Errorf("unknown restore format %q", o.Format)
	}
	tail := &outputTail{}
	err = e.host.RunInterruptible(rctx, stdin, tail, "podman", args...)
	if err != nil && rctx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
		err = fmt.Errorf("the restore took longer than %s and was stopped; nothing was changed", RestoreTimeout)
	} else if err != nil && ctx.Err() != nil {
		err = errors.New("cancelled; nothing was changed")
	}
	return tail.Masked([]string{cred.Password}), out.n, err
}

// outputTail keeps the last keptOutput bytes plus room to mask a secret cut at its start.
type outputTail struct{ b []byte }

const maskSlack = 4 << 10

func (t *outputTail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if over := len(t.b) - keptOutput - maskSlack; over > 0 {
		t.b = append(t.b[:0], t.b[over:]...)
	}
	return len(p), nil
}

// Masked returns the kept output with secrets masked; a secret cut at the start lies in the slack,
// which is dropped after masking.
func (t *outputTail) Masked(secrets []string) string {
	s := builder.NewMasker(secrets).MaskString(string(t.b))
	if len(s) > keptOutput {
		s = s[len(s)-keptOutput:]
	}
	return strings.ToValidUTF8(s, "")
}
