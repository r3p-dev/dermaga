package server

import (
	"context"
	"net/http"
	"testing"
	"time"

	"dermaga/internal/store"
)

func TestBackupSafety_BAK(t *testing.T) {
	srv, st, _, token, _ := setupDatabaseServer(t)
	ctx := context.Background()
	id := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"}).Database.ID
	state := func() BackupSafety {
		t.Helper()
		return decode[DatabaseDetailResponse](t, doAPIReq(srv, http.MethodGet, "/api/databases/"+id, token, nil).Body.Bytes()).Backup
	}
	want := func(when, state string, got BackupSafety) {
		t.Helper()
		if got.State != state {
			t.Errorf("%s: %+v, want %s", when, got, state)
		}
	}
	want("new", "none", state())

	other := &store.BackupDestination{ID: "bdest_1", Name: "elsewhere", Kind: store.BackupDestKindS3, Bucket: "b", Endpoint: "https://s3.example.com"}
	if err := st.CreateBackupDestination(ctx, other); err != nil {
		t.Fatal(err)
	}
	run := func(status, kind string) {
		t.Helper()
		r := &store.BackupRun{DatabaseID: id, Trigger: store.BackupTriggerSchedule, FileName: "a.dump"}
		if err := st.CreateBackupRun(ctx, r); err != nil {
			t.Fatal(err)
		}
		dest := map[string]string{store.BackupDestKindS3: "bdest_1", store.BackupDestKindLocal: store.BackupDestLocalID}[kind]
		target := &store.BackupTarget{RunID: r.ID, DestinationID: dest, DestinationName: "x", DestinationKind: kind}
		if err := st.CreateBackupTarget(ctx, target); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateBackupTarget(ctx, target.ID, status, "k", ""); err != nil {
			t.Fatal(err)
		}
		if err := st.FinishBackupRun(ctx, r.ID, status, 1, "", "no room"); err != nil {
			t.Fatal(err)
		}
	}
	run(store.BackupStatusSucceeded, store.BackupDestKindLocal)
	want("by hand, no schedule", "off", state())
	sc := &store.BackupSchedule{DatabaseID: id, Enabled: true, ScheduleKind: store.BackupScheduleDaily, DailyTime: "02:00", IntervalHours: 6, KeepCount: 7, DestinationIDs: []string{store.BackupDestLocalID}}
	if err := st.SaveBackupSchedule(ctx, sc); err != nil {
		t.Fatal(err)
	}
	want("only here", "local", state())
	run(store.BackupStatusSucceeded, store.BackupDestKindS3)
	got := state()
	want("elsewhere", "safe", got)
	if !got.Elsewhere || got.LastGoodAt == nil || got.NextAt == "" {
		t.Errorf("safe without its facts: %+v", got)
	}
	run(store.BackupStatusFailed, store.BackupDestKindS3)
	if got = state(); got.State != "failed" || got.Problem != "no room" {
		t.Errorf("failed: %+v", got)
	}
	run(store.BackupStatusSucceeded, store.BackupDestKindS3)
	srv.cfg.Now = func() time.Time { return time.Now().Add(49 * time.Hour) }
	want("two days without one", "late", func() BackupSafety { b, _ := srv.backupSafety(ctx, id); return b }())
}

func TestBackupIsLate_BAK(t *testing.T) {
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.Local) }
	daily := store.BackupSchedule{ScheduleKind: store.BackupScheduleDaily, DailyTime: "02:00"}
	often := store.BackupSchedule{ScheduleKind: store.BackupScheduleInterval, IntervalHours: 6}
	for _, c := range []struct {
		what             string
		sc               store.BackupSchedule
		good, saved, now time.Time
		late             bool
	}{
		{"last night", daily, at(20, 2, 1), at(1, 0, 0), at(20, 15, 0), false},
		{"the night before, tonight's may still run", daily, at(19, 2, 1), at(1, 0, 0), at(20, 2, 30), false},
		{"last night's did not come", daily, at(19, 2, 1), at(1, 0, 0), at(20, 3, 1), true},
		{"before midnight", daily, at(19, 2, 1), at(1, 0, 0), at(19, 23, 0), false},
		{"every 6 hours", often, at(20, 6, 1), at(1, 0, 0), at(20, 12, 30), false},
		{"every 6 hours, one did not come", often, at(20, 6, 1), at(1, 0, 0), at(20, 13, 1), true},
		{"schedule changed after the planned time", daily, at(19, 16, 0), at(20, 10, 0), at(20, 11, 0), false},
		{"schedule changed, but the backup is old", daily, at(10, 2, 1), at(20, 10, 0), at(20, 11, 0), true},
	} {
		c.sc.UpdatedAt = c.saved.UTC().Format(time.RFC3339)
		due, next := backupTimes(&c.sc, c.now)
		if got := backupIsLate(&c.sc, c.good.UTC().Format(time.RFC3339), due, c.now); got != c.late {
			t.Errorf("%s: late=%v (due %s)", c.what, got, due)
		}
		if !next.After(c.now) {
			t.Errorf("%s: next %s", c.what, next)
		}
	}
}

func TestDatabaseLogSummary_LOG(t *testing.T) {
	srv, _, fh, token, _ := setupDatabaseServer(t)
	id := createDB(t, srv, token, CreateDatabaseRequest{ProjectID: store.DefaultProjectID, Name: "main"}).Database.ID
	var args []string
	fh.StreamMock = func(_ context.Context, _ []string, onLine func(string), _ string, a ...string) error {
		args = a
		for _, l := range []string{
			"2026-12-23 02:00:00.000 UTC [31] LOG:  duration: 1201.788 ms  statement: SELECT 'ERROR:  no'",
			"2026-12-23 02:00:01.000 UTC [31] LOG:  checkpoint complete",
			"2026-12-23 02:00:02.000 UTC [31] ERROR:  relation \"x\" does not exist",
			"2026-12-23 02:00:02.000 UTC [31] STATEMENT:  select * from x",
			"2026-12-23 02:00:03.000 UTC [32] FATAL:  password authentication failed",
		} {
			onLine(l)
		}
		return nil
	}
	rr := doAPIReq(srv, http.MethodGet, "/api/databases/"+id+"/logs/summary?since=7d", token, nil)
	if got := decode[DatabaseLogSummary](t, rr.Body.Bytes()); got.Slow != 1 || got.Errors != 2 || got.SlowMS != 1000 {
		t.Errorf("%d %+v", rr.Code, got)
	}
	if args[len(args)-1] != "--since=-7days" {
		t.Errorf("journalctl %q", args)
	}
	if rr = doAPIReq(srv, http.MethodGet, "/api/databases/"+id+"/logs/summary?since=2y", token, nil); rr.Code != http.StatusBadRequest {
		t.Errorf("unknown period: %d", rr.Code)
	}
}
