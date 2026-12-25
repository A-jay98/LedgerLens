-- name: ListLinkTxns :many
-- Every transaction the link step may look at, in id order.
SELECT t.id, t.account_id, a.kind AS account_kind, t.posted_on, t.amount_cents, t.merchant_id,
       t.kind, t.kind_source, t.category_id, t.category_source, t.person_id, t.person_source,
       EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id) AS split
FROM txn t
JOIN account a ON a.id = t.account_id
WHERE t.household_id = @household_id AND t.id > @after
ORDER BY t.id
LIMIT @page_size;

-- name: ListHouseholdLinks :many
SELECT id, from_txn, to_txn, kind, status FROM txn_link WHERE household_id = $1;

-- name: UpsertLink :exec
-- A found pair. A suggested pair is promoted when it turns out to be unique;
-- a confirmed, auto or rejected one is never changed by the matcher.
INSERT INTO txn_link (id, household_id, from_txn, to_txn, kind, status)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (from_txn, to_txn) DO UPDATE SET status = EXCLUDED.status, kind = EXCLUDED.kind
WHERE txn_link.status = 'suggested' AND EXCLUDED.status = 'auto';

-- name: DeleteSuggestedLinks :execrows
DELETE FROM txn_link WHERE household_id = @household_id AND status = 'suggested' AND id = ANY(@ids::uuid[]);

-- name: LockLink :one
SELECT id, from_txn, to_txn, kind, status FROM txn_link WHERE id = $1 AND household_id = $2 FOR UPDATE;

-- name: LockLinkTxns :many
SELECT t.id, t.account_id, a.kind AS account_kind, t.amount_cents, t.merchant_id, t.kind
FROM txn t JOIN account a ON a.id = t.account_id
WHERE t.household_id = @household_id AND t.id = ANY(@ids::uuid[])
ORDER BY t.id
FOR UPDATE OF t;

-- name: SetLinkStatus :exec
UPDATE txn_link SET status = $3 WHERE id = $1 AND household_id = $2;

-- name: UpsertManualLink :one
-- A link the user made: it becomes confirmed even if the pair was suggested or rejected before.
INSERT INTO txn_link (id, household_id, from_txn, to_txn, kind, status)
VALUES ($1, $2, $3, $4, $5, 'confirmed')
ON CONFLICT (from_txn, to_txn) DO UPDATE SET status = 'confirmed', kind = EXCLUDED.kind
RETURNING id;

-- name: LiveLinkConflicts :one
-- How many other auto or confirmed links already use the refund (from) or,
-- when both is set, either side.
SELECT count(*) FROM txn_link
WHERE household_id = @household_id AND status IN ('auto', 'confirmed') AND id <> @skip_id
  AND (from_txn = ANY(@ids::uuid[]) OR (@both_sides::boolean AND to_txn = ANY(@ids::uuid[])));

-- name: DeleteSuggestedAround :exec
-- After a decision: suggestions that compete for the same transactions go.
DELETE FROM txn_link
WHERE household_id = @household_id AND status = 'suggested' AND id <> @skip_id
  AND (from_txn = ANY(@ids::uuid[]) OR (@both_sides::boolean AND to_txn = ANY(@ids::uuid[])));

-- name: ApplyMoveKind :execrows
-- Both halves of a transfer or card payment take its kind. Without force a
-- kind the user set is left alone; a transfer has no category.
UPDATE txn SET
    kind            = @kind::text,
    kind_source     = 'link',
    category_id     = CASE WHEN @force::boolean OR category_source IS DISTINCT FROM 'user' THEN NULL ELSE category_id END,
    category_source = CASE WHEN @force::boolean OR category_source IS DISTINCT FROM 'user' THEN NULL ELSE category_source END,
    review          = NULL,
    updated_at      = now()
WHERE household_id = @household_id AND id = ANY(@ids::uuid[])
  AND (@force::boolean OR kind_source IS DISTINCT FROM 'user')
  AND (kind <> @kind::text OR kind_source <> 'link' OR category_id IS NOT NULL OR review IS NOT NULL);

