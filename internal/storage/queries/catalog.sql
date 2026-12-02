-- name: GetCatalog :one
SELECT body FROM catalog WHERE id = 1;

-- name: SaveCatalog :exec
INSERT INTO catalog (id, body, updated_at) VALUES (1, sqlc.arg(body), sqlc.arg(now))
ON CONFLICT (id) DO UPDATE SET body = excluded.body, updated_at = excluded.updated_at;
