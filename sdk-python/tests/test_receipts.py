import io
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
from urllib.error import HTTPError, URLError

from eye import EyeClient


class Response(io.BytesIO):
    def __init__(self, value, status=200):
        super().__init__(json.dumps(value).encode())
        self.status = status


class ReceiptTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.path = str(Path(directory.name) / "queue.sqlite")

    def client(self, tenant="tenant", **options):
        client = EyeClient("https://eye.test", "key", tenant, self.path,
                           receipt_aware_flush=True, **options)
        self.addCleanup(client.close)
        return client

    def test_partial_admission_replays_only_unconfirmed_ids_after_restart(self):
        sent = []

        def send(req, **kwargs):
            if req.full_url.endswith("/sessions"):
                return Response({"ID": "s1"})
            events = json.loads(req.data)["events"]
            if req.full_url.endswith("/ingest/receipts"):
                self.assertEqual(events, [
                    {"session_id": e["session_id"], "event_id": e["event_id"]}
                    for e in sent[0]
                ])
                return Response({"admitted_event_ids": [sent[0][1]["event_id"]]})
            sent.append(events)
            return Response({"accepted": 1, "rejected": 2} if len(sent) == 1
                            else {"accepted": len(events), "rejected": 0})

        with patch("eye.client.request.urlopen", side_effect=send):
            c = self.client()
            c.ensure_session()
            payload = {"nested": {"value": "original"}}
            c.track("a", payload)
            c.track("b")
            c.track("c")
            payload["nested"]["value"] = "mutated"
            with self.assertRaises(RuntimeError):
                c.flush()
            self.assertEqual(c.diagnostics().queued_events, 2)
            # A second connection reads only committed durable state. The first
            # connection is idle; concurrent writers are not supported.
            reopened = self.client()
            self.assertEqual(reopened.ensure_session(), "s1")
            self.assertEqual(reopened.flush(), 2)
            self.assertEqual(reopened.diagnostics().queued_events, 0)
            self.assertEqual(sent[1], [sent[0][0], sent[0][2]])
            self.assertEqual(sent[0][0]["payload"]["nested"]["value"], "original")

    def test_lookup_validates_entire_identity_set_before_deletion(self):
        for result in ({}, {"admitted_event_ids": None},
                       {"admitted_event_ids": ["unknown"]},
                       {"admitted_event_ids": ["duplicate", "duplicate"]}):
            with self.subTest(result=result):
                c = self.client()
                c.clear_queue()
                with patch("eye.client.request.urlopen", side_effect=[
                    Response({"ID": "s"}), URLError("disconnect"), Response(result)
                ]):
                    c.ensure_session()
                    c.track("a")
                    with self.assertRaises(RuntimeError):
                        c.flush()
                    self.assertEqual(c.diagnostics().queued_events, 1)

    def test_permanent_http_error_does_not_lookup_or_drop_events(self):
        c = self.client()
        with patch("eye.client.request.urlopen", side_effect=[
            Response({"ID": "s"}), HTTPError("https://eye.test/ingest", 401, "no", {}, None)
        ]) as send:
            c.ensure_session()
            c.track("a")
            with self.assertRaises(RuntimeError):
                c.flush()
            self.assertEqual(send.call_count, 2)
            self.assertEqual(c.diagnostics().queued_events, 1)

    def test_receipt_confirmation_after_disconnect_and_bounded_chunks(self):
        sizes = []
        first = []

        def send(req, **kwargs):
            if req.full_url.endswith("/sessions"):
                return Response({"ID": "s"})
            events = json.loads(req.data)["events"]
            if req.full_url.endswith("/ingest/receipts"):
                return Response({"admitted_event_ids": [e["event_id"] for e in first]})
            sizes.append(len(events))
            if len(sizes) == 1:
                first.extend(events)
                raise URLError("committed, then disconnected")
            return Response({"accepted": len(events), "rejected": 0})

        c = self.client()
        with patch("eye.client.request.urlopen", side_effect=send):
            c.ensure_session()
            for _ in range(101):
                c.track("click")
            self.assertEqual(c.flush(), 101)
            self.assertEqual(sizes, [100, 1])
            self.assertEqual(c.diagnostics().queued_events, 0)

    def test_queue_scope_and_clear(self):
        c = self.client()
        with patch("eye.client.request.urlopen", return_value=Response({"ID": "s"})):
            c.ensure_session()
            c.track("a")
        with self.assertRaises(ValueError):
            self.client(tenant="different")
        c.clear_queue()
        self.assertEqual(c.diagnostics().queued_events, 0)
        self.assertIsNone(c.diagnostics().session_id)
        # Clearing data must not silently reassign a queue to another tenant.
        with self.assertRaises(ValueError):
            self.client(tenant="different")

    def test_unscoped_legacy_queue_requires_explicit_deletion_before_opt_in(self):
        legacy = EyeClient("https://eye.test", "key", "tenant", self.path)
        self.addCleanup(legacy.close)
        # Reproduce an older queue without ownership metadata.
        with patch("eye.client.request.urlopen", return_value=Response({"ID": "s"})):
            legacy.ensure_session()
            legacy.track("a")
        legacy.db.execute("DELETE FROM eye_meta WHERE key IN ('queue_endpoint', 'queue_tenant')")
        legacy.db.commit()
        with self.assertRaises(ValueError):
            self.client()
        legacy.clear_queue()
        c = self.client()
        self.assertEqual(c.diagnostics().queued_events, 0)

    def test_queue_byte_limit_expiry_and_restart(self):
        c = self.client(max_queue_bytes=600, max_event_age_ms=100)
        with patch("eye.client.time.time", return_value=1.0), patch(
                "eye.client.request.urlopen", return_value=Response({"ID": "s"})):
            c.ensure_session()
            c.track("small")
            c.track("oversized", {"text": "界" * 1000})
            self.assertEqual(c.diagnostics().queued_events, 1)
            self.assertEqual(c.diagnostics().dropped_events, 1)
            reopened = self.client(max_queue_bytes=600, max_event_age_ms=100)
            self.assertEqual(reopened.diagnostics().queued_events, 1)
            raw = reopened.db.execute("SELECT event FROM eye_events").fetchone()[0]
            self.assertEqual(json.loads(raw)["event_name"], "small")
        with patch("eye.client.time.time", return_value=1.1), patch(
                "eye.client.request.urlopen") as send:
            self.assertEqual(reopened.flush(), 0)
            self.assertEqual(reopened.diagnostics().dropped_events, 2)
            send.assert_not_called()

    def test_queue_byte_limit_evicts_oldest_fitting_events(self):
        c = self.client(max_queue_bytes=400)
        with patch("eye.client.request.urlopen", return_value=Response({"ID": "s"})):
            c.ensure_session()
            for name in ("a", "b", "c"):
                c.track(name, {"text": "x" * 100})
        rows = [json.loads(row[0]) for row in c.db.execute("SELECT event FROM eye_events ORDER BY id")]
        self.assertEqual([row["event_name"] for row in rows], ["c"])
        self.assertEqual(c.diagnostics().dropped_events, 2)
        self.assertLessEqual(len(json.dumps(rows, separators=(",", ":")).encode()), 400)

    def test_retry_after_defers_future_admission_after_restart(self):
        c = self.client()
        with patch("eye.client.time.time", return_value=1000.0), patch(
                "eye.client.request.urlopen", side_effect=[
                    Response({"ID": "s"}),
                    HTTPError("https://eye.test/ingest", 429, "busy", {"Retry-After": "60"}, None),
                    Response({"admitted_event_ids": []}),
                ]) as send:
            c.ensure_session()
            c.track("a")
            with self.assertRaises(RuntimeError):
                c.flush()
            self.assertEqual(send.call_count, 3)
        from eye import ReceiptRetryDeferredError
        reopened = self.client()
        with patch("eye.client.time.time", return_value=1001.0), patch(
                "eye.client.request.urlopen") as send:
            with self.assertRaises(ReceiptRetryDeferredError) as error:
                reopened.flush()
            self.assertEqual(error.exception.not_before_ms, 1060000)
            self.assertEqual(reopened.diagnostics().queued_events, 1)
            send.assert_not_called()

    def test_invalid_optional_bounds(self):
        for options in ({"max_queue_bytes": 1}, {"max_event_age_ms": 0},
                        {"max_queue_bytes": True}, {"max_event_age_ms": 1.5}):
            with self.subTest(options=options), self.assertRaises(ValueError):
                self.client(**options)
