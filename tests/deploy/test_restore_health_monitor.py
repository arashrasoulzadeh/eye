"""Offline workflow provenance and health-monitor tests; no GitHub credentials."""
import importlib.util
import io
import json
from datetime import datetime, timezone
from pathlib import Path
import unittest
import zipfile

ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("monitor", ROOT / "deploy/backup/restore-health-monitor.py")
monitor = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(monitor)

REPO = "example/eye"
BASE = f"repos/{REPO}/actions"
LATEST = BASE + "/workflows/restore-drill.yml/runs?event=schedule&branch=main&per_page=1"
JOBS = BASE + "/runs/42/attempts/2/jobs?per_page=100"
ARTIFACTS = BASE + "/runs/42/artifacts?name=restore-health&per_page=100"
DOWNLOAD = BASE + "/artifacts/17/zip"
NOW = datetime(2026, 12, 12, 12, tzinfo=timezone.utc)


class RestoreHealthMonitorTests(unittest.TestCase):
    def setUp(self):
        self.run = dict(id=42, run_attempt=2, event="schedule", head_branch="main",
                        status="completed", conclusion="success")
        self.job = dict(name="restore-drill", run_id=42, status="completed", conclusion="success",
                        started_at="2026-12-12T10:00:00Z", completed_at="2026-12-12T11:00:00Z")
        self.artifact = dict(id=17, name="restore-health", expired=False, size_in_bytes=200,
                             created_at="2026-12-12T10:59:00Z")
        self.record = dict(schema_version=1, reconciliation_verified=True,
                           snapshot_age_seconds=500, restore_elapsed_seconds=12)
        self.calls = []
        self.latest = [self.run]
        self.jobs = [self.job]
        self.artifacts = [self.artifact]
        self.extra_file = False
        self.archive_name = "restore-health.json"

    def api(self, endpoint):
        self.calls.append(endpoint)
        if endpoint == LATEST:
            return json.dumps({"workflow_runs": self.latest}).encode()
        if endpoint == JOBS:
            return json.dumps({"total_count": len(self.jobs), "jobs": self.jobs}).encode()
        if endpoint == ARTIFACTS:
            return json.dumps({"total_count": len(self.artifacts), "artifacts": self.artifacts}).encode()
        if endpoint == DOWNLOAD:
            out = io.BytesIO()
            with zipfile.ZipFile(out, "w") as archive:
                archive.writestr(self.archive_name, json.dumps(self.record))
                if self.extra_file:
                    archive.writestr("unexpected.txt", "fixture")
            return out.getvalue()
        self.fail(f"Unexpected API endpoint: {endpoint}")

    def check(self):
        return monitor.check_latest(REPO, 3600, 500, 12, now=NOW, api=self.api)

    def test_exact_run_attempt_and_artifact_are_checked(self):
        self.assertEqual(self.check(), dict(run_id=42, run_attempt=2,
                                           evidence_age_seconds=3600,
                                           snapshot_age_seconds=500, restore_elapsed_seconds=12))
        self.assertEqual(self.calls, [LATEST, JOBS, ARTIFACTS, DOWNLOAD, LATEST])

    def test_missing_failed_running_or_wrong_run_never_downloads_evidence(self):
        for changes in (None, {"conclusion": "failure"}, {"status": "in_progress"},
                        {"event": "workflow_dispatch"}, {"head_branch": "feature"}):
            with self.subTest(changes=changes):
                self.latest = [] if changes is None else [{**self.run, **changes}]
                self.calls.clear()
                with self.assertRaises(ValueError):
                    self.check()
                self.assertEqual(self.calls, [LATEST])

    def test_restore_job_must_be_unique_successful_and_fresh(self):
        for jobs in ([], [self.job, self.job], [{**self.job, "conclusion": "failure"}],
                     [{**self.job, "run_id": 9}], [{**self.job, "completed_at": "2026-12-12T10:59:59Z"}]):
            with self.subTest(jobs=jobs):
                self.jobs = jobs
                self.calls.clear()
                with self.assertRaises(ValueError):
                    self.check()
                self.assertNotIn(DOWNLOAD, self.calls)

    def test_missing_expired_duplicate_oversized_or_wrong_attempt_artifact(self):
        for artifacts in ([], [self.artifact, self.artifact], [{**self.artifact, "expired": True}],
                          [{**self.artifact, "size_in_bytes": 65537}],
                          [{**self.artifact, "created_at": "2026-12-12T09:59:59Z"}],
                          [{**self.artifact, "created_at": "2026-12-12T11:00:01Z"}]):
            with self.subTest(artifacts=artifacts):
                self.artifacts = artifacts
                self.calls.clear()
                with self.assertRaises(ValueError):
                    self.check()
                self.assertNotIn(DOWNLOAD, self.calls)

    def test_archive_shape_and_health_budgets_are_enforced(self):
        self.extra_file = True
        with self.assertRaises(ValueError):
            self.check()
        self.extra_file = False
        self.archive_name = "../restore-health.json"
        with self.assertRaises(ValueError):
            self.check()
        self.archive_name = "restore-health.json"
        self.record["snapshot_age_seconds"] = 501
        with self.assertRaises(ValueError):
            self.check()
        self.record["snapshot_age_seconds"] = 500
        self.record["reconciliation_verified"] = False
        with self.assertRaises(ValueError):
            self.check()

    def test_newer_run_starting_during_download_invalidates_result(self):
        def api(endpoint):
            response = self.api(endpoint)
            if endpoint == DOWNLOAD:
                self.latest = [{**self.run, "id": 43, "status": "queued", "conclusion": None}]
            return response
        with self.assertRaises(ValueError):
            monitor.check_latest(REPO, 3600, 500, 12, now=NOW, api=api)


if __name__ == "__main__":
    unittest.main()
