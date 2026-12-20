#!/usr/bin/env python3
"""The contract check's session: the same real requests against the Python backend and the Go backend, every answer
compared by value (scripts/contract-check.sh starts both and runs this). Invented people and data only.

Modes (the first argument):
  fakes     the family hub and a push service as stand-ins (HTTP), until killed
  prepare   writes the invented pictures and the push devices' keys into --state
  session   the session on fresh data; swapped: on the data the other backend wrote (the same session's reads, then
            more writes); swapped2: back again. Exit 3: differences found (listed), anything else: the check broke.
  startup   what each backend does with databases that are odd (empty, no alembic_version, a stray table, other head)

What is compared, for each request: status; the body as JSON (timestamps may differ by a few minutes, their shape not);
the headers that matter (Content-Type, Cache-Control, WWW-Authenticate, X-Hub-Renew, X-Accel-Buffering,
Access-Control-*). After each part: every row of every table of both databases, and the schema; the pictures on disk
(size and format, not bytes); the pushes both sent to the stand-in, decrypted.

A difference is printed as `DIFF <part> / <step>: ...` with both answers. Differences already known to be deliberate
(the spec's list) are still printed, tagged [known: ...], so the report can count them.
"""
import argparse
import base64
import concurrent.futures
import hashlib
import http.client
import http.server
import io
import json
import os
import re
import socket
import socketserver
import sqlite3
import subprocess
import sys
import threading
import time
import urllib.parse
from dataclasses import dataclass, field

from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
from cryptography.hazmat.primitives.kdf.hkdf import HKDF

APP_KEY = "chores"
# Invented people of the invented hub: name -> (hub id, role, colour, language, theme, access)
PEOPLE = {
    "Pia": (11, "PARENT", "#e6550d", "en", "light", True),
    "Paul": (12, "PARENT", None, "de", "aurora", True),
    "Ben": (13, "CHILD", "#3182bd", "de", "aurora", True),
    "Lea": (14, "CHILD", None, "en", "pastel", True),
    "Tom": (15, "CHILD", "#31a354", "fr", "aurora", True),
    "Ida": (16, "CHILD", None, "de", "aurora", False),
    "Zoe": (17, "CHILD", "#756bb1", "en", "aurora", False),
}
RENEWING = ["Lea"]
TS = re.compile(r"^\d{4}-\d\d-\d\d[T ]\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)?$")
UUID = re.compile(r"[0-9a-f]{32}")
HEADERS_COMPARED = (
    "content-type", "cache-control", "www-authenticate", "x-hub-renew", "x-accel-buffering", "access-control-allow-origin",
    "access-control-allow-credentials", "access-control-allow-methods", "access-control-allow-headers",
    "access-control-max-age", "vary", "content-disposition", "retry-after", "location",
)
# Seconds two timestamps of the same step may be apart (the two backends answer one after the other)
TOLERANCE = 300


def b64u(data: bytes) -> str:
    return base64.urlsafe_b64encode(data).decode().rstrip("=")


def unb64u(text: str) -> bytes:
    return base64.urlsafe_b64decode(text + "=" * (-len(text) % 4))


# ---------------------------------------------------------------- the stand-ins: the hub and the push service

def device_key(name: str) -> ec.EllipticCurvePrivateKey:
    """A push device's key pair, the same on every run (invented)."""
    n = int.from_bytes(hashlib.sha256(f"device-{name}".encode()).digest(), "big")
    return ec.derive_private_key(n % (2**255) + 1, ec.SECP256R1())


def device_public(name: str) -> bytes:
    return device_key(name).public_key().public_bytes(serialization.Encoding.X962, serialization.PublicFormat.UncompressedPoint)


def device_auth(name: str) -> bytes:
    return hashlib.sha256(f"auth-{name}".encode()).digest()[:16]


def decrypt_push(device: str, body: bytes) -> str:
    """RFC 8291 (aes128gcm): what a push service would hand the device."""
    salt, _, idlen = body[:16], body[16:20], body[20]
    sender = body[21 : 21 + idlen]
    ciphertext = body[21 + idlen :]
    mine = device_key(device)
    shared = mine.exchange(ec.ECDH(), ec.EllipticCurvePublicKey.from_encoded_point(ec.SECP256R1(), sender))
    info = b"WebPush: info\0" + device_public(device) + sender
    ikm = HKDF(hashes.SHA256(), 32, device_auth(device), info).derive(shared)
    key = HKDF(hashes.SHA256(), 16, salt, b"Content-Encoding: aes128gcm\0").derive(ikm)
    nonce = HKDF(hashes.SHA256(), 12, salt, b"Content-Encoding: nonce\0").derive(ikm)
    plain = AESGCM(key).decrypt(nonce, ciphertext, None)
    return plain.rstrip(b"\0")[:-1].decode()


class Fakes:
    """The hub's two answers (port of family_hub_client/fake.py, over HTTP), a control door, a push service."""

    def __init__(self):
        self.lock = threading.Lock()
        self.people = {n: dict(id=p[0], name=n, role=p[1], color=p[2], language=p[3], theme=p[4]) for n, p in PEOPLE.items()}
        self.access = {n for n, p in PEOPLE.items() if p[5]}
        self.renewing = set(RENEWING)
        self.down = False
        self.pushes: list[dict] = []
        self.hub_calls = 0

    def known(self, name):
        return f"tok-{name}", f"cf-{name}"

    def caller(self, headers):
        if "Cf-Connecting-Ip" in headers:
            sent, idx = headers.get("Cf-Access-Jwt-Assertion"), 1
        else:
            scheme, _, sent = headers.get("Authorization", "").partition(" ")
            sent, idx = (sent if scheme.lower() == "bearer" else None), 0
        return next((p for n, p in self.people.items() if sent and self.known(n)[idx] == sent), None)

    def answer(self, path, headers):
        url = urllib.parse.urlsplit(path)
        query = urllib.parse.parse_qs(url.query)
        caller = self.caller(headers)
        with self.lock:
            self.hub_calls += 1
            if self.down:
                return 503, None
            if url.path == "/api/session":
                if caller is None:
                    return 200, {"valid": False, "person": None}
                app = query["app"][0] if "app" in query else None
                answer = {"valid": True, "person": self.json(caller),
                          "renew": "Cf-Connecting-Ip" not in headers and caller["name"] in self.renewing}
                if app is not None:
                    answer["access"] = app == APP_KEY and caller["name"] in self.access
                return 200, answer
            m = re.fullmatch(r"/api/apps/([^/]+)/people", url.path)
            if m:
                if caller is None:
                    return 401, None
                if urllib.parse.unquote(m.group(1)) != APP_KEY:
                    return 404, None
                if caller["name"] not in self.access:
                    return 403, None
                listed = sorted((self.people[n] for n in self.access), key=lambda p: p["name"].strip().casefold())
                return 200, [self.json(p) for p in listed]
        return 404, None

    @staticmethod
    def json(p):
        return {"id": p["id"], "name": p["name"], "role": p["role"], "color": p["color"], "language": p["language"],
                "theme": p["theme"]}

    def control(self, op):
        with self.lock:
            kind = op["op"]
            if kind == "remove_access":
                self.access.discard(op["name"])
            elif kind == "give_access":
                self.access.add(op["name"])
            elif kind == "down":
                self.down = bool(op["value"])
            elif kind == "renewing":
                self.renewing = set(op["names"])
            elif kind == "rename":
                self.people[op["name"]]["name"] = op["to"]
            elif kind == "set":
                self.people[op["name"]].update(op["fields"])
            elif kind == "clear_pushes":
                self.pushes.clear()
            elif kind == "pushes":
                return list(self.pushes)
            elif kind == "calls":
                return self.hub_calls
            else:
                raise ValueError(kind)
        return "ok"


def serve_fakes(bind: str, port: int) -> None:
    fakes = Fakes()

    class Handler(http.server.BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, *args):
            pass

        def reply(self, status, body=None):
            data = b"" if body is None else json.dumps(body).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self):
            self.reply(*fakes.answer(self.path, {k: v for k, v in self.headers.items()}))

        def do_POST(self):
            length = int(self.headers.get("Content-Length") or 0)
            body = self.rfile.read(length)
            if self.path == "/_ctl":
                self.reply(200, fakes.control(json.loads(body)))
                return
            m = re.fullmatch(r"/push/(\d+)", urllib.parse.urlsplit(self.path).path)
            if not m:
                self.reply(404)
                return
            query = urllib.parse.parse_qs(urllib.parse.urlsplit(self.path).query)
            with fakes.lock:
                fakes.pushes.append({
                    "backend": query.get("b", ["?"])[0], "device": query.get("d", ["?"])[0], "code": int(m.group(1)),
                    "headers": {k.lower(): v for k, v in self.headers.items() if k.lower() in (
                        "ttl", "content-encoding", "content-type", "authorization", "urgency", "topic")},
                    "body": base64.b64encode(body).decode()})
            self.reply(int(m.group(1)) if int(m.group(1)) != 201 else 201, {})

    class Server(socketserver.ThreadingMixIn, http.server.HTTPServer):
        daemon_threads = True
        request_queue_size = 64

    Server((bind, port), Handler).serve_forever()


# ---------------------------------------------------------------- one backend, and the answers

@dataclass
class Backend:
    name: str  # "python" or "go"
    host: str
    port: int
    data: str  # the data folder: data/, uploads/, backups/ in it
    hub: str = ""  # host:port of the stand-ins
    uploads: dict = field(default_factory=dict)  # normalised picture name -> the real one

    @property
    def db(self):
        return os.path.join(self.data, "data", "chorespec.db")


@dataclass
class Answer:
    status: int
    headers: dict
    body: bytes
    seconds: float

    @property
    def json(self):
        try:
            return json.loads(self.body)
        except ValueError:
            return None

    def shown(self, limit=300):
        text = self.body[:limit].decode("utf-8", "replace")
        return f"{self.status} {text}"


def request(backend: Backend, method, path, headers=None, body=None, timeout=30) -> Answer:
    conn = http.client.HTTPConnection(backend.host, backend.port, timeout=timeout)
    started = time.monotonic()
    try:
        conn.request(method, path, body=body, headers={"Connection": "close", **(headers or {})})
        response = conn.getresponse()
        data = response.read()
        return Answer(response.status, {k.lower(): v for k, v in response.getheaders()}, data, time.monotonic() - started)
    finally:
        conn.close()


def multipart(fields: dict, files: dict) -> tuple[bytes, str]:
    boundary = "----contract" + hashlib.sha256(repr(sorted(fields)).encode()).hexdigest()[:16]
    out = io.BytesIO()
    for name, value in fields.items():
        out.write(f'--{boundary}\r\nContent-Disposition: form-data; name="{name}"\r\n\r\n{value}\r\n'.encode())
    for name, (filename, ctype, data) in files.items():
        out.write(f'--{boundary}\r\nContent-Disposition: form-data; name="{name}"; filename="{filename}"\r\n'
                  f"Content-Type: {ctype}\r\n\r\n".encode())
        out.write(data)
        out.write(b"\r\n")
    out.write(f"--{boundary}--\r\n".encode())
    return out.getvalue(), f"multipart/form-data; boundary={boundary}"


def hub_control(hub: str, **op):
    host, port = hub.split(":")
    conn = http.client.HTTPConnection(host, int(port), timeout=10)
    conn.request("POST", "/_ctl", body=json.dumps(op), headers={"Content-Type": "application/json"})
    out = json.loads(conn.getresponse().read())
    conn.close()
    return out


# ---------------------------------------------------------------- comparing

def parse_time(text):
    text = text.replace("Z", "+00:00").replace(" ", "T")
    from datetime import datetime, timezone
    value = datetime.fromisoformat(text)
    return value if value.tzinfo else value.replace(tzinfo=timezone.utc)


def shape(text):
    return re.sub(r"\d", "d", text)


def norm_str(text):
    # A picture's name is random; a push endpoint names the backend that was asked to subscribe it
    return re.sub(r"\bb=(python|go)&", "b=<backend>&", UUID.sub("<uuid>", text))


SYSTEMATIC: dict[str, int] = {}


def systematic(text: str) -> None:
    """A difference that is the same everywhere (a header on every answer, 1.0 against 1): counted, shown once at the end."""
    SYSTEMATIC[text] = SYSTEMATIC.get(text, 0) + 1


def compare(a, b, path="", out=None, notes=None):
    """Differences between two JSON values, as lines. Timestamps: the same shape and close in time."""
    out = [] if out is None else out
    if isinstance(a, dict) and isinstance(b, dict):
        for key in sorted(set(a) | set(b)):
            if key not in a:
                out.append(f"{path}/{key}: only in Go: {json.dumps(b[key])[:120]}")
            elif key not in b:
                out.append(f"{path}/{key}: only in Python: {json.dumps(a[key])[:120]}")
            else:
                compare(a[key], b[key], f"{path}/{key}", out, notes)
    elif isinstance(a, list) and isinstance(b, list):
        if len(a) != len(b):
            out.append(f"{path}: {len(a)} items in Python, {len(b)} in Go")
        for i, (x, y) in enumerate(zip(a, b)):
            compare(x, y, f"{path}[{i}]", out, notes)
    elif isinstance(a, str) and isinstance(b, str):
        if a == b or norm_str(a) == norm_str(b):
            return out
        if TS.match(a) and TS.match(b) and shape(a) == shape(b):
            if abs((parse_time(a) - parse_time(b)).total_seconds()) <= TOLERANCE:
                return out
        out.append(f"{path}: Python {a[:100]!r}, Go {b[:100]!r}")
    else:
        numbers = all(isinstance(x, (int, float)) and not isinstance(x, bool) for x in (a, b))
        if numbers and a == b and type(a) is not type(b):
            systematic(f"number written differently: Python {a!r}, Go {b!r} (at {re.sub(r'\[\d+\]', '[]', path)})")
        elif type(a) is not type(b):
            out.append(f"{path}: Python {a!r} ({type(a).__name__}), Go {b!r} ({type(b).__name__})")
        elif a != b:
            out.append(f"{path}: Python {a!r}, Go {b!r}")
    return out


# ---------------------------------------------------------------- the session

def canon_sql(text: str) -> str:
    """A CREATE TABLE with its table constraints in a fixed order: Alembic's batch mode (SQLite) writes them in the order
    of a Python set, so Python's own text for one table changes from run to run (the meaning does not)."""
    m = re.match(r"^(CREATE TABLE [^(]*\()(.*)\)\s*$", text)
    if not m:
        return text
    items, depth, current = [], 0, ""
    for ch in m.group(2):
        depth += ch == "("
        depth -= ch == ")"
        if ch == "," and depth == 0:
            items.append(current.strip())
            current = ""
        else:
            current += ch
    items.append(current.strip())
    columns = [i for i in items if not re.match(r"^(CONSTRAINT|PRIMARY KEY|FOREIGN KEY|UNIQUE|CHECK)\b", i)]
    constraints = sorted(i for i in items if i not in columns)
    return m.group(1) + ", ".join(columns + constraints) + " )"


