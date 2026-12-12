"""Read-only checks of trusted, previously verified restore artifacts."""
import importlib.util
import json
import pathlib
import tempfile
import unittest
from datetime import datetime, timedelta, timezone

ROOT = pathlib.Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("restore_health_check", ROOT / "deploy/backup/restore-health-check.py")
health = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(health)


class RestoreHealthCheckTests(unittest.TestCase):
    def setUp(self):
        self.now = datetime(2026, 12, 12, 12, tzinfo=timezone.utc)
        self.record = {
            "schema_version": 1,
            "reconciliation_verified": True,
            "snapshot_age_seconds": 500,
            "restore_elapsed_seconds": 12,
        }
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.path = pathlib.Path(self.directory.name) / "restore-health.json"

    def check(self, record=None, *, completed=None):
        self.path.write_text(json.dumps(self.record if record is None else record))
        return health.check_health(self.path, completed or self.now.isoformat(),
                                   3600, 500, 12, now=self.now)

    def test_exact_budget_and_freshness_boundaries(self):
        result = self.check(completed=(self.now - timedelta(hours=1)).isoformat())
        self.assertEqual(result, {"evidence_age_seconds": 3600,
                                 "snapshot_age_seconds": 500,
                                 "restore_elapsed_seconds": 12})

    def test_stale_future_naive_and_invalid_completion_times(self):
        for completed in ((self.now-timedelta(seconds=3601)).isoformat(),
                          (self.now+timedelta(seconds=1)).isoformat(),
                          "2026-12-12T12:00:00", "invalid"):
            with self.subTest(completed=completed), self.assertRaises(ValueError):
                self.check(completed=completed)

    def test_invalid_records_and_exceeded_budgets(self):
        for changes in ({"schema_version": True}, {"schema_version": 2},
                        {"reconciliation_verified": 1}, {"reconciliation_verified": False},
                        {"snapshot_age_seconds": -1}, {"snapshot_age_seconds": 501},
                        {"restore_elapsed_seconds": 13}, {"restore_elapsed_seconds": True},
                        {"restore_elapsed_seconds": 1.0}, {"unknown": "private fixture"}):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                self.check({**self.record, **changes})

    def test_missing_duplicate_oversized_and_malformed_records(self):
        for raw in ('{}', '{"schema_version":1,"schema_version":1}',
                    json.dumps(self.record)[:-1] + ',"snapshot_age_seconds":500}',
                    json.dumps(self.record) + ' {}', 'null', ' ' * 4097):
            self.path.write_text(raw)
            with self.subTest(raw=raw[:80]), self.assertRaises(ValueError):
                health.check_health(self.path, self.now.isoformat(), 3600, 500, 12, now=self.now)

    def test_invalid_limits(self):
        self.path.write_text(json.dumps(self.record))
        for budgets in ((0,500,12),(3600,-1,12),(3600,500,True)):
            with self.subTest(budgets=budgets), self.assertRaises(ValueError):
                health.check_health(self.path, self.now.isoformat(), *budgets, now=self.now)


if __name__ == "__main__":
    unittest.main()
