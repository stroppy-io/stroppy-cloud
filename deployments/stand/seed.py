#!/usr/bin/env python3
"""Seed the local stand (make dev) for working in it: one Kratos identity
that owns everything the editor needs.

    make stand-seed            (or: python3 -I deployments/stand/seed.py)

What it does, idempotent on rerun:
  1. the Kratos identity dev@stroppy.local (name Dev) through Kratos's admin
     API: a verified address and the demo password; the server makes it a
     platform admin through STROPPY_ADMIN_EMAILS;
  2. signs in as that identity through the browser login flow (the way the
     SPA does) and gets a session JWT;
  3. the tenant `acme` owned by the identity (created, or handed over when
     another account owns it — the stand's old seed);
  4. a CI token `stand-seed` (minted once; a token listed without a known
     secret is revoked and minted again) and every shipped package and test
     published through the admin door with it, dependencies first;
     acme/s3-compat through the tenant door with the JWT.

Prints the editor URLs. Demo password: Stroppy-dev-2026! (the stand is local).
"""
import base64
import hashlib
import http.cookiejar
import json
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

SERVER = os.environ.get("STROPPY_SEED_SERVER", "http://localhost:18347")
KRATOS_ADMIN = os.environ.get("STROPPY_SEED_KRATOS_ADMIN", "http://localhost:4434")
EMAIL = "dev@stroppy.local"
PASSWORD = "Stroppy-dev-2026!"
NAME = "Dev"
TENANT = "acme"
CI_NAME = "stand-seed"
REPO = os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", ".."))


def call(method, url, body=None, token=None, headers=None, opener=None):
    data = json.dumps(body).encode() if body is not None else None
    request = urllib.request.Request(url, data=data, method=method)
    request.add_header("Accept", "application/json")
    if data is not None:
        request.add_header("Content-Type", "application/json")
    if token:
        request.add_header("Authorization", "Bearer " + token)
    for key, value in (headers or {}).items():
        request.add_header(key, value)
    try:
        with (opener.open if opener else urllib.request.urlopen)(request, timeout=120) as response:
            raw = response.read()
            return response.status, (json.loads(raw) if raw else None)
    except urllib.error.HTTPError as error:
        raw = error.read().decode(errors="replace")
        try:
            return error.code, json.loads(raw)
        except ValueError:
            return error.code, raw


def must(what, result, *ok):
    status, body = result
    if status not in ok:
        print(f"FAIL {what}: {status} {json.dumps(body)[:400] if body is not None else ''}")
        sys.exit(1)
    return body


# 1. The identity, with a verified address and the password.
def identity():
    identities = must("list identities", call("GET", f"{KRATOS_ADMIN}/admin/identities"), 200)
    existing = next((i for i in identities if i.get("traits", {}).get("email") == EMAIL), None)
    payload = {
        "schema_id": "default",
        "traits": {"email": EMAIL, "name": NAME},
        "credentials": {"password": {"config": {"password": PASSWORD}}},
        "verifiable_addresses": [{"via": "email", "value": EMAIL, "verified": True}],
    }
    if existing is None:
        body = must("create identity", call("POST", f"{KRATOS_ADMIN}/admin/identities", payload), 201)
        print(f"identity {EMAIL} created")
        return body["id"], False
    body = must("update identity", call("PUT", f"{KRATOS_ADMIN}/admin/identities/{existing['id']}", payload), 200)
    verified = any(a.get("verified") for a in body.get("verifiable_addresses", []))
    print(f"identity {EMAIL} updated (password; address {'verified' if verified else 'unverified'})")
    return body["id"], verified


