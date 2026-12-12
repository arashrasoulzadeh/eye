import json
import os
import pathlib
import subprocess
import sys
import tempfile
import textwrap
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "deploy/backup/restore-summary.py"


class RestoreSummaryTests(unittest.TestCase):
    def run_summary(self, text, *args):
        with tempfile.TemporaryDirectory() as directory:
            result = pathlib.Path(directory) / "result"
            result.write_text(text)
            return subprocess.run([sys.executable, str(SCRIPT), str(result), *args], capture_output=True, text=True)

    def test_only_allowlisted_measurements_are_emitted(self):
        result = self.run_summary('{"tenants":12345}\npostgresql://private.example\n'
                                  'reconciliation_verified=true\n'
                                  'snapshot_age_seconds=500\n'
                                  'restore_elapsed_seconds=12\nrestore drill passed\n')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("500", result.stdout)
        self.assertIn("12", result.stdout)
        self.assertNotIn("12345", result.stdout)
        self.assertNotIn("private.example", result.stdout)

    def test_structured_health_record_is_allowlisted_and_requires_verification(self):
        valid = ('{"tenants":12345}\npostgresql://private.example\n'
                 'reconciliation_verified=true\nsnapshot_age_seconds=500\n'
                 'restore_elapsed_seconds=12\nrestore drill passed\n')
        result = self.run_summary(valid, "--json")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout), {
            "schema_version": 1,
            "reconciliation_verified": True,
            "snapshot_age_seconds": 500,
            "restore_elapsed_seconds": 12,
        })
        failed = self.run_summary(valid.replace("restore drill passed", ""), "--json")
        self.assertNotEqual(failed.returncode, 0)
        self.assertEqual(failed.stdout, "")

    def test_reject_incomplete_duplicate_and_untrusted_fields(self):
        valid = 'reconciliation_verified=true\nsnapshot_age_seconds=500\nrestore_elapsed_seconds=12\nrestore drill passed\n'
        for text in (valid.replace("restore drill passed", ""), valid.replace("true", "false"),
                     valid.replace("500", "500<script>"), valid + "snapshot_age_seconds=5\n",
                     valid.replace("12", "-1"), valid.replace("500", "9" * 100)):
            with self.subTest(text=text):
                result = self.run_summary(text)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(result.stdout, "")

    def test_restore_health_artifact_outlives_monthly_evidence_budget(self):
        workflow = (ROOT / ".github/workflows/restore-drill.yml").read_text()
        publication = workflow.split("      - name: Publish verified restore health record\n", 1)[1]
        publication = publication.split("      - name:", 1)[0]
        retention = [line.strip().split(":", 1)[1].strip()
                     for line in publication.splitlines()
                     if line.strip().startswith("retention-days:")]
        self.assertEqual(len(retention), 1)
        # The documented 35-day freshness budget must not exceed storage lifetime.
        self.assertGreaterEqual(int(retention[0]), 35)

    def test_workflow_does_not_publish_raw_restore_diagnostics(self):
        workflow = (ROOT / ".github/workflows/restore-drill.yml").read_text()
        step = workflow.split("      - name: Run isolated encrypted restore drill\n", 1)[1]
        step = step.split("      - name:", 1)[0].split("        run: |\n", 1)[1]
        command = textwrap.dedent(step)
        for exit_code in (0, 1):
            with self.subTest(exit_code=exit_code), tempfile.TemporaryDirectory() as directory:
                root = pathlib.Path(directory)
                (root / "eye-backup").mkdir()
                docker = root / "docker"
                docker.write_text("#!/bin/sh\n"
                                  "printf '%s\\n' PRIVATE_ROW_FIXTURE reconciliation_verified=true "
                                  "snapshot_age_seconds=500 restore_elapsed_seconds=12 'restore drill passed'\n"
                                  "echo PRIVATE_DIAGNOSTIC_FIXTURE >&2\n"
                                  "exit \"$DRILL_FIXTURE_EXIT\"\n")
                docker.chmod(0o700)
                summary = root / "summary"
                env = dict(os.environ, PATH=str(root) + os.pathsep + os.environ["PATH"],
                           RUNNER_TEMP=str(root), GITHUB_STEP_SUMMARY=str(summary),
                           DRILL_AGE_IDENTITY="synthetic fixture", DRILL_FIXTURE_EXIT=str(exit_code))
                result = subprocess.run(["bash", "-c", command], cwd=ROOT, env=env,
                                        capture_output=True, text=True, timeout=10)
                self.assertEqual(result.returncode == 0, exit_code == 0)
                output = result.stdout + result.stderr + (summary.read_text() if summary.exists() else "")
                self.assertNotIn("PRIVATE_ROW_FIXTURE", output)
                self.assertNotIn("PRIVATE_DIAGNOSTIC_FIXTURE", output)
                self.assertFalse((root / "eye-backup/identity").exists())
                health = root / "eye-backup" / "restore-health.json"
                if exit_code == 0:
                    self.assertIn("Reconciliation: verified", summary.read_text())
                    self.assertEqual(json.loads(health.read_text()), {
                        "schema_version": 1, "reconciliation_verified": True,
                        "snapshot_age_seconds": 500, "restore_elapsed_seconds": 12,
                    })
                else:
                    self.assertFalse(health.exists())
                    self.assertFalse(summary.exists())
                    self.assertIn("Restore drill failed", result.stderr)


if __name__ == "__main__":
    unittest.main()