class Check:
    """Both backends, one part of the session, the differences found."""

    def __init__(self, part, py: Backend, go: Backend, state: str):
        self.part, self.py, self.go, self.state = part, py, go, state
        self.diffs: list[dict] = []
        self.seen: list[dict] = []  # every step: route, both statuses, detail
        self.notes: list[str] = []
        self.steps = 0
        self.ids: dict = {}
        self.hub = py.hub

    # --- reporting

    def diff(self, label, lines, py_shown="", go_shown="", known=None):
        entry = {"part": self.part, "step": label, "lines": lines, "known": known, "python": py_shown, "go": go_shown}
        self.diffs.append(entry)
        tag = f" [known: {known}]" if known else ""
        print(f"DIFF {self.part} / {label}{tag}")
        for line in lines[:12]:
            print(f"    {line}")
        if len(lines) > 12:
            print(f"    ... {len(lines) - 12} more")
        if py_shown or go_shown:
            print(f"    Python: {py_shown[:260]}")
            print(f"    Go:     {go_shown[:260]}")

    def note(self, text):
        self.notes.append(text)
        print(f"NOTE {self.part}: {text}")

    # --- one request against both

    def headers_for(self, who, cookie, outside, extra, csrf):
        h = dict(extra or {})
        if who is not None:
            tok = f"cf-{who}" if outside else f"tok-{who}"
            if outside:
                h["Cf-Access-Jwt-Assertion"] = tok
            elif cookie:
                h["Cookie"] = f"hub_session={tok}"
            else:
                h["Authorization"] = f"Bearer {tok}"
        if outside:
            h["Cf-Connecting-Ip"] = "203.0.113.7"
        if csrf:
            h["X-Requested-With"] = "chores"
        return h

    def call(self, label, method, path, who="Pia", *, json_body=None, raw=None, ctype=None, files=None, fields=None,
             cookie=False, outside=False, headers=None, csrf=False, expect=None, known=None, body_json_text=None,
             compare_headers=True, quiet=False):
        """The request to both; returns (python's answer, Go's answer). `path` may be a function of the backend."""
        self.steps += 1
        answers = []
        for backend in (self.py, self.go):
            p = path(backend) if callable(path) else path
            h = self.headers_for(who, cookie, outside, headers, csrf)
            data = None
            if json_body is not None:
                data = json.dumps(json_body).encode()
                h["Content-Type"] = "application/json"
            elif body_json_text is not None:
                data = body_json_text.encode()
                h["Content-Type"] = "application/json"
            elif files is not None:
                data, h["Content-Type"] = multipart(fields or {}, files)
            elif raw is not None:
                data = raw
                if ctype:
                    h["Content-Type"] = ctype
            try:
                answers.append(request(backend, method, p, h, data))
            except Exception as error:  # a backend that does not answer
                answers.append(Answer(0, {}, repr(error).encode(), 0))
        ap, ag = answers
        shown_path = path(self.py) if callable(path) else path
        self.record(label, method, shown_path, ap, ag, who)
        self.judge(label, ap, ag, expect, known, compare_headers, quiet)
        return ap, ag

    def record(self, label, method, path, ap, ag, who):
        def detail(a):
            j = a.json
            if isinstance(j, dict) and "detail" in j:
                return j["detail"] if isinstance(j["detail"], str) else "<list>"
            return None
        self.seen.append({"part": self.part, "step": label, "method": method, "path": urllib.parse.urlsplit(path).path,
                          "python": ap.status, "go": ag.status, "python_detail": detail(ap), "go_detail": detail(ag),
                          "who": who})

    def judge(self, label, ap, ag, expect, known, compare_headers, quiet):
        lines = []
        if expect is not None and (ap.status != expect or ag.status != expect):
            lines.append(f"expected {expect} from both (the script's plan): Python {ap.status}, Go {ag.status}")
        if ap.status != ag.status:
            lines.append(f"status: Python {ap.status}, Go {ag.status}")
        else:
            jp, jg = ap.json, ag.json
            both_422 = ap.status == 422
            if both_422:
                # The texts of 422 differ by design (spec); a detail that is a plain code must equal
                dp = jp.get("detail") if isinstance(jp, dict) else None
                dg = jg.get("detail") if isinstance(jg, dict) else None
                if isinstance(dp, str) or isinstance(dg, str):
                    if dp != dg:
                        lines.append(f"422 detail: Python {dp!r}, Go {dg!r}")
                else:
                    known = known or "422 texts differ"
            elif jp is not None and jg is not None:
                compare(jp, jg, "", lines)
            elif ap.body != ag.body and not (not ap.body.strip() and not ag.body.strip()):
                if jp is None and jg is None:
                    if ap.body != ag.body and ap.headers.get("content-type", "").split(";")[0] not in ("image/webp",):
                        lines.append(f"body: Python {ap.body[:100]!r}, Go {ag.body[:100]!r}")
                else:
                    lines.append(f"body: Python {ap.body[:100]!r}, Go {ag.body[:100]!r}")
            if compare_headers:
                for name in HEADERS_COMPARED:
                    hp, hg = ap.headers.get(name), ag.headers.get(name)
                    if name == "location" and hp and hg:
                        hp, hg = re.sub(r"^https?://[^/]+", "", hp), re.sub(r"^https?://[^/]+", "", hg)
                    if name == "content-type" and hp and hg:
                        hp, hg = hp.replace("; charset=utf-8", "").lower(), hg.replace("; charset=utf-8", "").lower()
                    if hp != hg and name == "content-type" and ap.status == 204:
                        systematic(f"header content-type on a 204: Python {hp!r}, Go {hg!r}")
                    elif hp != hg and name == "vary":
                        systematic(f"header vary: Python {hp!r}, Go {hg!r}")
                    elif hp != hg:
                        lines.append(f"header {name}: Python {hp!r}, Go {hg!r}")
        if lines:
            self.diff(label, lines, ap.shown(), ag.shown(), known)
        elif not quiet and known is None:
            pass

    # --- the data both wrote

    def snapshot(self, label):
        """Every row of every table, both databases, compared; the schema too."""
        tables = {}
        for backend in (self.py, self.go):
            conn = sqlite3.connect(f"file:{backend.db}?mode=ro", uri=True, timeout=10)
            conn.row_factory = sqlite3.Row
            schema = [tuple(r) for r in conn.execute(
                "SELECT type, name, tbl_name, sql FROM sqlite_master WHERE name NOT LIKE 'sqlite\\_%' ESCAPE '\\' "
                "ORDER BY type, name")]
            data = {}
            for (kind, name, _, _) in schema:
                if kind == "table":
                    cols = [r[1] for r in conn.execute(f'PRAGMA table_info("{name}")')]
                    rows = []
                    for r in conn.execute(f'SELECT * FROM "{name}" ORDER BY 1'):
                        rows.append({c: (v.hex() if isinstance(v, bytes) else v) for c, v in zip(cols, r)})
                    data[name] = rows
            tables[backend.name] = (schema, data)
            conn.close()
        (sp, dp), (sg, dg) = tables["python"], tables["go"]
        lines = []
        squash = lambda rows: {tuple(canon_sql(re.sub(r"\s+", " ", str(x))) for x in r) for r in rows}
        if squash(sp) != squash(sg):
            for row in sorted(squash(sp) - squash(sg)):
                lines.append(f"schema only in Python: {row}")
            for row in sorted(squash(sg) - squash(sp)):
                lines.append(f"schema only in Go: {row}")
        for t in sorted(set(dp) | set(dg)):
            if t not in dp or t not in dg:
                lines.append(f"table {t} only in one")
                continue
            sub = []
            compare(dp[t], dg[t], t, sub)
            lines.extend(sub)
        counts = {t: len(r) for t, r in dp.items()}
        self.note(f"rows after {label}: " + ", ".join(f"{t} {n}" for t, n in sorted(counts.items())))
        if lines:
            self.diff(f"database after {label}", lines)
        return dp

    def pictures(self, label):
        from PIL import Image
        found = {}
        for backend in (self.py, self.go):
            folder = os.path.join(backend.data, "uploads")
            pics = []
            for name in sorted(os.listdir(folder), key=lambda n: os.path.getmtime(os.path.join(folder, n))):
                if name.startswith("."):
                    continue
                try:
                    with Image.open(os.path.join(folder, name)) as im:
                        pics.append((name.rsplit(".", 1)[-1], im.format, im.size))
                except Exception as error:
                    pics.append((name, "unreadable", str(error)[:40]))
            found[backend.name] = pics
        # Names are random, the order of writing is not: compare as sorted lists of what the pictures are
        lp, lg = sorted(map(str, found["python"])), sorted(map(str, found["go"]))
        if lp != lg:
            self.diff(f"pictures on disk after {label}", [f"Python {lp}", f"Go {lg}"])
        self.note(f"pictures on disk after {label}: {len(found['python'])} / {len(found['go'])}")

    def backups(self, label):
        names = {}
        for backend in (self.py, self.go):
            folder = os.path.join(backend.data, "backups")
            names[backend.name] = sorted(re.sub(r"\d", "d", n) for n in os.listdir(folder)) if os.path.isdir(folder) else []
        if names["python"] != names["go"]:
            self.diff(f"backup files after {label}", [f"Python {names['python']}", f"Go {names['go']}"])

    def collect_pushes(self, label, expect_some=True):
        """What both sent to the push stand-in (decrypted), compared."""
        last, stable_since, deadline = -1, time.monotonic(), time.monotonic() + 6
        while time.monotonic() < deadline:
            log = hub_control(self.hub, op="pushes")
            n = len(log)
            if n != last:
                last, stable_since = n, time.monotonic()
            elif time.monotonic() - stable_since > 1.2:
                break
            time.sleep(0.2)
        hub_control(self.hub, op="clear_pushes")
        per = {"python": [], "go": []}
        for entry in log:
            who = per.get(entry["backend"])
            if who is None:
                continue
            body = base64.b64decode(entry["body"])
            try:
                payload = json.loads(decrypt_push(entry["device"], body))
            except Exception as error:
                payload = f"undecryptable: {error!r}"
            auth = entry["headers"].get("authorization", "")
            scheme = auth.split(" ")[0].lower() if auth else ""
            k = re.search(r"k=([\w-]+)", auth)
            who.append({"device": entry["device"], "code": entry["code"], "ttl": entry["headers"].get("ttl"),
                        "encoding": entry["headers"].get("content-encoding"), "scheme": scheme,
                        "vapid_key": k.group(1) if k else None, "payload": payload})
        for v in per.values():
            v.sort(key=lambda e: (e["device"], json.dumps(e["payload"], sort_keys=True)))
        lines = compare(per["python"], per["go"], "pushes")
        self.note(f"pushes after {label}: Python {len(per['python'])}, Go {len(per['go'])}")
        if lines:
            self.diff(f"pushes after {label}", lines, json.dumps(per["python"])[:600], json.dumps(per["go"])[:600])
        return per

    def sql(self, statement, args=()):
        """The same change in both databases (invented history: days that have not passed yet)."""
        for backend in (self.py, self.go):
            conn = sqlite3.connect(backend.db, timeout=30)
            conn.execute(statement, args)
            conn.commit()
            conn.close()


# ---------------------------------------------------------------- pictures and events for the session

def make_pictures(folder: str) -> None:
    """Invented pictures, written once (noise over a gradient, as a camera's)."""
    import random
    from PIL import Image
    os.makedirs(folder, exist_ok=True)
    rnd = random.Random(7)

    def picture(w, h):
        im = Image.effect_noise((w, h), 30).convert("RGB")
        grad = Image.linear_gradient("L").resize((w, h))
        return Image.merge("RGB", (im.getchannel(0), grad, im.getchannel(0).transpose(Image.Transpose.ROTATE_180)))

    small = picture(320, 200)
    small.save(f"{folder}/small.jpg", quality=85)
    small.save(f"{folder}/small.png")
    small.save(f"{folder}/small.gif")
    small.save(f"{folder}/small.webp", quality=80)
    small.save(f"{folder}/small.bmp")
    small.save(f"{folder}/small.tiff")
    picture(2600, 1800).save(f"{folder}/big.png")
    tall = picture(900, 2000)
    exif = Image.Exif()
    exif[0x0112] = 6  # rotated: the picture must stand upright
    tall.save(f"{folder}/rotated.jpg", quality=85, exif=exif)
    open(f"{folder}/garbage.jpg", "wb").write(bytes(rnd.getrandbits(8) for _ in range(5000)))
    open(f"{folder}/too-big.jpg", "wb").write(b"\xff\xd8\xff" + bytes(rnd.getrandbits(8) for _ in range(1000)) * 10500)


class Events:
    """GET /events of both backends, read in the background."""

    def __init__(self, check: Check, who="Pia"):
        self.check, self.lines, self.headers, self.threads, self.stop = check, {}, {}, [], False
        for backend in (check.py, check.go):
            self.lines[backend.name] = []
            t = threading.Thread(target=self.read, args=(backend, who), daemon=True)
            t.start()
            self.threads.append(t)
        deadline = time.monotonic() + 8
        while time.monotonic() < deadline and not all(self.lines[n] for n in self.lines):
            time.sleep(0.1)

    def read(self, backend, who):
        try:
            conn = http.client.HTTPConnection(backend.host, backend.port, timeout=40)
            conn.request("GET", "/events", headers={"Authorization": f"Bearer tok-{who}", "Accept": "text/event-stream"})
            response = conn.getresponse()
            self.headers[backend.name] = (response.status, {k.lower(): v for k, v in response.getheaders()})
            while not self.stop:
                line = response.fp.readline()
                if not line:
                    break
                line = line.decode().strip()
                if line.startswith("data:"):
                    self.lines[backend.name].append(line[5:].strip())
            conn.close()
        except Exception as error:
            self.lines[backend.name].append(f"error {error!r}")

    def finish(self, label):
        time.sleep(1.0)
        self.stop = True
        hp, hg = self.headers.get("python"), self.headers.get("go")
        lines = []
        if hp is None or hg is None:
            lines.append(f"a stream did not open: Python {hp and hp[0]}, Go {hg and hg[0]}")
        else:
            if hp[0] != hg[0]:
                lines.append(f"status: Python {hp[0]}, Go {hg[0]}")
            for name in ("content-type", "cache-control", "x-accel-buffering", "connection"):
                if hp[1].get(name) != hg[1].get(name):
                    lines.append(f"header {name}: Python {hp[1].get(name)!r}, Go {hg[1].get(name)!r}")
        lp = [json.loads(x) if x.startswith("{") else x for x in self.lines["python"]]
        lg = [json.loads(x) if x.startswith("{") else x for x in self.lines["go"]]
        compare(lp, lg, "events", lines)
        # And the text of the first one: Python's own json.dumps spacing
        if self.lines["python"][:1] != self.lines["go"][:1]:
            lines.append(f"first event's text: Python {self.lines['python'][:1]}, Go {self.lines['go'][:1]}")
        for a, b in zip(self.lines["python"], self.lines["go"]):
            if a != b and json.loads(a) == json.loads(b) if a.startswith("{") and b.startswith("{") else False:
                lines.append(f"event text differs (same JSON): Python {a[:120]} / Go {b[:120]}")
                break
        self.check.note(f"{label}: {len(lp)} events on Python's stream, {len(lg)} on Go's")
        if lines:
            self.check.diff(label, lines, json.dumps(self.lines["python"])[:500], json.dumps(self.lines["go"])[:500])
        return lp


