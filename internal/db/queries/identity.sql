-- name: GetUser :one
SELECT * FROM app_user WHERE id = $1;

-- name: GetUserByLink :one
SELECT u.* FROM app_user u JOIN identity_link l ON l.user_id = u.id
WHERE l.provider = $1 AND l.subject = $2;

-- name: CreateUser :one
INSERT INTO app_user (id, display_name, email, avatar_url, is_admin, last_login_at)
VALUES ($1, $2, $3, $4, $5, now())
RETURNING *;

-- name: CreateIdentityLink :exec
INSERT INTO identity_link (id, user_id, provider, subject, last_used_at)
VALUES ($1, $2, $3, $4, now());

-- name: TouchIdentityLink :exec
UPDATE identity_link SET last_used_at = now() WHERE provider = $1 AND subject = $2;

-- name: RecordLogin :exec
UPDATE app_user
SET email = $2, avatar_url = $3, is_admin = $4, last_login_at = now(), updated_at = now()
WHERE id = $1;

-- name: SetUserAdmin :exec
UPDATE app_user SET is_admin = $2, updated_at = now() WHERE id = $1;

-- name: UpdateProfile :one
UPDATE app_user
SET display_name = COALESCE(sqlc.narg(display_name), display_name),
    theme = COALESCE(sqlc.narg(theme), theme),
    updated_at = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: SetUserStatus :one
UPDATE app_user SET status = $2, updated_at = now() WHERE id = $1 RETURNING *;

-- name: ListUsers :many
SELECT * FROM app_user ORDER BY created_at, id;

-- name: ListMemberships :many
SELECT user_id, household_id, role FROM membership ORDER BY created_at;

-- name: CountAdmins :one
SELECT count(*) FROM app_user WHERE is_admin AND status = 'active';

-- name: LockHouseholds :exec
SELECT pg_advisory_xact_lock(hashtext('ledgerlens.household'));

-- name: CountHouseholds :one
SELECT count(*) FROM household;

-- name: FirstHousehold :one
SELECT * FROM household ORDER BY created_at, id LIMIT 1;

-- name: CreateHousehold :one
INSERT INTO household (id, name, created_by) VALUES ($1, $2, $3) RETURNING *;

-- name: GetHousehold :one
SELECT * FROM household WHERE id = $1;

-- name: CreateMembership :exec
INSERT INTO membership (user_id, household_id, role) VALUES ($1, $2, $3);

-- name: GetMembership :one
SELECT m.household_id, m.role, h.name AS household_name
FROM membership m JOIN household h ON h.id = m.household_id
WHERE m.user_id = $1
ORDER BY m.created_at
LIMIT 1;

-- name: ListMembers :many
SELECT m.user_id, m.role, p.id AS person_id, p.display_name
FROM membership m
JOIN person p ON p.user_id = m.user_id AND p.household_id = m.household_id
WHERE m.household_id = $1
ORDER BY m.created_at, m.user_id;

-- name: CreatePerson :one
INSERT INTO person (id, household_id, user_id, display_name) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: GetPersonByUser :one
SELECT * FROM person WHERE user_id = $1;

-- name: RenamePersonOfUser :exec
UPDATE person SET display_name = $2 WHERE user_id = $1;

-- name: CreateSession :exec
INSERT INTO session (id, token_hash, user_id, created_at, last_seen_at, admin_checked_at, expires_at, id_token, ip, user_agent, groups)
VALUES ($1, $2, $3, $4, $4, $4, $5, $6, $7, $8, $9);

-- name: GetSessionByTokenHash :one
SELECT sqlc.embed(session), sqlc.embed(app_user)
FROM session JOIN app_user ON app_user.id = session.user_id
WHERE session.token_hash = $1;

-- name: TouchSession :exec
UPDATE session SET last_seen_at = $2, expires_at = $3, ip = $4 WHERE id = $1;

-- name: RevokeSession :one
UPDATE session SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL RETURNING *;

-- name: RevokeUserSessions :exec
UPDATE session SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL;

-- name: DeleteSessionsBefore :execrows
DELETE FROM session
WHERE id IN (
    SELECT s.id FROM session AS s
    WHERE s.expires_at < sqlc.arg(before)::timestamptz
       OR s.revoked_at < sqlc.arg(before)::timestamptz
    ORDER BY s.id
    LIMIT sqlc.arg(batch_size)::int
);

-- name: CreateCeremony :exec
INSERT INTO auth_ceremony (state_hash, nonce, code_verifier, next, expires_at)
VALUES ($1, $2, $3, $4, $5);

-- name: ConsumeCeremony :one
DELETE FROM auth_ceremony WHERE state_hash = $1 RETURNING *;

-- name: DeleteCeremoniesBefore :exec
DELETE FROM auth_ceremony WHERE expires_at < $1;

-- name: CreateDeviceToken :one
INSERT INTO device_token (id, user_id, household_id, name, token_hash, scopes)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListDeviceTokens :many
SELECT * FROM device_token WHERE user_id = $1 AND revoked_at IS NULL ORDER BY created_at, id;

-- name: RevokeDeviceToken :one
UPDATE device_token SET revoked_at = now()
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
RETURNING *;

-- name: GetDeviceTokenByHash :one
SELECT sqlc.embed(device_token), sqlc.embed(app_user)
FROM device_token JOIN app_user ON app_user.id = device_token.user_id
WHERE device_token.token_hash = $1;

-- name: TouchDeviceToken :exec
UPDATE device_token SET last_used_at = now() WHERE id = $1;

-- name: RevokeSessionByTokenHash :exec
UPDATE session SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL;

-- name: RevokeUserDeviceTokens :exec
UPDATE device_token SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL;

-- name: LockHouseholdForMembers :exec
SELECT id FROM household WHERE id = $1 FOR UPDATE;

-- name: CountHouseholdOwners :one
SELECT count(*) FROM membership WHERE household_id = $1 AND role = 'owner';

-- name: DeleteMembership :execrows
DELETE FROM membership WHERE user_id = $1 AND household_id = $2;

-- name: DetachPersonOfUser :exec
UPDATE person SET user_id = NULL WHERE user_id = $1;

-- name: LockPersonForLink :one
SELECT id, household_id, user_id FROM person WHERE id = $1 FOR UPDATE;

-- name: LinkPersonToUser :exec
UPDATE person SET user_id = $2 WHERE id = $1 AND user_id IS NULL;
