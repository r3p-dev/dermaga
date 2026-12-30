package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"dermaga/internal/builder"
	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/s3"
	"dermaga/internal/store"
)

const (
	backupCredsColumn = "backup_destinations.credentials_encrypted"
	// BackupTimeout bounds one scheduled or manual database backup run.
	BackupTimeout = 30 * time.Minute
	// MaxBackupKeepCount caps S3 retention count.
	MaxBackupKeepCount = 365
	// MaxLocalKeepDays caps local backup retention days.
	MaxLocalKeepDays = 365
)

// BackupS3Creds holds the encrypted credentials of an S3-compatible destination.
type BackupS3Creds struct {
	AccessKey string
	SecretKey string
}

// SealBackupS3Creds encrypts S3 access and secret keys bound to the column.
func SealBackupS3Creds(masterKey []byte, c BackupS3Creds) (string, error) {
	if strings.TrimSpace(c.AccessKey) == "" || c.SecretKey == "" {
		return "", errors.New("access key and secret key are required")
	}
	return SealEnvMap(masterKey, backupCredsColumn, map[string]string{
		"access_key": strings.TrimSpace(c.AccessKey),
		"secret_key": c.SecretKey,
	})
}

// OpenBackupS3Creds decrypts an S3 destination's credentials.
func OpenBackupS3Creds(masterKey []byte, d *store.BackupDestination) (BackupS3Creds, error) {
	m, err := OpenEnvMap(masterKey, backupCredsColumn, d.CredentialsEncrypted)
	if err != nil {
		return BackupS3Creds{}, err
	}
	c := BackupS3Creds{AccessKey: m["access_key"], SecretKey: m["secret_key"]}
	if c.AccessKey == "" || c.SecretKey == "" {
		return c, fmt.Errorf("destination %s has incomplete credentials", d.Name)
	}
	return c, nil
}

// NewBackupS3Client builds an S3 client for d. httpClient may be nil in production.
func (e *Engine) NewBackupS3Client(d *store.BackupDestination, httpClient *http.Client) (*s3.Client, error) {
	if d.Kind != store.BackupDestKindS3 {
		return nil, errors.New("destination is not S3-compatible")
	}
	creds, err := OpenBackupS3Creds(e.cfg.MasterKey, d)
	if err != nil {
		return nil, err
	}
	return s3.New(s3.Config{
		Endpoint:   d.Endpoint,
		Region:     d.Region,
		Bucket:     d.Bucket,
		Prefix:     d.Prefix,
		AccessKey:  creds.AccessKey,
		SecretKey:  creds.SecretKey,
		RequestSSE: d.RequestSSE,
		HTTPClient: httpClient,
		Now:        e.now,
	})
}

// TestBackupDestination writes and deletes a small object in d and warns if an anonymous GET succeeds.
func (e *Engine) TestBackupDestination(ctx context.Context, id string, httpClient *http.Client) (s3.TestResult, error) {
	d, err := e.store.GetBackupDestination(ctx, id)
	if err != nil {
		return s3.TestResult{}, err
	}
	if d.Kind == store.BackupDestKindLocal {
		if e.cfg.BackupsDir == "" {
			return s3.TestResult{}, errors.New("local backups directory is not configured")
		}
		if err := os.MkdirAll(e.cfg.BackupsDir, 0o700); err != nil {
			_ = e.store.RecordBackupDestinationTest(ctx, id, false, "", err.Error())
			return s3.TestResult{}, err
		}
		if err := e.needDisk(ctx, 0); err != nil {
			_ = e.store.RecordBackupDestinationTest(ctx, id, false, "", err.Error())
			return s3.TestResult{}, err
		}
		res := s3.TestResult{OK: true}
		_ = e.store.RecordBackupDestinationTest(ctx, id, true, "", "")
		return res, nil
	}
	client, err := e.NewBackupS3Client(d, httpClient)
	if err != nil {
		_ = e.store.RecordBackupDestinationTest(ctx, id, false, "", err.Error())
		return s3.TestResult{}, err
	}
	tctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := client.TestConnection(tctx)
	if err != nil {
		msg := e.maskBackupErr(d, err)
		_ = e.store.RecordBackupDestinationTest(ctx, id, false, "", msg)
		return s3.TestResult{}, errors.New(msg)
	}
	_ = e.store.RecordBackupDestinationTest(ctx, id, true, res.WarningMessage, "")
	return res, nil
}

