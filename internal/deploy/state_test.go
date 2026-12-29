package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dermaga/internal/host"
	"dermaga/internal/store"
	"dermaga/internal/webhook"
)

func startedEngine(t *testing.T) (*store.Store, *host.FakeHost, *Engine, []byte, context.Context) {
	t.Helper()
	s, fh, eng, key := setupTestEngine(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); eng.Wait() })
	_ = eng.Start(ctx)
	return s, fh, eng, key, ctx
}

func exists(fh *host.FakeHost, path string) bool { _, err := fh.Stat(path); return err == nil }

func hasAudit(t *testing.T, s *store.Store, appID, event, text string) bool {
	t.Helper()
	logs, err := s.ListAuditLogs(context.Background(), store.AuditFilter{AppID: &appID})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range logs {
		if l.Event == event && strings.Contains(l.Description, text) {
			return true
		}
	}
	return false
}

// A stopped app has no unit a reboot could start, keeps its route for the error page, and refuses
// every way to bring a container back except Start, which brings the same release (RUN-4).
func TestStopAndStartApp_RUN4(t *testing.T) {
	s, fh, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", map[string]string{"K": "v"})
	r1 := deployAndWait(t, s, eng, app.ID, "c1", "active")
	unit, env := filepath.Join(eng.cfg.QuadletDir, "app-shop-r1.container"), EnvFilePath(eng.cfg.EnvDir, "shop", 1)
	before, _ := fh.ReadFile(unit)

	if err := eng.StopApp(ctx, app.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	if !ran(fh, "systemctl", "--user", "stop", "app-shop-r1.service") || exists(fh, unit) || exists(fh, env) {
		t.Fatal("the service must be stopped and its unit and env file removed")
	}
	if live, _ := routeOf(t, fh, eng, "shop"); live != 1 {
		t.Fatal("the route must stay, so visitors get the error page")
	}
	a, _ := s.GetApp(ctx, app.ID)
	if !a.Stopped() || *a.ActiveReleaseID != r1.ID {
		t.Fatalf("stored: stopped=%v release=%v", a.Stopped(), a.ActiveReleaseID)
	}
	if st := eng.AppRuntimeStatus(ctx, *a, r1); st.State != "stopped" {
		t.Fatalf("runtime state %q", st.State)
	}

	for what, err := range map[string]error{
		"deploy":  second(eng.Enqueue(ctx, app.ID, "manual", "c2", "m", "admin")),
		"copy":    second(eng.FreshCopy(ctx, app.ID, "admin")),
		"restart": eng.RestartApp(ctx, app.ID),
		"pull":    second(eng.startIfLive(ctx, app.ID, r1.ID)),
	} {
		if !errors.Is(err, ErrAppStopped) {
			t.Errorf("%s of a stopped app: %v", what, err)
		}
	}
	if err := eng.SyncApp(ctx, app.ID, false); err != nil {
		t.Fatalf("the domain watcher on a stopped app: %v", err)
	}

	if err := eng.StartApp(ctx, app.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	after, _ := fh.ReadFile(unit)
	a, _ = s.GetApp(ctx, app.ID)
	if string(after) != string(before) || !exists(fh, env) || a.Stopped() || *a.ActiveReleaseID != r1.ID {
		t.Fatal("start must bring the same release back with the same unit")
	}
	if !ran(fh, "systemctl", "--user", "start", "--no-block", "app-shop-r1.service") {
		t.Fatal("the service was not started")
	}
	if !hasAudit(t, s, app.ID, "app_stop", "Stopped shop") || !hasAudit(t, s, app.ID, "app_start", "Started shop") {
		t.Fatal("stop and start must be in Activity")
	}
	deployAndWait(t, s, eng, app.ID, "c2", "active")
}

func second[T any](_ T, err error) error { return err }

// A push to a stopped app is recorded with the reason, and its due tasks are skipped (RUN-4, APP-8, JOB-3).
func TestStoppedAppPushAndTask_RUN4(t *testing.T) {
	s, _, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", nil)
	app.AutoDeploy = true
	_ = s.UpdateAppSettings(ctx, app)
	deployAndWait(t, s, eng, app.ID, "c1", "active")
	if err := eng.StopApp(ctx, app.ID, "admin"); err != nil {
		t.Fatal(err)
	}

	eng.HandlePush(ctx, webhook.Push{DeliveryID: "d1", Repo: "octo/web", Ref: "refs/heads/main", SHA: "c2", Message: "Dark mode", Sender: "acme-dev"})
	if n := len(pushDeployments(t, s, app.ID)); n != 1 {
		t.Fatalf("a push to a stopped app made a deployment (%d)", n)
	}
	if !hasAudit(t, s, app.ID, "push_ignored", "the app is stopped") {
		t.Fatal("the ignored push must say why")
	}
	rows, total, err := s.ListGlobalDeploymentsPage(ctx, store.DeploymentFilter{Result: store.ResultSkipped}, 10, 0)
	if err != nil || total != 1 || rows[0].CommitMessage != "Dark mode" || rows[0].TriggeredBy != "acme-dev" || rows[0].ErrorMessage != "the app is stopped" {
		t.Fatalf("skipped rows: %+v total=%d err=%v", rows, total, err)
	}

	j := &store.Job{AppID: app.ID, Name: "tidy", Command: "true", Schedule: ScheduleManual, TimeLimitSec: 60}
	if err := s.CreateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	run, err := eng.RunJob(ctx, j.ID, store.JobTriggerSchedule)
	if err != nil {
		t.Fatal(err)
	}
	runs, _ := s.ListJobRuns(ctx, j.ID)
	if len(runs) != 1 || runs[0].ID != run.ID || runs[0].Status != store.JobRunSkipped || runs[0].Output != "the app is stopped" {
		t.Fatalf("runs: %+v", runs)
	}
	if _, err := eng.RunJob(ctx, j.ID, store.JobTriggerManual); !errors.Is(err, ErrAppStopped) {
		t.Fatalf("Run now: %v", err)
	}
}

// An app stopped while its build runs stays stopped: the new release never starts.
func TestStopWinsOverRunningBuild_RUN4(t *testing.T) {
	s, _, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", nil)
	deployAndWait(t, s, eng, app.ID, "c1", "active")
	if err := eng.tryLockApp(app.ID, LockRoute); err != nil {
		t.Fatal(err)
	}
	dep, err := eng.Enqueue(ctx, app.ID, "manual", "c2", "m", "admin")
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, s, dep.ID, "building")
	_ = s.SetAppDesiredState(ctx, app.ID, store.StateStopped)
	eng.unlockApp(app.ID)
	if d := waitForStatus(t, s, dep.ID, "failed"); !strings.Contains(d.ErrorMessage, "stopped") {
		t.Fatalf("error %q", d.ErrorMessage)
	}
}

// Units, containers, files and images keep the app's first name; the shown name and the network alias
// change through a fresh copy of the same version (APP-17).
func TestRenameApp_APP17(t *testing.T) {
	s, fh, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", map[string]string{"K": "v"})
	r1 := deployAndWait(t, s, eng, app.ID, "c1", "active")

	dep, err := eng.RenameApp(ctx, app.ID, "store", "The website", "admin")
	if err != nil || dep == nil || dep.Trigger != TriggerCopy {
		t.Fatalf("rename: %+v, %v", dep, err)
	}
	waitForStatus(t, s, dep.ID, "active")
	waitIdle(t, eng, app.ID)
	a, _ := s.GetApp(ctx, app.ID)
	if a.Name != "store" || a.UnitName != "shop" || a.Description != "The website" || *a.ActiveReleaseID != dep.ID {
		t.Fatalf("app: %+v", a)
	}
	live, _ := s.GetDeployment(ctx, dep.ID)
	if live.ImageRef != r1.ImageRef || live.ReleaseNumber != 2 {
		t.Fatalf("the copy must run the same version: %+v", live)
	}
	unit, err := fh.ReadFile(filepath.Join(eng.cfg.QuadletDir, "app-shop-r2.container"))
	if err != nil {
		t.Fatalf("the unit keeps the first name: %v", err)
	}
	for _, want := range []string{"ContainerName=app-shop-r2", "Network=dg-net-default.network:alias=store,alias=shop"} {
		if !strings.Contains(string(unit), want) {
			t.Errorf("unit lacks %s:\n%s", want, unit)
		}
	}
	if live, verify := routeOf(t, fh, eng, "shop"); live != 2 || verify {
		t.Fatalf("route: r%d verify=%v", live, verify)
	}
	for f := range fh.Files {
		if strings.Contains(filepath.Base(f), "store") {
			t.Errorf("%s is built from the shown name", f)
		}
	}
	if !hasAudit(t, s, app.ID, "app_rename", "Renamed shop to store") {
		t.Fatal("the rename must be in Activity")
	}

	// References keep working, also for releases that were started before the rename.
	front := newTestApp(t, s, key, "front", nil)
	ref := store.EnvReference{AppID: front.ID, TargetKind: store.RefTargetApp, TargetID: app.ID, TargetName: "store", Field: "address"}
	if v, err := eng.ResolveReference(ctx, ref); err != nil || v != "http://shop:8080" {
		t.Fatalf("reference: %q, %v", v, err)
	}

	r3 := deployAndWait(t, s, eng, app.ID, "c2", "active")
	if r3.ImageRef != "localhost/dermaga/shop:r3" || !exists(fh, filepath.Join(eng.cfg.QuadletDir, "app-shop-r3.container")) {
		t.Fatalf("the next version must use the unit name: %s", r3.ImageRef)
	}
	back, err := eng.Rollback(ctx, app.ID, r1.ID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, s, back.ID, "active")
	waitIdle(t, eng, app.ID)
	if live, _ := routeOf(t, fh, eng, "shop"); live != 4 {
		t.Fatalf("after going back the route is on r%d", live)
	}

	// A new app may take neither the shown name nor the first name.
	for _, n := range []string{"store", "shop"} {
		if err := s.CreateApp(ctx, &store.App{ID: "app_new_" + n, Name: n, Port: 80, HealthType: "none"}); !errors.Is(err, store.ErrNameTaken) {
			t.Errorf("a new app named %s: %v", n, err)
		}
	}
	// Its own first name is free for the app itself.
	if dep, err = eng.RenameApp(ctx, app.ID, "shop", "", "admin"); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, s, dep.ID, "active")
}

