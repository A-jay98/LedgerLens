-- name: InsertReceipt :one
-- No row when the household has this file already.
INSERT INTO receipt (id, household_id, sha256, uploaded_by, txn_id)
VALUES (@id, @household_id, @sha256, @uploaded_by, @txn_id)
ON CONFLICT (household_id, sha256) DO NOTHING
RETURNING id;

-- name: LockReceiptByFile :one
-- stuck: its job is long gone (it may take 10 minutes) but it never got an answer.
SELECT r.id, r.status, (r.status = 'reading' AND r.created_at < now() - interval '15 minutes')::boolean AS stuck,
    EXISTS (SELECT 1 FROM order_match m WHERE m.order_id = r.order_id AND m.status = 'confirmed') AS matched
FROM receipt r WHERE r.household_id = $1 AND r.sha256 = $2 FOR UPDATE;

-- name: RequeueReceipt :exec
UPDATE receipt SET status = 'reading', problem = '' WHERE id = $1 AND household_id = $2;

-- name: FailReceipt :exec
UPDATE receipt SET status = 'failed', problem = $3 WHERE id = $1 AND household_id = $2 AND status = 'reading';

-- name: SetReceiptTxn :exec
-- A person says which charge a receipt is for. An accepted one is looked at again.
UPDATE receipt SET txn_id = $3, status = CASE status WHEN 'done' THEN 'check' ELSE status END WHERE id = $1 AND household_id = $2;

-- name: GetReceipt :one
SELECT id, household_id, sha256, page_ref, uploaded_by, status, problem, merchant, purchased_on, tax_cents, total_cents, tax_by_code, refund, txn_id, order_id, created_at
FROM receipt WHERE id = $1 AND household_id = $2;

-- name: LockReceipt :one
SELECT id, household_id, sha256, page_ref, uploaded_by, status, problem, merchant, purchased_on, tax_cents, total_cents, tax_by_code, refund, txn_id, order_id, created_at
FROM receipt WHERE id = $1 AND household_id = $2 FOR UPDATE;

-- name: ListReceipts :many
-- only_open: those that need a person. An accepted one does when nothing was split and a charge it
-- could belong to is there (see ListReceiptCandidates): its name was too different to be sure.
SELECT id, household_id, sha256, page_ref, uploaded_by, status, problem, merchant, purchased_on, tax_cents, total_cents, tax_by_code, refund, txn_id, order_id, created_at
FROM receipt r WHERE r.household_id = @household_id
  AND (NOT @only_open::boolean OR r.status <> 'done'
    OR NOT EXISTS (SELECT 1 FROM order_match m WHERE m.order_id = r.order_id AND m.status = 'confirmed')
    AND EXISTS (SELECT 1 FROM txn t WHERE t.household_id = r.household_id
      AND t.amount_cents = CASE WHEN r.refund THEN r.total_cents ELSE -r.total_cents END
      AND t.kind NOT IN ('transfer', 'card_payment')
      AND t.posted_on BETWEEN r.purchased_on - 3 AND r.purchased_on + 14
      AND NOT EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id AND s.source = 'user')
      AND NOT EXISTS (SELECT 1 FROM order_match m WHERE m.txn_id = t.id
        AND (m.status = 'confirmed' OR m.status = 'rejected' AND m.order_id = r.order_id))))
ORDER BY created_at DESC, id DESC LIMIT @page_size;

-- name: ListReceiptItems :many
SELECT id, receipt_id, position, code, name, quantity, price_cents, discount_cents, tax_code, tax_cents, unsure, top, bottom, category_id, category_source FROM receipt_item WHERE receipt_id = ANY(@receipt_ids::uuid[]) ORDER BY receipt_id, position;

-- name: SaveReceipt :exec
UPDATE receipt SET status = @status, problem = @problem, page_ref = @page_ref, merchant = @merchant, purchased_on = @purchased_on,
    tax_cents = @tax_cents, total_cents = @total_cents, tax_by_code = @tax_by_code, refund = @refund,
    txn_id = @txn_id, order_id = @order_id
WHERE id = @id AND household_id = @household_id;

-- name: DeleteReceiptItems :exec
DELETE FROM receipt_item WHERE receipt_id = $1;

-- name: InsertReceiptItem :batchexec
INSERT INTO receipt_item (id, receipt_id, position, code, name, quantity, price_cents, discount_cents, tax_code, tax_cents,
    unsure, top, bottom, category_id, category_source)
VALUES (@id, @receipt_id, @position, @code, @name, @quantity, @price_cents, @discount_cents, @tax_code, @tax_cents,
    @unsure, @top, @bottom, @category_id, @category_source);

-- name: DeleteReceipt :exec
DELETE FROM receipt WHERE id = $1 AND household_id = $2;

-- name: BlobInUse :one
-- Whether any household's receipt or statement still needs a stored file: blobs are shared by content.
SELECT EXISTS (SELECT 1 FROM receipt r WHERE r.sha256 = @ref::text OR r.page_ref = @ref::text)
    OR EXISTS (SELECT 1 FROM statement_file f WHERE f.sha256 = @ref::text);

-- name: ListItemCategories :many
-- What the household said about these items, at this shop first.
SELECT c.shop, c.item_key, c.category_id FROM receipt_item_category c
JOIN category k ON k.id = c.category_id AND k.archived_at IS NULL AND k.kind = 'spend'
WHERE c.household_id = @household_id AND c.item_key = ANY(@keys::text[])
ORDER BY (c.shop = @shop::text) DESC, c.updated_at DESC;

-- name: LearnItemCategories :exec
INSERT INTO receipt_item_category (household_id, shop, item_key, category_id)
SELECT @household_id, @shop, unnest(@keys::text[]), unnest(@category_ids::uuid[])
ON CONFLICT (household_id, shop, item_key) DO UPDATE SET category_id = EXCLUDED.category_id, updated_at = now();

-- name: ListCategoryKeys :many
-- The built-in spending categories this household still uses.
SELECT id, key::text AS key FROM category
WHERE household_id = $1 AND key IS NOT NULL AND kind = 'spend' AND archived_at IS NULL;

-- name: UpdateReceiptOrder :execrows
-- Before the order is written again: its shop may have been corrected, and orders are found by shop and reference.
UPDATE online_order SET merchant = @merchant, ordered_on = @ordered_on, total_cents = @total_cents, refund = @refund
WHERE id = @id AND household_id = @household_id;

-- name: SetOrderRefund :exec
UPDATE online_order SET refund = $3 WHERE id = $1 AND household_id = $2;

-- name: ReceiptOrderMatch :one
-- The charge an accepted receipt explains.
SELECT id, txn_id FROM order_match WHERE order_id = $1 AND household_id = $2 AND status = 'confirmed';

-- name: ListReceiptCandidates :many
-- Charges a receipt may belong to: the same amount within a few days, at any shop, not explained yet.
SELECT t.id FROM txn t
WHERE t.household_id = @household_id AND t.amount_cents = @amount_cents
  AND t.kind NOT IN ('transfer', 'card_payment')
  AND t.posted_on BETWEEN @first_day::date AND @last_day::date
  AND NOT EXISTS (SELECT 1 FROM txn_split s WHERE s.txn_id = t.id AND s.source = 'user')
  AND NOT EXISTS (SELECT 1 FROM order_match m WHERE m.txn_id = t.id AND m.status = 'confirmed')
ORDER BY t.posted_on, t.id
LIMIT 5;
