-- name: ListHouseholdRules :many
SELECT id, source, priority, match_type, pattern, account_id, account_kind, direction,
       min_abs_cents, max_abs_cents, set_category_id, set_person_id, set_shared, set_kind, created_at
FROM rule
WHERE household_id = $1;

-- name: GetHouseholdRule :one
SELECT id, source, priority, match_type, pattern, account_id, account_kind, direction,
       min_abs_cents, max_abs_cents, set_category_id, set_person_id, set_shared, set_kind, created_at
FROM rule
WHERE id = $1 AND household_id = $2
FOR UPDATE;

-- name: CountRuleHits :many
SELECT rule_id, count(*) AS hits
FROM txn
WHERE household_id = $1 AND rule_id IS NOT NULL
GROUP BY rule_id;

-- name: InsertHouseholdRule :exec
INSERT INTO rule (id, household_id, source, priority, match_type, pattern, account_id, account_kind, direction,
                  min_abs_cents, max_abs_cents, set_category_id, set_person_id, set_shared, set_kind, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16);

-- name: UpdateHouseholdRule :exec
UPDATE rule
SET source = 'user', account_kind = NULL, match_type = $3, pattern = $4, account_id = $5, direction = $6,
    min_abs_cents = $7, max_abs_cents = $8, set_category_id = $9, set_person_id = $10, set_shared = $11, set_kind = $12,
    created_by = COALESCE(created_by, $13)
WHERE id = $1 AND household_id = $2;

-- name: DeleteHouseholdRule :execrows
DELETE FROM rule WHERE id = $1 AND household_id = $2;

-- name: ListRulePreviewCandidates :many
SELECT t.id, t.account_id, t.import_id, t.posted_on, t.txn_on, t.amount_cents, t.description,
       t.merchant_id, m.key AS merchant_key, m.display_name AS merchant_name, t.kind,
       t.category_id, t.category_source, t.person_id, t.person_source, t.shared, t.review, t.note,
       a.kind AS account_kind
FROM txn t
JOIN merchant m ON m.id = t.merchant_id
JOIN account a ON a.id = t.account_id
WHERE t.household_id = $1
ORDER BY t.posted_on DESC, t.id DESC
LIMIT $2;
