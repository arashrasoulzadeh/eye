import datetime as dt
import importlib.util
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import tempfile
import threading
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

    def test_http_retry_requires_complete_marker_and_blocks_redirects(self):
        requests = []
        mode = ["retry"]
        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                requests.append(self.path)
                if self.headers.get("x-admin-key") != "fixture":
                    self.send_error(401)
                    return
                if mode[0] == "redirect":
                    self.send_response(302)
                    self.send_header("Location", "/credential-capture")
                    self.end_headers()
                elif mode[0] == "retry" and len(requests) == 1:
                    self.send_response(503)
                    self.send_header("Retry-After", "2")
                    self.end_headers()
                else:
                    self.send_response(200)
                    self.send_header("Content-Type","application/json")
                    if mode[0] != "no-marker":
                        self.send_header("X-Eye-Export-Complete","true")
                    self.end_headers()
                    self.wfile.write(json.dumps([ROW]).encode())

        with ThreadingHTTPServer(("127.0.0.1",0),Handler) as server:
            thread=threading.Thread(target=server.serve_forever,daemon=True)
            thread.start()
            try:
                endpoint=f"http://127.0.0.1:{server.server_port}"
                with patch.object(export.time,"sleep") as sleep:
                    self.assertEqual(export.fetch_rows(endpoint,"fixture","tenant-a","",START,END,1),[ROW])
                    sleep.assert_called_once_with(2)
                for case in ("redirect","no-marker"):
                    requests.clear()
                    mode[0]=case
                    with self.assertRaises(export.ExportError):
                        export.fetch_rows(endpoint,"fixture","tenant-a","",START,END,1)
                    self.assertEqual(len(requests),1)
                    self.assertNotIn("/credential-capture",requests)
            finally:
                server.shutdown()
                thread.join()

    def test_truncated_valid_json_is_not_a_complete_export(self):
        requests = []
        mode = ["truncated"]
        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                requests.append(self.path)
                body = json.dumps([ROW]).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("X-Eye-Export-Complete", "true")
                if mode[0] == "truncated" or (mode[0] == "recover" and len(requests) == 1):
                    self.send_header("Content-Length", str(len(body) + 10))
                elif mode[0] == "duplicate":
                    self.send_header("Content-Length", str(len(body)))
                    self.send_header("Content-Length", str(len(body)))
                else:
                    self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

        with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            try:
                endpoint = f"http://127.0.0.1:{server.server_port}"
                with patch.object(export.time, "sleep") as sleep, tempfile.TemporaryDirectory() as tmp:
                    with self.assertRaises(export.ExportError):
                        export.run_export(endpoint, "fixture", "tenant-a", "", DAY, TODAY, Path(tmp), "json", 1, 7)
                    self.assertEqual(list(Path(tmp).glob("*.json")), [])
                    self.assertEqual(len(requests), 3)
                    self.assertEqual(sleep.call_count, 2)
                    requests.clear()
                    sleep.reset_mock()
                    mode[0] = "recover"
                    self.assertEqual(export.fetch_rows(endpoint, "fixture", "tenant-a", "", START, END, 1), [ROW])
                    self.assertEqual(len(requests), 2)
                    sleep.assert_called_once_with(1)
                    requests.clear()
                    mode[0] = "duplicate"
                    with self.assertRaises(export.ExportError):
                        export.fetch_rows(endpoint, "fixture", "tenant-a", "", START, END, 1)
                    self.assertEqual(len(requests), 1)
            finally:
                server.shutdown()
                thread.join()

    def test_endpoint_rejects_empty_delimiters_and_normalized_controls(self):
        for endpoint in (
            "https://eye.example?", "https://eye.example#",
            "https://eye.example/base?", "https://eye.example/base#",
            " https://eye.example", "https://eye.example/space path",
            "https://eye.example/\tbase", "https://eye.example/\nbase",
            "https://eye.example/\rbase", "https://eye.example/\x00base",
            "https://eye.example/\x7fbase", "https://eye.example\\base",
        ):
            with self.subTest(endpoint=repr(endpoint)):
                with self.assertRaises(export.ExportError):
                    export.export_url(endpoint, "tenant-a", "", START, END, 1)
        self.assertTrue(export.export_url("https://eye.example/base/", "tenant-a", "", START, END, 1)
                        .startswith("https://eye.example/base/export/events?"))
        self.assertTrue(export.export_url("https://eye.example/base%20path", "tenant-a", "", START, END, 1)
                        .startswith("https://eye.example/base%20path/export/events?"))

    def test_invalid_key_cannot_reuse_existing_export(self):
        with tempfile.TemporaryDirectory() as tmp:
            args = dict(endpoint="https://eye.example", key="fixture", tenant="tenant-a",
                        event="", day=DAY, today=TODAY, directory=Path(tmp),
                        format="json", limit=1, retention_days=7)
            with patch.object(export, "fetch_rows", return_value=[ROW]) as fetch:
                original = export.run_export(**args)
                for key in ("", "bad\rkey", "bad\nkey"):
                    with self.assertRaises(export.ExportError):
                        export.run_export(**dict(args, key=key))
                self.assertEqual(fetch.call_count, 1)
                self.assertEqual(json.loads(original.read_text()), [ROW])

    def test_endpoint_validation(self):
        for endpoint in ("http://eye.example","https://user:pass@eye.example","https://eye.example?x=1","file:///etc/passwd"):
            with self.assertRaises(export.ExportError):
                export.export_url(endpoint,"tenant-a","",START,END,1)
        self.assertIn("complete=true",export.export_url("http://127.0.0.1:8080","tenant-a","",START,END,1))

if __name__ == "__main__":
    unittest.main()
