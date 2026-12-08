#!/usr/bin/env python3
"""Generate daily calculated-metric snapshots with operator-managed scheduling."""
import argparse
import csv
import datetime as dt
import hashlib
import http.client
import io
import json
import math
import os
from pathlib import Path
import time
import urllib.error
import urllib.parse
import urllib.request

from scheduled_export import (
    ExportError, NoRedirect, RETRY_CODES, day_bounds, export_url,
    publish_daily, retry_delay,
)

KEYS = ("left_event", "left_kind", "right_event", "right_kind", "operation")


def metric_url(endpoint, tenant, definition, start, end):
    if (set(definition) != set(KEYS) or
            any(not isinstance(definition[k], str) for k in KEYS) or
            any(not definition[k].strip() or len(definition[k].encode()) > 1024
                for k in ("left_event", "right_event")) or
            any(definition[k] not in ("events", "sessions") for k in ("left_kind", "right_kind")) or
            definition["operation"] not in ("sum", "difference", "ratio", "percent")):
        raise ExportError("invalid metric definition")
    base = export_url(endpoint, tenant, "", start, end, 1).split("?", 1)[0].removesuffix("/export/events")
    return base + "/analytics/calculated-metric?" + urllib.parse.urlencode(
        dict(tenant_id=tenant, from_ts=start, to_ts=end, **definition))


def validate_result(data, definition):
    if not isinstance(data, dict) or set(data) != {"left", "right", "value"}:
        raise ExportError("invalid metric response")
    a, b, value = data["left"], data["right"], data["value"]
    if any(type(n) is not int or not 0 <= n <= 9223372036854775807 for n in (a, b)):
        raise ExportError("invalid metric operand count")
    op = definition["operation"]
    if op == "sum":
        expected = float(a) + float(b)
    elif op == "difference":
        expected = float(a) - float(b)
    elif b == 0:
        expected = None
    else:
        expected = float(a) / float(b)
        if op == "percent":
            expected *= 100
    if expected is None:
        if value is not None:
            raise ExportError("undefined metric must be null")
    elif (type(value) not in (int, float) or
          abs(value) > 2**64 * 100 or not math.isclose(value, expected, rel_tol=1e-12, abs_tol=0.0)):
        raise ExportError("metric result does not match operands")
    return data


def fetch_metric(url, key, definition):
    if not key or "\r" in key or "\n" in key:
        raise ExportError("missing or invalid report credential")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
    for attempt in range(3):
        try:
            request = urllib.request.Request(url, headers={"x-admin-key": key, "Accept": "application/json"})
            with opener.open(request, timeout=20) as response:
                if response.status != 200 or response.headers.get_content_type() != "application/json":
                    raise ExportError("unexpected report response")
                raw = response.read(65537)
                if len(raw) > 65536:
                    raise ExportError("oversized report response")
                try:
                    data = json.loads(raw)
                except (ValueError, UnicodeError):
                    raise ExportError("invalid metric JSON") from None
                return validate_result(data, definition)
        except urllib.error.HTTPError as error:
            status = error.code
            delay = error.headers.get("Retry-After")
            error.close()
            if status not in RETRY_CODES or attempt == 2:
                raise ExportError(f"report request failed (HTTP {status})") from None
            time.sleep(retry_delay(delay, attempt))
        except (urllib.error.URLError, TimeoutError, OSError, http.client.HTTPException):
            if attempt == 2:
                raise ExportError("report connection failed") from None
            time.sleep(retry_delay(None, attempt))
    raise ExportError("report retry budget exhausted")


def run_report(endpoint, key, tenant, definition, day, today, directory, format, retention_days):
    start, end = day_bounds(day)
    url = metric_url(endpoint, tenant, definition, start, end)
    if not key or "\r" in key or "\n" in key:
        raise ExportError("missing or invalid report credential")
    identity = [url.split("?", 1)[0], tenant, definition, format]
    prefix = "eye-metric-" + hashlib.sha256(json.dumps(identity, sort_keys=True).encode()).hexdigest()[:24]

    def produce():
        result = validate_result(fetch_metric(url, key, definition), definition)
        snapshot = dict(tenant_id=tenant, from_ts=start, to_ts=end, definition=definition, result=result)
        if format == "json":
            return (json.dumps(snapshot, ensure_ascii=False, allow_nan=False) + "\n").encode()
        # CSV contains only numeric data. Definition and tenant are represented
        # by the stable file identity; use JSON for self-describing reports.
        output = io.StringIO(newline="")
        writer = csv.writer(output)
        writer.writerow(("from_ts", "to_ts", "left", "right", "value"))
        writer.writerow((start, end, result["left"], result["right"], result["value"]))
        return output.getvalue().encode()

    return publish_daily(directory, prefix, day, today, format, retention_days, produce)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--endpoint", required=True)
    parser.add_argument("--tenant", required=True)
    parser.add_argument("--left-event", required=True)
    parser.add_argument("--right-event", required=True)
    parser.add_argument("--left-kind", choices=("events", "sessions"), default="events")
    parser.add_argument("--right-kind", choices=("events", "sessions"), default="events")
    parser.add_argument("--operation", choices=("sum", "difference", "ratio", "percent"), required=True)
    parser.add_argument("--day", type=dt.date.fromisoformat)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--format", choices=("json", "csv"), default="json")
    parser.add_argument("--retention-days", type=int, default=7)
    args = parser.parse_args()
    today = dt.datetime.now(dt.timezone.utc).date()
    definition = {k: getattr(args, k) for k in KEYS}
    try:
        run_report(args.endpoint, os.environ.get("EYE_EXPORT_ADMIN_KEY", ""), args.tenant,
                   definition, args.day or today - dt.timedelta(days=1), today,
                   args.output, args.format, args.retention_days)
    except ExportError as error:
        parser.exit(1, f"Scheduled report failed: {error}\n")
    except (OSError, ValueError):
        parser.exit(1, "Scheduled report failed: local storage or serialization error\n")
    print("Scheduled metric report available in private output directory")


if __name__ == "__main__":
    main()
