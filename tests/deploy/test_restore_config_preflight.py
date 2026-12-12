"""Offline checks for the actual restore job's configuration gate."""
import os
import pathlib
import subprocess
import sys
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "deploy/backup/restore-config-preflight.py"


class RestoreConfigPreflightTests(unittest.TestCase):
    def run_check(self, **overrides):
        env = dict(os.environ, GITHUB_EVENT_NAME="schedule",
                   DRILL_DATABASE_URL="PRIVATE_DATABASE_FIXTURE",
                   DRILL_AGE_IDENTITY="PRIVATE_IDENTITY_FIXTURE",
                   BACKUP_AWS_ACCESS_KEY_ID="PRIVATE_ACCESS_FIXTURE",
                   BACKUP_AWS_SECRET_ACCESS_KEY="PRIVATE_SECRET_FIXTURE",
                   BACKUP_PREFIX_URI="s3://fixture/prefix", BACKUP_URI="")
        env.update(overrides)
        result = subprocess.run([sys.executable, str(SCRIPT)], env=env,
                                capture_output=True, text=True, timeout=5)
        self.assertNotIn("PRIVATE_", result.stdout + result.stderr)
        return result

    def test_schedule_accepts_prefix_or_legacy_uri(self):
        self.assertEqual(self.run_check().returncode, 0)
        self.assertEqual(self.run_check(BACKUP_PREFIX_URI="", BACKUP_URI="s3://fixture/dump").returncode, 0)

    def test_missing_credentials_report_only_configuration_names(self):
        result = self.run_check(DRILL_DATABASE_URL="", DRILL_AGE_IDENTITY=" ",
                                BACKUP_AWS_ACCESS_KEY_ID="", BACKUP_AWS_SECRET_ACCESS_KEY="")
        self.assertNotEqual(result.returncode, 0)
        for name in ("EYE_DRILL_DATABASE_URL", "EYE_DRILL_AGE_IDENTITY",
                     "BACKUP_AWS_ACCESS_KEY_ID", "BACKUP_AWS_SECRET_ACCESS_KEY"):
            self.assertIn(name, result.stderr)

    def test_manual_requires_explicit_uri_and_ignores_prefix(self):
        self.assertNotEqual(self.run_check(GITHUB_EVENT_NAME="workflow_dispatch").returncode, 0)
        self.assertEqual(self.run_check(GITHUB_EVENT_NAME="workflow_dispatch",
                                        BACKUP_URI="s3://fixture/dump").returncode, 0)

    def test_invalid_selected_source_fails_without_fallback_or_echo(self):
        for prefix, uri in (("PRIVATE_BAD_PREFIX", "s3://fixture/dump"),
                            ("s3://", "s3://fixture/dump"), ("", "PRIVATE_BAD_URI"), ("", "")):
            with self.subTest(prefix=prefix, uri=uri):
                result = self.run_check(BACKUP_PREFIX_URI=prefix, BACKUP_URI=uri)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("backup source", result.stderr)

    def test_unexpected_event_is_rejected(self):
        self.assertNotEqual(self.run_check(GITHUB_EVENT_NAME="pull_request").returncode, 0)


if __name__ == "__main__":
    unittest.main()
