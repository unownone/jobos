#!/usr/bin/env python3
"""Browser check for the OAuth consent X-CSRF failure.

A signed-in admin is sent from another site to GET /oauth/authorize.
hub_csrf is SameSite=Strict, so that navigation does not send it.
Approve is a normal form POST: the browser cannot add an X-CSRF header.

The click must leave /oauth/authorize with an authorization code.
The old failure was a document that said {"detail":"missing or invalid X-CSRF"}.

Requires Google Chrome and Playwright. Uses the system Chrome channel so
Playwright does not download a browser.

  uv venv venv
  uv pip install --python venv/bin/python playwright
  venv/bin/python scripts/oauth_consent_browser.py
"""

from __future__ import annotations

import base64
import hashlib
import html
import http.server
import json
import os
import socket
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parents[1]
SERVER = ROOT / "server"


def free_port(host: str) -> int:
    with socket.socket() as sock:
        sock.bind((host, 0))
        return sock.getsockname()[1]


def wait_health(base: str, proc: subprocess.Popen[bytes]) -> None:
    deadline = time.time() + 30
    last = ""
    while time.time() < deadline:
        if proc.poll() is not None:
            raise SystemExit(f"hub exited {proc.returncode}: {last}")
        try:
            with urllib.request.urlopen(base + "/health", timeout=1) as res:
                if res.status == 200:
                    return
        except (urllib.error.URLError, TimeoutError) as exc:
            last = str(exc)
        time.sleep(0.2)
    raise SystemExit(f"hub did not become healthy: {last}")


def post_json(url: str, payload: dict) -> tuple[int, dict, list[str]]:
    data = json.dumps(payload).encode()
    req = urllib.request.Request(url, data=data, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req) as res:
        body = json.loads(res.read().decode() or "{}")
        cookies = res.headers.get_all("Set-Cookie") or []
        return res.status, body, cookies


def parse_cookie(raw: str, domain: str) -> dict:
    parts = [part.strip() for part in raw.split(";")]
    name, value = parts[0].split("=", 1)
    cookie = {
        "name": name,
        "value": value,
        "domain": domain,
        "path": "/",
        "httpOnly": False,
        "secure": False,
        "sameSite": "Lax",
    }
    for part in parts[1:]:
        key, _, val = part.partition("=")
        key = key.strip().lower()
        if key == "path" and val:
            cookie["path"] = val
        elif key == "httponly":
            cookie["httpOnly"] = True
        elif key == "secure":
            cookie["secure"] = True
        elif key == "samesite" and val:
            cookie["sameSite"] = val.strip().capitalize()
    return cookie


def pkce_challenge(verifier: str) -> str:
    digest = hashlib.sha256(verifier.encode()).digest()
    return base64.urlsafe_b64encode(digest).decode().rstrip("=")


class QuietHandler(http.server.BaseHTTPRequestHandler):
    def log_message(self, fmt: str, *args) -> None:
        return


