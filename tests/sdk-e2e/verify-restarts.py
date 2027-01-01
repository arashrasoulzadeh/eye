import hashlib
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

def canonical(value):
    return hashlib.sha256(value.encode()).hexdigest() if value.startswith("es1_") else value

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
        query = urlencode({"tenant_id":tenant,"session_id":canonical(session),"limit":100})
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
        assert row["TenantID"] == tenant and row["SessionID"] == canonical(event["session_id"])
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
                ("2000-01-01 00:00:00+00:00", tenant, canonical(session), *expected)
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
                (tenant, canonical(session), *expected)
            ).fetchone()[0] == len(expected), "duplicate or missing retained event after receipt expiry"
            assert db.execute(
                f"SELECT count(*) FROM pending_stream_events WHERE event_id IN ({placeholders})", expected
            ).fetchone()[0] == 0, "duplicate was queued after expiry"
        print(path.name + ": real receipt expiry, retained-event deduplication and empty lookup passed")


    # All fixtures have passed actual receipt expiry. Add a fresh receipt to
    # every SDK session so erasure must remove both raw history and live
    # admission identities. Keep a foreign-tenant canary throughout.
    def admin_call(route, method="GET", body=None, headers=None):
        req = request.Request(base + route, method=method,
                              data=None if body is None else json.dumps(body).encode(),
                              headers={"content-type":"application/json", **(headers if headers is not None else {"x-admin-key":admin})})
        try:
            with request.urlopen(req,timeout=10) as response:
                return response.status, json.loads(response.read())
        except HTTPError as error:
            with error:
                return error.code, None

    def wait_materialized(owner, sid, expected_ids):
        query = urlencode({"tenant_id":owner,"session_id":canonical(sid),"limit":100,"fresh":"true"})
        until = time.monotonic() + 30
        while True:
            status, rows = admin_call("/query?" + query)
            assert status == 200
            if set(expected_ids) == {row["EventID"] for row in rows or []}:
                return
            assert time.monotonic() < until, "erasure fixture never materialized"
            time.sleep(0.1)

    import uuid
    status, created = post("/sessions",foreign_key,{"tenant_id":foreign_tenant})
    assert status == 200
    foreign_sid = created["ID"]
    foreign_event = {"event_id":uuid.uuid4().hex,"session_id":foreign_sid,
                     "event_name":"foreign-erasure-canary","client_ts":int(time.time()*1000),
                     "payload":{"marker":"keep"},"dims":{}}
    foreign_identity = {"event_id":foreign_event["event_id"],"session_id":foreign_sid}
    assert post("/ingest",foreign_key,{"events":[foreign_event]}) == (200,{"accepted":1,"rejected":0})
    wait_materialized(foreign_tenant,foreign_sid,[foreign_event["event_id"]])

    for path, original, ids, expected, session in fixtures:
        extra = {"event_id":uuid.uuid4().hex,"session_id":session,
                 "event_name":"sdk-erasure-active-receipt","client_ts":int(time.time()*1000),
                 "payload":{"marker":"erase"},"dims":{}}
        extra_identity = {"event_id":extra["event_id"],"session_id":session}
        assert post("/ingest",key,{"events":[extra]}) == (200,{"accepted":1,"rejected":0})
        assert post("/ingest/receipts",key,{"events":[extra_identity]}) == (200,{"admitted_event_ids":[extra["event_id"]]})
        all_ids = expected + [extra["event_id"]]
        wait_materialized(tenant,session,all_ids)
        # Use a distinct cache key from the initial restart verification.
        cached_query = "/query?" + urlencode({"tenant_id":tenant,"session_id":canonical(session),"limit":100,"sort":"desc"})
        status, rows = admin_call(cached_query)
        assert status == 200 and {row["EventID"] for row in rows or []} == set(all_ids)
        # Tenant write keys must not grant administrative erasure authority.
        status, _ = admin_call("/compliance/erase","DELETE",{"session_id":canonical(session)},{"x-api-key":key})
        assert status in (401,403), "tenant credential authorized erasure"
        status, result = admin_call("/compliance/erase","DELETE",{"session_id":canonical(session)})
        assert status == 200 and result == {"session_id":canonical(session),"events_deleted":len(all_ids)}, (path,status,result)
        status, rows = admin_call("/query?" + urlencode({"tenant_id":tenant,"session_id":canonical(session),"fresh":"true"}))
        assert status == 200 and not rows, "erased history remains visible"
        status, rows = admin_call(cached_query)
        assert status == 200 and not rows, "normal query returned erased cached history"
        assert admin_call("/sessions?" + urlencode({"tenant_id":tenant,"session_id":canonical(session)}))[0] == 404
        # Both lookup and ingestion require an existing owned session.
        assert post("/ingest/receipts",key,{"events":ids+[extra_identity]})[0] == 401
        assert post("/ingest",key,{"events":original+[extra]})[0] == 401
        with sqlite3.connect(db_path, timeout=10) as db:
            assert db.execute("SELECT count(*) FROM sessions WHERE id = ?",(canonical(session),)).fetchone()[0] == 0
            assert db.execute("SELECT count(*) FROM events WHERE session_id = ?",(canonical(session),)).fetchone()[0] == 0
            assert db.execute("SELECT count(*) FROM ingest_receipts WHERE session_id = ?",(canonical(session),)).fetchone()[0] == 0
            placeholders = ",".join("?" for _ in all_ids)
            assert db.execute(f"SELECT count(*) FROM pending_stream_events WHERE event_id IN ({placeholders})",all_ids).fetchone()[0] == 0
        assert post("/ingest/receipts",foreign_key,{"events":[foreign_identity]}) == (200,{"admitted_event_ids":[foreign_event["event_id"]]})
        wait_materialized(foreign_tenant,foreign_sid,[foreign_event["event_id"]])
        print(path.name + ": admin erasure, stale-session replay rejection and foreign canary passed")
