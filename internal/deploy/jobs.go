package deploy

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"dermaga/internal/builder"
	"dermaga/internal/host"
	"dermaga/internal/name"
	"dermaga/internal/quadlet"
	"dermaga/internal/store"
)

// ---- scheduled jobs on systemd user timers (JOB-1..JOB-7) ----

// ScheduleManual is a job without a timer: it runs only on Run now (JOB-1).
const ScheduleManual = "manual"

// Time limits of a job (JOB-1).
const (
	DefaultJobTimeLimit = 600
	MaxJobTimeLimit     = 24 * 60 * 60
)

var (
	// ErrJobInvalid wraps a refused job: the message says why.
	ErrJobInvalid = errors.New("job refused")
	// ErrJobRunning refuses Run now while the job's previous run is still going (JOB-3).
	ErrJobRunning = errors.New("the job's previous run is still going")
	// ErrNoLiveContainer refuses Run now while the app has no running live container (JOB-3).
	ErrNoLiveContainer = errors.New("the app has no running live container")
)

// JobSpec is what the admin sets for a job.
type JobSpec struct {
	Name         string
	Command      string
	Schedule     string
	TimeLimitSec int
}

func jobInvalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrJobInvalid, fmt.Sprintf(format, a...))
}

// JobUnitName returns the systemd unit name of a job's timer or service ("timer" or "service").
func JobUnitName(jobID, kind string) string { return "dg-job-" + jobID + "." + kind }

// checkJob validates a job and its schedule: a name (SEC-17), a command split like APP-12, a time limit
// up to 24 h, and a systemd calendar expression that systemd accepts and that never elapses more often
// than once a minute (JOB-7).
func (e *Engine) checkJob(ctx context.Context, spec *JobSpec) error {
	if err := name.Validate(spec.Name); err != nil {
		return jobInvalid("%v", err)
	}
	args, err := quadlet.SplitCommand(spec.Command)
	if err == nil {
		err = quadlet.ValidateCommand(args)
	}
	if err != nil {
		return jobInvalid("%v", err)
	}
	if len(args) == 0 {
		return jobInvalid("a command is required")
	}
	if spec.TimeLimitSec == 0 {
		spec.TimeLimitSec = DefaultJobTimeLimit
	}
	if spec.TimeLimitSec < 1 || spec.TimeLimitSec > MaxJobTimeLimit {
		return jobInvalid("the time limit is 1 second to 24 hours")
	}
	spec.Schedule = strings.TrimSpace(spec.Schedule)
	if spec.Schedule == ScheduleManual {
		return nil
	}
	if spec.Schedule == "" || len(spec.Schedule) > 200 || strings.ContainsFunc(spec.Schedule, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return jobInvalid("the schedule must be a systemd calendar expression on one line, or manual")
	}
	out, err := e.host.RunCommand(ctx, "systemd-analyze", "calendar", "--iterations=5", spec.Schedule)
	if err != nil {
		return jobInvalid("systemd does not accept the schedule %q", spec.Schedule)
	}
	gap, ok := minCalendarGap(string(out))
	if !ok {
		return jobInvalid("the schedule %q never runs", spec.Schedule)
	}
	if gap < time.Minute {
		return jobInvalid("the schedule %q runs every %s; at most once a minute", spec.Schedule, gap)
	}
	return nil
}

// minCalendarGap reads `systemd-analyze calendar --iterations=N` and returns the shortest time between
// two elapses; false when it never elapses. Every line uses the same local zone, so the gaps hold.
func minCalendarGap(out string) (time.Duration, bool) {
	var times []time.Time
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ": ")
		if !ok || (k != "Next elapse" && !strings.HasPrefix(k, "Iteration #")) {
			continue
		}
		t, err := time.Parse("Mon 2006-01-02 15:04:05 MST", strings.TrimSpace(v))
		if err != nil {
			continue
		}
		times = append(times, t)
	}
	if len(times) == 0 {
		return 0, false
	}
	gap := time.Duration(1<<63 - 1)
	for i := 1; i < len(times); i++ {
		gap = min(gap, times[i].Sub(times[i-1]))
	}
	return gap, true
}

