-- name: CreateNode :exec
INSERT INTO nodes (
  id,
  name,
  public_host,
  hosts_json,
  status
) VALUES (
  sqlc.arg(id),
  sqlc.arg(name),
  sqlc.arg(public_host),
  sqlc.arg(hosts_json),
  'active'
);

-- name: ListNodes :many
SELECT
  id,
  name,
  public_host,
  hosts_json,
  status,
  sing_box_version,
  last_seen_at,
  deleted_at,
  created_at,
  updated_at
FROM nodes
WHERE deleted_at IS NULL
ORDER BY name;

-- name: GetNodeByName :one
SELECT
  id,
  name,
  public_host,
  hosts_json,
  status,
  sing_box_version,
  last_seen_at,
  deleted_at,
  created_at,
  updated_at
FROM nodes
WHERE deleted_at IS NULL
  AND (name = sqlc.arg(name)
   OR id = (
     SELECT node_id
     FROM node_name_aliases
     WHERE alias = sqlc.arg(name)
   ));

-- name: GetNodeByNameIncludingDeleted :one
SELECT *
FROM nodes
WHERE (name = sqlc.arg(name)
   OR id = (
     SELECT node_id
     FROM node_name_aliases
     WHERE alias = sqlc.arg(name)
   ))
ORDER BY deleted_at IS NULL DESC, created_at DESC LIMIT 1;

-- name: GetNodeIDByNameOrAlias :one
SELECT id
FROM nodes
WHERE (id = sqlc.arg(name) OR name = sqlc.arg(name)
   OR id = (
     SELECT node_id
     FROM node_name_aliases
     WHERE alias = sqlc.arg(name)
   )) AND deleted_at IS NULL;

-- name: CreateNodeNameAlias :exec
INSERT INTO node_name_aliases (alias, node_id)
VALUES (sqlc.arg(alias), sqlc.arg(node_id));

-- name: DeleteNodeNameAlias :exec
DELETE FROM node_name_aliases
WHERE alias = sqlc.arg(alias) AND node_id = sqlc.arg(node_id);

-- name: RenameNodeByID :execrows
UPDATE nodes
SET
  name = sqlc.arg(name),
  updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = sqlc.arg(id);

-- name: SetNodeStatus :execrows
UPDATE nodes
SET
  status = sqlc.arg(status),
  updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = sqlc.arg(name)
  AND deleted_at IS NULL;

-- name: PromotePendingNodeToActive :execrows
UPDATE nodes
SET
  status = 'active',
  updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE name = sqlc.arg(name)
  AND deleted_at IS NULL
  AND status = 'pending';

-- name: UpdateNode :execrows
UPDATE nodes
SET
  public_host = sqlc.arg(public_host),
  hosts_json = sqlc.arg(hosts_json),
  status = sqlc.arg(status),
  updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = sqlc.arg(id)
  AND deleted_at IS NULL;

-- name: SoftDeleteNode :execrows
UPDATE nodes
SET
  status = 'disabled',
  deleted_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'),
  updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = sqlc.arg(name)
  AND deleted_at IS NULL;

-- name: RestoreNode :execrows
UPDATE nodes
SET
  deleted_at = NULL,
  updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE name = sqlc.arg(name)
  AND deleted_at IS NOT NULL;

-- name: DeleteNodeAliases :exec
DELETE FROM node_name_aliases WHERE node_id = sqlc.arg(node_id);

-- name: GetNodeByIDIncludingDeleted :one
SELECT * FROM nodes WHERE id = sqlc.arg(id);

