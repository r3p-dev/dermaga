package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"dermaga/internal/deploy"
	"dermaga/internal/host"
	"dermaga/internal/store"
)

// calendarOutput is what `systemd-analyze calendar --iterations=5` prints, local zone WIB (recorded on the
// development machine, systemd 258).
func calendarOutput(expr string, step time.Duration) string {
	t := time.Date(2026, 12, 22, 12, 15, 0, 0, time.FixedZone("WIB", 7*3600))
	var b strings.Builder
	fmt.Fprintf(&b, "  Original form: %s\nNormalized form: %s\n", expr, expr)
	for i := range 5 {
		label := "    Next elapse"
		if i > 0 {
			label = fmt.Sprintf("   Iteration #%d", i+1)
		}
		fmt.Fprintf(&b, "%s: %s\n       (in UTC): %s\n       From now: %dmin left\n", label, t.Format("Mon 2006-01-02 15:04:05 MST"),
			t.UTC().Format("Mon 2006-01-02 15:04:05 MST"), i*15)
		t = t.Add(step)
	}
	return b.String()
}

func jobsTestServer(t *testing.T) (*Server, *store.Store, *host.FakeHost, string) {
	t.Helper()
	srv, st, fh, token := setupAppsTestServer(t)
	seedLiveApp(t, srv, st, map[string]string{"API_KEY": "s3cret-api-key"})
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		line := strings.Join(args, " ")
		switch {
		case name == "df":
			return []byte("1000000000 100000000 900000000 10%\n"), nil
		case name == "timedatectl":
			return []byte("Asia/Jakarta\n"), nil
		case name == "systemd-analyze" && strings.HasSuffix(line, " *:0/15"):
			return []byte(calendarOutput("*-*-* *:00/15:00", 15*time.Minute)), nil
		case name == "systemd-analyze" && strings.HasSuffix(line, " *:*:0/10"):
			return []byte(calendarOutput("*-*-* *:*:00/10", 10*time.Second)), nil
		case name == "systemd-analyze" && strings.HasSuffix(line, " 2020-01-01"):
			return []byte("  Original form: 2020-01-01\nNormalized form: 2020-01-01 00:00:00\n    Next elapse: never\n"), nil
		case name == "systemd-analyze":
			return []byte("Failed to parse calendar specification"), errors.New("exit status 1")
		}
		return []byte("ok"), nil
	}
	return srv, st, fh, token
}