# ---------------------------------------------------------------- the session itself

def lookup(c: Check):
    """People, roles, tasks, instances and rewards by name, from Python's answers (ids are the same in both)."""
    a = c.call("lookup: people", "GET", "/users/admin", "Pia")[0].json or []
    c.ids["user"] = {u["nickname"]: u["id"] for u in a}
    c.ids["role"] = {r["name"]: r["id"] for r in (c.call("lookup: roles", "GET", "/roles/", "Pia")[0].json or [])}
    c.ids["task"] = {t["name"]: t["id"] for t in (c.call("lookup: tasks", "GET", "/tasks/?limit=1000", "Pia")[0].json or [])}
    c.ids["reward"] = {r["name"]: r["id"] for r in (c.call("lookup: rewards", "GET", "/rewards/?limit=1000", "Pia")[0].json or [])}
    inst = {}
    for who in ("Pia", "Paul", "Ben", "Lea", "Tom"):
        uid = c.ids["user"].get(who)
        if uid is None:
            continue
        for i in (c.call(f"lookup: {who}'s tasks", "GET", f"/tasks/daily/{uid}", "Pia")[0].json or []):
            inst[(i["task"]["name"] if i.get("task") else "?", who)] = i["id"]
    c.ids["instance"] = inst


def image_check(c: Check, label, ap: Answer, ag: Answer):
    """Two stored pictures: the same format and size (the bytes differ by design: libvips against Pillow)."""
    from PIL import Image
    if ap.status != 200 or ag.status != 200:
        return
    try:
        ip, ig = Image.open(io.BytesIO(ap.body)), Image.open(io.BytesIO(ag.body))
        if (ip.format, ip.size) != (ig.format, ig.size):
            c.diff(label, [f"picture: Python {ip.format} {ip.size}, Go {ig.format} {ig.size}"])
    except Exception as error:
        c.diff(label, [f"a picture can't be read: {error!r}"])


def upload(c: Check, label, instance_id, who, name, data, ctype, **kw):
    ap, ag = c.call(label, "POST", f"/tasks/{instance_id}/upload-photo", who, files={"file": (name, ctype, data)}, **kw)
    return ap, ag


def forget_photo(c: Check, instance_id):
    """After an upload one backend took and the other refused (BMP, TIFF, HEIC): both databases and folders are made alike
    again, so that what follows compares what it means to."""
    c.sql("UPDATE task_instances SET completion_photo_url = NULL WHERE id = ?", (instance_id,))
    for backend in (c.py, c.go):
        conn = sqlite3.connect(backend.db, timeout=30)
        used = {r[0].rsplit("/", 1)[-1] for r in conn.execute("SELECT completion_photo_url FROM task_instances WHERE completion_photo_url IS NOT NULL")}
        conn.close()
        folder = os.path.join(backend.data, "uploads")
        for name in os.listdir(folder):
            if name not in used:
                os.remove(os.path.join(folder, name))


def fetch_photo(c: Check, label, ap: Answer, ag: Answer, who="Pia"):
    if ap.status != 200 or ag.status != 200:
        return
    up, ug = ap.json.get("completion_photo_url"), ag.json.get("completion_photo_url")
    if not up or not ug:
        return
    fp, fg = c.call(label, "GET", lambda b: up if b is c.py else ug, who)
    image_check(c, label, fp, fg)


def part_login_and_people(c: Check, first: bool):
    call = c.call
    call("root", "GET", "/", None, expect=200)
    call("hub links", "GET", "/hub", None)
    call("hub links from outside", "GET", "/hub", None, headers={"Cf-Connecting-Ip": "203.0.113.7"})
    call("no login", "GET", "/users/me", None, expect=401)
    call("unknown token", "GET", "/users/me", "Nobody", expect=401)
    call("home token sent from outside", "GET", "/users/me", "Pia", headers={"Cf-Connecting-Ip": "203.0.113.7"}, expect=401)
    call("a person without access", "GET", "/users/me", "Ida", expect=403)
    call("outside: a person without access", "GET", "/users/me", "Ida", outside=True, expect=403)
    call("outside: someone the hub does not know", "GET", "/users/me", "Ghost", outside=True, expect=403)
    call("first login", "GET", "/users/me", "Pia", expect=200)
    for who in ("Paul", "Ben", "Lea", "Tom"):
        call(f"me: {who}", "GET", "/users/me", who, expect=200)
    call("me: from outside", "GET", "/users/me", "Pia", outside=True, expect=200)
    call("me: cookie", "GET", "/users/me", "Pia", cookie=True, expect=200)
    call("cookie, change without the header", "POST", "/notifications/read-all", "Pia", cookie=True, expect=403)
    call("cookie, change with the header", "POST", "/notifications/read-all", "Pia", cookie=True, csrf=True, expect=200)
    call("outside, change without the header", "POST", "/notifications/read-all", "Pia", outside=True, expect=403)
    call("outside, change with the header", "POST", "/notifications/read-all", "Pia", outside=True, csrf=True, expect=200)
    call("bearer, change without the header", "POST", "/notifications/read-all", "Pia", expect=200)
    # The hub stops answering: a login it has not seen is out, one it has keeps its access
    hub_control(c.hub, op="down", value=True)
    call("hub down: unknown login", "GET", "/users/me", "Zed", expect=503)
    call("hub down: a login the hub confirmed", "GET", "/users/me", "Pia", expect=200)
    hub_control(c.hub, op="down", value=False)
    lookup(c)
    uid, rid = c.ids["user"], c.ids["role"]
    call("users", "GET", "/users/", "Ben", expect=200)
    call("users, paged", "GET", "/users/?skip=1&limit=2", "Ben", expect=200)
    call("users, limit 0", "GET", "/users/?limit=0", "Ben")
    call("users, negative skip", "GET", "/users/?skip=-1", "Ben")
    call("users, limit not a number", "GET", "/users/?limit=abc", "Ben", expect=422)
    call("users/admin as a child", "GET", "/users/admin", "Ben", expect=403)
    call("users/admin", "GET", "/users/admin", "Pia", expect=200)
    call("users/admin, paged", "GET", "/users/admin?skip=1&limit=3", "Paul", expect=200)
    call("removed people", "GET", "/users/removed", "Pia", expect=200)
    call("removed people as a child", "GET", "/users/removed", "Lea", expect=403)
    call("users/me renew header", "GET", "/users/me", "Lea", expect=200)
    ben, lea = uid["Ben"], uid["Lea"]
    call("update self: e-mail and notifications", "PUT", f"/users/{ben}", "Ben",
         json_body={"email": "ben@example.org", "notifications_enabled": True}, expect=200)
    call("update self: bad e-mail", "PUT", f"/users/{ben}", "Ben", json_body={"email": "nope"}, expect=422)
    for label, email in [
        ("upper case", "BEN@EXAMPLE.COM"), ("plus tag", "ben+tag@example.org"), ("a display name", "Ben Q <ben@example.org>"),
        ("spaces around", "  ben@example.org  "), ("no dot in the domain", "ben@example"), ("localhost", "ben@localhost"),
        ("two at signs", "ben@@example.org"), ("empty local part", "@example.org"), ("empty", ""),
        ("local part of 65", "a" * 65 + "@example.org"), ("label of 64", "ben@" + "a" * 64 + ".org"), ("double dot", "ben@example..org"),
        ("a domain literal", "ben@[127.0.0.1]"), ("a Unicode domain", "ben@exämple.org"), ("a Unicode local part", "bén@example.org"),
        ("a quoted local part", '"ben q"@example.org'), ("a long address", "b" * 60 + "@" + "x" * 60 + ".example.org"),
        ("a trailing dot", "ben@example.org."), ("a newline", "ben@example.org\n"), ("a number", 5), ("a list", ["ben@example.org"]),
    ]:
        call(f"update self: e-mail, {label}", "PUT", f"/users/{ben}", "Ben", json_body={"email": email})
    for field in ["email"]:  # (Python writes a null nickname or role before it fails with 500: the others would break the session)
        call(f"update self: only {field} null", "PUT", f"/users/{ben}", "Ben", json_body={field: None})
    call("update self: empty body", "PUT", f"/users/{ben}", "Ben", json_body={}, expect=200)
    call("update another person's profile", "PUT", f"/users/{lea}", "Ben", json_body={"notifications_enabled": False}, expect=403)
    call("update own role", "PUT", f"/users/{ben}", "Ben", json_body={"role_id": rid["Teenager"]}, expect=403)
    call("update: a name from the hub", "PUT", f"/users/{ben}", "Pia", json_body={"nickname": "Benny"}, expect=400)
    call("update: the same name", "PUT", f"/users/{ben}", "Pia", json_body={"nickname": "Ben"}, expect=200)
    call("update: a parent's role", "PUT", f"/users/{uid['Paul']}", "Pia", json_body={"role_id": rid["Child"]}, expect=400)
    call("update: a child to Admin", "PUT", f"/users/{ben}", "Pia", json_body={"role_id": rid["Admin"]}, expect=400)
    call("update: a role that is not there", "PUT", f"/users/{ben}", "Pia", json_body={"role_id": 999}, expect=404)
    call("update: a person that is not there", "PUT", "/users/999", "Pia", json_body={"notifications_enabled": True}, expect=404)
    call("update: a child's role", "PUT", f"/users/{lea}", "Pia", json_body={"role_id": rid["Teenager"]}, expect=200)
    call("update: wrong type", "PUT", f"/users/{lea}", "Pia", json_body={"role_id": "x"}, expect=422)
    call("update: id not a number", "PUT", "/users/abc", "Pia", json_body={}, expect=422)
    call("update: back to Child", "PUT", f"/users/{lea}", "Pia", json_body={"role_id": rid["Child"]}, expect=200)
    call("update: e-mail cleared", "PUT", f"/users/{ben}", "Pia", json_body={"email": None}, expect=200)
    call("update: e-mail set by a parent", "PUT", f"/users/{ben}", "Pia", json_body={"email": "Ben@Example.org"}, expect=200)
    call("language: a person", "PUT", f"/users/{ben}", "Ben", json_body={"preferred_language": "en"})
    call("me after the updates", "GET", "/users/me", "Ben", expect=200)


def part_roles(c: Check):
    call, rid, uid = c.call, c.ids["role"], c.ids["user"]
    call("roles", "GET", "/roles/", "Ben", expect=200)
    call("roles, paged", "GET", "/roles/?skip=1&limit=2", "Ben", expect=200)
    call("roles without a login", "GET", "/roles/", None, expect=401)
    call("role: create", "POST", "/roles/", "Pia", json_body={"name": "Helper", "multiplier_value": 1.1}, expect=200)
    call("role: create, same name", "POST", "/roles/", "Pia", json_body={"name": "Helper", "multiplier_value": 1.1}, expect=400)
    call("role: create, multiplier too low", "POST", "/roles/", "Pia", json_body={"name": "Tiny", "multiplier_value": 0.05}, expect=400)
    call("role: create, negative multiplier", "POST", "/roles/", "Pia", json_body={"name": "Neg", "multiplier_value": -1}, expect=400)
    call("role: create, as a child", "POST", "/roles/", "Ben", json_body={"name": "Boss", "multiplier_value": 2}, expect=403)
    call("role: create, no name", "POST", "/roles/", "Pia", json_body={"multiplier_value": 2}, expect=422)
    call("role: create, an integer multiplier", "POST", "/roles/", "Pia", json_body={"name": "Whole", "multiplier_value": 2}, expect=200)
    call("role: create, a long name", "POST", "/roles/", "Pia", json_body={"name": "x" * 300, "multiplier_value": 1.25}, expect=200)
    roles = {r["name"]: r["id"] for r in call("lookup: roles", "GET", "/roles/", "Pia")[0].json}
    c.ids["role"] = roles
    call("role: update", "PUT", f"/roles/{roles['Helper']}", "Pia", json_body={"multiplier_value": 1.3}, expect=200)
    call("role: update, too low", "PUT", f"/roles/{roles['Helper']}", "Pia", json_body={"multiplier_value": 0.0}, expect=400)
    call("role: update, not there", "PUT", "/roles/999", "Pia", json_body={"multiplier_value": 1.3}, expect=404)
    call("role: update, as a child", "PUT", f"/roles/{roles['Helper']}", "Lea", json_body={"multiplier_value": 1.3}, expect=403)
    call("role: users", "GET", f"/roles/{rid['Child']}/users", "Ben", expect=200)
    call("role: users, no one", "GET", f"/roles/{roles['Helper']}/users", "Ben", expect=200)
    call("role: users, not there", "GET", "/roles/999/users", "Ben", expect=200)
    call("role: delete with people, no target", "DELETE", f"/roles/{rid['Child']}", "Pia", expect=400)
    call("role: delete with people, target not there", "DELETE", f"/roles/{rid['Child']}?reassign_to_role_id=999", "Pia", expect=400)
    call("role: delete, not there", "DELETE", "/roles/999", "Pia", expect=404)
    call("role: delete, as a child", "DELETE", f"/roles/{roles['Helper']}", "Ben", expect=403)
    call("role: delete, no people", "DELETE", f"/roles/{roles['Whole']}", "Pia", expect=200)
    call("role: delete, reassign_to not a number", "DELETE", f"/roles/{roles['Helper']}?reassign_to_role_id=x", "Pia", expect=422)


