"""Local-only SMTP/Chromium smoke: disposable DB, self-signed trust and no mail relay."""
import argparse
import base64
import contextlib
import email
from email.policy import default
import json
import os
from pathlib import Path
import re
import secrets
import socketserver
import ssl
import subprocess
import sys
import tempfile
import threading
import time
from http.cookiejar import CookieJar
from urllib.parse import urlencode, urlsplit
from urllib.error import HTTPError
from urllib.request import build_opener, ProxyHandler, Request, HTTPCookieProcessor

from playwright.sync_api import expect, sync_playwright
expect.set_options(timeout=30000)
CODE = re.compile(r"(?<![A-Z0-9])[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{4}-[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{4}(?![A-Z0-9])")
ENVELOPE = re.compile(br"RCPT TO:<([^>]+)>", re.I)
USER = "mail-test@example.invalid"
BEFORE = "first-verify@example.invalid"
AFTER = "changed-verify@example.invalid"
INVITEE = "invite-retry@example.invalid"


class SMTPHandler(socketserver.BaseRequestHandler):
    def handle(self):
        s = self.request
        s.settimeout(20)
        r = s.makefile("rb", buffering=0)
        secure = authenticated = False
        recipient = None

        def reply(value):
            s.sendall(value + b"\r\n")

        reply(b"220 smtp-fixture")
        try:
            while True:
                line = r.readline(4096)
                if not line:
                    return
                raw = line.strip()
                command = raw.upper()
                if command.startswith(b"EHLO"):
                    reply(b"250-fixture\r\n250 AUTH PLAIN" if secure else b"250-fixture\r\n250 STARTTLS")
                elif command == b"STARTTLS" and not secure:
                    reply(b"220 ready")
                    r.close()
                    s = self.server.ssl_context.wrap_socket(s, server_side=True)
                    r = s.makefile("rb", buffering=0)
                    secure = True
                elif command.startswith(b"AUTH PLAIN ") and secure:
                    wanted = b"\0" + USER.encode() + b"\0" + self.server.fixture_key.encode()
                    if secrets.compare_digest(base64.b64decode(raw.split()[-1]), wanted):
                        authenticated = True
                        reply(b"235 accepted")
                    else:
                        reply(b"535 invalid test identity")
                elif command.startswith(b"MAIL FROM:") and authenticated:
                    if command != b"MAIL FROM:<MAIL-TEST@EXAMPLE.INVALID>":
                        reply(b"550 invalid test sender")
                    else:
                        reply(b"250 sender")
                elif command.startswith(b"RCPT TO:") and authenticated:
                    found = ENVELOPE.fullmatch(raw)
                    if not found or found[1].decode() not in {BEFORE, AFTER, INVITEE}:
                        reply(b"550 only fixed example.invalid recipients allowed")
                    else:
                        recipient = found[1].decode()
                        reply(b"250 recipient")
                elif command == b"DATA" and secure and authenticated and recipient:
                    reply(b"354 end with dot")
                    rows = []
                    for _ in range(2500):
                        data = r.readline(8192)
                        if not data or data == b".\r\n":
                            break
                        rows.append(data[1:] if data.startswith(b"..") else data)
                    with self.server.lock:
                        self.server.attempted.append(recipient)
                        fail = recipient == INVITEE and self.server.attempted.count(INVITEE) == 1
                        if not fail:
                            msg = email.message_from_bytes(b"".join(rows), policy=default)
                            body = msg.get_body(preferencelist=("plain",))
                            if body is None:
                                reply(b"554 no text body")
                                continue
                            self.server.messages.append((recipient, body.get_content(), s.version()))
                    reply(b"451 simulated temporary queue issue" if fail else b"250 stored in fixture only")
                elif command in {b"QUIT", b"RSET"}:
                    reply(b"221 done" if command == b"QUIT" else b"250 reset")
                    if command == b"QUIT":
                        return
                    recipient = None
                else:
                    reply(b"503 sequence not allowed")
        except (OSError, ssl.SSLError, ValueError):
            self.server.errors += 1
        finally:
            r.close()
            s.close()


