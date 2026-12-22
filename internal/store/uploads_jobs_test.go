package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// VOL-9, DB-10, migration 0012: one active upload per target, parts only at the received offset, a
// finished upload frees the target, untouched uploads are found for the 24 h cleanup.
func TestUploadsStore_VOL9(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	u := &Upload{TargetKind: UploadVolume, TargetID: "vol_x", FileName: "tiles.tar.gz", FileSize: 100, FileMtime: "2026-12-01T10:00:00Z", Options: `{"app_id":"app_a"}`}
	if err := st.CreateUpload(ctx, u); err != nil {
		t.Fatal(err)
	}
	if u.ID == "" || u.Status != UploadReceiving {
		t.Fatalf("created %+v", u)
	}
	other := &Upload{TargetKind: UploadVolume, TargetID: "vol_x", FileName: "b.tar", FileSize: 5, FileMtime: "x"}
	if err := st.CreateUpload(ctx, other); !errors.Is(err, ErrUploadActive) {
		t.Fatalf("second upload into the same volume: %v", err)
	}
	if err := st.CreateUpload(ctx, &Upload{TargetKind: UploadRestore, TargetID: "vol_x", FileName: "a.dump", FileSize: 5, FileMtime: "x"}); err != nil {
		t.Fatalf("another target kind is another target: %v", err)
	}
	if got, err := st.ActiveUpload(ctx, UploadVolume, "vol_x"); err != nil || got.ID != u.ID {
		t.Fatalf("active upload %+v %v", got, err)
	}

	if ok, err := st.AdvanceUpload(ctx, u.ID, 0, 40); err != nil || !ok {
		t.Fatalf("first part: %v %v", ok, err)
	}
	if ok, _ := st.AdvanceUpload(ctx, u.ID, 0, 40); ok {
		t.Fatal("a part at an old offset was counted twice")
	}
	if got, _ := st.GetUpload(ctx, u.ID); got.Received != 40 {
		t.Fatalf("received %d", got.Received)
	}

	stale, err := st.ListStaleUploads(ctx, time.Now().Add(time.Hour))
	if err != nil || len(stale) != 2 {
		t.Fatalf("stale %d %v", len(stale), err)
	}
	if stale, _ := st.ListStaleUploads(ctx, time.Now().Add(-time.Hour)); len(stale) != 0 {
		t.Fatalf("fresh uploads listed as stale: %d", len(stale))
	}

	if err := st.FinishUpload(ctx, u.ID, UploadDone, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ActiveUpload(ctx, UploadVolume, "vol_x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("finished upload still active: %v", err)
	}
	if err := st.CreateUpload(ctx, other); err != nil {
		t.Fatalf("a finished upload must free the volume: %v", err)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE uploads SET status = 'paused' WHERE id = ?`, other.ID); err == nil {
		t.Fatal("unknown upload status stored")
	}
}

// JOB-1, JOB-4, JOB-6, JOB-7: names unique per app, at most 20 jobs, the last 50 runs kept, jobs and
// runs deleted with the app.
func TestJobsStore_JOB(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	if err := st.CreateApp(ctx, testApp("shop")); err != nil {
		t.Fatal(err)
	}
	j := &Job{AppID: "app_shop", Name: "remind", Command: "php artisan remind", Schedule: "*-*-* 03:00:00", TimeLimitSec: 600}
	if err := st.CreateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateJob(ctx, &Job{AppID: "app_shop", Name: "remind", Command: "x", Schedule: "manual", TimeLimitSec: 60}); !errors.Is(err, ErrJobNameTaken) {
		t.Fatalf("duplicate name: %v", err)
	}
	for i := 1; i < MaxJobsPerApp; i++ {
		if err := st.CreateJob(ctx, &Job{AppID: "app_shop", Name: fmt.Sprintf("j%d", i), Command: "x", Schedule: "manual", TimeLimitSec: 60}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CreateJob(ctx, &Job{AppID: "app_shop", Name: "one-too-many", Command: "x", Schedule: "manual", TimeLimitSec: 60}); !errors.Is(err, ErrTooManyJobs) {
		t.Fatalf("job %d: %v", MaxJobsPerApp+1, err)
	}

	j.Command, j.Schedule = "php artisan remind --all", "manual"
	if err := st.UpdateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.GetJob(ctx, j.ID); got.Command != j.Command || got.Schedule != "manual" {
		t.Fatalf("updated %+v", got)
	}

	var first string
	for i := 0; i < KeepJobRuns+3; i++ {
		r := &JobRun{JobID: j.ID, Trigger: JobTriggerSchedule}
		if err := st.StartJobRun(ctx, r); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = r.ID
		}
		code := i
		if err := st.FinishJobRun(ctx, r.ID, JobRunSucceeded, &code, fmt.Sprintf("run %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	runs, err := st.ListJobRuns(ctx, j.ID)
	if err != nil || len(runs) != KeepJobRuns {
		t.Fatalf("kept %d runs: %v", len(runs), err)
	}
	if runs[0].Output != fmt.Sprintf("run %d", KeepJobRuns+2) || runs[0].FinishedAt == nil || runs[0].ExitCode == nil {
		t.Fatalf("newest run first: %+v", runs[0])
	}
	for _, r := range runs {
		if r.ID == first {
			t.Fatal("the oldest run was kept")
		}
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE job_runs SET status = 'paused' WHERE id = ?`, runs[0].ID); err == nil {
		t.Fatal("unknown run status stored")
	}

	if err := st.DeleteApp(ctx, "app_shop"); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = st.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM jobs) + (SELECT COUNT(*) FROM job_runs)`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d jobs and runs left after the app was deleted", n)
	}
}

// DB-10: the restore history belongs to the database and goes with it.
func TestRestoresStore_DB10(t *testing.T) {
	ctx, st := context.Background(), openTestStore(t)
	db := testDatabase("main")
	if err := st.CreateDatabase(ctx, db); err != nil {
		t.Fatal(err)
	}
	r := &Restore{DatabaseID: db.ID, FileName: "osm.dump", FileSize: 5 << 20, Options: `{"clean":true}`}
	if err := st.StartRestore(ctx, r); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishRestore(ctx, r.ID, RestoreSucceeded, "pg_restore: done", 4096); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListRestores(ctx, db.ID)
	if err != nil || len(list) != 1 || list[0].Status != RestoreSucceeded || list[0].PreDumpBytes != 4096 || list[0].FinishedAt == nil {
		t.Fatalf("restores %+v %v", list, err)
	}
	if err := st.DeleteDatabase(ctx, db.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.ListRestores(ctx, db.ID); len(list) != 0 {
		t.Fatalf("restores left after the database was deleted: %d", len(list))
	}
}
