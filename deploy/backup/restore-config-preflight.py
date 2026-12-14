#!/usr/bin/env python3
"""Check required restore-job configuration without accessing external services."""
import os
import sys

from backup_source import parse_backup_prefix, validate_backup_object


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
    try:
        if event == "schedule" and prefix:
            parse_backup_prefix(prefix)
        else:
            validate_backup_object(env.get("BACKUP_URI", ""))
    except ValueError:
        errors.append("Missing or invalid backup source; configure the scheduled prefix or explicit dump URI.")
    return errors


def main():
    errors = configuration_errors(os.environ)
    for error in errors:
        print(f"::error::{error}", file=sys.stderr)
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
