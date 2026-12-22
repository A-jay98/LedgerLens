# Deploy

One Compose file at the repo root: `ledgerlens` (API + web app), a one-shot `migrate`, and `postgres:17` on an internal network. Images are published for amd64 and arm64 and are public.

```sh
git clone https://github.com/A-jay98/LedgerLens && cd LedgerLens
cp .env.example .env     # fill in the URL, two secrets and the OIDC values
docker compose up -d
curl -s http://127.0.0.1:8087/api/health
```

The app listens on `127.0.0.1:8087` (plain HTTP). Put any TLS reverse proxy in front; `nginx.conf.example` is a sample. It must send `X-Forwarded-For` and `X-Forwarded-Proto`.

## Sign-in

Create an OIDC client in your identity provider (Pocket ID or similar): callback `<PUBLIC_URL>/api/auth/callback`, post-logout `<PUBLIC_URL>/login`, and a `groups` claim with `ledgerlens_users` (may sign in) and `ledgerlens_admins` (admin). Put its issuer, client ID and secret in `.env`. See `docs/auth.md`.

## Update

`docker compose pull && docker compose up -d` (migrations run first). Pin `LEDGERLENS_VERSION` to a release tag to control when. Updating is not automated by this repo. Releases are cosign-signed; see `docs/release.md`.

## Backups

Not built in. Back up the `pgdata` and `data` volumes and `LEDGERLENS_SECRET_KEY`.
