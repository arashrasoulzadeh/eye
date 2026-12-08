#!/usr/bin/env bash
set -euo pipefail

# Bootstrap through the canonical deployment entrypoint so installs and
# upgrades enforce the same image, database and readiness checks.
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
exec "$ROOT/deploy/deploy.sh" "$@"
