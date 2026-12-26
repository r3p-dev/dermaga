package deploy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dermaga/internal/host"
	"dermaga/internal/store"
)

type fakeBackupS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	failPut bool
	deleted []string
}

func (f *fakeBackupS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := strings.TrimPrefix(r.URL.Path, "/")
	switch r.Method {
	case http.MethodPut:
		if f.failPut {
			http.Error(w, "s3 unreachable", http.StatusBadGateway)
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.objects[key] = b
		w.WriteHeader(http.StatusOK)
	case http.MethodHead:
		b, ok := f.objects[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(b)))
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		b, ok := f.objects[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(b)))
		_, _ = w.Write(b)
	case http.MethodDelete:
		f.deleted = append(f.deleted, key)
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "unexpected", http.StatusBadRequest)
	}
}

type streamFakeHost struct {
	*host.FakeHost
	streamFn func(ctx context.Context, w io.Writer, name string, args ...string) error
}

func (s *streamFakeHost) StreamOutput(ctx context.Context, w io.Writer, name string, args ...string) error {
	if s.streamFn != nil {
		return s.streamFn(ctx, w, name, args...)
	}
	return s.FakeHost.StreamOutput(ctx, w, name, args...)
}

func setupBackupEngine(t *testing.T) (*Engine, *store.Store, *streamFakeHost, *store.Database, *time.Time) {
	t.Helper()
	base := host.NewFakeHost()
	fh := &streamFakeHost{FakeHost: base}
	eng, st, key := setupReleaseCmdEngine(t, base)
	eng.host = fh
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	eng.cfg.BackupsDir = filepath.Join(t.TempDir(), "backups")
	eng.cfg.PreRestoreDir = filepath.Join(t.TempDir(), "pre-restore")
	eng.cfg.UserUnitDir = filepath.Join(t.TempDir(), "units")
	eng.cfg.BinaryPath = "/home/server/.local/bin/dermaga"
	eng.cfg.Now = func() time.Time { return now }
	eng.baseCtx = context.Background()

	ctx := context.Background()
	proj := &store.Project{ID: "prj_bk1", Name: "bkproj"}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	envID, _ := st.ProjectEnvironmentID(ctx, proj.ID)
	creds, err := SealEnvMap(key, databaseCredentialsColumn, map[string]string{
		"username": "dermaga", "password": "super-secret-db-password", "database": "app",
	})
	if err != nil {
		t.Fatal(err)
	}
	db := &store.Database{
		ID: "db_bk1", EnvironmentID: envID, Name: "pgmain",
		Engine: store.EnginePostgres, Version: "18", MajorVersion: 18,
		ImageRef: "docker.io/library/postgres:18", ImageDigest: "sha256:abc",
		VolumeID: "vol_bk1", VolumeName: "db-pgmain-data", MountPath: "/var/lib/postgresql",
		DesiredState: store.DatabaseRunning, CredentialsEncrypted: creds,
		MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 256,
	}
	if err := st.CreateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}
	return eng, st, fh, db, &now
}

func TestBackupSchedule_InstallsPersistentTimerAndValidates(t *testing.T) {
	eng, _, fh, db, _ := setupBackupEngine(t)
	ctx := context.Background()

	sc := &store.BackupSchedule{
		DatabaseID:     db.ID,
		Enabled:        true,
		ScheduleKind:   store.BackupScheduleInterval,
		DailyTime:      "03:00",
		IntervalHours:  1,
		KeepCount:      3,
		DestinationIDs: []string{store.BackupDestLocalID},
	}
	if err := eng.SaveBackupSchedule(ctx, sc); err != nil {
		t.Fatalf("SaveBackupSchedule: %v", err)
	}
	timerBytes, err := fh.ReadFile(filepath.Join(eng.cfg.UserUnitDir, BackupUnitName(db.ID, "timer")))
	if err != nil {
		t.Fatalf("expected timer unit: %v", err)
	}
	timer := string(timerBytes)
	if !strings.Contains(timer, "Persistent=true") || !strings.Contains(timer, "OnCalendar=*-*-* 00/1:00:00") {
		t.Fatalf("unexpected timer content:\n%s", timer)
	}
	svcBytes, err := fh.ReadFile(filepath.Join(eng.cfg.UserUnitDir, BackupUnitName(db.ID, "service")))
	if err != nil {
		t.Fatalf("expected service unit: %v", err)
	}
	if !strings.Contains(string(svcBytes), `"backup" "run" "`+db.ID+`"`) {
		t.Fatalf("unexpected service content:\n%s", string(svcBytes))
	}
	if !strings.Contains(string(svcBytes), "After=dermaga.service") || !strings.Contains(string(svcBytes), "Wants=dermaga.service") {
		t.Fatalf("backup service must wait for dermaga.service on boot catch-up:\n%s", string(svcBytes))
	}

	// Disable removes timer
	sc.Enabled = false
	if err := eng.SaveBackupSchedule(ctx, sc); err != nil {
		t.Fatalf("disable schedule: %v", err)
	}
	if _, err := fh.Stat(filepath.Join(eng.cfg.UserUnitDir, BackupUnitName(db.ID, "timer"))); err == nil {
		t.Fatal("expected timer removed when disabled")
	}
}