func (e *Engine) maskBackupErr(d *store.BackupDestination, err error) string {
	var secrets []string
	if d != nil && d.Kind == store.BackupDestKindS3 {
		if c, cerr := OpenBackupS3Creds(e.cfg.MasterKey, d); cerr == nil {
			secrets = append(secrets, c.AccessKey, c.SecretKey)
		}
	}
	return builder.NewMasker(secrets).MaskString(err.Error())
}

// ---- systemd user timer management ----

// BackupUnitName returns the systemd unit name of a database's backup timer or service.
func BackupUnitName(databaseID, kind string) string {
	return "dg-backup-" + databaseID + "." + kind
}

// BackupScheduleCalendar converts a schedule into a systemd OnCalendar= expression.
func BackupScheduleCalendar(sc *store.BackupSchedule) (string, error) {
	switch sc.ScheduleKind {
	case store.BackupScheduleDaily:
		t, err := time.Parse("15:04", strings.TrimSpace(sc.DailyTime))
		if err != nil {
			return "", errors.New("daily time must be HH:MM (24-hour clock)")
		}
		return fmt.Sprintf("*-*-* %02d:%02d:00", t.Hour(), t.Minute()), nil
	case store.BackupScheduleInterval:
		if sc.IntervalHours < 1 || sc.IntervalHours > 24 {
			return "", errors.New("interval must be between 1 and 24 hours")
		}
		return fmt.Sprintf("*-*-* 00/%d:00:00", sc.IntervalHours), nil
	default:
		return "", fmt.Errorf("unknown schedule kind %q", sc.ScheduleKind)
	}
}

// BackupScheduleIntervalDuration returns the expected spacing between runs.
func BackupScheduleIntervalDuration(sc *store.BackupSchedule) time.Duration {
	if sc.ScheduleKind == store.BackupScheduleInterval && sc.IntervalHours >= 1 {
		return time.Duration(sc.IntervalHours) * time.Hour
	}
	return 24 * time.Hour
}

// SaveBackupSchedule validates, persists, and applies the systemd user timer for a database backup.
func (e *Engine) SaveBackupSchedule(ctx context.Context, sc *store.BackupSchedule) error {
	db, err := e.store.GetDatabase(ctx, sc.DatabaseID)
	if err != nil {
		return err
	}
	cal, err := BackupScheduleCalendar(sc)
	if err != nil {
		return err
	}
	if sc.KeepCount < 1 || sc.KeepCount > MaxBackupKeepCount {
		return fmt.Errorf("keep count must be between 1 and %d", MaxBackupKeepCount)
	}
	if sc.Enabled && len(sc.DestinationIDs) == 0 {
		return errors.New("select at least one destination when scheduled backups are enabled")
	}
	for _, did := range sc.DestinationIDs {
		if _, err := e.store.GetBackupDestination(ctx, did); err != nil {
			return fmt.Errorf("destination %s not found", did)
		}
	}
	if err := e.store.SaveBackupSchedule(ctx, sc); err != nil {
		return err
	}
	if !sc.Enabled {
		e.removeDatabaseBackupTimer(ctx, db.ID)
		e.auditDatabase(ctx, db, "backup_schedule", "Disabled scheduled backups for database "+db.Name, map[string]any{"enabled": false})
		return nil
	}
	if err := e.installDatabaseBackupTimer(ctx, db, cal); err != nil {
		return err
	}
	e.auditDatabase(ctx, db, "backup_schedule", fmt.Sprintf("Enabled scheduled backups for database %s (%s)", db.Name, cal),
		map[string]any{"enabled": true, "calendar": cal, "keep_count": sc.KeepCount, "destinations": sc.DestinationIDs})
	return nil
}

