from __future__ import annotations

from dataclasses import dataclass
from http.client import HTTPException
import json
import sqlite3
import time
import uuid
from urllib import request
from urllib.error import HTTPError


_RECEIPT_BYTES = 64 * 1024
_TRANSIENT_STATUS = {408, 429, 500, 502, 503, 504}


@dataclass(frozen=True)
class Diagnostics:
    tenant_id: str
    session_id: str | None
    queued_events: int
    dropped_events: int
    last_flush_at: int | None
    last_error: str | None


class EyeClient:
    """Small Python client with SQLite-backed, retry-safe event delivery."""

    def __init__(self, endpoint: str, api_key: str, tenant_id: str, queue_path: str = ".eye-queue.sqlite3", max_queue_size: int = 10000, *, receipt_aware_flush: bool = False):
        self.endpoint = endpoint.rstrip("/")
        self.api_key = api_key
        self.tenant_id = tenant_id
        if max_queue_size < 1:
            raise ValueError("max_queue_size must be positive")
        self.max_queue_size = max_queue_size
        self.receipt_aware_flush = receipt_aware_flush
        self.db = sqlite3.connect(queue_path)
        self.db.execute("CREATE TABLE IF NOT EXISTS eye_meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)")
        self.db.execute("CREATE TABLE IF NOT EXISTS eye_events (id INTEGER PRIMARY KEY AUTOINCREMENT, event TEXT NOT NULL)")
        self.db.commit()
        try:
            self._bind_queue()
        except Exception:
            self.db.close()
            raise

    def _bind_queue(self) -> None:
        # Bind new queues to endpoint/tenant, never to the API key so rotation
        # is possible. Do not silently adopt previously unbound legacy data
        # when opting into receipt-aware delivery.
        with self.db:
            self.db.execute("BEGIN IMMEDIATE")
            endpoint = self._meta("queue_endpoint")
            tenant = self._meta("queue_tenant")
            if endpoint is not None or tenant is not None:
                if endpoint != self.endpoint or tenant != self.tenant_id:
                    raise ValueError("queue belongs to another endpoint or tenant")
                return
            nonempty = self._meta("session_id") or self.db.execute("SELECT EXISTS(SELECT 1 FROM eye_events)").fetchone()[0]
            if nonempty:
                if self.receipt_aware_flush:
                    raise ValueError("legacy queue has no verified owner; drain with its original configuration or clear it before opting in")
                return
            self._set_meta("queue_endpoint", self.endpoint)
            self._set_meta("queue_tenant", self.tenant_id)

    def clear_queue(self) -> None:
        """Delete queued rows, local session and diagnostics; retain queue ownership."""
        with self.db:
            self.db.execute("DELETE FROM eye_events")
            self.db.execute("DELETE FROM eye_meta WHERE key NOT IN ('queue_endpoint', 'queue_tenant')")

    def _meta(self, key: str) -> str | None:
        row = self.db.execute("SELECT value FROM eye_meta WHERE key = ?", (key,)).fetchone()
        return row[0] if row else None

    def _set_meta(self, key: str, value: str) -> None:
        self.db.execute("INSERT INTO eye_meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", (key, value))

    def ensure_session(self) -> str:
        current = self._meta("session_id")
        if current:
            return current
        body = json.dumps({"tenant_id": self.tenant_id, "device": {"runtime": "python"}}).encode()
        response = request.urlopen(request.Request(self.endpoint + "/sessions", data=body, headers={"Content-Type": "application/json", "x-api-key": self.api_key}, method="POST"))
        data = json.loads(response.read())
        session_id = data.get("session_id") or data.get("ID") or data.get("id")
        if not session_id:
            raise RuntimeError("session creation returned no id")
        self._set_meta("session_id", session_id)
        self.db.commit()
        return session_id

    def track(self, event_name: str, payload: dict | None = None, dims: dict | None = None) -> None:
        if not event_name.strip():
            raise ValueError("event name is required")
        session_id = self._meta("session_id")
        if not session_id:
            raise RuntimeError("call ensure_session first")
        event = {"event_id": uuid.uuid4().hex, "session_id": session_id, "event_name": event_name, "client_ts": int(time.time() * 1000), "payload": payload or {}, "dims": dims or {}}
        self.db.execute("INSERT INTO eye_events(event) VALUES(?)", (json.dumps(event, separators=(",", ":"), allow_nan=not self.receipt_aware_flush),))
        count = self.db.execute("SELECT COUNT(*) FROM eye_events").fetchone()[0]
        dropped = max(0, count - self.max_queue_size)
        if dropped:
            self.db.execute("DELETE FROM eye_events WHERE id IN (SELECT id FROM eye_events ORDER BY id LIMIT ?)", (dropped,))
            self._set_meta("dropped_events", str(int(self._meta("dropped_events") or "0") + dropped))
        self.db.commit()

    def flush(self) -> int:
        if self.receipt_aware_flush:
            return self._flush_receipts()
        rows = self.db.execute("SELECT id, event FROM eye_events ORDER BY id").fetchall()
        if not rows:
            return 0
        events = [json.loads(row[1]) for row in rows]
        try:
            body = json.dumps({"events": events}).encode()
            response = request.urlopen(request.Request(self.endpoint + "/ingest", data=body, headers={"Content-Type": "application/json", "x-api-key": self.api_key}, method="POST"))
            if response.status >= 300:
                raise RuntimeError(f"ingest failed: HTTP {response.status}")
        except Exception as error:
            self._set_meta("last_error", str(error)); self.db.commit(); raise
        self.db.executemany("DELETE FROM eye_events WHERE id = ?", ((row[0],) for row in rows))
        self._set_meta("last_flush_at", str(int(time.time() * 1000)))
        self._set_meta("last_error", "")
        self.db.commit()
        return len(rows)


    def _receipt_post(self, route: str, body: bytes) -> tuple[int, bytes]:
        req = request.Request(self.endpoint + route, data=body, headers={
            "Content-Type": "application/json", "x-api-key": self.api_key
        }, method="POST")
        try:
            response = request.urlopen(req, timeout=10)
        except HTTPError as error:
            status = error.code
            error.close()
            return status, b""
        with response:
            status = response.status
            if status != 200:
                return status, b""
            raw = response.read(_RECEIPT_BYTES + 1)
            if len(raw) > _RECEIPT_BYTES:
                raise ValueError("receipt response too large")
            return status, raw

    def _receipt_attempt(self, events: list[dict]) -> set[str]:
        ids = set()
        identities = []
        for event in events:
            event_id = event.get("event_id")
            session_id = event.get("session_id")
            if (not isinstance(event_id, str) or not isinstance(session_id, str)
                    or not event_id or not session_id
                    or len(event_id.encode()) > 1024 or len(session_id.encode()) > 1024
                    or event_id in ids):
                raise RuntimeError("invalid receipt lookup identities")
            ids.add(event_id)
            identities.append({"event_id": event_id, "session_id": session_id})
        lookup_body = json.dumps({"events": identities}, separators=(",", ":")).encode()
        if len(lookup_body) > _RECEIPT_BYTES:
            raise RuntimeError("receipt lookup request too large")
        body = json.dumps({"events": events}, separators=(",", ":"), allow_nan=False).encode()
        try:
            status, raw = self._receipt_post("/ingest", body)
            if status == 200:
                counts = json.loads(raw)
                if (isinstance(counts, dict) and type(counts.get("accepted")) is int
                        and type(counts.get("rejected")) is int
                        and counts["accepted"] == len(events) and counts["rejected"] == 0):
                    return ids
            elif status not in _TRANSIENT_STATUS:
                raise RuntimeError(f"ingest failed: HTTP {status}")
        except (OSError, HTTPException, ValueError):
            # A disconnect or unreadable success may have committed; query
            # receipt membership before deleting any event from the queue.
            pass
        try:
            status, raw = self._receipt_post("/ingest/receipts", lookup_body)
            if status != 200:
                raise RuntimeError(f"receipt lookup failed: HTTP {status}")
            result = json.loads(raw)
        except (OSError, HTTPException, ValueError) as error:
            raise RuntimeError("receipt lookup unavailable or malformed") from error
        confirmed = set()
        admitted = result.get("admitted_event_ids") if isinstance(result, dict) else None
        if not isinstance(admitted, list):
            raise RuntimeError("invalid receipt lookup response")
        for event_id in admitted:
            if not isinstance(event_id, str) or event_id not in ids or event_id in confirmed:
                raise RuntimeError("unexpected or duplicate receipt identity")
            confirmed.add(event_id)
        return confirmed

    def _flush_receipts(self) -> int:
        # Single client/queue writer. Fix the high-water mark so newly queued
        # data cannot extend the operation indefinitely. Commit only confirmed
        # row IDs, never a positional prefix of an ambiguous batch.
        high_water = self.db.execute("SELECT COALESCE(MAX(id), 0) FROM eye_events").fetchone()[0]
        total = 0
        try:
            while True:
                rows = self.db.execute("SELECT id, event FROM eye_events WHERE id <= ? ORDER BY id LIMIT 100",
                                       (high_water,)).fetchall()
                if not rows:
                    break
                chunk = []
                session = None
                for row_id, raw in rows:
                    event = json.loads(raw)
                    if chunk and event["session_id"] != session:
                        break
                    session = event["session_id"]
                    chunk.append((row_id, event))
                confirmed = self._receipt_attempt([event for _, event in chunk])
                with self.db:
                    self.db.executemany("DELETE FROM eye_events WHERE id = ?",
                                        ((row_id,) for row_id, event in chunk if event["event_id"] in confirmed))
                total += len(confirmed)
                if len(confirmed) != len(chunk):
                    raise RuntimeError(f"{len(chunk) - len(confirmed)} event(s) not confirmed; retained for retry")
        except Exception as error:
            with self.db:
                self._set_meta("last_error", str(error))
            raise
        if total:
            with self.db:
                self._set_meta("last_flush_at", str(int(time.time() * 1000)))
                self._set_meta("last_error", "")
        return total

    def diagnostics(self) -> Diagnostics:
        return Diagnostics(self.tenant_id, self._meta("session_id"), self.db.execute("SELECT COUNT(*) FROM eye_events").fetchone()[0], int(self._meta("dropped_events") or "0"), int(self._meta("last_flush_at")) if self._meta("last_flush_at") else None, self._meta("last_error") or None)

    def close(self) -> None:
        self.db.close()
