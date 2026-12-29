-- name: UpsertOrder :one
-- An order by the shop's own reference. A second import of the same file
-- refreshes what the shop says and leaves everything else as it is.
INSERT INTO online_order (id, household_id, source, merchant, order_ref, ordered_on, total_cents, payment_hint)
VALUES (@id, @household_id, @source, @merchant, @order_ref, @ordered_on, @total_cents, @payment_hint)
ON CONFLICT (household_id, merchant, order_ref) DO UPDATE
    SET ordered_on = EXCLUDED.ordered_on, total_cents = EXCLUDED.total_cents, payment_hint = EXCLUDED.payment_hint
RETURNING id, (xmax = 0) AS inserted;

-- name: UpsertOrderItems :exec
-- Items are keyed by position; see the category rule below.
INSERT INTO online_order_item (id, order_id, position, name, quantity, total_cents, shipment, shipped_on, category_id)
SELECT unnest(@ids::uuid[]), @order_id, unnest(@positions::int[]), unnest(@names::text[]), unnest(@quantities::int[]),
       unnest(@totals::bigint[]), unnest(@shipments::text[]), NULLIF(unnest(@shipped_ons::date[]), '0001-01-01'::date),
       NULLIF(unnest(@category_ids::uuid[]), '00000000-0000-0000-0000-000000000000'::uuid)
ON CONFLICT (order_id, position) DO UPDATE
    SET name = EXCLUDED.name, quantity = EXCLUDED.quantity, total_cents = EXCLUDED.total_cents,
        shipment = EXCLUDED.shipment, shipped_on = EXCLUDED.shipped_on,
        -- A category sent now wins. Without one, the old choice survives only for the same item: a
        -- re-import that reorders or drops rows must not hand a category to a different item.
        category_id = COALESCE(EXCLUDED.category_id,
            CASE WHEN online_order_item.name = EXCLUDED.name THEN online_order_item.category_id END);

-- name: DeleteOrderItemsFrom :exec
DELETE FROM online_order_item WHERE order_id = @order_id AND position >= @from_position;

-- name: ListOrdersPage :many
SELECT id, source, merchant, order_ref, ordered_on, total_cents, payment_hint
FROM online_order
WHERE household_id = @household_id
  AND (@q::text = '' OR position(lower(@q::text) in lower(merchant || ' ' || order_ref || ' ' ||
        COALESCE((SELECT string_agg(i.name, ' ') FROM online_order_item i WHERE i.order_id = online_order.id), ''))) > 0)
  AND (NOT @has_cursor::boolean OR (ordered_on, id) < (@cursor_day::date, @cursor_id::uuid))
ORDER BY ordered_on DESC, id DESC
LIMIT @page_size;

-- name: ListOrdersByIDs :many
SELECT id, source, merchant, order_ref, ordered_on, total_cents, payment_hint
FROM online_order WHERE household_id = @household_id AND id = ANY(@ids::uuid[]);

-- name: ListOrderItems :many
SELECT i.id, i.order_id, i.position, i.name, i.quantity, i.total_cents, i.shipment, i.shipped_on, i.category_id
FROM online_order_item i JOIN online_order o ON o.id = i.order_id
WHERE o.household_id = @household_id AND i.order_id = ANY(@order_ids::uuid[])
ORDER BY i.order_id, i.position;

-- name: ListOrdersForMatch :many
SELECT id, source, merchant, ordered_on, total_cents, refund FROM online_order WHERE household_id = $1;

-- name: ListShipmentTotals :many
-- What each shipment of each order adds up to; items without a shipment are left out.
SELECT i.order_id, i.shipment, sum(i.total_cents)::bigint AS total_cents, max(i.shipped_on)::date AS shipped_on
FROM online_order_item i JOIN online_order o ON o.id = i.order_id
WHERE o.household_id = $1 AND i.shipment <> ''
GROUP BY i.order_id, i.shipment;

