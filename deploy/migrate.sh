#!/usr/bin/env bash
set -euo pipefail

# Non-destructive SQLite -> PostgreSQL migration.
# Usage: CONFIRM_MIGRATION=YES ./deploy/migrate.sh
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if [[ -f "$ROOT/.env" ]]; then set -a; source "$ROOT/.env"; set +a; fi
: "${POSTGRES_PASSWORD:?POSTGRES_PASSWORD is required in .env}"
if [[ "${CONFIRM_MIGRATION:-}" != "YES" ]]; then
  echo "Refusing to migrate without CONFIRM_MIGRATION=YES" >&2
  echo "The existing eye-data SQLite volume will be preserved." >&2
  exit 2
fi
command -v docker >/dev/null || { echo "docker is required" >&2; exit 1; }
cd "$ROOT"
COMPOSE=(docker compose -f docker-compose.yml -f docker-compose.postgres.yml)
"${COMPOSE[@]}" config >/dev/null
"${COMPOSE[@]}" pull server collector admin
if ! "${COMPOSE[@]}" run --rm --no-deps -T server test -x /app/eye-migrate >/dev/null 2>&1; then
  echo "The pulled server image does not contain /app/eye-migrate." >&2
  echo "Wait for the image workflow from the migration release to finish, then rerun this script." >&2
  exit 1
fi
# Record the services that were running before we stop them. Before cutover,
# start existing containers only: up can recreate them with newly pulled images.
SOURCE_COMPOSE=(docker compose -f docker-compose.yml)
running_services="$("${SOURCE_COMPOSE[@]}" ps --status running --services server collector admin)"
rollback_services=()
for service in server collector admin; do
  if grep -Fxq "$service" <<< "$running_services"; then
    rollback_services+=("$service")
  fi
done
migration_ok=0
cutover_started=0
restore_old() {
  local status=$?
  trap - EXIT
  if [[ "$migration_ok" != "1" ]]; then
    if [[ "$cutover_started" == "1" ]]; then
      # New containers may have accepted PostgreSQL writes; do not silently
      # switch back to SQLite or claim the old containers still exist.
      echo "Cutover failed; attempting to stop the new application stack." >&2
      if ! "${COMPOSE[@]}" stop server collector admin; then
        echo "Could not stop every application service; isolate writers immediately." >&2
      fi
      echo "Preserve both databases and reconcile PostgreSQL writes before choosing a recovery path." >&2
    else
      echo "Migration failed before cutover; SQLite data was not removed." >&2
      if (( ${#rollback_services[@]} > 0 )); then
        if ! "${SOURCE_COMPOSE[@]}" start "${rollback_services[@]}"; then
          echo "Could not restart the original containers; inspect their status." >&2
        fi
      fi
      echo "The destination may contain a partial copy; reconcile it before retrying." >&2
    fi
  fi
  exit "$status"
}
trap restore_old EXIT
"${COMPOSE[@]}" stop server collector admin
"${COMPOSE[@]}" up -d postgres
for attempt in {1..30}; do
  if "${COMPOSE[@]}" exec -T postgres pg_isready -U "${POSTGRES_USER:-eye}" -d "${POSTGRES_DB:-eye}" >/dev/null 2>&1; then
    break
  fi
  if [[ "$attempt" -eq 30 ]]; then echo "PostgreSQL did not become ready" >&2; exit 1; fi
  sleep 2
done
"${COMPOSE[@]}" run --rm -T server /app/eye-migrate -sqlite /data/eye.db
cutover_started=1
"${COMPOSE[@]}" up -d --no-build --wait --wait-timeout "${DEPLOY_HEALTH_TIMEOUT:-120}" server collector admin
migration_ok=1
echo "Migration complete. PostgreSQL is active; the original SQLite volume remains preserved."
