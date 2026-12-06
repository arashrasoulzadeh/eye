import asyncio
import io
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from eye.client import EyeClient


class Response(io.BytesIO):
    status = 200

    def __init__(self, value):
        super().__init__(json.dumps(value).encode())


class ReplayTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)

    def test_auto_replay(self):
        async def run():
            client = EyeClient("https://example.test", "key", "tenant", str(self.root / "queue.db"))
            calls = []
            client.flush = lambda: calls.append(1) or 0
            task = client.start_auto_replay(1000)
            try:
                await asyncio.sleep(0)
                self.assertEqual(calls, [1])
                with self.assertRaises(RuntimeError):
                    client.start_auto_replay(1000)
            finally:
                task.cancel()
                try:
                    await task
                except asyncio.CancelledError:
                    pass
                client.close()

        asyncio.run(run())

    def test_auto_and_manual_replay_share_owning_event_loop(self):
        async def run():
            client = EyeClient("https://example.test", "key", "tenant",
                               str(self.root / "receipt.db"), receipt_aware_flush=True)
            sent = []
            task = None

            def send(req, **kwargs):
                if req.full_url.endswith("/sessions"):
                    return Response({"ID": "s"})
                self.assertTrue(req.full_url.endswith("/ingest"))
                batch = json.loads(req.data)["events"]
                sent.append(batch)
                return Response({"accepted": len(batch), "rejected": 0})

            try:
                with patch("eye.client._open_request", side_effect=send):
                    client.ensure_session()
                    payload = {"nested": {"value": "original"}}
                    dims = {"nested": {"value": "dimension"}}
                    client.track("first", payload, dims)
                    payload["nested"]["value"] = "changed"
                    dims["nested"]["value"] = "changed"
                    task = client.start_auto_replay(3600000)
                    # Both callbacks execute on the owning event loop;
                    # synchronous SQLite/network work cannot overlap.
                    await asyncio.sleep(0)
                    self.assertEqual(client.flush(), 0)
                    client.track("second")
                    self.assertEqual(client.flush(), 1)
                    self.assertEqual([[e["event_name"] for e in batch] for batch in sent],
                                     [["first"], ["second"]])
                    self.assertEqual(sent[0][0]["payload"]["nested"]["value"], "original")
                    self.assertEqual(sent[0][0]["dims"]["nested"]["value"], "dimension")
                    self.assertEqual(client.diagnostics().queued_events, 0)
            finally:
                if task is not None:
                    task.cancel()
                    try:
                        await task
                    except asyncio.CancelledError:
                        pass
                client.close()

        asyncio.run(run())


if __name__ == "__main__":
    unittest.main()
