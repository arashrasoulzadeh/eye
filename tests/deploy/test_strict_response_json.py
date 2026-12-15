import datetime as dt
from email.message import Message
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "deploy"))
import scheduled_export as export
import scheduled_metric_report as report

DAY = dt.date(2026, 12, 7)
TODAY = DAY + dt.timedelta(days=1)
DEF = dict(left_event="purchase", left_kind="events", right_event="view", right_kind="sessions", operation="percent")

class StrictResponseJSONTest(unittest.TestCase):
    def response(self, body):
        response = io.BytesIO(body)
        response.status = 200
        response.headers = Message()
        response.headers["Content-Type"] = "application/json"
        response.headers["X-Eye-Export-Complete"] = "true"
        response.headers["Content-Length"] = str(len(body))
        return response

    def test_event_export_rejects_ambiguous_or_nonfinite_json(self):
        start, _ = export.day_bounds(DAY)
        prefix = f'{{"EventID":"e1","ClientTS":{start},"TenantID":"tenant-a",'
        bodies = [
            ('[' + prefix.replace('tenant-a', 'tenant-b') + '"TenantID":"tenant-a"}]').encode(),
            ('[' + prefix + '"Payload":{"nested":{"x":1,"x":2}}}]').encode(),
            *[('[' + prefix + '"Payload":' + value + '}]').encode()
              for value in ("NaN", "Infinity", "-Infinity", "1e9999")],
        ]
        for body in bodies:
            with self.subTest(body=body[:150]), tempfile.TemporaryDirectory() as tmp:
                with patch.object(export.urllib.request, "build_opener") as opener:
                    opener.return_value.open.return_value = self.response(body)
                    with self.assertRaisesRegex(export.ExportError, "invalid export JSON"):
                        export.run_export("https://eye.example", "fixture", "tenant-a", "",
                                          DAY, TODAY, Path(tmp), "csv", 1, 7)
                    opener.return_value.open.assert_called_once()
                self.assertEqual(list(Path(tmp).glob("*.csv")), [])

    def test_metric_report_rejects_duplicate_fields(self):
        with patch.object(report.urllib.request, "build_opener") as opener:
            opener.return_value.open.return_value = self.response(b'{"left":999,"left":2,"right":5,"value":40}')
            with self.assertRaisesRegex(report.ExportError, "invalid metric JSON"):
                report.fetch_metric("https://eye.example/metric", "fixture", DEF)
            opener.return_value.open.assert_called_once()

    def test_event_export_rejects_duplicate_response_headers(self):
        start, _ = export.day_bounds(DAY)
        body = json.dumps([{"EventID": "e1", "TenantID": "tenant-a", "ClientTS": start}]).encode()
        for name, value in (("x-eye-export-complete", "false"),
                            ("X-Eye-Export-Complete", "true"),
                            ("Content-Type", "text/plain"),
                            ("content-type", "application/json")):
            with self.subTest(name=name, value=value), tempfile.TemporaryDirectory() as tmp:
                response = self.response(body)
                response.headers[name] = value
                with patch.object(export.urllib.request, "build_opener") as opener:
                    opener.return_value.open.return_value = response
                    with self.assertRaisesRegex(export.ExportError, "complete export"):
                        export.run_export("https://eye.example", "fixture", "tenant-a", "",
                                          DAY, TODAY, Path(tmp), "json", 1, 7)
                    opener.return_value.open.assert_called_once()
                self.assertEqual(list(Path(tmp).glob("*.json")), [])

    def test_metric_report_rejects_duplicate_content_type(self):
        for value in ("text/plain", "application/json"):
            with self.subTest(value=value), tempfile.TemporaryDirectory() as tmp:
                response = self.response(b'{"left":2,"right":5,"value":40}')
                response.headers["content-type"] = value
                with patch.object(report.urllib.request, "build_opener") as opener:
                    opener.return_value.open.return_value = response
                    with self.assertRaisesRegex(report.ExportError, "unexpected report response"):
                        report.run_report("https://eye.example", "fixture", "tenant-a", DEF,
                                          DAY, TODAY, Path(tmp), "json", 7)
                    opener.return_value.open.assert_called_once()
                self.assertEqual(list(Path(tmp).glob("*.json")), [])

    def test_valid_json_preserves_unicode_and_exact_integer(self):
        start, end = export.day_bounds(DAY)
        row = {"EventID": "e1", "TenantID": "tenant-a", "ClientTS": start,
               "Payload": {"name": "آزمایش", "count": 9007199254740993, "ratio": 0.125}}
        with patch.object(export.urllib.request, "build_opener") as opener:
            opener.return_value.open.return_value = self.response(json.dumps([row], ensure_ascii=False).encode())
            self.assertEqual(export.fetch_rows("https://eye.example", "fixture", "tenant-a", "", start, end, 1), [row])
        with patch.object(report.urllib.request, "build_opener") as opener:
            opener.return_value.open.return_value = self.response(b'{"left":2,"right":5,"value":40}')
            self.assertEqual(report.fetch_metric("https://eye.example/metric", "fixture", DEF)["value"], 40)


if __name__ == "__main__":
    unittest.main()