-- name: ListShopCharges :many
-- Debits that look like an online shop's charge, and refunds from one. Merchant
-- keys are compared without spaces and in lower case.
SELECT t.id, t.posted_on, t.amount_cents, replace(lower(m.key), ' ', '')::text AS shop
FROM txn t JOIN merchant m ON m.id = t.merchant_id
WHERE t.household_id = @household_id AND ((t.amount_cents < 0 AND t.kind = 'spend') OR (t.amount_cents > 0 AND t.kind = 'refund'))
  AND EXISTS (SELECT 1 FROM unnest(@shops::text[]) s WHERE s <> '' AND position(s in replace(lower(m.key), ' ', '')) > 0)
  AND t.id > @after
ORDER BY t.id
LIMIT @page_size;

-- name: ListOrderChargeIDs :many
-- Charges for the screen, newest first. open: a shop's charge nothing confirmed
-- explains. matched: has a confirmed order. all: either.
SELECT t.id, t.posted_on
FROM txn t JOIN merchant m ON m.id = t.merchant_id
WHERE t.household_id = @household_id AND t.amount_cents < 0
  AND (
    (@state::text <> 'matched' AND t.kind = 'spend'
       AND EXISTS (SELECT 1 FROM unnest(@shops::text[]) s WHERE s <> '' AND position(s in replace(lower(m.key), ' ', '')) > 0)
       AND (@state::text = 'all' OR NOT EXISTS (SELECT 1 FROM order_match x WHERE x.txn_id = t.id AND x.status = 'confirmed')))
    OR (@state::text <> 'open' AND EXISTS (SELECT 1 FROM order_match x WHERE x.txn_id = t.id AND x.status = 'confirmed'))
  )
  AND (NOT @has_cursor::boolean OR (t.posted_on, t.id) < (@cursor_day::date, @cursor_id::uuid))
ORDER BY t.posted_on DESC, t.id DESC
LIMIT @page_size;

-- name: ListMatchesForTxns :many
-- Live matches (not rejected) of some charges.
SELECT id, txn_id, order_id, shipment, source, status
FROM order_match
WHERE household_id = @household_id AND txn_id = ANY(@txn_ids::uuid[]) AND status <> 'rejected'
ORDER BY txn_id, status, created_at, id;

-- name: ListMatchesForOrders :many
SELECT id, txn_id, order_id, shipment, source, status
FROM order_match
WHERE household_id = @household_id AND order_id = ANY(@order_ids::uuid[]) AND status <> 'rejected'
ORDER BY order_id, created_at, id;

-- name: ListHouseholdOrderMatches :many
SELECT id, txn_id, order_id, shipment, source, status FROM order_match WHERE household_id = $1;

-- name: InsertSuggestedMatch :execrows
-- A proposal. A pair that exists in any state, rejected included, is never touched.
INSERT INTO order_match (id, household_id, txn_id, order_id, shipment, source, status)
VALUES (@id, @household_id, @txn_id, @order_id, @shipment, @source, 'suggested')
ON CONFLICT (txn_id, order_id, shipment) DO NOTHING;

-- name: ProposeMatch :one
-- A proposal from outside the matcher. A pair that exists in any state is left as it is.
INSERT INTO order_match (id, household_id, txn_id, order_id, shipment, source, status)
VALUES (@id, @household_id, @txn_id, @order_id, @shipment, @source, 'suggested')
ON CONFLICT (txn_id, order_id, shipment) DO UPDATE SET source = order_match.source
RETURNING id;

-- name: DeleteSuggestedMatches :execrows
DELETE FROM order_match WHERE household_id = @household_id AND status = 'suggested' AND id = ANY(@ids::uuid[]);

-- name: MatchTxn :one
-- The charge of a match, read without a lock: Decide takes the charge's lock before the match's.
SELECT txn_id FROM order_match WHERE id = $1 AND household_id = $2;

-- name: LockMatch :one
SELECT id, txn_id, order_id, shipment, source, status FROM order_match WHERE id = $1 AND household_id = $2 FOR UPDATE;

-- name: UpsertUserMatch :one
-- The user picked this order for this charge. An earlier proposal or rejection of the pair is reused.
INSERT INTO order_match (id, household_id, txn_id, order_id, shipment, source, status)
VALUES (@id, @household_id, @txn_id, @order_id, @shipment, 'user', 'suggested')
ON CONFLICT (txn_id, order_id, shipment) DO UPDATE SET source = 'user'
RETURNING id;