# 1b. The verified address: Kratos's admin API leaves `verified` to the
#     verification flow, so the seed drives it as a user would — the code
#     Kratos mails (Mailpit on the stand) is read back and submitted.
def verify_address():
    jar = http.cookiejar.CookieJar()
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    flow = must("verification flow", call("GET", f"{SERVER}/v1/self-service/verification/browser", opener=opener), 200)
    action = urllib.parse.urljoin(SERVER, urllib.parse.urlsplit(flow["ui"]["action"]).path) + "?flow=" + flow["id"]
    csrf = next(n["attributes"]["value"] for n in flow["ui"]["nodes"] if n["attributes"].get("name") == "csrf_token")
    for cookie in jar:
        cookie.secure = False
    must(
        "verification code request",
        call("POST", action, {"method": "code", "email": EMAIL, "csrf_token": csrf}, opener=opener),
        200,
    )
    mailpit = os.environ.get("STROPPY_SEED_MAILPIT", "http://localhost:8035")
    message = None
    for _ in range(10):
        listing = must("mailpit search", call("GET", f"{mailpit}/api/v1/search?query=to:{EMAIL}"), 200)
        messages = listing.get("messages", [])
        message = messages[0]["ID"] if messages else None
        if message:
            break
        time.sleep(1)
    if not message:
        print("FAIL mailpit: no verification mail arrived")
        sys.exit(1)
    body = must("mailpit message", call("GET", f"{mailpit}/api/v1/message/{message}"), 200)
    code = re.search(r"\b(\d{6})\b", (body.get("Text") or "") + (body.get("HTML") or ""))
    if not code:
        print("FAIL mailpit: no code in the verification mail")
        sys.exit(1)
    result = must(
        "verification code submit",
        call("POST", action, {"method": "code", "email": EMAIL, "code": code.group(1), "csrf_token": csrf}, opener=opener),
        200,
    )
    if result.get("state") != "passed_challenge":
        print(f"FAIL verification: state {result.get('state')}")
        sys.exit(1)
    print(f"address {EMAIL} verified")


# 2. The browser login flow, as the SPA drives it: the CSRF cookie of the
#    flow, the form, the session cookie, then the stroppy token.
def sign_in():
    jar = http.cookiejar.CookieJar()
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    flow = must("login flow", call("GET", f"{SERVER}/v1/self-service/login/browser", opener=opener), 200)
    # The CSRF cookie is marked Secure; on the plain-http stand curl and
    # browsers still send it to localhost, Python's jar would not.
    for cookie in jar:
        cookie.secure = False
    action = flow["ui"]["action"]
    parsed = urllib.parse.urlsplit(action)
    action = SERVER + parsed.path + ("?" + parsed.query if parsed.query else "")
    csrf = next(n["attributes"]["value"] for n in flow["ui"]["nodes"] if n["attributes"].get("name") == "csrf_token")
    must(
        "login submit",
        call("POST", action, {"method": "password", "identifier": EMAIL, "password": PASSWORD, "csrf_token": csrf}, opener=opener),
        200,
    )
    # The session cookie arrives marked Secure too.
    for cookie in jar:
        cookie.secure = False
    who = must("whoami", call("GET", f"{SERVER}/v1/sessions/whoami?tokenize_as=stroppy", opener=opener), 200)
    if not who.get("tokenized"):
        print("FAIL whoami: no stroppy token (is the tokenizer template deployed?)")
        sys.exit(1)
    return who["tokenized"]


def files_of(directory):
    files = {}
    for root, _, names in os.walk(directory):
        for name in names:
            full = os.path.join(root, name)
            rel = os.path.relpath(full, directory).replace(os.sep, "/")
            with open(full, "rb") as handle:
                content = handle.read()
            files[rel] = {"sha256": hashlib.sha256(content).hexdigest(), "content": base64.b64encode(content).decode()}
    return files


def publish(name, directory, door, token):
    status, body = call("POST", door, {"name": name, "files": files_of(directory)}, token)
    problem = body if isinstance(body, dict) else {}
    if status == 409 and problem.get("reason") == "pack_already_published":
        # A version is immutable: the fixture's version is already there.
        print(f"{name} already published ({problem.get('detail', '')})")
        return
    if status != 200 or not problem.get("ok"):
        print(f"FAIL publish {name}: {status} {json.dumps(body)[:600]}")
        sys.exit(1)
    print(f"published {name} as {body.get('address', name)}")