func (e *Engine) installDatabaseBackupTimer(ctx context.Context, db *store.Database, onCalendar string) error {
	if e.cfg.UserUnitDir == "" {
		return errors.New("backup timers are not configured")
	}
	desc := fmt.Sprintf("dermaga scheduled backup of database %s", db.Name)
	service := fmt.Sprintf("[Unit]\nDescription=%s\nWants=dermaga.service\nAfter=dermaga.service\n\n[Service]\nType=oneshot\nExecStart=%s\n",
		desc, quadlet.ExecLine([]string{e.cfg.BinaryPath, "backup", "run", db.ID}))
	timer := fmt.Sprintf("[Unit]\nDescription=%s\n\n[Timer]\nOnCalendar=%s\nPersistent=true\nAccuracySec=1s\n\n[Install]\nWantedBy=timers.target\n",
		desc, onCalendar)
	if err := e.host.WriteFileAtomic(filepath.Join(e.cfg.UserUnitDir, BackupUnitName(db.ID, "service")), []byte(service), 0o644); err != nil {
		return err
	}
	if err := e.host.WriteFileAtomic(filepath.Join(e.cfg.UserUnitDir, BackupUnitName(db.ID, "timer")), []byte(timer), 0o644); err != nil {
		return err
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return fmt.Errorf("systemd daemon-reload: %w", err)
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "enable", "--now", BackupUnitName(db.ID, "timer")); err != nil {
		return fmt.Errorf("starting the backup timer: %w", err)
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "restart", BackupUnitName(db.ID, "timer")); err != nil {
		return fmt.Errorf("restarting the backup timer: %w", err)
	}
	return nil
}

func (e *Engine) removeDatabaseBackupTimer(ctx context.Context, databaseID string) {
	if e.cfg.UserUnitDir == "" {
		return
	}
	timerPath := filepath.Join(e.cfg.UserUnitDir, BackupUnitName(databaseID, "timer"))
	if _, err := e.host.Stat(timerPath); err != nil {
		return
	}
	_, _ = e.host.RunCommand(ctx, "systemctl", "--user", "disable", "--now", BackupUnitName(databaseID, "timer"))
	_ = e.host.Remove(timerPath)
	_ = e.host.Remove(filepath.Join(e.cfg.UserUnitDir, BackupUnitName(databaseID, "service")))
	_, _ = e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload")
}

// ---- streaming backup execution & per-destination retention ----

// LocalBackupPath returns the full host path for a local backup's object key.
func (e *Engine) LocalBackupPath(objectKey string) string {
	return filepath.Join(e.cfg.BackupsDir, filepath.FromSlash(objectKey))
}

// RunDatabaseBackup starts a backup run in the background while holding LockDBDump
// (so manual dumps during a backup return 409 ErrAppBusy).
func (e *Engine) RunDatabaseBackup(ctx context.Context, databaseID, trigger string) (*store.BackupRun, error) {
	return e.runDatabaseBackupWithHTTP(ctx, databaseID, trigger, nil, true)
}

// RunDatabaseBackupSync runs a backup synchronously (used by tests).
func (e *Engine) RunDatabaseBackupSync(ctx context.Context, databaseID, trigger string, httpClient *http.Client) (*store.BackupRun, error) {
	return e.runDatabaseBackupWithHTTP(ctx, databaseID, trigger, httpClient, false)
}

