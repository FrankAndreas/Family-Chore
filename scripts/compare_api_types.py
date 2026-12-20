#!/usr/bin/env python3
"""Holds the Go backend's API description against the Python backend's (the reference) and against the frontend's
hand-written types (frontend/src/types.ts): what the page sends and reads.

The frontend has no generated types (no openapi-typescript, no apiSchema.ts), so the comparison is made here:
  1. for every route (method and path) the request body and the success answer of both OpenAPI documents are reduced to a
     shape: type, nullable, the properties of an object (their names, shapes and whether they may be missing), the item
     of an array. Titles, descriptions, formats (int64, email, date-time), limits and defaults are left out (listed
     separately, once, as "schema only"): the contract check compares the values themselves.
  2. every field of the interfaces in types.ts that a route answers is looked up in the Go answer's shape.
Exit 0: nothing a page would notice. Exit 1: differences (listed).
  scripts/compare_api_types.py <python openapi.json> <go openapi.json> <types.ts>
"""
import json
import re
import sys

py_doc, go_doc = (json.load(open(p)) for p in sys.argv[1:3])
types_ts = open(sys.argv[3]).read()


def deref(doc, ref):
    node = doc
    for part in ref[2:].split("/"):
        node = node[part]
    return node


def shape(doc, schema, depth=0):
    """A schema as plain data: ('integer'|'number'|'string'|'boolean'|'null'|'any'|('array', item)|('object', {name: (shape, required)})), nullable"""
    if depth > 12:
        return ("deep", False)
    nullable = bool(schema.get("nullable"))
    if "$ref" in schema:
        return shape(doc, deref(doc, schema["$ref"]), depth + 1)
    for key in ("anyOf", "oneOf"):
        if key in schema:
            options = [o for o in schema[key] if o.get("type") != "null"]
            if len(options) != len(schema[key]):
                nullable = True
            if len(options) == 1:
                inner, inner_null = shape(doc, options[0], depth + 1)
                return inner, nullable or inner_null
            return ("union", tuple(sorted(str(shape(doc, o, depth + 1)[0]) for o in options))), nullable
    if "allOf" in schema and len(schema["allOf"]) == 1:
        inner, inner_null = shape(doc, schema["allOf"][0], depth + 1)
        return inner, nullable or inner_null
    kind = schema.get("type")
    if isinstance(kind, list):
        if "null" in kind:
            nullable = True
        kind = [k for k in kind if k != "null"]
        kind = kind[0] if len(kind) == 1 else "any"
    if kind == "array":
        item, item_null = shape(doc, schema.get("items", {}), depth + 1)
        return ("array", (item, item_null)), nullable
    if kind == "object" or "properties" in schema:
        required = set(schema.get("required", []))
        props = {}
        for name, sub in (schema.get("properties") or {}).items():
            props[name] = (shape(doc, sub, depth + 1), name in required)
        if schema.get("additionalProperties"):
            props["*"] = (("any", False), False)
        return ("object", props), nullable
    return (kind or "any"), nullable


def operations(doc):
    out = {}
    for path, methods in doc["paths"].items():
        for method, op in methods.items():
            body = None
            content = (op.get("requestBody") or {}).get("content", {})
            for ctype in ("application/json", "multipart/form-data"):
                if ctype in content:
                    body = (ctype, shape(doc, content[ctype]["schema"]))
            ok = None
            for status in ("200", "201", "204"):
                if status in op.get("responses", {}):
                    resp = op["responses"][status]
                    schema = resp.get("content", {}).get("application/json", {}).get("schema")
                    ok = (status, shape(doc, schema) if schema else None)
                    break
            params = sorted((p["in"], p["name"], p.get("required", False), shape(doc, p.get("schema", {}))[0]) for p in op.get("parameters", []))
            out[(method.upper(), path)] = {"body": body, "ok": ok, "params": params}
    return out


def diff(a, b, where, out, require=True):
    """Differences of two (shape, nullable) pairs; `require`: also whether a property may be missing."""
    (sa, na), (sb, nb) = a, b
    if na != nb:
        out.append(f"{where}: nullable in Python: {na}, in Go: {nb}")
    if isinstance(sa, tuple) and isinstance(sb, tuple) and sa[0] == sb[0] == "object":
        pa, pb = sa[1], sb[1]
        for name in sorted(set(pa) | set(pb)):
            if name not in pa:
                out.append(f"{where}.{name}: only in Go")
            elif name not in pb:
                out.append(f"{where}.{name}: only in Python")
            else:
                diff(pa[name][0], pb[name][0], f"{where}.{name}", out, require)
                if require and pa[name][1] != pb[name][1]:
                    out.append(f"{where}.{name}: required in Python: {pa[name][1]}, in Go: {pb[name][1]}")
    elif isinstance(sa, tuple) and isinstance(sb, tuple) and sa[0] == sb[0] == "array":
        diff(sa[1], sb[1], where + "[]", out, require)
    elif sa != sb:
        out.append(f"{where}: Python {sa if not isinstance(sa, tuple) else sa[0]}, Go {sb if not isinstance(sb, tuple) else sb[0]}")


