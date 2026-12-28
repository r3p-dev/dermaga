-- Migration 0016_v018_project_env.sql
-- Project shared environment variables (PRJ-7..PRJ-9).
-- Append-only: new table and nullable ADD COLUMN only, no table rebuilds.

CREATE TABLE project_env_versions (
    id TEXT PRIMARY KEY,                       -- e.g. "penv_<hex>"
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    version INTEGER NOT NULL,                  -- 1, 2, 3 ... per project; rows are immutable
    env_encrypted TEXT NOT NULL,               -- AES-256-GCM bound to "project_env_encrypted"
    build_env_encrypted TEXT NOT NULL DEFAULT '', -- AES-256-GCM bound to "project_build_env_encrypted"
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    UNIQUE(project_id, version)
);

ALTER TABLE projects ADD COLUMN env_version_id TEXT REFERENCES project_env_versions(id) ON DELETE SET NULL;

-- Records which project env version a deployment used (build values are read from this row at build
-- start; runtime values are already flattened into deployments.env_version_id).
ALTER TABLE deployments ADD COLUMN project_env_version_id TEXT REFERENCES project_env_versions(id) ON DELETE SET NULL;
