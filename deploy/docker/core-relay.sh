#!/usr/bin/env bash
# Opt-in dedicated demo relay. No mutation of legacy project containers/volumes.
set -euo pipefail
project_id="${1:-}"
action="${2:-config}"
[[ "$project_id" =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]] || { echo 'Expected lowercase project UUID' >&2; exit 2; }
[[ "$action" == config || "$action" == up || "$action" == down ]] || { echo 'Usage: core-relay.sh PROJECT_UUID [config|up|down]' >&2; exit 2; }
: "${NBASE_CONTROL_NETWORK:?Set API Compose network name}"
: "${NBASE_RELAY_TOKEN:?Set a project-specific relay token}"
[[ ${#NBASE_RELAY_TOKEN} -ge 32 ]] || { echo 'Relay token requires at least 32 characters' >&2; exit 2; }
export PROJECT_SUFFIX="${project_id//-/}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
compose=(docker --host=unix:///var/run/docker.sock compose -p "nbase-core-relay-$PROJECT_SUFFIX" -f "$root/compose.core-relay.yaml")
case "$action" in
 config) "${compose[@]}" config --quiet ;;
 up) "${compose[@]}" up --build -d --wait ;;
 down) "${compose[@]}" down ;; # Retain private socket volume. No down -v.
esac
