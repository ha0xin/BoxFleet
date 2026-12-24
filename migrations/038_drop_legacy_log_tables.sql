-- +goose Up
DROP TRIGGER IF EXISTS log_events_search_after_insert;
DROP TRIGGER IF EXISTS log_events_search_after_update;
DROP TRIGGER IF EXISTS log_events_search_after_delete;
DROP TRIGGER IF EXISTS log_events_search_after_node_rename;
DROP TRIGGER IF EXISTS log_events_search_after_user_rename;
DROP TRIGGER IF EXISTS network_source_disabled;
DROP TRIGGER IF EXISTS network_source_deleted;

DROP TABLE IF EXISTS log_events_search;
DROP TABLE IF EXISTS log_event_search_documents;
DROP TABLE IF EXISTS log_events;
DROP TABLE IF EXISTS raw_log_entries;
DROP TABLE IF EXISTS system_logs;
DROP TABLE IF EXISTS network_event_source_intervals;

-- +goose Down
-- Legacy journal log tables are retired in stream-only mode.
