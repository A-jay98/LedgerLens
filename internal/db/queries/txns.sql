-- Transactions API and the categorise step. Every query filters on household_id.

-- name: ListCascadeHolders :many
SELECT ah.account_id, ah.person_id, ah.role, ah.card_last4, ah.statement_name
FROM account_holder ah
JOIN account a ON a.id = ah.account_id
WHERE a.household_id = $1;

-- name: ListCascadeAccounts :many
SELECT id, kind, default_shared FROM account WHERE household_id = $1;

-- name: ListCascadePage :many
-- The rows the cascade works on, in id order. Rows the user fully decided are
-- skipped. cardholder and kind_hint come back from the staged lines the
-- transaction was committed from (same import, day, amount and descriptor).
SELECT t.id, t.account_id, t.amount_cents, t.description, m.key AS merchant_key,
       m.suggested_category_id, m.suggested_confidence,
       t.kind, t.kind_source, t.category_id, t.category_source, t.person_id, t.person_source, t.shared,
       t.rule_id, t.category_hint, t.review, t.reviewed_at,
       COALESCE(l.cardholder, '')::text AS cardholder, COALESCE(l.holders, 0)::int AS holders,
       COALESCE(l.kind_hint, '')::text AS kind_hint
FROM txn t
JOIN merchant m ON m.id = t.merchant_id
LEFT JOIN LATERAL (
    SELECT min(il.cardholder) AS cardholder, count(DISTINCT il.cardholder) AS holders, min(il.kind_hint) AS kind_hint
    FROM import_line il
    WHERE il.import_id = t.import_id AND il.posted_on = t.posted_on
      AND il.amount_cents = t.amount_cents AND il.description = t.description
) l ON true
WHERE t.household_id = @household_id AND t.id > @after
  AND NOT (t.kind_source = 'user' AND t.category_source IS NOT DISTINCT FROM 'user' AND t.person_source IS NOT DISTINCT FROM 'user')
ORDER BY t.id
LIMIT @page_size;

-- name: ApplyCascade :execrows
-- Writes the cascade's answers. A field whose source is user (or link) keeps
-- its value even if the user changed it after the page was read.
UPDATE txn t SET
    kind            = CASE WHEN t.kind_source IN ('user', 'link') THEN t.kind ELSE u.kind END,
    kind_source     = CASE WHEN t.kind_source IN ('user', 'link') THEN t.kind_source ELSE u.kind_source END,
    category_id     = CASE WHEN t.category_source IN ('user', 'link') THEN t.category_id
                           WHEN (CASE WHEN t.kind_source IN ('user', 'link') THEN t.kind ELSE u.kind END) IN ('transfer', 'card_payment') THEN NULL
                           ELSE u.category_id END,
    category_source = CASE WHEN t.category_source IN ('user', 'link') THEN t.category_source
                           WHEN (CASE WHEN t.kind_source IN ('user', 'link') THEN t.kind ELSE u.kind END) IN ('transfer', 'card_payment') THEN NULL
                           ELSE u.category_source END,
    person_id       = CASE WHEN t.person_source = 'user' THEN t.person_id ELSE u.person_id END,
    shared          = CASE WHEN t.person_source = 'user' THEN t.shared ELSE u.shared END,
    person_source   = CASE WHEN t.person_source = 'user' THEN t.person_source ELSE u.person_source END,
    rule_id         = u.rule_id,
    review          = CASE WHEN t.reviewed_at IS NOT NULL THEN NULL ELSE u.review END,
    updated_at      = now()
FROM (
    SELECT unnest(@ids::uuid[]) AS id,
           unnest(@kinds::text[]) AS kind,
           unnest(@kind_sources::text[]) AS kind_source,
           NULLIF(unnest(@category_ids::uuid[]), '00000000-0000-0000-0000-000000000000'::uuid) AS category_id,
           NULLIF(unnest(@category_sources::text[]), '') AS category_source,
           NULLIF(unnest(@person_ids::uuid[]), '00000000-0000-0000-0000-000000000000'::uuid) AS person_id,
           NULLIF(unnest(@person_sources::text[]), '') AS person_source,
           unnest(@shareds::boolean[]) AS shared,
           NULLIF(unnest(@rule_ids::uuid[]), '00000000-0000-0000-0000-000000000000'::uuid) AS rule_id,
           NULLIF(unnest(@reviews::text[]), '') AS review
) u
WHERE t.id = u.id AND t.household_id = @household_id;

