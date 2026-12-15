#!/usr/bin/env python3
"""Deliver one complete UTC-day export to a separate PostgreSQL warehouse."""
import argparse
import base64
import datetime as dt
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import time

from scheduled_export import MAX_BYTES, ExportError, day_bounds, export_url, fetch_rows, validate_rows


def warehouse_wire(endpoint, tenant, **payload):
    # All untrusted values travel in one base64-encoded COPY field, never SQL.
    source = hashlib.sha256(endpoint.rstrip("/").encode()).hexdigest()
    data = json.dumps(dict(source=source,tenant=tenant,**payload),
                      ensure_ascii=False,allow_nan=False,separators=(",",":")).encode()
    if len(data)>MAX_BYTES+4096:
        raise ExportError("warehouse input exceeds byte limit")
    return b"""BEGIN;
SET LOCAL search_path = pg_catalog, pg_temp;
SET LOCAL statement_timeout = '15s';
SET LOCAL lock_timeout = '5s';
CREATE TEMP TABLE eye_wire (encoded text NOT NULL) ON COMMIT DROP;
COPY eye_wire FROM STDIN;
""" + base64.b64encode(data) + b"""
\\.
CREATE TEMP TABLE eye_batch ON COMMIT DROP AS
SELECT convert_from(decode(encoded, 'base64'), 'UTF8')::jsonb AS data FROM eye_wire;
SELECT pg_advisory_xact_lock(hashtextextended((data->>'source') || ':' || (data->>'tenant'), 0)) FROM eye_batch;
"""


def warehouse_script(endpoint, tenant, rows, cutoff):
    return warehouse_wire(endpoint, tenant, rows=rows, cutoff=cutoff) + b"""INSERT INTO eye_warehouse.events (source_id, tenant_id, event_id, client_ts, event_name, record)
SELECT batch.data->>'source', batch.data->>'tenant', event_row.data->>'EventID',
       (event_row.data->>'ClientTS')::bigint, event_row.data->>'EventName', event_row.data
FROM eye_batch AS batch CROSS JOIN LATERAL jsonb_array_elements(batch.data->'rows') AS event_row(data)
WHERE true
ON CONFLICT (source_id, tenant_id, event_id)
DO UPDATE SET client_ts=EXCLUDED.client_ts, event_name=EXCLUDED.event_name, record=EXCLUDED.record;
DELETE FROM eye_warehouse.events AS event USING eye_batch AS batch
WHERE event.source_id=batch.data->>'source' AND event.tenant_id=batch.data->>'tenant'
  AND event.client_ts < (batch.data->>'cutoff')::bigint;
COMMIT;
"""


def warehouse_purge_script(endpoint, tenant):
    # row_security=off does not bypass RLS; PostgreSQL raises if a policy
    # would affect the query. A restricted view cannot prove complete erasure.
    return warehouse_wire(endpoint, tenant) + b"""SET LOCAL row_security = off;
DELETE FROM eye_warehouse.events AS event USING eye_batch AS batch
WHERE event.source_id=batch.data->>'source' AND event.tenant_id=batch.data->>'tenant';
DO $eye_purge$
BEGIN
    IF EXISTS (SELECT 1 FROM eye_warehouse.events AS event CROSS JOIN eye_batch AS batch
               WHERE event.source_id=batch.data->>'source' AND event.tenant_id=batch.data->>'tenant') THEN
        RAISE EXCEPTION 'warehouse purge incomplete';
    END IF;
END;
$eye_purge$;
COMMIT;
"""


def run_purge(endpoint, tenant, confirmed_endpoint, confirmed_tenant, config):
    """Erase the exact destination scope; never contact the Eye source API."""
    if confirmed_endpoint != endpoint or confirmed_tenant != tenant:
        raise ExportError("purge requires exact endpoint and tenant confirmation")
    export_url(endpoint, tenant, "", 0, 0, 1)
    deliver(warehouse_purge_script(endpoint, tenant), config)


def destination(config):
    host, port = config["host"], config["port"]
    database, user = config["database"], config["user"]
    insecure = config["insecure_loopback"]
    if (not re.fullmatch(r"[A-Za-z0-9.:-]{1,253}",host)
            or host.startswith("-") or not 1<=port<=65535
            or not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,62}",database)
            or not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,62}",user)
            or (insecure and host not in ("127.0.0.1","::1"))):
        raise ExportError("invalid warehouse connection configuration")
    try:
        password=Path(config["pgpass"])
        info=password.lstat()
        if not password.is_absolute() or not stat.S_ISREG(info.st_mode) or info.st_uid!=os.getuid() or info.st_mode & 0o077:
            raise ExportError("warehouse password file must be owned and private")
        root=config.get("sslrootcert")
        if root and (not Path(root).is_absolute() or not Path(root).is_file()):
            raise ExportError("invalid warehouse CA certificate path")
    except (OSError,ValueError,TypeError):
        raise ExportError("invalid warehouse credential file") from None
    # Deliberately do not inherit source credentials, libpq connection
    # overrides, startup scripts, or proxy settings.
    env={"PATH":os.environ.get("PATH",os.defpath),"PGPASSFILE":str(password),
         "PGSSLMODE":"disable" if insecure else "verify-full",
         "PGGSSENCMODE":"disable","PGCONNECT_TIMEOUT":"5","PGCLIENTENCODING":"UTF8"}
    if root:
        env["PGSSLROOTCERT"]=root
    args=["psql","-X","-w","-q","-v","ON_ERROR_STOP=1",
          "-h",host,"-p",str(port),"-U",user,"-d",database]
    return args,env


