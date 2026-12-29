-- Migration 0023_v018_project_networks.sql (append-only: ADD COLUMN and indexes, no table rebuilds)

-- NET-3: the name people see and other parts of the project use; unique per project over apps and
-- databases together (the store checks across the two tables). apps.name and databases.name stay unique
-- on the whole server, as a table's UNIQUE cannot be dropped: databases.name is the unit name, like
-- apps.unit_name, and apps.name is no longer read.
ALTER TABLE apps ADD COLUMN shown_name TEXT NOT NULL DEFAULT '';
UPDATE apps SET shown_name = name;
CREATE UNIQUE INDEX idx_apps_shown_name ON apps(environment_id, shown_name);
ALTER TABLE databases ADD COLUMN shown_name TEXT NOT NULL DEFAULT '';
UPDATE databases SET shown_name = name;
CREATE UNIQUE INDEX idx_databases_shown_name ON databases(environment_id, shown_name);

-- NET-1: how far a project is on its way to a network of its own. 'shared': its parts are in the project's
-- network and in "web"; 'leaving': they are leaving "web" now; 'own': done, only public apps are in "web".
ALTER TABLE projects ADD COLUMN network TEXT NOT NULL DEFAULT 'shared' CHECK (network IN ('shared', 'leaving', 'own'));
-- Why a project is still 'shared', as JSON (store.NetworkNote); '' = nothing to say.
ALTER TABLE projects ADD COLUMN network_note TEXT NOT NULL DEFAULT '';

-- PRJ-5: moved to another project while it was stopped, so its next start needs a new version's variables.
ALTER TABLE apps ADD COLUMN moved INTEGER NOT NULL DEFAULT 0 CHECK (moved IN (0, 1));
