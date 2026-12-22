# Backend foundation

Platform code every feature builds on. Ported from Stockpot with renames.

## Bootstrap configuration

Environment only; everything else is a runtime setting (admin panel). Secrets accept `NAME` (dev) or `NAME_FILE` (Compose secret), never both.

| Variable | Required | Notes |
|---|---|---|
| `LEDGERLENS_DATABASE_URL[_FILE]` | yes | libpq string or URL. The only variable `migrate` reads. |
| `LEDGERLENS_PUBLIC_URL` | yes | Origin users reach the app at; CSRF check and OIDC redirect. |
| `LEDGERLENS_SECRET_KEY[_FILE]` | yes | ≥ 32 characters, generate with `head -c 32 /dev/urandom \| base64`; surrounding whitespace is trimmed; HKDF-derived keys for secret settings and blobs. |
| `LEDGERLENS_LISTEN` | no | Default `:8087`. |
| `LEDGERLENS_DATA_DIR` | no | Default `.data`; the image sets `/data`. Blobs live in `<dir>/blobs`. |
| `LEDGERLENS_OIDC_ISSUER`, `_CLIENT_ID`, `_CLIENT_SECRET[_FILE]` | all or none | Read now, used by auth (m0-3). |
| `LEDGERLENS_LOG_LEVEL` | no | Until the `log.level` setting loads. |
| `LEDGERLENS_TRUSTED_PROXIES` | no | CIDRs/IPs whose `X-Forwarded-For` is believed. Default loopback + `172.16.0.0/12`; `none` trusts nobody. Any container on a trusted range can set the client IP, so keep untrusted containers off the Docker network that reaches the app. |

## Pieces

- `db`: pgx pool, goose migrations embedded, River migrations, `migrate` under an advisory lock. `serve` refuses to start, and `/api/health` returns 503, while migrations are pending. Migrations must be expand/contract: the previous release's binary has to keep working on the new schema (rollback).
- `settings`: typed registry (`settings.Define`), values in table `setting`, cached, reloaded via `LISTEN setting_changed`; secret values sealed with `secretbox`.
- `logging`: slog JSON to stdout plus an async batched sink into `app_log`; level follows the `log.level` setting.
- `jobs`: River client in-process; daily retention job prunes `app_log`, `access_log`, `audit_event`. Features add workers, queues, periodic jobs and sweepers through `jobs.Deps`.
- `audit`: `audit.Record` writes `audit_event` in the caller's transaction; `AccessWriter` batches `access_log`.
- `blob`: content-addressed (SHA-256 of plaintext) store, AES-256-GCM chunked (STREAM) at rest, per-file HKDF key. Reads verify the hash, so truncation and tampering fail.
- `/api/health` is public and its probes (DB, schema, an encrypted write/read/delete in the data dir) are cached for 3 s. Shutdown drains HTTP first, then jobs.
- `httpapi`: request id → recover → real IP → access log → CSRF origin check → body cap → OpenAPI validation. Errors are `application/problem+json` with a stable `code`.
- Backups are deferred (handled outside the app); the `jobs` and settings seams are where it plugs in.

## Dev loop

`make serve` starts a local Postgres in `.data/pg`, migrates, and runs the API on `127.0.0.1:8087`. `make migration NAME=…` creates a migration. Tests start a throwaway cluster (needs `initdb` on `PATH`, not root) or use `LEDGERLENS_TEST_DATABASE_URL`.
