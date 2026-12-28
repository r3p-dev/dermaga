-- Migration 0018_v018_known_devices.sql
-- Device recognition cookie store for new_device_login (NOTIF-3) and project_id on notifications.
-- Append-only: new table and nullable ADD COLUMN only, no table rebuilds.

CREATE TABLE known_devices (
    token_hash TEXT PRIMARY KEY, -- SHA-256 hex of the HttpOnly device cookie value
    user_agent TEXT NOT NULL DEFAULT '',
    first_seen_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    last_seen_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

ALTER TABLE notifications ADD COLUMN project_id TEXT REFERENCES projects(id) ON DELETE SET NULL;