def part_tasks(c: Check):
    call, rid, uid = c.call, c.ids["role"], c.ids["user"]
    weekday = time.strftime("%A", time.gmtime())
    base = {"description": "Do it", "schedule_type": "daily", "default_due_time": "18:00"}
    made = {}
    for label, body in [
        ("daily for everyone", {"name": "Dishes", "base_points": 10, **base}),
        ("daily for a role", {"name": "Homework", "base_points": 20, **base, "assigned_role_id": rid["Child"], "default_due_time": "17:30"}),
        ("with a photo", {"name": "Room photo", "base_points": 30, **base, "assigned_role_id": rid["Child"], "requires_photo_verification": True}),
        ("weekly, today", {"name": "Water plants", "base_points": 15, "description": "Plants", "schedule_type": "weekly", "default_due_time": weekday}),
        ("weekly, another day", {"name": "Garden", "base_points": 25, "description": "Garden", "schedule_type": "weekly",
                                  "default_due_time": "Sunday" if weekday != "Sunday" else "Monday"}),
        ("recurring", {"name": "Library", "base_points": 40, "description": "Return books", "schedule_type": "recurring",
                       "default_due_time": "any", "recurrence_min_days": 2, "recurrence_max_days": 5}),
        ("for the temp role", {"name": "Temp job", "base_points": 5, **base, "assigned_role_id": rid["Helper"]}),
        ("a long text", {"name": "N" * 100, "base_points": 1000, "description": "D" * 500, **base}),
        ("midnight", {"name": "Midnight", "base_points": 7, **base, "default_due_time": "00:00"}),
    ]:
        ap, _ = call(f"task: create {label}", "POST", "/tasks/", "Pia", json_body=body, expect=200)
        made[body["name"]] = (ap.json or {}).get("id")
    c.ids["task"] = made
    bad = {"name": "Bad", "base_points": 5, **base}
    for label, change in [
        ("empty name", {"name": ""}), ("points zero", {"base_points": 0}), ("points too many", {"base_points": 1001}),
        ("time not a time", {"default_due_time": "25:00"}), ("time text", {"default_due_time": "soon"}),
        ("unknown schedule", {"schedule_type": "monthly"}), ("weekly without a day", {"schedule_type": "weekly"}),
        ("recurring without days", {"schedule_type": "recurring", "default_due_time": "x"}),
        ("recurring min above max", {"schedule_type": "recurring", "default_due_time": "x", "recurrence_min_days": 5, "recurrence_max_days": 2}),
        ("description empty", {"description": ""}), ("name too long", {"name": "N" * 101}),
        ("points as a string", {"base_points": "5"}), ("points a float", {"base_points": 5.5}),
    ]:
        if label == "points as a string":
            continue  # a known difference (strict JSON types), tried at the end of the check
        call(f"task: refused, {label}", "POST", "/tasks/", "Pia", json_body={**bad, **change}, expect=422)
    call("task: missing field", "POST", "/tasks/", "Pia", json_body={"name": "x"}, expect=422)
    call("task: not JSON", "POST", "/tasks/", "Pia", body_json_text="{nope", expect=422)
    call("task: a list as the body", "POST", "/tasks/", "Pia", json_body=[1], expect=422)
    call("task: as a child", "POST", "/tasks/", "Ben", json_body=bad, expect=403)
    call("task: no login", "POST", "/tasks/", None, json_body=bad, expect=401)
    call("task: for a role that is not there", "POST", "/tasks/", "Pia", json_body={**bad, "assigned_role_id": 999})
    call("tasks", "GET", "/tasks/", "Ben", expect=200)
    call("tasks, paged", "GET", "/tasks/?skip=2&limit=3", "Ben", expect=200)
    call("task: update", "PUT", f"/tasks/{made['Dishes']}", "Pia", json_body={"base_points": 12, "description": "Wash up"}, expect=200)
    call("task: update, name only", "PUT", f"/tasks/{made['Garden']}", "Pia", json_body={"name": "Garden work"}, expect=200)
    made["Garden work"] = made.pop("Garden")
    call("task: update, to weekly", "PUT", f"/tasks/{made['Library']}", "Pia", json_body={"schedule_type": "weekly", "default_due_time": "Monday"}, expect=200)
    call("task: update, back to recurring", "PUT", f"/tasks/{made['Library']}", "Pia", json_body={"schedule_type": "recurring", "recurrence_min_days": 2, "recurrence_max_days": 5}, expect=200)
    call("task: update, bad time", "PUT", f"/tasks/{made['Dishes']}", "Pia", json_body={"schedule_type": "daily", "default_due_time": "99:99"}, expect=422)
    call("task: update, daily without a time", "PUT", f"/tasks/{made['Dishes']}", "Pia", json_body={"schedule_type": "daily"}, expect=422)
    # A null where Python crashed with 500 (maybe after writing some of it): on a task made for it, which is deleted again
    ap, _ = call("task: create the one for null probes", "POST", "/tasks/", "Pia", json_body={
        "name": "Null probe", "description": "x", "base_points": 5, "schedule_type": "daily", "default_due_time": "18:00"}, expect=200)
    probe = (ap.json or {}).get("id")
    for field in ["name", "description", "base_points", "schedule_type", "default_due_time", "assigned_role_id",
                  "recurrence_min_days", "recurrence_max_days", "requires_photo_verification"]:
        call(f"task: update, only {field} null", "PUT", f"/tasks/{probe}", "Pia", json_body={field: None})
    call("task: update, every field null", "PUT", f"/tasks/{probe}", "Pia", json_body={
        "name": None, "description": None, "base_points": None, "schedule_type": None, "default_due_time": None,
        "assigned_role_id": None, "recurrence_min_days": None, "recurrence_max_days": None, "requires_photo_verification": None})
    call("task: update, the name null", "PUT", f"/tasks/{probe}", "Pia", json_body={"name": None, "base_points": 12})
    call("task: delete the one for null probes", "DELETE", f"/tasks/{probe}", "Pia")
    call("task: update, not there", "PUT", "/tasks/999", "Pia", json_body={"base_points": 3}, expect=404)
    call("task: update, as a child", "PUT", f"/tasks/{made['Dishes']}", "Ben", json_body={"base_points": 3}, expect=403)
    call("task: update, null for a role", "PUT", f"/tasks/{made['Homework']}", "Pia", json_body={"assigned_role_id": None}, expect=200)
    call("task: update, a role again", "PUT", f"/tasks/{made['Homework']}", "Pia", json_body={"assigned_role_id": rid["Child"]}, expect=200)
    call("task: delete", "DELETE", f"/tasks/{made['Midnight']}", "Pia", expect=200)
    call("task: delete, not there", "DELETE", f"/tasks/{made['Midnight']}", "Pia", expect=404)
    call("task: delete, as a child", "DELETE", f"/tasks/{made['Dishes']}", "Ben", expect=403)
    made.pop("Midnight")
    call("export", "GET", "/tasks/export", "Pia", expect=200)
    call("export, as a child", "GET", "/tasks/export", "Ben", expect=403)
    item = {"description": "Imported", "base_points": 9, "schedule_type": "daily", "default_due_time": "08:00"}
    imp = lambda label, body, who="Pia", **kw: call(label, "POST", "/tasks/import", who, json_body=body, **kw)
    imp("import: new tasks", {"tasks": [
        {"name": "Imported 1", **item},
        {"name": "Imported 2", **item, "assigned_role": "Child"},
        {"name": "Imported 3", **item, "assigned_role": "kind"},
        {"name": "Imported 4", **item, "assigned_role": "Elternteil", "schedule_type": "wöchentlich", "default_due_time": "Friday"},
        {"name": "Imported 5", **item, "schedule_type": "weekly", "default_due_time": "07:30"},
        {"name": "Imported 6", **item, "schedule_type": "recurring", "default_due_time": "x", "recurrence_min_days": 1, "recurrence_max_days": 3, "requires_photo_verification": True},
        {"name": "dishes", **item},
        {"name": "Imported 7", **item, "assigned_role": "Alien"},
        {"name": "Imported 1", **item},
    ]}, expect=200)
    imp("import: duplicates skipped", {"skip_duplicates": True, "tasks": [{"name": "IMPORTED 1", **item}, {"name": "Imported 8", **item}]}, expect=200)
    imp("import: nothing", {"tasks": []}, expect=200)
    imp("import: a bad item", {"tasks": [{"name": "", **item}]}, expect=422)
    imp("import: bad time", {"tasks": [{"name": "Imported 9", **item, "default_due_time": "8"}]}, expect=422)
    imp("import: as a child", {"tasks": []}, "Ben", expect=403)
    imp("import: no tasks field", {}, expect=422)
    call("export after the import", "GET", "/tasks/export", "Pia", expect=200)
    call("tasks after the import", "GET", "/tasks/?limit=200", "Pia", expect=200)
    lookup(c)
    c.ids["task"] = {**c.ids["task"]}


def part_completion(c: Check):
    call, uid, inst = c.call, c.ids["user"], c.ids["instance"]
    ben, lea, tom, pia, paul = uid["Ben"], uid["Lea"], uid["Tom"], uid["Pia"], uid["Paul"]
    call("daily: own", "GET", f"/tasks/daily/{ben}", "Ben", expect=200)
    call("daily: another person's, as a child", "GET", f"/tasks/daily/{lea}", "Ben", expect=403)
    call("daily: another person's, as a parent", "GET", f"/tasks/daily/{lea}", "Pia", expect=200)
    call("daily: no one", "GET", "/tasks/daily/999", "Pia", expect=200)
    call("pending", "GET", "/tasks/pending", "Ben", expect=200)
    call("pending without a login", "GET", "/tasks/pending", None, expect=401)
    d = lambda task, who: inst[(task, who)]
    call("complete: not there", "POST", "/tasks/999/complete", "Ben", expect=404)
    call("complete: someone else's", "POST", f"/tasks/{d('Dishes', 'Ben')}/complete", "Lea", expect=403)
    call("complete: no login", "POST", f"/tasks/{d('Dishes', 'Ben')}/complete", None, expect=401)
    ev = Events(c)
    ap, _ = call("complete: own", "POST", f"/tasks/{d('Dishes', 'Ben')}/complete", "Ben", expect=200)
    call("complete: again", "POST", f"/tasks/{d('Dishes', 'Ben')}/complete", "Ben", expect=200)
    call("complete: by a parent for the child", "POST", f"/tasks/{d('Dishes', 'Lea')}/complete", "Pia", expect=200)
    call("complete: by a parent for another person", "POST", f"/tasks/{d('Homework', 'Tom')}/complete?actual_user_id={lea}", "Paul", expect=200)
    call("complete: actual user not there", "POST", f"/tasks/{d('Dishes', 'Tom')}/complete?actual_user_id=999", "Paul")
    call("complete: actual user not a number", "POST", f"/tasks/{d('Dishes', 'Tom')}/complete?actual_user_id=x", "Paul", expect=422)
    call("complete: a child's actual_user_id is ignored", "POST", f"/tasks/{d('Homework', 'Ben')}/complete?actual_user_id={lea}", "Ben", expect=200)
    call("complete: a parent's own", "POST", f"/tasks/{d('Dishes', 'Pia')}/complete", "Pia", expect=200)
    call("complete: weekly, today", "POST", f"/tasks/{d('Water plants', 'Paul')}/complete", "Paul", expect=200)
    ev.finish("events during the completions")
    c.collect_pushes("completions")
    # Photos
    room = lambda who: inst[("Room photo", who)]
    call("photo task: complete without a photo", "POST", f"/tasks/{room('Ben')}/complete", "Ben", expect=400)
    pics = c.state + "/photos"
    rd = lambda n: open(f"{pics}/{n}", "rb").read()
    upload(c, "upload: not an image", room("Ben"), "Ben", "a.txt", b"hello", "text/plain", expect=400)
    upload(c, "upload: garbage as an image", room("Ben"), "Ben", "a.jpg", rd("garbage.jpg"), "image/jpeg", expect=400)
    upload(c, "upload: empty file", room("Ben"), "Ben", "a.jpg", b"", "image/jpeg")
    upload(c, "upload: someone else's task", room("Ben"), "Lea", "a.jpg", rd("small.jpg"), "image/jpeg", expect=403)
    upload(c, "upload: no login", room("Ben"), None, "a.jpg", rd("small.jpg"), "image/jpeg", expect=401)
    upload(c, "upload: not there", 999, "Ben", "a.jpg", rd("small.jpg"), "image/jpeg", expect=404)
    c.call("upload: no file", "POST", f"/tasks/{room('Ben')}/upload-photo", "Ben", files={}, fields={"x": "1"}, expect=422)
    c.call("upload: not a form", "POST", f"/tasks/{room('Ben')}/upload-photo", "Ben", json_body={"file": "x"}, expect=422)
    c.call("upload: a form field named file", "POST", f"/tasks/{room('Ben')}/upload-photo", "Ben", fields={"file": "x"}, files={}, expect=422)
    upload(c, "upload: too big", room("Ben"), "Ben", "big.jpg", rd("too-big.jpg"), "image/jpeg", expect=413)
    ap, ag = upload(c, "upload: JPEG", room("Ben"), "Ben", "a.jpg", rd("small.jpg"), "image/jpeg", expect=200)
    fetch_photo(c, "serve: the JPEG's picture", ap, ag, "Ben")
    ap, ag = upload(c, "upload: PNG, large", room("Ben"), "Ben", "b.png", rd("big.png"), "image/png", expect=200)
    fetch_photo(c, "serve: the PNG's picture (shrunk)", ap, ag, "Pia")
    ap, ag = upload(c, "upload: rotated JPEG", room("Ben"), "Ben", "r.jpg", rd("rotated.jpg"), "image/jpeg", expect=200)
    fetch_photo(c, "serve: the rotated picture", ap, ag, "Pia")
    ap, ag = upload(c, "upload: GIF", room("Ben"), "Pia", "g.gif", rd("small.gif"), "image/gif", expect=200)
    fetch_photo(c, "serve: the GIF's picture", ap, ag)
    ap, ag = upload(c, "upload: WebP", room("Ben"), "Ben", "w.webp", rd("small.webp"), "image/webp", expect=200)
    fetch_photo(c, "serve: the WebP's picture", ap, ag)
    upload(c, "upload: wrong content type, right bytes", room("Ben"), "Ben", "a.jpg", rd("small.jpg"), "application/octet-stream", expect=400)
    upload(c, "upload: picture bytes named .txt with image type", room("Ben"), "Ben", "a.txt", rd("small.png"), "image/png", expect=200)
    upload(c, "upload: BMP", room("Tom"), "Tom", "a.bmp", rd("small.bmp"), "image/bmp", known="BMP is refused by Go (spec: Photo formats)")
    forget_photo(c, room("Tom"))
    upload(c, "upload: TIFF", room("Tom"), "Tom", "a.tiff", rd("small.tiff"), "image/tiff", known="TIFF is refused by Go (spec: Photo formats)")
    forget_photo(c, room("Tom"))
    heic = os.path.join(c.state, "photos", "small.heic")
    if os.path.exists(heic):
        ap, ag = upload(c, "upload: HEIC", room("Tom"), "Tom", "a.heic", open(heic, "rb").read(), "image/heic",
                        known="HEIC is accepted by Go (spec: Photo formats)")
        fetch_photo(c, "serve: the HEIC's picture", ap, ag)
        forget_photo(c, room("Tom"))
    c.pictures("the uploads")
    call("serve: not there", "GET", "/uploads/0123456789abcdef0123456789abcdef.webp", "Pia", expect=404)
    call("serve: no login", "GET", "/uploads/0123456789abcdef0123456789abcdef.webp", None, expect=401)
    call("serve: a path out of the folder", "GET", "/uploads/..%2Fbackups%2Fx", "Pia")
    call("serve: a path out of the folder, dots", "GET", "/uploads/%2e%2e%2f%2e%2e%2fetc%2fpasswd", "Pia")
    call("serve: the folder", "GET", "/uploads/", "Pia")
    call("serve: two dots", "GET", "/uploads/..", "Pia", expect=400)
    call("serve: one dot", "GET", "/uploads/.", "Pia")
    call("serve: a hidden name", "GET", "/uploads/.hidden", "Pia", expect=404)
    call("serve: a long name", "GET", "/uploads/" + "x" * 300, "Pia", expect=404)
    call("serve: a NUL in the name", "GET", "/uploads/a%00b", "Pia")
    call("serve: a Unicode name", "GET", "/uploads/%C3%A4.webp", "Pia", expect=404)
    call("serve: a sub-path", "GET", "/uploads/a/b.webp", "Pia")
    # Review
    call("complete: with a photo goes to review", "POST", f"/tasks/{room('Ben')}/complete", "Ben", expect=200)
    ev = Events(c)
    call("review queue", "GET", "/tasks/review-queue", "Pia", expect=200)
    call("review queue, as a child", "GET", "/tasks/review-queue", "Ben", expect=403)
    call("review: not there", "POST", "/tasks/999/review", "Pia", json_body={"is_approved": True}, expect=404)
    call("review: as a child", "POST", f"/tasks/{room('Ben')}/review", "Ben", json_body={"is_approved": True}, expect=403)
    call("review: bad body", "POST", f"/tasks/{room('Ben')}/review", "Pia", json_body={"approved": True}, expect=422)
    call("review: rejected", "POST", f"/tasks/{room('Ben')}/review", "Pia", json_body={"is_approved": False, "reject_reason": "Blurry"}, expect=200)
    call("review: not in review any more", "POST", f"/tasks/{room('Ben')}/review", "Pia", json_body={"is_approved": True}, expect=400)
    call("review: complete without a photo again", "POST", f"/tasks/{room('Ben')}/complete", "Ben", expect=400)
    ap, ag = upload(c, "upload: again after the rejection", room("Ben"), "Ben", "c.jpg", rd("small.jpg"), "image/jpeg", expect=200)
    call("complete: second time to review", "POST", f"/tasks/{room('Ben')}/complete", "Ben", expect=200)
    call("review: approved", "POST", f"/tasks/{room('Ben')}/review", "Pia", json_body={"is_approved": True}, expect=200)
    call("review: rejected without a reason", "POST", f"/tasks/{room('Lea')}/review", "Pia", json_body={"is_approved": False})
    ev.finish("events during the review")
    c.collect_pushes("reviews")