// ServerTimeZone returns the time zone schedules run in, read from the server (JOB-1).
func (e *Engine) ServerTimeZone(ctx context.Context) string {
	out, err := e.host.RunCommand(ctx, "timedatectl", "show", "--property=Timezone", "--value")
	if tz := strings.TrimSpace(string(out)); err == nil && tz != "" && !strings.ContainsAny(tz, " \n") {
		return tz
	}
	return time.Local.String()
}

// NextJobRuns returns when each job's timer fires next, by job ID, as RFC 3339 in the server's time
// zone tz. A job without a timer that will fire is left out.
func (e *Engine) NextJobRuns(ctx context.Context, jobs []store.Job, tz string) map[string]string {
	args, ids := []string{"--user", "show", "--timestamp=unix", "-p", "Id", "-p", "NextElapseUSecRealtime"}, map[string]string{}
	for _, j := range jobs {
		if j.Schedule != ScheduleManual {
			unit := JobUnitName(j.ID, "timer")
			ids[unit] = j.ID
			args = append(args, unit)
		}
	}
	next := map[string]string{}
	if len(ids) == 0 {
		return next
	}
	out, err := e.host.RunCommand(ctx, "systemctl", args...)
	if err != nil {
		return next
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.Local
	}
	for _, block := range strings.Split(string(out), "\n\n") {
		p := parseSystemdProps(block)
		sec, err := strconv.ParseInt(strings.TrimPrefix(p["NextElapseUSecRealtime"], "@"), 10, 64)
		if err == nil && sec > 0 && ids[p["Id"]] != "" {
			next[ids[p["Id"]]] = time.Unix(sec, 0).In(loc).Format(time.RFC3339)
		}
	}
	return next
}

// CreateJob checks and stores a job and installs its timer.
func (e *Engine) CreateJob(ctx context.Context, appID string, spec JobSpec) (*store.Job, error) {
	app, err := e.store.GetApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	if err := e.checkJob(ctx, &spec); err != nil {
		return nil, err
	}
	j := &store.Job{AppID: app.ID, Name: spec.Name, Command: spec.Command, Schedule: spec.Schedule, TimeLimitSec: spec.TimeLimitSec}
	if err := e.store.CreateJob(ctx, j); err != nil {
		return nil, err
	}
	if err := e.installJobTimer(ctx, app, j); err != nil {
		_ = e.store.DeleteJob(context.WithoutCancel(ctx), j.ID)
		e.removeJobTimer(context.WithoutCancel(ctx), j.ID)
		return nil, err
	}
	e.auditJob(ctx, app, "job_create", fmt.Sprintf("Created job %s of %s (%s)", j.Name, app.Name, j.Schedule), j, nil)
	return j, nil
}

// UpdateJob changes a job and its timer.
func (e *Engine) UpdateJob(ctx context.Context, jobID string, spec JobSpec) (*store.Job, error) {
	j, err := e.store.GetJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	app, err := e.store.GetApp(ctx, j.AppID)
	if err != nil {
		return nil, err
	}
	if err := e.checkJob(ctx, &spec); err != nil {
		return nil, err
	}
	j.Name, j.Command, j.Schedule, j.TimeLimitSec = spec.Name, spec.Command, spec.Schedule, spec.TimeLimitSec
	if err := e.store.UpdateJob(ctx, j); err != nil {
		return nil, err
	}
	if err := e.installJobTimer(ctx, app, j); err != nil {
		return nil, err
	}
	e.auditJob(ctx, app, "job_update", fmt.Sprintf("Changed job %s of %s (%s)", j.Name, app.Name, j.Schedule), j, nil)
	return j, nil
}

// DeleteJob removes a job, its runs and its timer.
func (e *Engine) DeleteJob(ctx context.Context, jobID string) error {
	j, err := e.store.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	e.removeJobTimer(ctx, j.ID)
	if err := e.store.DeleteJob(ctx, j.ID); err != nil {
		return err
	}
	if app, err := e.store.GetApp(ctx, j.AppID); err == nil {
		e.auditJob(ctx, app, "job_delete", fmt.Sprintf("Deleted job %s of %s", j.Name, app.Name), j, nil)
	}
	return nil
}

