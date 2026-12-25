-- Append-only migration 0014 (v0.17.0): optional per-app release command and stored failed-start / release-command logs.
ALTER TABLE apps ADD COLUMN release_command TEXT;
ALTER TABLE deployments ADD COLUMN startup_logs TEXT NOT NULL DEFAULT '';
