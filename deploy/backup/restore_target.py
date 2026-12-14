"""Validate the single-server PostgreSQL restore target without network access."""
import re
from urllib.parse import parse_qsl, urlsplit

ERROR = "DRILL_DATABASE_URL must identify a dedicated PostgreSQL server's /postgres maintenance database, without connection overrides."
ALLOWED = {"sslmode", "sslrootcert", "sslcert", "sslkey", "connect_timeout", "application_name"}


def validate_restore_target(uri):
    try:
        if any(c.isspace() or ord(c) < 32 or ord(c) == 127 for c in uri):
            raise ValueError()
        url = urlsplit(uri)
        params = parse_qsl(url.query, keep_blank_values=True, strict_parsing=True)
        if (url.scheme not in ("postgres", "postgresql") or not url.hostname
                or not re.fullmatch(r"[A-Za-z0-9._:-]+", url.hostname)
                or url.netloc.count("@") > 1 or url.port == 0
                or url.path != "/postgres" or "#" in uri
                or any(key not in ALLOWED for key, _ in params)
                or len({key for key, _ in params}) != len(params)):
            raise ValueError()
    except ValueError:
        raise ValueError(ERROR) from None
    return url