def part_rewards(c: Check):
    call, uid = c.call, c.ids["user"]
    ben, lea, tom = uid["Ben"], uid["Lea"], uid["Tom"]
    made = {}
    for body in [{"name": "Ice cream", "cost_points": 25, "tier_level": 1, "description": "A scoop"},
                 {"name": "Movie night", "cost_points": 60, "tier_level": 2},
                 {"name": "Big trip", "cost_points": 10000, "tier_level": 10, "description": None},
                 {"name": "Cheap", "cost_points": 1}]:
        ap, _ = call(f"reward: create {body['name']}", "POST", "/rewards/", "Pia", json_body=body, expect=200)
        made[body["name"]] = (ap.json or {}).get("id")
    c.ids["reward"] = made
    for label, body in [("no name", {"name": "", "cost_points": 5}), ("no cost", {"name": "x", "cost_points": 0}),
                        ("cost too high", {"name": "x", "cost_points": 10001}), ("tier too high", {"name": "x", "cost_points": 5, "tier_level": 11}),
                        ("tier negative", {"name": "x", "cost_points": 5, "tier_level": -1}), ("description too long", {"name": "x", "cost_points": 5, "description": "d" * 501})]:
        call(f"reward: refused, {label}", "POST", "/rewards/", "Pia", json_body=body, expect=422)
    call("reward: as a child", "POST", "/rewards/", "Ben", json_body={"name": "x", "cost_points": 5}, expect=403)
    call("rewards", "GET", "/rewards/", "Ben", expect=200)
    call("rewards, fresh", "GET", "/rewards/", "Ben", headers={"Cache-Control": "no-cache"}, expect=200)
    call("rewards, paged", "GET", "/rewards/?skip=1&limit=2", "Ben", expect=200)
    call("rewards, no login", "GET", "/rewards/", None, expect=401)
    call("reward: update", "PUT", f"/rewards/{made['Ice cream']}", "Pia", json_body={"cost_points": 20, "description": "Two scoops"}, expect=200)
    ap, _ = call("reward: create the one for null probes", "POST", "/rewards/", "Pia", json_body={"name": "Null probe", "cost_points": 5}, expect=200)
    rprobe = (ap.json or {}).get("id")
    for field in ["name", "cost_points", "description", "tier_level"]:
        call(f"reward: update, only {field} null", "PUT", f"/rewards/{rprobe}", "Pia", json_body={field: None})
    call("reward: update, every field null", "PUT", f"/rewards/{rprobe}", "Pia", json_body={
        "name": None, "cost_points": None, "description": None, "tier_level": None})
    call("reward: delete the one for null probes", "DELETE", f"/rewards/{rprobe}", "Pia")
    call("reward: update, empty", "PUT", f"/rewards/{made['Ice cream']}", "Pia", json_body={})
    call("reward: update, not there", "PUT", "/rewards/999", "Pia", json_body={"cost_points": 20}, expect=404)
    call("reward: update, bad", "PUT", f"/rewards/{made['Ice cream']}", "Pia", json_body={"cost_points": 0}, expect=422)
    call("reward: update, as a child", "PUT", f"/rewards/{made['Ice cream']}", "Ben", json_body={"cost_points": 20}, expect=403)
    call("goal: own", "POST", f"/users/{ben}/goal?reward_id={made['Movie night']}", "Ben", expect=200)
    call("goal: another person's", "POST", f"/users/{lea}/goal?reward_id={made['Movie night']}", "Ben", expect=403)
    call("goal: by a parent", "POST", f"/users/{lea}/goal?reward_id={made['Ice cream']}", "Pia", expect=200)
    call("goal: reward not there", "POST", f"/users/{ben}/goal?reward_id=999", "Ben", expect=404)
    call("goal: person not there", "POST", "/users/999/goal?reward_id=1", "Pia", expect=404)
    call("goal: no reward given", "POST", f"/users/{ben}/goal", "Ben", expect=422)
    call("redeem: not there", "POST", "/rewards/999/redeem", "Ben")
    call("redeem: too expensive", "POST", f"/rewards/{made['Big trip']}/redeem", "Ben")
    call("redeem: no login", "POST", f"/rewards/{made['Cheap']}/redeem", None, expect=401)
    call("redeem: Ben, the cheap one", "POST", f"/rewards/{made['Cheap']}/redeem", "Ben", expect=200)
    call("redeem: Lea, her goal", "POST", f"/rewards/{made['Ice cream']}/redeem", "Lea")
    call("me after the goal", "GET", "/users/me", "Lea", expect=200)
    ev = Events(c)
    call("redeem: Tom, nothing earned", "POST", f"/rewards/{made['Cheap']}/redeem", "Tom")
    sp = lambda label, contributions, reward=None, who="Pia", **kw: call(
        label, "POST", f"/rewards/{reward or made['Ice cream']}/redeem-split", who, json_body={"contributions": contributions}, **kw)
    sp("split: not enough together", [{"user_id": ben, "points": 1}])
    sp("split: a person without the points", [{"user_id": tom, "points": 20}, {"user_id": ben, "points": 5}])
    sp("split: a person that is not there", [{"user_id": 999, "points": 20}])
    sp("split: nothing", [], expect=422)
    sp("split: negative points", [{"user_id": ben, "points": -5}], expect=422)
    sp("split: zero points", [{"user_id": ben, "points": 0}, {"user_id": lea, "points": 0}])
    sp("split: reward not there", [{"user_id": ben, "points": 5}], reward=999)
    sp("split: as a child", [{"user_id": ben, "points": 5}], who="Ben", expect=403)
    sp("split: too much", [{"user_id": ben, "points": 6}, {"user_id": lea, "points": 20}])
    sp("split: works", [{"user_id": ben, "points": 5}, {"user_id": lea, "points": 5}, {"user_id": uid["Pia"], "points": 10}])
    sp("split: the same person twice", [{"user_id": ben, "points": 5}, {"user_id": ben, "points": 5}, {"user_id": lea, "points": 10}])
    ev.finish("events during the redemptions")
    call("reward: delete", "DELETE", f"/rewards/{made['Cheap']}", "Pia", expect=204)
    call("reward: delete, not there", "DELETE", f"/rewards/{made['Cheap']}", "Pia", expect=404)
    call("reward: delete, as a child", "DELETE", f"/rewards/{made['Big trip']}", "Ben", expect=403)
    call("reward: delete a goal", "DELETE", f"/rewards/{made['Movie night']}", "Pia", expect=204)
    call("me after the goal's reward went", "GET", "/users/me", "Ben", expect=200)
    call("users after", "GET", "/users/admin", "Pia", expect=200)
    ev = Events(c)
    call("penalize", "POST", f"/users/{lea}/penalize", "Pia", json_body={"points": 5, "reason": "Late"}, expect=200)
    call("penalize: below zero", "POST", f"/users/{tom}/penalize", "Pia", json_body={"points": 50, "reason": "Much"}, expect=200)
    call("penalize: points zero", "POST", f"/users/{lea}/penalize", "Pia", json_body={"points": 0, "reason": "x"}, expect=422)
    call("penalize: no reason", "POST", f"/users/{lea}/penalize", "Pia", json_body={"points": 5, "reason": ""}, expect=422)
    call("penalize: long reason", "POST", f"/users/{lea}/penalize", "Pia", json_body={"points": 1, "reason": "r" * 501}, expect=422)
    call("penalize: not there", "POST", "/users/999/penalize", "Pia", json_body={"points": 5, "reason": "x"})
    call("penalize: as a child", "POST", f"/users/{lea}/penalize", "Ben", json_body={"points": 5, "reason": "x"}, expect=403)
    call("penalize: a long reason, unicode", "POST", f"/users/{lea}/penalize", "Pia", json_body={"points": 1, "reason": "Zu spät – schön 🙂 " + "ä" * 40}, expect=200)
    ev.finish("events during the penalties")


