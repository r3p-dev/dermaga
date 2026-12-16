-- Migration 0008_m14_projects.sql (PRJ-1, PRJ-3, PRJ-4, PRJ-5)

CREATE TABLE IF NOT EXISTS projects (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE IF NOT EXISTS environments (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE RESTRICT,
    name TEXT NOT NULL DEFAULT 'production',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    UNIQUE(project_id, name)
);

INSERT OR IGNORE INTO projects (id, name, description)
VALUES ('prj_default', 'Default', '');

INSERT OR IGNORE INTO environments (id, project_id, name)
VALUES ('env_default', 'prj_default', 'production');

ALTER TABLE apps ADD COLUMN environment_id TEXT REFERENCES environments(id) ON DELETE RESTRICT;

UPDATE apps
SET environment_id = 'env_default'
WHERE environment_id IS NULL OR environment_id = '';

CREATE TRIGGER IF NOT EXISTS apps_require_environment_insert
BEFORE INSERT ON apps
FOR EACH ROW
WHEN NEW.environment_id IS NULL OR NEW.environment_id = ''
BEGIN
    SELECT RAISE(ABORT, 'apps.environment_id must not be null');
END;

CREATE TRIGGER IF NOT EXISTS apps_require_environment_update
BEFORE UPDATE OF environment_id ON apps
FOR EACH ROW
WHEN NEW.environment_id IS NULL OR NEW.environment_id = ''
BEGIN
    SELECT RAISE(ABORT, 'apps.environment_id must not be null');
END;