-- name: ApplyRefund :execrows
-- The refund follows its purchase: kind refund, the purchase's category and
-- person. Without force, what the user set is left alone. The Review reason
-- goes once a category came from the purchase.
UPDATE txn r SET
    kind            = CASE WHEN @force::boolean OR r.kind_source IS DISTINCT FROM 'user' THEN 'refund' ELSE r.kind END,
    kind_source     = CASE WHEN @force::boolean OR r.kind_source IS DISTINCT FROM 'user' THEN 'link' ELSE r.kind_source END,
    category_id     = CASE WHEN p.category_id IS NOT NULL AND NOT p.split AND (@force::boolean OR r.category_source IS DISTINCT FROM 'user')
                           THEN p.category_id ELSE r.category_id END,
    category_source = CASE WHEN p.category_id IS NOT NULL AND NOT p.split AND (@force::boolean OR r.category_source IS DISTINCT FROM 'user')
                           THEN 'link' ELSE r.category_source END,
    person_id       = CASE WHEN (p.person_id IS NOT NULL OR p.shared) AND r.person_source IS DISTINCT FROM 'user' THEN p.person_id ELSE r.person_id END,
    shared          = CASE WHEN (p.person_id IS NOT NULL OR p.shared) AND r.person_source IS DISTINCT FROM 'user' THEN p.shared ELSE r.shared END,
    person_source   = CASE WHEN (p.person_id IS NOT NULL OR p.shared) AND r.person_source IS DISTINCT FROM 'user'
                           THEN CASE WHEN p.person_source = 'user' THEN 'rule' ELSE p.person_source END ELSE r.person_source END,
    review          = CASE WHEN p.category_id IS NOT NULL AND NOT p.split AND (@force::boolean OR r.category_source IS DISTINCT FROM 'user') THEN NULL ELSE r.review END,
    updated_at      = now()
FROM (
    SELECT t.id, t.category_id, t.person_id, t.shared, t.person_source,
           EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id) AS split
    FROM txn t WHERE t.id = @purchase_id AND t.household_id = @household_id
) p
WHERE r.id = @refund_id AND r.household_id = @household_id
  AND (@force::boolean
       OR (r.kind_source IS DISTINCT FROM 'user' AND (r.kind <> 'refund' OR r.kind_source <> 'link'))
       OR (p.category_id IS NOT NULL AND NOT p.split AND r.category_source IS DISTINCT FROM 'user'
           AND (r.category_id IS DISTINCT FROM p.category_id OR r.category_source IS DISTINCT FROM 'link' OR r.review IS NOT NULL))
       OR ((p.person_id IS NOT NULL OR p.shared) AND r.person_source IS DISTINCT FROM 'user'
           AND (r.person_id IS DISTINCT FROM p.person_id OR r.shared IS DISTINCT FROM p.shared)));

-- name: RevertLinkKinds :many
-- A link was rejected or removed: halves that took their kind or category
-- from it and have no other live link go back to what the sign says. The
-- categorise step then decides the rest.
UPDATE txn t SET
    kind            = CASE WHEN t.kind_source = 'link' THEN CASE WHEN t.amount_cents <= 0 THEN 'spend' WHEN a.kind = 'credit' THEN 'refund' ELSE 'income' END ELSE t.kind END,
    kind_source     = CASE WHEN t.kind_source = 'link' THEN 'default' ELSE t.kind_source END,
    category_id     = CASE WHEN t.category_source = 'link' THEN NULL ELSE t.category_id END,
    category_source = CASE WHEN t.category_source = 'link' THEN NULL ELSE t.category_source END,
    updated_at      = now()
FROM account a
WHERE a.id = t.account_id AND t.household_id = @household_id AND t.id = ANY(@ids::uuid[])
  AND (t.kind_source = 'link' OR t.category_source = 'link')
  AND NOT EXISTS (SELECT 1 FROM txn_link l WHERE l.household_id = t.household_id AND l.status IN ('auto', 'confirmed')
                  AND (l.from_txn = t.id OR l.to_txn = t.id))
RETURNING t.id;

-- name: RefundedAmount :one
-- What the purchase has been credited by other live refund links.
SELECT COALESCE(sum(r.amount_cents), 0)::bigint
FROM txn_link l JOIN txn r ON r.id = l.from_txn
WHERE l.household_id = @household_id AND l.to_txn = @purchase_id AND l.kind = 'refund'
  AND l.status IN ('auto', 'confirmed') AND l.from_txn <> @refund_id;
