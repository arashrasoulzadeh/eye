#!/usr/bin/env python3
"""Find the newest complete reconciled backup in a dedicated S3 prefix."""
import datetime
import json
import os
import re
import subprocess
import sys
from urllib.parse import urlsplit

NAME = re.compile(r"eye-(\d{8}T\d{6}Z)-[A-Za-z0-9]{12}\.dump\.age")
MAX_PAGES = 20

def discover(uri, listing, max_pages=MAX_PAGES):
    if not isinstance(uri,str) or not re.fullmatch(r"s3://[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]/[A-Za-z0-9._/-]+",uri):
        raise ValueError("invalid backup prefix URI")
    parsed = urlsplit(uri)
    prefix = parsed.path[1:].rstrip("/") + "/"
    if any(part in ("", ".", "..") for part in prefix[:-1].split("/")):
        raise ValueError("dedicated nonempty backup prefix required")
    objects = set()
    seen_tokens = set()
    token = None
    for _ in range(max_pages):
        data = listing(parsed.netloc,prefix,token)
        if not isinstance(data,dict) or type(data.get("IsTruncated")) is not bool:
            raise ValueError("invalid listing response")
        contents = data.get("Contents",[])
        if not isinstance(contents,list) or len(contents)>1000:
            raise ValueError("invalid listing contents")
        for item in contents:
            if not isinstance(item,dict) or not isinstance(item.get("Key"),str) or type(item.get("Size")) is not int:
                raise ValueError("invalid listing object")
            key = item["Key"]
            if item["Size"]>0 and key.startswith(prefix) and "/" not in key[len(prefix):]:
                objects.add(key)
        if not data["IsTruncated"]:
            break
        token = data.get("NextContinuationToken")
        if not isinstance(token,str) or not token or len(token)>8192 or token in seen_tokens:
            raise ValueError("invalid pagination token")
        seen_tokens.add(token)
    else:
        raise RuntimeError("backup listing exceeded page limit")
    candidates = []
    for key in objects:
        match = NAME.fullmatch(key[len(prefix):])
        if match and key+".sha256" in objects and key+".manifest.age" in objects:
            try:
                stamp = datetime.datetime.strptime(match[1],"%Y%m%dT%H%M%SZ")
            except ValueError:
                continue
            candidates.append((stamp,key))
    if not candidates:
        raise RuntimeError("no complete encrypted backup set")
    # Name time is only a selection hint, not trusted recovery metadata.
    # The restore drill verifies actual snapshot age in the decrypted manifest.
    return "s3://" + parsed.netloc + "/" + max(candidates)[1]

def aws_list(bucket,prefix,token):
    args = ["aws","s3api","list-objects-v2","--bucket",bucket,"--prefix",prefix,
            "--max-keys","1000","--no-paginate","--output","json"]
    if token is not None:
        args += ["--continuation-token",token]
    result = subprocess.run(args,env={**os.environ,"AWS_PAGER":""},
                            stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,
                            check=True,timeout=30)
    if len(result.stdout)>4*1024*1024:
        raise ValueError("listing response too large")
    return json.loads(result.stdout)

if __name__ == "__main__":
    try:
        if len(sys.argv)!=2:
            raise ValueError("expected backup prefix URI")
        print(discover(sys.argv[1],aws_list))
    except Exception:
        print("latest complete backup discovery failed",file=sys.stderr)
        sys.exit(1)
