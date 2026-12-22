-- Migration 0011_m17_umimaclean.sql (NET-2, VOL-8, APP-13). apps.command (APP-12) exists since 0001.

ALTER TABLE apps ADD COLUMN internal_only INTEGER NOT NULL DEFAULT 0 CHECK (internal_only IN (0, 1));

ALTER TABLE app_volumes ADD COLUMN read_only INTEGER NOT NULL DEFAULT 0 CHECK (read_only IN (0, 1));

-- APP-13: a variable whose value is a reference to another service; resolved into the env version at deploy.
CREATE TABLE env_references (
    app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    var_name TEXT NOT NULL,
    target_kind TEXT NOT NULL,
    target_id TEXT NOT NULL,
    field TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (app_id, var_name)
);
CREATE INDEX env_references_target ON env_references(target_kind, target_id);

-- Triggers instead of CHECKs, like databases.engine: a later migration widens them without a table rebuild.
CREATE TRIGGER env_references_valid_insert
BEFORE INSERT ON env_references
FOR EACH ROW
WHEN NOT ((NEW.target_kind = 'database' AND NEW.field IN ('host', 'port', 'user', 'password', 'database', 'url'))
       OR (NEW.target_kind = 'app' AND NEW.field IN ('address', 'host', 'port')))
BEGIN
    SELECT RAISE(ABORT, 'env_references target_kind/field is not supported');
END;

CREATE TRIGGER env_references_valid_update
BEFORE UPDATE ON env_references
FOR EACH ROW
WHEN NOT ((NEW.target_kind = 'database' AND NEW.field IN ('host', 'port', 'user', 'password', 'database', 'url'))
       OR (NEW.target_kind = 'app' AND NEW.field IN ('address', 'host', 'port')))
BEGIN
    SELECT RAISE(ABORT, 'env_references target_kind/field is not supported');
END;
