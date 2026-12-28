package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	MaxNotificationRows = 500
	MaxNotificationAge  = 90 * 24 * time.Hour
)

// Notification is one in-app bell row (NOTIF-1).
type Notification struct {
	ID         string  `json:"id"`
	Event      string  `json:"event"`
	Severity   string  `json:"severity"`
	Title      string  `json:"title"`
	Body       string  `json:"detail"`
	Link       string  `json:"href,omitempty"`
	AppID      *string `json:"app_id,omitempty"`
	ProjectID  *string `json:"project_id,omitempty"`
	DedupeKey  string  `json:"-"`
	ResolvedAt *string `json:"resolved_at,omitempty"`
	ReadAt     *string `json:"read_at,omitempty"`
	LastSentAt *string `json:"-"`
	CreatedAt  string  `json:"created_at"`
}

// NotificationSettingsRow stores channel credentials (encrypted) and per-event switches (NOTIF-2..NOTIF-5).
type NotificationSettingsRow struct {
	SMTPHost              string
	SMTPPort              int
	SMTPUsername          string
	SMTPPasswordEncrypted string
	SMTPFrom              string
	SMTPTo                string
	WebhookURLEncrypted   string
	WebhookHost           string
	WebhookFormat         string
	EventsJSON            string
	UpdatedAt             string
}

