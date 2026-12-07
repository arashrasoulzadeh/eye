import importlib.util
import io
import json
from pathlib import Path
import tempfile
import subprocess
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

    def test_only_exact_reviewed_historical_fixture_is_exempt(self):
        item = {"RuleID": "curl-auth-header", "File": ".github/workflows/e2e-compose.yml",
                "StartLine": 37, "Commit": "49840fbc3e976122674c229d3a491533479d1825"}
        with tempfile.TemporaryDirectory() as work:
            report = Path(work) / "report.json"
            report.write_text(json.dumps([item]))
            with redirect_stdout(io.StringIO()):
                self.assertEqual(MODULE.summarize(report, "history"), 0)
                self.assertEqual(MODULE.summarize(report, "tree"), 1)
                for change in ({"StartLine": 38}, {"Commit": "a" * 40},
                               {"File": "other.yml"}, {"RuleID": "other-rule"}):
                    report.write_text(json.dumps([{**item, **change}]))
                    self.assertEqual(MODULE.summarize(report, "history"), 1)

    def test_invalid_report_is_not_a_clean_scan(self):
        with tempfile.TemporaryDirectory() as work:
            report = Path(work) / "report.json"
            for value in ("not json", "{}", '[{"RuleID": "fixture"}]'):
                report.write_text(value)
                with self.assertRaises((ValueError, KeyError)):
                    MODULE.summarize(report, "history")

    def test_tracked_tree_uses_exact_blob_bytes_not_archive_attributes(self):
        with tempfile.TemporaryDirectory() as work:
            root = Path(work) / "repo"
            root.mkdir()
            output = Path(work) / "tree"
            output.mkdir()
            def git(*args):
                return subprocess.check_output(["git", "-C", str(root), *args], stderr=subprocess.DEVNULL)
            git("init", "-q")
            git("config", "user.name", "Fixture")
            git("config", "user.email", "fixture@example.invalid")
            (root / ".gitattributes").write_text("hidden.txt export-ignore\nversion.txt export-subst\n")
            (root / "hidden.txt").write_bytes(b"committed fixture")
            (root / "version.txt").write_bytes(b"$Format:%H$\n")
            (root / "nested").mkdir()
            (root / "nested" / "data file").write_bytes(b"binary\x00fixture")
            (root / "link").symlink_to("hidden.txt")
            git("add", ".")
            git("commit", "-qm", "fixture")
            (root / "hidden.txt").write_bytes(b"uncommitted change")
            (root / "local-only").write_bytes(b"untracked fixture")
            MODULE.materialize_tracked_tree(root, output)
            self.assertEqual((output / "hidden.txt").read_bytes(), b"committed fixture")
            self.assertEqual((output / "version.txt").read_bytes(), b"$Format:%H$\n")
            self.assertEqual((output / "nested" / "data file").read_bytes(), b"binary\x00fixture")
            self.assertEqual((output / "link").read_bytes(), b"hidden.txt")
            self.assertFalse((output / "link").is_symlink())
            self.assertFalse((output / "local-only").exists())
            self.assertFalse((output / ".git").exists())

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
