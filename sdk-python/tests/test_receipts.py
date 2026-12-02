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
