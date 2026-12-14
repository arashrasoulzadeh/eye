import datetime as dt
import importlib.util
from pathlib import Path
import sys
import unittest

ROOT = Path(__file__).resolve().parents[2]

def load(name, file):
    spec = importlib.util.spec_from_file_location(name, ROOT / "deploy/backup" / file)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module

sys.path.insert(0, str(ROOT / "deploy/backup"))
try:
    discovery = load("discovery", "discover-backup.py")
finally:
    sys.path.pop(0)
reconcile = load("reconcile", "snapshot-reconcile.py")
NOW = dt.datetime(2026, 12, 5, 4, tzinfo=dt.timezone.utc)

def key(stamp, suffix="abcdefgh1234"):
    return "daily/eye-" + stamp + "-" + suffix + ".dump.age"

def page(keys, token=None):
    value = {"Contents": [{"Key": k, "Size": 10} for k in keys], "IsTruncated": token is not None}
    if token is not None:
        value["NextContinuationToken"] = token
    return value

def complete(k):
    return [k, k+".sha256", k+".manifest.age"]

class DiscoveryTests(unittest.TestCase):
    def test_select_latest_complete_across_pages_and_ignore_incomplete(self):
        old = key("20261203T021500Z")
        latest = key("20261204T021500Z")
        incomplete = key("20261205T021500Z")
        calls = []
        def listing(bucket, prefix, token):
            calls.append((bucket,prefix,token))
            return page(complete(old)+[latest, incomplete], "next") if token is None else page([latest+".sha256",latest+".manifest.age",incomplete+".sha256","daily/sub/"+latest])
        self.assertEqual(discovery.discover("s3://fixture/daily/", listing), "s3://fixture/"+latest)
        self.assertEqual(calls, [("fixture","daily/",None),("fixture","daily/","next")])

    def test_missing_empty_or_invalid_objects_fail_closed(self):
        k=key("20261204T021500Z")
        for data in (page([k,k+".sha256"]), page([]), {"IsTruncated":True},
                     {"Contents":[{"Key":k,"Size":0},{"Key":k+".sha256","Size":10},{"Key":k+".manifest.age","Size":10}],"IsTruncated":False}):
            with self.subTest(data=data), self.assertRaises((ValueError,RuntimeError)):
                discovery.discover("s3://fixture/daily", lambda *_:data)
        with self.assertRaises((ValueError,RuntimeError)):
            discovery.discover("s3://fixture/daily", lambda *_:page(complete(k),"same"))
        with self.assertRaises((ValueError,RuntimeError)):
            discovery.discover("s3://fixture/daily", lambda *_:page(complete(k),"more"), max_pages=1)

    def test_invalid_prefix_does_not_invoke_listing(self):
        for uri in ("http://fixture/daily","s3://fixture","s3://fixture/","s3://fixture/daily?x=1","s3://fixture/../daily","s3://fixture/daily\nother"):
            with self.subTest(uri=uri),self.assertRaises(ValueError):
                discovery.discover(uri, lambda *_: self.fail("unexpected listing"))

    def test_snapshot_age_guard(self):
        self.assertEqual(reconcile.snapshot_age(NOW-dt.timedelta(hours=24),"172800",NOW),86400)
        for stamp, maximum in ((NOW-dt.timedelta(hours=49),"172800"),(NOW+dt.timedelta(minutes=6),"172800"),(NOW,"0"),(NOW,"oops")):
            with self.subTest(stamp=stamp, maximum=maximum),self.assertRaises(ValueError):
                reconcile.snapshot_age(stamp,maximum,NOW)
        self.assertEqual(reconcile.snapshot_age(NOW-dt.timedelta(days=100),"",NOW),8640000)

if __name__ == "__main__":
    unittest.main()