// CreateNotification inserts a bell notification and enforces the 90-day / 500-row cap
// without ever deleting unresolved problems.
func (s *Store) CreateNotification(ctx context.Context, n *Notification) error {
	if n.ID == "" {
		n.ID = newID("ntf_")
	}
	if n.CreatedAt == "" {
		n.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if n.Severity == "" {
		n.Severity = "info"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if n.LastSentAt == nil {
		ts := n.CreatedAt
		n.LastSentAt = &ts
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO notifications (id, event, severity, title, body, link, app_id, project_id, dedupe_key, resolved_at, read_at, last_sent_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.Event, n.Severity, n.Title, n.Body, n.Link, n.AppID, n.ProjectID, n.DedupeKey, n.ResolvedAt, n.ReadAt, n.LastSentAt, n.CreatedAt,
	); err != nil {
		return fmt.Errorf("inserting notification: %w", err)
	}
	if err := pruneNotificationsTx(ctx, tx, time.Now().UTC()); err != nil {
		return err
	}
	return tx.Commit()
}

// pruneNotificationsTx deletes resolved/one-shot notifications older than 90 days and trims
// resolved/non-open rows beyond the 500-row cap. Unresolved problems (dedupe_key != ” AND
// resolved_at IS NULL) are never pruned so they are not reported again.
func pruneNotificationsTx(ctx context.Context, tx *sql.Tx, now time.Time) error {
	cutoff := now.Add(-MaxNotificationAge).UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM notifications
		WHERE created_at < ?
		  AND NOT (dedupe_key != '' AND resolved_at IS NULL)`, cutoff); err != nil {
		return fmt.Errorf("pruning old notifications: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM notifications
		WHERE NOT (dedupe_key != '' AND resolved_at IS NULL)
		  AND id NOT IN (
			SELECT id FROM notifications ORDER BY created_at DESC, id DESC LIMIT ?
		)`, MaxNotificationRows); err != nil {
		return fmt.Errorf("capping notification rows: %w", err)
	}
	return nil
}

// GetOpenNotificationByDedupeKey returns the newest unresolved notification with dedupeKey (or nil).
func (s *Store) GetOpenNotificationByDedupeKey(ctx context.Context, dedupeKey string) (*Notification, error) {
	if dedupeKey == "" {
		return nil, nil
	}
	var n Notification
	err := s.db.QueryRowContext(ctx, `
		SELECT id, event, severity, title, body, link, app_id, project_id, dedupe_key, resolved_at, read_at, last_sent_at, created_at
		FROM notifications
		WHERE dedupe_key = ? AND resolved_at IS NULL
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, dedupeKey).Scan(
		&n.ID, &n.Event, &n.Severity, &n.Title, &n.Body, &n.Link, &n.AppID, &n.ProjectID, &n.DedupeKey, &n.ResolvedAt, &n.ReadAt, &n.LastSentAt, &n.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("loading open notification: %w", err)
	}
	return &n, nil
}

// UpdateNotificationLastSent records when an open notification was last dispatched to channels.
func (s *Store) UpdateNotificationLastSent(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE notifications SET last_sent_at = ? WHERE id = ?`, at.UTC().Format(time.RFC3339), id)
	if err != nil {
		return fmt.Errorf("updating notification last_sent_at: %w", err)
	}
	return nil
}

// ListOpenProblemNotifications returns all unresolved notifications that have a dedupe_key.
func (s *Store) ListOpenProblemNotifications(ctx context.Context) ([]Notification, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, event, severity, title, body, link, app_id, project_id, dedupe_key, resolved_at, read_at, last_sent_at, created_at
		FROM notifications
		WHERE dedupe_key != '' AND resolved_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("listing open problem notifications: %w", err)
	}
	defer rows.Close()

	var out []Notification
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Event, &n.Severity, &n.Title, &n.Body, &n.Link, &n.AppID, &n.ProjectID, &n.DedupeKey, &n.ResolvedAt, &n.ReadAt, &n.LastSentAt, &n.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning open notification: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ResolveNotificationsByEvent marks all unresolved notifications of event as resolved.
func (s *Store) ResolveNotificationsByEvent(ctx context.Context, event string, at time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		UPDATE notifications SET resolved_at = ? WHERE event = ? AND resolved_at IS NULL`,
		at.UTC().Format(time.RFC3339), event)
	if err != nil {
		return 0, fmt.Errorf("resolving notifications by event: %w", err)
	}
	return res.RowsAffected()
}

// ResolveNotificationsByDedupeKey marks all unresolved notifications matching dedupeKey as resolved.
func (s *Store) ResolveNotificationsByDedupeKey(ctx context.Context, dedupeKey string, at time.Time) (int64, error) {
	if dedupeKey == "" {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE notifications SET resolved_at = ? WHERE dedupe_key = ? AND resolved_at IS NULL`,
		at.UTC().Format(time.RFC3339), dedupeKey)
	if err != nil {
		return 0, fmt.Errorf("resolving notifications: %w", err)
	}
	return res.RowsAffected()
}

// ListNotificationsPage returns a page of notifications (newest first, id tie-breaker), total count, and unread count.
func (s *Store) ListNotificationsPage(ctx context.Context, limit, offset int) ([]Notification, int, int, error) {
	var total, unread int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN read_at IS NULL THEN 1 ELSE 0 END), 0) FROM notifications`).Scan(&total, &unread); err != nil {
		return nil, 0, 0, fmt.Errorf("counting notifications: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, event, severity, title, body, link, app_id, project_id, dedupe_key, resolved_at, read_at, last_sent_at, created_at
		FROM notifications
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("listing notifications: %w", err)
	}
	defer rows.Close()

	out := make([]Notification, 0)
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Event, &n.Severity, &n.Title, &n.Body, &n.Link, &n.AppID, &n.ProjectID, &n.DedupeKey, &n.ResolvedAt, &n.ReadAt, &n.LastSentAt, &n.CreatedAt); err != nil {
			return nil, 0, 0, fmt.Errorf("scanning notification: %w", err)
		}
		out = append(out, n)
	}
	return out, total, unread, rows.Err()
}

// MarkNotificationsRead marks the given IDs (or all unread notifications when ids is empty) as read.
func (s *Store) MarkNotificationsRead(ctx context.Context, ids []string) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if len(ids) == 0 {
		res, err := s.db.ExecContext(ctx, `UPDATE notifications SET read_at = ? WHERE read_at IS NULL`, now)
		if err != nil {
			return 0, fmt.Errorf("marking all notifications read: %w", err)
		}
		return res.RowsAffected()
	}
	placeholders := make([]string, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, now)
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE notifications SET read_at = ? WHERE read_at IS NULL AND id IN (`+strings.Join(placeholders, ", ")+`)`, args...)
	if err != nil {
		return 0, fmt.Errorf("marking notifications read: %w", err)
	}
	return res.RowsAffected()
}

