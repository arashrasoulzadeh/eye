#!/usr/bin/env python3
"""Check required restore-job configuration without accessing external services."""
import os
import sys


REQUIRED = {
    "DRILL_DATABASE_URL": "EYE_DRILL_DATABASE_URL",
    "DRILL_AGE_IDENTITY": "EYE_DRILL_AGE_IDENTITY",
    "BACKUP_AWS_ACCESS_KEY_ID": "BACKUP_AWS_ACCESS_KEY_ID",
    "BACKUP_AWS_SECRET_ACCESS_KEY": "BACKUP_AWS_SECRET_ACCESS_KEY",
}


def configuration_errors(env):
    errors = [f"Required configuration missing: {name}"
              for key, name in REQUIRED.items() if not env.get(key, "").strip()]
    event = env.get("GITHUB_EVENT_NAME")
    if event not in ("schedule", "workflow_dispatch"):
        errors.append("Unsupported restore job event.")
        return errors
    prefix = env.get("BACKUP_PREFIX_URI", "")
    source = prefix if event == "schedule" and prefix else env.get("BACKUP_URI", "")
    if not source.startswith("s3://") or not source[5:].strip():
        errors.append("Missing or invalid backup source; configure the scheduled prefix or explicit dump URI.")
    return errors


def main():
    errors = configuration_errors(os.environ)
    for error in errors:
        print(f"::error::{error}", file=sys.stderr)
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
