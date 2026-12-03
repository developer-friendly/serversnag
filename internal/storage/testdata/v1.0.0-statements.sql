-- Every SQL statement the v1.0.0 binary runs, verbatim. Generated, never edited:
--   for f in $(git ls-tree --name-only v1.0.0 internal/db/ | grep '\.sql\.go$'); do git show v1.0.0:$f; done | awk '/^const .* = `-- name:/{p=1; sub(/^const .* = `/,"")} p&&/^`$/{p=0; print ""; next} p'

-- name: GetCatalog :one
SELECT body FROM catalog WHERE id = 1

-- name: SaveCatalog :exec
INSERT INTO catalog (id, body, updated_at) VALUES (1, ?1, ?2)
ON CONFLICT (id) DO UPDATE SET body = excluded.body, updated_at = excluded.updated_at

-- name: InsertAltchaUsed :execrows
INSERT OR IGNORE INTO altcha_used (signature, expires_at) VALUES (?1, ?2)

-- name: InsertDelivery :exec
INSERT INTO deliveries (id, destination_id, event_id, channel, status, error_code, detected_at, sent_at, latency_ms)
VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9)

-- name: PruneAltchaUsed :execrows
DELETE FROM altcha_used WHERE expires_at < ?1

-- name: PruneDeliveriesBefore :execrows
DELETE FROM deliveries WHERE sent_at < ?1

-- name: PruneEmailSends :execrows
DELETE FROM email_sends WHERE sent_at <= ?1

-- name: ReserveEmailSend :execrows
INSERT INTO email_sends (key_hash, sent_at)
SELECT ?1, ?2
WHERE (SELECT COUNT(*) FROM email_sends AS mine WHERE mine.key_hash = ?1 AND mine.sent_at > ?3) < CAST(?4 AS INTEGER)
  AND (SELECT COUNT(*) FROM email_sends AS everyone WHERE everyone.sent_at > ?3) < CAST(?5 AS INTEGER)

-- name: ActivateDestination :exec
UPDATE destinations
SET status = 'active', target = ?1, target_hash = ?2,
    verified_at = ?3, updated_at = ?3, verify_token_hash = NULL, verify_expires_at = NULL
WHERE id = ?4

-- name: CountActiveByTarget :one
SELECT COUNT(*) AS n FROM destinations
WHERE channel = ?1 AND target_hash = ?2 AND status IN ('active', 'paused')

-- name: CountDestinationsByChannelStatus :many
SELECT channel, status, COUNT(*) AS n FROM destinations GROUP BY channel, status

-- name: CreateDestination :exec
INSERT INTO destinations (id, channel, target, target_hash, secret, status, verify_token_hash, verify_expires_at, created_at, updated_at, verified_at)
VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11)

-- name: DeleteByTelegramChat :execrows
DELETE FROM destinations WHERE channel = 'telegram' AND target = ?1

-- name: DeleteDestination :exec
DELETE FROM destinations WHERE id = ?1

-- name: DeleteDisabledBefore :execrows
DELETE FROM destinations WHERE status = 'disabled' AND disabled_at < ?1

-- name: DeleteUnverifiedBefore :execrows
DELETE FROM destinations WHERE status = 'pending' AND created_at < ?1

-- name: DisableDestination :exec
UPDATE destinations SET status = 'disabled', disabled_at = ?1, updated_at = ?1 WHERE id = ?2

-- name: GetActiveDestinationByTarget :one
SELECT id, channel, target, target_hash, secret, status
FROM destinations
WHERE channel = ?1 AND target_hash = ?2 AND status IN ('active', 'paused')
ORDER BY created_at LIMIT 1

-- name: GetDestination :one
SELECT id, channel, target, target_hash, secret, status, fail_count, created_at, verified_at
FROM destinations WHERE id = ?1

-- name: GetPendingByVerifyHash :one
SELECT id, channel, target, target_hash, secret, status
FROM destinations
WHERE verify_token_hash = ?1 AND channel = ?2 AND status = 'pending' AND verify_expires_at > ?3

-- name: ListHostedDestinations :many
SELECT channel, target, target_hash
FROM destinations
WHERE channel IN ('webhook', 'ntfy') AND status IN ('active', 'paused')

-- name: RecordFailure :one
UPDATE destinations
SET fail_count = fail_count + 1, last_error = ?1, updated_at = ?2
WHERE id = ?3
RETURNING fail_count

-- name: ResetFailures :exec
UPDATE destinations SET fail_count = 0, last_error = '' WHERE id = ?1 AND fail_count > 0

-- name: ResumeDestination :exec
UPDATE destinations
SET status = 'active', fail_count = 0, last_error = '', disabled_at = NULL, updated_at = ?1
WHERE id = ?2

-- name: SetDestinationStatus :exec
UPDATE destinations SET status = ?1, updated_at = ?2 WHERE id = ?3

-- name: InsertAvailabilityEvent :exec
INSERT INTO availability_events (id, server_type, location, available, observed_at, alert)
VALUES (?1, ?2, ?3, ?4, ?5, ?6)

-- name: ListTypeEventsSince :many
SELECT location, available, observed_at
FROM availability_events
WHERE server_type = ?1 AND observed_at >= ?2
ORDER BY location, observed_at

-- name: ListUndispatchedAlertEvents :many
SELECT id, server_type, location, available, observed_at
FROM availability_events
WHERE alert = 1 AND dispatched_at IS NULL AND observed_at >= ?1
ORDER BY observed_at

-- name: MarkEventDispatched :exec
UPDATE availability_events SET dispatched_at = ?1 WHERE id = ?2

-- name: PruneEventsBefore :execrows
DELETE FROM availability_events WHERE observed_at < ?1

-- name: ListPairStates :many
SELECT server_type, location, available, changed_at, last_available_at, last_fell_at, last_seen_at FROM pair_state

-- name: UpsertPairState :exec
INSERT INTO pair_state (server_type, location, available, changed_at, last_available_at, last_fell_at, last_seen_at)
VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)
ON CONFLICT (server_type, location) DO UPDATE SET
  available = excluded.available,
  changed_at = excluded.changed_at,
  last_available_at = excluded.last_available_at,
  last_fell_at = excluded.last_fell_at,
  last_seen_at = excluded.last_seen_at

-- name: CopyWatches :exec
INSERT OR IGNORE INTO watches (destination_id, server_type, location)
SELECT ?1, src.server_type, src.location FROM watches AS src WHERE src.destination_id = ?2

-- name: CountWatches :one
SELECT COUNT(*) FROM watches WHERE destination_id = ?1

-- name: DeleteWatches :exec
DELETE FROM watches WHERE destination_id = ?1

-- name: InsertWatch :exec
INSERT OR IGNORE INTO watches (destination_id, server_type, location)
VALUES (?1, ?2, ?3)

-- name: ListWatches :many
SELECT server_type, location FROM watches WHERE destination_id = ?1 ORDER BY server_type, location

-- name: MatchDestinations :many
SELECT DISTINCT d.id, d.channel, d.target, d.secret
FROM destinations d
JOIN watches w ON w.destination_id = d.id
WHERE d.status = 'active' AND w.server_type = ?1 AND w.location IN (?2, '*')

