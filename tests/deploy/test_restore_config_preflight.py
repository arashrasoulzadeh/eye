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
                   DRILL_DATABASE_URL="postgresql://drill:PRIVATE_PASSWORD@isolated.test/postgres?sslmode=verify-full",
                   DRILL_AGE_IDENTITY="PRIVATE_IDENTITY_FIXTURE",
                   BACKUP_AWS_ACCESS_KEY_ID="PRIVATE_ACCESS_FIXTURE",
                   BACKUP_AWS_SECRET_ACCESS_KEY="PRIVATE_SECRET_FIXTURE",
                   BACKUP_PREFIX_URI="s3://fixture/prefix", BACKUP_URI="",
                   DRILL_MAX_SNAPSHOT_AGE_SECONDS="172800",
                   DRILL_MAX_RESTORE_SECONDS="", DRILL_TIMESCALE_VERSION="")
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

    def test_schedule_rejects_malformed_prefixes_before_listing(self):
        for prefix in ("s3://fixture", "s3://fixture/", "s3://fixture/../daily",
                       "s3://fixture/daily//other", "s3://fixture/daily?PRIVATE_QUERY=1",
                       "s3://fixture/daily\nPRIVATE_CONTROL", "s3://Fixture/daily"):
            with self.subTest(prefix=prefix):
                result = self.run_check(BACKUP_PREFIX_URI=prefix, BACKUP_URI="s3://fixture/dump")
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("backup source", result.stderr)
        self.assertEqual(self.run_check(BACKUP_PREFIX_URI="s3://fixture/daily/").returncode, 0)

    def test_manual_requires_an_object_key_not_a_bucket_or_directory(self):
        for uri in ("s3://fixture", "s3:///object", "s3://fixture/", "s3://fixture/folder/",
                    "s3://fixture/   ", "s3://fixture/dump\nPRIVATE_CONTROL"):
            with self.subTest(uri=uri):
                result = self.run_check(GITHUB_EVENT_NAME="workflow_dispatch", BACKUP_URI=uri)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("backup source", result.stderr)
        self.assertEqual(self.run_check(GITHUB_EVENT_NAME="workflow_dispatch",
                                        BACKUP_URI="s3://fixture/daily/backup name-آزمایش.dump.age").returncode, 0)

    def test_invalid_restore_budgets_and_version_fail_before_external_access(self):
        for field, values in (
                ("DRILL_MAX_SNAPSHOT_AGE_SECONDS", ("0", "2678401", "1.5", "PRIVATE_INVALID", "")),
                ("DRILL_MAX_RESTORE_SECONDS", ("0", "3601", "01", "-1", "PRIVATE_INVALID")),
                ("DRILL_TIMESCALE_VERSION", ("2.17", "2.17.1-dev", "PRIVATE_INVALID"))):
            for value in values:
                with self.subTest(field=field, value=value):
                    result = self.run_check(**{field: value})
                    self.assertNotEqual(result.returncode, 0)
                    self.assertIn(field, result.stderr)

    def test_valid_restore_budgets_and_version(self):
        for age, duration in (("1", "1"), ("2678400", "3600"), ("0000001", "")):
            with self.subTest(age=age, duration=duration):
                self.assertEqual(self.run_check(DRILL_MAX_SNAPSHOT_AGE_SECONDS=age,
                                                DRILL_MAX_RESTORE_SECONDS=duration,
                                                DRILL_TIMESCALE_VERSION="2.17.1").returncode, 0)
        self.assertEqual(self.run_check(GITHUB_EVENT_NAME="workflow_dispatch",
                                        BACKUP_URI="s3://fixture/dump",
                                        DRILL_MAX_SNAPSHOT_AGE_SECONDS="").returncode, 0)

    def test_invalid_database_targets_fail_before_external_access(self):
        for url in (
                "postgresql://drill@isolated.test/live",
                "postgresql://drill@isolated.test/postgres?dbname=live",
                "postgresql://drill@isolated.test/postgres?host=other",
                "postgresql://drill@isolated.test/postgres?sslmode=require&sslmode=disable",
                "postgresql://drill@isolated.test:99999/postgres",
                "postgresql://drill@isolated.test:0/postgres",
                "postgresql://drill@isolated.test,other/postgres",
                "postgresql://drill@%2Ftmp/postgres",
                "postgresql://drill@isolated.test/postgres\n",
                "postgresql://drill@isolated.test/postgres#PRIVATE_FRAGMENT"):
            with self.subTest(url=url):
                result = self.run_check(DRILL_DATABASE_URL=url)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("DRILL_DATABASE_URL", result.stderr)

    def test_valid_single_database_targets(self):
        for url in (
                "postgresql://drill:PRIVATE%40pass@isolated.test/postgres?sslmode=verify-full",
                "postgres://drill@[::1]:5432/postgres?sslmode=disable",
                "postgresql://isolated.test/postgres?application_name=restore%20drill&connect_timeout=10"):
            with self.subTest(url=url):
                self.assertEqual(self.run_check(DRILL_DATABASE_URL=url).returncode, 0)

    def test_unexpected_event_is_rejected(self):
        self.assertNotEqual(self.run_check(GITHUB_EVENT_NAME="pull_request").returncode, 0)


if __name__ == "__main__":
    unittest.main()
