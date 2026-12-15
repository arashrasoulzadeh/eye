#!/usr/bin/env bash
set -euo pipefail

# Pull prebuilt images published by GitHub Actions and restart the stack.
# Usage: ADMIN_KEY=... API_KEY_SALT=... ./deploy/deploy.sh
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# Compose reads .env for interpolation, and this script also loads it so the
# required keys and optional GHCR login work without repeating secrets on the
# command line. Explicitly exported environment variables win over .env.
if [[ -f "$ROOT/.env" ]]; then
  set -a
  # shellcheck disable=SC1091
  source "$ROOT/.env"
  set +a
fi
: "${GITHUB_SHA:=$(git -C "$ROOT" rev-parse HEAD)}"
: "${ADMIN_KEY:?ADMIN_KEY is required}"
: "${API_KEY_SALT:?API_KEY_SALT is required}"
command -v docker >/dev/null || { echo "docker is required" >&2; exit 1; }
docker compose version >/dev/null || { echo "docker compose plugin is required" >&2; exit 1; }

cd "$ROOT"
COMPOSE=(docker compose -f docker-compose.yml)
if [[ "${DB_DRIVER:-sqlite}" =~ ^(postgres|postgresql|timescale)$ ]]; then
  COMPOSE+=( -f docker-compose.postgres.yml )
fi
"${COMPOSE[@]}" config >/dev/null

# Optional private-GHCR login. Public images work without these variables.
if [[ -n "${GHCR_TOKEN:-}" ]]; then
  : "${GHCR_USERNAME:?GHCR_USERNAME is required with GHCR_TOKEN}"
  printf '%s' "$GHCR_TOKEN" | docker login ghcr.io --username "$GHCR_USERNAME" --password-stdin
fi

echo "Pulling deployment images…"
"${COMPOSE[@]}" pull --quiet

# Never restart with a stale `latest` image when the registry is still
# building the commit that was checked out on this server. The publish
# workflow writes this OCI revision label for every service image.
revision_matches() {
  local revision="${1#sha-}"
  [[ "$revision" == "$GITHUB_SHA" || "$revision" == "${GITHUB_SHA:0:7}" ]]
}

revision_display() {
  local revision="${1#sha-}"
  if [[ -z "$revision" || "$revision" == '<no value>' ]]; then
    printf 'missing'
  elif [[ "$revision" =~ ^[0-9a-f]{7,40}$ ]]; then
    printf '%s' "${revision:0:12}"
  else
    printf 'invalid'
  fi
}

if [[ "${WAIT_FOR_IMAGE:-true}" == "true" && -n "${GITHUB_SHA:-}" ]]; then
  echo "Checking image revisions for ${GITHUB_SHA} before restarting services."
  for attempt in {1..60}; do
    if [[ "$attempt" -gt 1 ]]; then
      echo "Refreshing application images (attempt $attempt/60)…"
      if ! "${COMPOSE[@]}" pull --quiet server admin collector >/dev/null 2>&1; then
        echo "Image refresh failed; checking locally available revisions." >&2
      fi
    fi
    server_revision="$(docker image inspect "${EYE_SERVER_IMAGE:-ghcr.io/arashrasoulzadeh/eye-server:latest}" --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' 2>/dev/null || true)"
    collector_revision="$(docker image inspect "${EYE_COLLECTOR_IMAGE:-ghcr.io/arashrasoulzadeh/eye-collector:latest}" --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' 2>/dev/null || true)"
    admin_revision="$(docker image inspect "${EYE_ADMIN_IMAGE:-ghcr.io/arashrasoulzadeh/eye-admin:latest}" --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' 2>/dev/null || true)"
    printf 'Image revision check %s/60: server=%s collector=%s admin=%s\n' \
      "$attempt" "$(revision_display "$server_revision")" \
      "$(revision_display "$collector_revision")" "$(revision_display "$admin_revision")"
    if revision_matches "$server_revision" && revision_matches "$collector_revision" && revision_matches "$admin_revision"; then
      echo "Image revisions verified."
      break
    fi
    if [[ "$attempt" -eq 60 ]]; then
      echo "GHCR images are not published for commit $GITHUB_SHA yet; refusing stale deployment." >&2
      exit 1
    fi
    echo "Waiting 10 seconds for matching images; running containers are unchanged."
    sleep 10
  done
fi
# Optional standalone model artifact. This updates only the persistent model
# volume; leaving MODEL_IMAGE unset keeps deployments application-only.
if [[ -n "${MODEL_IMAGE:-}" ]]; then
  "$ROOT/deploy/update-models.sh"
fi
# This deliberately does not run `down`, `down -v`, prune, or remove volumes.
# Compose recreates containers when the image changes while preserving volumes.
echo "Starting services and waiting for health checks…"
if ! "${COMPOSE[@]}" up -d --no-build --pull never --wait --wait-timeout "${DEPLOY_HEALTH_TIMEOUT:-120}"; then
  "${COMPOSE[@]}" ps
  "${COMPOSE[@]}" logs --tail=80 server admin collector >&2 || true
  echo "Eye services did not become healthy; inspect the logs before retrying." >&2
  exit 1
fi
"${COMPOSE[@]}" ps
echo "Eye services passed configured health checks: admin http://127.0.0.1:3003, API http://127.0.0.1:8080"
