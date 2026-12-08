import datetime as dt
import importlib.util
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("scheduled_export", Path(__file__).resolve().parents[2] / "deploy/scheduled_export.py")
export = importlib.util.module_from_spec(spec)
spec.loader.exec_module(export)

TODAY = dt.date(2026, 12, 8)
DAY = TODAY - dt.timedelta(days=1)
START, END = 1796601600000, 1796687999999
ROW = {"EventID":"e1","TenantID":"tenant-a","SessionID":"s1","EventName":"=formula","ClientTS":START+1,"Payload":"{}","Dims":"{}"}

class ScheduledExportTest(unittest.TestCase):
    def test_exact_utc_window(self):
        self.assertEqual(export.day_bounds(DAY), (START, END))

    def test_validate_rejects_foreign_or_incomplete_rows(self):
        self.assertEqual(export.validate_rows([ROW], "tenant-a", "", START, END, 1), [ROW])
        for rows in ([dict(ROW,TenantID="other")], [dict(ROW,ClientTS=END+1)], [ROW,ROW], None):
            with self.assertRaises(export.ExportError):
                export.validate_rows(rows, "tenant-a", "", START, END, 1)
        with self.assertRaises(export.ExportError):
            export.validate_rows([ROW], "tenant-a", "other", START, END, 1)

    def test_local_export_is_private_idempotent_and_prunes_only_owned_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            args = dict(endpoint="https://eye.example",key="fixture",tenant="tenant-a",event="",day=DAY,today=TODAY,directory=directory,format="json",limit=1,retention_days=7)
            with patch.object(export,"fetch_rows",return_value=[ROW]) as fetch:
                first = export.run_export(**args)
                self.assertEqual(json.loads(first.read_text()),[ROW])
                self.assertEqual(first.stat().st_mode & 0o777,0o600)
                prefix = first.name.rsplit("-",3)[0]
                stale = directory / (prefix+"-2026-11-01.json")
                stale.write_text("stale")
                foreign = directory / "other-2026-11-01.json"
                foreign.write_text("foreign")
                self.assertEqual(export.run_export(**args),first)
                self.assertEqual(fetch.call_count,1)
                self.assertFalse(stale.exists())
                self.assertTrue(foreign.exists())

    def test_failure_leaves_no_export(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory=Path(tmp)
            with patch.object(export,"fetch_rows",side_effect=export.ExportError("fixture")):
                with self.assertRaises(export.ExportError):
                    export.run_export("https://eye.example","fixture","tenant-a","",DAY,TODAY,directory,"json",1,7)
            self.assertEqual(list(directory.glob("*.json")),[])

    def test_csv_escapes_spreadsheet_formulas(self):
        self.assertIn("'=formula",export.encode_rows([ROW],"csv").decode("utf-8"))

    def test_endpoint_validation(self):
        for endpoint in ("http://eye.example","https://user:pass@eye.example","https://eye.example?x=1","file:///etc/passwd"):
            with self.assertRaises(export.ExportError):
                export.export_url(endpoint,"tenant-a","",START,END,1)
        self.assertIn("complete=true",export.export_url("http://127.0.0.1:8080","tenant-a","",START,END,1))

if __name__ == "__main__":
    unittest.main()
