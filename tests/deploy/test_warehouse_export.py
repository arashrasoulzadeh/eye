import base64
import datetime as dt
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parents[2]/"deploy"))
import warehouse_export as warehouse

TODAY=dt.date(2026,12,8)
DAY=TODAY-dt.timedelta(days=1)
START,END=warehouse.day_bounds(DAY)
ROW={"EventID":"e1","TenantID":"a","EventName":"test","ClientTS":START+1,
     "Payload":'{"n":9007199254740993,"text":"\\\\.\\nDROP TABLE events;"}'}

class WarehouseExportTests(unittest.TestCase):
    def test_wire_script_never_interpolates_event_or_tenant_text(self):
        tenant="a'; DROP TABLE events; --"
        row=dict(ROW,TenantID=tenant)
        script=warehouse.warehouse_script("https://eye.example",tenant,[row],START)
        self.assertNotIn(tenant.encode(),script)
        self.assertNotIn(b"DROP TABLE events",script)
        data=script.split(b"COPY eye_wire FROM STDIN;\n",1)[1].split(b"\n\\.\n",1)[0]
        record=json.loads(base64.b64decode(data))
        self.assertEqual(record["tenant"],tenant)
        self.assertEqual(record["rows"],[row])
        self.assertIn(b"ON CONFLICT (source_id, tenant_id, event_id)",script)
        self.assertIn(b"BEGIN;",script)
        self.assertIn(b"COMMIT;",script)

    def test_scope_and_retention_validation_precede_destination(self):
        with patch.object(warehouse,"fetch_rows",return_value=[dict(ROW,TenantID="b")]), patch.object(warehouse,"deliver") as deliver:
            with self.assertRaises(warehouse.ExportError):
                warehouse.run_export("https://eye.example","fixture","a",DAY,TODAY,7,10,{})
            deliver.assert_not_called()
        with patch.object(warehouse,"fetch_rows") as fetch:
            with self.assertRaises(warehouse.ExportError):
                warehouse.run_export("https://eye.example","fixture","a",TODAY,TODAY,7,10,{})
            fetch.assert_not_called()

    def test_retry_uses_identical_transaction_without_ambient_credentials(self):
        with tempfile.TemporaryDirectory() as tmp:
            password=Path(tmp)/"pgpass"
            password.write_text("fixture")
            password.chmod(0o600)
            cfg={"host":"db.example","port":5432,"database":"warehouse","user":"loader",
                 "pgpass":str(password),"sslrootcert":None,"insecure_loopback":False}
            script=b"BEGIN; COMMIT;"
            with patch.dict(os.environ,{"EYE_EXPORT_ADMIN_KEY":"source-secret","PGOPTIONS":"bad","PGHOSTADDR":"bad","PGPASSWORD":"bad"}), patch.object(warehouse.subprocess,"run",side_effect=[subprocess.CompletedProcess([],1),subprocess.CompletedProcess([],0)]) as run, patch.object(warehouse.time,"sleep"):
                warehouse.deliver(script,cfg)
                self.assertEqual(run.call_count,2)
                for call in run.call_args_list:
                    args,kw=call
                    self.assertEqual(kw["input"],script)
                    self.assertEqual(kw["env"]["PGSSLMODE"],"verify-full")
                    self.assertEqual(kw["env"]["PGPASSFILE"],str(password))
                    for key in ("EYE_EXPORT_ADMIN_KEY","PGPASSWORD","PGOPTIONS","PGHOSTADDR"):
                        self.assertNotIn(key,kw["env"])
                    self.assertNotIn("source-secret"," ".join(args[0]))

    def test_connection_validation(self):
        with tempfile.TemporaryDirectory() as tmp:
            password=Path(tmp)/"pgpass"
            password.write_text("fixture")
            password.chmod(0o600)
            config={"host":"db.example","port":5432,"database":"warehouse","user":"loader",
                 "pgpass":str(password),"sslrootcert":None,"insecure_loopback":False}
            for changes in ({"host":"db1,db2"},{"database":"host=other"},{"insecure_loopback":True},{"pgpass":str(password)+".missing"}):
                with self.assertRaises(warehouse.ExportError):
                    warehouse.destination(dict(config,**changes))
            password.chmod(0o644)
            with self.assertRaises(warehouse.ExportError):
                warehouse.destination(config)

    def test_delivery_only_after_verified_complete_scope(self):
        with patch.object(warehouse,"fetch_rows",return_value=[ROW]) as fetch, patch.object(warehouse,"deliver") as deliver:
            self.assertEqual(warehouse.run_export("https://eye.example","fixture","a",DAY,TODAY,7,10,{}),1)
            fetch.assert_called_once_with("https://eye.example","fixture","a","",START,END,10)
            deliver.assert_called_once()

