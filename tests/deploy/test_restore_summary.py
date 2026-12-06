import pathlib
import subprocess
import sys
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).resolve().parents[2] / "deploy/backup/restore-summary.py"


class RestoreSummaryTests(unittest.TestCase):
    def run_summary(self, text):
        with tempfile.TemporaryDirectory() as directory:
            result = pathlib.Path(directory) / "result"
            result.write_text(text)
            return subprocess.run([sys.executable, str(SCRIPT), str(result)], capture_output=True, text=True)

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

    def test_reject_incomplete_duplicate_and_untrusted_fields(self):
        valid = 'reconciliation_verified=true\nsnapshot_age_seconds=500\nrestore_elapsed_seconds=12\nrestore drill passed\n'
        for text in (valid.replace("restore drill passed", ""), valid.replace("true", "false"),
                     valid.replace("500", "500<script>"), valid + "snapshot_age_seconds=5\n",
                     valid.replace("12", "-1"), valid.replace("500", "9" * 100)):
            with self.subTest(text=text):
                result = self.run_summary(text)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(result.stdout, "")


if __name__ == "__main__":
    unittest.main()
