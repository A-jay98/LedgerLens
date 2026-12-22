-- name: ListAccessLog :many
-- Newest first; before_id pages back (keyset).
SELECT id, time, request_id, user_id, method, route, path, status, duration_ms, ip, user_agent
FROM access_log
WHERE (sqlc.narg(before_id)::bigint IS NULL OR id < sqlc.narg(before_id)::bigint)
  AND (sqlc.narg(min_status)::int IS NULL OR status >= sqlc.narg(min_status)::int)
  AND (sqlc.narg(user_id)::uuid IS NULL OR user_id = sqlc.narg(user_id)::uuid)
  AND (sqlc.narg(path_pattern)::text IS NULL OR path ILIKE sqlc.narg(path_pattern)::text)
ORDER BY id DESC
LIMIT sqlc.arg(row_limit)::int;

-- name: ListAuditEvents :many
-- Newest first; before_id pages back (keyset). The actor's current name comes along.
SELECT e.id, e.time, e.actor_id, u.display_name AS actor_name, e.action, e.target_type, e.target_id,
       e.before, e.after, e.request_id, e.ip
FROM audit_event e
LEFT JOIN app_user u ON u.id = e.actor_id
WHERE (sqlc.narg(before_id)::bigint IS NULL OR e.id < sqlc.narg(before_id)::bigint)
  AND (sqlc.narg(action)::text IS NULL OR e.action = sqlc.narg(action)::text)
  AND (sqlc.narg(actor_id)::uuid IS NULL OR e.actor_id = sqlc.narg(actor_id)::uuid)
ORDER BY e.id DESC
LIMIT sqlc.arg(row_limit)::int;

-- name: CountActiveSessionsByUser :many
SELECT user_id, count(*)::int AS sessions
FROM session
WHERE revoked_at IS NULL AND expires_at > sqlc.arg(now)::timestamptz
GROUP BY user_id;

-- name: CountActiveSessions :one
SELECT count(*)::bigint FROM session
WHERE revoked_at IS NULL AND expires_at > sqlc.arg(now)::timestamptz;

-- name: CountUsers :one
SELECT
    count(*)::bigint AS total,
    count(*) FILTER (WHERE is_admin)::bigint AS admins,
    count(*) FILTER (WHERE NOT EXISTS (SELECT 1 FROM membership m WHERE m.user_id = app_user.id))::bigint AS pending
FROM app_user;
