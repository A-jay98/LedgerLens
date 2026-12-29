-- Insights: every total comes from txn_part. All queries filter on household_id;
-- person_id is optional (NULL = everyone). Amounts keep the household's sign.

-- name: InsightsPersonExists :one
SELECT EXISTS (SELECT 1 FROM person WHERE id = $1 AND household_id = $2);

-- name: InsightsMonthsWithData :many
-- Not person-filtered: which months exist and how far into each the data reaches.
SELECT month, max(posted_on)::date AS last_posted
FROM txn_part
WHERE household_id = $1
GROUP BY month
ORDER BY month;

-- name: InsightsAccountCoverage :many
-- Per non-archived account with a committed import: where its statements start
-- and where they reach.
SELECT a.id AS account_id,
       min(COALESCE(i.period_start, i.period_end))::date AS first_on,
       max(i.period_end)::date AS covered_to
FROM account a
JOIN import i ON i.account_id = a.id AND i.household_id = a.household_id
WHERE a.household_id = $1 AND a.archived_at IS NULL
  AND i.status = 'committed' AND i.period_end IS NOT NULL
GROUP BY a.id;

-- name: InsightsMonthlyIn :many
SELECT p.month, COALESCE(sum(p.amount_cents), 0)::bigint AS cents
FROM txn_part p
WHERE p.household_id = $1 AND p.flow = 'in'
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid)
GROUP BY p.month;

-- name: InsightsMonthlyOutByRoot :many
-- Signed (spending is negative) per month and top-level category; a NULL
-- category_id is uncategorised.
WITH RECURSIVE root (id, root_id) AS (
    SELECT c.id, c.id FROM category c WHERE c.household_id = $1 AND c.parent_id IS NULL
    UNION ALL
    SELECT c.id, r.root_id FROM category c JOIN root r ON c.parent_id = r.id WHERE c.household_id = $1
)
SELECT p.month, r.root_id AS category_id, sum(p.amount_cents)::bigint AS cents
FROM txn_part p
LEFT JOIN root r ON r.id = p.category_id
WHERE p.household_id = $1 AND p.flow = 'out'
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid)
GROUP BY p.month, r.root_id;

-- name: InsightsDailyOutByRoot :many
-- Signed spending per month, day of month and top-level category, up to a date.
WITH RECURSIVE root (id, root_id) AS (
    SELECT c.id, c.id FROM category c WHERE c.household_id = $1 AND c.parent_id IS NULL
    UNION ALL
    SELECT c.id, r.root_id FROM category c JOIN root r ON c.parent_id = r.id WHERE c.household_id = $1
)
SELECT p.month, EXTRACT(day FROM p.posted_on)::int AS day, r.root_id AS category_id,
       sum(p.amount_cents)::bigint AS cents
FROM txn_part p
LEFT JOIN root r ON r.id = p.category_id
WHERE p.household_id = $1 AND p.flow = 'out' AND p.posted_on <= sqlc.arg(until)::date
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid)
GROUP BY p.month, day, r.root_id;

-- name: InsightsOutCandidates :many
-- Spending parts large enough to be a one-off, not part of a recurring series.
WITH RECURSIVE root (id, root_id) AS (
    SELECT c.id, c.id FROM category c WHERE c.household_id = $1 AND c.parent_id IS NULL
    UNION ALL
    SELECT c.id, r.root_id FROM category c JOIN root r ON c.parent_id = r.id WHERE c.household_id = $1
)
SELECT p.month, r.root_id AS category_id, p.amount_cents
FROM txn_part p
LEFT JOIN root r ON r.id = p.category_id
WHERE p.household_id = $1 AND p.flow = 'out' AND p.amount_cents <= -sqlc.arg(min_abs_cents)::bigint
  AND NOT EXISTS (SELECT 1 FROM recurring_txn rt WHERE rt.txn_id = p.txn_id)
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid);

-- name: InsightsOneOffIn :many
-- Income outside any recurring series that is not categorised as salary.
SELECT p.month, sum(p.amount_cents)::bigint AS cents
FROM txn_part p
LEFT JOIN category c ON c.id = p.category_id AND c.household_id = p.household_id
WHERE p.household_id = $1 AND p.flow = 'in'
  AND c.key IS DISTINCT FROM sqlc.arg(salary_key)::text
  AND NOT EXISTS (SELECT 1 FROM recurring_txn rt WHERE rt.txn_id = p.txn_id)
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid)
GROUP BY p.month;

-- name: InsightsFlowIncome :many
-- A month's income by source: the category, or the merchant when uncategorised.
SELECT s.category_id, s.person_id, s.name, s.cents
FROM (
    SELECT c.id AS category_id, p.person_id,
           COALESCE(c.name, m.display_name)::text AS name,
           sum(p.amount_cents)::bigint AS cents
    FROM txn_part p
    LEFT JOIN category c ON c.id = p.category_id AND c.household_id = p.household_id
    LEFT JOIN merchant m ON m.id = p.merchant_id
    WHERE p.household_id = $1 AND p.flow = 'in' AND p.month = sqlc.arg(month)::date
      AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid)
    GROUP BY c.id, p.person_id, COALESCE(c.name, m.display_name),
             CASE WHEN p.category_id IS NULL THEN p.merchant_id END
) s
ORDER BY s.cents DESC, s.name, s.category_id, s.person_id;

-- name: InsightsFlowCategories :many
-- A month's spending by the category it is directly in (signed: negative is spending).
SELECT c.id AS category_id, sum(p.amount_cents)::bigint AS cents
FROM txn_part p
LEFT JOIN category c ON c.id = p.category_id AND c.household_id = p.household_id
WHERE p.household_id = $1 AND p.flow = 'out' AND p.month = sqlc.arg(month)::date
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid)
GROUP BY c.id;

