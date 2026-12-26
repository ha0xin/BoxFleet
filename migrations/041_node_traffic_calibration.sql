-- +goose Up
ALTER TABLE node_traffic_quotas
  ADD COLUMN calibration_offset_bytes INTEGER NOT NULL DEFAULT 0;

ALTER TABLE node_traffic_quotas
  ADD COLUMN calibration_cycle_start TEXT NOT NULL DEFAULT '';

-- +goose Down
-- SQLite keeps added columns on down migration when table rebuild is avoided.
SELECT 1;