func (e *Engine) runDatabaseBackupWithHTTP(ctx context.Context, databaseID, trigger string, httpClient *http.Client, async bool) (*store.BackupRun, error) {
	if err := e.tryLockApp(databaseID, LockDBDump); err != nil {
		return nil, err
	}
	release := func() { e.unlockApp(databaseID) }

	db, err := e.store.GetDatabase(ctx, databaseID)
	if err != nil {
		release()
		return nil, err
	}
	if db.DesiredState != store.DatabaseRunning {
		release()
		return nil, ErrDatabaseNotRunning
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "is-active", name.DatabaseServiceName(db.UnitName)); err != nil {
		release()
		return nil, ErrDatabaseNotRunning
	}
	sc, err := e.store.GetBackupSchedule(ctx, databaseID)
	if err != nil {
		release()
		return nil, err
	}
	if len(sc.DestinationIDs) == 0 {
		release()
		return nil, errors.New("no backup destinations selected for this database")
	}
	var dests []store.BackupDestination
	for _, did := range sc.DestinationIDs {
		d, err := e.store.GetBackupDestination(ctx, did)
		if err != nil {
			continue
		}
		dests = append(dests, *d)
	}
	if len(dests) == 0 {
		release()
		return nil, errors.New("no valid backup destinations found for this database")
	}

	ts := e.now().UTC().Format("20060102T150405Z")
	runID := "brun_" + randomHex(8)
	run := &store.BackupRun{
		ID:         runID,
		DatabaseID: db.ID,
		Trigger:    trigger,
		Status:     store.BackupStatusRunning,
		Format:     store.BackupFormatPgDumpFC,
		Encryption: store.BackupEncryptionNone, // ready for future Option B without breaking old restores
		FileName:   fmt.Sprintf("%s-%s-%s.dump", db.UnitName, ts, runID),
	}
	if err := e.store.CreateBackupRun(ctx, run); err != nil {
		release()
		return nil, err
	}

	execFn := func() {
		defer release()
		bg := context.WithoutCancel(e.baseCtx)
		if !async {
			bg = ctx
		}
		e.executeBackupRun(bg, db, sc, dests, run, httpClient)
	}
	if async {
		go execFn()
		return run, nil
	}
	execFn()
	return e.store.GetBackupRun(ctx, run.ID)
}

type destBranch struct {
	dest   store.BackupDestination
	target *store.BackupTarget
	pw     *io.PipeWriter
	done   chan error
	mu     sync.Mutex
	closed bool
}

func (b *destBranch) write(p []byte) {
	b.mu.Lock()
	closed := b.closed
	b.mu.Unlock()
	if closed {
		return
	}
	if _, err := b.pw.Write(p); err != nil {
		b.mu.Lock()
		b.closed = true
		b.mu.Unlock()
	}
}

func (b *destBranch) closeWithError(err error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	b.mu.Unlock()
	if err != nil {
		_ = b.pw.CloseWithError(err)
	} else {
		_ = b.pw.Close()
	}
}

type fanoutWriter struct {
	branches []*destBranch
	hash     io.Writer
	n        int64
}

func (f *fanoutWriter) Write(p []byte) (int, error) {
	_, _ = f.hash.Write(p)
	for _, b := range f.branches {
		b.write(p)
	}
	f.n += int64(len(p))
	return len(p), nil
}