-- name: UpsertNodeLocation :exec
INSERT INTO node_locations (node_id, country_code, updated_at)
VALUES (sqlc.arg(node_id), sqlc.arg(country_code), strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
ON CONFLICT(node_id) DO UPDATE SET
  country_code = excluded.country_code,
  updated_at = excluded.updated_at;

-- name: DeleteNodeLocation :exec
DELETE FROM node_locations WHERE node_id = sqlc.arg(node_id);

-- name: ListNodeLocations :many
SELECT node_id, country_code FROM node_locations;

-- name: UpsertNodeTrafficQuota :exec
INSERT INTO node_traffic_quotas (
  node_id,
  quota_bytes,
  reset_at,
  billing_mode,
  traffic_source,
  calibration_offset_bytes,
  calibration_cycle_start,
  updated_at
) VALUES (
  sqlc.arg(node_id),
  sqlc.arg(quota_bytes),
  sqlc.arg(reset_at),
  sqlc.arg(billing_mode),
  sqlc.arg(traffic_source),
  sqlc.arg(calibration_offset_bytes),
  sqlc.arg(calibration_cycle_start),
  strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
)
ON CONFLICT(node_id) DO UPDATE SET
  quota_bytes = excluded.quota_bytes,
  reset_at = excluded.reset_at,
  billing_mode = excluded.billing_mode,
  traffic_source = excluded.traffic_source,
  calibration_offset_bytes = excluded.calibration_offset_bytes,
  calibration_cycle_start = excluded.calibration_cycle_start,
  updated_at = excluded.updated_at;

-- name: DeleteNodeTrafficQuota :exec
DELETE FROM node_traffic_quotas WHERE node_id = sqlc.arg(node_id);

-- name: ListNodeTrafficQuotas :many
SELECT
  node_id,
  quota_bytes,
  reset_at,
  billing_mode,
  traffic_source,
  calibration_offset_bytes,
  calibration_cycle_start,
  updated_at
FROM node_traffic_quotas;

-- name: UpsertNodeHostSpecs :exec
INSERT INTO node_host_specs (
  node_id,
  cpu_model,
  cpu_cores,
  mem_total_bytes,
  swap_total_bytes,
  disk_total_bytes,
  platform,
  kernel_version,
  arch,
  virtualization,
  tcp_congestion,
  updated_at
) VALUES (
  sqlc.arg(node_id),
  sqlc.arg(cpu_model),
  sqlc.arg(cpu_cores),
  sqlc.arg(mem_total_bytes),
  sqlc.arg(swap_total_bytes),
  sqlc.arg(disk_total_bytes),
  sqlc.arg(platform),
  sqlc.arg(kernel_version),
  sqlc.arg(arch),
  sqlc.arg(virtualization),
  sqlc.arg(tcp_congestion),
  strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
)
ON CONFLICT(node_id) DO UPDATE SET
  cpu_model = excluded.cpu_model,
  cpu_cores = excluded.cpu_cores,
  mem_total_bytes = excluded.mem_total_bytes,
  swap_total_bytes = excluded.swap_total_bytes,
  disk_total_bytes = excluded.disk_total_bytes,
  platform = excluded.platform,
  kernel_version = excluded.kernel_version,
  arch = excluded.arch,
  virtualization = excluded.virtualization,
  tcp_congestion = excluded.tcp_congestion,
  updated_at = excluded.updated_at;

-- name: ListNodeHostSpecs :many
SELECT
  node_id,
  cpu_model,
  cpu_cores,
  mem_total_bytes,
  swap_total_bytes,
  disk_total_bytes,
  platform,
  kernel_version,
  arch,
  virtualization,
  tcp_congestion,
  updated_at
FROM node_host_specs;

-- name: UpsertNodeNATProfile :exec
INSERT INTO node_nat_profiles (
  node_id,
  profile_json,
  probed_at,
  updated_at
) VALUES (
  sqlc.arg(node_id),
  sqlc.arg(profile_json),
  sqlc.arg(probed_at),
  strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
)
ON CONFLICT(node_id) DO UPDATE SET
  profile_json = excluded.profile_json,
  probed_at = excluded.probed_at,
  updated_at = excluded.updated_at;

-- name: ListNodeNATProfiles :many
SELECT
  node_id,
  profile_json,
  probed_at,
  updated_at
FROM node_nat_profiles;

-- name: GetNodeTrafficProvider :one
SELECT
  node_id,
  provider,
  config_json,
  last_synced_at,
  last_error,
  provider_quota_bytes,
  provider_used_bytes,
  provider_reset_at,
  provider_meta_json,
  updated_at
FROM node_traffic_providers
WHERE node_id = sqlc.arg(node_id);

-- name: ListNodeTrafficProviders :many
SELECT
  p.node_id,
  p.provider,
  p.config_json,
  p.last_synced_at,
  p.last_error,
  p.provider_quota_bytes,
  p.provider_used_bytes,
  p.provider_reset_at,
  p.provider_meta_json,
  p.updated_at
FROM node_traffic_providers p
JOIN nodes n ON n.id = p.node_id
WHERE n.deleted_at IS NULL;

-- name: UpsertNodeTrafficProvider :exec
INSERT INTO node_traffic_providers (
  node_id,
  provider,
  config_json,
  last_synced_at,
  last_error,
  provider_quota_bytes,
  provider_used_bytes,
  provider_reset_at,
  provider_meta_json,
  updated_at
) VALUES (
  sqlc.arg(node_id),
  sqlc.arg(provider),
  sqlc.arg(config_json),
  sqlc.arg(last_synced_at),
  sqlc.arg(last_error),
  sqlc.arg(provider_quota_bytes),
  sqlc.arg(provider_used_bytes),
  sqlc.arg(provider_reset_at),
  sqlc.arg(provider_meta_json),
  strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
)
ON CONFLICT(node_id) DO UPDATE SET
  provider = excluded.provider,
  config_json = excluded.config_json,
  last_synced_at = excluded.last_synced_at,
  last_error = excluded.last_error,
  provider_quota_bytes = excluded.provider_quota_bytes,
  provider_used_bytes = excluded.provider_used_bytes,
  provider_reset_at = excluded.provider_reset_at,
  provider_meta_json = excluded.provider_meta_json,
  updated_at = excluded.updated_at;

-- name: UpdateNodeTrafficProviderSync :exec
UPDATE node_traffic_providers
SET
  last_synced_at = sqlc.arg(last_synced_at),
  last_error = '',
  provider_quota_bytes = sqlc.arg(provider_quota_bytes),
  provider_used_bytes = sqlc.arg(provider_used_bytes),
  provider_reset_at = sqlc.arg(provider_reset_at),
  provider_meta_json = sqlc.arg(provider_meta_json),
  updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE node_id = sqlc.arg(node_id);

-- name: UpdateNodeTrafficProviderError :exec
UPDATE node_traffic_providers
SET
  last_error = sqlc.arg(last_error),
  updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE node_id = sqlc.arg(node_id);

-- name: DeleteNodeTrafficProvider :exec
DELETE FROM node_traffic_providers
WHERE node_id = sqlc.arg(node_id);
