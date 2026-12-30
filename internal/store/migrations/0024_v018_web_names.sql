-- Migration 0024_v018_web_names.sql (append-only: ADD COLUMN only)

-- NET-3: 1 for a part from before v0.18, which other projects may still ask for in "web" by its unit name.
-- A part made since then has no name there: Podman's name server mixes the answers of all networks of a
-- container, so a name in "web" would also answer an app whose own project has a part with that name.
ALTER TABLE apps ADD COLUMN web_name INTEGER NOT NULL DEFAULT 0 CHECK (web_name IN (0, 1));
UPDATE apps SET web_name = 1;
ALTER TABLE databases ADD COLUMN web_name INTEGER NOT NULL DEFAULT 0 CHECK (web_name IN (0, 1));
UPDATE databases SET web_name = 1;
