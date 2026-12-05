"""Capture and verify a bounded, encrypted reconciliation manifest.

The source metrics and pg_dump use the same exported PostgreSQL snapshot.
No source identifiers or payloads are written outside the encrypted manifest.
"""
import datetime
import hashlib
import hmac
import json
import os
from pathlib import Path
import re
import select
import subprocess
import sys

MAX_MANIFEST = 128 * 1024
TABLES = {
    "tenants": 'id COLLATE "C"',
    "sessions": 'id COLLATE "C"',
    "events": 'event_id COLLATE "C", ingest_ts',
    "pending_stream_events": 'event_id COLLATE "C"',
    "ingest_receipts": 'event_id COLLATE "C"',
    "aggregate_counts": 'tenant_id COLLATE "C", event_name COLLATE "C", dims_key COLLATE "C"',
}
LEDGER = "eye_monthly_event_usage"


class Snapshot:
    def __init__(self, url):
        self.url = url

    def __enter__(self):
        self.process = subprocess.Popen(
            ["psql", "-X", "-qAt", "-v", "ON_ERROR_STOP=1", "--dbname", self.url],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True,
            env={**os.environ, "PGCONNECT_TIMEOUT": "10", "PGTZ": "UTC"},
        )
        try:
            self.send("BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY; "
                      "SET LOCAL TIME ZONE 'UTC'; SET LOCAL extra_float_digits=3; "
                      "SET LOCAL statement_timeout='15min';")
            self.query("SELECT 'ready'")
        except BaseException:
            self.__exit__(None, None, None)
            raise
        return self

    def send(self, sql):
        self.process.stdin.write(sql.rstrip(";") + ";\n")
        self.process.stdin.flush()

    def query(self, sql):
        self.send(sql)
        readable, _, _ = select.select([self.process.stdout], [], [], 920)
        if not readable:
            raise RuntimeError("reconciliation query timed out")
        value = self.process.stdout.readline()
        if not value:
            raise RuntimeError("reconciliation query failed")
        return value.rstrip("\n")

    def __exit__(self, *_):
        try:
            self.process.stdin.close()
        except (BrokenPipeError, OSError):
            pass
        try:
            self.process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            self.process.kill()
            self.process.wait()
        self.process.stdout.close()


def digest_file(path):
    digest = hashlib.sha256()
    with Path(path).open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def sample(db, table, ordering):
    # The first/last rows by stable keys are representative samples, not
    # a full-table checksum. Hash individual rows before combining them.
    hashes = []
    for direction in ("ASC", "DESC"):
        order = ", ".join(part + " " + direction for part in ordering.split(", "))
        query = f"""SELECT encode(sha256(convert_to(coalesce(string_agg(h, '' ORDER BY h), ''), 'UTF8')), 'hex')
        FROM (SELECT encode(sha256(convert_to(to_jsonb(r)::text, 'UTF8')), 'hex') h
              FROM (SELECT * FROM public.{table} ORDER BY {order} LIMIT 16) r) s"""
        hashes.append(db.query(query.replace("\n", " ")))
    return hashes


def metrics(db):
    result = json.loads(db.query("""SELECT json_build_object(
        'tenants',(SELECT count(*) FROM public.tenants),
        'sessions',(SELECT count(*) FROM public.sessions),
        'session_event_total',(SELECT coalesce(sum(event_count),0) FROM public.sessions),
        'events',(SELECT count(*) FROM public.events),
        'raw_event_bytes',(SELECT coalesce(sum(coalesce(octet_length(payload),0)::bigint+coalesce(octet_length(dims),0)::bigint),0) FROM public.events),
        'pending_events',(SELECT count(*) FROM public.pending_stream_events),
        'pending_quota_bytes',(SELECT coalesce(sum(quota_bytes),0) FROM public.pending_stream_events),
        'pending_unattributed',(SELECT count(*) FROM public.pending_stream_events WHERE quota_tenant_id IS NULL OR quota_month IS NULL OR quota_bytes IS NULL),
        'receipts',(SELECT count(*) FROM public.ingest_receipts),
        'aggregate_rows',(SELECT count(*) FROM public.aggregate_counts),
        'aggregate_total',(SELECT coalesce(sum(count),0) FROM public.aggregate_counts)
        )""".replace("\n", " ")))
    samples = {table: sample(db, table, ordering) for table, ordering in TABLES.items()}
    if db.query("SELECT to_regclass('public.eye_monthly_event_usage') IS NOT NULL") == "t":
        result["monthly_usage"] = json.loads(db.query("""SELECT json_build_object(
            'rows',count(*),'events',coalesce(sum(event_count),0),'bytes',coalesce(sum(storage_bytes),0))
            FROM public.eye_monthly_event_usage""".replace("\n", " ")))
        samples[LEDGER] = sample(db, LEDGER, 'tenant_id COLLATE "C", month_start')
    else:
        result["monthly_usage"] = None
    return {"totals": result, "samples": samples}