-- name: InsightsFlowAccounts :many
-- A month's signed spending per account and top-level category.
WITH RECURSIVE root (id, root_id) AS (
    SELECT c.id, c.id FROM category c WHERE c.household_id = $1 AND c.parent_id IS NULL
    UNION ALL
    SELECT c.id, r.root_id FROM category c JOIN root r ON c.parent_id = r.id WHERE c.household_id = $1
)
SELECT p.account_id, r.root_id AS category_id, sum(p.amount_cents)::bigint AS cents
FROM txn_part p
LEFT JOIN root r ON r.id = p.category_id
WHERE p.household_id = $1 AND p.flow = 'out' AND p.month = sqlc.arg(month)::date
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid)
GROUP BY p.account_id, r.root_id;

-- name: InsightsUncertainOut :one
-- Spending in a month that is a guess: a transaction still waiting in Review, or a part that
-- is an estimate from past receipts. Positive cents.
SELECT COALESCE(-sum(p.amount_cents), 0)::bigint AS cents
FROM txn_part p
JOIN txn t ON t.id = p.txn_id
LEFT JOIN txn_split s ON s.id = p.split_id
WHERE p.household_id = $1 AND p.flow = 'out' AND p.month = sqlc.arg(month)::date
  AND (t.review IS NOT NULL OR s.source = 'estimate')
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid);

-- name: InsightsAutoFiledOut :one
-- Spending in a month that the app categorised by itself and nobody has confirmed. Positive cents.
SELECT COALESCE(-sum(p.amount_cents), 0)::bigint AS cents
FROM txn_part p
JOIN txn t ON t.id = p.txn_id
WHERE p.household_id = $1 AND p.flow = 'out' AND p.month = sqlc.arg(month)::date
  AND t.category_source = 'llm' AND t.review IS NULL AND t.reviewed_at IS NULL
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid);

-- name: InsightsNeedsYou :one
SELECT
    (SELECT count(*) FROM txn t WHERE t.household_id = $1 AND t.review IS NOT NULL)::int AS review,
    (SELECT count(*) FROM txn t WHERE t.household_id = $1 AND t.category_source = 'llm' AND t.review IS NULL AND t.reviewed_at IS NULL)::int AS auto_filed,
    (SELECT count(*) FROM import i WHERE i.household_id = $1 AND i.status IN ('needs_input', 'unbalanced'))::int AS held_imports;

-- name: InsightsUpcoming :many
-- Active bills and subscriptions due in a window, soonest first. The category
-- and person are those of the series' latest transaction.
SELECT s.id AS series_id, m.display_name AS name, s.next_on, s.last_cents, lt.category_id
FROM recurring_series s
JOIN merchant m ON m.id = s.merchant_id
LEFT JOIN LATERAL (
    SELECT t.category_id, t.person_id, t.shared
    FROM recurring_txn rt JOIN txn t ON t.id = rt.txn_id
    WHERE rt.series_id = s.id
    ORDER BY t.posted_on DESC, t.id DESC
    LIMIT 1
) lt ON true
WHERE s.household_id = $1 AND s.status = 'active' AND s.kind IN ('bill', 'subscription')
  AND s.next_on BETWEEN sqlc.arg(from_on)::date AND sqlc.arg(to_on)::date
  AND (sqlc.narg(person_id)::uuid IS NULL OR lt.person_id = sqlc.narg(person_id)::uuid OR lt.shared)
ORDER BY s.next_on, m.display_name, s.id
LIMIT sqlc.arg(max_rows)::int;

-- name: InsightsMissedBills :one
-- Active bills and subscriptions whose next date plus the grace has passed while
-- the account's statements cover that day (otherwise a late statement would look
-- like a missed bill). Same condition as RecurringList.missed.
SELECT count(*)::int
FROM recurring_series s
LEFT JOIN LATERAL (
    SELECT t.person_id, t.shared
    FROM recurring_txn rt JOIN txn t ON t.id = rt.txn_id
    WHERE rt.series_id = s.id
    ORDER BY t.posted_on DESC, t.id DESC
    LIMIT 1
) lt ON true
WHERE s.household_id = $1 AND s.status = 'active' AND s.kind IN ('bill', 'subscription')
  AND s.next_on + sqlc.arg(grace)::int < sqlc.arg(today)::date
  AND EXISTS (SELECT 1 FROM import i
              WHERE i.household_id = s.household_id AND i.account_id = s.account_id AND i.status = 'committed'
                AND i.period_start <= s.next_on + sqlc.arg(grace)::int AND i.period_end >= s.next_on + sqlc.arg(grace)::int)
  AND (sqlc.narg(person_id)::uuid IS NULL OR lt.person_id = sqlc.narg(person_id)::uuid OR lt.shared);

-- name: InsightsEstimatedOut :one
-- A month's net spending, and how much of it is an estimate (parts made from past
-- receipts, not from this charge's own).
SELECT COALESCE(sum(-p.amount_cents), 0)::bigint AS spent_cents,
       COALESCE(sum(-p.amount_cents) FILTER (WHERE s.source = 'estimate'), 0)::bigint AS estimated_cents,
       count(DISTINCT p.txn_id) FILTER (WHERE s.source = 'estimate')::int AS charges
FROM txn_part p
LEFT JOIN txn_split s ON s.id = p.split_id
WHERE p.household_id = $1 AND p.flow = 'out' AND p.month = sqlc.arg(month)::date
  AND (sqlc.narg(person_id)::uuid IS NULL OR p.person_id = sqlc.narg(person_id)::uuid);
