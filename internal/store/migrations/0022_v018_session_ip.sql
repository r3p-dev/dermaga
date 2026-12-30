-- Migration 0022_v018_session_ip.sql
-- The address a session was last used from, shown only in Signed-in devices; '' for sessions from before.
ALTER TABLE sessions ADD COLUMN ip TEXT NOT NULL DEFAULT '';
