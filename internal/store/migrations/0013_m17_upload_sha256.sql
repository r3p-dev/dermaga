-- Append-only migration 0013: store server-computed SHA-256 of the whole uploaded file on completion (VOL-9, DB-10).
ALTER TABLE uploads ADD COLUMN sha256 TEXT NOT NULL DEFAULT '';