def deliver(script, config):
    args,env=destination(config)
    # A connection loss can occur after COMMIT. Replaying the same bounded
    # transaction is idempotent by the source/tenant/event key.
    for attempt in range(3):
        try:
            result=subprocess.run(args,input=script,env=env,stdout=subprocess.DEVNULL,
                                  stderr=subprocess.DEVNULL,timeout=60,check=False)
            if result.returncode==0:
                return
        except subprocess.TimeoutExpired:
            pass
        except OSError:
            raise ExportError("warehouse client unavailable") from None
        if attempt<2:
            time.sleep(2**attempt)
    raise ExportError("warehouse transaction not confirmed")


def run_export(endpoint,key,tenant,day,today,retention_days,limit,config):
    if not 1<=retention_days<=365 or not today-dt.timedelta(days=retention_days)<=day<today:
        raise ExportError("export day must be completed and inside retention")
    start,end=day_bounds(day)
    export_url(endpoint,tenant,"",start,end,limit)
    rows=validate_rows(fetch_rows(endpoint,key,tenant,"",start,end,limit),tenant,"",start,end,limit)
    if any(not isinstance(row.get("EventName"),str) for row in rows):
        raise ExportError("invalid event name in warehouse export")
    cutoff,_=day_bounds(today-dt.timedelta(days=retention_days))
    deliver(warehouse_script(endpoint,tenant,rows,cutoff),config)
    return len(rows)


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--endpoint",required=True)
    parser.add_argument("--tenant",required=True)
    parser.add_argument("--day",type=dt.date.fromisoformat)
    parser.add_argument("--retention-days",type=int,help="Export retention in days (default: 7)")
    parser.add_argument("--limit",type=int,help="Export row limit (default: 1000)")
    parser.add_argument("--purge-tenant",action="store_true",help="Erase ALL destination rows for the exact source and tenant")
    parser.add_argument("--confirm-endpoint",help="Repeat the exact source endpoint for a purge")
    parser.add_argument("--confirm-tenant",help="Repeat the exact tenant ID for a purge")
    parser.add_argument("--host",required=True)
    parser.add_argument("--port",type=int,default=5432)
    parser.add_argument("--database",required=True)
    parser.add_argument("--user",required=True)
    parser.add_argument("--allow-insecure-loopback",action="store_true")
    args=parser.parse_args()
    if args.purge_tenant:
        if args.confirm_endpoint != args.endpoint or args.confirm_tenant != args.tenant:
            parser.error("purge requires exact endpoint and tenant confirmation")
        if any(value is not None for value in (args.day, args.retention_days, args.limit)):
            parser.error("purge cannot be combined with day, retention or row limit")
    elif args.confirm_endpoint is not None or args.confirm_tenant is not None:
        parser.error("confirmation arguments require --purge-tenant")
    today=dt.datetime.now(dt.timezone.utc).date()
    config=dict(host=args.host,port=args.port,database=args.database,user=args.user,
                pgpass=os.environ.get("EYE_WAREHOUSE_PGPASSFILE",""),
                sslrootcert=os.environ.get("EYE_WAREHOUSE_SSLROOTCERT"),
                insecure_loopback=args.allow_insecure_loopback)
    try:
        if args.purge_tenant:
            run_purge(args.endpoint, args.tenant, args.confirm_endpoint, args.confirm_tenant, config)
            print("Warehouse purge transaction confirmed; verify other copies and backups separately")
            return
        destination(config)
        count=run_export(args.endpoint,os.environ.get("EYE_EXPORT_ADMIN_KEY",""),args.tenant,
                         args.day or today-dt.timedelta(days=1),today,
                         7 if args.retention_days is None else args.retention_days,
                         1000 if args.limit is None else args.limit,config)
    except ExportError as error:
        parser.exit(1,f"Warehouse export failed: {error}\n")
    except (OSError,ValueError,OverflowError,TypeError):
        parser.exit(1,"Warehouse export failed: invalid data or configuration\n")
    print(f"Warehouse transaction confirmed for {count} exported rows")


if __name__=="__main__":
    main()
