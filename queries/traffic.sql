-- name: CreateTrafficReport :exec
INSERT INTO traffic_reports (
  id,
  node_id,
  sequence,
  agent_boot_id,
  reported_at
) VALUES (
  sqlc.arg(id),
  sqlc.arg(node_id),
  sqlc.arg(sequence),
  sqlc.arg(agent_boot_id),
  sqlc.arg(reported_at)
);

-- name: GetTrafficReportBySequence :one
SELECT
  id,
  node_id,
  sequence,
  agent_boot_id,
  reported_at,
  created_at
FROM traffic_reports
WHERE node_id = sqlc.arg(node_id)
  AND agent_boot_id = sqlc.arg(agent_boot_id)
  AND sequence = sqlc.arg(sequence);

-- name: CreateTrafficUsageDelta :exec
INSERT INTO traffic_usage_deltas (
  id,
  report_id,
  node_id,
  proxy_user_id,
  proxy_id,
  auth_name,
  direction,
  raw_bytes_delta,
  effective_multiplier,
  billable_bytes_delta,
  counter_value,
  counter_epoch,
  observed_at
) VALUES (
  sqlc.arg(id),
  sqlc.arg(report_id),
  sqlc.arg(node_id),
  sqlc.arg(proxy_user_id),
  sqlc.narg(proxy_id),
  sqlc.arg(auth_name),
  sqlc.arg(direction),
  sqlc.arg(raw_bytes_delta),
  sqlc.arg(effective_multiplier),
  sqlc.arg(billable_bytes_delta),
  sqlc.arg(counter_value),
  sqlc.arg(counter_epoch),
  sqlc.arg(observed_at)
);

-- name: UpsertTrafficUsageTotal :exec
INSERT INTO traffic_usage_totals (
  proxy_user_id,
  direction,
  raw_bytes,
  billable_bytes
) VALUES (
  sqlc.arg(proxy_user_id),
  sqlc.arg(direction),
  sqlc.arg(raw_bytes_delta),
  sqlc.arg(billable_bytes_delta)
)
ON CONFLICT(proxy_user_id, direction) DO UPDATE SET
  raw_bytes = traffic_usage_totals.raw_bytes + excluded.raw_bytes,
  billable_bytes = traffic_usage_totals.billable_bytes + excluded.billable_bytes,
  updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now');

-- name: GetTrafficCredentialByNodeAuthName :one
SELECT
  c.proxy_user_id,
  c.proxy_id,
  COALESCE(c.traffic_multiplier, b.traffic_multiplier, p.traffic_multiplier, 1.0) AS effective_multiplier
FROM proxy_accesses c
JOIN proxies p ON p.id = c.proxy_id
JOIN nodes n ON n.id = p.node_id
JOIN user_node_bindings b ON b.proxy_user_id = c.proxy_user_id AND b.node_id = n.id
WHERE (n.id = sqlc.arg(node_name) OR (n.name = sqlc.arg(node_name) AND n.deleted_at IS NULL))
  AND c.auth_name = sqlc.arg(auth_name);

-- name: SumTrafficByUser :many
SELECT
  u.name AS user_name,
  d.direction,
  d.raw_bytes,
  d.billable_bytes
FROM traffic_usage_totals d
JOIN proxy_users u ON u.id = d.proxy_user_id
WHERE (u.id = sqlc.arg(user_name) OR (u.name = sqlc.arg(user_name) AND u.deleted_at IS NULL))
  AND u.deleted_at IS NULL
ORDER BY d.direction;

-- name: UpsertNodeNetworkTrafficMinute :exec
INSERT INTO node_network_traffic_minutely (
  node_id,
  bucket_minute,
  rx_bytes,
  tx_bytes
) VALUES (
  sqlc.arg(node_id),
  sqlc.arg(bucket_minute),
  sqlc.arg(rx_bytes),
  sqlc.arg(tx_bytes)
)
ON CONFLICT(node_id, bucket_minute) DO UPDATE SET
  rx_bytes = node_network_traffic_minutely.rx_bytes + excluded.rx_bytes,
  tx_bytes = node_network_traffic_minutely.tx_bytes + excluded.tx_bytes;

-- name: DeleteNodeNetworkTrafficMinutesBefore :exec
DELETE FROM node_network_traffic_minutely
WHERE bucket_minute < sqlc.arg(before);

-- name: SumTrafficByAllUsers :many
SELECT
  u.name AS user_name,
  d.direction,
  d.raw_bytes,
  d.billable_bytes
FROM traffic_usage_totals d
JOIN proxy_users u ON u.id = d.proxy_user_id
WHERE u.deleted_at IS NULL
ORDER BY u.name, d.direction;

-- name: DeleteTrafficUsageDeltasBefore :exec
DELETE FROM traffic_usage_deltas
WHERE id IN (
  SELECT d.id
  FROM traffic_usage_deltas d
  WHERE d.observed_at < sqlc.arg(cutoff)
  LIMIT 2000
);
