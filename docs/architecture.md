# LedgerLens architecture v1 (agent handoff)

Status: APPROVED by AJ 2026-12-18 ("lgtm continue"). AJ-facing version (interactive, with picks saved in its db collection `decisions/<id>`): https://claude.ai/artifact/XJPxPpBbL3zq4mxLe6WvQd (slug f55ff350-7653-4597-9e88-4d9291fdf006).
Follows A-jay98/Stockpot `docs/architecture.md` conventions unless stated. M0-1 commits this (updated with AJ's picks) as `docs/architecture.md`.

## Shape
- Orange Pi 5B (arm64, Ubuntu), Docker Compose, behind AJ's existing host nginx (TLS). No inbound internet; all external contact outbound.
- Compose: `ledgerlens` (one Go binary: API + SPA embedded via go:embed + River workers + `/mcp`; bound 127.0.0.1:8087; non-root, read-only rootfs; ships poppler `pdftotext`/`pdftoppm` + `tesseract`), `migrate` (same image, one-shot, app depends on completion), `postgres:17` (internal network only). Volumes: `/data` (blobs, AES-GCM encrypted, key via HKDF from secret-key), `/control` (updater channel). Secrets as Compose secret files. Image pinned by digest.
- Trust X-Forwarded-* only from loopback/docker bridge. Sample nginx block shipped (`client_max_body_size 25m`).
- Single binary `ledgerlens` subcommands: `serve`, `migrate`, `mcp` (stdio bridge, darwin build), `restore`, `host install|status|update|rollback|restart|logs|backup`.

## Reuse from Stockpot (port, rename)
config, db (pgx, goose embedded, sqlc), settings registry + secrets (secretbox), logging (slog + app_log sink), jobs (River), audit/access log, identity core (Provider interface, opaque sessions), llm router (openaicompat, caps, cache, metering), backup (age + Telegram), blob store, admin pages (Overview, Logs, Jobs, Settings, LLM, Backups, Audit, Access, Users), httpapi middleware/problem+json, testdb, flake/Makefile/CI layout.

## Data model (bigint cents, CAD-only check; UUIDv7; household_id + timestamps + deleted_at)
- Identity: app_user(oidc_sub, email, display_name, avatar, is_admin from groups, status), household, membership(user, household, role owner|member, person_id), person(name, avatar, user_id nullable), session(token_hash, expires 30d sliding, admin_checked_at), device_token(kind shortcut|mcp, token_hash, prefix ll_dev_/ll_mcp_, scopes, last_used, revoked).
- Accounts/files: account(institution, kind credit|chequing|savings, last4, parser_id, cycle_day, primary_person_id), account_holder(account, person, role primary|joint|authorized, card_last4), statement_file(sha256 unique per household, via web|shortcut|mcp), import(file, account, parser_id+version, status queued→parsed→unbalanced|ready→committed|failed, period, opening, closing, computed, diff, ocr_used, error), import_line(staging; fingerprint, duplicate_of).
- Ledger: txn(account, import, posted_on, txn_on, amount_cents −out/+in, description_raw, merchant, category + category_source rule|llm|user|seed, person + person_source, kind spend|income|transfer|card_payment|refund|fee|interest, fingerprint unique, user_locked, note), txn_split(amount, category, person, source amazon|user), txn_link(from, to, kind refund|transfer|card_payment, amount, source, confidence), merchant(key, display_name, default_category), category(any-depth tree; top level slot cat-1..8; kind), rule(priority; match merchant|prefix|regex + account? amount range?; set category/person/kind/exclude; source user|llm|seed; hits).
- Insights: recurring_series(merchant, account, cadence, expected_cents, tolerance, next_due, kind bill|subscription|income, source, confidence), recurring_occurrence(expected_on, txn, status matched|missed|price_change), goal(kind kept_pct|category_cap, target, person scope), statement_expectation(account, period, due_on, status).
- Amazon: amazon_order, amazon_item, amazon_match. Platform: setting, app_log, access_log, audit_event, llm_call, llm_cache, backup_run, update_event, River tables.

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
User: Profile, Devices (tokens), Reminders, Household (owner: members, people, accounts, categories, rules, goals), Export. Admin: Overview (+disk, CPU temp), Updates (new), Logs, Telemetry (new: request rate/latency, import success by parser, OCR share, categorisation coverage, LLM), Audit, Access, Jobs, Imports (new), Settings & flags, LLM, Backups, Users & sessions.

## MCP
`/mcp` Streamable HTTP, flag-gated, bearer ll_mcp_ token acting as its user (never admin), writes audited as "mcp: <token name>". Claude Desktop uses local stdio `ledgerlens mcp --url … --token-file …` (remote connectors can't reach the LAN). Tools: list_uncategorised, search_transactions, month_summary, category_tree, list_unmatched_amazon_charges, list_recurring; write: set_category, create_rule, split_transaction, link_refund.

## Deploy/update
CI: PR → nix flake check + tests + codegen drift. main → `nix build .#image` (dockerTools) on ubuntu-24.04-arm → GHCR `ghcr.io/a-jay98/ledgerlens:r<N>` → cosign keyless sign (identity = repo main workflow) → GitHub Release r<N> (digest, notes, linux-arm64 + darwin-arm64 binaries).
Host: systemd timer (window per decision 3) + path unit on /control requests → fetch release, cosign verify, pg_dump snapshot (keep 3), write digest to .env, compose up (migrate first), poll /api/health 2 min, else restore previous digest and mark release bad. status.json + updater log written to /control for Admin → Updates. Migrations expand/contract (one release backward compatible).

## Milestones
- M0 deployed skeleton: m0-1 scaffold+CI+image+cosign+release; m0-2 backend foundation (port) [m0-1]; m0-3 OIDC auth + household bootstrap + Profile [m0-2]; m0-4 web shell (Mint tokens, nav, empty Home) [m0-1]; m0-5 host CLI + updater + compose + nginx sample [m0-1]; m0-6 admin Overview/Logs/Jobs/Settings/Updates/Users [m0-3,4,5]. Gate: AJ signs in via Pocket ID; merge to main auto-deploys.
- M1 first real numbers (backups deferred to AJ's own solution): people/accounts/categories/rules/normaliser; upload + pipeline + balance gate + review screen; first parser (decision 5) + redacted layout export; categorise + LLM + Review; transactions list + Home v1. Gate: one real statement balances and shows on Home.
- M2 all accounts (parsers, OCR, Shortcut, reminders, links, person attribution). M3 Flow, Trends, Bills, Goals, Telemetry. M4 MCP + Amazon.

## Decisions (final, 2026-12-18)
1. Host `ledgerlens.jamadi.me` (LAN DNS + AJ's nginx cert).
2. Pocket ID groups: `ledgerlens_users` may log in; `ledgerlens_admins` also gets Admin. Group names are settings with these defaults.
3. Updates automatic in a nightly window 03:00-05:00 (setting, Pi local time) + "Update now"/rollback in Admin.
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
- **m0-5 host CLI + updater** (feat/host) after m0-1. `ledgerlens host install|status|update|rollback|restart|logs` (Go, in the same binary): writes /opt/ledgerlens (compose.yaml with ledgerlens/migrate/postgres:17, .env with pinned digest, secrets files generated: secret-key, db password; prompts for OIDC client secret), systemd units (ledgerlens-updater.timer within window setting, ledgerlens-updater.path watching /var/lib/ledgerlens/control/requests), sample nginx server block. Update flow: fetch latest release → `cosign verify` (certificate identity = this repo's release workflow on main, OIDC issuer GitHub) → pg_dump snapshot (keep 3) → write digest → compose up → poll /api/health 2 min → else restore previous digest, mark bad. Writes status.json + updater.log into control dir. App side: control-dir reader/writer (whitelisted verbs update|rollback|restart) for m0-6. Tests with a fake docker/cosign runner.
- **m0-6 admin panel** (feat/admin) after m0-3, m0-4, m0-5. Port Stockpot admin: Overview (+ image digest, disk free on /data, CPU temp from /sys/class/thermal, update status, backup "not configured" placeholder), Logs (live tail), Jobs (River), Settings & flags, Users & sessions (pending users, add to household, revoke), Updates page (current/available/history/updater log, Update now, Rollback via control dir), Audit + Access. Gate for M0: AJ signs in at https://ledgerlens.jamadi.me, sees empty Home + Admin, and a merge to main lands on the Pi by itself.

AJ one-time setup for M0: Docker + compose plugin on the Pi; Pocket ID OIDC client (redirect https://ledgerlens.jamadi.me/api/auth/callback) + groups ledgerlens_users, ledgerlens_admins (add AJ to both, partner to users); LAN DNS + nginx cert; run `ledgerlens host install`.
