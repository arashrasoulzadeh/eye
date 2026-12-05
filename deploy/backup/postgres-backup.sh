#!/usr/bin/env bash
set -euo pipefail
umask 077

: "${DATABASE_URL:?DATABASE_URL is required}"
: "${BACKUP_DIR:=/var/backups/eye}"
: "${BACKUP_RETENTION_DAYS:=14}"
[[ "$BACKUP_RETENTION_DAYS" =~ ^[0-9]{1,5}$ ]] || { echo 'Invalid BACKUP_RETENTION_DAYS' >&2; exit 1; }
: "${BACKUP_REQUIRE_ENCRYPTION:=false}"
: "${BACKUP_REQUIRE_REMOTE:=false}"
: "${BACKUP_REQUIRE_RECONCILIATION:=false}"
for flag in "$BACKUP_REQUIRE_ENCRYPTION" "$BACKUP_REQUIRE_REMOTE" "$BACKUP_REQUIRE_RECONCILIATION"; do
  [[ "$flag" == true || "$flag" == false ]] || { echo 'Invalid backup requirement flag' >&2; exit 1; }
done
if [[ "$BACKUP_REQUIRE_REMOTE" == true && -z "${BACKUP_S3_URI:-}" ]]; then
  echo 'Independent backup storage is required' >&2; exit 1
fi
if [[ -n "${BACKUP_S3_URI:-}" && "$BACKUP_S3_URI" != s3://?* ]]; then
  echo 'BACKUP_S3_URI must be an S3 URI' >&2; exit 1
fi
encrypted=false
if [[ -n "${BACKUP_AGE_RECIPIENT_FILE:-}" ]]; then
  [[ -f "$BACKUP_AGE_RECIPIENT_FILE" && -r "$BACKUP_AGE_RECIPIENT_FILE" && -s "$BACKUP_AGE_RECIPIENT_FILE" ]] || { echo 'Readable public age recipients file required' >&2; exit 1; }
  command -v age >/dev/null 2>&1 || { echo 'age CLI required for encryption' >&2; exit 1; }
  encrypted=true
elif [[ "$BACKUP_REQUIRE_ENCRYPTION" == true ]]; then
  echo 'Backup encryption is required; configure public age recipients' >&2; exit 1
fi
if [[ "$BACKUP_REQUIRE_RECONCILIATION" == true && "$encrypted" != true ]]; then
  echo "Snapshot reconciliation requires encryption" >&2; exit 1
fi
if [[ -n "${BACKUP_S3_URI:-}" ]]; then
  command -v aws >/dev/null 2>&1 || { echo "aws CLI is required when BACKUP_S3_URI is set" >&2; exit 1; }
fi

mkdir -p "$BACKUP_DIR"
timestamp="$(date -u +%Y%m%dT%H%M%SZ)"
# Stage on the same filesystem, using a unique name even for concurrent runs.
stage="$(mktemp -d "$BACKUP_DIR/.eye-backup-XXXXXXXXXXXX")"
name="eye-$timestamp-${stage##*-}.dump"
if [[ "$encrypted" == true ]]; then name="$name.age"; fi
output="$BACKUP_DIR/$name"
owned_dump=false
owned_checksum=false
owned_manifest=false
published=false
cleanup() {
  local status=$?
  trap - EXIT
  if [[ "$published" == false ]]; then
    if [[ "$owned_manifest" == true ]]; then rm -f -- "$output.manifest.age"; fi
    if [[ "$owned_checksum" == true ]]; then rm -f -- "$output.sha256"; fi
    if [[ "$owned_dump" == true ]]; then rm -f -- "$output"; fi
  fi
  rm -rf -- "$stage"
  exit "$status"
}
trap cleanup EXIT
if [[ "$BACKUP_REQUIRE_RECONCILIATION" == true ]]; then
  python3 "$(dirname -- "${BASH_SOURCE[0]}")/snapshot-reconcile.py" capture "$stage/$name"
elif [[ "$encrypted" == true ]]; then
  # Stream directly into authenticated encryption; never stage plaintext.
  pg_dump --format=custom --no-owner "$DATABASE_URL" | age --encrypt -R "$BACKUP_AGE_RECIPIENT_FILE" -o "$stage/$name"
else
  pg_dump --format=custom --no-owner --file="$stage/$name" "$DATABASE_URL"
fi
# Write a portable sidecar that names the published dump, not the staging path.
(cd "$stage" && sha256sum -- "$name" > "$name.sha256")
# Link without overwriting any earlier backup. Publish the checksum last;
# readers must require both objects and verify the digest before restoring.
ln -T -- "$stage/$name" "$output"
owned_dump=true
ln -T -- "$stage/$name.sha256" "$output.sha256"
owned_checksum=true
if [[ "$BACKUP_REQUIRE_RECONCILIATION" == true ]]; then
  ln -T -- "$stage/$name.manifest.age" "$output.manifest.age"
  owned_manifest=true
fi
published=true
if [[ -n "${BACKUP_S3_URI:-}" ]]; then
  # Keep the complete local backup if either upload fails. Only emit the
  # dump path on stdout; AWS progress must not corrupt command substitution.
  aws s3 cp "$output" "${BACKUP_S3_URI%/}/$name" >&2
  aws s3 cp "$output.sha256" "${BACKUP_S3_URI%/}/$name.sha256" >&2
  if [[ "$BACKUP_REQUIRE_RECONCILIATION" == true ]]; then
    aws s3 cp "$output.manifest.age" "${BACKUP_S3_URI%/}/$name.manifest.age" >&2
  fi
fi
find "$BACKUP_DIR" -ignore_readdir_race -maxdepth 1 -type f \( -name 'eye-*.dump' -o -name 'eye-*.dump.age' \) -mtime "+$BACKUP_RETENTION_DAYS" -delete
find "$BACKUP_DIR" -ignore_readdir_race -maxdepth 1 -type f \( -name 'eye-*.dump.sha256' -o -name 'eye-*.dump.age.sha256' -o -name 'eye-*.dump.age.manifest.age' \) -mtime "+$BACKUP_RETENTION_DAYS" -delete
printf '%s\n' "$output"
