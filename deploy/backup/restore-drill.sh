#!/usr/bin/env bash
set -euo pipefail

: "${BACKUP_FILE:?BACKUP_FILE is required}"
: "${DRILL_DATABASE_URL:?DRILL_DATABASE_URL is required (dedicated drill server maintenance database)}"

# libpq environment defaults can override the address or session settings
# even when the explicit maintenance URI is valid. Fail before any access.
for name in PGHOSTADDR PGSERVICE PGOPTIONS; do
  if [[ -n "${!name:-}" ]]; then
    echo 'Restore drill rejects inherited libpq connection override; unset PGHOSTADDR, PGSERVICE and PGOPTIONS' >&2
    exit 1
  fi
done

# Optional measured restore objective, not a process timeout or full API RTO.
# Reject malformed values before touching the database.
max_restore_seconds="${DRILL_MAX_RESTORE_SECONDS:-}"
if [[ -n "$max_restore_seconds" ]]; then
  if [[ ! "$max_restore_seconds" =~ ^[1-9][0-9]{0,3}$ ]] || (( max_restore_seconds > 3600 )); then
    echo 'DRILL_MAX_RESTORE_SECONDS must be an integer from 1 to 3600' >&2
    exit 1
  fi
fi


# Verify the downloaded bytes, not a possibly absolute or malicious path
# stored in the original checksum sidecar. Never print connection secrets.
backup_format="$(python3 - <<'PY'
import hashlib, hmac, os, re, shutil
from pathlib import Path
from urllib.parse import urlsplit, parse_qsl
version = os.environ.get("DRILL_TIMESCALE_VERSION", "")
if version and not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
    raise SystemExit("DRILL_TIMESCALE_VERSION must be a release version (major.minor.patch)")
dump = Path(os.environ["BACKUP_FILE"])
sidecar = Path(str(dump) + ".sha256")
if not dump.is_file() or not sidecar.is_file():
    raise SystemExit("backup and checksum sidecar are both required")
fields = sidecar.read_text().splitlines()
if len(fields) != 1 or not re.fullmatch(r"[a-fA-F0-9]{64}(?:[ \t].*)?", fields[0]):
    raise SystemExit("invalid backup checksum sidecar")
expected = fields[0][:64].lower()
digest = hashlib.sha256()
magic = b"age-encryption.org/v1\n"
with dump.open("rb") as stream:
    encrypted = stream.read(len(magic)) == magic
    stream.seek(0)
    for block in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(block)
if not hmac.compare_digest(expected, digest.hexdigest()):
    raise SystemExit("backup checksum mismatch")
required = os.environ.get("DRILL_REQUIRE_ENCRYPTION", "false")
if required not in ("true", "false"):
    raise SystemExit("invalid encryption requirement")
if not encrypted and (required == "true" or dump.name.endswith(".age")):
    raise SystemExit("encrypted backup required")
if encrypted:
    identity = os.environ.get("DRILL_AGE_IDENTITY_FILE", "")
    if not identity or not Path(identity).is_file() or not os.access(identity, os.R_OK) or not shutil.which("age"):
        raise SystemExit("encrypted backup requires age CLI and readable drill identity")
try:
    url = urlsplit(os.environ["DRILL_DATABASE_URL"])
    allowed = {"sslmode", "sslrootcert", "sslcert", "sslkey", "connect_timeout", "application_name"}
    params = parse_qsl(url.query, keep_blank_values=True, strict_parsing=True)
    if (url.scheme not in ("postgres", "postgresql") or not url.hostname
            or url.path != "/postgres" or url.fragment
            or any(key not in allowed for key, _ in params)
            or len({key for key, _ in params}) != len(params)):
        raise ValueError()
except ValueError:
    raise SystemExit("drill URL must identify a dedicated PostgreSQL server's /postgres maintenance database, without connection overrides") from None
print("age" if encrypted else "plain")
PY
)"

reconcile=false
: "${DRILL_REQUIRE_RECONCILIATION:=false}"
[[ "$DRILL_REQUIRE_RECONCILIATION" == true || "$DRILL_REQUIRE_RECONCILIATION" == false ]] || { echo "Invalid reconciliation requirement" >&2; exit 1; }
if [[ "$DRILL_REQUIRE_RECONCILIATION" == true || -n "${DRILL_MAX_SNAPSHOT_AGE_SECONDS:-}" || -e "$BACKUP_FILE.manifest.age" ]]; then
  [[ "$backup_format" == age ]] || { echo "Reconciled backup must be encrypted" >&2; exit 1; }
  python3 "$(dirname -- "${BASH_SOURCE[0]}")/snapshot-reconcile.py" preflight "$BACKUP_FILE"
  reconcile=true
