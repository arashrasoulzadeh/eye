#!/usr/bin/env bash
set -euo pipefail
umask 077

: "${DATABASE_URL:?DATABASE_URL is required}"
: "${BACKUP_DIR:=/var/backups/eye}"
: "${BACKUP_RETENTION_DAYS:=14}"
[[ "$BACKUP_RETENTION_DAYS" =~ ^[0-9]{1,5}$ ]] || { echo 'Invalid BACKUP_RETENTION_DAYS' >&2; exit 1; }
if [[ -n "${BACKUP_S3_URI:-}" ]]; then
  command -v aws >/dev/null 2>&1 || { echo "aws CLI is required when BACKUP_S3_URI is set" >&2; exit 1; }
fi

mkdir -p "$BACKUP_DIR"
timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
# Stage on the same filesystem, using a unique name even for concurrent runs.
stage="$(mktemp -d "$BACKUP_DIR/.eye-backup-XXXXXXXXXXXX")"
name="eye-$timestamp-${stage##*-}.dump"
output="$BACKUP_DIR/$name"
owned_dump=false
owned_checksum=false
published=false
cleanup() {
  local status=$?
  trap - EXIT
  if [[ "$published" == false ]]; then
    if [[ "$owned_checksum" == true ]]; then rm -f -- "$output.sha256"; fi
    if [[ "$owned_dump" == true ]]; then rm -f -- "$output"; fi
  fi
  rm -rf -- "$stage"
  exit "$status"
}
trap cleanup EXIT
pg_dump --format=custom --no-owner --file="$stage/$name" "$DATABASE_URL"
# Write a portable sidecar that names the published dump, not the staging path.
(cd "$stage" && sha256sum -- "$name" > "$name.sha256")
# Link without overwriting any earlier backup. Publish the checksum last;
# readers must require both objects and verify the digest before restoring.
ln -T -- "$stage/$name" "$output"
owned_dump=true
ln -T -- "$stage/$name.sha256" "$output.sha256"
owned_checksum=true
published=true
if [[ -n "${BACKUP_S3_URI:-}" ]]; then
  # Keep the complete local backup if either upload fails. Only emit the
  # dump path on stdout; AWS progress must not corrupt command substitution.
  aws s3 cp "$output" "${BACKUP_S3_URI%/}/$name" >&2
  aws s3 cp "$output.sha256" "${BACKUP_S3_URI%/}/$name.sha256" >&2
fi
find "$BACKUP_DIR" -maxdepth 1 -type f -name 'eye-*.dump' -mtime "+$BACKUP_RETENTION_DAYS" -delete
find "$BACKUP_DIR" -maxdepth 1 -type f -name 'eye-*.dump.sha256' -mtime "+$BACKUP_RETENTION_DAYS" -delete
printf '%s\n' "$output"
