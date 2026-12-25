-- Append-only migration 0015 (v0.17.1): scheduled database backups, S3/local destinations, and run history.

CREATE TABLE IF NOT EXISTS backup_destinations (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL CHECK (kind IN ('s3', 'local')),
    endpoint TEXT NOT NULL DEFAULT '',
    region TEXT NOT NULL DEFAULT '',
    bucket TEXT NOT NULL DEFAULT '',
    prefix TEXT NOT NULL DEFAULT '',
    credentials_encrypted TEXT NOT NULL DEFAULT '',
    request_sse INTEGER NOT NULL DEFAULT 1,
    local_keep_days INTEGER NOT NULL DEFAULT 3,
    last_test_at TEXT,
    last_test_ok INTEGER,
    last_test_warning TEXT NOT NULL DEFAULT '',
    last_test_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

INSERT OR IGNORE INTO backup_destinations (id, name, kind, local_keep_days)
VALUES ('bdest_local', 'This server', 'local', 3);

CREATE TABLE IF NOT EXISTS database_backup_schedules (
    database_id TEXT PRIMARY KEY REFERENCES databases(id) ON DELETE CASCADE,
    enabled INTEGER NOT NULL DEFAULT 0,
    schedule_kind TEXT NOT NULL CHECK (schedule_kind IN ('daily', 'interval')) DEFAULT 'daily',
    daily_time TEXT NOT NULL DEFAULT '03:00',
    interval_hours INTEGER NOT NULL DEFAULT 6,
    keep_count INTEGER NOT NULL DEFAULT 7,
    destination_ids TEXT NOT NULL DEFAULT '[]',
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE IF NOT EXISTS database_backup_runs (
    id TEXT PRIMARY KEY,
    database_id TEXT NOT NULL REFERENCES databases(id) ON DELETE CASCADE,
    trigger TEXT NOT NULL CHECK (trigger IN ('schedule', 'manual')),
    status TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    format TEXT NOT NULL DEFAULT 'pg_dump_fc',
    encryption TEXT NOT NULL DEFAULT 'none',
    file_name TEXT NOT NULL DEFAULT '',
    size_bytes INTEGER NOT NULL DEFAULT 0,
    sha256 TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    finished_at TEXT
);

CREATE INDEX IF NOT EXISTS idx_database_backup_runs_db_started
    ON database_backup_runs (database_id, started_at DESC);

CREATE TABLE IF NOT EXISTS database_backup_targets (
    id TEXT PRIMARY KEY,
    run_id TEXT NOT NULL REFERENCES database_backup_runs(id) ON DELETE CASCADE,
    destination_id TEXT NOT NULL,
    destination_name TEXT NOT NULL,
    destination_kind TEXT NOT NULL CHECK (destination_kind IN ('s3', 'local')),
    status TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed', 'pruned')),
    object_key TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    pruned_at TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_database_backup_targets_dest_status
    ON database_backup_targets (destination_id, status, created_at DESC);
