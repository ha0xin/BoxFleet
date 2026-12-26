-- +goose Up
CREATE TABLE IF NOT EXISTS node_host_specs (
  node_id TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
  cpu_model TEXT NOT NULL DEFAULT '',
  cpu_cores INTEGER NOT NULL DEFAULT 0,
  mem_total_bytes INTEGER NOT NULL DEFAULT 0,
  swap_total_bytes INTEGER NOT NULL DEFAULT 0,
  disk_total_bytes INTEGER NOT NULL DEFAULT 0,
  platform TEXT NOT NULL DEFAULT '',
  kernel_version TEXT NOT NULL DEFAULT '',
  arch TEXT NOT NULL DEFAULT '',
  virtualization TEXT NOT NULL DEFAULT '',
  tcp_congestion TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE IF EXISTS node_host_specs;
