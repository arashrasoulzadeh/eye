import asyncio
from eye.client import EyeClient

def test_auto_replay(tmp_path):
    async def run():
        client = EyeClient("https://example.test", "key", "tenant", str(tmp_path / "queue.db"))
        calls = []
        client.flush = lambda: calls.append(1) or 0
        task = client.start_auto_replay(1000)
        await asyncio.sleep(0)
        assert calls == [1]
        task.cancel()
        try:
            await task
        except asyncio.CancelledError:
            pass
        client.close()
    asyncio.run(run())


def test_auto_and_manual_replay_share_owning_event_loop(tmp_path):
    import io
    import json
    from unittest.mock import patch

    class Response(io.BytesIO):
        status = 200
        def __init__(self, value):
            super().__init__(json.dumps(value).encode())

    async def run():
        client = EyeClient("https://example.test", "key", "tenant",
                           str(tmp_path / "receipt.db"), receipt_aware_flush=True)
        sent = []
        task = None

        def send(req, **kwargs):
            if req.full_url.endswith("/sessions"):
                return Response({"ID": "s"})
            assert req.full_url.endswith("/ingest")
            batch = json.loads(req.data)["events"]
            sent.append(batch)
            return Response({"accepted": len(batch), "rejected": 0})

        try:
            with patch("eye.client._open_request", side_effect=send):
                client.ensure_session()
                payload = {"nested": {"value": "original"}}
                client.track("first", payload)
                payload["nested"]["value"] = "changed"
                task = client.start_auto_replay(3600000)
                # The scheduler and manual callback execute on the owning
                # event loop; synchronous SQLite/network work cannot overlap.
                await asyncio.sleep(0)
                assert client.flush() == 0
                client.track("second")
                assert client.flush() == 1
                assert [[e["event_name"] for e in batch] for batch in sent] == [["first"], ["second"]]
                assert sent[0][0]["payload"]["nested"]["value"] == "original"
                assert client.diagnostics().queued_events == 0
        finally:
            if task is not None:
                task.cancel()
                try:
                    await task
                except asyncio.CancelledError:
                    pass
            client.close()

    asyncio.run(run())
