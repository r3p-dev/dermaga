-- Migration 0012_m17_uploads_jobs.sql (VOL-9, DB-10, JOB-1..JOB-7).

-- VOL-9: a resumable upload; the received bytes stay in the staging folder until it ends.
CREATE TABLE uploads (
    id TEXT PRIMARY KEY,
    target_kind TEXT NOT NULL CHECK (target_kind IN ('volume', 'restore')),
    target_id TEXT NOT NULL,
    file_name TEXT NOT NULL,
    file_size INTEGER NOT NULL CHECK (file_size > 0),
    file_mtime TEXT NOT NULL,
    received INTEGER NOT NULL DEFAULT 0 CHECK (received >= 0 AND received <= file_size),
    options TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL CHECK (status IN ('receiving', 'processing', 'done', 'failed', 'cancelled')),
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
-- One upload per volume, and one restore per database, at a time.
CREATE UNIQUE INDEX uploads_one_active ON uploads(target_kind, target_id) WHERE status IN ('receiving', 'processing');

-- DB-10: a database's restore history; the pre-restore dump itself is a file on the server.
CREATE TABLE db_restores (
    id TEXT PRIMARY KEY,
    database_id TEXT NOT NULL REFERENCES databases(id) ON DELETE CASCADE,
    file_name TEXT NOT NULL,
    file_size INTEGER NOT NULL,
    options TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed', 'cancelled')),
    output TEXT NOT NULL DEFAULT '',
    pre_dump_bytes INTEGER NOT NULL DEFAULT 0,
    started_at TEXT NOT NULL,
    finished_at TEXT
);
CREATE INDEX db_restores_database ON db_restores(database_id, started_at);

-- JOB-1: a command run in the app's live container on a schedule (systemd calendar) or 'manual'.
CREATE TABLE jobs (
    id TEXT PRIMARY KEY,
    app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    command TEXT NOT NULL,
    schedule TEXT NOT NULL,
    time_limit_sec INTEGER NOT NULL DEFAULT 600 CHECK (time_limit_sec BETWEEN 1 AND 86400),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (app_id, name)
);

-- JOB-4: the last runs of a job.
CREATE TABLE job_runs (
    id TEXT PRIMARY KEY,
    job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    trigger TEXT NOT NULL CHECK (trigger IN ('schedule', 'manual')),
    status TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed', 'timed_out', 'skipped')),
    started_at TEXT NOT NULL,
    finished_at TEXT,
    exit_code INTEGER,
    output TEXT NOT NULL DEFAULT ''
);
CREATE INDEX job_runs_job ON job_runs(job_id, started_at);
