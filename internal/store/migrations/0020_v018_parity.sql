-- Migration 0020_v018_parity.sql (append-only: ADD COLUMN, no table rebuilds)

-- PRJ-3: one of store.ProjectColors; '' = the colour the name rule gives, until the user picks one.
ALTER TABLE projects ADD COLUMN color TEXT NOT NULL DEFAULT '';

-- What a part does, in the owner's words ("Search engine"); '' = the panel says it by kind.
ALTER TABLE apps ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE volumes ADD COLUMN description TEXT NOT NULL DEFAULT '';

-- RUN-4: a stopped app has no unit on disk, so neither a reboot nor the reconciler starts it.
ALTER TABLE apps ADD COLUMN desired_state TEXT NOT NULL DEFAULT 'running' CHECK (desired_state IN ('running', 'stopped'));

-- APP-17: units, containers, route files, env files and images are named after unit_name, which never
-- changes; apps.name is the shown name and the network alias.
ALTER TABLE apps ADD COLUMN unit_name TEXT NOT NULL DEFAULT '';
UPDATE apps SET unit_name = name;

-- The wait between two tries of the test before going live, and how long one try may take; 0 = built in.
ALTER TABLE apps ADD COLUMN health_interval_sec INTEGER NOT NULL DEFAULT 0;
ALTER TABLE apps ADD COLUMN health_try_timeout_sec INTEGER NOT NULL DEFAULT 0;

-- When each step of a release started and ended, as JSON (deploy.Step); '' = from before 0020.
ALTER TABLE deployments ADD COLUMN steps TEXT NOT NULL DEFAULT '';
-- The GitHub login that pushed, or the panel user; '' = not known.
ALTER TABLE deployments ADD COLUMN triggered_by TEXT NOT NULL DEFAULT '';

-- When a repository last got a push, from GitHub; '' = not known yet.
ALTER TABLE github_repositories ADD COLUMN pushed_at TEXT NOT NULL DEFAULT '';
