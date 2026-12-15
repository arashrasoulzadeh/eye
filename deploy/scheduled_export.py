#!/usr/bin/env python3
"""Operator-run UTC-day export to a private local directory (cron compatible)."""
import argparse
import csv
import datetime as dt
import email.utils
import fcntl
import hashlib
import http.client
import io
import json
import math
import os
from pathlib import Path
import re
import stat
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

MAX_BYTES = 16 * 1024 * 1024
RETRY_CODES = {408, 429, 500, 502, 503, 504}
CSV_FIELDS = ("EventID", "SessionID", "TenantID", "EventName", "ClientTS", "IngestTS", "Payload", "Dims", "Source", "UserID", "IsAggregated")


class ExportError(Exception):
    pass


def day_bounds(day):
    start = int(dt.datetime.combine(day, dt.time.min, dt.timezone.utc).timestamp()) * 1000
    return start, start + 86400000 - 1


def export_url(endpoint, tenant, event, start, end, limit):
    # urlsplit removes some controls and cannot distinguish absent from
    # empty query/fragment delimiters. Reject them before composing a URL.
    if any(ch in "?#\\" or ch.isspace() or ord(ch) < 32 or ord(ch) == 127
           for ch in endpoint):
        raise ExportError("invalid endpoint")
    try:
        url = urllib.parse.urlsplit(endpoint)
        port = url.port
    except ValueError:
        raise ExportError("invalid endpoint") from None
    if (url.scheme not in ("https", "http") or not url.hostname or url.username is not None
            or url.password is not None or url.query or url.fragment
            or (url.scheme == "http" and url.hostname not in ("localhost", "127.0.0.1", "::1"))
            or port == 0):
        raise ExportError("use HTTPS or a loopback HTTP endpoint without credentials or query parameters")
    if not tenant.strip() or len(tenant.encode()) > 256 or len(event.encode()) > 1024 or not 1 <= limit <= 1000:
        raise ExportError("invalid tenant, event filter or row limit")
    params = dict(tenant_id=tenant, from_ts=start, to_ts=end, limit=limit, format="json", complete="true")
    if event:
        params["event_name"] = event
    return endpoint.rstrip("/") + "/export/events?" + urllib.parse.urlencode(params)


def validate_rows(rows, tenant, event, start, end, limit):
    if not isinstance(rows, list) or len(rows) > limit:
        raise ExportError("invalid or oversized export response")
    ids = set()
    for row in rows:
        if not isinstance(row, dict):
            raise ExportError("invalid export row")
        event_id, ts = row.get("EventID"), row.get("ClientTS")
        if (row.get("TenantID") != tenant or (event and row.get("EventName") != event)
                or type(ts) is not int or not start <= ts <= end
                or not isinstance(event_id, str) or not event_id or event_id in ids):
            raise ExportError("export row scope or identity mismatch")
        ids.add(event_id)
    return rows


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def retry_delay(header, attempt):
    delay = 2 ** attempt
    if header:
        try:
            if header.isdecimal():
                seconds = int(header)
            else:
                date = email.utils.parsedate_to_datetime(header)
                if date.tzinfo is None:
                    return delay
                seconds = (date - dt.datetime.now(dt.timezone.utc)).total_seconds()
            delay = max(delay, seconds)
        except (ValueError, TypeError, OverflowError):
            pass
    if delay > 60:
        raise ExportError("server retry delay exceeds job budget")
    return delay


def read_bounded_response(response, limit):
    """Read at most limit bytes and verify any declared body length."""
    lengths = response.headers.get_all("Content-Length", [])
    transfers = response.headers.get_all("Transfer-Encoding", [])
    expected = None
    if lengths:
        if len(lengths) != 1 or transfers:
            raise ExportError("ambiguous response framing")
        value = lengths[0].strip()
        if not value.isascii() or not value.isdecimal():
            raise ExportError("invalid response length")
        try:
            expected = int(value)
        except ValueError:
            raise ExportError("invalid response length") from None
        if expected > limit:
            raise ExportError("response exceeds byte limit")
    elif transfers and (len(transfers) != 1 or transfers[0].strip().lower() != "chunked"):
        raise ExportError("unsupported response framing")
    data = response.read(limit + 1)
    if len(data) > limit:
        raise ExportError("response exceeds byte limit")
    if expected is not None and len(data) != expected:
        # HTTPResponse.read(size) can silently return short data on EOF.
        # Let the caller's existing bounded connection retry handle it.
        if len(data) < expected:
            raise http.client.IncompleteRead(data, expected - len(data))
        raise ExportError("response length mismatch")
    return data


def is_json_response(response):
    # Content-Type and completeness are singleton fields, not lists.
    return (response.status == 200
            and len(response.headers.get_all("Content-Type", [])) == 1
            and response.headers.get_content_type() == "application/json")


