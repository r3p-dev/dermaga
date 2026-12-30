-- Migration 0019_v018_notification_last_sent.sql
-- Tracks when an open problem notification was last sent to external channels so 24 h repeats
-- re-send without inserting a second open row.
ALTER TABLE notifications ADD COLUMN last_sent_at TEXT;
