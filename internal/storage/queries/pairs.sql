-- name: ListPairStates :many
SELECT server_type, location, available, changed_at, last_available_at, last_fell_at, last_seen_at FROM pair_state;

-- name: UpsertPairState :exec
INSERT INTO pair_state (server_type, location, available, changed_at, last_available_at, last_fell_at, last_seen_at)
VALUES (sqlc.arg(server_type), sqlc.arg(location), sqlc.arg(available), sqlc.arg(changed_at), sqlc.narg(last_available_at), sqlc.narg(last_fell_at), sqlc.arg(last_seen_at))
ON CONFLICT (server_type, location) DO UPDATE SET
  available = excluded.available,
  changed_at = excluded.changed_at,
  last_available_at = excluded.last_available_at,
  last_fell_at = excluded.last_fell_at,
  last_seen_at = excluded.last_seen_at;