func TestRenameRefusals_APP17(t *testing.T) {
	s, _, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", nil)
	newTestApp(t, s, key, "blog", nil)
	deployAndWait(t, s, eng, app.ID, "c1", "active")
	if _, err := eng.RenameApp(ctx, app.ID, "blog", "", "admin"); !errors.Is(err, store.ErrNameTaken) {
		t.Fatalf("a taken name: %v", err)
	}
	if dep, err := eng.RenameApp(ctx, app.ID, "shop", "The website", "admin"); err != nil || dep != nil {
		t.Fatalf("a new description needs no fresh copy: %v, %v", dep, err)
	}
	if err := eng.StopApp(ctx, app.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	if dep, err := eng.RenameApp(ctx, app.ID, "store", "", "admin"); err != nil || dep != nil {
		t.Fatalf("a stopped app stays stopped when renamed: %v, %v", dep, err)
	}
}

func TestDeploymentSteps_DEP10(t *testing.T) {
	s, _, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", nil)
	app.HealthType = "http"
	_ = s.UpdateAppSettings(ctx, app)
	deployAndWait(t, s, eng, app.ID, "c1", "active")
	d := deployAndWait(t, s, eng, app.ID, "c2", "active")
	var keys []string
	for _, st := range StepsOf(app, d) {
		keys = append(keys, st.Key)
		if st.StartedAt == "" || st.EndedAt == "" {
			t.Errorf("step %s has no times: %+v", st.Key, st)
		}
		if st.Key == StepTest && (st.Try != 3 || st.Tries < st.Try) {
			t.Errorf("test step: %+v, want the third check", st)
		}
	}
	if got := strings.Join(keys, " "); got != "code build test live tidy" {
		t.Fatalf("steps: %s", got)
	}

	old := &store.Deployment{Status: "inactive", ImageRef: "x"}
	if steps := StepsOf(app, old); len(steps) != 5 || steps[0].StartedAt != "" {
		t.Fatalf("a version from before 0020: %+v", steps)
	}
	if steps := StepsOf(app, &store.Deployment{Status: "failed"}); steps != nil {
		t.Fatalf("an old failed version cannot say where it stopped: %+v", steps)
	}
}

func TestFailedStepKeepsNoEnd_DEP10(t *testing.T) {
	s, fh, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", nil)
	cmd := "migrate up"
	app.ReleaseCommand = &cmd
	_ = s.UpdateAppSettings(ctx, app)
	fh.InterruptibleMock = func(context.Context, io.Reader, io.Writer, string, ...string) error {
		return errors.New("exit status 1")
	}
	d := deployAndWait(t, s, eng, app.ID, "c1", "failed")
	for _, st := range StepsOf(app, d) {
		if (st.Key == StepPrepare) != (st.StartedAt != "" && st.EndedAt == "") {
			t.Errorf("step %+v: only prepare may be open", st)
		}
	}
}

func TestCrashCountAndGaveUp_RUN2(t *testing.T) {
	s, fh, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", nil)
	d := deployAndWait(t, s, eng, app.ID, "c1", "active")
	result := "start-limit-hit"
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		line := strings.Join(args, " ")
		switch {
		case name == "systemctl" && args[1] == "show":
			return []byte("ActiveState=failed\nSubState=failed\nResult=" + result + "\nNRestarts=4\n"), nil
		case name == "journalctl" && strings.Contains(line, "MESSAGE_ID="):
			// recorded with systemd 258: three crashes and the message about giving up; the first is an old one
			return []byte("1798500000.1 h systemd[1]: app-shop-r1.service: Failed with result 'exit-code'.\n" +
				"1798505554.6 h systemd[1]: app-shop-r1.service: Failed with result 'exit-code'.\n" +
				"1798505800.0 h systemd[1]: app-shop-r1.service: Failed with result 'exit-code'.\n" +
				"1798506100.9 h systemd[1]: app-shop-r1.service: Failed with result 'exit-code'.\n" +
				"1798506100.9 h systemd[1]: app-shop-r1.service: Failed with result 'start-limit-hit'.\n"), nil
		}
		return []byte("ok"), nil
	}
	st := eng.AppRuntimeStatus(ctx, *app, d)
	if st.State != "crash_loop" || !st.GaveUp || st.Crashes != 3 || st.CrashWindow != 546 {
		t.Fatalf("status: %+v", st)
	}
	result = "exit-code"
	for range 4 { // still restarting
		eng.RecordAndCheckCrashLoop("app-shop-r1.service", time.Now(), "activating", "auto-restart", "exit-code", 10+len(eng.restartEvents["app-shop-r1.service"]))
	}
	if st := eng.AppRuntimeStatus(ctx, *app, d); st.State != "crash_loop" || st.GaveUp {
		t.Fatalf("while systemd still tries: %+v", st)
	}
}

