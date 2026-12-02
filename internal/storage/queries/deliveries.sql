-- name: InsertDelivery :exec
INSERT INTO deliveries (id, destination_id, event_id, channel, status, error_code, detected_at, sent_at, latency_ms)
VALUES (sqlc.arg(id), sqlc.arg(destination_id), sqlc.arg(event_id), sqlc.arg(channel), sqlc.arg(status), sqlc.arg(error_code), sqlc.arg(detected_at), sqlc.arg(sent_at), sqlc.arg(latency_ms));

-- name: PruneDeliveriesBefore :execrows
DELETE FROM deliveries WHERE sent_at < sqlc.arg(cutoff);

-- name: InsertAltchaUsed :execrows
INSERT OR IGNORE INTO altcha_used (signature, expires_at) VALUES (sqlc.arg(signature), sqlc.arg(expires_at));

-- name: PruneAltchaUsed :execrows
DELETE FROM altcha_used WHERE expires_at < sqlc.arg(now);

-- name: ReserveEmailSend :execrows
INSERT INTO email_sends (key_hash, sent_at)
SELECT sqlc.arg(key_hash), sqlc.arg(now)
WHERE (SELECT COUNT(*) FROM email_sends AS mine WHERE mine.key_hash = sqlc.arg(key_hash) AND mine.sent_at > sqlc.arg(since)) < CAST(sqlc.arg(per_key) AS INTEGER)
  AND (SELECT COUNT(*) FROM email_sends AS everyone WHERE everyone.sent_at > sqlc.arg(since)) < CAST(sqlc.arg(global_cap) AS INTEGER);

-- name: PruneEmailSends :execrows
DELETE FROM email_sends WHERE sent_at <= sqlc.arg(since);