func (e *Engine) executeBackupRun(ctx context.Context, db *store.Database, sc *store.BackupSchedule, dests []store.BackupDestination, run *store.BackupRun, httpClient *http.Client) {
	bctx, cancel := context.WithTimeout(ctx, BackupTimeout)
	defer cancel()

	cred, err := OpenDatabaseCredentials(e.cfg.MasterKey, db)
	if err != nil {
		e.finishBackupFailure(ctx, db, run, 0, "", err.Error())
		return
	}

	var branches []*destBranch
	for _, d := range dests {
		relKey := fmt.Sprintf("%s/%s", db.UnitName, run.FileName) // unique on the server: retention goes by this folder
		objKey := relKey
		if d.Kind == store.BackupDestKindS3 {
			objKey = s3.NormalizePrefix(d.Prefix)
			if objKey != "" {
				objKey += "/" + relKey
			} else {
				objKey = relKey
			}
		}
		tgt := &store.BackupTarget{
			RunID:           run.ID,
			DestinationID:   d.ID,
			DestinationName: d.Name,
			DestinationKind: d.Kind,
			Status:          store.BackupStatusRunning,
			ObjectKey:       objKey,
		}
		if err := e.store.CreateBackupTarget(ctx, tgt); err != nil {
			continue
		}
		pr, pw := io.Pipe()
		b := &destBranch{dest: d, target: tgt, pw: pw, done: make(chan error, 1)}
		branches = append(branches, b)
		go e.uploadBackupBranch(bctx, db, d, objKey, pr, httpClient, b.done)
	}

	hasher := sha256.New()
	fanout := &fanoutWriter{branches: branches, hash: hasher}
	container := name.DatabaseContainerName(db.UnitName)
	dumpErr := e.host.StreamOutput(bctx, fanout, "podman", "exec", container, "pg_dump", "-Fc", "--no-owner", "--no-acl",
		"-U", cred.Username, "-d", "dbname="+cred.Database+dumpSession)
	if dumpErr == nil && fanout.n == 0 {
		dumpErr = errors.New("pg_dump wrote nothing")
	}
	if dumpErr != nil {
		if bctx.Err() != nil && ctx.Err() == nil {
			dumpErr = fmt.Errorf("backup dump took longer than %s", BackupTimeout)
		}
		kctx, kcancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer kcancel()
		_, _ = e.host.RunCommand(kctx, "podman", "exec", container, "psql", "-U", cred.Username, "-d", cred.Database, "-qAtc",
			"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE application_name = '"+dumpApplicationName+"'")
	}

	for _, b := range branches {
		b.closeWithError(dumpErr)
	}

	shaHex := hex.EncodeToString(hasher.Sum(nil))
	var failedMsgs []string
	if dumpErr != nil {
		failedMsgs = append(failedMsgs, builder.NewMasker([]string{cred.Password}).MaskString(dumpErr.Error()))
	}

	for _, b := range branches {
		uerr := <-b.done
		if dumpErr != nil {
			_ = e.store.UpdateBackupTarget(ctx, b.target.ID, store.BackupStatusFailed, b.target.ObjectKey, builder.NewMasker([]string{cred.Password}).MaskString(dumpErr.Error()))
			continue
		}
		if uerr != nil {
			masked := e.maskBackupErr(&b.dest, uerr)
			_ = e.store.UpdateBackupTarget(ctx, b.target.ID, store.BackupStatusFailed, b.target.ObjectKey, masked)
			failedMsgs = append(failedMsgs, fmt.Sprintf("%s: %s", b.dest.Name, masked))
			// Never prune this destination when its upload failed!
			continue
		}
		_ = e.store.UpdateBackupTarget(ctx, b.target.ID, store.BackupStatusSucceeded, b.target.ObjectKey, "")
		// Retention runs per destination, ONLY after that destination succeeded.
		e.pruneDestination(ctx, db, &b.dest, sc.KeepCount, httpClient)
	}

	if len(failedMsgs) > 0 {
		e.finishBackupFailure(ctx, db, run, fanout.n, shaHex, strings.Join(failedMsgs, "; "))
		return
	}
	_ = e.store.FinishBackupRun(ctx, run.ID, store.BackupStatusSucceeded, fanout.n, shaHex, "")
	e.auditDatabase(ctx, db, "backup_succeeded",
		fmt.Sprintf("Backup of database %s succeeded (%d bytes)", db.Name, fanout.n),
		map[string]any{"run_id": run.ID, "bytes": fanout.n, "sha256": shaHex, "trigger": run.Trigger})
	if sink := e.eventSink(); sink != nil {
		sink.OnBackupSucceeded(BackupEvent{
			DatabaseID:   db.ID,
			DatabaseName: db.DisplayName,
			ProjectID:    db.ProjectID,
			RunID:        run.ID,
			Trigger:      run.Trigger,
		})
	}
}

