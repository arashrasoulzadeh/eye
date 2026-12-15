#!/usr/bin/env python3
"""Check the latest scheduled main restore drill using read-only GitHub evidence."""
import argparse
from datetime import datetime, timezone
import io
import json
from pathlib import Path
import re
import runpy
import subprocess
import sys
import tempfile
import zipfile

CHECKER = runpy.run_path(str(Path(__file__).with_name("restore-health-check.py")))
MAX_ARCHIVE_BYTES = 65536


def gh_api(endpoint):
    return subprocess.check_output(["gh", "api", "--method", "GET", endpoint],
                                   stderr=subprocess.DEVNULL, timeout=30)


def positive_id(value):
    if type(value) is not int or value <= 0:
        raise ValueError("Invalid workflow identifier")
    return value


def timestamp(value):
    if not isinstance(value, str):
        raise ValueError("Missing evidence timestamp")
    parsed = datetime.fromisoformat(value)
    if parsed.tzinfo is None or parsed.utcoffset() is None:
        raise ValueError("Missing timestamp timezone")
    return parsed


def latest_run(api, endpoint):
    runs = json.loads(api(endpoint))["workflow_runs"]
    if not isinstance(runs, list) or len(runs) != 1:
        raise ValueError("No unique latest scheduled restore run")
    run = runs[0]
    if (run["event"] != "schedule" or run["head_branch"] != "main"
            or run["status"] != "completed" or run["conclusion"] != "success"):
        raise ValueError("Latest scheduled restore run is not successful")
    return positive_id(run["id"]), positive_id(run["run_attempt"])


def complete_list(api, endpoint, key):
    page = json.loads(api(endpoint))
    rows = page[key]
    if not isinstance(rows, list) or page["total_count"] != len(rows):
        raise ValueError("Incomplete workflow metadata")
    return rows


def extract_record(data):
    if len(data) > MAX_ARCHIVE_BYTES:
        raise ValueError("Oversized restore health archive")
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        entries = archive.infolist()
        if (len(entries) != 1 or entries[0].filename != "restore-health.json"
                or entries[0].file_size > CHECKER["MAX_RECORD_BYTES"]):
            raise ValueError("Unexpected restore health archive contents")
        with archive.open(entries[0]) as stream:
            record = stream.read(CHECKER["MAX_RECORD_BYTES"] + 1)
    if len(record) > CHECKER["MAX_RECORD_BYTES"]:
        raise ValueError("Oversized health record")
    return record


def check_latest(repo, max_evidence_age, max_snapshot_age, max_restore_elapsed,
                 *, now=None, api=gh_api):
    if not re.fullmatch(r"[A-Za-z0-9._-]+/[A-Za-z0-9._-]+", repo):
        raise ValueError("Invalid repository name")
    if any(type(n) is not int or n <= 0 for n in (max_evidence_age, max_snapshot_age, max_restore_elapsed)):
        raise ValueError("Invalid health budgets")
    now = datetime.now(timezone.utc) if now is None else now
    base = f"repos/{repo}/actions"
    latest = base + "/workflows/restore-drill.yml/runs?event=schedule&branch=main&per_page=1"
    run_id, attempt = latest_run(api, latest)
    jobs = complete_list(api, f"{base}/runs/{run_id}/attempts/{attempt}/jobs?per_page=100", "jobs")
    restore = [job for job in jobs if job["name"] == "restore-drill"]
    if len(restore) != 1:
        raise ValueError("No unique restore job in current attempt")
    job = restore[0]
    if job["run_id"] != run_id or job["status"] != "completed" or job["conclusion"] != "success":
        raise ValueError("Restore job did not succeed")
    started, completed = timestamp(job["started_at"]), timestamp(job["completed_at"])
    if started > completed or not 0 <= (now - completed).total_seconds() <= max_evidence_age:
        raise ValueError("Stale or invalid restore completion time")
    artifacts = complete_list(api, f"{base}/runs/{run_id}/artifacts?name=restore-health&per_page=100", "artifacts")
    if len(artifacts) != 1:
        raise ValueError("No unique restore health artifact")
    artifact = artifacts[0]
    if (artifact["name"] != "restore-health" or artifact["expired"] is not False
            or not 0 < positive_id(artifact["size_in_bytes"]) <= MAX_ARCHIVE_BYTES
            or not started <= timestamp(artifact["created_at"]) <= completed):
        raise ValueError("Invalid or wrong-attempt restore health artifact")
    artifact_id = positive_id(artifact["id"])
    record = extract_record(api(f"{base}/artifacts/{artifact_id}/zip"))
    with tempfile.TemporaryDirectory() as directory:
        path = Path(directory) / "restore-health.json"
        path.write_bytes(record)
        result = CHECKER["check_health"](path, job["completed_at"], max_evidence_age,
                                         max_snapshot_age, max_restore_elapsed, now=now)
    if latest_run(api, latest) != (run_id, attempt):
        raise ValueError("Latest restore run changed during health check")
    return {"run_id": run_id, "run_attempt": attempt, **result}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", required=True)
    parser.add_argument("--max-evidence-age-seconds", type=int, default=3024000)
    parser.add_argument("--max-snapshot-age-seconds", type=int, default=172800)
    parser.add_argument("--max-restore-elapsed-seconds", type=int, default=3600)
    args = parser.parse_args()
    try:
        result = check_latest(args.repo, args.max_evidence_age_seconds,
                              args.max_snapshot_age_seconds, args.max_restore_elapsed_seconds)
    except (OSError, ValueError, TypeError, KeyError, RecursionError, OverflowError,
            RuntimeError, zipfile.BadZipFile, subprocess.SubprocessError):
        # Never echo API bodies, credentials, archive filenames or untrusted metadata.
        print("Restore monitor: latest scheduled restore evidence missing, failed, stale or invalid.", file=sys.stderr)
        return 1
    print(json.dumps({"healthy": True, **result}, sort_keys=True))
    return 0


if __name__ == "__main__":
    sys.exit(main())
