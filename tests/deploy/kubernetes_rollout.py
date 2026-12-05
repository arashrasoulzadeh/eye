"""Disposable kind integration test. Never targets a real cluster or database."""
import json
import os
import select
import subprocess
import time
import uuid
from pathlib import Path
from urllib.parse import urlencode

ROOT = Path(__file__).resolve().parents[2]
CONTEXT = "kind-eye-ci"
NS = "eye-fixture"
RELEASE = "fixture"
SERVICE = "fixture-eye-server"
HOST = SERVICE + "." + NS + ".svc.cluster.local"
DB = "eye-kube-fixture-db"
SERVER_IMAGE = "eye-kube-server:fixture"
ADMIN_IMAGE = "eye-kube-admin:fixture"
PROBE_IMAGE = "eye-kube-probe:fixture"
ADMIN = "fixture-admin-key"
TENANT_KEY = "fixture-ingest-key"
SELECTOR = "app=" + SERVICE


def run(*args, timeout=60, input=None):
    result = subprocess.run(args, input=input, text=True, capture_output=True, timeout=timeout, cwd=ROOT)
    if result.returncode:
        # Arguments may carry disposable fixture credentials. Do not echo them.
        raise RuntimeError(f"{args[0]} failed: {result.stderr[-3000:]}")
    return result.stdout


def kube(*args, **kwargs):
    return run("kubectl", "--context", CONTEXT, "-n", NS, *args, **kwargs)


def helm(*args, **kwargs):
    return run("helm", "--kube-context", CONTEXT, "-n", NS, *args, **kwargs)


def sql(statement=None, script=None):
    args = ["docker", "exec", "-i", DB, "psql", "-X", "-U", "eye", "-d", "eye",
            "-v", "ON_ERROR_STOP=1", "-At"]
    return run(*args, input=script if script is not None else statement + ";\n", timeout=90).strip()


def eventually(label, check, timeout=120):
    deadline = time.monotonic() + timeout
    error = None
    while time.monotonic() < deadline:
        try:
            result = check()
            if result:
                return result
        except (RuntimeError, subprocess.TimeoutExpired) as exc:
            error = exc
        time.sleep(0.5)
    raise AssertionError(f"timed out: {label}; last error={error}")


def probe(*args, host=HOST, timeout=55):
    out = kube("exec", "probe", "--", "/app/eye-probe", host, *args, timeout=timeout)
    return json.loads(out) if out.strip() else None


def request(method, path, auth="admin", body=None, **kwargs):
    args = ["request", method, path, auth]
    if body is not None:
        args.append(json.dumps(body, separators=(",", ":")))
    return probe(*args, **kwargs)


def pods():
    items = json.loads(kube("get", "pods", "-l", SELECTOR, "-o", "json"))["items"]
    return [p for p in items if not p["metadata"].get("deletionTimestamp") and
            any(c["type"] == "Ready" and c["status"] == "True" for c in p["status"].get("conditions", []))]


def ready_endpoints():
    items = json.loads(kube("get", "endpointslices", "-l", "kubernetes.io/service-name=" + SERVICE,
                            "-o", "json"))["items"]
    return {a for s in items for e in s.get("endpoints", [])
            if e.get("conditions", {}).get("ready") is True
            for a in e["addresses"]}


def pod_uids():
    return {p["metadata"]["uid"] for p in pods()}


def wait_for_replacement(old, replaced):
    def check():
        ready = pods()
        ids = {p["metadata"]["uid"] for p in ready}
        return ready if len(ids) == 2 and len(old - ids) == replaced and len(ready_endpoints()) == 2 else None
    return eventually("two ready pods and replacement endpoints", check, timeout=180)


def assert_replay(path, cursor, ids):
    seen = []
    for _ in range(len(ids) + 1):
        frame = probe("live", path, cursor)
        assert not frame["kind"], frame
        assert frame["id"], frame
        rows = frame["data"]["events"]
        assert rows, "replay returned empty before expected events"
        seen.extend(row["EventID"] for row in rows)
        cursor = frame["id"]
        if len(seen) >= len(ids):
            break
    assert seen == ids, (seen, ids)
    return cursor