-- name: SetMatchStatus :exec
UPDATE order_match SET status = $3 WHERE id = $1 AND household_id = $2;

-- name: ConfirmedMatchConflicts :one
-- Other confirmed matches that use this charge, or this order's shipment
-- (an order-level match, shipment '', uses all of it).
SELECT count(*) FROM order_match
WHERE household_id = @household_id AND status = 'confirmed' AND id <> @skip_id
  AND (txn_id = @txn_id OR (order_id = @order_id AND (@shipment::text = '' OR shipment = '' OR shipment = @shipment::text)));

-- name: DeleteCompetingSuggestions :exec
-- After a confirmation: other proposals for the same charge, and proposals of the
-- same part of the order for other charges, go.
DELETE FROM order_match
WHERE household_id = @household_id AND status = 'suggested' AND id <> @skip_id
  AND (txn_id = @txn_id OR (order_id = @order_id AND (@shipment::text = '' OR shipment = '' OR shipment = @shipment::text)));

-- name: LockOrder :one
SELECT id, merchant, total_cents, refund FROM online_order WHERE id = $1 AND household_id = $2 FOR SHARE;

-- name: CountCategories :one
SELECT count(*) FROM category WHERE household_id = @household_id AND id = ANY(@ids::uuid[]) AND kind = 'spend' AND archived_at IS NULL;

-- name: SetOrderItemCategory :execrows
UPDATE online_order_item i SET category_id = @category_id
FROM online_order o
WHERE i.id = @id AND i.order_id = o.id AND o.id = @order_id AND o.household_id = @household_id;

-- name: CountTxnSplitsBySource :many
SELECT s.source, count(*)::int AS n FROM txn_split s WHERE s.txn_id = $1 GROUP BY s.source;

-- name: DeleteOrderSplits :exec
DELETE FROM txn_split s USING txn t WHERE s.txn_id = t.id AND t.id = $1 AND t.household_id = $2 AND s.source IN ('order', 'estimate');

-- name: RestoreReviewAfterUndo :exec
-- Undoing a split puts an uncategorised charge back in Review: confirming had marked it reviewed.
UPDATE txn t SET review = 'unsure', reviewed_at = NULL, updated_at = now()
WHERE t.id = $1 AND t.household_id = $2 AND t.category_id IS NULL AND (t.kind IN ('spend', 'fee') AND t.amount_cents < 0 OR t.kind = 'refund' AND t.amount_cents > 0)
  AND t.review IS NULL AND NOT EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id);

-- name: ReleaseOrderMatchIfSplit :exec
-- The user replaced or removed the parts an order wrote: the order no longer explains the charge.
-- A receipt's pair is kept as rejected: receipts split by themselves, and must not do this one again.
WITH m AS (
    SELECT x.id, o.source FROM order_match x JOIN online_order o ON o.id = x.order_id
    WHERE x.txn_id = $1 AND x.household_id = $2 AND x.status = 'confirmed'
      AND EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = x.txn_id AND s.source = 'order')
), gone AS (
    DELETE FROM order_match USING m WHERE order_match.id = m.id AND m.source <> 'receipt'
)
UPDATE order_match SET status = 'rejected' FROM m WHERE order_match.id = m.id AND m.source = 'receipt';

-- name: ReleaseOrderMatches :exec
-- A charge that stops being a purchase is explained by no order.
DELETE FROM order_match WHERE txn_id = $1 AND household_id = $2 AND status = 'confirmed';

-- name: InsertOrderSplits :exec
INSERT INTO txn_split (id, txn_id, amount_cents, category_id, person_id, label, source)
SELECT unnest(@ids::uuid[]), @txn_id, unnest(@amounts::bigint[]),
       NULLIF(unnest(@category_ids::uuid[]), '00000000-0000-0000-0000-000000000000'::uuid),
       NULL, unnest(@labels::text[]), 'order';

-- name: SetTxnCategoryFromOrder :exec
-- The user chose one category for the whole charge.
UPDATE txn SET category_id = $3, category_source = 'user', rule_id = NULL, review = NULL, reviewed_at = now(), updated_at = now()
WHERE id = $1 AND household_id = $2;

