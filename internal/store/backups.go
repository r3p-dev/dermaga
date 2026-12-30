package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	// BackupDestLocalID is the built-in "This server" destination ID.
	BackupDestLocalID = "bdest_local"

	BackupDestKindS3    = "s3"
	BackupDestKindLocal = "local"

	BackupScheduleDaily    = "daily"
	BackupScheduleInterval = "interval"

	BackupTriggerSchedule = "schedule"
	BackupTriggerManual   = "manual"

	BackupStatusRunning   = "running"
	BackupStatusSucceeded = "succeeded"
	BackupStatusFailed    = "failed"
	BackupStatusPruned    = "pruned"

	BackupFormatPgDumpFC = "pg_dump_fc"
	BackupEncryptionNone = "none"

	DefaultLocalKeepDays = 3
	DefaultKeepCount     = 7
)

// BackupDestination is a configured S3-compatible or local backup destination.
type BackupDestination struct {
	ID                   string  `json:"id"`
	Name                 string  `json:"name"`
	Kind                 string  `json:"kind"`
	Endpoint             string  `json:"endpoint"`
	Region               string  `json:"region"`
	Bucket               string  `json:"bucket"`
	Prefix               string  `json:"prefix"`
	CredentialsEncrypted string  `json:"-"`
	RequestSSE           bool    `json:"request_sse"`
	LocalKeepDays        int     `json:"local_keep_days"`
	LastTestAt           *string `json:"last_test_at,omitempty"`
	LastTestOK           *bool   `json:"last_test_ok,omitempty"`
	LastTestWarning      string  `json:"last_test_warning,omitempty"`
	LastTestError        string  `json:"last_test_error,omitempty"`
	CreatedAt            string  `json:"created_at"`
	UpdatedAt            string  `json:"updated_at"`
}

// BackupSchedule is a database's backup schedule configuration.
type BackupSchedule struct {
	DatabaseID     string   `json:"database_id"`
	Enabled        bool     `json:"enabled"`
	ScheduleKind   string   `json:"schedule_kind"`
	DailyTime      string   `json:"daily_time"`
	IntervalHours  int      `json:"interval_hours"`
	KeepCount      int      `json:"keep_count"`
	DestinationIDs []string `json:"destination_ids"`
	UpdatedAt      string   `json:"updated_at"`
}

// BackupTarget records the outcome of uploading one backup run to one destination.
type BackupTarget struct {
	ID              string  `json:"id"`
	RunID           string  `json:"run_id"`
	DestinationID   string  `json:"destination_id"`
	DestinationName string  `json:"destination_name"`
	DestinationKind string  `json:"destination_kind"`
	Status          string  `json:"status"`
	ObjectKey       string  `json:"object_key"`
	ErrorMessage    string  `json:"error_message,omitempty"`
	PrunedAt        *string `json:"pruned_at,omitempty"`
	CreatedAt       string  `json:"created_at"`
}

// BackupRun records one scheduled or manual database backup run.
type BackupRun struct {
	ID           string         `json:"id"`
	DatabaseID   string         `json:"database_id"`
	Trigger      string         `json:"trigger"`
	Status       string         `json:"status"`
	Format       string         `json:"format"`
	Encryption   string         `json:"encryption"`
	FileName     string         `json:"file_name"`
	SizeBytes    int64          `json:"size_bytes"`
	SHA256       string         `json:"sha256"`
	ErrorMessage string         `json:"error_message,omitempty"`
	StartedAt    string         `json:"started_at"`
	FinishedAt   *string        `json:"finished_at,omitempty"`
	Targets      []BackupTarget `json:"targets"`
}

func randomBackupID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---- destinations ----

