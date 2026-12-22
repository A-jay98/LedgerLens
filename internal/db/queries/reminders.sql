-- Statement reminders (internal/imports/status.go). Every query filters on household_id.

-- name: ReminderAccounts :many
-- Live accounts with the status of their latest non-discarded import.
SELECT a.id, a.cycle_day, l.id AS latest_import_id, l.status AS latest_status
FROM account a
LEFT JOIN LATERAL (
    SELECT i.id, i.status
    FROM import i
    WHERE i.account_id = a.id AND i.household_id = a.household_id AND i.status <> 'discarded'
    ORDER BY i.created_at DESC, i.id DESC
    LIMIT 1
) l ON true
WHERE a.household_id = $1 AND a.archived_at IS NULL
ORDER BY a.created_at, a.id;

-- name: ReminderPeriodEnds :many
-- Period ends of committed imports, newest first per account.
SELECT account_id, period_end
FROM import
WHERE household_id = $1 AND status = 'committed' AND account_id IS NOT NULL AND period_end IS NOT NULL
ORDER BY account_id, period_end DESC;
