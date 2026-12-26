-- Recurring charges: detection reads transactions, the Bills API reads series.
-- Every query filters on household_id.

-- name: RecurringCandidates :many
-- Money that can repeat: spending and fees out, income in. Transfers, card
-- payments, refunds and interest never form a series.
SELECT id, account_id, merchant_id, posted_on, amount_cents, category_id
FROM txn
WHERE household_id = $1 AND posted_on >= sqlc.arg(since)::date
  AND ((kind IN ('spend', 'fee') AND amount_cents < 0) OR (kind = 'income' AND amount_cents > 0))
ORDER BY posted_on, id;

-- name: RecurringCategories :many
SELECT id, parent_id, key FROM category WHERE household_id = $1;

-- name: RecurringCoverage :many
-- The date ranges each account's committed statements cover.
SELECT account_id, period_start, period_end
FROM import
WHERE household_id = $1 AND status = 'committed' AND account_id IS NOT NULL
  AND period_start IS NOT NULL AND period_end IS NOT NULL;

-- name: RecurringSeriesAll :many
SELECT id, merchant_id, account_id, kind, kind_source, cadence, status, last_cents, previous_cents, changed_on,
       min_cents, max_cents, first_on, last_on, next_on, occurrences, variant, reactivated_on
FROM recurring_series
WHERE household_id = $1;

-- name: RecurringSeriesTxns :many
SELECT rt.series_id, rt.txn_id
FROM recurring_txn rt JOIN recurring_series s ON s.id = rt.series_id
WHERE s.household_id = $1;

-- name: RecurringClearTxns :exec
DELETE FROM recurring_txn rt USING recurring_series s
WHERE rt.series_id = s.id AND s.household_id = $1;

-- name: RecurringDeleteSeries :exec
DELETE FROM recurring_series WHERE id = $1 AND household_id = $2;

-- name: RecurringInsertSeries :exec
INSERT INTO recurring_series (id, household_id, merchant_id, account_id, kind, kind_source, cadence, status,
    last_cents, previous_cents, changed_on, min_cents, max_cents, first_on, last_on, next_on, occurrences, variant, reactivated_on)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19);

-- name: RecurringUpdateSeries :exec
UPDATE recurring_series SET kind = $3, status = $4, last_cents = $5, previous_cents = $6, changed_on = $7,
    min_cents = $8, max_cents = $9, first_on = $10, last_on = $11, next_on = $12, occurrences = $13,
    reactivated_on = $14, updated_at = now()
WHERE id = $1 AND household_id = $2;

-- name: RecurringAttachTxns :exec
INSERT INTO recurring_txn (series_id, txn_id)
SELECT $1, unnest(sqlc.arg(txn_ids)::uuid[]);

-- name: RecurringList :many
-- Series with the merchant's name, the category and person of the latest
-- transaction, and whether it is missed: active, a bill or subscription, its
-- date plus the grace passed, and the account's statements cover that day. Home's
-- count (InsightsMissedBills) uses the same condition.
SELECT s.id, s.merchant_id, s.account_id, s.kind, s.cadence, s.status, s.last_cents, s.previous_cents, s.changed_on,
       s.min_cents, s.max_cents, s.first_on, s.last_on, s.next_on, s.occurrences, s.reactivated_on,
       m.display_name AS name, lt.category_id, lt.person_id, COALESCE(lt.shared, false)::boolean AS shared,
       (s.status = 'active' AND s.kind IN ('bill', 'subscription')
        AND s.next_on + sqlc.arg(grace)::int < sqlc.arg(today)::date
        AND EXISTS (SELECT 1 FROM import i
                    WHERE i.household_id = s.household_id AND i.account_id = s.account_id AND i.status = 'committed'
                      AND i.period_start <= s.next_on + sqlc.arg(grace)::int AND i.period_end >= s.next_on + sqlc.arg(grace)::int)
       )::boolean AS missed
FROM recurring_series s
JOIN merchant m ON m.id = s.merchant_id
LEFT JOIN LATERAL (
    SELECT t.category_id, t.person_id, t.shared
    FROM recurring_txn rt JOIN txn t ON t.id = rt.txn_id
    WHERE rt.series_id = s.id
    ORDER BY t.posted_on DESC, t.id DESC
    LIMIT 1
) lt ON true
WHERE s.household_id = $1
  AND (sqlc.narg(person_id)::uuid IS NULL OR lt.person_id = sqlc.narg(person_id)::uuid OR lt.shared)
  AND (sqlc.narg(series_id)::uuid IS NULL OR s.id = sqlc.narg(series_id)::uuid)
ORDER BY m.display_name, s.id;

-- name: RecurringHistory :many
SELECT rt.series_id, t.amount_cents
FROM recurring_txn rt
JOIN recurring_series s ON s.id = rt.series_id
JOIN txn t ON t.id = rt.txn_id
WHERE s.household_id = $1
ORDER BY rt.series_id, t.posted_on, t.id;

-- name: RecurringSplit :one
-- What a month's spending was made of: bills, subscriptions, the rest.
SELECT
    COALESCE(-sum(p.amount_cents) FILTER (WHERE s.kind = 'bill'), 0)::bigint AS fixed_cents,
    COALESCE(-sum(p.amount_cents) FILTER (WHERE s.kind = 'subscription'), 0)::bigint AS subscriptions_cents,
    COALESCE(-sum(p.amount_cents) FILTER (WHERE s.kind IS NULL OR s.kind NOT IN ('bill', 'subscription')), 0)::bigint AS flexible_cents
FROM txn_part p
LEFT JOIN recurring_txn rt ON rt.txn_id = p.txn_id
LEFT JOIN recurring_series s ON s.id = rt.series_id AND s.status <> 'dismissed'
WHERE p.household_id = $1 AND p.flow = 'out' AND p.month = sqlc.arg(month)::date
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid);

-- name: RecurringUpdateUser :one
UPDATE recurring_series SET
    kind = COALESCE(sqlc.narg(kind)::text, kind),
    kind_source = CASE WHEN sqlc.narg(kind)::text IS NULL THEN kind_source ELSE 'user' END,
    status = COALESCE(sqlc.narg(status)::text, status),
    reactivated_on = NULL, updated_at = now()
WHERE id = $1 AND household_id = $2
RETURNING id, kind, status, last_cents;

-- name: RecurringPersonExists :one
SELECT EXISTS (SELECT 1 FROM person WHERE id = $1 AND household_id = $2);