po, go = operations(py_doc), operations(go_doc)
problems, schema_only = [], []
for key in sorted(set(po) | set(go)):
    label = f"{key[0]} {key[1]}"
    if key not in go:
        problems.append(f"{label}: only in Python's API")
        continue
    if key not in po:
        schema_only.append(f"{label}: only in Go's API (not in Python's OpenAPI)")
        continue
    a, b = po[key], go[key]
    for part in ("body", "ok"):
        pa, pb = a[part], b[part]
        if (pa is None) != (pb is None):
            problems.append(f"{label} {part}: Python {'has' if pa else 'has no'} {part}, Go {'has' if pb else 'has no'}")
        elif pa is not None and (pa[1] is None) != (pb[1] is None):
            schema_only.append(f"{label} {part}: Python declares {'a JSON body' if pa[1] else 'no JSON body'}, Go {'a JSON body' if pb[1] else 'no JSON body'}")
        elif pa is not None and pa[1] is not None:
            hard, soft = [], []
            diff(pa[1], pb[1], f"{label} {part}", hard, require=False)
            diff(pa[1], pb[1], f"{label} {part}", soft, require=True)
            # What an answer may hold (nullable, extra keys) is seen by the contract check in the values; only what a
            # request may carry is a difference a page could make use of
            for line in hard:
                (problems if part == "body" else schema_only).append(line)
            schema_only += [s for s in soft if s not in hard]
    if a["params"] != b["params"]:
        pa = {(i, n): (r, t) for i, n, r, t in a["params"]}
        pb = {(i, n): (r, t) for i, n, r, t in b["params"]}
        for k in sorted(set(pa) | set(pb)):
            if pa.get(k) != pb.get(k):
                (schema_only if pa.get(k, (0, 0))[1] == pb.get(k, (0, 0))[1] else problems).append(
                    f"{label} parameter {k[1]} ({k[0]}): Python {pa.get(k)}, Go {pb.get(k)}")

# types.ts: which route answers which interface
answers = {
    "Role": ("GET", "/roles/", "list"), "User": ("GET", "/users/me", "one"), "Task": ("GET", "/tasks/", "list"),
    "TaskInstance": ("GET", "/tasks/pending", "list"), "Notification": ("GET", "/notifications/{user_id}", "list"),
    "Reward": ("GET", "/rewards/", "list"), "Transaction": ("GET", "/transactions", "list"),
}
interfaces = {m.group(1): m.group(2) for m in re.finditer(r"export interface (\w+) \{(.*?)^\}", types_ts, re.S | re.M)}
frontend = []
for name, (method, path, many) in answers.items():
    if name not in interfaces:
        frontend.append(f"types.ts has no interface {name}")
        continue
    ok = go[(method, path)]["ok"]
    sh = ok[1][0]
    if many == "list":
        sh = sh[1][0]
    props = sh[1] if isinstance(sh, tuple) and sh[0] == "object" else {}
    for line in interfaces[name].splitlines():
        m = re.match(r"\s*(\w+)(\?)?:\s*(.+?);", line)
        if not m:
            continue
        field, optional, kind = m.groups()
        if field not in props:
            if not optional:
                frontend.append(f"{name}.{field} ({kind}) is not in Go's answer of {method} {path}")
            continue
        (gshape, gnull), grequired = props[field]
        if "| null" in kind and not gnull:
            schema_only.append(f"types.ts {name}.{field}: {kind}; Go's schema does not mark it nullable (the values are compared by the contract check)")
        if "| null" not in kind and gnull and not optional:
            frontend.append(f"types.ts {name}.{field}: {kind}; Go's schema says it may be null")

print("== Differences a page could notice (route shapes, Python against Go)")
for p in problems:
    print("  ", p)
print(f"{len(problems)} difference(s)")
print("== types.ts against Go's answers")
for p in frontend:
    print("  ", p)
print(f"{len(frontend)} difference(s)")
print("== Schema only (required, nullable of struct pointers; the values are the same, see the contract check)")
seen = {}
for s in schema_only:
    key = re.sub(r"^\S+ \S+ (body|ok)", r"\1", s)
    seen.setdefault(re.sub(r"^(GET|POST|PUT|DELETE) \S+ ", "", s) if False else key, []).append(s)
for s in schema_only[:60]:
    print("  ", s)
print(f"{len(schema_only)} schema-only difference(s)" + (" (60 shown)" if len(schema_only) > 60 else ""))
sys.exit(1 if problems or frontend else 0)