-- name: ListTxns :many
-- One page of transactions, newest first, with what the API shows beside them.
-- Also serves single lookups (ids). Filters left NULL do not apply.
SELECT t.id, t.account_id, t.import_id, t.posted_on, t.txn_on, t.amount_cents, t.description,
       t.merchant_id, m.display_name AS merchant, t.kind, t.category_id, t.category_source,
       t.person_id, t.person_source, t.shared, t.review, t.note,
       m.suggested_category_id, m.suggested_confidence,
       (sqlc.narg('person_id')::uuid IS NOT NULL)::boolean AS has_person_share,
       (CASE WHEN sqlc.narg('person_id')::uuid IS NOT NULL
             THEN (SELECT COALESCE(sum(p.amount_cents), 0) FROM txn_part p WHERE p.txn_id = t.id AND p.person_id = sqlc.narg('person_id')::uuid) ELSE 0 END)::bigint AS person_share_cents
FROM txn t
JOIN merchant m ON m.id = t.merchant_id
WHERE t.household_id = @household_id
  AND (sqlc.narg('ids')::uuid[] IS NULL OR t.id = ANY(sqlc.narg('ids')::uuid[]))
  AND (sqlc.narg('from_date')::date IS NULL OR t.posted_on >= sqlc.narg('from_date')::date)
  AND (sqlc.narg('to_date')::date IS NULL OR t.posted_on <= sqlc.narg('to_date')::date)
  AND (sqlc.narg('q')::text IS NULL
       OR strpos(upper(t.description), upper(sqlc.narg('q')::text)) > 0
       OR strpos(upper(m.display_name), upper(sqlc.narg('q')::text)) > 0)
  AND (sqlc.narg('account_id')::uuid IS NULL OR t.account_id = sqlc.narg('account_id')::uuid)
  AND (sqlc.narg('merchant_id')::uuid IS NULL OR t.merchant_id = sqlc.narg('merchant_id')::uuid)
  AND (sqlc.narg('kind')::text IS NULL OR t.kind = sqlc.narg('kind')::text)
  AND (sqlc.narg('review')::boolean IS NULL OR (t.review IS NOT NULL) = sqlc.narg('review')::boolean)
  AND (sqlc.narg('auto')::boolean IS NULL OR (t.category_source = 'llm' AND t.review IS NULL AND t.reviewed_at IS NULL) = sqlc.narg('auto')::boolean)
  AND (sqlc.narg('category_ids')::uuid[] IS NULL OR
       CASE WHEN EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id)
            THEN EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id AND s.category_id = ANY(sqlc.narg('category_ids')::uuid[]))
            ELSE t.category_id = ANY(sqlc.narg('category_ids')::uuid[]) END)
  AND (sqlc.narg('person_id')::uuid IS NULL OR
       EXISTS (SELECT 1 FROM txn_part p WHERE p.txn_id = t.id AND p.person_id = sqlc.narg('person_id')::uuid))
  AND (NOT sqlc.narg('uncategorised')::boolean OR sqlc.narg('uncategorised')::boolean IS NULL OR
       (t.kind NOT IN ('transfer', 'card_payment') AND
        CASE WHEN EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id)
             THEN EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id AND s.category_id IS NULL)
             ELSE t.category_id IS NULL END))
  AND (sqlc.narg('cursor_date')::date IS NULL OR (t.posted_on, t.id) < (sqlc.narg('cursor_date')::date, sqlc.narg('cursor_id')::uuid))
ORDER BY t.posted_on DESC, t.id DESC
LIMIT @page_size;

-- name: CountTxns :one
-- How many transactions the same filters match, and their amounts' sum.
-- Money moving between the household's own accounts (transfers, card payments)
-- is not spending or income, so it stays out of the sum unless the kind filter
-- asks for it. That keeps this number equal to what Home and Flow add up.
SELECT count(*)::int AS matches,
       COALESCE(sum(CASE WHEN sqlc.narg('person_id')::uuid IS NULL THEN t.amount_cents
                     ELSE (SELECT COALESCE(sum(p.amount_cents), 0) FROM txn_part p WHERE p.txn_id = t.id AND p.person_id = sqlc.narg('person_id')::uuid) END) FILTER (WHERE t.kind NOT IN ('transfer', 'card_payment') OR sqlc.narg('kind')::text IS NOT NULL), 0)::bigint AS sum_cents