class SMTPFixture(socketserver.ThreadingTCPServer):
    daemon_threads = True

    def __init__(self, root):
        cert, key = root / "fixture.crt", root / "fixture.key"
        subprocess.run([
            "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
            "-subj", "/CN=localhost", "-addext", "subjectAltName=DNS:localhost",
            "-keyout", key, "-out", cert,
        ], check=True, capture_output=True)
        self.certificate = cert
        self.fixture_key = secrets.token_urlsafe(32)
        self.ssl_context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        self.ssl_context.minimum_version = ssl.TLSVersion.TLSv1_2
        self.ssl_context.load_cert_chain(cert, key)
        self.lock = threading.Lock()
        self.messages = []
        self.attempted = []
        self.errors = 0
        super().__init__(("127.0.0.1", 0), SMTPHandler)

    def code(self, recipient):
        with self.lock:
            bodies = [message for addr, message, _ in self.messages if addr == recipient and CODE.search(message)]
        assert len(bodies) == 1, f"expected exactly one code message in fixture, got {len(bodies)}"
        return CODE.search(bodies[0])[0]

    def invite(self):
        with self.lock:
            assert self.attempted.count(INVITEE) == 2
            bodies = [message for addr, message, _ in self.messages if addr == INVITEE]
            assert len(bodies) == 1
        found = re.search(r"http://localhost:[0-9]+/-/accept/[^\s<>]+", bodies[0])
        assert found, "mail-body did not contain a local invite link"
        return found[0]


def query(env, sql):
    return subprocess.check_output(["psql", "-X", "-qAt", "-v", "ON_ERROR_STOP=1", env["DATABASE_URL"], "-c", sql], env=env, text=True).strip()


def browser_context(browser, base):
    c = browser.new_context(base_url=base, locale="zh-CN", service_workers="block")
    c.set_default_timeout(30000)
    port = urlsplit(base).port
    local_base = rf"http://(?:localhost|127\.0\.0\.1|media\.localhost):{port}(?:/|$)"
    c.route(re.compile(rf"^(?!{local_base})https?://", re.I), lambda route: route.abort())
    return c


def login(page, name, password, destination):
    page.goto("/-/login?to=" + destination, wait_until="commit")
    page.locator("#id_username").fill(name)
    page.locator("#id_password").fill(password)
    page.locator(".auth-column button[type=submit]").click()
    expect(page).to_have_url(re.compile(re.escape(destination) + r"$"))


def verify(page, code):
    page.locator("#id_email_code").fill(code)
    with page.expect_response(lambda r: urlsplit(r.url).path == "/-/email/verify-code" and r.request.method == "POST") as event:
        page.locator("form[data-email-challenge] button:not([formaction])").click()
    response = event.value
    assert response.ok and response.headers.get("cache-control") == "no-store", "verification response not accepted"


