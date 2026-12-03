-- name: InsertWatch :exec
INSERT OR IGNORE INTO watches (destination_id, provider, server_type, location)
VALUES (sqlc.arg(destination_id), sqlc.arg(provider), sqlc.arg(server_type), sqlc.arg(location));

-- name: DeleteWatches :exec
DELETE FROM watches WHERE destination_id = sqlc.arg(destination_id);

-- name: ListWatches :many
SELECT provider, server_type, location FROM watches WHERE destination_id = sqlc.arg(destination_id) ORDER BY server_type, location;

-- name: CountWatches :one
SELECT COUNT(*) FROM watches WHERE destination_id = sqlc.arg(destination_id);

-- name: CopyWatches :exec
INSERT OR IGNORE INTO watches (destination_id, provider, server_type, location)
SELECT sqlc.arg(to_id), src.provider, src.server_type, src.location FROM watches AS src WHERE src.destination_id = sqlc.arg(from_id);

-- name: MatchDestinations :many
SELECT DISTINCT d.id, d.channel, d.target, d.secret
FROM destinations d
JOIN watches w ON w.destination_id = d.id
WHERE d.status = 'active' AND w.provider = sqlc.arg(provider) AND w.server_type = sqlc.arg(server_type) AND w.location IN (sqlc.arg(location), '*');
