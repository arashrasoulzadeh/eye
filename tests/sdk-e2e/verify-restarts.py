import json
import os
from pathlib import Path
import sys
import sqlite3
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

fixtures = []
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
    # Membership alone does not establish wire-content fidelity. Compare the
    # actual materialized JSON with the original synthetic SDK event values.
    by_id = {row["EventID"]: row for row in rows if row["EventID"] in expected}
    for event in original:
        row = by_id[event["event_id"]]
        assert row["TenantID"] == tenant and row["SessionID"] == event["session_id"]
        assert row["EventName"] == event["event_name"] and row["ClientTS"] == event["client_ts"]
        assert json.loads(row["Payload"]) == event.get("payload"), (path, "payload changed")
        assert json.loads(row["Dims"]) == event.get("dims"), (path, "dimensions changed")
    fixtures.append((path, original, ids, expected, session))
    print(path.name + ": real API restart, isolation and materialization passed")


# Age only the SDK-generated receipts in a CI-owned disposable database.
# The running API's actual receipt-retention worker must remove them; a
# missing receipt alone is not proof that the original event was rejected.
if os.environ.get("EYE_TEST_SDK_RECEIPT_EXPIRY") == "1":
    db_path = Path(os.environ["DB_PATH"]).resolve(strict=True)
    root = Path(os.environ["RUNNER_TEMP"]).resolve(strict=True)
    assert os.environ.get("GITHUB_ACTIONS") == "true"
    assert os.environ.get("DB_DRIVER") == "sqlite"
    assert base in ("http://127.0.0.1:18080", "http://127.0.0.1:18081")
    assert db_path.parent.parent == root and db_path.name == "eye.db"
    assert db_path.parent.name.startswith(("eye-sdk.", "eye-native-sdk."))
    assert fixtures and all(path.resolve().parent == db_path.parent for path, *_ in fixtures)
    with sqlite3.connect(db_path, timeout=10) as db:
        for path, original, ids, expected, session in fixtures:
            placeholders = ",".join("?" for _ in expected)
            assert db.execute(
                f"SELECT count(*) FROM pending_stream_events WHERE event_id IN ({placeholders})", expected
            ).fetchone()[0] == 0, "events must be fully materialized before expiry"
            assert db.execute(
                f"UPDATE ingest_receipts SET accepted_at = ? WHERE tenant_id = ? AND session_id = ? AND event_id IN ({placeholders})",
                ("2000-01-01 00:00:00+00:00", tenant, session, *expected)
            ).rowcount == len(expected), "fixture receipt aging failed"
    # The retention worker runs every ten seconds. Observe the actual HTTP
    # response rather than sleeping for a guessed cleanup duration.
    deadline = time.monotonic() + 35
    for path, original, ids, expected, session in fixtures:
        while True:
            status, receipts = post("/ingest/receipts", key, {"events": ids})
            assert status == 200 and isinstance(receipts.get("admitted_event_ids"), list)
            if receipts == {"admitted_event_ids": []}:
                break
            assert set(receipts["admitted_event_ids"]).issubset(expected)
            assert time.monotonic() < deadline, "expired receipt remained visible"
            time.sleep(0.5)
        status, counts = post("/ingest", key, {"events": original})
        assert status == 200 and counts == {"accepted": 0, "rejected": len(original)}, (path, status, counts)
        assert post("/ingest/receipts", key, {"events": ids}) == (200, {"admitted_event_ids": []})
        with sqlite3.connect(db_path, timeout=10) as db:
            placeholders = ",".join("?" for _ in expected)
            assert db.execute(
                f"SELECT count(*) FROM events WHERE tenant_id = ? AND session_id = ? AND event_id IN ({placeholders})",
                (tenant, session, *expected)
            ).fetchone()[0] == len(expected), "duplicate or missing retained event after receipt expiry"
            assert db.execute(
                f"SELECT count(*) FROM pending_stream_events WHERE event_id IN ({placeholders})", expected
            ).fetchone()[0] == 0, "duplicate was queued after expiry"
        print(path.name + ": real receipt expiry, retained-event deduplication and empty lookup passed")
