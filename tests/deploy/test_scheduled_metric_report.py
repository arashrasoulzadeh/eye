import datetime as dt
import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "deploy"))
import scheduled_metric_report as report

DAY = dt.date(2026, 12, 7)
TODAY = DAY + dt.timedelta(days=1)
DEF = dict(left_event="purchase", left_kind="events", right_event="view", right_kind="sessions", operation="percent")

class ScheduledMetricReportTest(unittest.TestCase):
    def test_validate_result(self):
        self.assertEqual(report.validate_result({"left":2,"right":5,"value":40}, DEF)["value"],40)
        self.assertIsNone(report.validate_result({"left":2,"right":0,"value":None}, DEF)["value"])
        for bad in [{"left":2,"right":5,"value":39}, {"left":True,"right":5,"value":20}, {"left":2,"right":0,"value":0}, {"left":-1,"right":5,"value":-20}]:
            with self.assertRaises(report.ExportError):
                report.validate_result(bad, DEF)

    def test_url_validation(self):
        url = report.metric_url("https://eye.example","tenant-a",DEF,1,2)
        self.assertIn("/analytics/calculated-metric?",url)
        self.assertIn("tenant_id=tenant-a",url)
        for endpoint in ["http://eye.example", "https://user:pass@eye.example"]:
            with self.assertRaises(report.ExportError):
                report.metric_url(endpoint,"tenant-a",DEF,1,2)
        with self.assertRaises(report.ExportError):
            report.metric_url("https://eye.example","tenant-a",dict(DEF,operation="sql"),1,2)

    def test_private_publication_and_retry_identity(self):
        with tempfile.TemporaryDirectory() as tmp:
            with patch.object(report,"fetch_metric",return_value={"left":2,"right":5,"value":40}) as fetch:
                args=("https://eye.example","fixture","tenant-a",DEF,DAY,TODAY,Path(tmp),"json",7)
                path=report.run_report(*args)
                data=json.loads(path.read_text())
                self.assertEqual(data["tenant_id"],"tenant-a")
                self.assertEqual(data["definition"],DEF)
                self.assertEqual(data["result"]["value"],40)
                self.assertEqual(path.stat().st_mode & 0o777,0o600)
                self.assertEqual(report.run_report(*args),path)
                self.assertEqual(fetch.call_count,1)
                other=report.run_report("https://eye.example","fixture","tenant-b",DEF,DAY,TODAY,Path(tmp),"json",7)
                self.assertNotEqual(path,other)

    def test_http_retry_and_redirect_rejection(self):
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
                    self.send_header("Location", "/capture")
                    self.end_headers()
                elif len(requests) == 1:
                    self.send_response(503)
                    self.send_header("Retry-After", "2")
                    self.end_headers()
                else:
                    self.send_response(200)
                    self.send_header("Content-Type","application/json")
                    self.end_headers()
                    self.wfile.write(b'{"left":2,"right":5,"value":40}')
        with ThreadingHTTPServer(("127.0.0.1",0), Handler) as server:
            thread=threading.Thread(target=server.serve_forever,daemon=True)
            thread.start()
            try:
                url=report.metric_url(f"http://127.0.0.1:{server.server_port}","tenant-a",DEF,1,2)
                with patch.object(report.time,"sleep") as sleep:
                    self.assertEqual(report.fetch_metric(url,"fixture",DEF)["value"],40)
                    sleep.assert_called_once_with(2)
                mode[0]="redirect"
                requests.clear()
                with self.assertRaises(report.ExportError):
                    report.fetch_metric(url,"fixture",DEF)
                self.assertEqual(len(requests),1)
                self.assertNotIn("/capture",requests)
            finally:
                server.shutdown()
                thread.join()

    def test_truncated_valid_metric_response_is_retried_and_not_published(self):
        requests = []
        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                requests.append(self.path)
                body = b'{"left":2,"right":5,"value":40}'
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body) + 10))
                self.end_headers()
                self.wfile.write(body)

        with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            try:
                endpoint = f"http://127.0.0.1:{server.server_port}"
                with patch.object(report.time, "sleep") as sleep, tempfile.TemporaryDirectory() as tmp:
                    with self.assertRaises(report.ExportError):
                        report.run_report(endpoint, "fixture", "tenant-a", DEF, DAY, TODAY, Path(tmp), "json", 7)
                    self.assertEqual(list(Path(tmp).glob("*.json")), [])
                    self.assertEqual(len(requests), 3)
                    self.assertEqual(sleep.call_count, 2)
            finally:
                server.shutdown()
                thread.join()

    def test_failure_does_not_publish(self):
        with tempfile.TemporaryDirectory() as tmp:
            with patch.object(report,"fetch_metric",side_effect=report.ExportError("failed")):
                with self.assertRaises(report.ExportError):
                    report.run_report("https://eye.example","fixture","tenant-a",DEF,DAY,TODAY,Path(tmp),"json",7)
            self.assertEqual(list(Path(tmp).glob("*.json")),[])

if __name__ == "__main__":
    unittest.main()
