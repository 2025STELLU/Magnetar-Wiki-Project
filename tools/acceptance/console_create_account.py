"""Create two throwaway accounts through the real console, never on a live wiki."""

import argparse
import os
from pathlib import Path
import secrets
import tempfile

from playwright.sync_api import expect, sync_playwright

from ui import bootstrap, database, server, session


def exercise(page):
    prefix = "/-/console/users/"
    for bot, width in [(False, 1280), (True, 390)]:
        page.set_viewport_size({"width": width, "height": 850})
        nav = page.locator("a[data-console-route][href='" + prefix + ("bot" if bot else "new") + "']")
        menu = page.locator("#console-menu")
        if menu.is_visible() and menu.get_attribute("aria-expanded") == "false":
            menu.click()
        nav.click()
        page.locator("#account-name").fill("p0-smoke-bot" if bot else "p0-smoke-human")
        if not bot:
            for key in ["active", "must_change", "join"]:
                expect(page.locator('input[name=' + key + ']')).to_be_checked()
        page.locator("form button[type=submit]").click()
        receipt = page.locator("#account-receipt")
        expect(receipt).to_be_visible()
        # Never log a credential or put it in an assertion's output.
        assert len(receipt.input_value()) == (43 if bot else 20)
        assert page.evaluate("document.documentElement.scrollWidth === innerWidth")
        page.locator("main a[href='/-/console/users']").click()
        expect(receipt).to_have_count(0)
        page.go_back()
        expect(page.locator("#account-name")).to_be_visible()
        expect(receipt).to_have_count(0)
        print(f"PASS: {width}px {'bot' if bot else 'user'}; receipt removed on return", flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--sidecar", type=Path, help="FTML renderer executable for a nocgo build")
    args = parser.parse_args()
    binary = args.binary.resolve()
    with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw:
        root = Path(tmp)
        with database(root) as env:
            if args.sidecar:
                env["MAGNETAR_FTML_SIDECAR"] = str(args.sidecar.resolve())
            password = secrets.token_urlsafe(24)
            bootstrap(binary, root, env, password)
            with server(binary, root, env) as base:
                browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM_BIN") or os.environ.get("CHROMIUM") or None)
                try:
                    with session(browser, base, password) as page:
                        exercise(page)
                finally:
                    browser.close()


if __name__ == "__main__":
    main()
