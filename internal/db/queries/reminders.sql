-- Statement reminders (internal/imports/status.go). Every query filters on household_id.

-- name: ReminderAccounts :many
SELECT id, cycle_day FROM account
WHERE household_id = $1 AND archived_at IS NULL
ORDER BY created_at, id;

-- name: ReminderLatestImports :many
-- The latest import of each account that has not been discarded.
SELECT DISTINCT ON (account_id) account_id, id, status
FROM import
WHERE household_id = $1 AND account_id IS NOT NULL AND status <> 'discarded'
ORDER BY account_id, created_at DESC, id DESC;

-- name: ReminderPeriodEnds :many
-- Period ends of committed imports, newest first per account.
SELECT account_id, period_end
FROM import
WHERE household_id = $1 AND status = 'committed' AND account_id IS NOT NULL AND period_end IS NOT NULL
ORDER BY account_id, period_end DESC;