// removeAppJobs removes the timers of an app's jobs; the rows go with the app (JOB-6).
func (e *Engine) removeAppJobs(ctx context.Context, appID string) {
	jobs, _ := e.store.ListJobs(ctx, appID)
	for _, j := range jobs {
		e.removeJobTimer(ctx, j.ID)
	}
}

// installJobTimer writes the job's service and timer and starts the timer; a manual job has none.
// Persistent= runs a run missed while the server was off once after it starts (JOB-3).
func (e *Engine) installJobTimer(ctx context.Context, app *store.App, j *store.Job) error {
	if e.cfg.UserUnitDir == "" {
		return errors.New("scheduled jobs are not configured")
	}
	if j.Schedule == ScheduleManual {
		e.removeJobTimer(ctx, j.ID)
		return nil
	}
	desc := fmt.Sprintf("dermaga job %s of %s", j.Name, app.Name)
	service := fmt.Sprintf("[Unit]\nDescription=%s\n\n[Service]\nType=oneshot\nExecStart=%s\n", desc, quadlet.ExecLine([]string{e.cfg.BinaryPath, "job", "run", j.ID}))
	timer := fmt.Sprintf("[Unit]\nDescription=%s\n\n[Timer]\nOnCalendar=%s\nPersistent=true\nAccuracySec=1s\n\n[Install]\nWantedBy=timers.target\n", desc, j.Schedule)
	if err := e.host.WriteFileAtomic(filepath.Join(e.cfg.UserUnitDir, JobUnitName(j.ID, "service")), []byte(service), 0o644); err != nil {
		return err
	}
	if err := e.host.WriteFileAtomic(filepath.Join(e.cfg.UserUnitDir, JobUnitName(j.ID, "timer")), []byte(timer), 0o644); err != nil {
		return err
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return fmt.Errorf("systemd daemon-reload: %w", err)
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "enable", "--now", JobUnitName(j.ID, "timer")); err != nil {
		return fmt.Errorf("starting the job's timer: %w", err)
	}
	// a changed OnCalendar= takes effect on restart; enable --now leaves a running timer as it was
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "restart", JobUnitName(j.ID, "timer")); err != nil {
		return fmt.Errorf("starting the job's timer: %w", err)
	}
	return nil
}

func (e *Engine) removeJobTimer(ctx context.Context, jobID string) {
	if e.cfg.UserUnitDir == "" {
		return
	}
	timerPath := filepath.Join(e.cfg.UserUnitDir, JobUnitName(jobID, "timer"))
	if _, err := e.host.Stat(timerPath); err != nil {
		return
	}
	_, _ = e.host.RunCommand(ctx, "systemctl", "--user", "disable", "--now", JobUnitName(jobID, "timer"))
	_ = e.host.Remove(timerPath)
	_ = e.host.Remove(filepath.Join(e.cfg.UserUnitDir, JobUnitName(jobID, "service")))
	_, _ = e.host.RunCommand(ctx, "systemctl", "--user", "daemon-reload")
}

func (e *Engine) auditJob(ctx context.Context, app *store.App, event, msg string, j *store.Job, extra map[string]any) {
	details := map[string]any{"job_id": j.ID, "job": j.Name}
	for k, v := range extra {
		details[k] = v
	}
	_ = e.store.RecordAudit(context.WithoutCancel(ctx), "panel", "admin", event, msg, &app.ID, details)
}

