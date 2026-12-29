#!/usr/bin/env bash
# End-to-end check of the real server: Postgres, the built binary (web app
# embedded), a fake OIDC provider, and a headless Chromium driven by m1.mjs.
#
# Run from the repo root, inside `nix develop .#e2e` (adds Chromium and Playwright):
#   bash e2e/run.sh
#   E2E_SKIP_BUILD=1   reuse bin/ledgerlens
#   E2E_SHOTS=<dir>    where m1.mjs writes screenshots (default e2e/out)
#   E2E_KEEP=1         leave Postgres and servers running afterwards
# Outside that shell, `playwright` must be resolvable from node (NODE_PATH); set
# PLAYWRIGHT_CHROMIUM to a Chromium binary if Playwright's own isn't installed.
set -euo pipefail
cd "$(dirname "$0")/.."
ROOT=$PWD
WORK=$(mktemp -d /tmp/ll-e2e.XXXXXX)
PIDS=()
PGCTL=""
cleanup() {
  [ -n "${E2E_KEEP:-}" ] && { echo "kept: $WORK"; return; }
  for p in "${PIDS[@]:-}"; do [ -n "$p" ] && kill "$p" 2>/dev/null || true; done
  [ -n "$PGCTL" ] && $PGCTL stop -m immediate >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

[ -n "${E2E_SKIP_BUILD:-}" ] || { make web-embed go-build >/dev/null; }

# --- Postgres (initdb refuses root, so drop to a throwaway user there) ---
PGBIN=$(dirname "$(readlink -f "$(command -v initdb)")")
AS=""
if [ "$(id -u)" = 0 ]; then
  id llpg >/dev/null 2>&1 || useradd -r -M -s /bin/bash llpg
  chown llpg "$WORK"; AS="su llpg -c"
fi
run() { if [ -n "$AS" ]; then $AS "$*"; else bash -c "$*"; fi; }
PGD=$WORK/pg
run "$PGBIN/initdb -D $PGD -U postgres --auth=trust --no-sync -E UTF8 --no-locale" >/dev/null
run "$PGBIN/pg_ctl -D $PGD -l $WORK/pg.log -o '-k $WORK -c listen_addresses= -c fsync=off' -w start" >/dev/null
PGCTL="run $PGBIN/pg_ctl -D $PGD"
run "$PGBIN/createdb -h $WORK -U postgres ledgerlens"

# --- Fake OIDC provider and the server ---
OIDC_PORT=${E2E_OIDC_PORT:-9099}; APP_PORT=${E2E_APP_PORT:-8187}
go build -o "$WORK/fakeoidc" ./e2e/fakeoidc
"$WORK/fakeoidc" -listen 127.0.0.1:$OIDC_PORT >"$WORK/oidc.log" 2>&1 & PIDS+=($!)
printf 'e2e-secret' >"$WORK/oidc-secret"
head -c 48 /dev/urandom | base64 >"$WORK/secret-key"
mkdir -p "$WORK/data"
export LEDGERLENS_DATABASE_URL="host=$WORK user=postgres dbname=ledgerlens"
export LEDGERLENS_PUBLIC_URL="http://127.0.0.1:$APP_PORT"
export LEDGERLENS_LISTEN="127.0.0.1:$APP_PORT"
export LEDGERLENS_DATA_DIR="$WORK/data"
export LEDGERLENS_SECRET_KEY_FILE="$WORK/secret-key"
export LEDGERLENS_OIDC_ISSUER="http://127.0.0.1:$OIDC_PORT"
export LEDGERLENS_OIDC_CLIENT_ID=e2e
export LEDGERLENS_OIDC_CLIENT_SECRET_FILE="$WORK/oidc-secret"
bin/ledgerlens migrate >"$WORK/migrate.log" 2>&1 || { cat "$WORK/migrate.log"; exit 1; }
bin/ledgerlens serve >"$WORK/app.log" 2>&1 & PIDS+=($!)
for _ in $(seq 60); do
  curl -sf "http://127.0.0.1:$APP_PORT/api/health" >/dev/null && curl -sf "http://127.0.0.1:$OIDC_PORT/healthz" >/dev/null && break
  sleep 1
done
curl -sf "http://127.0.0.1:$APP_PORT/api/health" >/dev/null || { echo "server did not become healthy"; tail -n 40 "$WORK/app.log"; exit 1; }

# --- Fixtures and the browser run ---
mkdir -p "$WORK/fx"; go run ./e2e/fixtures "$WORK/fx"
export E2E_BASE="http://127.0.0.1:$APP_PORT" E2E_OIDC="http://127.0.0.1:$OIDC_PORT" E2E_FIXTURES="$WORK/fx"
export E2E_SHOTS=${E2E_SHOTS:-$ROOT/e2e/out} E2E_WORK=$WORK
mkdir -p "$E2E_SHOTS"
set +e
node "e2e/${E2E_SCRIPT:-m1.mjs}"; rc=$?; [ -n "${E2E_LOGS:-}" ] && cp "$WORK/app.log" "$E2E_LOGS"
if [ $rc -ne 0 ]; then echo "--- app log (tail) ---"; tail -n 40 "$WORK/app.log"; fi
exit $rc
