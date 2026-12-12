#!/usr/bin/env python3
"""Check verified restore evidence from a trusted successful workflow run.

The caller supplies the completion time of that exact run; file timestamps
and downloaded artifact contents alone cannot prove freshness or provenance.
"""
import argparse
import json
import sys
from datetime import datetime, timezone
from pathlib import Path

FIELDS = {"schema_version", "reconciliation_verified", "snapshot_age_seconds",
          "restore_elapsed_seconds"}
MAX_RECORD_BYTES = 4096


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate health field")
        result[key] = value
    return result


def check_health(path, completed_at, max_evidence_age, max_snapshot_age,
                 max_restore_elapsed, *, now=None):
    if any(type(n) is not int or n <= 0
           for n in (max_evidence_age, max_snapshot_age, max_restore_elapsed)):
        raise ValueError("budgets must be positive integers")
    with path.open("rb") as stream:
        raw = stream.read(MAX_RECORD_BYTES + 1)
    if len(raw) > MAX_RECORD_BYTES:
        raise ValueError("oversized health record")
    record = json.loads(raw.decode("utf-8"), object_pairs_hook=unique_object)
    if type(record) is not dict or set(record) != FIELDS:
        raise ValueError("unexpected health schema")
    if type(record["schema_version"]) is not int or record["schema_version"] != 1:
        raise ValueError("unsupported health schema")
    if record["reconciliation_verified"] is not True:
        raise ValueError("reconciliation not verified")
    for field in ("snapshot_age_seconds", "restore_elapsed_seconds"):
        if type(record[field]) is not int or record[field] < 0:
            raise ValueError("invalid health timing")
    completed = datetime.fromisoformat(completed_at)
    if completed.tzinfo is None or completed.utcoffset() is None:
        raise ValueError("completion time must include timezone")
    now = datetime.now(timezone.utc) if now is None else now
    age = (now - completed).total_seconds()
    if not 0 <= age <= max_evidence_age:
        raise ValueError("future or stale evidence")
    if record["snapshot_age_seconds"] > max_snapshot_age:
        raise ValueError("snapshot age budget exceeded")
    if record["restore_elapsed_seconds"] > max_restore_elapsed:
        raise ValueError("restore elapsed budget exceeded")
    return {"evidence_age_seconds": int(age),
            "snapshot_age_seconds": record["snapshot_age_seconds"],
            "restore_elapsed_seconds": record["restore_elapsed_seconds"]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("artifact", type=Path)
    parser.add_argument("--completed-at", required=True,
                        help="timezone-aware completion time of the exact trusted successful run")
    parser.add_argument("--max-evidence-age-seconds", type=int, required=True)
    parser.add_argument("--max-snapshot-age-seconds", type=int, required=True)
    parser.add_argument("--max-restore-elapsed-seconds", type=int, required=True)
    args = parser.parse_args()
    try:
        result = check_health(args.artifact, args.completed_at,
                              args.max_evidence_age_seconds,
                              args.max_snapshot_age_seconds,
                              args.max_restore_elapsed_seconds)
    except (OSError, ValueError, TypeError, RecursionError, OverflowError):
        print("Restore health evidence missing, invalid, stale or outside budget.",
              file=sys.stderr)
        return 1
    print(json.dumps({"healthy": True, **result}, sort_keys=True))
    return 0


if __name__ == "__main__":
    sys.exit(main())
