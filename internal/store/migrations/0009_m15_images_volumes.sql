-- Migration 0009_m15_images_volumes.sql (IMG-1..IMG-5, VOL-1..VOL-7)

ALTER TABLE apps ADD COLUMN source_type TEXT NOT NULL DEFAULT 'github';
ALTER TABLE apps ADD COLUMN image_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE apps ADD COLUMN image_digest TEXT NOT NULL DEFAULT '';

CREATE TRIGGER IF NOT EXISTS apps_valid_source_type_insert
BEFORE INSERT ON apps
FOR EACH ROW
WHEN NEW.source_type NOT IN ('github', 'image')
BEGIN
    SELECT RAISE(ABORT, 'apps.source_type must be github or image');
END;

CREATE TRIGGER IF NOT EXISTS apps_valid_source_type_update
BEFORE UPDATE OF source_type ON apps
FOR EACH ROW
WHEN NEW.source_type NOT IN ('github', 'image')
BEGIN
    SELECT RAISE(ABORT, 'apps.source_type must be github or image');
END;

CREATE TABLE IF NOT EXISTS volumes (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
);

CREATE TABLE IF NOT EXISTS app_volumes (
    id TEXT PRIMARY KEY,
    app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    volume_id TEXT NOT NULL UNIQUE REFERENCES volumes(id) ON DELETE RESTRICT,
    mount_path TEXT NOT NULL,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    UNIQUE(app_id, mount_path)
);
