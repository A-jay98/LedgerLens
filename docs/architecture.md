# LedgerLens architecture

## Shape
- Any Docker host (amd64 or arm64) running Compose, behind a TLS reverse proxy. Nothing needs inbound internet access; all external contact (OIDC provider, optional LLM) is outbound.
- Compose services: `ledgerlens` (one Go binary: API, embedded web app, background jobs; bound to 127.0.0.1:8087; non-root, read-only root filesystem; ships `pdftotext`/`pdftoppm` and `tesseract`), `migrate` (same image, one-shot; the app waits for it) and `postgres:17` (internal network only). Volume `/data` holds uploaded files, AES-GCM encrypted with a key derived from `LEDGERLENS_SECRET_KEY`. Configuration is environment variables (`.env`). Image `ghcr.io/a-jay98/ledgerlens:${LEDGERLENS_VERSION:-latest}`, multi-arch. The one Compose file is `compose.yaml` at the repo root; see `deploy/README.md`.
- `X-Forwarded-*` is trusted only from `LEDGERLENS_TRUSTED_PROXIES`. A sample nginx block ships in `deploy/`.
- One binary, `ledgerlens`, with subcommands `serve`, `migrate` and `version`.

## Data model (bigint cents, CAD-only check; UUIDv7; household_id + timestamps)
- Identity: app_user, household, membership, person, session, device_token (migrations 00001-00003).
- Accounts and files: account, account_holder, statement_file, import, import_line.
- Ledger: txn (amounts in cents, out negative; kind spend|income|transfer|card_payment|refund|fee|interest; category and person each with a source), txn_split, txn_link, merchant, category (a tree), rule.
- Insights: recurring_series, recurring_txn, goal.
- Platform: setting, app_log, access_log, audit_event, llm_call, job tables.

## Schema notes
Migrations 00004 (ledger) and 00005 (insights); the files in `internal/db/migrations` are the source of truth.
- Statement due dates are computed from imports, not stored.
- The single LLM answer per merchant lives on `merchant.suggested_*`.
- The account's primary person is its `account_holder` row with role `primary`.
- `txn_part` (a view) is the only source for totals: it applies splits and decides `flow` (`in`, `out`, `none`), so refunds net and transfers vanish in one place.
- Device-token scope `capture` stays and means "upload statements". Route role `token_capture` admits only an active device token holding it; session roles (`signed_in`, `user`, `admin`) never admit a device token.
- Balance invariant, household sign (out and owed negative) for every account kind: `opening + sum(lines) = closing`. Parsers convert card conventions; nothing downstream knows them.
- `household_seed` records the seeds already applied to a household (`ledger.EnsureDefaults`: categories by `category.key`, rules by name), so a seed the user renamed, archived or deleted is never put back. Seeding runs when a household is created (`identity.Config.OnHouseholdCreated`) and at every server start.
- After an import, the job `pipeline.after_import{household_id}` runs the steps `categorise`, `links`, `recurring` in order (one job per commit on a single-worker queue; a pass cancels the household's other waiting jobs, see docs/imports.md). Each step covers the whole household, is idempotent and never touches a field whose source is `user`.

## Import pipeline (River job import.parse)
1. Receive (web or phone upload) → sha256 dedupe → encrypted blob → job enqueued in same tx.
2. Extract: CSV/OFX direct; PDF `pdftotext -layout`; no text layer → `pdftoppm -r 300` + tesseract (mark OCR).
3. Parse: registry `Detect(doc) score` / `Parse(doc) Statement{hints, period, opening, closing, lines}`; versioned; golden tests on synthetic fixtures only. CSV without balances → user enters opening/closing at upload, else cannot commit.
4. Balance gate: opening + Σ lines == closing to the cent (account-native sign). Continuity vs previous closing (gap → flag + reminder). Unbalanced stays in staging; admin force-commit needs a reason (audited).
5. Dedupe by fingerprint = account + posted date + amount + normalised desc + occurrence index.
6. Commit in one tx → enqueue categorise → links.detect → recurring.detect.
Re-parse from stored file when parser improves; user edits keyed by fingerprint survive. A held import can be downloaded as a redacted layout (digits and names masked) to share when a parser needs adjusting; real statements never belong in the repo.

## Categorisation cascade (first hit wins)
user rule → merchant memory (rules from past answers) → seed rules (transfers, card payments, payroll, fees) → statement hint (e.g. Amex category) → LLM (unseen normalised merchant strings + category tree only; batched; JSON schema; answer saved as rule source=llm; low confidence → Review ✦) → Review. Corrections offer "all from this merchant" → user rule, re-applied to non-locked rows. Person: cardholder › rule › account primary.

## Recurring + links (deterministic jobs)
Recurring: 13 months by merchant(+account), cadences weekly/biweekly/monthly(±3d)/quarterly/yearly, ≥3 hits (≥2 yearly), amount stable within 15%; flags price up/new/missed. Card payment/transfer: equal amount within 5 days across own accounts. Refund: same-merchant credit within 120 days ≤ earlier purchase; exact auto-links, partial suggested.

## Auth
OIDC (Pocket ID or any provider with a `groups` claim): authorization code + PKCE, confidential client. Groups gate sign-in and admin (`ledgerlens_users`, `ledgerlens_admins` by default; names are settings). Admin routes need a group check under 12 hours old (silent re-auth). The first admin creates the household; others are added by an owner or admin. Sessions are opaque, 30 days sliding, only the hash is stored. Device tokens (phone upload): shown once, SHA-256 stored, scope `capture` only, revocable from the statements page. CSRF: SameSite=Lax plus an Origin check. See `auth.md` and `shortcut.md`.

## Areas
User: Profile, Statements (uploads, reminders, phone tokens), Review, Transactions, Home, Flow, Trends, Bills, Goals, Household (members, people, accounts, categories, rules). Admin: Overview, Logs, Telemetry, Audit, Access, Jobs, Settings and flags, LLM, Users and sessions. See `admin.md`.

## Release and deploy
CI: pull requests run the Nix flake checks, Go and web tests, codegen drift and a container smoke test. Each push to `main` builds the image with Nix, pushes `ghcr.io/a-jay98/ledgerlens:r<N>` for amd64 and arm64, signs it with cosign (keyless) and publishes a GitHub Release. The repo contains nothing host-specific; updating, image verification and backups are the operator's own business (see `release.md`, `deploy/README.md`). Migrations are expand/contract so one release stays backward compatible.

## Later
Online orders (not only Amazon): `online_order(source amazon_export|email|manual, merchant, order_ref, ordered_on, total_cents)`, `online_order_item`, `order_match(order, txn, source, confidence)` with importers per source, and an MCP bridge so an assistant can match them. Store receipts become orders too (docs/receipts.md). Not part of the first three milestones.