class BridgeHandler(QuietHandler):
    target = ""

    def do_GET(self) -> None:
        body = (
            "<!doctype html><title>bridge</title>"
            f'<a id="go" href="{html.escape(self.target, quote=True)}">Connect</a>'
        ).encode()
        self.send_response(200)
        self.send_header("Content-Type", "text/html; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


class CallbackHandler(QuietHandler):
    seen: dict[str, str] = {}

    def do_GET(self) -> None:
        parsed = urllib.parse.urlparse(self.path)
        query = dict(urllib.parse.parse_qsl(parsed.query))
        if query.get("code") or query.get("error"):
            CallbackHandler.seen = query
        body = b"connected"
        self.send_response(200)
        self.send_header("Content-Type", "text/plain; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def serve(host: str, handler: type[http.server.BaseHTTPRequestHandler]) -> tuple[http.server.ThreadingHTTPServer, int]:
    httpd = http.server.ThreadingHTTPServer((host, 0), handler)
    port = httpd.server_address[1]
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    return httpd, port


def start_hub(port: int) -> subprocess.Popen[bytes]:
    binary = os.environ.get("HUB_BIN", "/tmp/jobos-hub")
    if not os.path.exists(binary):
        subprocess.run(["go", "build", "-o", binary, "./cmd/hub"], cwd=SERVER, check=True)
    env = os.environ.copy()
    for key in ("DATABASE_URL", "REDIS_URL", "HUB_PLUGINS", "PORT", "BOARD_PORT", "BOARD_HOST"):
        env.pop(key, None)
    env.update(
        {
            "HUB_ADDR": f"127.0.0.1:{port}",
            "BLOB_DRIVER": "memory",
            "CACHE_DRIVER": "memory",
            "OTEL_LOGS_EXPORTER": "none",
            "OTEL_TRACES_EXPORTER": "none",
            "OTEL_METRICS_EXPORTER": "none",
        }
    )
    log = open("/tmp/jobos-hub-browser.log", "wb")
    return subprocess.Popen([binary], cwd=SERVER, env=env, stdout=log, stderr=subprocess.STDOUT)


def main() -> int:
    hub_port = free_port("127.0.0.1")
    hub = start_hub(hub_port)
    bridge = callback = None
    try:
        base = f"http://127.0.0.1:{hub_port}"
        wait_health(base, hub)
        status, _body, set_cookies = post_json(
            base + "/api/auth/signup", {"username": "ada", "password": "long-enough"}
        )
        if status != 200:
            raise SystemExit(f"signup {status}")
        cookies = [parse_cookie(raw, "127.0.0.1") for raw in set_cookies]
        names = {ck["name"] for ck in cookies}
        if names != {"hub_session", "hub_csrf"} and not {"hub_session", "hub_csrf"} <= names:
            raise SystemExit(f"signup cookies {names}")

        callback, cb_port = serve("127.0.0.1", CallbackHandler)
        redirect = f"http://127.0.0.1:{cb_port}/callback"
        status, registered, _ = post_json(
            base + "/oauth/register",
            {
                "client_name": "Cursor",
                "redirect_uris": [redirect],
                "token_endpoint_auth_method": "none",
            },
        )
        if status != 201:
            raise SystemExit(f"register {status} {registered}")
        verifier = "a" * 64
        query = urllib.parse.urlencode(
            {
                "client_id": registered["client_id"],
                "redirect_uri": redirect,
                "response_type": "code",
                "code_challenge": pkce_challenge(verifier),
                "code_challenge_method": "S256",
                "state": "st",
                "scope": "jobos",
            }
        )
        BridgeHandler.target = f"{base}/oauth/authorize?{query}"
        bridge, bridge_port = serve("localhost", BridgeHandler)

        traffic: list = []
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(
                channel="chrome",
                headless=True,
                args=["--no-sandbox", "--disable-dev-shm-usage"],
            )
            context = browser.new_context()
            context.add_cookies(cookies)
            page = context.new_page()
            notes: list[str] = []
            page.on("console", lambda msg: notes.append(f"console {msg.type}: {msg.text}"))
            page.on("request", lambda req: traffic.append(req) if "/oauth/authorize" in req.url else None)
            page.goto(f"http://localhost:{bridge_port}/")
            page.click("#go")
            page.wait_for_selector('button[value="approve"]', timeout=10000)
            get_cookie = ""
            for req in traffic:
                if req.method == "GET":
                    get_cookie = req.all_headers().get("cookie", "")
            if "hub_session=" not in get_cookie:
                raise SystemExit(f"cross-site GET dropped the session cookie: {get_cookie!r}")
            if "hub_csrf=" in get_cookie:
                raise SystemExit(f"cross-site GET sent SameSite=Strict hub_csrf: {get_cookie!r}")
            page.locator('button[value="approve"]').click()
            try:
                page.wait_for_url(f"http://127.0.0.1:{cb_port}/callback**", timeout=10000)
            except Exception:
                methods = [(req.method, req.url.split("?", 1)[0]) for req in traffic]
                origin = page.evaluate("() => ({origin: location.origin, action: document.forms[0].action})")
                raise SystemExit(
                    "approve did not reach the callback\n"
                    f"url={page.url}\n"
                    f"origin={origin}\n"
                    f"traffic={methods}\n"
                    f"notes={notes}\n"
                    f"page={page.content()[:400]}"
                )
            post = next(req for req in traffic if req.method == "POST")
            post_headers = post.all_headers()
            post_status = post.response().status if post.response() else 0
            post_body = post.post_data or ""
            final_url = page.url
            final_notes = list(notes)
            browser.close()

        if post_status != 302:
            raise SystemExit(f"consent POST status {post_status} body {post_body!r}")
        if post_headers.get("x-csrf"):
            raise SystemExit("browser form sent X-CSRF; this check is no longer the real form")
        if "_csrf=" not in post_body:
            raise SystemExit(f"form body missing _csrf: {post_body!r}")
        if CallbackHandler.seen.get("state") != "st" or not CallbackHandler.seen.get("code"):
            raise SystemExit(f"callback {CallbackHandler.seen} url={final_url} notes={final_notes}")
        print("oauth consent approve redirected with a code; cross-site GET withheld hub_csrf")
        return 0
    finally:
        if bridge is not None:
            bridge.shutdown()
        if callback is not None:
            callback.shutdown()
        hub.terminate()
        try:
            hub.wait(timeout=5)
        except subprocess.TimeoutExpired:
            hub.kill()


if __name__ == "__main__":
    try:
        sys.exit(main())
    except SystemExit:
        raise
    except Exception as exc:
        print(f"oauth consent browser check failed: {exc}", file=sys.stderr)
        sys.exit(1)