FROM txn t
JOIN merchant m ON m.id = t.merchant_id
WHERE t.household_id = @household_id
  AND (sqlc.narg('from_date')::date IS NULL OR t.posted_on >= sqlc.narg('from_date')::date)
  AND (sqlc.narg('to_date')::date IS NULL OR t.posted_on <= sqlc.narg('to_date')::date)
  AND (sqlc.narg('q')::text IS NULL
       OR strpos(upper(t.description), upper(sqlc.narg('q')::text)) > 0
       OR strpos(upper(m.display_name), upper(sqlc.narg('q')::text)) > 0)
  AND (sqlc.narg('account_id')::uuid IS NULL OR t.account_id = sqlc.narg('account_id')::uuid)
  AND (sqlc.narg('merchant_id')::uuid IS NULL OR t.merchant_id = sqlc.narg('merchant_id')::uuid)
  AND (sqlc.narg('kind')::text IS NULL OR t.kind = sqlc.narg('kind')::text)
  AND (sqlc.narg('review')::boolean IS NULL OR (t.review IS NOT NULL) = sqlc.narg('review')::boolean)
  AND (sqlc.narg('auto')::boolean IS NULL OR (t.category_source = 'llm' AND t.review IS NULL AND t.reviewed_at IS NULL) = sqlc.narg('auto')::boolean)
  AND (sqlc.narg('category_ids')::uuid[] IS NULL OR
       CASE WHEN EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id)
            THEN EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id AND s.category_id = ANY(sqlc.narg('category_ids')::uuid[]))
            ELSE t.category_id = ANY(sqlc.narg('category_ids')::uuid[]) END)
  AND (sqlc.narg('person_id')::uuid IS NULL OR
       EXISTS (SELECT 1 FROM txn_part p WHERE p.txn_id = t.id AND p.person_id = sqlc.narg('person_id')::uuid))
  AND (NOT sqlc.narg('uncategorised')::boolean OR sqlc.narg('uncategorised')::boolean IS NULL OR
       (t.kind NOT IN ('transfer', 'card_payment') AND
        CASE WHEN EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id)
             THEN EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id AND s.category_id IS NULL)
             ELSE t.category_id IS NULL END));

-- name: ListTxnSplits :many
SELECT s.id, s.txn_id, s.amount_cents, s.category_id, s.person_id, s.shared, s.label, s.source
FROM txn_split s
JOIN txn t ON t.id = s.txn_id
WHERE t.household_id = @household_id AND s.txn_id = ANY(@txn_ids::uuid[])
ORDER BY s.txn_id, s.id;

-- name: ListTxnLinks :many
-- Links seen from each listed transaction: the other half's id, amount, day,
-- account and descriptor. Rejected links are not shown.
SELECT l.id, l.kind, l.status, o.id AS txn_id, o.amount_cents, o.posted_on, o.account_id, o.description,
       self.id AS self_id
FROM txn_link l
JOIN txn self ON self.id IN (l.from_txn, l.to_txn)
JOIN txn o ON o.id = CASE WHEN self.id = l.from_txn THEN l.to_txn ELSE l.from_txn END
WHERE l.household_id = @household_id AND self.household_id = @household_id AND o.household_id = @household_id
  AND self.id = ANY(@txn_ids::uuid[]) AND l.status <> 'rejected'
ORDER BY self.id, l.created_at, l.id;

-- name: LockTxn :one
SELECT t.id, t.amount_cents, t.kind, t.category_id, t.person_id, t.shared, t.merchant_id, m.key AS merchant_key,
       m.suggested_category_id, m.suggested_confidence, t.category_source
FROM txn t
JOIN merchant m ON m.id = t.merchant_id
WHERE t.id = $1 AND t.household_id = $2
FOR UPDATE OF t;

