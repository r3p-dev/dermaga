package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Upload targets (VOL-9, DB-10).
const (
	UploadVolume  = "volume"  // into an app's volume; TargetID is the volume's ID
	UploadRestore = "restore" // a dump to restore; TargetID is the database's ID
)

// Upload states. Receiving and processing are active: one per target at a time.
const (
	UploadReceiving  = "receiving"
	UploadProcessing = "processing"
	UploadDone       = "done"
	UploadFailed     = "failed"
	UploadCancelled  = "cancelled"
)

// ErrUploadActive is returned when the target already has an upload that is not finished (VOL-9).
var ErrUploadActive = errors.New("an upload into it is already in progress")

// Upload is one resumable upload: the browser sends parts, the server keeps the received bytes (VOL-9).
type Upload struct {
	ID         string
	TargetKind string
	TargetID   string
	FileName   string
	FileSize   int64
	FileMtime  string
	Received   int64
	Options    string // JSON, see deploy.UploadOptions
	Status     string
	LastError  string
	SHA256     string
	CreatedAt  string
	UpdatedAt  string
}

const uploadColumns = `id, target_kind, target_id, file_name, file_size, file_mtime, received, options, status, last_error, sha256, created_at, updated_at`

func scanUpload(row rowScanner) (*Upload, error) {
	var u Upload
	err := row.Scan(&u.ID, &u.TargetKind, &u.TargetID, &u.FileName, &u.FileSize, &u.FileMtime, &u.Received, &u.Options, &u.Status, &u.LastError, &u.SHA256, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning upload: %w", err)
	}
	return &u, nil
}

// textTime has a fixed width, so the stored times sort as text (RFC3339Nano drops trailing zeros).
const textTime = "2006-01-02T15:04:05.000000000Z"

func nowText() string { return time.Now().UTC().Format(textTime) }

