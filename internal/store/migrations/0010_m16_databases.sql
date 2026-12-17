-- Migration 0010_m16_databases.sql (DB-1..DB-9, DEC-56)

CREATE TABLE databases (
    id TEXT PRIMARY KEY,
    environment_id TEXT NOT NULL REFERENCES environments(id) ON DELETE RESTRICT,
    name TEXT NOT NULL UNIQUE,
    engine TEXT NOT NULL,
    version TEXT NOT NULL,
    major_version INTEGER NOT NULL,
    image_ref TEXT NOT NULL,
    image_digest TEXT NOT NULL,
    is_custom_image INTEGER NOT NULL DEFAULT 0 CHECK (is_custom_image IN (0, 1)),
    volume_id TEXT NOT NULL UNIQUE REFERENCES volumes(id) ON DELETE RESTRICT,
    mount_path TEXT NOT NULL,
    desired_state TEXT NOT NULL CHECK (desired_state IN ('running', 'stopped')),
    credentials_encrypted TEXT NOT NULL CHECK (credentials_encrypted != ''),
    env_encrypted TEXT NOT NULL DEFAULT '',
    memory_limit TEXT NOT NULL DEFAULT '512m',
    cpu_limit TEXT NOT NULL DEFAULT '1.0',
    pids_limit INTEGER NOT NULL DEFAULT 256,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    UNIQUE (id, engine)
);

-- A trigger instead of a CHECK: a later migration adds an engine by replacing it, without a table rebuild.
CREATE TRIGGER databases_valid_engine_insert
BEFORE INSERT ON databases
FOR EACH ROW
WHEN NEW.engine NOT IN ('postgres')
BEGIN
    SELECT RAISE(ABORT, 'databases.engine is not supported');
END;

CREATE TRIGGER databases_engine_immutable
BEFORE UPDATE OF engine ON databases
FOR EACH ROW
WHEN NEW.engine IS NOT OLD.engine
BEGIN
    SELECT RAISE(ABORT, 'databases.engine cannot change');
END;

-- The link repeats the engine (kept true by the composite key), so UNIQUE gives one database per engine and app (DB-6).
CREATE TABLE app_database_links (
    app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    database_id TEXT NOT NULL,
    engine TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (app_id, database_id),
    UNIQUE (app_id, engine),
    FOREIGN KEY (database_id, engine) REFERENCES databases(id, engine) ON DELETE RESTRICT
);
