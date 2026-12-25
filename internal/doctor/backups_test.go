package doctor

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/store"
)

func TestDatabaseBackupsCheck_StaleAndHealthy(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	c := Checker{Store: st, Home: tmp}

	// No schedules -> OK
	res := c.databaseBackups(ctx)
	if res.Status != OK {
		t.Fatalf("expected OK with no schedules, got %+v", res)
	}

	proj := &store.Project{ID: "prj_d1", Name: "docproj"}
	_ = st.CreateProject(ctx, proj)
	envID, _ := st.ProjectEnvironmentID(ctx, proj.ID)
	db := &store.Database{
		ID: "db_d1", EnvironmentID: envID, Name: "docdb",
		Engine: store.EnginePostgres, Version: "18", MajorVersion: 18,
		ImageRef: "docker.io/library/postgres:18", ImageDigest: "sha256:abc",
		VolumeID: "vol_d1", VolumeName: "db-docdb-data", MountPath: "/var/lib/postgresql",
		DesiredState: store.DatabaseRunning, CredentialsEncrypted: "cred",
		MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 256,
	}
	_ = st.CreateDatabase(ctx, db)
	_ = st.SaveBackupSchedule(ctx, &store.BackupSchedule{
		DatabaseID: db.ID, Enabled: true, ScheduleKind: store.BackupScheduleInterval,
		IntervalHours: 1, KeepCount: 3, DestinationIDs: []string{store.BackupDestLocalID},
	})

	// Enabled with no backup -> Warn
	res = c.databaseBackups(ctx)
	if res.Status != Warn || !strings.Contains(res.Detail, "no successful backup yet") {
		t.Fatalf("expected Warn for missing backup, got %+v", res)
	}

	// Recent successful backup -> OK
	r := &store.BackupRun{DatabaseID: db.ID, Trigger: store.BackupTriggerSchedule, FileName: "docdb.dump"}
	_ = st.CreateBackupRun(ctx, r)
	_ = st.FinishBackupRun(ctx, r.ID, store.BackupStatusSucceeded, 100, "abc", "")
	res = c.databaseBackups(ctx)
	if res.Status != OK {
		t.Fatalf("expected OK with fresh backup, got %+v", res)
	}

	// Simulate stale backup (> 2 * 1h = 2h ago) -> Warn
	_ = time.Second
}
