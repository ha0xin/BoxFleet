-- +goose Up
CREATE TABLE IF NOT EXISTS node_traffic_quotas (
  node_id TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
  quota_bytes INTEGER NOT NULL DEFAULT 0 CHECK (quota_bytes >= 0),
  reset_at TEXT NOT NULL DEFAULT '',
  billing_mode TEXT NOT NULL DEFAULT 'bidirectional'
    CHECK (billing_mode IN ('bidirectional', 'outbound', 'inbound', 'max')),
  traffic_source TEXT NOT NULL DEFAULT 'auto'
    CHECK (traffic_source IN ('auto', 'nic', 'sing_box')),
  updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

CREATE TABLE IF NOT EXISTS node_network_traffic_minutely (
  node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  bucket_minute TEXT NOT NULL,
  rx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
  tx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
  PRIMARY KEY (node_id, bucket_minute)
);

CREATE INDEX IF NOT EXISTS idx_node_network_traffic_minutely_bucket
  ON node_network_traffic_minutely(bucket_minute);

-- +goose Down
DROP INDEX IF EXISTS idx_node_network_traffic_minutely_bucket;
DROP TABLE IF EXISTS node_network_traffic_minutely;
DROP TABLE IF EXISTS node_traffic_quotas;
