# Host install and updater

`ledgerlens host` runs on the Docker host (Docker host, Ubuntu) as root. The app never gets the Docker socket.

```sh
sudo ledgerlens host install --host ledgerlens.example.com \
  --oidc-issuer https://id.example --oidc-client-id <id>   # prompts for the client secret
ledgerlens host status | logs [-f] [--updater]
sudo ledgerlens host update | rollback | restart
```

`install` is idempotent: it writes `/opt/ledgerlens` (compose.yaml, `.env`, `secrets/`, `secrets.env`, nginx sample), `/var/lib/ledgerlens` (data, control, snapshots, state.json), copies the binary to `/usr/local/bin/ledgerlens`, enables `ledgerlens-updater.timer` (every 15 min) and `ledgerlens-updater.path`, then deploys the latest release. Existing secrets are never regenerated. Postgres uses a named volume and sits on an internal network.

## Update flow

1. Fetch `release.json` from the latest GitHub release (image must equal `ghcr.io/a-jay98/ledgerlens`; tag, digest, commit validated).
2. Skip if same digest, if older than current (no downgrades via replay), or (scheduled only) if it failed its health check before.
3. `cosign verify` the digest: certificate identity is this repo's `release.yml` on `main`, issuer GitHub Actions. Failure aborts before anything changes.
4. `docker pull`, `pg_dump -Fc` snapshot to `snapshots/` (keep 3; skipped on first install).
5. Write the digest to `.env`, `docker compose up -d` (migrate runs first), poll `/api/health` for 2 min until it reports the release's **commit** (the full git sha; the image's `version` is a short rev while binaries say `r<N>`, so the commit is the one consistent identity).
6. Unhealthy: restore the previous digest, mark the new one bad (not retried automatically). Migrations are expand/contract, so the previous image runs against the migrated schema; snapshots are for manual recovery.

## Control directory (`/control` in the container)

| File | Writer | Purpose |
| --- | --- | --- |
| `requests/<ts>-<verb>.json` | app (`control.Dir.Submit`) | ask for `update`, `rollback` or `restart`; the verb comes from the file name and is whitelisted; the path unit triggers the updater; files are deleted before being acted on |
| `settings.json` | app (`WriteSettings`) | `auto_update`, `window_start`, `window_end` (host local time); defaults on, 03:00-05:00 |
| `status.json` | updater | state, current/previous/available release, bad digests, history |
| `updater.log` | updater | text log, rotated at 1 MiB |

The updater's own record (`state.json`) lives outside the control dir so the app cannot alter it.
