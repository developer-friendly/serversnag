-- name: ListPairStates :many
SELECT provider, server_type, location, available, changed_at, last_available_at, last_fell_at, last_seen_at, stock, lead_time, price_monthly FROM pair_state;

-- A pair keeps the provider it was first saved with.
-- name: UpsertPairState :exec
INSERT INTO pair_state (provider, server_type, location, available, changed_at, last_available_at, last_fell_at, last_seen_at, stock, lead_time, price_monthly)
VALUES (sqlc.arg(provider), sqlc.arg(server_type), sqlc.arg(location), sqlc.arg(available), sqlc.arg(changed_at), sqlc.narg(last_available_at), sqlc.narg(last_fell_at), sqlc.arg(last_seen_at), sqlc.arg(stock), sqlc.arg(lead_time), sqlc.arg(price_monthly))
ON CONFLICT (server_type, location) DO UPDATE SET
  available = excluded.available,
  changed_at = excluded.changed_at,
  last_available_at = excluded.last_available_at,
  last_fell_at = excluded.last_fell_at,
  last_seen_at = excluded.last_seen_at,
  stock = excluded.stock,
  lead_time = excluded.lead_time,
  price_monthly = excluded.price_monthly;

-- name: SetPairPriceIfEmpty :exec
UPDATE pair_state SET price_monthly = sqlc.arg(price_monthly)
WHERE provider = sqlc.arg(provider) AND server_type = sqlc.arg(server_type) AND location = sqlc.arg(location) AND price_monthly = '';