func TestNextJobRuns_JOB4(t *testing.T) {
	_, fh, eng, _ := setupTestEngine(t)
	fh.CommandMock = func(string, ...string) ([]byte, error) {
		return []byte("Id=" + JobUnitName("job_a", "timer") + "\nNextElapseUSecRealtime=@1798570800\n\nId=" + JobUnitName("job_b", "timer") + "\nNextElapseUSecRealtime=\n"), nil
	}
	got := eng.NextJobRuns(context.Background(), []store.Job{{ID: "job_a", Schedule: "daily"}, {ID: "job_b", Schedule: "daily"}, {ID: "job_c", Schedule: ScheduleManual}}, "Asia/Jakarta")
	if len(got) != 1 || got["job_a"] != time.Unix(1798570800, 0).In(time.FixedZone("WIB", 7*3600)).Format(time.RFC3339) {
		t.Fatalf("next runs: %v", got)
	}
}

// The app's own test times reach the probe and the "try 1 of 3" of the page (DEP-1).
func TestHealthProbeTimes_DEP1(t *testing.T) {
	s, fh, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", nil)
	app.HealthType, app.HealthTimeoutSec, app.HealthConsecutive = "http", 30, 1
	app.HealthIntervalSec, app.HealthTryTimeoutSec = 10, 9
	if err := s.UpdateAppSettings(ctx, app); err != nil {
		t.Fatal(err)
	}
	d := deployAndWait(t, s, eng, app.ID, "c1", "active")
	if !ran(fh, "podman", "unshare", "--rootless-netns", eng.cfg.BinaryPath, "probe", "-timeout", "9s", fmt.Sprintf("http://app-shop-r1:%d/", app.Port)) {
		t.Fatal("the probe did not get the app's time limit")
	}
	for _, st := range StepsOf(app, d) {
		if st.Key == StepTest && st.Tries != 3 {
			t.Fatalf("test step: %+v, want 3 tries in 30 seconds with 10 between them", st)
		}
	}
}

