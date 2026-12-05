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
