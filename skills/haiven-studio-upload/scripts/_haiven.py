"""One HTTP call for the studio upload scripts.

Reads HAIVEN_API_URL and HAIVEN_STUDIO_KEY. A write is sent only with --apply.
The key is never printed.
"""

import argparse
import json
import os
import sys
from http.client import HTTPConnection, HTTPSConnection
from urllib.parse import urlencode, urlsplit

USER_AGENT = "haiven-studio-upload"
API_TIMEOUT = 60
PUT_TIMEOUT = 600


class UsageError(Exception):
    pass


class Parser(argparse.ArgumentParser):
    def error(self, message):
        raise UsageError(message)


def parser(description):
    return Parser(description=description)


def add_apply(p):
    p.add_argument("--apply", action="store_true", help="send the write")


def add_studio(p):
    p.add_argument("--studio", required=True)


def add_game(p):
    p.add_argument("--studio", required=True)
    p.add_argument("--game", required=True)


def execute(main):
    try:
        return main(sys.argv[1:])
    except UsageError as exc:
        _write(sys.stderr.buffer, str(exc) + "\n")
        return 1
    except Exception as exc:
        _write(sys.stderr.buffer, redact(str(exc)) + "\n")
        return 1


def require_base():
    raw = os.environ.get("HAIVEN_API_URL", "").strip()
    if not raw:
        raise UsageError("HAIVEN_API_URL is unset")
    parts = urlsplit(raw)
    host = (parts.hostname or "").lower()
    if parts.scheme not in ("https", "http") or not parts.netloc or parts.username or parts.password:
        raise UsageError("base URL must be https, or http://localhost or http://127.0.0.1")
    if parts.scheme == "http" and host not in ("localhost", "127.0.0.1"):
        raise UsageError("the base URL is plain HTTP and not local")
    return raw.rstrip("/")


def require_key():
    key = os.environ.get("HAIVEN_STUDIO_KEY", "")
    if not key.startswith("haiven_sk_"):
        raise UsageError("HAIVEN_STUDIO_KEY is unset or is not a studio key")
    return key


def redact(text):
    key = os.environ.get("HAIVEN_STUDIO_KEY", "")
    if key:
        text = text.replace(key, "[redacted]")
    return text


def dumps(body):
    return json.dumps(body, separators=(",", ":"), ensure_ascii=False).encode("utf-8")


def game_path(studio, game, suffix=""):
    return "/studios/" + studio + "/apps/" + game + suffix


def call(method, path, query=None, body=None, auth=True, apply=False, timeout=API_TIMEOUT):
    """Send one API call. Returns the process exit code. GET ignores apply."""
    base = require_base()
    key = require_key() if auth else None
    url = base + "/" + path.lstrip("/")
    if query:
        url += "?" + urlencode(query)
    raw = dumps(body) if body is not None else None
    if method != "GET" and not apply:
        preview(method, url, raw, key)
        return 0
    status, payload = transmit(method, url, raw, key, timeout, "application/json" if raw is not None else None)
    sys.stdout.buffer.write(payload)
    if 200 <= status < 300:
        return 0
    return 1


def preview(method, url, raw, key):
    text = raw.decode("utf-8") if raw else ""
    if key:
        text = text.replace(key, "[redacted]")
        url = url.replace(key, "[redacted]")
    line = method + " " + url + "\n" + text
    if not line.endswith("\n"):
        line += "\n"
    _write(sys.stdout.buffer, line)


def transmit(method, url, raw, key, timeout, content_type):
    parts = urlsplit(url)
    if parts.scheme == "https":
        conn = HTTPSConnection(parts.hostname, parts.port or 443, timeout=timeout)
    elif parts.scheme == "http":
        conn = HTTPConnection(parts.hostname, parts.port or 80, timeout=timeout)
    else:
        raise UsageError("URL scheme is not http or https")
    target = parts.path or "/"
    if parts.query:
        target += "?" + parts.query
    headers = {"User-Agent": USER_AGENT}
    if key:
        headers["Authorization"] = "Bearer " + key
    if content_type and raw is not None:
        headers["Content-Type"] = content_type
    try:
        conn.request(method, target, body=raw, headers=headers)
        resp = conn.getresponse()
        payload = resp.read()
        status = resp.status
    finally:
        conn.close()
    return status, payload


def _write(buf, text):
    buf.write(text.encode("utf-8"))