func waitRun(t *testing.T, srv *Server, token, jobID string) JobRunInfo {
	t.Helper()
	for range 1000 {
		resp := decode[JobRunsResponse](t, doAPIReq(srv, http.MethodGet, "/api/jobs/"+jobID+"/runs", token, nil).Body.Bytes())
		runs := resp.Runs
		if i := slices.IndexFunc(runs, func(r JobRunInfo) bool { return r.Status != store.JobRunSkipped }); i >= 0 && runs[i].Status != store.JobRunRunning {
			return runs[i] // the newest run that ran
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("run did not end")
	return JobRunInfo{}
}

// JOB-1, JOB-6, JOB-7: a scheduled job gets a persistent systemd user timer that runs `dermaga job run`;
// a schedule systemd refuses, one that never elapses or runs more often than once a minute, a bad name or
// command, or a time limit past 24 h is refused; Manual has no timer; the server's time zone is shown.
func TestJobsCreateAndTimers_JOB1_JOB6_JOB7(t *testing.T) {
	srv, st, fh, token := jobsTestServer(t)
	units := filepath.Dir(filepath.Dir(srv.cfg.Deploy.UploadPath("x"))) + "/units"

	rr := doAPIReq(srv, http.MethodPost, "/api/apps/app_live/jobs", token, JobRequest{Name: "remind", Command: `php artisan payments:remind --queue "high prio"`, Schedule: "*:0/15"})
	if rr.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rr.Code, rr.Body)
	}
	job := decode[JobInfo](t, rr.Body.Bytes())
	if job.TimeLimitSec != deploy.DefaultJobTimeLimit {
		t.Errorf("default time limit %d", job.TimeLimitSec)
	}
	timer := string(fh.Files[filepath.Join(units, "dg-job-"+job.ID+".timer")])
	service := string(fh.Files[filepath.Join(units, "dg-job-"+job.ID+".service")])
	for _, want := range []string{"OnCalendar=*:0/15\n", "Persistent=true\n", "WantedBy=timers.target\n"} {
		if !strings.Contains(timer, want) {
			t.Errorf("timer lacks %q:\n%s", want, timer)
		}
	}
	if want := `ExecStart="/usr/local/bin/dermaga" "job" "run" "` + job.ID + `"`; !strings.Contains(service, want) || !strings.Contains(service, "Type=oneshot") {
		t.Errorf("service:\n%s", service)
	}
	calls := fh.Calls()
	if !slices.ContainsFunc(calls, func(c host.CommandCall) bool {
		return strings.Join(c.Args, " ") == "--user enable --now dg-job-"+job.ID+".timer"
	}) {
		t.Error("the timer was not started")
	}

	for _, bad := range []JobRequest{
		{Name: "fast", Command: "x", Schedule: "*:*:0/10"},
		{Name: "never", Command: "x", Schedule: "2020-01-01"},
		{Name: "typo", Command: "x", Schedule: "every tuesday"},
		{Name: "inject", Command: "x", Schedule: "hourly\nExecStartPre=/bin/sh"},
		{Name: "Bad Name", Command: "x", Schedule: ScheduleManualForTest},
		{Name: "empty", Command: "  ", Schedule: ScheduleManualForTest},
		{Name: "emptyarg", Command: `x ""`, Schedule: ScheduleManualForTest},
		{Name: "long", Command: "x", Schedule: ScheduleManualForTest, TimeLimitSec: 86401},
	} {
		if rr := doAPIReq(srv, http.MethodPost, "/api/apps/app_live/jobs", token, bad); rr.Code != http.StatusBadRequest {
			t.Errorf("%q / %q: %d %s", bad.Name, bad.Schedule, rr.Code, rr.Body)
		}
	}
	if rr := doAPIReq(srv, http.MethodPost, "/api/apps/app_live/jobs", token, JobRequest{Name: "remind", Command: "x", Schedule: "manual"}); rr.Code != http.StatusConflict {
		t.Errorf("duplicate name: %d", rr.Code)
	}

	rr = doAPIReq(srv, http.MethodPost, "/api/apps/app_live/jobs", token, JobRequest{Name: "seed", Command: "php artisan db:seed --force", Schedule: "manual", TimeLimitSec: 1800})
	seed := decode[JobInfo](t, rr.Body.Bytes())
	if _, ok := fh.Files[filepath.Join(units, "dg-job-"+seed.ID+".timer")]; rr.Code != http.StatusCreated || ok {
		t.Errorf("manual job: %d, timer written: %v", rr.Code, ok)
	}

	// switching to Manual removes the timer
	rr = doAPIReq(srv, http.MethodPut, "/api/jobs/"+job.ID, token, JobRequest{Name: "remind", Command: "php artisan payments:remind", Schedule: "manual"})
	if _, ok := fh.Files[filepath.Join(units, "dg-job-"+job.ID+".timer")]; rr.Code != http.StatusOK || ok {
		t.Errorf("to manual: %d, timer kept: %v", rr.Code, ok)
	}

	list := decode[JobsResponse](t, doAPIReq(srv, http.MethodGet, "/api/apps/app_live/jobs", token, nil).Body.Bytes())
	if list.ServerTimeZone != "Asia/Jakarta" || len(list.Jobs) != 2 {
		t.Errorf("list %+v", list)
	}
	if ev := auditEvents(t, st, "job_create"); len(ev) != 2 {
		t.Errorf("create audit %q", ev)
	}
	if ev := auditEvents(t, st, "job_update"); len(ev) != 1 {
		t.Errorf("update audit %q", ev)
	}

	// deleting the app removes its timers and jobs (JOB-6)
	rr = doAPIReq(srv, http.MethodPut, "/api/jobs/"+job.ID, token, JobRequest{Name: "remind", Command: "x", Schedule: "*:0/15"})
	if rr.Code != http.StatusOK {
		t.Fatalf("back to scheduled: %d %s", rr.Code, rr.Body)
	}
	if err := srv.cfg.Deploy.RemoveApp(context.Background(), "app_live"); err != nil {
		t.Fatal(err)
	}
	if _, ok := fh.Files[filepath.Join(units, "dg-job-"+job.ID+".timer")]; ok {
		t.Error("the timer outlived its app")
	}
	if jobs, _ := st.ListJobs(context.Background(), ""); len(jobs) != 0 {
		t.Errorf("%d jobs outlived their app", len(jobs))
	}
}

const ScheduleManualForTest = deploy.ScheduleManual