def exercise(browser, base, env, smtp, admin_password, original=False):
    name = "mail-smoke-user"
    passphrase = secrets.token_urlsafe(27) + "#G7"
    with browser_context(browser, base) as signup:
        page = signup.new_page()
        signup_response = page.goto("/-/signup", wait_until="commit")
        policy = signup_response.headers.get("referrer-policy")
        assert policy == ("no-referrer" if original else "same-origin")
        cookie = next(c["value"] for c in signup.cookies() if c["name"] == "magnetar_csrftoken")
        for foreign in ("null", "https://foreign.example.invalid"):
            rejected = page.request.post("/-/signup", headers={"Origin": foreign}, form={"csrfmiddlewaretoken": cookie})
            assert rejected.status == 403, "nonlocal Origin was not denied"
        page.locator("#id_username").fill(name)
        page.locator("#id_email").fill(BEFORE)
        page.locator("#id_password").fill(passphrase)
        page.locator("#id_password_confirm").fill(passphrase)
        with page.expect_response(lambda r: urlsplit(r.url).path == "/-/signup" and r.request.method == "POST") as signup_post:
            page.locator("#signup-form button[type=submit]").click()
        result = signup_post.value
        origin = result.request.header_value("origin")
        if original:
            assert result.status == 403 and origin == "null", "original refusal was not reproduced"
            print("CONFIRMED original Chromium POST sends null Origin and receives 403 under no-referrer", flush=True)
            return
        assert origin == base and result.status == 200, "first-party signup form origin rejected"
        expect(page.locator("#id_email_code")).to_be_visible()
        assert query(env, "SELECT email_verified_at IS NULL FROM web_user WHERE username='mail-smoke-user'") == "t"
        verify(page, smtp.code(BEFORE))
        expect(page.locator("#id_email_code")).to_have_count(0)
        assert query(env, "SELECT email_verified_at IS NOT NULL FROM web_user WHERE username='mail-smoke-user'") == "t"
        print("PASS: register, deliver code via authenticated STARTTLS, verify and persist", flush=True)

    with browser_context(browser, base) as member:
        page = member.new_page()
        login(page, BEFORE.upper(), passphrase, "/-/profile/edit?tab=email")
        print("PASS: verified-email login (case-insensitive)", flush=True)
        page.locator("#id_email").fill(AFTER)
        page.locator("#id_email_password").fill(passphrase)
        page.locator('form[action="/-/profile/email"] button[type=submit]').click()
        expect(page.locator("#id_email_code")).to_be_visible()
        assert query(env, "SELECT email || ':' || pending_email FROM web_user WHERE username='mail-smoke-user'") == BEFORE + ":" + AFTER
        verify(page, smtp.code(AFTER))
        expect(page.locator("#id_email")).to_have_value(AFTER)
        assert query(env, "SELECT email || ':' || (email_verified_at IS NOT NULL)::text || ':' || pending_email FROM web_user WHERE username='mail-smoke-user'") == AFTER + ":true:"
        with browser_context(browser, base) as relog:
            login(relog.new_page(), AFTER, passphrase, "/-/profile/edit?tab=email")
        print("PASS: password-backed email change, code confirmation and new-address login", flush=True)

    with browser_context(browser, base) as admin:
        page = admin.new_page()
        login(page, "wikiadmin", admin_password, "/-/console/invites?mode=mail")
        expect(page.locator("#invite-mode")).to_have_value("mail")
        page.locator("#invite-email").fill(INVITEE)
        with page.expect_response(lambda r: urlsplit(r.url).path == "/pw-api/console/invites/create") as creation:
            page.locator('main form button[type=submit]').click()
        assert creation.value.status == 502, "temporary fixture rejection not surfaced"
        row = page.locator("tr").filter(has_text=INVITEE)
        page.once("dialog", lambda d: d.accept())
        # Locate the small resend control rather than relying on its label translation.
        with page.expect_response(lambda r: urlsplit(r.url).path == "/pw-api/console/invites/resend") as resend:
            row.get_by_role("button", name="重新发送", exact=True).click()
        assert resend.value.ok and resend.value.json().get("sent") and "url" not in resend.value.json()
        with browser_context(browser, base) as guest:
            p = guest.new_page()
            invitation = p.goto(smtp.invite(), wait_until="commit")
            assert invitation.headers.get("referrer-policy") == "same-origin"
            expect(p.locator('input[name=password]')).to_be_visible()
            probe_url = "http://127.0.0.1:" + str(urlsplit(base).port) + "/no-referrer-probe"
            with p.expect_request(probe_url) as check:
                p.evaluate("url => { void fetch(url, {mode: 'no-cors'}); }", probe_url)
            assert not check.value.header_value("referer"), "external origin received invitation path"
            password = secrets.token_urlsafe(27) + "#X8"
            p.locator("#id_username").fill("mail-invite-accepted")
            p.locator("#id_password").fill(password)
            p.locator("#id_password2").fill(password)
            with p.expect_response(lambda r: "/-/accept/" in urlsplit(r.url).path and r.request.method == "POST") as accept_post:
                p.locator(".auth-column button[type=submit]").click()
            assert accept_post.value.status == 302 and accept_post.value.request.header_value("origin") == base
            assert query(env, "SELECT is_active FROM web_user WHERE username='mail-invite-accepted'") == "t"
            print("PASS: guest submitted invitation form, no cross-origin Referer, account became active", flush=True)
        print("PASS: SMTP 451 surfaces as delivery failure; retry sends once and invite opens for guest", flush=True)



