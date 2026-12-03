#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
case "${1:---config}" in
 --unit) bash deploy/docker/test-core-bundle.sh --unit ;;
 --config) bash deploy/docker/test-supabase-stage2.sh --config ;;
 --ubuntu) bash deploy/docker/test-core-bundle.sh --ubuntu; bash deploy/docker/test-supabase-stage2.sh --integration ;;
 *) echo 'Usage: test-platform.sh [--unit|--config|--ubuntu]' >&2;exit 2 ;;
esac
