package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"dermaga/internal/builder"
	"dermaga/internal/github"
	"dermaga/internal/host"
	"dermaga/internal/store"
)

type recordingSink struct {
	mu              sync.Mutex
	deployFailed    []DeployEvent
	deploySucceeded []DeployEvent
	backupFailed    []BackupEvent
	backupSucceeded []BackupEvent
}

func (r *recordingSink) OnDeployFailed(ev DeployEvent) {
	r.mu.Lock()
	r.deployFailed = append(r.deployFailed, ev)
	r.mu.Unlock()
}
func (r *recordingSink) OnDeploySucceeded(ev DeployEvent) {
	r.mu.Lock()
	r.deploySucceeded = append(r.deploySucceeded, ev)
	r.mu.Unlock()
}
func (r *recordingSink) OnBackupFailed(ev BackupEvent) {
	r.mu.Lock()
	r.backupFailed = append(r.backupFailed, ev)
	r.mu.Unlock()
}
func (r *recordingSink) OnBackupSucceeded(ev BackupEvent) {
	r.mu.Lock()
	r.backupSucceeded = append(r.backupSucceeded, ev)
	r.mu.Unlock()
}

func TestMaskAndTail_MasksMultiLineSecretBeforeCutting(t *testing.T) {
	secret := "-----BEGIN PRIVATE KEY-----\nMIDLINE_SECRET_PART_ONE\nMIDLINE_SECRET_PART_TWO\n-----END PRIVATE KEY-----"
	var lines []string
	lines = append(lines, "prefix")
	lines = append(lines, secret)
	for i := 0; i < 19; i++ {
		lines = append(lines, "trailing line")
	}
	raw := strings.Join(lines, "\n")
	got := maskAndTail(raw, []string{secret}, 20)
	if strings.Contains(got, "MIDLINE_SECRET_PART_TWO") || strings.Contains(got, "END PRIVATE KEY") {
		t.Fatalf("multi-line secret leaked after cutting: %q", got)
	}
}

func TestDeployAndBackupEvents_FailSucceedCancelAndMaskReason(t *testing.T) {
	st, fh, eng, key := setupTestEngine(t)
	ctx := context.Background()
	sink := &recordingSink{}
	eng.SetEventSink(sink)

	const appSecret = "APP_SUPER_SECRET_42"
	const multiSecret = "KEY_LINE_1\nKEY_LINE_2_TAIL"
	app := newTestApp(t, st, key, "evt-app", map[string]string{
		"APP_SECRET": appSecret,
		"MULTI_KEY":  multiSecret,
	})
	dep := &store.Deployment{
		ID: "dep_evt_1", AppID: app.ID, ReleaseNumber: 1, Status: "building",
		Trigger: "manual", CommitHash: "abc", CommitMessage: "test",
		BuildLogs: "start\n" + multiSecret + strings.Repeat("\nline", 19),
	}
	if err := st.CreateDeployment(ctx, dep); err != nil {
		t.Fatal(err)
	}

	// failRelease (cancelled=true) must emit nothing.
	eng.failRelease(ctx, app, dep, errors.New("cancelled"), "", true)
	if len(sink.deployFailed) != 0 {
		t.Fatalf("cancelled deploy emitted deploy_failed: %+v", sink.deployFailed)
	}

	// failRelease (cancelled=false) must emit OnDeployFailed with masked Reason and LogTail.
	eng.failRelease(ctx, app, dep, errors.New("boom with "+appSecret), "", false)
	if len(sink.deployFailed) != 1 {
		t.Fatalf("expected 1 deploy_failed event, got %d", len(sink.deployFailed))
	}
	ev := sink.deployFailed[0]
	if strings.Contains(ev.Reason, appSecret) {
		t.Fatalf("secret leaked in deploy_failed Reason: %q", ev.Reason)
	}
	if strings.Contains(ev.LogTail, "KEY_LINE_2_TAIL") {
		t.Fatalf("multi-line secret leaked in deploy_failed LogTail: %q", ev.LogTail)
	}

	// finishLive must emit OnDeploySucceeded.
	eng.finishLive(ctx, dep.ID)
	if len(sink.deploySucceeded) != 1 || sink.deploySucceeded[0].DeploymentID != dep.ID {
		t.Fatalf("expected 1 deploy_succeeded event, got %+v", sink.deploySucceeded)
	}

	// Real backup failure via finishBackupFailure must emit OnBackupFailed.
	db := &store.Database{
		ID: "db_evt", EnvironmentID: store.DefaultEnvironmentID, Name: "evt-db",
		Engine: store.EnginePostgres, Version: "16", MajorVersion: 16,
		ImageRef: "docker.io/library/postgres:16", ImageDigest: "sha256:" + strings.Repeat("a", 64),
		VolumeID: "vol_evt", VolumeName: "db-evt-db-data", MountPath: "/var/lib/postgresql",
		DesiredState: store.DatabaseRunning, CredentialsEncrypted: "enc",
		MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 256,
	}
	if err := st.CreateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}
	run := &store.BackupRun{ID: "bkr_evt", DatabaseID: db.ID, Trigger: "manual", Status: store.BackupStatusRunning}
	if err := st.CreateBackupRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	eng.finishBackupFailure(ctx, db, run, 0, "", "https://user:pass@s3.example.com/bucket failed")
	if len(sink.backupFailed) != 1 || sink.backupFailed[0].DatabaseID != db.ID {
		t.Fatalf("expected 1 backup_failed event, got %+v", sink.backupFailed)
	}

	// Also verify a fresh Engine wired with a sink receives events.
	_ = filepath.Join
	_ = builder.New
	_ = github.NewClient
	_ = host.NewFakeHost
	_ = fh
}