// JOB-2..JOB-5: Run now runs the command in the live container as `podman exec` (its user and runtime
// environment), keeps the output with the app's secrets masked and the exit code; a run never overlaps
// the previous one; a due run that cannot start is skipped with the reason and shows in Activity; the
// time limit stops a run with SIGTERM and marks it.
func TestJobRuns_JOB2_JOB3_JOB4_JOB5(t *testing.T) {
	srv, st, fh, token := jobsTestServer(t)
	rr := doAPIReq(srv, http.MethodPost, "/api/apps/app_live/jobs", token, JobRequest{Name: "remind", Command: `php artisan "payments:remind"`, Schedule: "manual", TimeLimitSec: 1})
	job := decode[JobInfo](t, rr.Body.Bytes())

	release := make(chan struct{})
	var args []string
	fh.InterruptibleMock = func(ctx context.Context, stdin io.Reader, out io.Writer, _ string, a ...string) error {
		args = a
		_, _ = io.WriteString(out, "reminded 3 customers using key s3cret-api-key\n")
		select {
		case <-release:
			return fmt.Errorf("command podman failed: %w", exitError(2))
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	rr = doAPIReq(srv, http.MethodPost, "/api/jobs/"+job.ID+"/run", token, nil)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("run now: %d %s", rr.Code, rr.Body)
	}
	// the previous run is still going: Run now is refused, a due run is skipped and shows in Activity
	if rr := doAPIReq(srv, http.MethodPost, "/api/jobs/"+job.ID+"/run", token, nil); rr.Code != http.StatusConflict {
		t.Errorf("overlapping Run now: %d", rr.Code)
	}
	skipped, err := srv.cfg.Deploy.RunJob(context.Background(), job.ID, store.JobTriggerSchedule)
	if err != nil || skipped.Status != store.JobRunSkipped || !strings.Contains(skipped.Output, "still going") {
		t.Fatalf("due run while the previous goes: %+v %v", skipped, err)
	}
	close(release)
	run := waitRun(t, srv, token, job.ID)
	if run.Status != store.JobRunFailed || run.ExitCode == nil || *run.ExitCode != 2 || run.Trigger != store.JobTriggerManual {
		t.Errorf("run %+v", run)
	}
	if strings.Contains(run.Output, "s3cret-api-key") || !strings.Contains(run.Output, "reminded 3 customers using key [MASKED]") {
		t.Errorf("output not masked: %q", run.Output)
	}
	if got := strings.Join(args, " "); got != "exec app-live-r1 php artisan payments:remind" {
		t.Errorf("exec args %q", got)
	}

	// the time limit (1 s) ends a hanging run and marks it
	release = make(chan struct{})
	if rr := doAPIReq(srv, http.MethodPost, "/api/jobs/"+job.ID+"/run", token, nil); rr.Code != http.StatusAccepted {
		t.Fatalf("run now: %d", rr.Code)
	}
	if run := waitRun(t, srv, token, job.ID); run.Status != store.JobRunTimedOut || !strings.Contains(run.Output, "time limit") {
		t.Errorf("timed out run %+v", run)
	}

	// a due run while the app is locked (a deploy) is skipped with the reason
	_ = srv.cfg.Deploy.WithAppLock(context.Background(), "app_live", func() error {
		r, err := srv.cfg.Deploy.RunJob(context.Background(), job.ID, store.JobTriggerSchedule)
		if err != nil || r.Status != store.JobRunSkipped {
			t.Errorf("due run during a deploy: %+v %v", r, err)
		}
		if rr := doAPIReq(srv, http.MethodPost, "/api/jobs/"+job.ID+"/run", token, nil); rr.Code != http.StatusConflict {
			t.Errorf("Run now during a deploy: %d", rr.Code)
		}
		return nil
	})
	if ev := auditEvents(t, st, "job_skipped"); len(ev) != 2 {
		t.Errorf("skipped runs in Activity: %q", ev)
	}
	if ev := auditEvents(t, st, "job_run"); len(ev) != 2 {
		t.Errorf("Run now audit: %q", ev)
	}

	// no running live container: the due run is skipped
	fh.CommandMock = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && slices.Contains(args, "is-active") {
			return []byte("inactive"), errors.New("exit status 3")
		}
		return []byte("ok"), nil
	}
	if r, err := srv.cfg.Deploy.RunJob(context.Background(), job.ID, store.JobTriggerSchedule); err != nil || r.Status != store.JobRunSkipped || !strings.Contains(r.Output, "not running") {
		t.Errorf("due run without a live container: %+v %v", r, err)
	}
}

// JOB-6: a job's timer reaches the daemon over daemon.sock (`dermaga job run <id>`).
func TestJobRunOverDaemonSocket_JOB6(t *testing.T) {
	srv, _, fh, token := jobsTestServer(t)
	job := decode[JobInfo](t, doAPIReq(srv, http.MethodPost, "/api/apps/app_live/jobs", token, JobRequest{Name: "remind", Command: "true", Schedule: "*:0/15"}).Body.Bytes())
	fh.InterruptibleMock = func(context.Context, io.Reader, io.Writer, string, ...string) error { return nil }
	client, conn := net.Pipe()
	go srv.handleUnixConn(conn)
	_ = json.NewEncoder(client).Encode(RecoveryRequest{Action: "job-run", JobID: job.ID})
	var resp RecoveryResponse
	if err := json.NewDecoder(client).Decode(&resp); err != nil || !resp.Success {
		t.Fatalf("job-run: %+v %v", resp, err)
	}
	if run := waitRun(t, srv, token, job.ID); run.Status != store.JobRunSucceeded || run.Trigger != store.JobTriggerSchedule || run.ExitCode == nil || *run.ExitCode != 0 {
		t.Errorf("scheduled run %+v", run)
	}
}