def capture(path):
    recipients = os.environ["BACKUP_AGE_RECIPIENT_FILE"]
    url = os.environ["DATABASE_URL"]
    with Snapshot(url) as db:
        snapshot = db.query("SELECT pg_export_snapshot()")
        if not re.fullmatch(r"[0-9A-Fa-f-]+", snapshot):
            raise RuntimeError("invalid exported snapshot")
        timestamp = db.query("""SELECT to_char(transaction_timestamp() AT TIME ZONE 'UTC',
            'YYYY-MM-DD"T"HH24:MI:SS.US"Z"')""".replace("\n", " "))
        baseline = metrics(db)
        dump = subprocess.Popen(["pg_dump", "--format=custom", "--no-owner",
                                 "--snapshot=" + snapshot, url], stdout=subprocess.PIPE)
        try:
            encrypted = subprocess.run(["age", "--encrypt", "-R", recipients, "-o", str(path)],
                                       stdin=dump.stdout, check=False)
            dump.stdout.close()
            if dump.wait() or encrypted.returncode:
                raise RuntimeError("snapshot dump or encryption failed")
        finally:
            if dump.poll() is None:
                dump.kill()
                dump.wait()
    manifest = json.dumps({"version": 1, "snapshot_utc": timestamp,
                           "dump_sha256": digest_file(path), "metrics": baseline},
                          sort_keys=True, separators=(",", ":")).encode()
    subprocess.run(["age", "--encrypt", "-R", recipients, "-o", str(path)+".manifest.age"],
                   input=manifest, check=True)


def read_manifest(path):
    manifest_path = Path(str(path)+".manifest.age")
    if not manifest_path.is_file() or manifest_path.stat().st_size > MAX_MANIFEST:
        raise RuntimeError("encrypted reconciliation manifest missing or too large")
    result = subprocess.run(["age", "--decrypt", "-i", os.environ["DRILL_AGE_IDENTITY_FILE"],
                             str(manifest_path)], stdin=subprocess.DEVNULL,
                            capture_output=True, timeout=30, check=True)
    data = json.loads(result.stdout)
    if not isinstance(data, dict) or set(data) != {"version", "snapshot_utc", "dump_sha256", "metrics"} or data["version"] != 1:
        raise RuntimeError("invalid reconciliation manifest")
    if not isinstance(data["dump_sha256"], str) or not hmac.compare_digest(data["dump_sha256"], digest_file(path)):
        raise RuntimeError("reconciliation manifest does not match dump")
    stamp = datetime.datetime.fromisoformat(data["snapshot_utc"].replace("Z", "+00:00"))
    if stamp.tzinfo is None or not isinstance(data["metrics"], dict):
        raise RuntimeError("invalid reconciliation metadata")
    return data, stamp


def snapshot_age(timestamp, maximum, now=None):
    now = now or datetime.datetime.now(datetime.timezone.utc)
    age = int((now-timestamp).total_seconds())
    if maximum:
        if not re.fullmatch(r"[0-9]{1,7}",maximum) or not 1<=int(maximum)<=2678400:
            raise ValueError("invalid maximum snapshot age")
        if age < -300 or age > int(maximum):
            raise ValueError("backup snapshot outside freshness window")
    return age


def verify(path, target):
    manifest, timestamp = read_manifest(path)
    with Snapshot(target) as db:
        restored = metrics(db)
    if restored != manifest["metrics"]:
        # Do not log source hashes or payload-derived values.
        raise RuntimeError("restored database does not match snapshot reconciliation manifest")
    age = int((datetime.datetime.now(datetime.timezone.utc) - timestamp).total_seconds())
    print("reconciliation_verified=true")
    print("backup_snapshot_utc=" + manifest["snapshot_utc"])
    print("snapshot_age_seconds=" + str(age))
    print("reconciliation_sampled_tables=" + str(len(restored["samples"])))


def main():
    if len(sys.argv) != 3:
        raise RuntimeError("expected capture, preflight or verify and dump path")
    action, path = sys.argv[1], Path(sys.argv[2])
    if action == "capture":
        capture(path)
    elif action == "preflight":
        _, timestamp = read_manifest(path)
        snapshot_age(timestamp, os.environ.get("DRILL_MAX_SNAPSHOT_AGE_SECONDS",""))
    elif action == "verify":
        verify(path, os.environ["RECONCILE_TARGET_URL"])
    else:
        raise RuntimeError("invalid reconciliation action")


if __name__ == "__main__":
    try:
        main()
    except Exception:
        # A subprocess exception may contain a connection URI. Do not print it.
        print("snapshot reconciliation failed: " + sys.argv[1] if len(sys.argv) > 1
              else "snapshot reconciliation failed", file=sys.stderr)
        sys.exit(1)
