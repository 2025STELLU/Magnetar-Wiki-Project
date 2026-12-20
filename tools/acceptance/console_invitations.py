"""Use an isolated Magnetar, PostgreSQL and Chromium; no SMTP server is contacted."""

import argparse
import os
from pathlib import Path
import secrets
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from ui import bootstrap, database, server

expect.set_options(timeout=25000)


def run(browser, p):
    p.goto("/-/console/invites?status=unused", wait_until="domcontentloaded")
    expect(p.locator("#invite-status")).to_have_value("unused")
    expect(p.locator("#invite-mode option[value=mail]")).to_be_disabled()
    p.locator("#invite-email").fill("disposable-invite@example.test")
    p.locator("form button[type=submit]").click()
    receipt = p.locator("code").filter(has_text="/-/accept/")
    expect(receipt).to_have_count(1)
    secret_url = receipt.inner_text()
    fresh = browser.new_context()
    try:
        guest = fresh.new_page()
        guest.goto(secret_url, wait_until="domcontentloaded")
        expect(guest.locator("input[name=password]")).to_be_visible()
        p.once("dialog", lambda d: d.accept())
        p.get_by_role("button", name="撤销").click()
        expect(p.get_by_text("disposable-invite@example.test", exact=True)).to_have_count(0)
        guest.reload(wait_until="domcontentloaded")
        expect(guest.locator("input[name=password]")).to_have_count(0)
    finally:
        fresh.close()
    print("PASS console invite creation; real guest accept form disappears after revoke.", flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--sidecar", type=Path)
    args = parser.parse_args()
    binary = args.binary.resolve()
    with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw:
        root = Path(tmp)
        with database(root) as env:
            if args.sidecar:
                env["MAGNETAR_FTML_SIDECAR"] = str(args.sidecar.resolve())
            pw_local = secrets.token_urlsafe(24)
            bootstrap(binary, root, env, pw_local)
            with server(binary, root, env) as base:
                browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM_BIN") or os.environ.get("CHROMIUM"))
                try:
                    ctx = browser.new_context(base_url=base, locale="zh-CN", service_workers="block")
                    ctx.set_default_timeout(25000)
                    port = urlsplit(base).port

                    def local(route):
                        url = urlsplit(route.request.url)
                        if url.port == port and url.hostname in ("localhost", "127.0.0.1", "media.localhost"):
                            route.continue_()
                        else:
                            route.abort()

                    ctx.route("**/*", local)
                    page = ctx.new_page()
                    page.goto("/-/console", wait_until="domcontentloaded")
                    page.locator("#id_username").fill("wikiadmin")
                    page.locator("#id_password").fill(pw_local)
                    page.locator("#id_password").press("Enter")
                    try:
                        expect(page.locator("#console-main")).to_be_visible()
                        run(browser, page)
                    except Exception:
                        print("Browser route:", urlsplit(page.url).path.split("/accept/", 1)[0], flush=True)
                        raise
                finally:
                    browser.close()


if __name__ == "__main__":
    main()
