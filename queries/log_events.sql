-- name: GetProxyUserIDByNodeAuthName :one
SELECT c.proxy_user_id
FROM proxy_accesses c
JOIN proxies p ON p.id = c.proxy_id
JOIN nodes n ON n.id = p.node_id
WHERE (n.id = sqlc.arg(node_name) OR (n.name = sqlc.arg(node_name) AND n.deleted_at IS NULL))
  AND c.auth_name = sqlc.arg(auth_name);
