import hashlib
import json
import os
import shutil
from pathlib import Path
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[2] / "deploy/backup/restore-drill.sh"

class RestoreDrillSafety(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.dump = self.root / "downloaded.dump"
        self.dump.write_bytes(b"fixture")
        self.log = self.root / "commands.jsonl"
        bin_dir = self.root / "bin"
        bin_dir.mkdir()
        stub = """#!/usr/bin/env python3
import json, os, sys, time
from pathlib import Path
from urllib.parse import urlsplit
name = Path(sys.argv[0]).name
with open(os.environ["DRILL_TEST_LOG"],"a") as out:
    out.write(json.dumps([name,*sys.argv[1:]])+"\\n")
if name=="createdb" and os.getenv("FAIL_CREATE"):
    sys.exit(1)
if name=="dropdb" and os.getenv("FAIL_DROP"):
    sys.exit(1)
if name=="pg_restore" and os.getenv("SLOW_RESTORE"):
    time.sleep(2.2)
if name=="pg_restore" and os.getenv("FAIL_RESTORE"):
    sys.exit(1)
if name=="psql":
    if "SELECT current_database()" in sys.argv:
        url=next(arg.split("=",1)[1] for arg in sys.argv if arg.startswith("--dbname="))
        print(urlsplit(url).path[1:])
    elif any("timescaledb_information.hypertables" in arg for arg in sys.argv):
        print("1")
    else:
        print(json.dumps({"tenants":2,"sessions":3,"events":4,"pending_stream_events":1,"ingest_receipts":5,"aggregate_counts":2}))
"""
        for name in ("createdb","dropdb","pg_restore","psql"):
            path = bin_dir / name
            path.write_text(stub)
            path.chmod(0o755)
        self.env = dict(os.environ, PATH=str(bin_dir)+os.pathsep+os.environ["PATH"],
                        DRILL_DATABASE_URL="postgresql://drill:example@isolated.test/postgres?sslmode=require",
                        BACKUP_FILE=str(self.dump), DRILL_TEST_LOG=str(self.log),
                        DRILL_REQUIRE_ENCRYPTION="false", DRILL_REQUIRE_RECONCILIATION="false", DRILL_AGE_IDENTITY_FILE="",
                        DRILL_MAX_RESTORE_SECONDS="")
    def checksum(self, digest=None):
        value = digest or hashlib.sha256(self.dump.read_bytes()).hexdigest()
        Path(str(self.dump)+".sha256").write_text(value+"  /old/backup/location/eye.dump\n")
    def run_drill(self, **overrides):
        return subprocess.run(["bash",str(SCRIPT)],env={**self.env,**overrides},text=True,capture_output=True)
    def commands(self):
        return [json.loads(line) for line in self.log.read_text().splitlines()] if self.log.exists() else []
    def test_missing_and_invalid_checksum_fail_before_database_access(self):
        self.assertNotEqual(self.run_drill().returncode,0)
        self.checksum("0"*64)
        self.assertNotEqual(self.run_drill().returncode,0)
        self.assertEqual(self.commands(),[])
    def test_required_encryption_rejects_plaintext_before_database_access(self):
        self.checksum()
        self.assertNotEqual(self.run_drill(DRILL_REQUIRE_ENCRYPTION="true").returncode,0)
        self.assertEqual(self.commands(),[])
        self.dump.write_bytes(b"age-encryption.org/v1\ninvalid")
        self.checksum()
        self.assertNotEqual(self.run_drill().returncode,0)
        self.assertEqual(self.commands(),[])

    @unittest.skipUnless(shutil.which("age") and shutil.which("age-keygen"), "real age CLI required")
    def test_wrong_identity_fails_and_only_drops_fresh_database(self):
        identity=self.root/"identity"
        wrong=self.root/"wrong"
        for key in (identity,wrong):
            subprocess.run(["age-keygen","-o",str(key)],check=True,capture_output=True)
        recipient=subprocess.check_output(["age-keygen","-y",str(identity)],text=True).strip()
        encrypted=subprocess.check_output(["age","-r",recipient],input=b"fixture")
        self.dump.write_bytes(encrypted)
        self.checksum()
        result=self.run_drill(DRILL_REQUIRE_ENCRYPTION="true",DRILL_AGE_IDENTITY_FILE=str(wrong))
        self.assertNotEqual(result.returncode,0)
        commands=self.commands()
        self.assertEqual(commands[0][0],"createdb")
        self.assertEqual(commands[-1][0],"dropdb")
        self.assertEqual(commands[-1][-1],commands[0][-1])

    def test_required_reconciliation_missing_manifest_never_accesses_database(self):
        self.checksum()
        self.assertNotEqual(self.run_drill(DRILL_REQUIRE_RECONCILIATION="true").returncode,0)
        self.assertEqual(self.commands(),[])
        self.assertNotEqual(self.run_drill(DRILL_REQUIRE_RECONCILIATION="invalid").returncode,0)
        self.assertEqual(self.commands(),[])

    def test_relocated_checksum_and_fresh_database(self):
        self.checksum()
        result=self.run_drill()
        self.assertEqual(result.returncode,0,result.stderr)
        commands=self.commands()
        self.assertEqual([x[0] for x in commands],["createdb","psql","pg_restore","psql","dropdb"])
        name=commands[0][-1]
        self.assertRegex(name,r"^eye_drill_[0-9a-f]{32}$")
        self.assertEqual(commands[-1][-1],name)
        self.assertTrue(any("/"+name+"?" in arg for arg in commands[2]))
        self.assertNotIn("--clean",commands[2])
        self.assertIn("restore_elapsed_seconds=",result.stdout)
        self.assertNotIn("example@",result.stdout)
    def test_invalid_restore_budget_fails_before_database_access(self):
        self.checksum()
        for value in ("0", "-1", "01", "3601", "999999999999999999999", "abc", "1+1"):
            with self.subTest(value=value):
                self.assertNotEqual(self.run_drill(DRILL_MAX_RESTORE_SECONDS=value).returncode, 0)
        self.assertEqual(self.commands(), [])

    def test_restore_budget_exceeded_fails_and_cleans_up(self):
        self.checksum()
        result = self.run_drill(DRILL_MAX_RESTORE_SECONDS="1", SLOW_RESTORE="1")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("restore_elapsed_seconds=", result.stdout)
        self.assertNotIn("restore drill passed", result.stdout)
        commands = self.commands()
        self.assertEqual(commands[-1][0], "dropdb")
        self.assertEqual(commands[0][-1], commands[-1][-1])

    def test_valid_restore_budget_allows_success(self):
        self.checksum()
        result = self.run_drill(DRILL_MAX_RESTORE_SECONDS="3600")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("restore drill passed", result.stdout)

    def test_cleanup_failure_never_reports_success(self):
        self.checksum()
        result = self.run_drill(FAIL_DROP="1")
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("restore drill passed", result.stdout)
        self.assertIn("failed to remove disposable restore database", result.stderr)
        commands = self.commands()
        self.assertEqual(commands[-1][0], "dropdb")
        self.assertEqual(commands[0][-1], commands[-1][-1])

    def test_no_drop_if_creation_failed(self):
        self.checksum()
        self.assertNotEqual(self.run_drill(FAIL_CREATE="1").returncode,0)
        self.assertEqual([x[0] for x in self.commands()],["createdb"])
    def test_cleanup_if_restore_fails(self):
        self.checksum()
        self.assertNotEqual(self.run_drill(FAIL_RESTORE="1").returncode,0)
        commands=self.commands()
        self.assertEqual(commands[-1][0],"dropdb")
        self.assertEqual(commands[-1][-1],commands[0][-1])
    def test_timescale_hooks_wrap_restore_and_cleanup(self):
        self.checksum()
        result=self.run_drill(DRILL_TIMESCALE_VERSION="2.19.3")
        self.assertEqual(result.returncode,0,result.stderr)
        commands=self.commands()
        self.assertEqual([x[0] for x in commands],["createdb","psql","psql","psql","pg_restore","psql","psql","psql","dropdb"])
        self.assertIn("CREATE EXTENSION IF NOT EXISTS timescaledb VERSION '2.19.3'",commands[2])
        self.assertIn("SELECT public.timescaledb_pre_restore()",commands[3])
        self.assertIn("SELECT public.timescaledb_post_restore()",commands[5])
        self.assertEqual(commands[0][-1],commands[-1][-1])

    def test_invalid_timescale_version_rejected_before_connection(self):
        self.checksum()
        result=self.run_drill(DRILL_TIMESCALE_VERSION="2.19.3'; DROP DATABASE eye;--")
        self.assertNotEqual(result.returncode,0)
        self.assertEqual(self.commands(),[])

    def test_timescale_restore_failure_still_drops_only_disposable_db(self):
        self.checksum()
        result=self.run_drill(DRILL_TIMESCALE_VERSION="2.19.3",FAIL_RESTORE="1")
        self.assertNotEqual(result.returncode,0)
        commands=self.commands()
        self.assertEqual(commands[-1][0],"dropdb")
        self.assertEqual(commands[0][-1],commands[-1][-1])
        self.assertFalse(any("SELECT public.timescaledb_post_restore()" in cmd for cmd in commands))

    def test_reject_unsafe_connection_overrides(self):
        self.checksum()
        for url in ("postgresql://drill@isolated.test/live",
                    "postgresql://drill@isolated.test/postgres?dbname=live",
                    "postgresql://drill@isolated.test/postgres?service=live",
                    "postgresql://drill@isolated.test/postgres?options=-csearch_path=evil"):
            self.assertNotEqual(self.run_drill(DRILL_DATABASE_URL=url).returncode,0)
        self.assertEqual(self.commands(),[])

    def test_reject_ambiguous_network_targets(self):
        self.checksum()
        for url in (
                "postgresql://drill@isolated.test:99999/postgres",
                "postgresql://drill@isolated.test:0/postgres",
                "postgresql://drill@isolated.test,other/postgres",
                "postgresql://drill@%2Ftmp/postgres",
                "postgresql://drill@isolated.test/postgres\n"):
            with self.subTest(url=url):
                self.assertNotEqual(self.run_drill(DRILL_DATABASE_URL=url).returncode, 0)
                self.assertEqual(self.commands(), [])

    def test_reject_inherited_libpq_connection_overrides(self):
        self.checksum()
        for overrides in (
            {"PGHOSTADDR": "192.0.2.10"},
            {"PGSERVICE": "unexpected-service"},
            {"PGOPTIONS": "-c search_path=unexpected"},
        ):
            with self.subTest(overrides=overrides):
                result = self.run_drill(**overrides)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(self.commands(), [])
                self.assertIn("inherited libpq connection override", result.stderr)
                for value in overrides.values():
                    self.assertNotIn(value, result.stderr)


if __name__=="__main__":
    unittest.main()
