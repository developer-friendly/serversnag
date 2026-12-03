-- The catalogue the previous release saved (Hetzner's own lists). Read once,
-- on the first start after the upgrade; never written again.
-- name: GetCatalog :one
SELECT body FROM catalog WHERE id = 1;

-- name: GetProviderCatalog :one
SELECT body FROM provider_catalog WHERE provider = sqlc.arg(provider);

-- name: SaveProviderCatalog :exec
INSERT INTO provider_catalog (provider, body, updated_at) VALUES (sqlc.arg(provider), sqlc.arg(body), sqlc.arg(now))
ON CONFLICT (provider) DO UPDATE SET body = excluded.body, updated_at = excluded.updated_at;
