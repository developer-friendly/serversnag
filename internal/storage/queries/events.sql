-- name: InsertAvailabilityEvent :exec
INSERT INTO availability_events (id, provider, server_type, location, available, observed_at, alert)
VALUES (sqlc.arg(id), sqlc.arg(provider), sqlc.arg(server_type), sqlc.arg(location), sqlc.arg(available), sqlc.arg(observed_at), sqlc.arg(alert));

-- name: MarkEventDispatched :exec
UPDATE availability_events SET dispatched_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: ListUndispatchedAlertEvents :many
SELECT id, provider, server_type, location, available, observed_at
FROM availability_events
WHERE alert = 1 AND dispatched_at IS NULL AND observed_at >= sqlc.arg(since)
ORDER BY observed_at;

-- name: ListTypeEventsSince :many
SELECT location, available, observed_at
FROM availability_events
WHERE provider = sqlc.arg(provider) AND server_type = sqlc.arg(server_type) AND observed_at >= sqlc.arg(since)
ORDER BY location, observed_at;

-- name: PruneEventsBefore :execrows
DELETE FROM availability_events WHERE observed_at < sqlc.arg(cutoff);

-- name: InsertOfferHistory :exec
INSERT INTO offer_history (provider, server_type, location, available, stock, lead_time, price_monthly, observed_at)
VALUES (sqlc.arg(provider), sqlc.arg(server_type), sqlc.arg(location), sqlc.arg(available), sqlc.arg(stock), sqlc.arg(lead_time), sqlc.arg(price_monthly), sqlc.arg(observed_at));

-- ponytail: no index on observed_at alone, so this scans the table once an
-- hour. Add one if the scan ever shows up in the retention job's duration.
-- name: PruneOfferHistoryBefore :execrows
DELETE FROM offer_history WHERE observed_at < sqlc.arg(cutoff);
