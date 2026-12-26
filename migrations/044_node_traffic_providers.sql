-- +goose Up
CREATE TABLE IF NOT EXISTS node_traffic_providers (
  node_id TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
  provider TEXT NOT NULL,
  config_json TEXT NOT NULL DEFAULT '{}',
  last_synced_at TEXT NOT NULL DEFAULT '',
  last_error TEXT NOT NULL DEFAULT '',
  provider_quota_bytes INTEGER NOT NULL DEFAULT 0 CHECK (provider_quota_bytes >= 0),
  provider_used_bytes INTEGER NOT NULL DEFAULT 0 CHECK (provider_used_bytes >= 0),
  provider_reset_at TEXT NOT NULL DEFAULT '',
  provider_meta_json TEXT NOT NULL DEFAULT '{}',
  updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE IF EXISTS node_traffic_providers;