// CreateUpload stores a new upload in state receiving; the unique index refuses a second active one.
func (s *Store) CreateUpload(ctx context.Context, u *Upload) error {
	u.ID, u.Status, u.Received = newID("upl_"), UploadReceiving, 0
	u.CreatedAt = nowText()
	u.UpdatedAt = u.CreatedAt
	if u.Options == "" {
		u.Options = "{}"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO uploads (`+uploadColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.TargetKind, u.TargetID, u.FileName, u.FileSize, u.FileMtime, u.Received, u.Options, u.Status, u.LastError, u.SHA256, u.CreatedAt, u.UpdatedAt)
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrUploadActive
	}
	return err
}

// GetUpload returns one upload.
func (s *Store) GetUpload(ctx context.Context, id string) (*Upload, error) {
	return scanUpload(s.db.QueryRowContext(ctx, `SELECT `+uploadColumns+` FROM uploads WHERE id = ?`, id))
}

// ActiveUpload returns the target's upload that is receiving or processing, or ErrNotFound.
func (s *Store) ActiveUpload(ctx context.Context, kind, targetID string) (*Upload, error) {
	return scanUpload(s.db.QueryRowContext(ctx, `SELECT `+uploadColumns+` FROM uploads
		WHERE target_kind = ? AND target_id = ? AND status IN ('receiving', 'processing')`, kind, targetID))
}

// ListActiveUploads returns every upload that is receiving or processing.
func (s *Store) ListActiveUploads(ctx context.Context) ([]Upload, error) {
	return s.listUploads(ctx, `WHERE status IN ('receiving', 'processing') ORDER BY created_at`)
}

// ListStaleUploads returns receiving uploads last touched before t (the 24 h cleanup, VOL-9).
func (s *Store) ListStaleUploads(ctx context.Context, before time.Time) ([]Upload, error) {
	return s.listUploads(ctx, `WHERE status = 'receiving' AND updated_at < ? ORDER BY created_at`, before.UTC().Format(textTime))
}

func (s *Store) listUploads(ctx context.Context, where string, args ...any) ([]Upload, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+uploadColumns+` FROM uploads `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("listing uploads: %w", err)
	}
	defer rows.Close()
	var out []Upload
	for rows.Next() {
		u, err := scanUpload(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// AdvanceUpload moves received from one offset to the next; false when another part got there first.
func (s *Store) AdvanceUpload(ctx context.Context, id string, from, to int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE uploads SET received = ?, updated_at = ? WHERE id = ? AND received = ? AND status = 'receiving'`,
		to, nowText(), id, from)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SetUploadProcessing moves a fully received upload to processing; false if it was not receiving.
func (s *Store) SetUploadProcessing(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE uploads SET status = 'processing', updated_at = ? WHERE id = ? AND status = 'receiving' AND received = file_size`,
		nowText(), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// SetUploadSHA256 stores the server-computed SHA-256 hex digest of the completed upload file.
func (s *Store) SetUploadSHA256(ctx context.Context, id, sum string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE uploads SET sha256 = ?, updated_at = ? WHERE id = ?`, sum, nowText(), id)
	return err
}

// FinishUpload sets a final state (done, failed or cancelled) with the reason of a failure.
func (s *Store) FinishUpload(ctx context.Context, id, status, lastError string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE uploads SET status = ?, last_error = ?, updated_at = ? WHERE id = ?`,
		status, lastError, nowText(), id)
	return err
}

// FailInterruptedUploads marks uploads that were processing when dermaga stopped as failed.
func (s *Store) FailInterruptedUploads(ctx context.Context) ([]Upload, error) {
	list, err := s.listUploads(ctx, `WHERE status = 'processing'`)
	if err != nil {
		return nil, err
	}
	for _, u := range list {
		if err := s.FinishUpload(ctx, u.ID, UploadFailed, "dermaga stopped while it was being processed"); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// Restore states (DB-10).
const (
	RestoreRunning   = "running"
	RestoreSucceeded = "succeeded"
	RestoreFailed    = "failed"
	RestoreCancelled = "cancelled"
)

// keepRestores bounds a database's restore history.
const keepRestores = 20

// Restore is one Restore dump of a database, kept as its history (DB-10).
type Restore struct {
	ID           string
	DatabaseID   string
	FileName     string
	FileSize     int64
	Options      string
	Status       string
	Output       string
	PreDumpBytes int64
	StartedAt    string
	FinishedAt   *string
}

// StartRestore records a restore in state running.
func (s *Store) StartRestore(ctx context.Context, r *Restore) error {
	r.ID, r.Status, r.StartedAt = newID("rst_"), RestoreRunning, nowText()
	if r.Options == "" {
		r.Options = "{}"
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO db_restores (id, database_id, file_name, file_size, options, status, started_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.DatabaseID, r.FileName, r.FileSize, r.Options, r.Status, r.StartedAt)
	return err
}

// FinishRestore stores a restore's outcome and output, and keeps the last keepRestores of the database.
func (s *Store) FinishRestore(ctx context.Context, id, status, output string, preDumpBytes int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE db_restores SET status = ?, output = ?, pre_dump_bytes = ?, finished_at = ? WHERE id = ?`,
		status, output, preDumpBytes, nowText(), id)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM db_restores WHERE database_id = (SELECT database_id FROM db_restores WHERE id = ?)
		AND id NOT IN (SELECT id FROM db_restores WHERE database_id = (SELECT database_id FROM db_restores WHERE id = ?) ORDER BY started_at DESC LIMIT ?)`,
		id, id, keepRestores)
	return err
}

// FailInterruptedRestores marks restores that were running when dermaga stopped as failed.
func (s *Store) FailInterruptedRestores(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE db_restores SET status = 'failed', output = output || ?, finished_at = ? WHERE status = 'running'`,
		"\ndermaga stopped during the restore; the single transaction was not committed", nowText())
	return err
}

// ListRestores returns a database's restore history, newest first.
func (s *Store) ListRestores(ctx context.Context, databaseID string) ([]Restore, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, database_id, file_name, file_size, options, status, output, pre_dump_bytes, started_at, finished_at
		FROM db_restores WHERE database_id = ? ORDER BY started_at DESC`, databaseID)
	if err != nil {
		return nil, fmt.Errorf("listing restores: %w", err)
	}
	defer rows.Close()
	var out []Restore
	for rows.Next() {
		var r Restore
		var fin sql.NullString
		if err := rows.Scan(&r.ID, &r.DatabaseID, &r.FileName, &r.FileSize, &r.Options, &r.Status, &r.Output, &r.PreDumpBytes, &r.StartedAt, &fin); err != nil {
			return nil, err
		}
		if fin.Valid {
			r.FinishedAt = &fin.String
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