def shipped():
    """The directories of the shipped packages and tests by name, each after
    those it is built of."""
    found = {}
    for base, marker in (("packs/stroppy", "pack.star"), ("tests", "test.star")):
        for name in sorted(os.listdir(os.path.join(REPO, base))):
            directory = os.path.join(REPO, base, name)
            if os.path.exists(os.path.join(directory, marker)):
                found[name.split("@")[0]] = directory
    ordered = {}

    def take(name):
        if name in ordered or name not in found:
            return
        for file in sorted(os.listdir(found[name])):
            if file.endswith(".star"):
                with open(os.path.join(found[name], file), encoding="utf-8") as source:
                    for needed in re.findall(r'"stroppy/([a-z0-9-]+)@v\d+"', source.read()):
                        if needed != name:
                            take(needed)
        ordered[name] = found[name]

    for name in found:
        take(name)
    return ordered


def main():
    must("health", call("GET", f"{SERVER}/api/v1/public/health"), 200)
    user_id, verified = identity()
    if not verified:
        verify_address()
    jwt = sign_in()
    me = must("me", call("GET", f"{SERVER}/api/v1/me", None, jwt), 200)
    if me.get("id") != user_id:
        print(f"FAIL me: {json.dumps(me)[:300]}")
        sys.exit(1)
    if not me.get("is_platform_admin"):
        print("FAIL me: not a platform admin (STROPPY_ADMIN_EMAILS on the stand must name " + EMAIL + ")")
        sys.exit(1)
    print(f"signed in as {EMAIL} (platform admin)")

    # 3. The tenant `acme`, owned by the identity.
    membership = next((m for m in me.get("tenants", []) if m["tenant"]["slug"] == TENANT), None)
    if membership is None:
        status, tenant = call("GET", f"{SERVER}/api/v1/admin/tenants/{TENANT}", None, jwt)
        if status == 200:
            must("assign owner", call("POST", f"{SERVER}/api/v1/admin/tenants/{TENANT}:assign-owner", {"user_id": user_id}, jwt), 200)
            print(f"tenant {TENANT} handed over to {EMAIL}")
        else:
            must("create tenant", call("POST", f"{SERVER}/api/v1/tenants", {"name": "Acme", "slug": TENANT}, jwt), 201, 200)
            print(f"tenant {TENANT} created")

    # 4. A CI token for the shared scope, minted once.
    tokens = must("list ci tokens", call("GET", f"{SERVER}/api/v1/admin/ci-tokens", None, jwt), 200)
    tokens = tokens.get("data", tokens) if isinstance(tokens, dict) else tokens
    for token in tokens:
        if token.get("name") == CI_NAME and not token.get("revoked_at"):
            must("revoke stale ci token", call("POST", f"{SERVER}/api/v1/admin/ci-tokens/{token['id']}:revoke", None, jwt), 200, 204)
    minted = must("mint ci token", call("POST", f"{SERVER}/api/v1/admin/ci-tokens", {"name": CI_NAME}, jwt), 201, 200)
    ci = minted if "secret" in minted else minted.get("token", minted)
    ci_token = ci["secret"]

    admin_door = f"{SERVER}/api/v1/admin/packs:publish"
    tenant_door = f"{SERVER}/api/v1/t/{TENANT}/packs:publish"
    for name, directory in shipped().items():
        publish(f"stroppy/{name}", directory, admin_door, ci_token)
    publish(f"{TENANT}/s3-compat", os.path.join(REPO, "tests/testdata/s3-compat"), tenant_door, jwt)

    print()
    print(f"Sign in: {SERVER} -> {EMAIL} / {PASSWORD}")
    print(f"Tests: {SERVER}/t/{TENANT}/tests")
    print(f"Packages: {SERVER}/t/{TENANT}/packs")
    for owner, name in ((TENANT, "s3-compat"), ("stroppy", "tpcc-server"), ("stroppy", "postgres")):
        print(f"Editor ({owner}/{name}): {SERVER}/t/{TENANT}/packs/edit?owner={owner}&name={name}")


if __name__ == "__main__":
    main()