func (e *Engine) finishBackupFailure(ctx context.Context, db *store.Database, run *store.BackupRun, size int64, shaHex, errMsg string) {
	_ = e.store.FinishBackupRun(ctx, run.ID, store.BackupStatusFailed, size, shaHex, errMsg)
	e.auditDatabase(ctx, db, "backup_failed",
		fmt.Sprintf("Backup failed for database %s: %s", db.Name, errMsg),
		map[string]any{"run_id": run.ID, "bytes": size, "trigger": run.Trigger, "error": errMsg})
	if sink := e.eventSink(); sink != nil {
		sink.OnBackupFailed(BackupEvent{
			DatabaseID:   db.ID,
			DatabaseName: db.DisplayName,
			ProjectID:    db.ProjectID,
			RunID:        run.ID,
			Trigger:      run.Trigger,
		})
	}
}

func (e *Engine) uploadBackupBranch(ctx context.Context, _ *store.Database, d store.BackupDestination, objKey string, pr *io.PipeReader, httpClient *http.Client, done chan<- error) {
	defer pr.Close()
	if d.Kind == store.BackupDestKindLocal {
		err := e.writeLocalBackup(ctx, objKey, pr)
		if err != nil {
			_ = pr.CloseWithError(err)
		}
		done <- err
		return
	}
	client, err := e.NewBackupS3Client(&d, httpClient)
	if err != nil {
		_ = pr.CloseWithError(err)
		done <- err
		return
	}
	_, err = client.PutStream(ctx, objKey, pr)
	if err != nil {
		_ = pr.CloseWithError(err)
	}
	done <- err
}

func (e *Engine) writeLocalBackup(ctx context.Context, objKey string, r io.Reader) error {
	if e.cfg.BackupsDir == "" {
		return errors.New("local backups directory is not configured")
	}
	if err := e.needDisk(ctx, 0); err != nil {
		return err
	}
	final := e.LocalBackupPath(objKey)
	if err := os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
		return err
	}
	tmp := final + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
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
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// pruneDestination enforces retention strictly per destination:
// - local ("This server"): ONE rule, keep the last N days (default 3).
// - s3: keep the newest keepCount backups created by dermaga.
func (e *Engine) pruneDestination(ctx context.Context, db *store.Database, d *store.BackupDestination, keepCount int, httpClient *http.Client) {
	targets, err := e.store.ListSucceededTargetsForRetention(ctx, db.ID, d.ID)
	if err != nil {
		return
	}
	if d.Kind == store.BackupDestKindLocal {
		days := d.LocalKeepDays
		if days <= 0 {
			days = store.DefaultLocalKeepDays
		}
		cutoff := e.now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
		for _, t := range targets {
			created, err := time.Parse(time.RFC3339, t.CreatedAt)
			if err != nil {
				continue
			}
			if created.Before(cutoff) {
				_ = os.Remove(e.LocalBackupPath(t.ObjectKey))
				_ = e.store.MarkBackupTargetPruned(ctx, t.ID)
			}
		}
		return
	}
	if keepCount < 1 || len(targets) <= keepCount {
		return
	}
	client, err := e.NewBackupS3Client(d, httpClient)
	if err != nil {
		return
	}
	prefix := s3.NormalizePrefix(d.Prefix)
	for _, t := range targets[keepCount:] {
		// Safety check: only ever delete objects under dermaga's configured prefix.
		if prefix != "" && !strings.HasPrefix(t.ObjectKey, prefix+"/") {
			continue
		}
		if err := client.DeleteObject(ctx, t.ObjectKey); err == nil {
			_ = e.store.MarkBackupTargetPruned(ctx, t.ID)
		}
	}
}

// ---- restore and download from backup ----