def exercise_http(base, env, smtp, admin_password):
    def start():
        jar = CookieJar()
        client = build_opener(ProxyHandler({}), HTTPCookieProcessor(jar))

        def request(path, data=None, as_json=False, accept_json=False):
            headers = {"Accept": "application/json" if accept_json or as_json else "text/html"}
            payload = None
            if data is not None:
                csrf = next(c.value for c in jar if c.name == "magnetar_csrftoken")
                headers.update({"Origin": base, "X-CSRFToken": csrf})
                if as_json:
                    headers["Content-Type"] = "application/json"
                    payload = json.dumps(data).encode()
                else:
                    headers["Content-Type"] = "application/x-www-form-urlencoded"
                    payload = urlencode({**data, "csrfmiddlewaretoken": csrf}).encode()
            try:
                response = client.open(Request(base + path, data=payload, headers=headers), timeout=20)
            except HTTPError as e:
                response = e
            with response:
                return response.status, response.read().decode(), response.headers, response.url
        return request

    def challenge(body):
        match = re.search(r'name="email_challenge"[^>]+value="([A-Za-z0-9_-]{22})"', body)
        assert match, "email challenge field not rendered"
        return match[1]

    def confirm(request, handle, code):
        status, body, headers, _ = request("/-/email/verify-code", {"email_challenge": handle, "email_code": code}, accept_json=True)
        assert status == 200 and json.loads(body).get("ok") and headers["Cache-Control"] == "no-store", "verification failed"

    def login_as(name, password, dest):
        request = start()
        path = "/-/login?to=" + dest
        request(path)
        assert request(path, {"username": name, "password": password})[3] == base + dest, "login did not redirect to its destination"
        return request

    name = "mail-smoke-user"
    password = secrets.token_urlsafe(27) + "#G7"
    reg = start()
    reg("/-/signup")
    _, body, _, _ = reg("/-/signup", {"username": name, "email": BEFORE, "password": password, "password_confirm": password})
    assert query(env, "SELECT email_verified_at IS NULL FROM web_user WHERE username='mail-smoke-user'") == "t"
    confirm(reg, challenge(body), smtp.code(BEFORE))
    assert query(env, "SELECT email_verified_at IS NOT NULL FROM web_user WHERE username='mail-smoke-user'") == "t"
    print("PASS HTTP: register, deliver code via authenticated STARTTLS, verify and persist", flush=True)
    member = login_as(BEFORE.upper(), password, "/-/profile/edit?tab=email")
    print("PASS HTTP: verified-email login (case-insensitive)", flush=True)
    _, body, _, _ = member("/-/profile/email", {"email": AFTER, "password": password})
    assert query(env, "SELECT email || ':' || pending_email FROM web_user WHERE username='mail-smoke-user'") == BEFORE + ":" + AFTER
    confirm(member, challenge(body), smtp.code(AFTER))
    login_as(AFTER, password, "/-/profile/edit?tab=email")
    assert query(env, "SELECT email || ':' || (email_verified_at IS NOT NULL)::text || ':' || pending_email FROM web_user WHERE username='mail-smoke-user'") == AFTER + ":true:"
    print("PASS HTTP: password-backed email change, code confirmation and new-address login", flush=True)
    admin = login_as("wikiadmin", admin_password, "/-/console/invites?mode=mail")
    code, _, _, _ = admin("/pw-api/console/invites/create", {"mode": "mail", "email": INVITEE}, as_json=True)
    assert code == 502, "temporary SMTP failure not surfaced"
    rows = json.loads(admin("/pw-api/console/invites/list", accept_json=True)[1])["invites"]
    row = next(r for r in rows if r["email"] == INVITEE)
    assert not row["url"], "email-only credential exposed in directory"
    code, body, _, _ = admin("/pw-api/console/invites/resend", {"id": row["id"]}, as_json=True)
    assert code == 200 and json.loads(body).get("sent") and "url" not in json.loads(body)
    code, body, _, _ = start()(urlsplit(smtp.invite()).path)
    assert code == 200 and 'name="password"' in body
    print("PASS HTTP: SMTP 451 surfaces as delivery failure; retry sends once and invite opens for guest", flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--sidecar", type=Path, required=True)
    parser.add_argument("--chromium", type=Path)
    parser.add_argument("--http-only", action="store_true")
    parser.add_argument("--proof-original", action="store_true")
    args = parser.parse_args()
    if not args.http_only and not args.chromium:
        parser.error("--chromium is required unless --http-only")
    sys.path.insert(0, str(args.source.resolve() / "tools/acceptance"))
    from ui import bootstrap, database, server

    binary = args.binary.resolve()
    with tempfile.TemporaryDirectory(prefix='mag-mail-') as tmp:
        root = Path(tmp)
        with database(root) as env, SMTPFixture(root) as smtp:
            thread = threading.Thread(target=smtp.serve_forever, daemon=True)
            thread.start()
            try:
                env = {k:v for k,v in env.items() if not k.startswith(("EMAIL_", "SSL_CERT_"))}
                env["MAGNETAR_FTML_SIDECAR"] = str(args.sidecar.resolve())
                env["SSL_CERT_FILE"] = str(smtp.certificate)
                env["SSL_CERT_DIR"] = str(root)
                admin_password = secrets.token_urlsafe(27) + "#Q4"
                bootstrap(binary, root, env, admin_password)
                query(env, "UPDATE web_site SET email_policy='at_signup' WHERE slug='wikit'")
                secret_file = root / "smtp-secret"
                secret_file.write_text(smtp.fixture_key + "\n")
                secret_file.chmod(0o600)
                config = root / "wiki" / "magnetar.toml"
                config.write_text(f"""[mail]
engine = "smtp"
host = "localhost"
port = {smtp.server_address[1]}
username = "{USER}"
password_file = {json.dumps(str(secret_file))}
use_tls = true
implicit_tls = false
from = "{USER}"
""")
                out = subprocess.check_output([binary, "mail", "check", "-data-dir", root / "wiki"], env=env, text=True)
                assert "configured with TLS" in out and not smtp.attempted and smtp.fixture_key not in out
                print("PASS: mail check parses secret-file/TLS config without dialing", flush=True)
                with server(binary, root, env) as base:
                    with build_opener(ProxyHandler({})).open(base + "/-/signup", timeout=20) as form:
                        assert form.status == 200 and b'id_email' in form.read(), "local signup form not served"
                    print("PASS: combined server serves registration form on loopback", flush=True)
                    if args.http_only:
                        exercise_http(base, env, smtp, admin_password)
                    else:
                        with sync_playwright() as pw, contextlib.closing(pw.chromium.launch(executable_path=str(args.chromium.resolve()))) as browser:
                            exercise(browser, base, env, smtp, admin_password, original=args.proof_original)
                assert not smtp.errors and all(version in {"TLSv1.2", "TLSv1.3"} for _, _, version in smtp.messages)
                print("PASS: actual TLS for all delivered messages; no external mail/network destinations", flush=True)
            finally:
                smtp.shutdown()
                thread.join(timeout=5)


if __name__ == "__main__":
    main()