def part_history_and_analytics(c: Check):
    call, uid = c.call, c.ids["user"]
    ben, lea, tom = uid["Ben"], uid["Lea"], uid["Tom"]
    # Invented history: some of what was done moves to earlier days (the same change in both databases)
    c.sql("UPDATE task_instances SET completed_at = datetime(completed_at, '-2 days'), due_time = datetime(due_time, '-2 days') "
          "WHERE id IN (SELECT id FROM task_instances WHERE status = 'COMPLETED' AND user_id = ? ORDER BY id LIMIT 1)", (lea,))
    c.sql("UPDATE transactions SET timestamp = datetime(timestamp, '-2 days') WHERE user_id = ? AND type = 'EARN'", (lea,))
    c.sql("UPDATE task_instances SET completed_at = datetime(completed_at, '-1 days'), due_time = datetime(due_time, '-1 days') "
          "WHERE id IN (SELECT id FROM task_instances WHERE status = 'COMPLETED' AND user_id = ? ORDER BY id DESC LIMIT 1)", (ben,))
    c.sql("UPDATE transactions SET timestamp = datetime(timestamp, '-9 days') WHERE type = 'PENALTY' AND user_id = ?", (tom,))
    c.sql("UPDATE users SET last_task_date = date('now', '-1 day') WHERE id = ?", (ben,))
    tx = lambda label, who, path, **kw: call(label, "GET", path, who, **kw)
    tx("transactions: own", "Ben", f"/users/{ben}/transactions", expect=200)
    tx("transactions: another person's", "Ben", f"/users/{lea}/transactions", expect=403)
    tx("transactions: another person's, as a parent", "Pia", f"/users/{lea}/transactions", expect=200)
    tx("transactions: paged", "Pia", f"/users/{lea}/transactions?skip=1&limit=2", expect=200)
    for kind in ("EARN", "REDEEM", "PENALTY"):
        tx(f"transactions: type {kind}", "Pia", f"/users/{lea}/transactions?txn_type={kind}", expect=200)
    tx("transactions: bad type", "Pia", f"/users/{lea}/transactions?txn_type=GIFT", expect=422)
    tx("transactions: search", "Pia", f"/users/{lea}/transactions?search=ish", expect=200)
    tx("transactions: search, upper case", "Pia", f"/users/{lea}/transactions?search=LATE", expect=200)
    tx("transactions: search, percent", "Pia", f"/users/{lea}/transactions?search=%25", expect=200)
    tx("transactions: search, underscore", "Pia", f"/users/{lea}/transactions?search=_", expect=200)
    tx("transactions: search too long", "Pia", f"/users/{lea}/transactions?search={'x' * 201}", expect=422)
    d0 = time.strftime("%Y-%m-%d", time.gmtime(time.time() - 86400))
    d1 = time.strftime("%Y-%m-%dT%H:%M:%S", time.gmtime(time.time() + 3600))
    tx("transactions: from a date", "Pia", f"/users/{lea}/transactions?start_date={d0}", expect=200)
    tx("transactions: from a time", "Pia", f"/users/{lea}/transactions?start_date={d0}T12:00:00&end_date={d1}", expect=200)
    tx("transactions: with a zone", "Pia", f"/users/{lea}/transactions?start_date={d0}T12:00:00%2B02:00", expect=200)
    tx("transactions: with Z", "Pia", f"/users/{lea}/transactions?end_date={d1}Z", expect=200)
    tx("transactions: bad date", "Pia", f"/users/{lea}/transactions?start_date=yesterday", expect=422)
    tx("transactions: all", "Pia", "/transactions", expect=200)
    tx("transactions: all, as a child", "Ben", "/transactions", expect=403)
    tx("transactions: all, one person", "Pia", f"/transactions?user_id={ben}", expect=200)
    tx("transactions: all, type and search", "Pia", "/transactions?txn_type=EARN&search=h&limit=3", expect=200)
    tx("transactions: all, paged", "Pia", "/transactions?skip=2&limit=2", expect=200)
    tx("transactions: all, limit not a number", "Pia", "/transactions?limit=-", expect=422)
    tx("transactions: all, negative limit", "Pia", "/transactions?limit=-1")
    tx("transactions: all, huge limit", "Pia", "/transactions?limit=100000")
    tx("transactions: all, no login", None, "/transactions", expect=401)
    # Analytics
    for label, path, who in [
        ("weekly", "/analytics/weekly", "Ben"), ("distribution", "/analytics/distribution", "Ben"),
        ("heatmap", "/analytics/heatmap", "Ben"), ("heatmap 7 days", "/analytics/heatmap?days=7", "Pia"),
        ("heatmap 90 days", "/analytics/heatmap?days=90", "Pia"), ("heatmap 6 days", "/analytics/heatmap?days=6", "Pia"),
        ("heatmap 91 days", "/analytics/heatmap?days=91", "Pia"), ("heatmap days not a number", "/analytics/heatmap?days=x", "Pia"),
        ("summary", "/analytics/summary", "Ben"),
        ("heatmap details", f"/analytics/heatmap/details?user_id={lea}&date={time.strftime('%Y-%m-%d', time.gmtime(time.time() - 2 * 86400))}", "Pia"),
        ("heatmap details, today", f"/analytics/heatmap/details?user_id={ben}&date={time.strftime('%Y-%m-%d', time.gmtime())}", "Ben"),
        ("heatmap details, another person's, as a child", f"/analytics/heatmap/details?user_id={lea}&date=2026-01-01", "Ben"),
        ("heatmap details, bad date", f"/analytics/heatmap/details?user_id={lea}&date=01.01.2026", "Pia"),
        ("heatmap details, no date", f"/analytics/heatmap/details?user_id={lea}", "Pia"),
        ("heatmap details, person not there", "/analytics/heatmap/details?user_id=999&date=2026-01-01", "Pia"),
        ("weekly without a login", "/analytics/weekly", None), ("summary without a login", "/analytics/summary", None),
        ("distribution without a login", "/analytics/distribution", None), ("heatmap without a login", "/analytics/heatmap", None),
    ]:
        call(f"analytics: {label}", "GET", path, who)


def part_notifications_and_push(c: Check):
    call, uid = c.call, c.ids["user"]
    ben, lea, pia, paul, tom = uid["Ben"], uid["Lea"], uid["Pia"], uid["Paul"], uid["Tom"]
    ap, _ = call("notifications: own", "GET", f"/notifications/{ben}", "Ben", expect=200)
    call("notifications: paged", "GET", f"/notifications/{ben}?skip=1&limit=2", "Ben", expect=200)
    call("notifications: limit 0", "GET", f"/notifications/{ben}?limit=0", "Ben")
    call("notifications: unread only", "GET", f"/notifications/{ben}?unread_only=true", "Ben", expect=200)
    call("notifications: another person's", "GET", f"/notifications/{lea}", "Ben", expect=403)
    call("notifications: another person's, as a parent", "GET", f"/notifications/{lea}", "Pia", expect=200)
    call("notifications: nobody's", "GET", "/notifications/999", "Pia", expect=200)
    call("notifications: no login", "GET", f"/notifications/{ben}", None, expect=401)
    first = (ap.json or [{}])[0].get("id")
    call("notification: read", "POST", f"/notifications/{first}/read", "Ben", expect=200)
    call("notification: read again", "POST", f"/notifications/{first}/read", "Ben", expect=200)
    call("notification: someone else's", "POST", f"/notifications/{first}/read", "Lea", expect=404)
    call("notification: not there", "POST", "/notifications/9999/read", "Ben", expect=404)
    call("notification: id not a number", "POST", "/notifications/x/read", "Ben", expect=422)
    call("notifications: read all", "POST", "/notifications/read-all", "Lea", expect=200)
    call("notifications: read all, again", "POST", "/notifications/read-all", "Lea", expect=200)
    call("notifications: unread afterwards", "GET", f"/notifications/{lea}?unread_only=true", "Lea", expect=200)
    # Push
    call("push: key", "GET", "/notifications/push/vapid-public-key", "Ben", expect=200)
    call("push: key without a login", "GET", "/notifications/push/vapid-public-key", None, expect=401)
    hub = c.hub

    def sub(label, who, device, code=201, **kw):
        body = lambda b: {"endpoint": f"http://{hub}/push/{code}?b={b.name}&d={device}",
                          "p256dh": b64u(device_public(device)), "auth": b64u(device_auth(device))}
        return _json_per_backend(c, label, "POST", "/notifications/push/subscribe", who, body, **kw)

    sub("push: subscribe Pia", "Pia", "pia-1", expect=200)
    sub("push: subscribe Paul", "Paul", "paul-1", expect=200)
    sub("push: subscribe Ben", "Ben", "ben-1", expect=200)
    sub("push: subscribe Lea", "Lea", "lea-1", expect=200)
    sub("push: subscribe Lea, a device that is gone (410)", "Lea", "lea-gone", 410, expect=200)
    sub("push: subscribe Lea, a device that is gone (404)", "Lea", "lea-404", 404, expect=200)
    sub("push: subscribe Ben again", "Ben", "ben-1", expect=200)
    sub("push: subscribe Ben's device as Lea", "Lea", "ben-1", expect=200)
    sub("push: subscribe Ben's device as Ben again", "Ben", "ben-1", expect=200)
    call("push: subscribe, no keys", "POST", "/notifications/push/subscribe", "Ben", json_body={"endpoint": "http://x/"}, expect=422)
    call("push: subscribe, no login", "POST", "/notifications/push/subscribe", None, json_body={"endpoint": "e", "p256dh": "p", "auth": "a"}, expect=401)
    call("push: subscribe, odd text", "POST", "/notifications/push/subscribe", "Tom", json_body={"endpoint": "not a url ä", "p256dh": "p", "auth": "a"}, expect=200)
    call("push: unsubscribe, odd text", "DELETE", "/notifications/push/unsubscribe", "Tom", json_body={"endpoint": "not a url ä"}, expect=200)
    call("push: unsubscribe, not there", "DELETE", "/notifications/push/unsubscribe", "Ben", json_body={"endpoint": "http://nowhere/"}, expect=404)
    call("push: unsubscribe, no endpoint", "DELETE", "/notifications/push/unsubscribe", "Ben", json_body={}, expect=422)
    # What the pushes carry: a penalty to Lea (three devices: one fine, two gone), and a photo for review to the parents
    ev = Events(c)
    call("push: penalty reaches the devices", "POST", f"/users/{lea}/penalize", "Pia", json_body={"points": 2, "reason": "Ünï <b>"}, expect=200)
    ev.finish("events during the penalty push")
    c.collect_pushes("the penalty")
    call("push: the gone devices' subscriptions are removed", "DELETE", "/notifications/push/unsubscribe", "Lea",
         body_json_text=json.dumps({"endpoint": "x"}), expect=404)
    sub("push: subscribe Lea's gone devices again", "Lea", "lea-gone", 410, expect=200)
    sub("push: subscribe a device that fails (500)", "Lea", "lea-500", 500, expect=200)
    call("push: penalty again", "POST", f"/users/{lea}/penalize", "Pia", json_body={"points": 1, "reason": "Again"}, expect=200)
    c.collect_pushes("the second penalty")
    # The 500 device: Python removed it, Go keeps it (spec: only 404/410 delete). Both databases are made alike again
    c.sql("DELETE FROM push_subscriptions WHERE endpoint LIKE '%/push/500?%'")
    c.sql("DELETE FROM push_subscriptions WHERE endpoint LIKE '%/push/410?%' OR endpoint LIKE '%/push/404?%'")
    inst = c.ids["instance"]
    sub("push: subscribe Tom", "Tom", "tom-1", expect=200)
    # Go counts 20 uploads a minute per client, Python per client and path: let the minute pass, so that what follows is
    # compared on its own (the rate limit has its own step at the end of "swapped")
    time.sleep(62)
    photo = open(c.state + "/photos/small.jpg", "rb").read()
    room = inst[("Room photo", "Tom")]
    upload(c, "push: Tom's photo", room, "Tom", "a.jpg", photo, "image/jpeg", expect=200)
    call("push: a task for review pushes to the parents", "POST", f"/tasks/{room}/complete", "Tom", expect=200)
    c.collect_pushes("the review request")
    call("push: the approval pushes to the child", "POST", f"/tasks/{room}/review", "Pia", json_body={"is_approved": True}, expect=200)
    c.collect_pushes("the approval")
    upload(c, "push: Tom's photo for the rejection", inst[("Room photo", "Lea")], "Lea", "a.jpg", photo, "image/jpeg", expect=200)
    call("push: Lea's task for review", "POST", f"/tasks/{inst[('Room photo', 'Lea')]}/complete", "Lea", expect=200)
    c.collect_pushes("the second review request")
    call("push: the rejection pushes to the child", "POST", f"/tasks/{inst[('Room photo', 'Lea')]}/review", "Pia", json_body={"is_approved": False, "reject_reason": "Dark"}, expect=200)
    c.collect_pushes("the rejection")
    _json_per_backend(c, "push: unsubscribe Ben", "DELETE", "/notifications/push/unsubscribe", "Ben",
                      lambda b: {"endpoint": f"http://{hub}/push/201?b={b.name}&d=ben-1"}, expect=200)
    _json_per_backend(c, "push: unsubscribe Ben again", "DELETE", "/notifications/push/unsubscribe", "Ben",
                      lambda b: {"endpoint": f"http://{hub}/push/201?b={b.name}&d=ben-1"}, expect=404)
    _json_per_backend(c, "push: unsubscribe another person's", "DELETE", "/notifications/push/unsubscribe", "Pia",
                      lambda b: {"endpoint": f"http://{hub}/push/201?b={b.name}&d=lea-1"}, expect=404)


def _json_per_backend(c: Check, label, method, path, who, body, **kw):
    """A request whose body differs by backend (an endpoint that names it)."""
    answers = []
    for backend in (c.py, c.go):
        h = c.headers_for(who, kw.get("cookie", False), kw.get("outside", False), None, False)
        h["Content-Type"] = "application/json"
        answers.append(request(backend, method, path, h, json.dumps(body(backend)).encode()))
    c.record(label, method, path, answers[0], answers[1], who)
    c.judge(label, *answers, kw.get("expect"), kw.get("known"), True, False)
    return answers


def part_system(c: Check):
    call, uid = c.call, c.ids["user"]
    call("language: read", "GET", "/settings/language/default", "Ben", expect=200)
    call("language: read, no login", "GET", "/settings/language/default", None, expect=401)
    call("language: set", "PUT", "/settings/language/default", "Pia", json_body={"key": "default_language", "value": "de"}, expect=200)
    call("language: set, a description", "PUT", "/settings/language/default", "Pia", json_body={"key": "x", "value": "en", "description": "Family language"}, expect=200)
    call("language: set, as a child", "PUT", "/settings/language/default", "Ben", json_body={"key": "x", "value": "en"}, expect=403)
    call("language: set, a number", "PUT", "/settings/language/default", "Pia", json_body={"key": "x", "value": 5}, expect=422)
    call("language: set, nothing", "PUT", "/settings/language/default", "Pia", json_body={}, expect=422)
    call("language: set, any text", "PUT", "/settings/language/default", "Pia", json_body={"key": "x", "value": "fr"}, expect=200)
    call("language: set back", "PUT", "/settings/language/default", "Pia", json_body={"key": "x", "value": "en"}, expect=200)
    call("theme: read", "GET", "/settings/theme/family", "Ben", expect=200)
    call("theme: set", "PUT", "/settings/theme/family", "Pia", json_body={"theme": "pastel"}, expect=200)
    call("theme: read again", "GET", "/settings/theme/family", "Ben", expect=200)
    call("theme: unknown", "PUT", "/settings/theme/family", "Pia", json_body={"theme": "neon"}, expect=422)
    call("theme: as a child", "PUT", "/settings/theme/family", "Ben", json_body={"theme": "light"}, expect=403)
    call("theme: no theme", "PUT", "/settings/theme/family", "Pia", json_body={}, expect=422)
    call("theme: no login", "GET", "/settings/theme/family", None, expect=401)
    call("theme: set back", "PUT", "/settings/theme/family", "Pia", json_body={"theme": "aurora"}, expect=200)
    call("backup: as a child", "POST", "/backups/run", "Ben", expect=403)
    call("backup: no login", "POST", "/backups/run", None, expect=401)
    call("backup: run", "POST", "/backups/run", "Pia", expect=200)
    time.sleep(2.5)
    c.backups("the backup")
    call("daily reset: as a child", "POST", "/daily-reset/", "Ben", expect=403)
    call("daily reset: no login", "POST", "/daily-reset/", None, expect=401)
    call("daily reset: nothing new", "POST", "/daily-reset/", "Pia", expect=200)