// RestoreFromBackup restores a listed backup (local or S3) through the existing single-transaction
// restore path. S3 backups stream to a staging file only after a free-space check (dump size * 2),
// and the staging file is always removed on success or failure.
func (e *Engine) RestoreFromBackup(ctx context.Context, databaseID, runID, targetID string, clean bool, httpClient *http.Client) (*store.Restore, error) {
	if err := e.tryLockApp(databaseID, LockDBRestore); err != nil {
		return nil, err
	}
	defer e.unlockApp(databaseID)

	db, err := e.store.GetDatabase(ctx, databaseID)
	if err != nil {
		return nil, err
	}
	run, err := e.store.GetBackupRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.DatabaseID != databaseID {
		return nil, errors.New("backup does not belong to this database")
	}
	var tgt *store.BackupTarget
	for i := range run.Targets {
		if run.Targets[i].ID == targetID && run.Targets[i].Status == store.BackupStatusSucceeded {
			tgt = &run.Targets[i]
			break
		}
	}
	if tgt == nil {
		return nil, errors.New("backup copy not found or already pruned")
	}

	var srcPath string
	var cleanup string
	if tgt.DestinationKind == store.BackupDestKindLocal {
		srcPath = e.LocalBackupPath(tgt.ObjectKey)
		if _, err := os.Stat(srcPath); err != nil {
			return nil, fmt.Errorf("local backup file is missing: %w", err)
		}
	} else {
		d, err := e.store.GetBackupDestination(ctx, tgt.DestinationID)
		if err != nil {
			return nil, fmt.Errorf("destination no longer exists: %w", err)
		}
		client, err := e.NewBackupS3Client(d, httpClient)
		if err != nil {
			return nil, err
		}
		size := run.SizeBytes
		if hs, herr := client.HeadObject(ctx, tgt.ObjectKey); herr == nil && hs > 0 {
			size = hs
		}
		// Free-space check: dump size * 2 (staging copy + pre-restore dump).
		if err := e.needDisk(ctx, size*2); err != nil {
			return nil, fmt.Errorf("not enough free disk space to stage backup (%d bytes × 2 needed): %w", size, err)
		}
		if err := os.MkdirAll(e.cfg.BackupsDir, 0o700); err != nil {
			return nil, err
		}
		staging := filepath.Join(e.cfg.BackupsDir, fmt.Sprintf(".restore-staging-%s-%s.dump", run.ID, randomHex(4)))
		cleanup = staging
		rc, _, err := client.GetObject(ctx, tgt.ObjectKey)
		if err != nil {
			return nil, errors.New(e.maskBackupErr(d, err))
		}
		f, err := os.OpenFile(staging, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			_ = rc.Close()
			return nil, err
		}
		_, copyErr := io.Copy(f, rc)
		_ = rc.Close()
		syncErr := f.Sync()
		closeErr := f.Close()
		if copyErr != nil || syncErr != nil || closeErr != nil {
			_ = os.Remove(staging)
			if copyErr != nil {
				return nil, fmt.Errorf("downloading backup from S3: %w", copyErr)
			}
			if syncErr != nil {
				return nil, syncErr
			}
			return nil, closeErr
		}
		srcPath = staging
	}
	if cleanup != "" {
		defer func() { _ = os.Remove(cleanup) }()
	}

	rec := &store.Restore{
		DatabaseID: db.ID,
		FileName:   run.FileName,
		FileSize:   run.SizeBytes,
		Options:    fmt.Sprintf(`{"format":"dump","clean":%t,"backup_run_id":%q}`, clean, run.ID),
	}
	return e.recordedRestore(ctx, db, rec, fmt.Sprintf("backup %s (%s)", run.FileName, tgt.DestinationName), srcPath, clean)
}

// recordedRestore restores a dump that is already on the server and keeps the outcome in the
// database's list of restores and in the audit log.
func (e *Engine) recordedRestore(ctx context.Context, db *store.Database, rec *store.Restore, what, srcPath string, clean bool) (*store.Restore, error) {
	if err := e.store.StartRestore(context.WithoutCancel(ctx), rec); err != nil {
		return nil, err
	}
	e.auditDatabase(ctx, db, "db_restore", fmt.Sprintf("Started restoring %s into database %s", what, db.Name),
		map[string]any{"outcome": "started", "restore_id": rec.ID})

	output, preBytes, err := e.runRestoreFromPath(ctx, db, srcPath, UploadOptions{Format: "dump", Clean: clean})
	status := store.RestoreSucceeded
	if err != nil {
		status = store.RestoreFailed
		output += "\n" + err.Error()
	}
	_ = e.store.FinishRestore(context.WithoutCancel(ctx), rec.ID, status, output, preBytes)
	msg := fmt.Sprintf("Restore of %s into database %s: %s", what, db.Name, status)
	if err != nil {
		msg += ": " + err.Error()
	}
	e.auditDatabase(ctx, db, "db_restore", msg,
		map[string]any{"outcome": status, "restore_id": rec.ID})
	rec.Status = status
	rec.Output = output
	return rec, err
}

