import json
import os
from pathlib import Path
import sys
from unittest.mock import patch
from urllib import request
from urllib.error import URLError

from eye import EyeClient

phase, directory = sys.argv[1:]
work = Path(directory)
endpoint = os.environ["EYE_SDK_E2E_URL"]
key = os.environ["EYE_SDK_E2E_KEY"]
tenant = os.environ["EYE_SDK_E2E_TENANT"]
client = EyeClient(endpoint, key, tenant, str(work / "python-queue.sqlite"), receipt_aware_flush=True)
fixture = work / "python-original.json"
actual = request.urlopen
admissions = 0
lookups = 0

def send(req, *args, **kwargs):
    global admissions, lookups
    if req.full_url.endswith("/ingest/receipts"):
        lookups += 1
        return actual(req, *args, **kwargs)
    if not req.full_url.endswith("/ingest"):
        return actual(req, *args, **kwargs)
    admissions += 1
    body = json.loads(req.data)
    if phase == "first":
        assert len(body["events"]) == 3
        fixture.write_text(json.dumps(body["events"]))
        del body["events"][1]["event_name"]
        out = request.Request(req.full_url, data=json.dumps(body).encode(),
                              headers=dict(req.header_items()), method="POST")
        return actual(out, *args, **kwargs)
    assert body["events"] == [json.loads(fixture.read_text())[1]]
    with actual(req, *args, **kwargs) as response:
        assert response.status == 200
        response.read()
    raise URLError("injected post-commit disconnect")

try:
    with patch("eye.client.request.urlopen", side_effect=send):
        if phase == "first":
            client.ensure_session()
            for name in ("python-first", "python-rejected", "python-third"):
                client.track(name, {"marker": name})
            try:
                client.flush()
            except RuntimeError as error:
                assert "not confirmed" in str(error), error
            else:
                raise AssertionError("partial admission unexpectedly succeeded")
            assert client.diagnostics().queued_events == 1
        elif phase == "second":
            assert client.ensure_session() == json.loads(fixture.read_text())[0]["session_id"]
            assert client.flush() == 1
            assert client.diagnostics().queued_events == 0
        else:
            raise AssertionError("invalid phase")
    assert admissions == 1 and lookups == 1
finally:
    client.close()
