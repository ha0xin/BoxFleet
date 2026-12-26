-- +goose Up
CREATE TABLE IF NOT EXISTS node_nat_profiles (
  node_id TEXT PRIMARY KEY REFERENCES nodes(id) ON DELETE CASCADE,
  profile_json TEXT NOT NULL DEFAULT '{}',
  probed_at TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);

-- +goose Down
DROP TABLE IF EXISTS node_nat_profiles;
