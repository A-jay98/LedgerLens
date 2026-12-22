-- Statement files and imports (internal/imports). Every query filters on
-- household_id; ids from a request are only ever matched together with it.

-- name: InsertStatementFile :one
-- Returns no row when the household already has this file.
INSERT INTO statement_file (id, household_id, sha256, filename, media_type, size_bytes, via, uploaded_by)
VALUES (@id, @household_id, @sha256, @filename, @media_type, @size_bytes, @via, @uploaded_by)
ON CONFLICT (household_id, sha256) DO NOTHING
RETURNING id;

-- name: GetStatementFileBySha :one
SELECT id, filename, media_type, size_bytes FROM statement_file
WHERE household_id = @household_id AND sha256 = @sha256;

-- name: InsertImport :one
-- Returns no row when the file already has a live import.
INSERT INTO import (id, household_id, file_id, account_id)
VALUES (@id, @household_id, @file_id, @account_id)
ON CONFLICT (file_id) WHERE status <> 'discarded' DO NOTHING
RETURNING id;

-- name: GetLiveImportIDByFile :one
SELECT id FROM import
WHERE household_id = @household_id AND file_id = @file_id AND status <> 'discarded';

-- name: GetImportView :one
SELECT i.id, i.file_id, i.account_id, i.status, i.problem, i.detail, i.parser_id, i.ocr_used,
       i.period_start, i.period_end, i.opening_cents, i.closing_cents, i.balance_source, i.lines_cents,
       i.gap, i.allow_overlap, i.forced_reason, i.created_at, i.committed_at,
       f.filename, f.sha256, f.via,
       (SELECT count(*) FROM import_line l WHERE l.import_id = i.id)::int AS line_count,
       (SELECT count(*) FROM txn t WHERE t.import_id = i.id)::int AS new_count,
       (SELECT count(*) FROM txn t WHERE t.import_id = i.id AND t.review IS NOT NULL)::int AS review_count
FROM import i JOIN statement_file f ON f.id = i.file_id
WHERE i.household_id = @household_id AND i.id = @id;

-- name: ListImportViews :many
SELECT i.id, i.file_id, i.account_id, i.status, i.problem, i.detail, i.parser_id, i.ocr_used,
       i.period_start, i.period_end, i.opening_cents, i.closing_cents, i.balance_source, i.lines_cents,
       i.gap, i.allow_overlap, i.forced_reason, i.created_at, i.committed_at,
       f.filename, f.sha256, f.via,
       (SELECT count(*) FROM import_line l WHERE l.import_id = i.id)::int AS line_count,
       (SELECT count(*) FROM txn t WHERE t.import_id = i.id)::int AS new_count,
       (SELECT count(*) FROM txn t WHERE t.import_id = i.id AND t.review IS NOT NULL)::int AS review_count
FROM import i JOIN statement_file f ON f.id = i.file_id
WHERE i.household_id = @household_id
  AND (sqlc.narg('account_id')::uuid IS NULL OR i.account_id = sqlc.narg('account_id'))
ORDER BY i.created_at DESC, i.id DESC
LIMIT @max_rows;

-- name: LockImport :one
-- Row lock: every state change takes it, so transitions are serial per import.
SELECT id, household_id, file_id, account_id, status, problem, parser_id, parser_version,
       period_start, period_end, opening_cents, closing_cents, balance_source, lines_cents,
       gap, allow_overlap, forced_by, forced_reason
FROM import WHERE household_id = @household_id AND id = @id FOR UPDATE;

-- name: GetImportFile :one
SELECT f.sha256, f.filename, f.media_type, f.size_bytes
FROM import i JOIN statement_file f ON f.id = i.file_id
WHERE i.household_id = @household_id AND i.id = @id;

-- name: LockAccount :exec
-- Serialises commits to one account, so overlap and duplicate checks see every earlier commit.
SELECT pg_advisory_xact_lock(hashtextextended('import-account:' || @account_id::text, 0));

-- name: GetAccountForImport :one
SELECT id, kind, institution, last4, parser_id, archived_at FROM account
WHERE household_id = @household_id AND id = @id;

-- name: ListAccountsForMatch :many
SELECT id, kind, institution, last4, parser_id FROM account
WHERE household_id = @household_id AND archived_at IS NULL;

-- name: SetAccountParser :exec
UPDATE account SET parser_id = @parser_id, updated_at = now()
WHERE household_id = @household_id AND id = @id AND parser_id = '';

-- name: LatestCommittedBefore :one
-- The committed import that comes before a period: the source of the opening balance.
SELECT id, period_end, closing_cents FROM import
WHERE household_id = @household_id AND account_id = @account_id AND status = 'committed'
  AND id <> @exclude_id AND period_end < @period_start
ORDER BY period_end DESC, committed_at DESC
LIMIT 1;

-- name: ListCommittedPeriods :many
SELECT id, period_start, period_end FROM import
WHERE household_id = @household_id AND account_id = @account_id AND status = 'committed' AND id <> @exclude_id;

-- name: ResetImportLines :exec
DELETE FROM import_line WHERE import_id = @import_id;

-- name: StageImportLines :copyfrom
INSERT INTO import_line (import_id, line_no, posted_on, txn_on, amount_cents, description, cardholder, category_hint, kind_hint)
VALUES (@import_id, @line_no, @posted_on, @txn_on, @amount_cents, @description, @cardholder, @category_hint, @kind_hint);

-- name: ListImportLines :many
SELECT line_no, posted_on, txn_on, amount_cents, description, cardholder, category_hint, kind_hint
FROM import_line WHERE import_id = @import_id ORDER BY line_no;

