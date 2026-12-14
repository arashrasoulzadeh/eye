#!/usr/bin/env python3
"""Check required restore-job configuration without accessing external services."""
import os
import re
import sys

from backup_source import parse_backup_prefix, validate_backup_object
from restore_target import validate_restore_target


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
    target = env.get("DRILL_DATABASE_URL", "")
    if target.strip():
        try:
            validate_restore_target(target)
        except ValueError as error:
            errors.append(str(error))
    prefix = env.get("BACKUP_PREFIX_URI", "")
    try:
        if event == "schedule" and prefix:
            parse_backup_prefix(prefix)
        else:
            validate_backup_object(env.get("BACKUP_URI", ""))
    except ValueError:
        errors.append("Missing or invalid backup source; configure the scheduled prefix or explicit dump URI.")
    # Match the downstream restore and reconciliation limits. Scheduled jobs
    # must always enforce snapshot freshness; manual restores may omit it.
    age = env.get("DRILL_MAX_SNAPSHOT_AGE_SECONDS", "")
    if (event == "schedule" or age) and (
            not re.fullmatch(r"[0-9]{1,7}", age) or not 1 <= int(age) <= 2678400):
        errors.append("DRILL_MAX_SNAPSHOT_AGE_SECONDS must be an integer from 1 to 2678400.")
    duration = env.get("DRILL_MAX_RESTORE_SECONDS", "")
    if duration and (not re.fullmatch(r"[1-9][0-9]{0,3}", duration) or int(duration) > 3600):
        errors.append("DRILL_MAX_RESTORE_SECONDS must be an integer from 1 to 3600.")
    version = env.get("DRILL_TIMESCALE_VERSION", "")
    if version and not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        errors.append("DRILL_TIMESCALE_VERSION must be a release version (major.minor.patch).")
    return errors


def main():
    errors = configuration_errors(os.environ)
    for error in errors:
        print(f"::error::{error}", file=sys.stderr)
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