// The time before each log line must not split a multi-line secret (SEC-9).
func TestTimedLogLinesKeepMultiLineSecretsMasked_SEC9(t *testing.T) {
	s, _, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", map[string]string{"KEY": "KEY_LINE_1\nKEY_LINE_2_TAIL"})
	dep := &store.Deployment{ID: "dep_timed", AppID: app.ID, ReleaseNumber: 1, Status: "building", Trigger: "manual"}
	if err := s.CreateDeployment(ctx, dep); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"start", "KEY_LINE_1", "KEY_LINE_2_TAIL"} {
		eng.Logs().Append(dep.ID, line)
	}
	if got := eng.maskedLogTail20(ctx, app, dep); got != "start\n[MASKED]" {
		t.Fatalf("log tail: %q", got)
	}
}

// A rename whose fresh copy does not come online puts the old name back: the old container still runs
// and answers only to that name (APP-17).
func TestRenamePutBackWhenCopyFails_APP17(t *testing.T) {
	for _, kept := range []bool{false, true} {
		t.Run(fmt.Sprintf("kept folder %v", kept), func(t *testing.T) {
			s, fh, eng, key, ctx := startedEngine(t)
			app := newTestApp(t, s, key, "shop", nil)
			if kept {
				v := &store.Volume{ID: "vol_data", Name: "shop-data"}
				if err := s.CreateVolume(ctx, v); err != nil {
					t.Fatal(err)
				}
				if err := s.AttachVolume(ctx, &store.AppVolume{AppID: app.ID, VolumeID: v.ID, MountPath: "/data"}); err != nil {
					t.Fatal(err)
				}
			}
			r1 := deployAndWait(t, s, eng, app.ID, "c1", "active")
			fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
				if cmd == "systemctl" && args[1] == "is-active" && strings.HasPrefix(args[2], "app-shop-r2") {
					return nil, errors.New("exit status 3")
				}
				return []byte("ok"), nil
			}
			dep, err := eng.RenameApp(ctx, app.ID, "store", "The website", "admin")
			if err != nil {
				t.Fatal(err)
			}
			d := waitForStatus(t, s, dep.ID, "failed")
			waitIdle(t, eng, app.ID)
			a, _ := s.GetApp(ctx, app.ID)
			if a.Name != "shop" || a.Description != "The website" || *a.ActiveReleaseID != r1.ID {
				t.Fatalf("app: name=%q description=%q release=%s", a.Name, a.Description, *a.ActiveReleaseID)
			}
			if !strings.Contains(d.ErrorMessage, "is called shop again") {
				t.Errorf("the failed version must say it: %q", d.ErrorMessage)
			}
			if !hasAudit(t, s, app.ID, "app_rename_undone", "shop") {
				t.Error("the put back must be in Activity")
			}
		})
	}
}

