#!/usr/bin/env bash
# Official upstream integration is opt-in and uses only a disposable stack.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"
mode="${1:---unit}"
[[ "$mode" == --unit || "$mode" == --config || "$mode" == --integration ]] || { echo 'Usage: test-supabase-stage2.sh [--unit|--config|--integration]' >&2; exit 2; }
node --check apps/api/web/supabase.js
node --check tests/supabase-sdk/integration.mjs
node tests/jose-offline.mjs
node tests/dashboard-secrets.mjs
if [[ "$mode" == --unit ]]; then
 bash deploy/docker/test-core-bundle.sh --unit
else
 bash deploy/docker/test-core-bundle.sh --integration
 (cd apps/provisioner; NBASE_TEST_DOCKER=1 NBASE_TEST_CADDY=1 go test -race -count=1 -run 'Test(SupabaseComposeConfig|GeneratedCaddyConfig|ProjectMigrationTransactions)' ./...)
fi
if [[ "$mode" == --integration ]]; then
 work="$(mktemp -d)"
 trap 'rm -rf "$work"' EXIT
 cp tests/supabase-sdk/package.json tests/supabase-sdk/package-lock.json tests/supabase-sdk/integration.mjs "$work/"
 (cd "$work"; npm ci --ignore-scripts --no-audit --no-fund)
 # No private host credentials are accepted: Go generates isolated stack secrets.
 # Docker daemon and provisioner must see the same filesystem paths.
 (cd apps/provisioner; NBASE_TEST_SUPABASE=1 NBASE_TEST_SDK_SCRIPT="$work/integration.mjs" go test -race -count=1 -run TestSupabaseRuntime -timeout 30m -v ./...)
fi
echo "PASS: Supabase Stage 2 $mode checks"