-- name: MarkTxnReviewedByOrder :exec
UPDATE txn SET review = NULL, reviewed_at = now(), updated_at = now() WHERE id = $1 AND household_id = $2;

-- name: LockChargeTxn :one
SELECT t.id, t.amount_cents, t.kind, t.category_id FROM txn t WHERE t.id = $1 AND t.household_id = $2 FOR UPDATE;

-- name: TxnInHousehold :one
SELECT count(*) FROM txn WHERE id = $1 AND household_id = $2;

-- name: ConfirmedMatchTxns :many
-- The charges an order explains.
SELECT txn_id FROM order_match WHERE order_id = $1 AND household_id = $2 AND status = 'confirmed';

-- name: DeleteOrder :execrows
-- Items and matches go with it (cascade).
DELETE FROM online_order WHERE id = $1 AND household_id = $2;

-- name: EstimateHistory :many
-- What the household's accepted receipts say each shop's money went to: per shop name
-- and category, tax included. Items without a category say nothing and are left out.
SELECT o.merchant, i.category_id::uuid AS category_id, sum(i.total_cents)::bigint AS total_cents
FROM online_order o JOIN online_order_item i ON i.order_id = o.id
WHERE o.household_id = @household_id AND o.source = 'receipt' AND NOT o.refund
  AND o.ordered_on >= @since::date AND i.category_id IS NOT NULL AND i.total_cents > 0
GROUP BY o.merchant, i.category_id;

-- name: EstimateReceiptCounts :many
SELECT o.merchant, count(*)::int AS receipts
FROM online_order o
WHERE o.household_id = @household_id AND o.source = 'receipt' AND NOT o.refund AND o.ordered_on >= @since::date
GROUP BY o.merchant;

-- name: ListEstimateCandidates :many
-- Charges at the given shops that nothing explains yet: no part a person or a receipt
-- made, no category a person chose, no live match, not declined.
SELECT t.id, t.amount_cents, replace(lower(m.key), ' ', '')::text AS shop,
       EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id AND s.source = 'estimate') AS estimated
FROM txn t JOIN merchant m ON m.id = t.merchant_id
WHERE t.household_id = @household_id
  AND ((t.amount_cents < 0 AND t.kind = 'spend') OR (t.amount_cents > 0 AND t.kind = 'refund'))
  AND NOT t.estimate_declined AND t.category_source IS DISTINCT FROM 'user'
  AND abs(t.amount_cents) >= @min_cents::bigint
  AND NOT EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id AND s.source <> 'estimate')
  AND NOT EXISTS (SELECT 1 FROM order_match x WHERE x.txn_id = t.id AND x.status IN ('suggested', 'confirmed'))
  AND EXISTS (SELECT 1 FROM unnest(@shops::text[]) s WHERE s <> '' AND position(s in replace(lower(m.key), ' ', '')) > 0)
  AND t.id > @after
ORDER BY t.id
LIMIT @page_size;

-- name: ListEstimatedTxns :many
SELECT DISTINCT s.txn_id FROM txn_split s JOIN txn t ON t.id = s.txn_id
WHERE t.household_id = $1 AND s.source = 'estimate';

-- name: LockTxnForEstimate :one
-- Re-reads, under the row lock, what makes a charge eligible.
SELECT t.id, t.amount_cents,
       COALESCE(t.estimate_declined OR t.category_source IS NOT DISTINCT FROM 'user'
        OR EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id AND s.source <> 'estimate'), false)::boolean AS blocked
FROM txn t WHERE t.id = $1 AND t.household_id = $2 FOR UPDATE;

-- name: DeleteEstimateSplits :exec
DELETE FROM txn_split s USING txn t WHERE s.txn_id = t.id AND t.id = $1 AND t.household_id = $2 AND s.source = 'estimate';

-- name: InsertEstimateSplits :exec
INSERT INTO txn_split (id, txn_id, amount_cents, category_id, person_id, label, source)
SELECT unnest(@ids::uuid[]), @txn_id, unnest(@amounts::bigint[]), unnest(@category_ids::uuid[]),
       NULL, unnest(@labels::text[]), 'estimate';

-- name: DeclineEstimate :exec
UPDATE txn SET estimate_declined = true WHERE id = $1 AND household_id = $2;