fi

name="$(python3 -c 'import uuid; print("eye_drill_" + uuid.uuid4().hex)')"
target="$(python3 - "$name" <<'PY'
import os, sys
from urllib.parse import urlsplit
url = urlsplit(os.environ["DRILL_DATABASE_URL"])
print(url._replace(path="/" + sys.argv[1]).geturl())
PY
)"
export PGCONNECT_TIMEOUT=10
SECONDS=0
# A failed or colliding creation must never trigger deletion of an existing DB.
createdb --maintenance-db="$DRILL_DATABASE_URL" --template=template0 "$name"
cleanup() {
  local status=$?
  trap - EXIT
  if ! dropdb --maintenance-db="$DRILL_DATABASE_URL" --if-exists "$name"; then
    echo "failed to remove disposable restore database: $name" >&2
    exit 1
  fi
  if [[ "$status" == 0 ]]; then
    echo "restore drill passed"
  fi
  exit "$status"
}
trap cleanup EXIT
actual="$(psql -X --dbname="$target" -v ON_ERROR_STOP=1 -At -c 'SELECT current_database()')"
[[ "$actual" == "$name" ]] || { echo "unexpected restore target database" >&2; exit 1; }
# Restore into the fresh database, with no --clean and no owner/ACL replay.
# TimescaleDB requires its extension-specific hooks and matching version.
# The operator supplies the backup's source version; CI checks a real hypertable.
if [[ -n "${DRILL_TIMESCALE_VERSION:-}" ]]; then
  psql -X --dbname="$target" -v ON_ERROR_STOP=1 -c "CREATE EXTENSION IF NOT EXISTS timescaledb VERSION '$DRILL_TIMESCALE_VERSION'"
  psql -X --dbname="$target" -v ON_ERROR_STOP=1 -c 'SELECT public.timescaledb_pre_restore()'
fi
if [[ "$backup_format" == age ]]; then
  # A failed decrypt/restore drops only the disposable database. Do not
  # materialize the plaintext dump on the runner filesystem.
  age --decrypt -i "$DRILL_AGE_IDENTITY_FILE" "$BACKUP_FILE" | pg_restore --format=custom --exit-on-error --no-owner --no-acl --dbname="$target"
else
  pg_restore --exit-on-error --no-owner --no-acl --dbname="$target" "$BACKUP_FILE"
fi
if [[ -n "${DRILL_TIMESCALE_VERSION:-}" ]]; then
  psql -X --dbname="$target" -v ON_ERROR_STOP=1 -c 'SELECT public.timescaledb_post_restore()'
  hypertable="$(psql -X --dbname="$target" -v ON_ERROR_STOP=1 -At -c "SELECT count(*) FROM timescaledb_information.hypertables WHERE hypertable_schema='public' AND hypertable_name='events'")"
  [[ "$hypertable" == 1 ]] || { echo "restored events hypertable missing" >&2; exit 1; }
  echo 'timescale_hypertable_verified=true'
fi
psql -X --dbname="$target" -v ON_ERROR_STOP=1 -At <<'SQL'
SELECT json_build_object(
  'tenants', (SELECT count(*) FROM public.tenants),
  'sessions', (SELECT count(*) FROM public.sessions),
  'events', (SELECT count(*) FROM public.events),
  'pending_stream_events', (SELECT count(*) FROM public.pending_stream_events),
  'ingest_receipts', (SELECT count(*) FROM public.ingest_receipts),
  'aggregate_counts', (SELECT count(*) FROM public.aggregate_counts),
  'aggregate_total', (SELECT coalesce(sum(count),0) FROM public.aggregate_counts),
  'pending_quota_bytes', (SELECT coalesce(sum(quota_bytes),0) FROM public.pending_stream_events)
);
SQL
if [[ "$reconcile" == true ]]; then
  RECONCILE_TARGET_URL="$target" python3 "$(dirname -- "${BASH_SOURCE[0]}")/snapshot-reconcile.py" verify "$BACKUP_FILE"
fi
elapsed="$SECONDS"
echo "restore_elapsed_seconds=$elapsed"
if [[ -n "$max_restore_seconds" ]] && (( elapsed > max_restore_seconds )); then
  echo "Restore duration exceeded configured objective" >&2
  exit 1
fi