def main():
    if os.environ.get("EYE_KUBE_FIXTURE") != "1":
        raise RuntimeError("explicit disposable fixture opt-in required")
    if run("kubectl", "config", "current-context").strip() != CONTEXT:
        raise RuntimeError("refusing a non-fixture Kubernetes context")
    # Refuse to reuse a namespace or a database container. The workflow owns
    # their entire lifecycle, including cleanup on failure.
    run("kubectl", "--context", CONTEXT, "create", "namespace", NS)
    run("docker", "run", "-d", "--name", DB, "--network", "kind",
        "-e", "POSTGRES_USER=eye", "-e", "POSTGRES_PASSWORD=fixture-db",
        "-e", "POSTGRES_DB=eye", "timescale/timescaledb:latest-pg17", timeout=180)
    eventually("external database ready",
               lambda: run("docker", "exec", DB, "pg_isready", "-h", "127.0.0.1", "-U", "eye", "-d", "eye").strip())
    db_ip = run("docker", "inspect", "-f", "{{(index .NetworkSettings.Networks \"kind\").IPAddress}}", DB).strip()
    assert db_ip and db_ip != "<no value>"
    db_base = f"@{db_ip}:5432/eye?sslmode=disable"
    run("docker", "run", "--rm", "--network", "kind",
        "-e", "DB_DRIVER=postgres", "-e", "DB_MIGRATION_MODE=only",
        "-e", "ENABLE_POSTGRES_RLS=true", "-e", "DATABASE_URL=postgres://eye:fixture-db" + db_base,
        SERVER_IMAGE, timeout=180)
    for name in ("runtime-role.sql", "ingest-role.sql", "monthly-usage.sql"):
        sql(script=(ROOT / "deploy/postgres" / name).read_text())
    sql("ALTER ROLE eye_runtime PASSWORD 'fixture-runtime'; ALTER ROLE eye_ingest PASSWORD 'fixture-ingest'")
    kube("create", "secret", "generic", "auth",
         "--from-literal=ADMIN_KEY=" + ADMIN, "--from-literal=API_KEY_SALT=fixture-salt")
    kube("create", "secret", "generic", "database",
         "--from-literal=DATABASE_URL=postgres://eye_runtime:fixture-runtime" + db_base,
         "--from-literal=INGEST_DATABASE_URL=postgres://eye_ingest:fixture-ingest" + db_base)
    kube("create", "secret", "generic", "probe-auth", "--from-literal=FIXTURE_ADMIN_KEY=" + ADMIN,
         "--from-literal=FIXTURE_TENANT_KEY=" + TENANT_KEY)
    probe_pod = {"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "probe"},
                 "spec": {"automountServiceAccountToken": False, "restartPolicy": "Never",
                          "containers": [{"name": "probe", "image": PROBE_IMAGE, "imagePullPolicy": "Never",
                                          "command": ["sleep", "3600"],
                                          "envFrom": [{"secretRef": {"name": "probe-auth"}}]}]}}
    kube("create", "-f", "-", input=json.dumps(probe_pod))
    kube("wait", "--for=condition=Ready", "pod/probe", "--timeout=120s", timeout=130)
    values = [
        "--set", "image.server=" + SERVER_IMAGE, "--set", "image.admin=" + ADMIN_IMAGE,
        "--set", "server.replicas=2", "--set", "server.existingAuthSecret=auth",
        "--set", "server.existingDatabaseSecret=database", "--set", "server.databaseMigrationMode=external",
        "--set", "server.enablePostgresRLS=true", "--set", "server.materializedQuotaUsage=true",
        "--set", "server.ingestDrainMinEvents=50",
    ]
    chart = str(ROOT / "deploy/helm/eye")
    helm("upgrade", "--install", RELEASE, chart, *values, "--wait", "--timeout", "5m", timeout=330)
    initial = eventually("initial endpoints", lambda: pods() if len(pods()) == len(ready_endpoints()) == 2 else None)
    old_ids = {p["metadata"]["uid"] for p in initial}
    assert request("GET", "/readyz", "none")["status"] == "ready"
    probe("grpc-health")
    tenant = request("POST", "/tenants", body={"Name": "kind-fixture", "APIKey": TENANT_KEY})["ID"]
    session = request("POST", "/sessions", "tenant", {"tenant_id": tenant})["ID"]
    uuid.UUID(tenant)
    uuid.UUID(session)
    request("PUT", "/tenants/" + tenant + "/quota", body={"event_limit": 10, "storage_limit": 10000})
    scope = urlencode({"tenant_id": tenant, "session_id": session})
    live_path = "/live-events?mode=durable&" + scope
    baseline = probe("live", live_path)
    assert baseline["id"] and not baseline["kind"] and not baseline["data"]["events"]

    def admit(index):
        event_id = "kind-event-" + str(index)
        event = {"event_id": event_id, "session_id": session, "event_name": "kind",
                 "client_ts": int(time.time() * 1000), "dims": {}, "payload": {}}
        body = {"events": [event]}
        response = request("POST", "/ingest/stream", "tenant", body)
        assert response["accepted"] == 1, response
        eventually("committed count", lambda: probe("grpc-count", tenant)["count"] == index)
        receipt = request("POST", "/ingest/receipts", "tenant",
                          {"events": [{"session_id": session, "event_id": event_id}]})
        assert receipt["admitted_event_ids"] == [event_id], receipt
        return event_id, body

    first, body = admit(1)
    cursor = assert_replay(live_path, baseline["id"], [first])
    # Force an actual Helm-managed pod-template rollout using the same tested
    # image. This is not a mixed-version compatibility or production test.
    upgrade = subprocess.Popen(
        ["helm", "--kube-context", CONTEXT, "-n", NS, "upgrade", RELEASE, chart, *values,
         "--set", "server.resources.requests.cpu=100m", "--wait", "--timeout", "5m"],
        cwd=ROOT, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    successes = 0
    last_success = time.monotonic()
    try:
        deadline = time.monotonic() + 330
        while upgrade.poll() is None:
            if time.monotonic() > deadline:
                raise AssertionError("Helm rollout exceeded deadline")
            assert ready_endpoints(), "Service lost all ready endpoints during rollout"
            try:
                if request("GET", "/readyz", "none", timeout=5)["status"] == "ready":
                    successes += 1
                    last_success = time.monotonic()
            except (RuntimeError, subprocess.TimeoutExpired):
                pass
            assert time.monotonic() - last_success < 15, "prolonged Service outage"
            time.sleep(0.5)
        stdout, stderr = upgrade.communicate(timeout=10)
        assert upgrade.returncode == 0, stderr[-3000:]
        assert successes >= 2, "insufficient successful probes during rollout"
    finally:
        if upgrade.poll() is None:
            upgrade.kill()
            upgrade.communicate(timeout=10)
    replacement = wait_for_replacement(old_ids, 2)
    second, _ = admit(2)
    cursor = assert_replay(live_path, cursor, [second])
    probe("grpc-health")

    # Open a real long-lived SSE connection on the selected pod, then use
    # the Kubernetes eviction API (PDB-aware) rather than force-deleting it.
    target = replacement[0]
    target_name = target["metadata"]["name"]
    target_ip = target["status"]["podIP"]
    before = pod_uids()
    pdb = eventually("PDB permits one eviction", lambda: (
        p if (p := json.loads(kube("get", "pdb", SERVICE, "-o", "json")))["status"].get("disruptionsAllowed") == 1 else None))
    assert pdb["status"]["currentHealthy"] == 2
    watch = subprocess.Popen(["kubectl", "--context", CONTEXT, "-n", NS, "exec", "probe", "--",
                              "/app/eye-probe", target_ip, "watch", live_path, cursor],
                             stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, cwd=ROOT)
    try:
        readable, _, _ = select.select([watch.stdout], [], [], 20)
        assert readable, "initial active SSE frame not received"
        frame = json.loads(watch.stdout.readline())
        assert frame["id"] == cursor and not frame["data"]["events"], frame
        eviction = {"apiVersion": "policy/v1", "kind": "Eviction",
                    "metadata": {"name": target_name, "namespace": NS}}
        # Eviction is a subresource; POST to it, not to the policy API group.
        kube("create", "--raw", f"/api/v1/namespaces/{NS}/pods/{target_name}/eviction",
             "-f", "-", input=json.dumps(eviction))
        _, errors = watch.communicate(timeout=40)
        assert watch.returncode == 0, "SSE did not close cleanly on eviction: " + errors[-1000:]
    finally:
        if watch.poll() is None:
            watch.kill()
            watch.communicate(timeout=10)
    wait_for_replacement(before, 1)
    third, _ = admit(3)
    cursor = assert_replay(live_path, cursor, [third])
    duplicate = request("POST", "/ingest/stream", "tenant", body)
    assert duplicate["accepted"] == 0 and duplicate["rejected"] == 1, duplicate
    assert probe("grpc-count", tenant)["count"] == 3
    assert sql(f"SELECT count(*) FROM events WHERE tenant_id='{tenant}'") == "3"
    assert sql(f"SELECT count(*) FROM ingest_receipts WHERE tenant_id='{tenant}'") == "3"
    assert sql(f"SELECT event_count FROM sessions WHERE id='{session}'") == "3"
    assert sql(f"SELECT COALESCE(SUM(event_count),0) FROM eye_monthly_event_usage WHERE tenant_id='{tenant}'") == "3"
    assert sql("SELECT count(*) FROM pending_stream_events") == "0"
    assert sql(f"SELECT string_agg(live_sequence::text, ',' ORDER BY live_sequence) FROM events WHERE tenant_id='{tenant}'") == "1,2,3"
    roles = sql("SELECT DISTINCT usename FROM pg_stat_activity WHERE usename IN ('eye_runtime','eye_ingest') ORDER BY usename").splitlines()
    assert roles == ["eye_ingest", "eye_runtime"], roles
    print("KUBERNETES_HELM_ROLLOUT replicas=2 external_postgres=true split_roles=true service_dns=true grpc=true "
          f"rolling_probe_successes={successes} eviction=true graceful_sse_close=true replay=true receipts=3 events=3")


if __name__ == "__main__":
    main()