def part_hub_changes(c: Check):
    """People coming and going in the hub. Tom (who has points and a history) goes last: Python fails to delete him."""
    call, uid = c.call, c.ids["user"]
    hub_control(c.hub, op="give_access", name="Zoe")
    call("hub: a new person, the list asks the hub", "GET", "/users/admin", "Pia", expect=200)
    call("hub: the new person logs in", "GET", "/users/me", "Zoe", expect=200)
    zoe = {u["nickname"]: u["id"] for u in c.call("lookup", "GET", "/users/admin", "Pia", quiet=True)[0].json}.get("Zoe")
    call("hub: the daily reset creates the new person's tasks", "POST", "/daily-reset/", "Pia", expect=200)
    call("hub: the new person's day", "GET", f"/tasks/daily/{zoe}", "Zoe", expect=200)
    hub_control(c.hub, op="remove_access", name="Zoe")
    call("hub: removed, the list asks the hub", "GET", "/users/removed", "Pia", expect=200)
    call("hub: removed, the people list", "GET", "/users/", "Pia", expect=200)
    call("hub: the removed person logs in", "GET", "/users/me", "Zoe", expect=403)
    call("hub: the removed person's tasks are not pending", "GET", "/tasks/pending", "Pia", expect=200)
    call("hub: the daily reset skips the removed person", "POST", "/daily-reset/", "Pia", expect=200)
    call("hub: delete a person who is still in the hub", "DELETE", f"/users/{uid['Ben']}", "Pia", expect=409)
    call("hub: delete, as a child", "DELETE", f"/users/{zoe}", "Ben", expect=403)
    call("hub: delete, not there", "DELETE", "/users/999", "Pia", expect=404)
    call("hub: delete, not a number", "DELETE", "/users/x", "Pia", expect=422)
    call("hub: delete a removed person", "DELETE", f"/users/{zoe}", "Pia", expect=200)
    call("hub: the list after", "GET", "/users/removed", "Pia", expect=200)
    hub_control(c.hub, op="give_access", name="Zoe")
    call("hub: back again, a new row", "GET", "/users/admin", "Pia", expect=200)
    call("hub: back again, logs in", "GET", "/users/me", "Zoe", expect=200)
    # A rename and a colour/theme/language change in the hub show at the next forced refresh
    hub_control(c.hub, op="set", name="Lea", fields={"color": "#112233", "language": "de", "theme": "light"})
    call("hub: changed look, the list asks the hub", "GET", "/users/admin", "Pia", expect=200)
    hub_control(c.hub, op="set", name="Lea", fields={"color": None, "language": "xx", "theme": "pastel"})
    call("hub: changed again", "GET", "/users/admin", "Pia", expect=200)
    hub_control(c.hub, op="set", name="Lea", fields={"color": "", "language": "en", "theme": "pastel"})
    call("hub: an empty colour", "GET", "/users/admin", "Pia", expect=200)
    hub_control(c.hub, op="set", name="Lea", fields={"color": None, "language": "en", "theme": "pastel"})
    call("hub: colour cleared", "GET", "/users/admin", "Pia", expect=200)


def part_edges(c: Check):
    call = c.call
    pre = {"Origin": "http://localhost:5173", "Access-Control-Request-Method": "POST",
           "Access-Control-Request-Headers": "content-type,x-requested-with"}
    call("cors: preflight", "OPTIONS", "/tasks/", None, headers=pre)
    call("cors: preflight, another origin", "OPTIONS", "/tasks/", None, headers={**pre, "Origin": "http://evil.example"})
    call("cors: a request from the dev server", "GET", "/users/me", "Pia", headers={"Origin": "http://localhost:5173"})
    call("cors: a request from another origin", "GET", "/users/me", "Pia", headers={"Origin": "http://evil.example"})
    call("cors: root", "GET", "/", None, headers={"Origin": "http://127.0.0.1:5173"})
    call("no such route", "GET", "/nothing", "Pia", expect=404)
    call("no such route, post", "POST", "/nothing", "Pia", expect=404)
    call("wrong method", "DELETE", "/users/me", "Pia", expect=405)
    call("wrong method on the list", "PATCH", "/tasks/", "Pia", expect=405)
    call("trailing slash: tasks", "GET", "/tasks", "Pia")
    call("trailing slash: roles", "GET", "/roles", "Pia")
    call("trailing slash: users/me/", "GET", "/users/me/", "Pia")
    call("trailing slash: transactions/", "GET", "/transactions/", "Pia")
    call("HEAD /", "HEAD", "/", None)
    ap, ag = call("openapi.json", "GET", "/openapi.json", None)
    for name, answer in (("python", ap), ("go", ag)):
        if answer.status == 200:
            with open(f"{c.state}/{name}-openapi.json", "wb") as f:
                f.write(answer.body)
    call("docs", "GET", "/docs", None)
    call("redoc", "GET", "/redoc", None)
    call("events: no login", "GET", "/events", None, expect=401)
    call("events: HEAD", "HEAD", "/events", "Pia")
    call("a huge id", "GET", "/tasks/daily/99999999999999999999", "Pia")
    call("a negative id", "GET", "/tasks/daily/-1", "Pia")
    call("a query repeated", "GET", "/users/?limit=1&limit=2", "Pia")
    call("a query with a unicode name", "GET", "/transactions?search=%C3%A4%F0%9F%99%82", "Pia", expect=200)
    call("a bad query encoding", "GET", "/transactions?search=%FF", "Pia")


def reads(c: Check, tag: str):
    """Every GET of the API, as a few people (the data both backends have by now, each read through the other's rows)."""
    call = c.call
    lookup(c)
    uid = c.ids["user"]
    for who in ("Pia", "Ben", "Lea"):
        for path in ("/users/me", "/users/", "/roles/", "/tasks/?limit=500", "/tasks/pending", "/rewards/", "/settings/language/default",
                     "/settings/theme/family", "/analytics/weekly", "/analytics/distribution", "/analytics/heatmap",
                     "/analytics/summary", "/notifications/push/vapid-public-key"):
            call(f"{tag}: {who} reads {path}", "GET", path, who, expect=200)
    for name, i in uid.items():
        call(f"{tag}: {name}'s day", "GET", f"/tasks/daily/{i}", "Pia", expect=200)
        call(f"{tag}: {name}'s transactions", "GET", f"/users/{i}/transactions?limit=500", "Pia", expect=200)
        call(f"{tag}: {name}'s notifications", "GET", f"/notifications/{i}?limit=500", "Pia", expect=200)
    for path in ("/users/admin", "/users/removed", "/tasks/review-queue", "/tasks/export", "/transactions?limit=1000",
                 "/analytics/heatmap?days=90"):
        call(f"{tag}: Pia reads {path}", "GET", path, "Pia", expect=200)
    # Every stored picture is served
    pending = call(f"{tag}: pictures", "GET", "/tasks/pending", "Pia", quiet=True)
    done = []
    for who in ("Pia", "Ben", "Lea", "Tom", "Paul"):
        i = uid.get(who)
        if i:
            done += call(f"{tag}: {who}'s day for the pictures", "GET", f"/tasks/daily/{i}", "Pia", quiet=True)[0].json or []
    for item in done:
        if item.get("completion_photo_url"):
            ap, ag = call(f"{tag}: serve a picture of {item['id']}", "GET", item["completion_photo_url"], "Pia")
            image_check(c, f"{tag}: picture of {item['id']}", ap, ag)


def swapped_writes(c: Check, tag: str):
    """More writes on the data the other backend wrote: every kind the API makes, each at least once."""
    call, uid, rid = c.call, c.ids["user"], c.ids["role"]
    lookup(c)
    uid, inst, rid = c.ids["user"], c.ids["instance"], c.ids["role"]
    ben, lea, tom, pia = uid["Ben"], uid["Lea"], uid["Tom"], uid["Pia"]
    photo = open(c.state + "/photos/small.jpg", "rb").read()
    ap, _ = call(f"{tag}: a role", "POST", "/roles/", "Pia", json_body={"name": f"Role {tag}", "multiplier_value": 1.7}, expect=200)
    call(f"{tag}: a task", "POST", "/tasks/", "Pia", json_body={"name": f"Task {tag}", "description": "More", "base_points": 33,
                                                              "schedule_type": "daily", "default_due_time": "19:15"}, expect=200)
    call(f"{tag}: a photo task", "POST", "/tasks/", "Pia", json_body={"name": f"Photo {tag}", "description": "More", "base_points": 44,
                                                                    "schedule_type": "daily", "default_due_time": "19:45", "requires_photo_verification": True}, expect=200)
    ap, _ = call(f"{tag}: a reward", "POST", "/rewards/", "Pia", json_body={"name": f"Reward {tag}", "cost_points": 3, "tier_level": 3}, expect=200)
    lookup(c)
    inst = c.ids["instance"]
    call(f"{tag}: complete a task", "POST", f"/tasks/{inst[(f'Task {tag}', 'Ben')]}/complete", "Ben", expect=200)
    call(f"{tag}: complete as a parent", "POST", f"/tasks/{inst[(f'Task {tag}', 'Lea')]}/complete", "Pia", expect=200)
    call(f"{tag}: complete for Tom", "POST", f"/tasks/{inst[(f'Task {tag}', 'Tom')]}/complete", "Pia", expect=200)
    up = lambda who: upload(c, f"{tag}: upload as {who}", inst[(f"Photo {tag}", who)], who, "a.jpg", photo, "image/jpeg", expect=200)
    ap, ag = up("Ben")
    fetch_photo(c, f"{tag}: serve", ap, ag)
    call(f"{tag}: complete with a photo", "POST", f"/tasks/{inst[(f'Photo {tag}', 'Ben')]}/complete", "Ben", expect=200)
    call(f"{tag}: approve", "POST", f"/tasks/{inst[(f'Photo {tag}', 'Ben')]}/review", "Pia", json_body={"is_approved": True}, expect=200)
    up("Lea")
    call(f"{tag}: complete Lea's with a photo", "POST", f"/tasks/{inst[(f'Photo {tag}', 'Lea')]}/complete", "Lea", expect=200)
    call(f"{tag}: reject", "POST", f"/tasks/{inst[(f'Photo {tag}', 'Lea')]}/review", "Pia", json_body={"is_approved": False, "reject_reason": "Dark"}, expect=200)
    call(f"{tag}: update a task", "PUT", f"/tasks/{c.ids['task'].get(f'Task {tag}', 0) or c.ids['task'][f'Task {tag}']}", "Pia", json_body={"base_points": 35}, expect=200)
    call(f"{tag}: set a goal", "POST", f"/users/{ben}/goal?reward_id={c.ids['reward'][f'Reward {tag}']}", "Ben", expect=200)
    call(f"{tag}: redeem", "POST", f"/rewards/{c.ids['reward'][f'Reward {tag}']}/redeem", "Ben", expect=200)
    call(f"{tag}: redeem split", "POST", f"/rewards/{c.ids['reward'][f'Reward {tag}']}/redeem-split", "Pia",
         json_body={"contributions": [{"user_id": ben, "points": 1}, {"user_id": lea, "points": 2}]})
    call(f"{tag}: penalize", "POST", f"/users/{lea}/penalize", "Pia", json_body={"points": 1, "reason": f"Penalty {tag}"}, expect=200)
    call(f"{tag}: update a reward", "PUT", f"/rewards/{c.ids['reward'][f'Reward {tag}']}", "Pia", json_body={"cost_points": 4}, expect=200)
    call(f"{tag}: update a role", "PUT", f"/roles/{c.ids['role'][f'Role {tag}'] if f'Role {tag}' in c.ids['role'] else 1}", "Pia", json_body={"multiplier_value": 1.4}, expect=200)
    call(f"{tag}: change a person", "PUT", f"/users/{tom}", "Pia", json_body={"role_id": rid["Teenager"], "email": f"tom-{tag}@example.org", "notifications_enabled": True}, expect=200)
    call(f"{tag}: change a person back", "PUT", f"/users/{tom}", "Pia", json_body={"role_id": rid["Child"]}, expect=200)
    call(f"{tag}: language", "PUT", "/settings/language/default", "Pia", json_body={"key": "x", "value": "de"}, expect=200)
    call(f"{tag}: theme", "PUT", "/settings/theme/family", "Pia", json_body={"theme": "light"}, expect=200)
    call(f"{tag}: notification read", "POST", "/notifications/read-all", "Ben", expect=200)
    call(f"{tag}: import", "POST", "/tasks/import", "Pia", json_body={"tasks": [{"name": f"Imp {tag}", "description": "x", "base_points": 5, "default_due_time": "06:00"}]}, expect=200)
    call(f"{tag}: daily reset", "POST", "/daily-reset/", "Pia", expect=200)
    call(f"{tag}: delete the role", "DELETE", f"/roles/{c.ids['role'].get(f'Role {tag}', 999)}", "Pia")
    call(f"{tag}: backup", "POST", "/backups/run", "Pia", expect=200)
    time.sleep(1.5)
    c.backups(tag)
    call(f"{tag}: delete a reward", "DELETE", f"/rewards/{c.ids['reward'][f'Reward {tag}']}", "Pia", expect=204)
    call(f"{tag}: delete a task", "DELETE", f"/tasks/{c.ids['task'].get(f'Imp {tag}') or c.ids['task'].get(f'Task {tag}')}", "Pia")


def part_rate_limit(c: Check):
    """20 uploads a minute: each backend, on its own, until the first 429."""
    inst = c.ids["instance"]
    target = inst[("Dishes", "Ben")] if ("Dishes", "Ben") in inst else next(iter(inst.values()))
    photo = open(c.state + "/photos/small.jpg", "rb").read()
    seen = {}
    for backend in (c.py, c.go):
        first, last = None, None
        for n in range(1, 41):
            body, ctype = multipart({}, {"file": ("a.jpg", "image/jpeg", photo)})
            a = request(backend, "POST", f"/tasks/{target}/upload-photo",
                        {"Authorization": "Bearer tok-Ben", "Content-Type": ctype}, body)
            if a.status == 429:
                first, last = n, a
                break
        seen[backend.name] = (first, last)
        # Python counts per client and path: another instance has a window of its own
        other = [v for k, v in inst.items() if v != target and k[1] == "Ben"][0]
        body, ctype = multipart({}, {"file": ("a.jpg", "image/jpeg", photo)})
        a = request(backend, "POST", f"/tasks/{other}/upload-photo", {"Authorization": "Bearer tok-Ben", "Content-Type": ctype}, body)
        seen[backend.name + "-other"] = a.status
    (np, ap), (ng, ag) = seen["python"], seen["go"]
    forget_photo(c, target)
    forget_photo(c, [v for k, v in inst.items() if v != target and k[1] == "Ben"][0])
    lines = []
    if seen["python-other"] != seen["go-other"]:
        lines.append(f"after the 429, an upload for another task: Python {seen['python-other']}, Go {seen['go-other']} "
                     "(Python counts per client and path, Go per client)")
    if np != ng:
        lines.append(f"the first 429 comes at upload {np} in Python, {ng} in Go")
    if ap is not None and ag is not None:
        if ap.json != ag.json:
            lines.append(f"429 body: Python {ap.body[:120]!r}, Go {ag.body[:120]!r}")
        for name in ("content-type", "retry-after"):
            if ap.headers.get(name) != ag.headers.get(name):
                lines.append(f"429 header {name}: Python {ap.headers.get(name)!r}, Go {ag.headers.get(name)!r}")
    c.seen.append({"part": c.part, "step": "rate limit", "method": "POST", "path": "/tasks/{id}/upload-photo",
                   "python": ap.status if ap else None, "go": ag.status if ag else None, "python_detail": None, "go_detail": None, "who": "Ben"})
    c.note(f"rate limit: first 429 at upload {np} (Python) and {ng} (Go)")
    if lines:
        c.diff("rate limit", lines, ap.shown() if ap else "", ag.shown() if ag else "")