func (s *Store) ListBackupDestinations(ctx context.Context) ([]BackupDestination, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, kind, endpoint, region, bucket, prefix, credentials_encrypted,
		       request_sse, local_keep_days, last_test_at, last_test_ok, last_test_warning, last_test_error,
		       created_at, updated_at
		FROM backup_destinations
		ORDER BY CASE WHEN kind = 'local' THEN 0 ELSE 1 END, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BackupDestination
	for rows.Next() {
		d, err := scanBackupDestination(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) GetBackupDestination(ctx context.Context, id string) (*BackupDestination, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, kind, endpoint, region, bucket, prefix, credentials_encrypted,
		       request_sse, local_keep_days, last_test_at, last_test_ok, last_test_warning, last_test_error,
		       created_at, updated_at
		FROM backup_destinations WHERE id = ?`, id)
	d, err := scanBackupDestination(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Store) CreateBackupDestination(ctx context.Context, d *BackupDestination) error {
	if d.ID == "" {
		d.ID = randomBackupID("bdest_")
	}
	if d.LocalKeepDays <= 0 {
		d.LocalKeepDays = DefaultLocalKeepDays
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO backup_destinations (
			id, name, kind, endpoint, region, bucket, prefix, credentials_encrypted,
			request_sse, local_keep_days
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.Name, d.Kind, d.Endpoint, d.Region, d.Bucket, d.Prefix, d.CredentialsEncrypted,
		boolToInt(d.RequestSSE), d.LocalKeepDays,
	)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrNameTaken
	}
	return err
}

func (s *Store) UpdateBackupDestination(ctx context.Context, d *BackupDestination) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE backup_destinations
		SET name = ?, endpoint = ?, region = ?, bucket = ?, prefix = ?,
		    credentials_encrypted = ?, request_sse = ?, local_keep_days = ?,
		    updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
		WHERE id = ?`,
		d.Name, d.Endpoint, d.Region, d.Bucket, d.Prefix,
		d.CredentialsEncrypted, boolToInt(d.RequestSSE), d.LocalKeepDays,
		d.ID,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrNameTaken
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) RecordBackupDestinationTest(ctx context.Context, id string, ok bool, warning, errMsg string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE backup_destinations
		SET last_test_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now'),
		    last_test_ok = ?, last_test_warning = ?, last_test_error = ?,
		    updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
		WHERE id = ?`, boolToInt(ok), warning, errMsg, id)
	return err
}

func (s *Store) DeleteBackupDestination(ctx context.Context, id string) error {
	if id == BackupDestLocalID {
		return errors.New("the built-in local destination cannot be deleted")
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM backup_destinations WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

type backupScanner interface {
	Scan(dest ...any) error
}

func scanBackupDestination(sc backupScanner) (BackupDestination, error) {
	var d BackupDestination
	var sse int
	var lastOK sql.NullInt64
	var lastAt sql.NullString
	err := sc.Scan(
		&d.ID, &d.Name, &d.Kind, &d.Endpoint, &d.Region, &d.Bucket, &d.Prefix, &d.CredentialsEncrypted,
		&sse, &d.LocalKeepDays, &lastAt, &lastOK, &d.LastTestWarning, &d.LastTestError,
		&d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		return d, err
	}
	d.RequestSSE = sse != 0
	if lastAt.Valid {
		v := lastAt.String
		d.LastTestAt = &v
	}
	if lastOK.Valid {
		v := lastOK.Int64 != 0
		d.LastTestOK = &v
	}
	return d, nil
}

// ---- schedules ----

func (s *Store) GetBackupSchedule(ctx context.Context, databaseID string) (*BackupSchedule, error) {
	var sc BackupSchedule
	var enabled int
	var destJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT database_id, enabled, schedule_kind, daily_time, interval_hours, keep_count, destination_ids, updated_at
		FROM database_backup_schedules WHERE database_id = ?`, databaseID).Scan(
		&sc.DatabaseID, &enabled, &sc.ScheduleKind, &sc.DailyTime, &sc.IntervalHours, &sc.KeepCount, &destJSON, &sc.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return &BackupSchedule{
			DatabaseID:     databaseID,
			Enabled:        false,
			ScheduleKind:   BackupScheduleDaily,
			DailyTime:      "03:00",
			IntervalHours:  6,
			KeepCount:      DefaultKeepCount,
			DestinationIDs: []string{BackupDestLocalID},
		}, nil
	}
	if err != nil {
		return nil, err
	}
	sc.Enabled = enabled != 0
	if err := json.Unmarshal([]byte(destJSON), &sc.DestinationIDs); err != nil {
		sc.DestinationIDs = []string{}
	}
	return &sc, nil
}

func (s *Store) ListEnabledBackupSchedules(ctx context.Context) ([]BackupSchedule, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT database_id, enabled, schedule_kind, daily_time, interval_hours, keep_count, destination_ids, updated_at
		FROM database_backup_schedules WHERE enabled = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BackupSchedule
	for rows.Next() {
		var sc BackupSchedule
		var enabled int
		var destJSON string
		if err := rows.Scan(&sc.DatabaseID, &enabled, &sc.ScheduleKind, &sc.DailyTime, &sc.IntervalHours, &sc.KeepCount, &destJSON, &sc.UpdatedAt); err != nil {
			return nil, err
		}
		sc.Enabled = enabled != 0
		_ = json.Unmarshal([]byte(destJSON), &sc.DestinationIDs)
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (s *Store) SaveBackupSchedule(ctx context.Context, sc *BackupSchedule) error {
	if sc.DestinationIDs == nil {
		sc.DestinationIDs = []string{}
	}
	destJSON, err := json.Marshal(sc.DestinationIDs)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO database_backup_schedules (
			database_id, enabled, schedule_kind, daily_time, interval_hours, keep_count, destination_ids, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
		ON CONFLICT(database_id) DO UPDATE SET
			enabled = excluded.enabled,
			schedule_kind = excluded.schedule_kind,
			daily_time = excluded.daily_time,
			interval_hours = excluded.interval_hours,
			keep_count = excluded.keep_count,
			destination_ids = excluded.destination_ids,
			updated_at = excluded.updated_at`,
		sc.DatabaseID, boolToInt(sc.Enabled), sc.ScheduleKind, sc.DailyTime, sc.IntervalHours, sc.KeepCount, string(destJSON),
	)
	return err
}

// ---- runs & targets ----

func (s *Store) CreateBackupRun(ctx context.Context, r *BackupRun) error {
	if r.ID == "" {
		r.ID = randomBackupID("brun_")
	}
	if r.Format == "" {
		r.Format = BackupFormatPgDumpFC
	}
	if r.Encryption == "" {
		r.Encryption = BackupEncryptionNone
	}
	if r.Status == "" {
		r.Status = BackupStatusRunning
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO database_backup_runs (
			id, database_id, trigger, status, format, encryption, file_name
		) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.DatabaseID, r.Trigger, r.Status, r.Format, r.Encryption, r.FileName,
	)
	return err
}

func (s *Store) FinishBackupRun(ctx context.Context, id, status string, sizeBytes int64, sha256Hex, errMsg string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE database_backup_runs
		SET status = ?, size_bytes = ?, sha256 = ?, error_message = ?,
		    finished_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
		WHERE id = ?`, status, sizeBytes, sha256Hex, errMsg, id)
	return err
}

func (s *Store) CreateBackupTarget(ctx context.Context, t *BackupTarget) error {
	if t.ID == "" {
		t.ID = randomBackupID("btgt_")
	}
	if t.Status == "" {
		t.Status = BackupStatusRunning
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO database_backup_targets (
			id, run_id, destination_id, destination_name, destination_kind, status, object_key, error_message
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.RunID, t.DestinationID, t.DestinationName, t.DestinationKind, t.Status, t.ObjectKey, t.ErrorMessage,
	)
	return err
}

func (s *Store) UpdateBackupTarget(ctx context.Context, id, status, objectKey, errMsg string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE database_backup_targets
		SET status = ?, object_key = ?, error_message = ?
		WHERE id = ?`, status, objectKey, errMsg, id)
	return err
}

func (s *Store) MarkBackupTargetPruned(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE database_backup_targets
		SET status = 'pruned', pruned_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
		WHERE id = ?`, id)
	return err
}

func (s *Store) GetBackupRun(ctx context.Context, id string) (*BackupRun, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, database_id, trigger, status, format, encryption, file_name,
		       size_bytes, sha256, error_message, started_at, finished_at
		FROM database_backup_runs WHERE id = ?`, id)
	r, err := scanBackupRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Targets, err = s.listBackupTargetsForRun(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) ListBackupRuns(ctx context.Context, databaseID string, limit, offset int) ([]BackupRun, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM database_backup_runs WHERE database_id = ?`, databaseID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, database_id, trigger, status, format, encryption, file_name,
		       size_bytes, sha256, error_message, started_at, finished_at
		FROM database_backup_runs
		WHERE database_id = ?
		ORDER BY started_at DESC, rowid DESC
		LIMIT ? OFFSET ?`, databaseID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	runs := make([]BackupRun, 0)
	for rows.Next() {
		r, err := scanBackupRun(rows)
		if err != nil {
			return nil, 0, err
		}
		runs = append(runs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	for i := range runs {
		runs[i].Targets, err = s.listBackupTargetsForRun(ctx, runs[i].ID)
		if err != nil {
			return nil, 0, err
		}
	}
	return runs, total, nil
}

func (s *Store) LastSuccessfulBackupRun(ctx context.Context, databaseID string) (*BackupRun, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, database_id, trigger, status, format, encryption, file_name,
		       size_bytes, sha256, error_message, started_at, finished_at
		FROM database_backup_runs
		WHERE database_id = ? AND status = 'succeeded'
		ORDER BY finished_at DESC, started_at DESC, rowid DESC
		LIMIT 1`, databaseID)
	r, err := scanBackupRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ListSucceededTargetsForRetention returns succeeded targets for one database and one destination,
// newest first, so retention can prune strictly per destination after that destination succeeded.
func (s *Store) ListSucceededTargetsForRetention(ctx context.Context, databaseID, destinationID string) ([]BackupTarget, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, t.run_id, t.destination_id, t.destination_name, t.destination_kind,
		       t.status, t.object_key, t.error_message, t.pruned_at, t.created_at
		FROM database_backup_targets t
		JOIN database_backup_runs r ON r.id = t.run_id
		WHERE r.database_id = ? AND t.destination_id = ? AND t.status = 'succeeded'
		ORDER BY t.created_at DESC, t.rowid DESC`, databaseID, destinationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanBackupTargets(rows)
}

func (s *Store) listBackupTargetsForRun(ctx context.Context, runID string) ([]BackupTarget, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, run_id, destination_id, destination_name, destination_kind,
		       status, object_key, error_message, pruned_at, created_at
		FROM database_backup_targets
		WHERE run_id = ?
		ORDER BY CASE WHEN destination_kind = 'local' THEN 0 ELSE 1 END, destination_name ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanBackupTargets(rows)
}

func scanBackupRun(sc backupScanner) (BackupRun, error) {
	var r BackupRun
	var finished sql.NullString
	err := sc.Scan(
		&r.ID, &r.DatabaseID, &r.Trigger, &r.Status, &r.Format, &r.Encryption, &r.FileName,
		&r.SizeBytes, &r.SHA256, &r.ErrorMessage, &r.StartedAt, &finished,
	)
	if err != nil {
		return r, err
	}
	if finished.Valid {
		v := finished.String
		r.FinishedAt = &v
	}
	return r, nil
}

func scanBackupTargets(rows *sql.Rows) ([]BackupTarget, error) {
	out := make([]BackupTarget, 0)
	for rows.Next() {
		var t BackupTarget
		var pruned sql.NullString
		if err := rows.Scan(
			&t.ID, &t.RunID, &t.DestinationID, &t.DestinationName, &t.DestinationKind,
			&t.Status, &t.ObjectKey, &t.ErrorMessage, &pruned, &t.CreatedAt,
		); err != nil {
			return nil, err
		}
		if pruned.Valid {
			v := pruned.String
			t.PrunedAt = &v
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// FailRunningBackupRuns marks any in-progress backup runs as failed (called on daemon startup)
// and returns the interrupted runs so notifications can be emitted for each one.
func (s *Store) FailRunningBackupRuns(ctx context.Context) ([]BackupRun, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, database_id, trigger
		FROM database_backup_runs
		WHERE status = 'running'`)
	if err != nil {
		return nil, fmt.Errorf("listing interrupted backup runs: %w", err)
	}
	var interrupted []BackupRun
	for rows.Next() {
		var r BackupRun
		if err := rows.Scan(&r.ID, &r.DatabaseID, &r.Trigger); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scanning interrupted backup run: %w", err)
		}
		interrupted = append(interrupted, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("reading interrupted backup runs: %w", err)
	}
	_ = rows.Close()

	_, err = s.db.ExecContext(ctx, `
		UPDATE database_backup_runs
		SET status = 'failed', error_message = 'interrupted by daemon restart',
		    finished_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
		WHERE status = 'running'`)
	if err != nil {
		return nil, fmt.Errorf("marking interrupted backup runs failed: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE database_backup_targets
		SET status = 'failed', error_message = 'interrupted by daemon restart'
		WHERE status = 'running'`)
	return interrupted, err
}
