#!/usr/bin/env bash
set -euo pipefail
: "${NBASE_RELAY_TOKEN:?Set NBASE_RELAY_TOKEN}"
: "${NBASE_TEST_KEY:?Set NBASE_TEST_KEY}"
: "${PROJECT_ID:?Set PROJECT_ID}"
base="http://127.0.0.1:18091"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
code="$(curl -sS -o "$tmp/unauth" -w '%{http_code}' "$base/")"
test "$code" = "401" || { echo "FAIL: no-token expected 401, got $code"; exit 1; }
code="$(curl -sS -o "$tmp/invalid" -w '%{http_code}' -H 'X-Nbase-Relay-Token: invalid' "$base/")"
test "$code" = "401" || { echo "FAIL: invalid-token expected 401, got $code"; exit 1; }
code="$(curl -sS -o "$tmp/notfound" -w '%{http_code}' -H "X-Nbase-Relay-Token: $NBASE_RELAY_TOKEN" "$base/other")"
test "$code" = "404" || { echo "FAIL: invalid path expected 404, got $code"; exit 1; }
code="$(curl -sS -D "$tmp/headers" -o "$tmp/body" -w '%{http_code}' -H "X-Nbase-Relay-Token: $NBASE_RELAY_TOKEN" "$base/")"
test "$code" = "200" || { echo "FAIL: relay expected 200, got $code"; exit 1; }
grep -qi '^X-Nbase-Route: project-socket-relay' "$tmp/headers" || { echo 'FAIL: route header'; exit 1; }
grep -q '^nBase demo application ready' "$tmp/body" || { echo 'FAIL: relay response'; exit 1; }
code="$(curl -sS -o "$tmp/existing" -w '%{http_code}' -H "X-API-Key: $NBASE_TEST_KEY" "http://127.0.0.1:8080/apps/$PROJECT_ID/")"
test "$code" = "200" || { echo "FAIL: existing API expected 200, got $code"; exit 1; }
grep -q '^nBase demo application ready' "$tmp/existing" || { echo 'FAIL: existing response'; exit 1; }
echo 'PASS: relay 401/401/404/200 and existing API 200'