// putBackSuffix marks an old copy that is being put back: the restore writes the current data to its place.
const putBackSuffix = ".putback"

// PutOldDataBack restores the copy that was made before the last restore. The data it replaces becomes
// the new copy, so it can be undone too; when it fails, the old copy stays (DB-10).
func (e *Engine) PutOldDataBack(ctx context.Context, databaseID string) (*store.Restore, error) {
	if err := e.tryLockApp(databaseID, LockDBRestore); err != nil {
		return nil, err
	}
	defer e.unlockApp(databaseID)
	db, err := e.store.GetDatabase(ctx, databaseID)
	if err != nil {
		return nil, err
	}
	kept := e.PreRestoreDumpPath(db.ID)
	fi, err := os.Stat(kept)
	if err != nil {
		return nil, errors.New("there is no copy of the old data")
	}
	old := kept + putBackSuffix
	_ = os.Remove(old)
	if err := os.Link(kept, old); err != nil {
		return nil, err
	}
	rec, err := e.recordedRestore(ctx, db, &store.Restore{
		DatabaseID: db.ID, FileName: "old data of " + fi.ModTime().UTC().Format("2006-01-02 15:04") + " UTC", FileSize: fi.Size(),
		Options: `{"format":"dump","clean":true,"put_back":true}`,
	}, "the old data", old, true)
	if err != nil {
		_ = os.Rename(old, kept)
		return rec, err
	}
	_ = os.Remove(old)
	return rec, nil
}

// OpenBackupDownload returns a streaming reader for downloading a backup copy (local or S3).
func (e *Engine) OpenBackupDownload(ctx context.Context, databaseID, runID, targetID string, httpClient *http.Client) (io.ReadCloser, string, int64, error) {
	run, err := e.store.GetBackupRun(ctx, runID)
	if err != nil {
		return nil, "", 0, err
	}
	if run.DatabaseID != databaseID {
		return nil, "", 0, errors.New("backup does not belong to this database")
	}
	var tgt *store.BackupTarget
	for i := range run.Targets {
		if run.Targets[i].ID == targetID && run.Targets[i].Status == store.BackupStatusSucceeded {
			tgt = &run.Targets[i]
			break
		}
	}
	if tgt == nil {
		return nil, "", 0, errors.New("backup copy not found or already pruned")
	}
	if tgt.DestinationKind == store.BackupDestKindLocal {
		f, err := os.Open(e.LocalBackupPath(tgt.ObjectKey))
		if err != nil {
			return nil, "", 0, err
		}
		info, _ := f.Stat()
		var sz int64
		if info != nil {
			sz = info.Size()
		}
		return f, run.FileName, sz, nil
	}
	d, err := e.store.GetBackupDestination(ctx, tgt.DestinationID)
	if err != nil {
		return nil, "", 0, err
	}
	client, err := e.NewBackupS3Client(d, httpClient)
	if err != nil {
		return nil, "", 0, err
	}
	rc, sz, err := client.GetObject(ctx, tgt.ObjectKey)
	if err != nil {
		return nil, "", 0, errors.New(e.maskBackupErr(d, err))
	}
	return rc, run.FileName, sz, nil
}

// LocalBackupsSizeBytes returns the total size in bytes of local backup files under BackupsDir.
func (e *Engine) LocalBackupsSizeBytes() int64 {
	if e.cfg.BackupsDir == "" {
		return 0
	}
	var total int64
	_ = filepath.WalkDir(e.cfg.BackupsDir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

// unused import guard
var _ = strconv.Itoa