-- name: FlipImportLines :execrows
UPDATE import_line SET amount_cents = -amount_cents
WHERE import_id = @import_id AND line_no = ANY(@line_nos::int[]);

-- name: SetImportStaged :exec
-- Records what the parser read. Balances here are the statement's own.
UPDATE import SET parser_id = @parser_id, parser_version = @parser_version, ocr_used = @ocr_used,
    period_start = @period_start, period_end = @period_end,
    opening_cents = @opening_cents, closing_cents = @closing_cents,
    balance_source = CASE WHEN @opening_cents::bigint IS NULL AND @closing_cents::bigint IS NULL THEN NULL ELSE 'statement' END,
    lines_cents = @lines_cents, gap = false, updated_at = now()
WHERE id = @id;

-- name: SetImportBalances :exec
UPDATE import SET opening_cents = @opening_cents, closing_cents = @closing_cents,
    balance_source = @balance_source, lines_cents = @lines_cents, gap = @gap, updated_at = now()
WHERE id = @id;

-- name: SetImportAccount :exec
UPDATE import SET account_id = @account_id, updated_at = now() WHERE id = @id;

-- name: HoldImport :exec
-- Moves an import to a waiting or final state with its reason. detail is a
-- fixed phrase or a parser's section name, never statement content.
UPDATE import SET status = @status, problem = sqlc.narg('problem'), detail = @detail, updated_at = now()
WHERE id = @id;

-- name: QueueImport :exec
UPDATE import SET status = 'queued', problem = NULL, detail = '', updated_at = now() WHERE id = @id;

-- name: ResetImportForRetry :exec
UPDATE import SET status = 'queued', problem = NULL, detail = '', parser_id = '', parser_version = 0,
    ocr_used = false, period_start = NULL, period_end = NULL, opening_cents = NULL, closing_cents = NULL,
    balance_source = NULL, lines_cents = NULL, gap = false, allow_overlap = false,
    forced_by = NULL, forced_reason = NULL, updated_at = now()
WHERE id = @id;

-- name: ApplyImportAnswers :exec
-- What the person told us about a held import. Null arguments leave a field alone.
UPDATE import SET
    account_id = COALESCE(sqlc.narg('account_id')::uuid, account_id),
    opening_cents = COALESCE(sqlc.narg('opening_cents')::bigint, opening_cents),
    closing_cents = COALESCE(sqlc.narg('closing_cents')::bigint, closing_cents),
    balance_source = CASE WHEN sqlc.narg('opening_cents')::bigint IS NULL AND sqlc.narg('closing_cents')::bigint IS NULL
                          THEN balance_source ELSE 'user' END,
    allow_overlap = allow_overlap OR @allow_overlap::boolean,
    forced_by = CASE WHEN @clear_force::boolean THEN NULL ELSE forced_by END,
    forced_reason = CASE WHEN @clear_force::boolean THEN NULL ELSE forced_reason END,
    updated_at = now()
WHERE id = @id;

-- name: SetImportForced :exec
UPDATE import SET forced_by = @forced_by, forced_reason = @forced_reason, updated_at = now() WHERE id = @id;

-- name: MarkImportCommitted :exec
UPDATE import SET status = 'committed', problem = NULL, detail = '', lines_cents = @lines_cents,
    committed_at = @committed_at, updated_at = now()
WHERE id = @id;

-- name: MarkImportDiscarded :exec
UPDATE import SET status = 'discarded', problem = NULL, detail = '', updated_at = now() WHERE id = @id;

-- name: UpsertMerchants :many
-- One row per distinct key; an existing merchant keeps its display name and suggestion.
INSERT INTO merchant (id, household_id, key, display_name)
SELECT unnest(@ids::uuid[]), @household_id, unnest(@keys::text[]), unnest(@display_names::text[])
ON CONFLICT (household_id, key) DO UPDATE SET key = EXCLUDED.key
RETURNING id, key;

-- name: InsertTxns :many
-- Skips fingerprints the household already has; returns the fingerprints it added.
INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, txn_on, amount_cents,
                 description, merchant_id, kind, kind_source, category_hint)
SELECT unnest(@ids::uuid[]), @household_id, @account_id, @import_id, unnest(@fingerprints::text[]),
       unnest(@posted_on::date[]), unnest(@txn_on::date[]), unnest(@amounts::bigint[]),
       unnest(@descriptions::text[]), unnest(@merchant_ids::uuid[]), unnest(@kinds::text[]),
       unnest(@kind_sources::text[]), unnest(@category_hints::text[])
ON CONFLICT (household_id, fingerprint) DO NOTHING
RETURNING fingerprint;

-- name: ExistingFingerprints :many
SELECT fingerprint, import_id FROM txn WHERE household_id = @household_id AND fingerprint = ANY(@fingerprints::text[]);

-- name: SumImportLines :one
SELECT COALESCE(sum(amount_cents), 0)::bigint FROM import_line WHERE import_id = @import_id;

-- name: ListImportTxnFingerprints :many
SELECT id, fingerprint FROM txn WHERE household_id = @household_id AND import_id = @import_id;

-- name: ReassignTxns :exec
UPDATE txn SET import_id = @to_import, updated_at = now()
WHERE household_id = @household_id AND id = ANY(@ids::uuid[]);

-- name: DeleteTxnsOfImport :execrows
DELETE FROM txn WHERE household_id = @household_id AND import_id = @import_id;

-- name: ClearImportForce :exec
UPDATE import SET forced_by = NULL, forced_reason = NULL, updated_at = now() WHERE id = @id;