@unittest.skipUnless(os.environ.get("EYE_TEST_WAREHOUSE")=="1","requires disposable PostgreSQL fixture")
class WarehousePostgresIntegration(unittest.TestCase):
    def test_scoped_idempotent_upsert_and_atomic_rollback(self):
        with tempfile.TemporaryDirectory() as tmp:
            password=Path(tmp)/"pgpass"
            password.write_text("127.0.0.1:5432:warehouse:loader:fixture-loader\n127.0.0.1:5432:warehouse:owner:fixture-owner\n")
            password.chmod(0o600)
            config={"host":"127.0.0.1","port":5432,"database":"warehouse","user":"loader",
                    "pgpass":str(password),"sslrootcert":None,"insecure_loopback":True}
            args,env=warehouse.destination(dict(config,user="owner"))
            def inspect(sql):
                return subprocess.run(args+["-At","-c",sql],env=env,check=True,
                                      capture_output=True,text=True,timeout=10).stdout.strip()
            inspect("TRUNCATE eye_warehouse.events")
            def publish(endpoint,tenant,day,row,retention=30):
                with patch.object(warehouse,"fetch_rows",return_value=[row]):
                    return warehouse.run_export(endpoint,"fixture",tenant,day,TODAY,retention,10,config)
            old_day=TODAY-dt.timedelta(days=10)
            old_ts,_=warehouse.day_bounds(old_day)
            for source,tenant in (("https://eye.example","a"),("https://eye.example","b"),("https://other.example","a")):
                publish(source,tenant,old_day,dict(ROW,EventID="old",TenantID=tenant,ClientTS=old_ts))
            row=dict(ROW,BigNumber=9007199254740993)
            publish("https://eye.example","a",DAY,row,7)
            publish("https://eye.example","a",DAY,dict(row,EventName="changed"),7)
            self.assertEqual(inspect("SELECT count(*) FROM eye_warehouse.events"),"3")
            self.assertEqual(inspect("SELECT count(*) FROM eye_warehouse.events WHERE event_id='old'"),"2")
            self.assertEqual(inspect("SELECT event_name || ':' || (record->>'BigNumber') FROM eye_warehouse.events WHERE event_id='e1'"),"changed:9007199254740993")
            bad=warehouse.warehouse_script("https://eye.example","a",[dict(row,EventID="bad",EventName=None)],END+1)
            with patch.object(warehouse.time,"sleep"),self.assertRaises(warehouse.ExportError):
                warehouse.deliver(bad,config)
            self.assertEqual(inspect("SELECT count(*) FROM eye_warehouse.events"),"3")
            self.assertEqual(inspect("SELECT event_name FROM eye_warehouse.events WHERE event_id='e1'"),"changed")

            # Force failure after the new row has been upserted, during retention.
            inspect("CREATE FUNCTION eye_warehouse.reject_delete() RETURNS trigger LANGUAGE plpgsql AS $ BEGIN RAISE EXCEPTION 'fixture failure'; END; $")
            inspect("CREATE TRIGGER reject_delete BEFORE DELETE ON eye_warehouse.events FOR EACH ROW EXECUTE FUNCTION eye_warehouse.reject_delete()")
            try:
                valid=warehouse.warehouse_script("https://eye.example","a",[dict(row,EventID="e2",ClientTS=END)],END)
                with patch.object(warehouse.time,"sleep"),self.assertRaises(warehouse.ExportError):
                    warehouse.deliver(valid,config)
                self.assertEqual(inspect("SELECT count(*) FROM eye_warehouse.events"),"3")
                self.assertEqual(inspect("SELECT count(*) FROM eye_warehouse.events WHERE event_id='e2'"),"0")
                self.assertEqual(inspect("SELECT count(*) FROM eye_warehouse.events WHERE event_id='e1'"),"1")
            finally:
                inspect("DROP TRIGGER reject_delete ON eye_warehouse.events")
                inspect("DROP FUNCTION eye_warehouse.reject_delete()")

if __name__=="__main__":
    unittest.main()
