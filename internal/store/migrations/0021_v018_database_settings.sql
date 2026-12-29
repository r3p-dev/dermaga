-- Migration 0021_v018_database_settings.sql
-- Settings of a database that PostgreSQL gets on its command line, and its door for the owner:
--   cache_memory:    shared_buffers, like memory_limit; '' = PostgreSQL's own default
--   max_connections: 0 = PostgreSQL's own default
--   local_port:      port on 127.0.0.1 of the server, reached through SSH only; 0 = closed
ALTER TABLE databases ADD COLUMN cache_memory TEXT NOT NULL DEFAULT '';
ALTER TABLE databases ADD COLUMN max_connections INTEGER NOT NULL DEFAULT 0;
ALTER TABLE databases ADD COLUMN local_port INTEGER NOT NULL DEFAULT 0;
