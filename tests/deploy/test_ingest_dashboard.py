import json
import pathlib
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]


class IngestDashboardTests(unittest.TestCase):
    def test_receipt_and_queue_panels(self):
        dashboard = json.loads((ROOT / "deploy/grafana/eye-dashboard.json").read_text())
        panels = dashboard["panels"]
        by_id = {panel["id"]: panel for panel in panels}
        self.assertEqual(len(by_id), len(panels))
        expected = {
            17: ['sum by (outcome) (rate(eye_ingest_receipt_lookup_ids_total[5m]))'],
            18: ['sum by (status) (rate(http_route_duration_seconds_count{route="/ingest/receipts"}[5m]))'],
            19: ['clamp_min(time() - (eye_ingest_oldest_pending_timestamp_seconds > 0), 0)'],
            20: ['eye_ingest_worker_ready', 'eye_ingest_quarantined_rows'],
        }
        for panel_id, expressions in expected.items():
            panel = by_id[panel_id]
            self.assertEqual([target["expr"] for target in panel["targets"]], expressions)
            self.assertTrue(panel["description"])
            self.assertEqual(panel["datasource"]["uid"], "${DS_PROMETHEUS}")
        for i, a in enumerate(panels):
            a = a["gridPos"]
            self.assertLessEqual(a["x"] + a["w"], 24)
            for b in panels[i + 1:]:
                b = b["gridPos"]
                overlap = (a["x"] < b["x"] + b["w"] and b["x"] < a["x"] + a["w"]
                           and a["y"] < b["y"] + b["h"] and b["y"] < a["y"] + a["h"])
                self.assertFalse(overlap, (a, b))


if __name__ == "__main__":
    unittest.main()
