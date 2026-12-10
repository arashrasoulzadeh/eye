"""Print only validated operational timings after a successful restore drill."""
import json
import re
import sys
from pathlib import Path


def read_health(path):
    fields = {}
    prefixes = ("reconciliation_verified=", "snapshot_age_seconds=", "restore_elapsed_seconds=")
    passed = 0
    with path.open(encoding="utf-8") as stream:
        for line in stream:
            line = line.rstrip("\r\n")
            if line == "restore drill passed":
                passed += 1
            for prefix in prefixes:
                if line.startswith(prefix):
                    if prefix in fields:
                        raise ValueError("duplicate result")
                    fields[prefix] = line[len(prefix):]
    if passed != 1 or fields.get("reconciliation_verified=") != "true":
        raise ValueError("unverified result")
    age = fields.get("snapshot_age_seconds=", "")
    elapsed = fields.get("restore_elapsed_seconds=", "")
    if not re.fullmatch(r"-?[0-9]{1,12}", age) or not re.fullmatch(r"[0-9]{1,12}", elapsed):
        raise ValueError("invalid timing")
    return {
        "schema_version": 1,
        "reconciliation_verified": True,
        "snapshot_age_seconds": int(age),
        "restore_elapsed_seconds": int(elapsed),
    }


def summarize(path):
    health = read_health(path)
    age = health["snapshot_age_seconds"]
    elapsed = health["restore_elapsed_seconds"]
    return ("### PostgreSQL restore drill\n\n"
            "- Reconciliation: verified\n"
            f"- Snapshot age at verification: {int(age)} seconds\n"
            f"- Restore and verification elapsed: {int(elapsed)} seconds\n\n"
            "These are observed drill timings, not guaranteed RPO/RTO. "
            "Download, preflight and cleanup are outside the restore elapsed measurement.\n")


if __name__ == "__main__":
    try:
        if len(sys.argv) == 3 and sys.argv[2] == "--json":
            print(json.dumps(read_health(Path(sys.argv[1])), sort_keys=True))
        elif len(sys.argv) == 2:
            print(summarize(Path(sys.argv[1])), end="")
        else:
            raise ValueError("one result file and optional --json required")
    except (OSError, UnicodeError, ValueError):
        print("Restore drill summary could not be verified.", file=sys.stderr)
        sys.exit(1)
