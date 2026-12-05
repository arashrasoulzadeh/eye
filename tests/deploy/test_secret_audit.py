import importlib.util
import io
import json
from pathlib import Path
import tempfile
import unittest
from contextlib import redirect_stdout

ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("secret_audit", ROOT / "deploy" / "secret-audit.py")
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


class SecretAuditTest(unittest.TestCase):
    def test_findings_report_only_location_and_rule_not_secret_content(self):
        with tempfile.TemporaryDirectory() as work:
            report = Path(work) / "report.json"
            report.write_text(json.dumps([{
                "RuleID": "fixture",
                "File": "config/example.txt",
                "StartLine": 7,
                "Commit": "a" * 40,
                "Secret": "NEVER_EMIT_THIS_FIXTURE",
                "Match": "NEVER_EMIT_THIS_FIXTURE",
                "Description": "NEVER_EMIT_THIS_FIXTURE",
                "Message": "NEVER_EMIT_THIS_FIXTURE",
                "Author": "NEVER_EMIT_THIS_FIXTURE",
            }]))
            out = io.StringIO()
            with redirect_stdout(out):
                self.assertEqual(MODULE.summarize(report, "history"), 1)
            value = out.getvalue()
            self.assertIn("config/example.txt", value)
            self.assertIn("fixture", value)
            self.assertNotIn("NEVER_EMIT_THIS_FIXTURE", value)
            self.assertIn("findings=1", value)

    def test_invalid_report_is_not_a_clean_scan(self):
        with tempfile.TemporaryDirectory() as work:
            report = Path(work) / "report.json"
            for value in ("not json", "{}", '[{"RuleID": "fixture"}]'):
                report.write_text(value)
                with self.assertRaises((ValueError, KeyError)):
                    MODULE.summarize(report, "history")

    def test_empty_report_returns_zero(self):
        with tempfile.TemporaryDirectory() as work:
            report = Path(work) / "report.json"
            report.write_text("[]")
            out = io.StringIO()
            with redirect_stdout(out):
                self.assertEqual(MODULE.summarize(report, "tree"), 0)
            self.assertIn("findings=0", out.getvalue())


if __name__ == "__main__":
    unittest.main()
