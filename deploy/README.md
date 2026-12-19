# Deploy

Plain Docker Compose: `ledgerlens` (API + web app), a one-shot `migrate`, and `postgres:17` on an internal network. The app listens on `127.0.0.1:8087` behind the host's nginx. Updates, backups and image verification are the host's business, not this repo's.

## First run

```sh
mkdir -p ~/ledgerlens && cd ~/ledgerlens
# copy compose.yaml, .env.example and nginx.conf.example from this directory
cp .env.example .env   # set the image digest, public URL and OIDC values

mkdir -m 700 secrets
pw=$(openssl rand -hex 24)
printf '%s\n' "$pw" > secrets/db-password
printf 'postgres://ledgerlens:%s@postgres:5432/ledgerlens?sslmode=disable\n' "$pw" > secrets/database-url
head -c 32 /dev/urandom | base64 > secrets/secret-key
printf '%s\n' '<client secret>' > secrets/oidc-client-secret   # from Pocket ID
chmod 444 secrets/*   # the containers read them as uid 10001 / postgres; the 700 directory keeps others out

docker compose up -d
curl -s http://127.0.0.1:8087/api/health
```

Keep `secrets/secret-key`: it decrypts the stored files. Losing it loses them.

## Pocket ID

Client callback `https://<host>/api/auth/callback`, post-logout `https://<host>/login`. Groups `ledgerlens_users` (may sign in) and `ledgerlens_admins` (admin). See `docs/auth.md`.

## Update

Set `LEDGERLENS_IMAGE` to the new release's digest, then `docker compose pull && docker compose up -d` (migrate runs first). Migrations are expand/contract, so going back one digest works. To check a release by hand, see `docs/release.md`.