// A failed copy of a version that itself came from a rename has no rename to undo.
func TestCopyAfterRenameKeepsTheName_APP17(t *testing.T) {
	s, fh, eng, key, ctx := startedEngine(t)
	app := newTestApp(t, s, key, "shop", nil)
	deployAndWait(t, s, eng, app.ID, "c1", "active")
	dep, err := eng.RenameApp(ctx, app.ID, "store", "", "admin")
	if err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, s, dep.ID, "active")
	waitIdle(t, eng, app.ID)
	fh.CommandMock = func(cmd string, args ...string) ([]byte, error) {
		if cmd == "systemctl" && args[1] == "is-active" {
			return nil, errors.New("exit status 3")
		}
		return []byte("ok"), nil
	}
	if dep, err = eng.FreshCopy(ctx, app.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	waitForStatus(t, s, dep.ID, "failed")
	waitIdle(t, eng, app.ID)
	if a, _ := s.GetApp(ctx, app.ID); a.Name != "store" {
		t.Fatalf("the failed copy changed the name to %q", a.Name)
	}
}

// Only the name this rename wrote is taken back, also when the daemon stopped during the copy.
func TestRenamePutBackAfterRestart_APP17(t *testing.T) {
	for now, want := range map[string]string{"store": "shop", "mart": "mart"} {
		s, _, eng, key := setupTestEngine(t)
		ctx := t.Context()
		app := newTestApp(t, s, key, "shop", nil)
		if err := s.RenameApp(ctx, app.ID, now, ""); err != nil {
			t.Fatal(err)
		}
		rc := RuntimeConfigOf(app)
		rc.RenamedFrom, rc.RenamedTo = "shop", "store"
		dep := &store.Deployment{ID: "dep_copy", AppID: app.ID, Status: "probing", Trigger: TriggerCopy, RuntimeConfig: rc.json()}
		if err := s.CreateDeploymentWithNextRelease(ctx, dep); err != nil {
			t.Fatal(err)
		}
		if err := eng.Start(ctx); err != nil {
			t.Fatal(err)
		}
		if a, _ := s.GetApp(ctx, app.ID); a.Name != want {
			t.Errorf("the app was called %s: now %q, want %q", now, a.Name, want)
		}
	}
}
