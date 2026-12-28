-- Migration 0017_v018_notifications.sql
-- In-app notifications, encrypted notification channel settings, and session client_ip (NOTIF-1..NOTIF-5).
-- Append-only: new tables and nullable/defaulted ADD COLUMN only, no table rebuilds.

CREATE TABLE notifications (
    id TEXT PRIMARY KEY,
    event TEXT NOT NULL CHECK (event IN (
        'deploy_failed',
        'app_crash',
        'backup_failed',
        'cert_renewal_failing',
        'disk_high',
        'deploy_succeeded',
        'new_device_login',
        'dns_problem',
        'update_available'
    )),
    severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'error')),
    title TEXT NOT NULL,
    body TEXT NOT NULL DEFAULT '',
    link TEXT NOT NULL DEFAULT '',
    app_id TEXT REFERENCES apps(id) ON DELETE SET NULL,
    dedupe_key TEXT NOT NULL DEFAULT '',
    resolved_at TEXT,
    read_at TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX idx_notifications_created ON notifications (created_at DESC, id DESC);
CREATE INDEX idx_notifications_dedupe ON notifications (dedupe_key, resolved_at);

CREATE TABLE notification_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    smtp_host TEXT NOT NULL DEFAULT '',
    smtp_port INTEGER NOT NULL DEFAULT 587,
    smtp_username TEXT NOT NULL DEFAULT '',
    smtp_password_encrypted TEXT NOT NULL DEFAULT '', -- AES-256-GCM bound to "notification_settings.smtp_password_encrypted"
    smtp_from TEXT NOT NULL DEFAULT '',
    smtp_to TEXT NOT NULL DEFAULT '',
    webhook_url_encrypted TEXT NOT NULL DEFAULT '',   -- AES-256-GCM bound to "notification_settings.webhook_url_encrypted"
    webhook_host TEXT NOT NULL DEFAULT '',
    webhook_format TEXT NOT NULL DEFAULT 'auto',
    events_json TEXT NOT NULL DEFAULT '{}',
    updated_at TEXT NOT NULL DEFAULT ''
);

-- Used with user_agent to identify new devices on successful login (NOTIF-3).
ALTER TABLE sessions ADD COLUMN client_ip TEXT NOT NULL DEFAULT '';
