package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestBackupsStore_DestinationsScheduleAndRuns(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	// Seeded built-in local destination with default 3 days retention
	dests, err := st.ListBackupDestinations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(dests) != 1 || dests[0].ID != BackupDestLocalID || dests[0].LocalKeepDays != DefaultLocalKeepDays {
		t.Fatalf("unexpected seeded destinations: %+v", dests)
	}

	// Cannot delete built-in local destination
	if err := st.DeleteBackupDestination(ctx, BackupDestLocalID); err == nil {
		t.Fatal("expected error deleting built-in local destination")
	}

	// Create S3 destination
	s3d := &BackupDestination{
		Name:                 "Cloudflare R2",
		Kind:                 BackupDestKindS3,
		Endpoint:             "https://acct.r2.cloudflarestorage.com",
		Region:               "auto",
		Bucket:               "dermaga-backups",
		Prefix:               "prod",
		CredentialsEncrypted: "enc",
		RequestSSE:           true,
	}
	if err := st.CreateBackupDestination(ctx, s3d); err != nil {
		t.Fatalf("CreateBackupDestination: %v", err)
	}

	proj := &Project{ID: "prj_bk", Name: "bkproj"}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatal(err)
	}
	envID, err := st.ProjectEnvironmentID(ctx, proj.ID)
	if err != nil {
		t.Fatal(err)
	}
	db := &Database{
		ID: "db_bk", EnvironmentID: envID, Name: "pgbk",
		Engine: EnginePostgres, Version: "18", MajorVersion: 18,
		ImageRef: "docker.io/library/postgres:18", ImageDigest: "sha256:abc",
		VolumeID: "vol_bk", VolumeName: "db-pgbk-data", MountPath: "/var/lib/postgresql",
		DesiredState: DatabaseRunning, CredentialsEncrypted: "cred",
		MemoryLimit: "512m", CPULimit: "1.0", PidsLimit: 256,
	}
	if err := st.CreateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}

	sc := &BackupSchedule{
		DatabaseID:     db.ID,
		Enabled:        true,
		ScheduleKind:   BackupScheduleInterval,
		DailyTime:      "03:00",
		IntervalHours:  1,
		KeepCount:      5,
		DestinationIDs: []string{BackupDestLocalID, s3d.ID},
	}
	if err := st.SaveBackupSchedule(ctx, sc); err != nil {
		t.Fatalf("SaveBackupSchedule: %v", err)
	}
	gotSc, err := st.GetBackupSchedule(ctx, db.ID)
	if err != nil || !gotSc.Enabled || gotSc.IntervalHours != 1 || gotSc.KeepCount != 5 || len(gotSc.DestinationIDs) != 2 {
		t.Fatalf("unexpected schedule: %+v err=%v", gotSc, err)
	}

	run := &BackupRun{DatabaseID: db.ID, Trigger: BackupTriggerManual, FileName: "pgbk-1.dump"}
	if err := st.CreateBackupRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	tgt := &BackupTarget{
		RunID: run.ID, DestinationID: s3d.ID, DestinationName: s3d.Name,
		DestinationKind: s3d.Kind, Status: BackupStatusRunning, ObjectKey: "prod/pgbk/pgbk-1.dump",
	}
	if err := st.CreateBackupTarget(ctx, tgt); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateBackupTarget(ctx, tgt.ID, BackupStatusSucceeded, tgt.ObjectKey, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishBackupRun(ctx, run.ID, BackupStatusSucceeded, 1234, "deadbeef", ""); err != nil {
		t.Fatal(err)
	}

	runs, total, err := st.ListBackupRuns(ctx, db.ID, 10, 0)
	if err != nil || total != 1 || len(runs) != 1 || len(runs[0].Targets) != 1 {
		t.Fatalf("ListBackupRuns: total=%d runs=%+v err=%v", total, runs, err)
	}
	if runs[0].Encryption != BackupEncryptionNone || runs[0].Format != BackupFormatPgDumpFC {
		t.Fatalf("unexpected format/encryption: %+v", runs[0])
	}
}
