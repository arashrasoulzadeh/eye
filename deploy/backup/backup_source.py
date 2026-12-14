"""Offline validation of selected S3 backup sources."""
import re
from urllib.parse import urlsplit

BUCKET = r"[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]"


def parse_backup_prefix(uri):
    if not isinstance(uri, str) or not re.fullmatch(rf"s3://{BUCKET}/[A-Za-z0-9._/-]+", uri):
        raise ValueError("invalid backup prefix URI")
    parsed = urlsplit(uri)
    prefix = parsed.path[1:].rstrip("/") + "/"
    if any(part in ("", ".", "..") for part in prefix[:-1].split("/")):
        raise ValueError("dedicated nonempty backup prefix required")
    return parsed.netloc, prefix


def validate_backup_object(uri):
    # Manual object keys may contain spaces and Unicode. Unlike discovery,
    # this path is an exact object, not a prefix or a directory.
    match = re.fullmatch(rf"s3://{BUCKET}/(.+)", uri) if isinstance(uri, str) else None
    if not match:
        raise ValueError("invalid backup object URI")
    key = match[1]
    if not key.strip() or key.endswith("/") or any(ord(char) < 32 or ord(char) == 127 for char in key):
        raise ValueError("invalid backup object key")
