# LedgerLens architecture v1 (agent handoff)

Status: APPROVED by AJ 2026-12-18 ("lgtm continue"). AJ-facing version (interactive, with picks saved in its db collection `decisions/<id>`): https://claude.ai/artifact/XJPxPpBbL3zq4mxLe6WvQd (slug f55ff350-7653-4597-9e88-4d9291fdf006).
Follows A-jay98/Stockpot `docs/architecture.md` conventions unless stated. M0-1 commits this (updated with AJ's picks) as `docs/architecture.md`.

## Shape
- Any Docker host (amd64 or arm64) running Compose, behind a TLS reverse proxy. AJ's instance runs on the "J server" (Orange Pi 5B, arm64, Ubuntu) behind his existing nginx. No inbound internet; all external contact outbound.
- Compose: `ledgerlens` (one Go binary: API + SPA embedded via go:embed + River workers + `/mcp`; bound 127.0.0.1:8087; non-root, read-only rootfs; ships poppler `pdftotext`/`pdftoppm` + `tesseract`), `migrate` (same image, one-shot, app depends on completion), `postgres:17` (internal network only). Volume `/data` (blobs, AES-GCM encrypted, key via HKDF from secret-key). Configured by environment variables (`.env`). Image `ghcr.io/a-jay98/ledgerlens:${LEDGERLENS_VERSION:-latest}`, multi-arch. The single compose file is `compose.yaml` at the repo root.
- Trust X-Forwarded-* only from loopback/docker bridge. Sample nginx block shipped (`client_max_body_size 25m`).
- Single binary `ledgerlens` subcommands: `serve`, `migrate`, `mcp` (stdio bridge, darwin build), `restore`.

## Reuse from Stockpot (port, rename)
config, db (pgx, goose embedded, sqlc), settings registry + secrets (secretbox), logging (slog + app_log sink), jobs (River), audit/access log, identity core (Provider interface, opaque sessions), llm router (openaicompat, caps, cache, metering), backup (age + Telegram), blob store, admin pages (Overview, Logs, Jobs, Settings, LLM, Backups, Audit, Access, Users), httpapi middleware/problem+json, testdb, flake/Makefile/CI layout.

## Data model (bigint cents, CAD-only check; UUIDv7; household_id + timestamps + deleted_at)
- Identity: app_user(oidc_sub, email, display_name, avatar, is_admin from groups, status), household, membership(user, household, role owner|member, person_id), person(name, avatar, user_id nullable), session(token_hash, expires 30d sliding, admin_checked_at), device_token(kind shortcut|mcp, token_hash, prefix ll_dev_/ll_mcp_, scopes, last_used, revoked).
- Accounts/files: account(institution, kind credit|chequing|savings, last4, parser_id, cycle_day, primary_person_id), account_holder(account, person, role primary|joint|authorized, card_last4), statement_file(sha256 unique per household, via web|shortcut|mcp), import(file, account, parser_id+version, status queued→parsed→unbalanced|ready→committed|failed, period, opening, closing, computed, diff, ocr_used, error), import_line(staging; fingerprint, duplicate_of).
- Ledger: txn(account, import, posted_on, txn_on, amount_cents −out/+in, description_raw, merchant, category + category_source rule|llm|user|seed, person + person_source, kind spend|income|transfer|card_payment|refund|fee|interest, fingerprint unique, user_locked, note), txn_split(amount, category, person, source amazon|user), txn_link(from, to, kind refund|transfer|card_payment, amount, source, confidence), merchant(key, display_name, default_category), category(any-depth tree; top level slot cat-1..8; kind), rule(priority; match merchant|prefix|regex + account? amount range?; set category/person/kind/exclude; source user|llm|seed; hits).
- Insights: recurring_series(merchant, account, cadence, expected_cents, tolerance, next_due, kind bill|subscription|income, source, confidence), recurring_occurrence(expected_on, txn, status matched|missed|price_change), goal(kind kept_pct|category_cap, target, person scope), statement_expectation(account, period, due_on, status).
- Amazon: amazon_order, amazon_item, amazon_match. Platform: setting, app_log, access_log, audit_event, llm_call, llm_cache, backup_run, update_event, River tables.

## Schema as built for M1 to M3 (differs from the lines above; this wins)
Migrations 00004 (ledger), 00005 (insights) and, for M4, 00006 (online orders); the files in `internal/db/migrations` are the source of truth. Differences from v1, all simplifications:
- `statement_expectation` is not a table: due dates are computed from imports.
- No `llm_cache` table: the single answer per merchant lives on `merchant.suggested_*`.
- The account's primary person is its `account_holder` row with role `primary`.
- The Amazon tables are `online_order`, `online_order_item` and `order_match` (see "Later" below).
- `txn_part` (a view) is the only source for totals: it applies splits and decides `flow` (`in`, `out`, `none`), so refunds net and transfers vanish in one place.
- Device-token scope `capture` stays and means "upload statements". Route role `token_capture` admits only an active device token holding it; session roles (`signed_in`, `user`, `admin`) never admit a device token.
- Balance invariant, household sign (out and owed negative) for every account kind: `opening + sum(lines) = closing`. Parsers convert card conventions; nothing downstream knows them.
- `household_seed` records the seeds already applied to a household (`ledger.EnsureDefaults`: categories by `category.key`, rules by name), so a seed the user renamed, archived or deleted is never put back. Seeding runs when a household is created (`identity.Config.OnHouseholdCreated`) and at every server start.
- After an import, the job `pipeline.after_import{household_id}` runs the steps `categorise`, `links`, `recurring` in order (one job per commit on a single-worker queue; a pass cancels the household's other waiting jobs, see docs/imports.md). Each step covers the whole household, is idempotent and never touches a field whose source is `user`.

## Import pipeline (River job import.parse)
1. Receive (web/Shortcut/MCP) → sha256 dedupe → encrypted blob → job enqueued in same tx.
2. Extract: CSV/OFX direct; PDF `pdftotext -layout`; no text layer → `pdftoppm -r 300` + tesseract (mark OCR).
3. Parse: registry `Detect(doc) score` / `Parse(doc) Statement{hints, period, opening, closing, lines}`; versioned; golden tests on synthetic fixtures only. CSV without balances → user enters opening/closing at upload, else cannot commit.
4. Balance gate: opening + Σ lines == closing to the cent (account-native sign). Continuity vs previous closing (gap → flag + reminder). Unbalanced stays in staging; admin force-commit needs a reason (audited).
5. Dedupe by fingerprint = account + posted date + amount + normalised desc + occurrence index.
6. Commit in one tx → enqueue categorise → links.detect → recurring.detect.
Re-parse from stored file when parser improves; user edits keyed by fingerprint survive. Admin → Imports "Download redacted layout" (digits/names scrambled) is how parser threads get layouts; real statements never enter the repo.

## Categorisation cascade (first hit wins)
user rule → merchant memory (rules from past answers) → seed rules (transfers, card payments, payroll, fees) → statement hint (e.g. Amex category) → LLM (unseen normalised merchant strings + category tree only; batched; JSON schema; answer saved as rule source=llm; low confidence → Review ✦) → Review. Corrections offer "all from this merchant" → user rule, re-applied to non-locked rows. Person: cardholder › rule › account primary.

## Recurring + links (deterministic jobs)
Recurring: 13 months by merchant(+account), cadences weekly/biweekly/monthly(±3d)/quarterly/yearly, ≥3 hits (≥2 yearly), amount stable within 15%; flags price up/new/missed. Card payment/transfer: equal amount within 5 days across own accounts. Refund: same-merchant credit within 120 days ≤ earlier purchase; exact auto-links, partial suggested.

## Auth
Pocket ID OIDC (code + PKCE, confidential client, go-oidc). Claims sub/email/name/picture/groups. Groups gate login + admin (decision 2); admin requires group check < 12h old (silent re-auth). First admin creates household; others added by owner/admin. RP-initiated logout. Device tokens: shown once, SHA-256 stored, scopes (`upload:statements`, `mcp:read`, `mcp:write`), revocable in Profile. CSRF: SameSite=Lax + Origin check.

## Areas
User: Profile, Devices (tokens), Reminders, Household (owner: members, people, accounts, categories, rules, goals), Export. Admin: Overview (+disk, CPU temp), Logs, Telemetry (new: request rate/latency, import success by parser, OCR share, categorisation coverage, LLM), Audit, Access, Jobs, Imports (new), Settings & flags, LLM, Backups, Users & sessions.

## MCP
`/mcp` Streamable HTTP, flag-gated, bearer ll_mcp_ token acting as its user (never admin), writes audited as "mcp: <token name>". Claude Desktop uses local stdio `ledgerlens mcp --url … --token-file …` (remote connectors can't reach the LAN). Tools: list_uncategorised, search_transactions, month_summary, category_tree, list_unmatched_amazon_charges, list_recurring; write: set_category, create_rule, split_transaction, link_refund.

## Deploy/update
CI: PR → nix flake check + tests + codegen drift. main → `nix build .#image` (dockerTools) on ubuntu-24.04-arm → GHCR `ghcr.io/a-jay98/ledgerlens:r<N>` → cosign keyless sign (identity = repo main workflow) → GitHub Release r<N> (digest, notes, linux-arm64 + darwin-arm64 binaries).
Host: one plain `compose.yaml`, deployable by anyone on amd64 or arm64 behind any reverse proxy. The repo has nothing host-specific. Updating, image verification and backups are the operator's business, outside this repo (AJ, 2026-12-19 and 2026-12-22). Do not add an updater, systemd units or a host CLI. Migrations expand/contract (one release backward compatible).

## Milestones
- M0 deployed skeleton: m0-1 scaffold+CI+image+cosign+release; m0-2 backend foundation (port) [m0-1]; m0-3 OIDC auth + household bootstrap + Profile [m0-2]; m0-4 web shell (Mint tokens, nav, empty Home) [m0-1]; m0-5 host CLI + updater [m0-1] (removed; deploy/ compose instead); m0-6 admin Overview/Logs/Jobs/Settings/Users [m0-3,4]. Gate: AJ signs in via Pocket ID.
- M1 first real numbers (backups deferred to AJ's own solution): people/accounts/categories/rules/normaliser; upload + pipeline + balance gate + review screen; first parser (decision 5) + redacted layout export; categorise + LLM + Review; transactions list + Home v1. Gate: one real statement balances and shows on Home.
- M2 all accounts (parsers, OCR, Shortcut, reminders, links, person attribution). M3 Flow, Trends, Bills, Goals, Telemetry. M4 MCP + Amazon.

## Decisions (final, 2026-12-18)
1. Host `ledgerlens.jamadi.me` (LAN DNS + AJ's nginx cert).
2. Pocket ID groups: `ledgerlens_users` may log in; `ledgerlens_admins` also gets Admin. Group names are settings with these defaults.
3. Updates: superseded 2026-12-19. AJ: auto-updates and checks belong to the Pi's own setup, not the repo. The repo ships `compose.yaml` only; no updater, no Admin → Updates.
4. Backups: DEFERRED. AJ is building a new backup solution; do not port Stockpot's Telegram backup. Keep a `backup` seam (job + admin page placeholder + status on Overview) so AJ's solution plugs in later. The pre-update `pg_dump` snapshots (keep 3, local) stay: they are update safety, not backups.
5. First parser (M1): Amex Cobalt PDF.
6. LLM: free tier like Stockpot (Gemini Flash-Lite primary, Groq fallback), descriptors only.
7. Refunds count in the month they post (netted against the original's category).
8. Partner gets a Pocket ID login in M0.

## Later (not M0/M1): online orders, not just Amazon
AJ: generalise Amazon matching to all online orders. Model as `online_order(source amazon_export|email|manual, merchant, order_ref, ordered_on, total_cents, payment_hint)`, `online_order_item`, `order_match(order, txn, source auto|mcp|user, confidence)`; importers per source behind an interface. MCP tools become `list_unmatched_order_charges` / `split_transaction`. Replaces the amazon_* tables above.

## M0 briefs (one thread each; branch feat/<name>; commit author AJ <jamadi1377@gmail.com>; NO AI trailers; enter `nix develop` first; PR body attribution per project rules; merge after fresh-agent review, except auth/security/migrations which need AJ's OK)
Order: m0-1 alone → m0-2, m0-4, m0-5 in parallel → m0-3 → m0-6.

- **m0-1 scaffold + release pipeline** (feat/scaffold). Repo is EMPTY: needs a base `main` (an initial README-only commit on main, AJ approved continuing). Copy Stockpot's layout: flake.nix (dev shell: go, gopls, golangci-lint, sqlc, goose, oapi-codegen, node, pnpm, postgresql, biome, treefmt, poppler_utils, tesseract, cosign), .envrc, Makefile, go.mod `github.com/a-jay98/ledgerlens`, `cmd/ledgerlens` (serve/migrate/version stubs), `api/openapi.yaml` with `/api/health`, web/ (Vite + React 19 + TS + Tailwind v4 + Biome + Vitest, placeholder page), SPA embedded via go:embed. `nix build .#image` (dockerTools.buildLayeredImage, aarch64, non-root uid, includes poppler + tesseract-eng, CA certs). CI: ci.yml (PR: flake check, go test, pnpm test, codegen drift) on ubuntu-24.04-arm; release.yml (main: build image, push GHCR `ghcr.io/a-jay98/ledgerlens:r<N>`, cosign keyless sign digest, GitHub Release r<N> with digest + linux-arm64/darwin-arm64 binaries). Commit this file as docs/architecture.md. Done = a release r1 exists with a signed image.
- **m0-2 backend foundation** (feat/foundation) after m0-1. Port from Stockpot with renames (STOCKPOT_ → LEDGERLENS_): config (bootstrap env: DATABASE_URL, PUBLIC_URL, LISTEN default :8087, SECRET_KEY_FILE, OIDC_ISSUER, OIDC_CLIENT_ID, OIDC_CLIENT_SECRET_FILE, LOG_LEVEL, TRUSTED_PROXIES), db (pgx, goose embedded, River migrations, migrate under advisory lock, serve refuses if behind), settings registry + secretbox + LISTEN/NOTIFY, logging (slog + app_log sink), jobs (River + retention), audit/access log, blob store at /data (add AES-GCM at rest), testdb, httpapi middleware (request id, recover, real-IP trusting only TRUSTED_PROXIES, access log, problem+json), health (DB + migrations current), buildinfo. Migration 00001 foundation. Needs AJ's OK (migrations).
- **m0-3 auth** (feat/auth) after m0-2. Pocket ID OIDC (go-oidc + x/oauth2, code + PKCE, state/nonce), `identity.Provider` kept, sessions (`__Host-ledgerlens_session`, 30 d sliding, admin_checked_at; admin routes require group check < 12 h else silent re-auth), groups from settings, app_user/household/membership/person/session/device_token tables, first admin creates household, pending users listed for admin, RP-initiated logout, Profile API (name, avatar, person, theme), device-token create/list/revoke (scopes; used in M2). `x-roles` in OpenAPI. Needs AJ's OK (auth + migrations).
- **m0-4 web shell** (feat/web-shell) after m0-1. Mint tokens from the design-system artifact (slug 37452022-5442-46b9-93a3-48b5d2434d93) into web/src/styles/tokens.css, fonts self-hosted (Fontsource: Source Serif 4, IBM Plex Sans/Mono), LedgerLens "Breakdown lens" logo + PWA icons, app shell nav per round 3 mockups (Home, Flow, Trends, Bills, Goals + Statements, Review), empty states, Profile page shell, /admin layout + guard, openapi-fetch client (401 → /login), TanStack Query, light/dark/system.
- **m0-5 host CLI + updater** (feat/host). Landed as #4, then removed on 2026-12-19 at AJ's request; replaced by plain `compose.yaml` + `deploy/README.md`.
- **m0-6 admin panel** (feat/admin-panel). Built; see `admin.md`. Original brief: Overview, Logs, Jobs, Settings & flags, Users & sessions, Audit + Access. Update-related pages dropped with the updater.

AJ one-time setup for M0: Docker + compose plugin on the Pi; Pocket ID OIDC client (redirect https://ledgerlens.jamadi.me/api/auth/callback) + groups ledgerlens_users, ledgerlens_admins (add AJ to both, partner to users); LAN DNS + nginx cert; `docker compose up -d` per `deploy/README.md`.