// RecordKnownDevice records tokenHash on a successful login. It returns isNew=true when
// known_devices was non-empty AND tokenHash had not been seen before. The very first device
// registered on an empty table returns isNew=false so initial setup does not trigger an alert.
func (s *Store) RecordKnownDevice(ctx context.Context, tokenHash, userAgent string, now time.Time) (isNew bool, err error) {
	ts := now.UTC().Format(time.RFC3339)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var existing int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM known_devices WHERE token_hash = ?`, tokenHash).Scan(&existing); err != nil {
		return false, err
	}
	if existing > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE known_devices SET user_agent = ?, last_seen_at = ? WHERE token_hash = ?`, userAgent, ts, tokenHash); err != nil {
			return false, err
		}
		return false, tx.Commit()
	}

	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM known_devices`).Scan(&total); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO known_devices (token_hash, user_agent, first_seen_at, last_seen_at) VALUES (?, ?, ?, ?)`, tokenHash, userAgent, ts, ts); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return total > 0, nil
}

// GetNotificationSettings loads the singleton notification settings row (returns defaults if missing).
func (s *Store) GetNotificationSettings(ctx context.Context) (*NotificationSettingsRow, error) {
	var row NotificationSettingsRow
	err := s.db.QueryRowContext(ctx, `
		SELECT smtp_host, smtp_port, smtp_username, smtp_password_encrypted, smtp_from, smtp_to,
		       webhook_url_encrypted, webhook_host, webhook_format, events_json, updated_at
		FROM notification_settings WHERE id = 1`).Scan(
		&row.SMTPHost, &row.SMTPPort, &row.SMTPUsername, &row.SMTPPasswordEncrypted, &row.SMTPFrom, &row.SMTPTo,
		&row.WebhookURLEncrypted, &row.WebhookHost, &row.WebhookFormat, &row.EventsJSON, &row.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return &NotificationSettingsRow{SMTPPort: 587, WebhookFormat: "auto", EventsJSON: "{}"}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("loading notification settings: %w", err)
	}
	return &row, nil
}

// SaveNotificationSettings upserts the singleton notification settings row.
func (s *Store) SaveNotificationSettings(ctx context.Context, row *NotificationSettingsRow) error {
	row.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if row.WebhookFormat == "" {
		row.WebhookFormat = "auto"
	}
	if row.EventsJSON == "" {
		row.EventsJSON = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO notification_settings (
			id, smtp_host, smtp_port, smtp_username, smtp_password_encrypted, smtp_from, smtp_to,
			webhook_url_encrypted, webhook_host, webhook_format, events_json, updated_at
		) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			smtp_host = excluded.smtp_host,
			smtp_port = excluded.smtp_port,
			smtp_username = excluded.smtp_username,
			smtp_password_encrypted = excluded.smtp_password_encrypted,
			smtp_from = excluded.smtp_from,
			smtp_to = excluded.smtp_to,
			webhook_url_encrypted = excluded.webhook_url_encrypted,
			webhook_host = excluded.webhook_host,
			webhook_format = excluded.webhook_format,
			events_json = excluded.events_json,
			updated_at = excluded.updated_at`,
		row.SMTPHost, row.SMTPPort, row.SMTPUsername, row.SMTPPasswordEncrypted, row.SMTPFrom, row.SMTPTo,
		row.WebhookURLEncrypted, row.WebhookHost, row.WebhookFormat, row.EventsJSON, row.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("saving notification settings: %w", err)
	}
	return nil
}
