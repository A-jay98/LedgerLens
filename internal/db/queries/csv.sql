-- name: ListCSVProfiles :many
-- Accounts that already know how to read a CSV export.
SELECT id, last4, csv_profile FROM account
WHERE household_id = @household_id AND archived_at IS NULL AND csv_profile IS NOT NULL
ORDER BY created_at, id;

-- name: GetImportAccountID :one
SELECT account_id FROM import WHERE household_id = @household_id AND id = @id;

-- name: SetAccountCSVProfile :execrows
UPDATE account SET csv_profile = @csv_profile, updated_at = now()
WHERE id = @id AND household_id = @household_id AND archived_at IS NULL;