-- name: UpdateTxnUser :exec
-- The user's choice: given fields become source user and the Review reason goes.
-- A note alone answers nothing, so a note-only change leaves Review as it is.
UPDATE txn SET
    kind            = COALESCE(sqlc.narg('kind')::text, kind),
    kind_source     = CASE WHEN sqlc.narg('kind')::text IS NULL THEN kind_source ELSE 'user' END,
    category_id     = COALESCE(sqlc.narg('category_id')::uuid, category_id),
    category_source = CASE WHEN sqlc.narg('category_id')::uuid IS NULL THEN category_source ELSE 'user' END,
    person_id       = CASE WHEN sqlc.narg('shared')::boolean IS TRUE THEN NULL ELSE COALESCE(sqlc.narg('person_id')::uuid, person_id) END,
    shared          = CASE WHEN sqlc.narg('person_id')::uuid IS NOT NULL THEN false ELSE COALESCE(sqlc.narg('shared')::boolean, shared) END,
    person_source   = CASE WHEN sqlc.narg('person_id')::uuid IS NULL AND sqlc.narg('shared')::boolean IS NOT TRUE THEN person_source ELSE 'user' END,
    note            = COALESCE(sqlc.narg('note')::text, note),
    rule_id         = CASE WHEN sqlc.narg('category_id')::uuid IS NOT NULL OR sqlc.narg('kind')::text IS NOT NULL OR (sqlc.narg('person_id')::uuid IS NOT NULL OR sqlc.narg('shared')::boolean IS TRUE) THEN NULL ELSE rule_id END,
    review          = CASE WHEN sqlc.narg('category_id')::uuid IS NOT NULL OR sqlc.narg('kind')::text IS NOT NULL OR (sqlc.narg('person_id')::uuid IS NOT NULL OR sqlc.narg('shared')::boolean IS TRUE) THEN NULL ELSE review END,
    reviewed_at     = CASE WHEN sqlc.narg('category_id')::uuid IS NOT NULL OR sqlc.narg('kind')::text IS NOT NULL OR (sqlc.narg('person_id')::uuid IS NOT NULL OR sqlc.narg('shared')::boolean IS TRUE) THEN now() ELSE reviewed_at END,
    updated_at      = now()
WHERE id = @id AND household_id = @household_id;

-- name: FindMerchantUserRule :one
-- The plain "this merchant" user rule: no account, direction or amount limits.
SELECT id, set_category_id, set_person_id, set_shared, set_kind
FROM rule
WHERE household_id = $1 AND source = 'user' AND match_type = 'merchant' AND pattern = $2
  AND account_id IS NULL AND account_kind IS NULL AND direction IS NULL
  AND min_abs_cents IS NULL AND max_abs_cents IS NULL
ORDER BY created_at, id
LIMIT 1
FOR UPDATE;

-- name: SetMerchantRuleFields :exec
UPDATE rule SET set_category_id = $3, set_person_id = $4, set_shared = $5, set_kind = $6
WHERE id = $1 AND household_id = $2;

-- name: DeleteTxnSplits :exec
DELETE FROM txn_split s USING txn t WHERE s.txn_id = t.id AND t.id = $1 AND t.household_id = $2;

-- name: InsertTxnSplits :exec
INSERT INTO txn_split (id, txn_id, amount_cents, category_id, person_id, shared, label, source)
SELECT unnest(@ids::uuid[]), @txn_id, unnest(@amounts::bigint[]), NULLIF(unnest(@category_ids::uuid[]), '00000000-0000-0000-0000-000000000000'::uuid),
       NULLIF(unnest(@person_ids::uuid[]), '00000000-0000-0000-0000-000000000000'::uuid), unnest(@shareds::boolean[]), unnest(@labels::text[]), 'user';

-- name: MarkTxnReviewed :exec
UPDATE txn SET review = NULL, reviewed_at = now(), updated_at = now() WHERE id = $1 AND household_id = $2;

-- name: ClearTxnCategory :exec
-- A transfer or card payment has no category.
UPDATE txn SET category_id = NULL, category_source = NULL WHERE id = $1 AND household_id = $2 AND category_source IS DISTINCT FROM 'link';

-- name: LockTxnsForAccept :many
SELECT t.id, t.merchant_id, m.key AS merchant_key, m.suggested_category_id, m.suggested_confidence,
       t.category_id, t.category_source, t.kind
FROM txn t
JOIN merchant m ON m.id = t.merchant_id
WHERE t.household_id = @household_id AND t.id = ANY(@ids::uuid[])
ORDER BY t.id
FOR UPDATE OF t;

-- name: AcceptTxnCategory :exec
UPDATE txn SET category_id = $3, category_source = 'user', rule_id = NULL, review = NULL, reviewed_at = now(), updated_at = now()
WHERE id = $1 AND household_id = $2 AND category_source IS DISTINCT FROM 'user' AND category_source IS DISTINCT FROM 'link';