func TestBackupRun_StreamingRetentionFailureNoPruneAndRestoreStagingCleanup(t *testing.T) {
	eng, st, fh, db, now := setupBackupEngine(t)
	ctx := context.Background()

	fs := &fakeBackupS3{objects: map[string][]byte{"bkt/foreign/do-not-delete.dump": []byte("foreign")}}
	ts := httptest.NewServer(fs)
	defer ts.Close()

	sealedCreds, err := SealBackupS3Creds(eng.cfg.MasterKey, BackupS3Creds{AccessKey: "ak1", SecretKey: "sk-secret"})
	if err != nil {
		t.Fatal(err)
	}
	s3d := &store.BackupDestination{
		Name: "MinIO Test", Kind: store.BackupDestKindS3,
		Endpoint: ts.URL, Region: "us-east-1", Bucket: "bkt", Prefix: "dermaga",
		CredentialsEncrypted: sealedCreds, RequestSSE: true,
	}
	if err := st.CreateBackupDestination(ctx, s3d); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveBackupSchedule(ctx, &store.BackupSchedule{
		DatabaseID:     db.ID,
		Enabled:        true,
		ScheduleKind:   store.BackupScheduleInterval,
		IntervalHours:  1,
		KeepCount:      2,
		DestinationIDs: []string{store.BackupDestLocalID, s3d.ID},
	}); err != nil {
		t.Fatal(err)
	}

	// Provide enough disk space for backup and restore staging checks.
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "df" {
			return []byte("1B-blocks Used Avail Use%\n107374182400 10737418240 96636764160 10%\n"), nil
		}
		return nil, nil
	}
	dumpPayload := []byte("PGDMP-fake-custom-format-dump-data")
	sum := sha256.Sum256(dumpPayload)
	fh.streamFn = func(_ context.Context, w io.Writer, name string, args ...string) error {
		_, err := w.Write(dumpPayload)
		return err
	}

	// Run 3 backups (1 second apart). S3 keep_count=2 should prune #1; local keeps by DAYS (default 3), so all 3 stay!
	var runs []*store.BackupRun
	for i := 0; i < 3; i++ {
		*now = now.Add(time.Second)
		r, err := eng.RunDatabaseBackupSync(ctx, db.ID, store.BackupTriggerSchedule, ts.Client())
		if err != nil {
			t.Fatalf("backup %d: %v", i, err)
		}
		if r.Status != store.BackupStatusSucceeded || r.SHA256 != hex.EncodeToString(sum[:]) || r.SizeBytes != int64(len(dumpPayload)) {
			t.Fatalf("unexpected run %d: %+v", i, r)
		}
		runs = append(runs, r)
	}

	// S3 should have 2 dermaga backups + 1 foreign untouched object.
	fs.mu.Lock()
	s3ObjCount := len(fs.objects)
	_, hasForeign := fs.objects["bkt/foreign/do-not-delete.dump"]
	deletedCount := len(fs.deleted)
	fs.mu.Unlock()
	if s3ObjCount != 3 || !hasForeign || deletedCount != 1 {
		t.Fatalf("expected S3 keep_count=2 + foreign untouched (total 3, deleted 1), got total=%d foreign=%v deleted=%d", s3ObjCount, hasForeign, deletedCount)
	}

	// Local backup should keep all 3 (within 3 days).
	if eng.LocalBackupsSizeBytes() != int64(3*len(dumpPayload)) {
		t.Fatalf("expected 3 local backup files, got %d bytes", eng.LocalBackupsSizeBytes())
	}

	// Unreachable S3: run fails, records backup_failed in Activity, does NOT prune S3!
	fs.mu.Lock()
	fs.failPut = true
	fs.mu.Unlock()
	*now = now.Add(time.Second)
	rFail, err := eng.RunDatabaseBackupSync(ctx, db.ID, store.BackupTriggerSchedule, ts.Client())
	if err != nil {
		t.Fatalf("failed backup returned unexpected sync error: %v", err)
	}
	if rFail.Status != store.BackupStatusFailed {
		t.Fatalf("expected failed status, got %s", rFail.Status)
	}
	fs.mu.Lock()
	deletedAfterFail := len(fs.deleted)
	fs.mu.Unlock()
	if deletedAfterFail != deletedCount {
		t.Fatalf("S3 must NOT be pruned when upload failed: before=%d after=%d", deletedCount, deletedAfterFail)
	}
	logs, _ := st.ListAuditLogs(ctx, store.AuditFilter{Limit: 20})
	foundFail := false
	for _, l := range logs {
		if l.Event == "backup_failed" {
			foundFail = true
			break
		}
	}
	if !foundFail {
		t.Fatal("expected backup_failed event in Activity audit logs")
	}

	// Restore from S3 (latest succeeded run) cleans up staging file on both success and failure.
	var s3TargetID string
	for _, tgt := range runs[2].Targets {
		if tgt.DestinationID == s3d.ID {
			s3TargetID = tgt.ID
		}
	}
	fh.InterruptibleMock = func(_ context.Context, _ io.Reader, _ io.Writer, name string, args ...string) error {
		return nil
	}
	rec, err := eng.RestoreFromBackup(ctx, db.ID, runs[2].ID, s3TargetID, true, ts.Client())
	if err != nil || rec.Status != store.RestoreSucceeded {
		t.Fatalf("RestoreFromBackup success path: rec=%+v err=%v", rec, err)
	}
	assertNoStagingFiles(t, eng.cfg.BackupsDir)

	// Restore failure path also removes staging file.
	fh.InterruptibleMock = func(_ context.Context, _ io.Reader, _ io.Writer, name string, args ...string) error {
		return errors.New("pg_restore boom")
	}
	_, err = eng.RestoreFromBackup(ctx, db.ID, runs[2].ID, s3TargetID, true, ts.Client())
	if err == nil {
		t.Fatal("expected restore failure")
	}
	assertNoStagingFiles(t, eng.cfg.BackupsDir)
}

func assertNoStagingFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".restore-staging-") {
			t.Fatalf("leftover restore staging file: %s", e.Name())
		}
	}
}