def part_strict_types(c: Check):
    """Odd values the page never sends (spec: strict JSON types). Python takes some, Go refuses: the answers differ by
    design; the databases are made alike afterwards."""
    call, uid = c.call, c.ids["user"]
    lea = uid["Lea"]
    k = "strict JSON types"
    ok = {"description": "x", "schedule_type": "daily", "default_due_time": "10:00"}
    call("strict: points as a string", "POST", "/tasks/", "Pia", json_body={"name": "Strict 1", "base_points": "5", **ok}, known=k)
    call("strict: a number as a flag", "POST", "/tasks/", "Pia", json_body={"name": "Strict 2", "base_points": 5, "requires_photo_verification": 1, **ok}, known=k)
    call("strict: a number as a name", "POST", "/tasks/", "Pia", json_body={"name": 5, "base_points": 5, **ok}, known=k)
    call("strict: a whole float as points", "POST", "/tasks/", "Pia", json_body={"name": "Strict 3", "base_points": 5.0, **ok}, known=k)
    call("strict: a string as the flag", "PUT", f"/users/{lea}", "Pia", json_body={"notifications_enabled": "yes"}, known=k)
    call("strict: a string for the points of a penalty", "POST", f"/users/{lea}/penalize", "Pia", json_body={"points": "2", "reason": "s"}, known=k)
    call("strict: null body", "POST", "/tasks/", "Pia", body_json_text="null", known=k)
    call("strict: a body with a duplicate key", "POST", "/roles/", "Pia", body_json_text='{"name": "Dup", "name": "Dup2", "multiplier_value": 1}', known=k)
    call("strict: NaN", "POST", "/roles/", "Pia", body_json_text='{"name": "Nan", "multiplier_value": NaN}', known=k)
    call("strict: a huge number", "POST", "/roles/", "Pia", body_json_text='{"name": "Huge", "multiplier_value": 1e999}', known=k)
    call("strict: a very long name", "POST", "/roles/", "Pia", json_body={"name": "é" * 100000, "multiplier_value": 1}, known=k)
    c.snapshot("odd values")


def part_delete_with_history(c: Check):
    """Tom has points and a history: Python's delete fails with 500 (spec), Go's works."""
    call, uid = c.call, c.ids["user"]
    hub_control(c.hub, op="remove_access", name="Tom")
    call("hub: Tom removed, the list asks the hub", "GET", "/users/removed", "Pia", expect=200)
    call("hub: Tom logs in", "GET", "/users/me", "Tom", expect=403)
    call("delete: a person with a history", "DELETE", f"/users/{uid['Tom']}", "Pia",
         known="deleting a person with a history works in Go (spec)")
    call("hub: Tom's rows after", "GET", "/users/removed", "Pia", expect=200)
    c.snapshot("deleting a person with a history")


# ---------------------------------------------------------------- driver

# Differences already on the spec's list, found by what they say
KNOWN = [
    (r"^upload: (BMP|TIFF)", "BMP and TIFF are refused (spec: Photo formats)"),
    (r"^upload: HEIC|serve: the HEIC", "HEIC is accepted (spec: Photo formats)"),
    (r"hub: an empty colour", "a hub colour of \"\" is stored as NULL (spec)"),
    (r"^update self: e-mail, (label of 64|a Unicode local part)", "UNLISTED (b): the e-mail checker differs at the edges (Python's email-validator, Go's own)"),
    (r"^(update self|task: update|reward: update|task: delete the one|reward: delete the one)(:|,) (every field null|the name null|only .* null)|^update self: empty body|^update: the same name",
     "strict JSON types (spec): null where Python crashed with 500 or took it"),
    (r"^serve: the rotated picture", "UNLISTED (b): Go applies the EXIF orientation, Python stores the picture unrotated"),
    (r"^serve: (two dots|one dot)", "UNLISTED (b): Go's mux redirects /uploads/.. and /uploads/. before the handler, Python answers 400"),
    (r"^events during|^pushes after", "UNLISTED (b): the key order of event JSON and the push TTL header (0 in Python, 86400 in Go)"),
    (r"^(cors: preflight|trailing slash|HEAD /|events: HEAD|openapi.json|docs|redoc)", "UNLISTED (b): framework edges (Vary/Allow-Methods, redirect body, HEAD, docs pages)"),
    (r"^a huge id", "strict JSON types and path ids (spec): a huge id is 422 in Go, 500 in Python"),
    (r"^a query repeated", "UNLISTED (b): a repeated query parameter, Python takes the last, Go the first"),
    (r"^rate limit", "UNLISTED (b): Python counts 20 a minute per client and path, Go per client"),
    (r"^serve: a NUL", "an /uploads/ path with a NUL gives 404 (spec: Uploads)"),
    (r"^database after (odd values|deleting a person)|^hub: Tom's rows after",
     "follows from the known differences of the step before (strict JSON types, deleting a person with a history)"),
]


def parse_backend(spec: str, name: str, hub: str) -> Backend:
    host, port, data = spec.split(":", 2)
    return Backend(name, host, int(port), data, hub)


def report(c: Check, out: str) -> int:
    unknown = [d for d in c.diffs if not d["known"]]
    print(f"== {c.part}: {c.steps} requests, {len(c.diffs)} differences ({len(unknown)} not known)")
    with open(out, "w") as f:
        json.dump({"part": c.part, "steps": c.steps, "diffs": c.diffs, "seen": c.seen, "notes": c.notes,
                   "systematic": SYSTEMATIC}, f, indent=1)
    for text, count in sorted(SYSTEMATIC.items()):
        print(f"SYSTEMATIC {c.part}: {text}: {count} times")
    return 3 if unknown else 0


def load(target: str, photos: str, files: list[str], parallel: int) -> int:
    """What a family does with the photo upload: a child uploads the pictures (for memory measuring). Prints one line per
    upload: status and seconds."""
    host, port = target.split(":")
    b = Backend("x", host, int(port), "")
    parent = {"Authorization": "Bearer tok-Pia", "Content-Type": "application/json"}
    child = {"Authorization": "Bearer tok-Ben"}
    request(b, "GET", "/users/me", parent)
    ben = next(u["id"] for u in request(b, "GET", "/users/admin", parent).json if u["nickname"] == "Ben")
    for i in range(len(files)):
        body = {"name": f"Photo {i}", "description": "x", "base_points": 5, "schedule_type": "daily", "default_due_time": "18:00"}
        request(b, "POST", "/tasks/", parent, json.dumps(body).encode())
    instances = [i["id"] for i in request(b, "GET", f"/tasks/daily/{ben}", child).json]

    def one(n):
        data = open(os.path.join(photos, files[n]), "rb").read()
        body, ctype = multipart({}, {"file": (files[n], "image/heic" if files[n].endswith(".heic") else "image/jpeg", data)})
        a = request(b, "POST", f"/tasks/{instances[n]}/upload-photo", {**child, "Content-Type": ctype}, body, timeout=120)
        return f"{files[n]}: {a.status} in {a.seconds:.1f} s ({len(data) / 1e6:.1f} MB)" + ("" if a.status == 200 else f" {a.body[:80]!r}")

    with concurrent.futures.ThreadPoolExecutor(parallel) as pool:
        for line in pool.map(one, range(len(files))):
            print(line)
    return 0


def coverage(state: str, source: str) -> int:
    """Which routes and which refusals (status and detail) the parts met, from their JSON files and the Python source."""
    seen = []
    for part in ("session", "swapped", "swapped2"):
        path = f"{state}/{part}.json"
        if os.path.exists(path):
            seen += json.load(open(path))["seen"]
    routes = {}
    for side in ("python", "go"):
        doc = json.load(open(f"{state}/{side}-openapi.json"))
        for template, methods in doc["paths"].items():
            for method in methods:
                routes.setdefault((method.upper(), template), set()).add(side)

    def matcher(template):
        return re.compile("^" + re.sub(r"\\\{[^}]+\\\}", "[^/]+", re.escape(template)) + "$")

    matchers = {k: matcher(k[1]) for k in routes}
    met = {}
    for item in seen:
        for key, rx in matchers.items():
            if key[0] == item["method"] and rx.match(item["path"]):
                met.setdefault(key, []).append(item)
                break
    print("== Routes")
    unmet = [k for k in sorted(routes) if k not in met]
    for key in sorted(routes):
        items = met.get(key, [])
        both = sorted({(i["python"], i["go"]) for i in items})
        mark = "" if key in met else "   NOT MET"
        only = "" if len(routes[key]) == 2 else f"   only in {sorted(routes[key])[0]}'s OpenAPI"
        print(f"  {key[0]:6} {key[1]:48} {len(items):3} requests, statuses (Python/Go) {both}{mark}{only}")
    print(f"{len(routes) - len(unmet)} of {len(routes)} routes met by both; not met: {unmet}")
    # The refusals: every HTTPException/DomainError of the Python source with a literal detail
    print("== Refusals (status, detail) in the Python source")
    found = set()
    for folder, _, files in os.walk(source):
        if "migrations" in folder or "__pycache__" in folder:
            continue
        for name in files:
            if not name.endswith(".py"):
                continue
            text = open(os.path.join(folder, name)).read()
            for m in re.finditer(r"HTTPException\(\s*(?:status_code\s*=\s*)?([\w.]+)\s*,\s*(?:detail\s*=\s*)?(f?\"[^\"]*\"|f?'[^']*')", text):
                code = re.search(r"(\d{3})", m.group(1))
                found.add((int(code.group(1)) if code else m.group(1), m.group(2).lstrip("f").strip("\"'"), f"{name}"))
            for m in re.finditer(r"(\w+Error)\(\s*(f?\"[^\"]*\"|f?'[^']*')?\s*\)", text):
                if m.group(1) in ("DomainError",):
                    continue
                found.add((m.group(1), (m.group(2) or "").lstrip("f").strip("\"'") or "<the default>", name))
    defaults = {"UserNotFoundError": (404, "User not found"), "TaskNotFoundError": (404, "Task not found"),
                "RewardNotFoundError": (404, "Reward not found"), "InsufficientPointsError": (400, "Insufficient points balance"),
                "InvalidStateTransitionError": (400, "Invalid state transition for resource"),
                "DuplicateResourceError": (409, "Resource already exists"), "AuthorizationError": (403, "Insufficient permissions")}
    wanted = set()
    for code, detail, name in found:
        if isinstance(code, str):
            if code in defaults:
                c0, d0 = defaults[code]
                wanted.add((c0, detail if detail != "<the default>" else d0, name))
            continue
        wanted.add((code, detail, name))
    got = {(i["python"], i["python_detail"]) for i in seen if i["python"] == i["go"] and i["python_detail"] is not None}
    got |= {(i["python"], i["python_detail"]) for i in seen if i["python"] == i["go"]}
    missing = []
    for code, detail, name in sorted(wanted, key=lambda w: (str(w[0]), w[1])):
        rx = re.compile("^" + re.sub(r"\\\{[^}]*\\\}", ".*", re.escape(detail)) + "$")
        ok = any(c1 == code and d1 is not None and rx.match(str(d1)) for c1, d1 in got)
        print(f"  {code} {detail!r:80} ({name}) {'met' if ok else 'NOT MET'}")
        if not ok:
            missing.append((code, detail, name))
    print(f"{len(wanted) - len(missing)} of {len(wanted)} refusals met by both; not met: {len(missing)}")
    all_status = sorted({(i["python"], i["go"]) for i in seen})
    print("== Every pair of statuses (Python, Go) seen:", all_status)
    return 0


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("mode", choices=["fakes", "prepare", "session", "swapped", "swapped2", "coverage", "load"])
    ap.add_argument("--target", help="host:port of one backend (load)")
    ap.add_argument("--photos", help="a folder of pictures (load)")
    ap.add_argument("--files", help="the names of the pictures to upload, comma separated (load)")
    ap.add_argument("--parallel", type=int, default=1, help="uploads at a time (load)")
    ap.add_argument("--source", help="the repository's backend/ folder (for coverage)")
    ap.add_argument("--state")
    ap.add_argument("--python")
    ap.add_argument("--go")
    ap.add_argument("--hub")
    ap.add_argument("--bind")
    ap.add_argument("--out")
    args = ap.parse_args()
    if args.mode == "fakes":
        host, port = args.bind.rsplit(":", 1)
        serve_fakes(host, int(port))
        return 0
    if args.mode == "load":
        return load(args.target, args.photos, args.files.split(","), args.parallel)
    if args.mode == "coverage":
        return coverage(args.state, args.source)
    if args.mode == "prepare":
        make_pictures(args.state + "/photos")
        return 0
    py, go = parse_backend(args.python, "python", args.hub), parse_backend(args.go, "go", args.hub)
    c = Check(args.mode, py, go, args.state)
    hub_control(args.hub, op="clear_pushes")
    started = time.time()
    if args.mode == "session":
        part_login_and_people(c, True)
        c.snapshot("login and people")
        part_roles(c)
        part_tasks(c)
        c.snapshot("roles and tasks")
        part_completion(c)
        c.snapshot("completing, photos and review")
        part_rewards(c)
        c.snapshot("rewards, redemptions and penalties")
        part_history_and_analytics(c)
        part_notifications_and_push(c)
        c.snapshot("notifications and push")
        part_system(c)
        part_hub_changes(c)
        c.snapshot("system and hub changes")
        part_edges(c)
        c.pictures("the session")
    elif args.mode == "swapped":
        reads(c, "reads")
        c.snapshot("reads")
        swapped_writes(c, "S1")
        c.snapshot("writes on the other's data")
        part_rate_limit(c)
        c.snapshot("rate limit")
    else:
        reads(c, "reads2")
        swapped_writes(c, "S2")
        c.snapshot("writes on the first backend's data again")
        c.pictures("the second swap")
        part_strict_types(c)
        part_delete_with_history(c)
    for d in c.diffs:
        if not d["known"]:
            for pattern, tag in KNOWN:
                if re.search(pattern, d["step"]):
                    d["known"] = tag
    print(f"({time.time() - started:.0f} s)")
    return report(c, args.out or f"{args.state}/{args.mode}.json")


if __name__ == "__main__":
    sys.exit(main())
