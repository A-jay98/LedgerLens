-- Places: merchants the user names, groups and categorises.
-- Every query filters on household_id.

-- name: PlacesList :many
-- Merchants with at least one transaction. filter: unnamed, named or all. A
-- merchant_id narrows it to one. Unnamed lists only merchants with spending: payments,
-- transfers and incoming money have no place to name. category_id is the latest transaction's.
SELECT m.id, m.display_name, m.user_named,
       count(t.id)::int AS txn_count,
       COALESCE(sum(-t.amount_cents) FILTER (WHERE t.kind = 'spend'), 0)::bigint AS spent_cents,
       max(t.posted_on)::date AS last_on,
       (SELECT x.description FROM txn x WHERE x.merchant_id = m.id AND x.household_id = m.household_id
        ORDER BY x.posted_on DESC, x.id DESC LIMIT 1)::text AS sample,
       (SELECT x.category_id FROM txn x WHERE x.merchant_id = m.id AND x.household_id = m.household_id
        ORDER BY x.posted_on DESC, x.id DESC LIMIT 1) AS category_id,
       (SELECT count(*) FROM merchant_alias a WHERE a.merchant_id = m.id)::int AS alias_count
FROM merchant m
JOIN txn t ON t.merchant_id = m.id AND t.household_id = m.household_id
WHERE m.household_id = sqlc.arg(household_id)
  AND (sqlc.narg(merchant_id)::uuid IS NULL OR m.id = sqlc.narg(merchant_id)::uuid)
  AND (sqlc.arg(filter)::text = 'all'
       OR (sqlc.arg(filter)::text = 'unnamed' AND NOT m.user_named)
       OR (sqlc.arg(filter)::text = 'named' AND m.user_named))
  AND (sqlc.arg(q)::text = '' OR position(lower(sqlc.arg(q)::text) in lower(m.display_name || ' ' || m.key)) > 0)
GROUP BY m.id
HAVING sqlc.arg(filter)::text <> 'unnamed' OR bool_or(t.kind = 'spend')
ORDER BY spent_cents DESC, txn_count DESC, m.id
LIMIT sqlc.arg(max_rows)::int;

-- name: PlaceLock :one
SELECT id, key, display_name, user_named FROM merchant
WHERE id = $1 AND household_id = $2 FOR UPDATE;

-- name: PlaceFindByName :one
-- Another merchant already called this (any case), a named one first.
SELECT id, key, display_name, user_named FROM merchant
WHERE household_id = $1 AND id <> $2 AND lower(display_name) = lower($3)
ORDER BY user_named DESC, created_at, id
LIMIT 1 FOR UPDATE;

-- name: PlaceRename :exec
-- A name the user typed is never sent to an LLM: the merchant counts as asked.
UPDATE merchant SET display_name = $3, user_named = true, suggested_at = COALESCE(suggested_at, now())
WHERE id = $1 AND household_id = $2;

-- name: PlaceMoveTxns :exec
UPDATE txn SET merchant_id = @to_id WHERE merchant_id = @from_id AND household_id = @household_id;

-- name: PlaceMoveAliases :exec
UPDATE merchant_alias SET merchant_id = @to_id WHERE merchant_id = @from_id AND household_id = @household_id;

-- name: PlaceAddAlias :exec
INSERT INTO merchant_alias (household_id, key, merchant_id) VALUES ($1, $2, $3)
ON CONFLICT (household_id, key) DO UPDATE SET merchant_id = EXCLUDED.merchant_id;

-- name: PlaceCarrySeriesState :exec
-- A series both merchants had (same account and cadence, amounts within a fifth): the kept one
-- takes what the user decided on the other. A cancellation only counts if the other series ran
-- at least as late, or the next run would bring the kept one back or cancel one still charging.
-- variant is only a number within one merchant, so it is not compared.
UPDATE recurring_series k SET
    status = CASE WHEN k.status IN ('active', 'ended') AND (r.status = 'dismissed' OR (r.status = 'cancelled' AND r.last_on >= k.last_on))
                  THEN r.status ELSE k.status END,
    kind = CASE WHEN r.kind_source = 'user' AND k.kind_source = 'auto' THEN r.kind ELSE k.kind END,
    kind_source = CASE WHEN r.kind_source = 'user' THEN 'user' ELSE k.kind_source END,
    last_on = GREATEST(k.last_on, r.last_on)
FROM recurring_series r
WHERE r.household_id = @household_id AND r.merchant_id = @from_id AND k.household_id = @household_id AND k.merchant_id = @to_id
  AND k.account_id = r.account_id AND k.cadence = r.cadence
  AND abs(k.last_cents - r.last_cents) * 5 <= greatest(abs(k.last_cents), abs(r.last_cents));

-- name: PlaceMoveUserSeries :exec
-- A series only the merged merchant had, and the user dismissed, cancelled or re-kinded, moves
-- over instead of being rebuilt from scratch as an active one.
UPDATE recurring_series r SET merchant_id = @to_id
WHERE r.household_id = @household_id AND r.merchant_id = @from_id
  AND (r.status IN ('cancelled', 'dismissed') OR r.kind_source = 'user')
  AND NOT EXISTS (SELECT 1 FROM recurring_series k WHERE k.household_id = @household_id AND k.merchant_id = @to_id
                  AND k.account_id = r.account_id AND k.cadence = r.cadence AND k.variant = r.variant);

-- name: PlaceDeleteMerchant :exec
-- Cascades the merchant's remaining recurring series (rebuilt by the pipeline) and aliases.
DELETE FROM merchant WHERE id = $1 AND household_id = $2;

-- name: PlaceMoveRules :exec
-- Rules on the merged merchant's key now name the kept one, except a plain user
-- rule when the kept merchant already has its own.
UPDATE rule SET pattern = @to_key
WHERE rule.household_id = @household_id AND rule.match_type = 'merchant' AND rule.pattern = @from_key
  AND NOT (rule.source = 'user' AND rule.account_id IS NULL AND rule.account_kind IS NULL AND rule.direction IS NULL
           AND rule.min_abs_cents IS NULL AND rule.max_abs_cents IS NULL
           AND EXISTS (SELECT 1 FROM rule k WHERE k.household_id = rule.household_id AND k.source = 'user'
                       AND k.match_type = 'merchant' AND k.pattern = @to_key AND k.account_id IS NULL
                       AND k.account_kind IS NULL AND k.direction IS NULL
                       AND k.min_abs_cents IS NULL AND k.max_abs_cents IS NULL));

-- name: PlaceDeleteRules :exec
DELETE FROM rule WHERE household_id = @household_id AND match_type = 'merchant' AND pattern = @key;

-- name: PlaceAliases :many
SELECT key, merchant_id FROM merchant_alias WHERE household_id = $1 AND key = ANY(@keys::text[]);

-- name: PlaceAliasTarget :one
-- The key of the merchant a folded descriptor now belongs to.
SELECT m.key FROM merchant_alias a JOIN merchant m ON m.id = a.merchant_id
WHERE a.household_id = $1 AND a.key = $2;

-- name: PlaceHouseholdLock :exec
-- Serialises naming and merging with an import's merchant upsert (same key as inSetupTx "place").
SELECT pg_advisory_xact_lock(hashtextextended('place:' || sqlc.arg(household_id)::uuid::text, 0));

-- name: PlaceGet :one
-- A merchant with no transactions (its imports were discarded) is not in PlacesList.
SELECT id, display_name, user_named FROM merchant WHERE id = $1 AND household_id = $2;
