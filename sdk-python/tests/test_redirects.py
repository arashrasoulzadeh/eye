import json
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.error import HTTPError

from eye import EyeClient


class RedirectTests(unittest.TestCase):
    def test_redirects_never_reach_destination_or_clear_queue(self):
        with tempfile.TemporaryDirectory() as directory:
            received = []
            state = {"route": "/sessions", "status": 302}

            class Handler(BaseHTTPRequestHandler):
                def log_message(self, *args):
                    pass

                def do_GET(self):
                    self.do_POST()

                def do_POST(self):
                    self.rfile.read(int(self.headers.get("Content-Length", "0")))
                    if self.path == "/destination":
                        received.append(self.headers.get("x-api-key"))
                    if self.path == state["route"]:
                        self.send_response(state["status"])
                        self.send_header("Location", target_url + "/destination")
                        self.end_headers()
                        return
                    body = {"ID": "session"} if self.path == "/sessions" else {"accepted": 0, "rejected": 1}
                    raw = json.dumps(body).encode()
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(raw)))
                    self.end_headers()
                    self.wfile.write(raw)

            def start():
                server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
                thread = threading.Thread(target=server.serve_forever, daemon=True)
                thread.start()
                self.addCleanup(server.server_close)
                self.addCleanup(thread.join, 3)
                self.addCleanup(server.shutdown)
                return f"http://127.0.0.1:{server.server_port}"

            target_url = start()
            origin = start()
            for status in (301, 302, 303, 307, 308):
                for aware in (False, True):
                    with self.subTest(status=status, aware=aware):
                        state.update(route="/sessions", status=status)
                        client = EyeClient(origin, "fixture-key", "tenant",
                                           str(Path(directory) / f"{status}-{aware}.sqlite"),
                                           receipt_aware_flush=aware)
                        try:
                            with self.assertRaises((HTTPError, RuntimeError)):
                                client.ensure_session()
                            state["route"] = "/ingest"
                            self.assertEqual(client.ensure_session(), "session")
                            client.track("event")
                            with self.assertRaises((HTTPError, RuntimeError)):
                                client.flush()
                            self.assertEqual(client.diagnostics().queued_events, 1)
                            if aware:
                                state["route"] = "/ingest/receipts"
                                with self.assertRaises(RuntimeError):
                                    client.flush()
                                self.assertEqual(client.diagnostics().queued_events, 1)
                        finally:
                            client.close()
            self.assertEqual(received, [])
