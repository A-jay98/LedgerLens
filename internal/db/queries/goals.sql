-- Goals: targets live in goal; progress is computed from txn_part on read.
-- Every query filters on household_id.

-- name: GoalsList :many
SELECT id, kind, category_id, target_pct, target_cents
FROM goal
WHERE household_id = $1
ORDER BY kind, created_at, id;

-- name: GoalsUpsert :one
-- One goal per kind and category: setting it again changes the target.
INSERT INTO goal (id, household_id, kind, category_id, target_pct, target_cents)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT ON CONSTRAINT goal_one
DO UPDATE SET target_pct = EXCLUDED.target_pct, target_cents = EXCLUDED.target_cents, updated_at = now()
RETURNING id, kind, category_id, target_pct, target_cents, (xmax = 0) AS inserted;

-- name: GoalsDelete :one
DELETE FROM goal WHERE id = $1 AND household_id = $2
RETURNING id, kind, category_id, target_pct, target_cents;

-- name: GoalsCategories :many
SELECT id, parent_id, kind FROM category WHERE household_id = $1;

-- name: GoalsMonthlyOutByCategory :many
-- Signed spending (negative) per month and the category it is booked to
-- directly; the nil uuid is uncategorised. Not person-filtered.
SELECT p.month, COALESCE(p.category_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS category_id, sum(p.amount_cents)::bigint AS cents
FROM txn_part p
WHERE p.household_id = $1 AND p.flow = 'out'
GROUP BY p.month, 2;

-- name: GoalsStatementTimeliness :many
-- Committed statements by the month they end in, and whether each reached the
-- app within the grace days of its period end.
SELECT date_trunc('month', i.period_end)::date AS month,
       count(*)::int AS statements,
       count(*) FILTER (WHERE (i.created_at AT TIME ZONE 'UTC')::date <= i.period_end + sqlc.arg(grace_days)::int)::int AS on_time
FROM import i
JOIN account a ON a.id = i.account_id AND a.household_id = i.household_id
WHERE i.household_id = $1 AND i.status = 'committed' AND i.period_end IS NOT NULL
  AND a.archived_at IS NULL
GROUP BY 1;

-- name: GoalsEndedSubscriptions :one
SELECT count(*)::int FROM recurring_series
WHERE household_id = $1 AND kind = 'subscription' AND status IN ('ended', 'cancelled');

-- name: GoalsReviewState :one
-- Transactions waiting in Review, how many have waited longer than the cutoff,
-- and how many transactions there are at all.
SELECT count(*) FILTER (WHERE review IS NOT NULL)::int AS waiting,
       count(*) FILTER (WHERE review IS NOT NULL AND created_at < sqlc.arg(cutoff)::timestamptz)::int AS overdue,
       count(*)::int AS total
FROM txn WHERE household_id = $1;
