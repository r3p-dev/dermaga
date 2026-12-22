package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// JOB-7 and JOB-4 limits.
const (
	MaxJobsPerApp = 20
	KeepJobRuns   = 50
)

// Run triggers and states (JOB-3, JOB-4).
const (
	JobTriggerSchedule = "schedule"
	JobTriggerManual   = "manual" // Run now by the admin

	JobRunRunning   = "running"
	JobRunSucceeded = "succeeded"
	JobRunFailed    = "failed"
	JobRunTimedOut  = "timed_out"
	JobRunSkipped   = "skipped"
)

var (
	// ErrJobNameTaken is returned when the app already has a job with the name (JOB-1).
	ErrJobNameTaken = errors.New("the app already has a job with this name")
	// ErrTooManyJobs is returned for the app's job past MaxJobsPerApp (JOB-7).
	ErrTooManyJobs = fmt.Errorf("an app can have at most %d jobs", MaxJobsPerApp)
)

// Job is one scheduled command of an app (JOB-1). Schedule is a systemd calendar expression or "manual".
type Job struct {
	ID           string
	AppID        string
	Name         string
	Command      string
	Schedule     string
	TimeLimitSec int
	CreatedAt    string
	UpdatedAt    string
}

// JobRun is one run of a job (JOB-4); a skipped run keeps its reason as output.
type JobRun struct {
	ID         string
	JobID      string
	Trigger    string
	Status     string
	StartedAt  string
	FinishedAt *string
	ExitCode   *int
	Output     string
}

const jobColumns = `id, app_id, name, command, schedule, time_limit_sec, created_at, updated_at`

func scanJob(row rowScanner) (*Job, error) {
	var j Job
	err := row.Scan(&j.ID, &j.AppID, &j.Name, &j.Command, &j.Schedule, &j.TimeLimitSec, &j.CreatedAt, &j.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning job: %w", err)
	}
	return &j, nil
}

func jobWriteError(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrJobNameTaken
	}
	return err
}

// CreateJob stores a new job; the count and the insert share one transaction, so two creates cannot
// pass the limit together.
func (s *Store) CreateJob(ctx context.Context, j *Job) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE app_id = ?`, j.AppID).Scan(&n); err != nil {
		return err
	}
	if n >= MaxJobsPerApp {
		return ErrTooManyJobs
	}
	j.ID, j.CreatedAt = newID("job_"), nowText()
	j.UpdatedAt = j.CreatedAt
	if _, err := tx.ExecContext(ctx, `INSERT INTO jobs (`+jobColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.AppID, j.Name, j.Command, j.Schedule, j.TimeLimitSec, j.CreatedAt, j.UpdatedAt); err != nil {
		return jobWriteError(err)
	}
	return tx.Commit()
}

// UpdateJob changes a job's name, command, schedule and time limit.
func (s *Store) UpdateJob(ctx context.Context, j *Job) error {
	j.UpdatedAt = nowText()
	res, err := s.db.ExecContext(ctx, `UPDATE jobs SET name = ?, command = ?, schedule = ?, time_limit_sec = ?, updated_at = ? WHERE id = ?`,
		j.Name, j.Command, j.Schedule, j.TimeLimitSec, j.UpdatedAt, j.ID)
	if err != nil {
		return jobWriteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetJob returns one job.
func (s *Store) GetJob(ctx context.Context, id string) (*Job, error) {
	return scanJob(s.db.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM jobs WHERE id = ?`, id))
}

// ListJobs returns an app's jobs by name; with appID "" every job.
func (s *Store) ListJobs(ctx context.Context, appID string) ([]Job, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+jobColumns+` FROM jobs WHERE ? = '' OR app_id = ? ORDER BY name`, appID, appID)
	if err != nil {
		return nil, fmt.Errorf("listing jobs: %w", err)
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// DeleteJob removes a job and its runs.
func (s *Store) DeleteJob(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM jobs WHERE id = ?`, id)
	return err
}

// StartJobRun records a run; a skipped run is started and finished by the caller at once.
func (s *Store) StartJobRun(ctx context.Context, r *JobRun) error {
	r.ID, r.StartedAt = newID("run_"), nowText()
	if r.Status == "" {
		r.Status = JobRunRunning
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO job_runs (id, job_id, trigger, status, started_at, output) VALUES (?, ?, ?, ?, ?, ?)`,
		r.ID, r.JobID, r.Trigger, r.Status, r.StartedAt, r.Output)
	return err
}

// FinishJobRun stores a run's outcome and keeps the job's last KeepJobRuns runs.
func (s *Store) FinishJobRun(ctx context.Context, id, status string, exitCode *int, output string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE job_runs SET status = ?, exit_code = ?, output = ?, finished_at = ? WHERE id = ?`,
		status, exitCode, output, nowText(), id)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM job_runs WHERE job_id = (SELECT job_id FROM job_runs WHERE id = ?)
		AND id NOT IN (SELECT id FROM job_runs WHERE job_id = (SELECT job_id FROM job_runs WHERE id = ?) ORDER BY started_at DESC LIMIT ?)`,
		id, id, KeepJobRuns)
	return err
}

// FailInterruptedJobRuns marks runs that were going when dermaga stopped as failed.
func (s *Store) FailInterruptedJobRuns(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE job_runs SET status = 'failed', output = output || ?, finished_at = ? WHERE status = 'running'`,
		"\ndermaga stopped during this run", nowText())
	return err
}

// ListJobRuns returns a job's runs, newest first.
func (s *Store) ListJobRuns(ctx context.Context, jobID string) ([]JobRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, job_id, trigger, status, started_at, finished_at, exit_code, output
		FROM job_runs WHERE job_id = ? ORDER BY started_at DESC`, jobID)
	if err != nil {
		return nil, fmt.Errorf("listing job runs: %w", err)
	}
	defer rows.Close()
	var out []JobRun
	for rows.Next() {
		var r JobRun
		var fin sql.NullString
		var code sql.NullInt64
		if err := rows.Scan(&r.ID, &r.JobID, &r.Trigger, &r.Status, &r.StartedAt, &fin, &code, &r.Output); err != nil {
			return nil, err
		}
		if fin.Valid {
			r.FinishedAt = &fin.String
		}
		if code.Valid {
			c := int(code.Int64)
			r.ExitCode = &c
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
