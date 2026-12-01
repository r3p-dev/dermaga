-- Migration 0007_m8_routing.sql
-- An app's response headers and middleware (APP-3, APP-4, DEC-42, DEC-43) as one JSON object
-- (store.AppRouting). '{}' means the defaults: server header defaults, compression on, the server
-- rate limit; existing apps get them on upgrade (owner decision, M8 plan).

ALTER TABLE apps ADD COLUMN routing TEXT NOT NULL DEFAULT '{}';