def strict_response_json(raw):
    """Reject ambiguous object members and numbers that cannot remain finite."""
    def unique_object(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise ValueError("duplicate JSON member")
            result[key] = value
        return result

    def reject_constant(_):
        raise ValueError("nonfinite JSON constant")

    def finite_float(value):
        number = float(value)
        if not math.isfinite(number):
            raise ValueError("nonfinite JSON number")
        return number

    return json.loads(raw, object_pairs_hook=unique_object,
                      parse_constant=reject_constant, parse_float=finite_float)


def fetch_rows(endpoint, key, tenant, event, start, end, limit):
    url = export_url(endpoint, tenant, event, start, end, limit)
    if not key or "\r" in key or "\n" in key:
        raise ExportError("missing or invalid export credential")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
    for attempt in range(3):
        try:
            request = urllib.request.Request(url, headers={"x-admin-key": key, "Accept": "application/json"})
            with opener.open(request, timeout=20) as response:
                if (not is_json_response(response)
                        or response.headers.get_all("X-Eye-Export-Complete", []) != ["true"]):
                    raise ExportError("server did not confirm a complete export")
                data = read_bounded_response(response, MAX_BYTES)
                try:
                    rows = strict_response_json(data)
                except (ValueError, RecursionError):
                    raise ExportError("invalid export JSON") from None
                return validate_rows(rows, tenant, event, start, end, limit)
        except urllib.error.HTTPError as error:
            status = error.code
            header = error.headers.get("Retry-After")
            error.close()
            if status not in RETRY_CODES or attempt == 2:
                raise ExportError(f"export request failed (HTTP {status})") from None
            time.sleep(retry_delay(header, attempt))
        except (urllib.error.URLError, TimeoutError, OSError, http.client.HTTPException):
            if attempt == 2:
                raise ExportError("export connection failed") from None
            time.sleep(retry_delay(None, attempt))
    raise ExportError("export retry budget exhausted")


def encode_rows(rows, format):
    if format == "json":
        return (json.dumps(rows, ensure_ascii=False, allow_nan=False, separators=(",", ":")) + "\n").encode()
    if format != "csv":
        raise ExportError("unsupported export format")
    output = io.StringIO(newline="")
    writer = csv.writer(output)
    writer.writerow(CSV_FIELDS)
    def cell(value):
        if value is None:
            return ""
        if isinstance(value, (int, float)):
            return str(value)
        text = value if isinstance(value, str) else json.dumps(value, ensure_ascii=False)
        return "'" + text if text.lstrip().startswith(("=", "+", "-", "@")) or text.startswith(("\t", "\r", "\n")) else text
    for row in rows:
        writer.writerow([cell(row.get(field)) for field in CSV_FIELDS])
    return output.getvalue().encode("utf-8")


def private_regular(info):
    return stat.S_ISREG(info.st_mode) and info.st_uid == os.getuid() and info.st_mode & 0o077 == 0


def run_export(endpoint, key, tenant, event, day, today, directory, format, limit, retention_days):
    start, end = day_bounds(day)
    url = export_url(endpoint, tenant, event, start, end, limit)
    if not key or "\r" in key or "\n" in key:
        raise ExportError("missing or invalid export credential")
    def produce():
        rows = fetch_rows(endpoint, key, tenant, event, start, end, limit)
        return encode_rows(validate_rows(rows, tenant, event, start, end, limit), format)
    prefix = "eye-" + hashlib.sha256(json.dumps([url.split("?", 1)[0], tenant, event, format]).encode()).hexdigest()[:24]
    return publish_daily(directory, prefix, day, today, format, retention_days, produce)


def publish_daily(directory, prefix, day, today, format, retention_days, produce):
    if not re.fullmatch(r"eye-(?:metric-)?[0-9a-f]{24}", prefix):
        raise ExportError("invalid export identity")
    if format not in ("json", "csv") or not 1 <= retention_days <= 365:
        raise ExportError("invalid export format or retention")
    cutoff = today - dt.timedelta(days=retention_days)
    if not cutoff <= day < today:
        raise ExportError("export day must be completed and inside the retention window")
    directory = Path(directory)
    directory.mkdir(mode=0o700, exist_ok=True)
    info = directory.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o077:
        raise ExportError("output must be an owned private directory, not a symlink")
    target = directory / f"{prefix}-{day.isoformat()}.{format}"
    lock_path = directory / (prefix + ".lock")
    fd = os.open(lock_path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "r+") as lock:
        if not private_regular(os.fstat(lock.fileno())):
            raise ExportError("unsafe export lock file")
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        for file in directory.glob(f"{prefix}-*.{format}"):
            match = re.fullmatch(re.escape(prefix) + r"-(\d{4}-\d{2}-\d{2})\." + format, file.name)
            if match and not file.is_symlink() and file.is_file():
                try:
                    old_day = dt.date.fromisoformat(match[1])
                except ValueError:
                    continue
                if old_day < cutoff:
                    file.unlink()
        if target.exists() or target.is_symlink():
            if not private_regular(target.lstat()):
                raise ExportError("unsafe existing export file")
            return target
        data = produce()
        if len(data) > MAX_BYTES:
            raise ExportError("encoded export exceeds byte limit")
        tmp = None
        try:
            with tempfile.NamedTemporaryFile(dir=directory, prefix=prefix + ".tmp-", delete=False) as output:
                tmp = Path(output.name)
                output.write(data)
                output.flush()
                os.fsync(output.fileno())
            os.replace(tmp, target)
            fd = os.open(directory, os.O_RDONLY | os.O_DIRECTORY)
            try:
                os.fsync(fd)
            finally:
                os.close(fd)
        finally:
            if tmp is not None:
                tmp.unlink(missing_ok=True)
        return target


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--endpoint", required=True)
    parser.add_argument("--tenant", required=True)
    parser.add_argument("--event", default="")
    parser.add_argument("--day", type=dt.date.fromisoformat)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--format", choices=("json", "csv"), default="json")
    parser.add_argument("--limit", type=int, default=1000)
    parser.add_argument("--retention-days", type=int, default=7)
    args = parser.parse_args()
    today = dt.datetime.now(dt.timezone.utc).date()
    try:
        run_export(args.endpoint, os.environ.get("EYE_EXPORT_ADMIN_KEY", ""), args.tenant,
                   args.event, args.day or today - dt.timedelta(days=1), today, args.output,
                   args.format, args.limit, args.retention_days)
    except ExportError as error:
        parser.exit(1, f"Scheduled export failed: {error}\n")
    except (OSError, ValueError):
        parser.exit(1, "Scheduled export failed: local storage or serialization error\n")
    print("Scheduled export available in private output directory")


if __name__ == "__main__":
    main()
