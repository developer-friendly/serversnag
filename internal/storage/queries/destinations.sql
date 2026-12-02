-- name: CreateDestination :exec
INSERT INTO destinations (id, channel, target, target_hash, secret, status, verify_token_hash, verify_expires_at, created_at, updated_at, verified_at)
VALUES (sqlc.arg(id), sqlc.arg(channel), sqlc.arg(target), sqlc.arg(target_hash), sqlc.arg(secret), sqlc.arg(status), sqlc.narg(verify_token_hash), sqlc.narg(verify_expires_at), sqlc.arg(created_at), sqlc.arg(updated_at), sqlc.narg(verified_at));

-- name: GetDestination :one
SELECT id, channel, target, target_hash, secret, status, fail_count, created_at, verified_at
FROM destinations WHERE id = sqlc.arg(id);

-- name: GetActiveDestinationByTarget :one
SELECT id, channel, target, target_hash, secret, status
FROM destinations
WHERE channel = sqlc.arg(channel) AND target_hash = sqlc.arg(target_hash) AND status IN ('active', 'paused')
ORDER BY created_at LIMIT 1;

-- name: ListHostedDestinations :many
SELECT channel, target, target_hash
FROM destinations
WHERE channel IN ('webhook', 'ntfy') AND status IN ('active', 'paused');

-- name: CountActiveByTarget :one
SELECT COUNT(*) AS n FROM destinations
WHERE channel = sqlc.arg(channel) AND target_hash = sqlc.arg(target_hash) AND status IN ('active', 'paused');

-- name: GetPendingByVerifyHash :one
SELECT id, channel, target, target_hash, secret, status
FROM destinations
WHERE verify_token_hash = sqlc.arg(verify_token_hash) AND channel = sqlc.arg(channel) AND status = 'pending' AND verify_expires_at > sqlc.arg(now);

-- name: ActivateDestination :exec
UPDATE destinations
SET status = 'active', target = sqlc.arg(target), target_hash = sqlc.arg(target_hash),
    verified_at = sqlc.arg(now), updated_at = sqlc.arg(now), verify_token_hash = NULL, verify_expires_at = NULL
WHERE id = sqlc.arg(id);

-- name: SetDestinationStatus :exec
UPDATE destinations SET status = sqlc.arg(status), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: ResumeDestination :exec
UPDATE destinations
SET status = 'active', fail_count = 0, last_error = '', disabled_at = NULL, updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: DeleteDestination :exec
DELETE FROM destinations WHERE id = sqlc.arg(id);

-- name: RecordFailure :one
UPDATE destinations
SET fail_count = fail_count + 1, last_error = sqlc.arg(error_code), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id)
RETURNING fail_count;

-- name: ResetFailures :exec
UPDATE destinations SET fail_count = 0, last_error = '' WHERE id = sqlc.arg(id) AND fail_count > 0;

-- name: DisableDestination :exec
UPDATE destinations SET status = 'disabled', disabled_at = sqlc.arg(now), updated_at = sqlc.arg(now) WHERE id = sqlc.arg(id);

-- name: DeleteUnverifiedBefore :execrows
DELETE FROM destinations WHERE status = 'pending' AND created_at < sqlc.arg(cutoff);

-- name: DeleteDisabledBefore :execrows
DELETE FROM destinations WHERE status = 'disabled' AND disabled_at < sqlc.arg(cutoff);

-- name: DeleteByTelegramChat :execrows
DELETE FROM destinations WHERE channel = 'telegram' AND target = sqlc.arg(target);

-- name: CountDestinationsByChannelStatus :many
SELECT channel, status, COUNT(*) AS n FROM destinations GROUP BY channel, status;
