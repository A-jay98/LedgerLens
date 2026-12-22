#!/usr/bin/env bash
# Smoke test for the real container image, run by CI (image-amd64 job) and usable locally.
# Expects the image tagged ghcr.io/a-jay98/ledgerlens:smoke (docker load + docker tag).
# Brings up the repo's compose.yaml with a throwaway .env and checks the running stack.
set -euo pipefail

cd "$(dirname "$0")/.."
export LEDGERLENS_VERSION=smoke
PORT=${LEDGERLENS_PORT:-8087}
BASE="http://127.0.0.1:${PORT}"
ENVFILE=$(mktemp)
dc() { docker compose --env-file "$ENVFILE" "$@"; }

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    echo "::group::compose ps"; dc ps -a || true; echo "::endgroup::"
    echo "::group::compose logs"; dc logs --no-color --tail=200 || true; echo "::endgroup::"
  fi
  dc down -v --remove-orphans || true
  rm -f "$ENVFILE"
  exit "$status"
}
trap cleanup EXIT

fail() { echo "SMOKE FAIL: $*" >&2; exit 1; }
ok() { echo "ok: $*"; }

cat >"$ENVFILE" <<ENV
LEDGERLENS_PUBLIC_URL=http://localhost:${PORT}
POSTGRES_PASSWORD=$(head -c 18 /dev/urandom | od -An -tx1 | tr -d ' \n')
LEDGERLENS_SECRET_KEY=$(head -c 32 /dev/urandom | base64)
LEDGERLENS_PORT=${PORT}
ENV

dc up -d --wait --wait-timeout 120

# The one-shot migration finished cleanly.
mig=$(dc ps -a --format '{{.Service}} {{.State}} {{.ExitCode}}' | awk '$1=="migrate"{print $2" "$3}')
[ "$mig" = "exited 0" ] || fail "migrate: '$mig', want 'exited 0'"
ok "migrate exited 0"

# Health: 200, status ok, every check ok and at least one check reported.
health() {
  code=$(curl -sS -o /tmp/smoke-health.json -w '%{http_code}' "$BASE/api/healthz")
  [ "$code" = 200 ] || { cat /tmp/smoke-health.json; fail "/api/health returned $code"; }
  jq -e '.status == "ok" and (.checks | length > 0) and ([.checks[] == "ok"] | all)' /tmp/smoke-health.json >/dev/null \
    || { cat /tmp/smoke-health.json; fail "health checks not all ok"; }
}
health
ok "/api/health 200, all checks ok: $(jq -c .checks /tmp/smoke-health.json)"

# The embedded web app is served.
curl -fsS "$BASE/" | grep -qi '<div id="root"' || fail "/ does not serve the web app"
ok "/ serves the web app"

# Unauthenticated API access is refused.
code=$(curl -sS -o /dev/null -w '%{http_code}' "$BASE/api/me")
[ "$code" = 401 ] || fail "/api/me returned $code, want 401"
ok "/api/me is 401"

# Tools the import pipeline shells out to, run as the container's own user.
[ "$(dc exec -T ledgerlens pdftotext -v 2>&1 | grep -c -i pdftotext)" -ge 1 ] || fail "pdftotext missing"
dc exec -T ledgerlens tesseract --list-langs 2>&1 | grep -qx eng || fail "tesseract has no eng"
ok "pdftotext and tesseract(eng) run"

# The image has no shell, so prove /data and /tmp are writable by having pdftotext
# write its output there (stdin in, file out) as uid 10001.
pdf='%PDF-1.4
1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj
2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj
3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 100]/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>endobj
4 0 obj<</Length 44>>stream
BT /F1 12 Tf 10 50 Td (smoke ok) Tj ET
endstream endobj
5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj
trailer<</Root 1 0 R>>
%%EOF'
out=$(printf '%s\n' "$pdf" | dc exec -T ledgerlens pdftotext - - 2>&1) || fail "pdftotext on stdin failed: $out"
echo "$out" | grep -q 'smoke ok' || fail "pdftotext did not read the test PDF: $out"
for dir in /data /tmp; do
  printf '%s\n' "$pdf" | dc exec -T ledgerlens pdftotext - "$dir/smoke.txt" || fail "$dir is not writable"
done
ok "pdftotext parsed a PDF; /data and /tmp are writable"

# A restart keeps the app healthy.
dc restart ledgerlens
for _ in $(seq 1 30); do
  curl -fsS -o /dev/null "$BASE/api/healthz" && break
  sleep 2
done
health
ok "healthy after restart"

echo "smoke test passed"
