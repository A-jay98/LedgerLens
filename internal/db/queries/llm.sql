-- name: LlmPendingMerchants :many
-- Merchants never asked about that have outgoing spending without a category.
-- Incoming money, transfers and card payments are never candidates (their
-- descriptors can hold people's names), and neither is anything whose key
-- matches the person-to-person pattern passed as skip_pattern.
SELECT m.id, m.display_name
FROM merchant AS m
WHERE m.household_id = sqlc.arg(household_id)
  AND m.suggested_at IS NULL AND NOT m.user_named
  AND m.key !~* sqlc.arg(skip_pattern)::text
  AND EXISTS (
      SELECT 1 FROM txn AS t
      WHERE t.merchant_id = m.id AND t.household_id = m.household_id
        AND t.kind = 'spend' AND t.amount_cents < 0 AND t.category_id IS NULL
        AND t.description !~* sqlc.arg(skip_pattern)::text)
ORDER BY m.created_at, m.id
LIMIT sqlc.arg(max_rows)::int;

-- name: LlmCountPendingMerchants :one
SELECT count(*)::int FROM merchant AS m
WHERE m.suggested_at IS NULL AND NOT m.user_named
  AND m.key !~* sqlc.arg(skip_pattern)::text
  AND EXISTS (
      SELECT 1 FROM txn AS t
      WHERE t.merchant_id = m.id AND t.household_id = m.household_id
        AND t.kind = 'spend' AND t.amount_cents < 0 AND t.category_id IS NULL
        AND t.description !~* sqlc.arg(skip_pattern)::text);

-- name: LlmSuggestCategories :many
-- Spending categories the model may choose from.
SELECT id, parent_id, name FROM category
WHERE household_id = $1 AND kind = 'spend' AND archived_at IS NULL
ORDER BY sort, name, id;

-- name: LlmSetSuggestion :execrows
-- One answer per merchant, final: suggested_at is set whether or not the
-- model named a category. household_id keeps a stray id from another
-- household out.
UPDATE merchant SET
    suggested_category_id = sqlc.narg(category_id),
    suggested_confidence  = sqlc.narg(confidence),
    suggested_at          = sqlc.arg(at)
WHERE id = sqlc.arg(id) AND household_id = sqlc.arg(household_id) AND suggested_at IS NULL;

-- name: LlmInsertCall :exec
INSERT INTO llm_call (time, provider, model, purpose, items, input_tokens, output_tokens, duration_ms, error)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: LlmCallsSince :one
SELECT count(*)::int FROM llm_call WHERE time >= $1;

-- name: LlmUsageSince :one
SELECT count(*)::int AS calls,
       count(*) FILTER (WHERE error <> '')::int AS failed,
       COALESCE(sum(items) FILTER (WHERE error = '' AND purpose = 'suggest'), 0)::int AS merchants,
       COALESCE(sum(input_tokens), 0)::int AS input_tokens,
       COALESCE(sum(output_tokens), 0)::int AS output_tokens
FROM llm_call WHERE time >= $1;

-- name: LlmRecentErrors :many
SELECT time, provider, error FROM llm_call WHERE error <> '' ORDER BY time DESC, id DESC LIMIT 10;

-- name: LlmLastOutcome :one
-- When a real request last worked and last failed, so Admin can say suggestions are failing.
SELECT max(time) FILTER (WHERE error = '') AS last_ok, max(time) FILTER (WHERE error <> '') AS last_error
FROM llm_call WHERE time >= $1;

-- name: DeleteLlmCallsBefore :execrows
DELETE FROM llm_call
WHERE id IN (
    SELECT c.id FROM llm_call AS c
    WHERE c.time < sqlc.arg(before)::timestamptz
    ORDER BY c.id
    LIMIT sqlc.arg(batch_size)::int
);

-- name: LlmReopenUnmatched :execrows
-- Merchants the model was asked about and found no category for, that still
-- have uncategorised outgoing spending, become askable again (a fitting
-- category may exist now). The same filters as LlmPendingMerchants apply, so
-- nothing that was never sendable becomes sendable.
UPDATE merchant AS m SET suggested_at = NULL, suggested_confidence = NULL
WHERE m.household_id = sqlc.arg(household_id)
  AND m.suggested_at IS NOT NULL AND m.suggested_category_id IS NULL AND NOT m.user_named
  AND m.key !~* sqlc.arg(skip_pattern)::text
  AND EXISTS (
      SELECT 1 FROM txn AS t
      WHERE t.merchant_id = m.id AND t.household_id = m.household_id
        AND t.kind = 'spend' AND t.amount_cents < 0 AND t.category_id IS NULL
        AND t.description !~* sqlc.arg(skip_pattern)::text);
