-- name: TelemetryRequestDays :many
-- Requests per local day. tz is an IANA zone name; days without requests are
-- absent (the caller fills them in).
SELECT (time AT TIME ZONE sqlc.arg(tz)::text)::date AS day,
       count(*)::int AS requests,
       count(*) FILTER (WHERE status >= 500)::int AS server_errors,
       COALESCE(percentile_disc(0.5) WITHIN GROUP (ORDER BY duration_ms), 0)::int AS p50_ms,
       COALESCE(percentile_disc(0.95) WITHIN GROUP (ORDER BY duration_ms), 0)::int AS p95_ms
FROM access_log
WHERE time >= sqlc.arg(since)::timestamptz
GROUP BY 1
ORDER BY 1;

-- name: TelemetryLlmDays :many
SELECT (time AT TIME ZONE sqlc.arg(tz)::text)::date AS day, count(*)::int AS calls
FROM llm_call
WHERE time >= sqlc.arg(since)::timestamptz
GROUP BY 1
ORDER BY 1;

-- name: TelemetryParsers :many
-- Imports per parser for one household; an import no parser claimed has ''.
SELECT parser_id,
       count(*)::int AS imports,
       count(*) FILTER (WHERE status = 'committed')::int AS committed,
       count(*) FILTER (WHERE status IN ('needs_input', 'unbalanced'))::int AS held,
       count(*) FILTER (WHERE status = 'failed')::int AS failed,
       count(*) FILTER (WHERE ocr_used)::int AS ocr
FROM import
WHERE household_id = $1 AND status <> 'discarded'
GROUP BY parser_id
ORDER BY imports DESC, parser_id;

-- name: TelemetryCoverage :one
-- How transactions got their category. Transfers and card payments never
-- take one, so they are left out. A category inherited through a link
-- counts as rule-derived (automatic, deterministic).
SELECT count(*)::int AS transactions,
       count(*) FILTER (WHERE category_id IS NOT NULL AND category_source IN ('rule', 'link'))::int AS by_rule,
       count(*) FILTER (WHERE category_id IS NOT NULL AND category_source = 'statement')::int AS by_statement,
       count(*) FILTER (WHERE category_id IS NOT NULL AND category_source = 'llm')::int AS by_llm,
       count(*) FILTER (WHERE category_id IS NOT NULL AND category_source = 'user')::int AS by_user,
       count(*) FILTER (WHERE category_id IS NULL)::int AS uncategorised
FROM txn
WHERE household_id = $1 AND kind NOT IN ('transfer', 'card_payment');
