import json
import os
from pathlib import Path
import sys
import time
from urllib import request
from urllib.error import HTTPError
from urllib.parse import urlencode

base = os.environ["EYE_SDK_E2E_URL"]
key = os.environ["EYE_SDK_E2E_KEY"]
tenant = os.environ["EYE_SDK_E2E_TENANT"]
foreign_key = os.environ["EYE_SDK_E2E_FOREIGN_KEY"]
foreign_tenant = os.environ["EYE_SDK_E2E_FOREIGN_TENANT"]
admin = os.environ["EYE_SDK_E2E_ADMIN"]

def post(route, token, body):
    req = request.Request(base + route, data=json.dumps(body).encode(),
                          headers={"content-type":"application/json","x-api-key":token}, method="POST")
    try:
        with request.urlopen(req, timeout=10) as response:
            return response.status, json.loads(response.read())
    except HTTPError as error:
        with error:
            return error.code, None

for path in map(Path, sys.argv[1:]):
    original = json.loads(path.read_text())
    session = original[0]["session_id"]
    ids = [{"session_id":event["session_id"],"event_id":event["event_id"]} for event in original]
    expected = [event["event_id"] for event in original]
    assert len(set(expected)) == 3
    status, receipts = post("/ingest/receipts",key,{"events":ids})
    assert status == 200 and receipts == {"admitted_event_ids":expected}, (path,status,receipts)
    assert post("/ingest/receipts",foreign_key,{"events":ids})[0] == 401
    for target, token in ((tenant,key),(foreign_tenant,foreign_key)):
        status, response = post("/sessions",token,{"tenant_id":target})
        assert status == 200 and response["ID"]
        status, response = post("/ingest/receipts",token,{"events":[{"session_id":response["ID"],"event_id":expected[0]}]})
        assert status == 200 and response == {"admitted_event_ids":[]}
    deadline = time.monotonic() + 30
    while True:
        query = urlencode({"tenant_id":tenant,"session_id":session,"limit":100})
        req = request.Request(base + "/query?" + query,headers={"x-admin-key":admin})
        with request.urlopen(req,timeout=10) as response:
            rows = json.loads(response.read()) or []
        seen = [row["EventID"] for row in rows if row["EventID"] in expected]
        assert len(set(seen)) == len(seen), "duplicate materialized event"
        if set(seen) == set(expected):
            break
        assert time.monotonic() < deadline, "confirmed events never materialized"
        time.sleep(0.1)
    print(path.name + ": real API restart, isolation and materialization passed")