// RunJob starts a run of a job in the app's live container, as the container's user and with its
// runtime environment (JOB-2). A due run that cannot start is recorded as skipped with the reason; Run
// now (trigger manual) is refused instead. The run itself goes on in the background.
func (e *Engine) RunJob(ctx context.Context, jobID, trigger string) (*store.JobRun, error) {
	j, err := e.store.GetJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	app, err := e.store.GetApp(ctx, j.AppID)
	if err != nil {
		return nil, err
	}
	skip := func(reason string, refuse error) (*store.JobRun, error) {
		if trigger == store.JobTriggerManual {
			return nil, refuse
		}
		r := &store.JobRun{JobID: j.ID, Trigger: trigger, Status: store.JobRunSkipped, Output: reason}
		if err := e.store.StartJobRun(ctx, r); err != nil {
			return nil, err
		}
		_ = e.store.FinishJobRun(ctx, r.ID, store.JobRunSkipped, nil, reason)
		e.auditJob(ctx, app, "job_skipped", fmt.Sprintf("Job %s of %s skipped: %s", j.Name, app.Name, reason), j, map[string]any{"run_id": r.ID})
		return r, nil
	}

	if app.Stopped() {
		return skip("the app is stopped", ErrAppStopped)
	}
	e.mu.Lock()
	running, holder := e.jobRunning[j.ID], e.lockHolders[app.ID]
	if !running && holder == "" {
		e.jobRunning[j.ID] = true
	}
	e.mu.Unlock()
	if running {
		return skip("the previous run is still going", ErrJobRunning)
	}
	if holder != "" {
		busy := &AppBusyError{Kind: holder}
		return skip(busy.Error(), busy)
	}
	release := func() {
		e.mu.Lock()
		delete(e.jobRunning, j.ID)
		e.mu.Unlock()
	}

	var live *store.Deployment
	if app.ActiveReleaseID != nil {
		live, _ = e.store.GetDeployment(ctx, *app.ActiveReleaseID)
	}
	if live == nil {
		release()
		return skip("the app has no live release", fmt.Errorf("%w: %s has no live release", ErrNoLiveContainer, app.Name))
	}
	if _, err := e.host.RunCommand(ctx, "systemctl", "--user", "is-active", name.AppServiceName(app.UnitName, live.ReleaseNumber)); err != nil {
		release()
		return skip("the app's live container is not running", fmt.Errorf("%w: the live container of %s is stopped", ErrNoLiveContainer, app.Name))
	}
	args, err := quadlet.SplitCommand(j.Command)
	if err != nil {
		release()
		return nil, jobInvalid("%v", err)
	}

	r := &store.JobRun{JobID: j.ID, Trigger: trigger}
	if err := e.store.StartJobRun(ctx, r); err != nil {
		release()
		return nil, err
	}
	if trigger == store.JobTriggerManual {
		e.auditJob(ctx, app, "job_run", fmt.Sprintf("Run now: job %s of %s", j.Name, app.Name), j, map[string]any{"run_id": r.ID})
	}
	container := name.AppContainerName(app.UnitName, live.ReleaseNumber)
	secrets := e.AppLogSecrets(ctx, app, live)
	go func() {
		defer release()
		bg := context.WithoutCancel(e.baseCtx)
		rctx, cancel := context.WithTimeout(bg, time.Duration(j.TimeLimitSec)*time.Second)
		defer cancel()
		tail := &outputTail{}
		err := e.host.RunInterruptible(rctx, nil, tail, "podman", append([]string{"exec", container}, args...)...)
		status, code := store.JobRunSucceeded, 0
		var exit *int
		if c, ok := host.ExitCode(err); ok {
			code = c
		}
		if err == nil || code != 0 {
			exit = &code
		}
		output := tail.Masked(secrets)
		switch {
		case err == nil:
		case errors.Is(rctx.Err(), context.DeadlineExceeded):
			status = store.JobRunTimedOut
			output += fmt.Sprintf("\nstopped: the time limit of %s was reached", time.Duration(j.TimeLimitSec)*time.Second)
		default:
			status = store.JobRunFailed
			if exit == nil {
				output += "\n" + builder.NewMasker(secrets).MaskString(err.Error())
			}
		}
		_ = e.store.FinishJobRun(bg, r.ID, status, exit, output)
		if status != store.JobRunSucceeded && trigger == store.JobTriggerSchedule {
			e.auditJob(bg, app, "job_failed", fmt.Sprintf("Job %s of %s %s", j.Name, app.Name, strings.ReplaceAll(status, "_", " ")), j,
				map[string]any{"run_id": r.ID, "exit_code": exit})
		}
	}()
	return r, nil
}
