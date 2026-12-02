#!/usr/bin/env bash
# CI-only disposable SQLite server; never use an external database or key.
set -euo pipefail
binary="$1"
shift
work="$(mktemp -d "${RUNNER_TEMP:-/tmp}/eye-native-sdk.XXXXXX")"
export EYE_SDK_E2E_WORK="$work"
export EYE_ENV=production DB_DRIVER=sqlite DB_MIGRATION_MODE=startup
export PORT=18081 DB_PATH="$work/eye.db" SNAPSHOT_DIR="$work/snapshots" MODEL_REGISTRY_DIR="$work/models"
export ADMIN_KEY="ci-native-admin-$(openssl rand -hex 16)" API_KEY_SALT="ci-native-salt-$(openssl rand -hex 16)"
export EYE_SDK_E2E_URL=http://127.0.0.1:18081 EYE_SDK_E2E_ADMIN="$ADMIN_KEY"
export EYE_SDK_E2E_KEY="ci-native-key-$(openssl rand -hex 16)"
export EYE_SDK_E2E_FOREIGN_KEY="ci-native-foreign-$(openssl rand -hex 16)"
# Prevent inherited configuration from selecting PostgreSQL, shared storage,
# or a nonlocal broker in this deliberately isolated test.
unset DATABASE_URL INGEST_DATABASE_URL BROKER_URL
export ENABLE_POSTGRES_RLS=false MATERIALIZED_QUOTA_USAGE=false
"$binary" >"$work/server.log" 2>&1 &
server_pid=$!
cleanup() {
  local status=$?
  kill "$server_pid" 2>/dev/null || true
  wait "$server_pid" 2>/dev/null || true
  if [[ "$status" != 0 ]]; then tail -n 100 "$work/server.log"; fi
  rm -rf "$work"
}
trap cleanup EXIT
for i in $(seq 1 60); do
  kill -0 "$server_pid"
  if curl -fsS "$EYE_SDK_E2E_URL/readyz" | jq -e '.status == "ready"' >/dev/null; then break; fi
  sleep 1
done
curl -fsS "$EYE_SDK_E2E_URL/readyz" | jq -e '.status == "ready"' >/dev/null
tenant() {
  jq -nc --arg name "$1" --arg key "$2" '{Name:$name,APIKey:$key}' |
    curl -fsS -X POST "$EYE_SDK_E2E_URL/tenants" -H "x-admin-key: $ADMIN_KEY" -H 'content-type: application/json' --data-binary @- |
    jq -er '.ID | select(type=="string" and length>0)'
}
EYE_SDK_E2E_TENANT="$(tenant native-primary "$EYE_SDK_E2E_KEY")"
EYE_SDK_E2E_FOREIGN_TENANT="$(tenant native-foreign "$EYE_SDK_E2E_FOREIGN_KEY")"
export EYE_SDK_E2E_TENANT EYE_SDK_E2E_FOREIGN_TENANT
"$@"
