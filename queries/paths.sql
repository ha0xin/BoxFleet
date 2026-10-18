-- name: CreatePath :exec
INSERT INTO paths (
  id, name, display_name, endpoint_id, dialer_path_id,
  enabled, visibility, managed, sort_order
) VALUES (
  sqlc.arg(id), sqlc.arg(name), sqlc.arg(display_name), sqlc.arg(endpoint_id),
  sqlc.narg(dialer_path_id), sqlc.arg(enabled), sqlc.arg(visibility), sqlc.arg(managed),
  sqlc.arg(sort_order)
);

-- name: GetPathByID :one
SELECT * FROM paths WHERE id = sqlc.arg(id);

-- name: ListPaths :many
SELECT * FROM paths ORDER BY sort_order, name, id;

-- name: ListPathsForAdmin :many
SELECT path.*
FROM paths AS path
JOIN endpoints AS endpoint ON endpoint.id = path.endpoint_id
JOIN proxy_details AS proxy ON proxy.id = endpoint.proxy_id
WHERE proxy.deleted_at IS NULL
  AND proxy.node_deleted_at IS NULL
ORDER BY path.sort_order, path.name, path.id;

-- name: ListPathsByEndpointID :many
SELECT * FROM paths
WHERE endpoint_id = sqlc.arg(endpoint_id)
ORDER BY sort_order, name, id;

-- name: CountPathsByEndpointID :one
SELECT COUNT(*) FROM paths WHERE endpoint_id = sqlc.arg(endpoint_id);

-- name: UpdatePath :execrows
UPDATE paths
SET name = sqlc.arg(name),
    display_name = sqlc.arg(display_name),
    endpoint_id = sqlc.arg(endpoint_id),
    dialer_path_id = sqlc.narg(dialer_path_id),
    enabled = sqlc.arg(enabled),
    visibility = sqlc.arg(visibility),
    managed = sqlc.arg(managed),
    sort_order = sqlc.arg(sort_order),
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = sqlc.arg(id);

-- name: SetPathEnabled :execrows
UPDATE paths
SET enabled = sqlc.arg(enabled),
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = sqlc.arg(id);

-- name: DeletePath :execrows
DELETE FROM paths WHERE id = sqlc.arg(id);

-- name: CreatePathAccess :exec
INSERT INTO path_accesses (id, path_id, proxy_user_id, enabled)
VALUES (sqlc.arg(id), sqlc.arg(path_id), sqlc.arg(proxy_user_id), sqlc.arg(enabled));

-- name: GetPathAccessByIDs :one
SELECT * FROM path_accesses
WHERE path_id = sqlc.arg(path_id) AND proxy_user_id = sqlc.arg(proxy_user_id);

-- name: RestorePathAccess :execrows
UPDATE path_accesses
SET enabled = 1,
    deleted_at = NULL,
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE path_id = sqlc.arg(path_id) AND proxy_user_id = sqlc.arg(proxy_user_id);

-- name: SoftDeletePathAccess :execrows
UPDATE path_accesses
SET enabled = 0,
    deleted_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'),
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE path_id = sqlc.arg(path_id)
  AND proxy_user_id = sqlc.arg(proxy_user_id)
  AND deleted_at IS NULL;

-- name: ListActivePathAccessesByUserID :many
SELECT a.*
FROM path_accesses AS a
JOIN paths AS path ON path.id = a.path_id
JOIN endpoints AS endpoint ON endpoint.id = path.endpoint_id
JOIN proxy_details AS proxy ON proxy.id = endpoint.proxy_id
WHERE a.proxy_user_id = sqlc.arg(proxy_user_id)
  AND a.enabled = 1
  AND a.deleted_at IS NULL
  AND path.enabled = 1
  AND endpoint.enabled = 1
  AND proxy.deleted_at IS NULL
  AND proxy.node_deleted_at IS NULL
ORDER BY a.created_at, a.id;

-- name: ListUserNamesWithActivePathAccess :many
SELECT u.name FROM proxy_users u
WHERE u.deleted_at IS NULL AND (
 EXISTS(SELECT 1 FROM direct_path_grants d WHERE d.proxy_user_id=u.id AND d.enabled=1)
 OR EXISTS(SELECT 1 FROM user_path_group_grants a JOIN path_groups g ON g.id=a.group_id
 WHERE a.proxy_user_id=u.id AND g.enabled=1 AND g.deleted_at IS NULL)
)
ORDER BY u.name;

-- name: ListUserNamesByPathID :many
SELECT u.name FROM proxy_users u
WHERE u.deleted_at IS NULL AND (
 EXISTS(SELECT 1 FROM direct_path_grants d WHERE d.proxy_user_id=u.id AND d.path_id=sqlc.arg(path_id) AND d.enabled=1)
 OR EXISTS(SELECT 1 FROM user_path_group_grants a JOIN path_groups g ON g.id=a.group_id
 JOIN path_group_members m ON m.group_id=g.id
 WHERE a.proxy_user_id=u.id AND m.path_id=sqlc.arg(path_id) AND g.enabled=1 AND g.deleted_at IS NULL)
)
ORDER BY u.name;
