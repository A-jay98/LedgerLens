# Deploy

One Compose file at the repo root: `ledgerlens` (API + web app), a one-shot `migrate`, and `postgres:17` on an internal network. Images are published for amd64 and arm64 and are public.

```sh
git clone https://github.com/A-jay98/LedgerLens && cd LedgerLens
cp .env.example .env     # fill in the URL, two secrets and the OIDC values
docker compose up -d
curl -s http://127.0.0.1:8087/api/health
```

The app listens on `127.0.0.1:8087` (plain HTTP). Put any TLS reverse proxy in front; `nginx.conf.example` is a sample. Proxy requirements:

- Send `X-Forwarded-For` (the real client address) and `X-Forwarded-Proto`. The app trusts them only from `LEDGERLENS_TRUSTED_PROXIES` (default: loopback and the Compose gateway `172.28.37.0/24`); adjust it if your proxy reaches the app from elsewhere. If you publish the app directly (`LEDGERLENS_BIND=0.0.0.0`, no proxy), set `LEDGERLENS_TRUSTED_PROXIES=127.0.0.1/32`; otherwise Docker's gateway address is trusted and clients could spoof `X-Forwarded-For`.
- **Never add an `Authorization` header** (no `auth_basic`, no `proxy_set_header Authorization`). Any Authorization header makes the app treat the request as a phone-upload device token and ignore the session cookie, so every browser request would get 401.
- Allow 25 MB request bodies (`client_max_body_size 25m;`); statements are accepted up to 20 MB.
- OCR and PDF work use the container's `/tmp`, which Compose mounts as tmpfs (the root filesystem is read-only). Leave a few hundred MB of RAM headroom for scanned statements.

Set `TZ` in `.env` to your IANA zone (for example `America/Toronto`). "Today", month boundaries, reminders and telemetry days follow it; the default is UTC.

## Sign-in

Create an OIDC client in your identity provider (Pocket ID or similar): callback `<PUBLIC_URL>/api/auth/callback`, post-logout `<PUBLIC_URL>/login`, and a `groups` claim with `ledgerlens_users` (may sign in) and `ledgerlens_admins` (admin). Put its issuer, client ID and secret in `.env`. See `docs/auth.md`.

## Update

Upgrading an existing install (r7 or r9 to the new release; Compose pulls the right architecture, amd64 or arm64):

```sh
cd LedgerLens && git pull            # new compose.yaml and .env.example
# optional: add TZ=<your zone> to .env; unpin or bump LEDGERLENS_VERSION
docker compose exec postgres pg_dump -U ledgerlens ledgerlens > pre-upgrade.sql   # safety copy
docker compose pull && docker compose up -d
docker compose logs migrate          # migrations 00004 and 00005 applied
```

Migrations 00004 (ledger) and 00005 (insights) only add tables and a view. Existing households, users and settings are kept, and each household gets the starting categories and rules at server start. The app has no downgrade path; restore the dump to go back.

`docker compose pull && docker compose up -d` (migrations run first). Pin `LEDGERLENS_VERSION` to a release tag to control when. Updating is not automated by this repo. Releases are cosign-signed; see `docs/release.md`.

## Backups

Not built in. Back up the `pgdata` and `data` volumes and `LEDGERLENS_SECRET_KEY`.
