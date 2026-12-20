"""Validate signup, legacy profiles and fallback 404 in Chromium on a throwaway wiki."""
import argparse
import os
from pathlib import Path
import secrets
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright
from ui import bootstrap, database, server
from search_navigation import KEYWORD, TITLE, ARTICLE, view
from subsite_isolation import api, login


def exercise(browser, base, output):
    context = browser.new_context(base_url=base, locale="zh-CN",
                                  color_scheme="light", service_workers="block",
                                  viewport={"width": 390, "height": 844})
    local = urlsplit(base)
    context.route("**/*", lambda route: route.continue_()
                  if urlsplit(route.request.url).netloc == local.netloc else route.abort())
    p = context.new_page()
    errors = []
    p.on("pageerror", lambda error: errors.append(str(error)))
    try:
        assert p.goto("/-/signup").status == 200
        form = p.locator("#signup-form")
        expect(form).to_be_visible()
        expect(p.locator("#id_email")).to_be_visible()
        assert form.evaluate("(f) => getComputedStyle(f).backgroundColor") == 'rgb(20, 29, 45)'
        assert p.evaluate("document.documentElement.scrollWidth === innerWidth")
        if output:
            p.screenshot(path=output/"signup-dark-390.png", full_page=True)
        assert p.goto("/-/missing-handoff-fixture").status == 404
        expect(p.locator(".mw-missing-code")).to_have_text("404")
        expect(p.locator('.mw-missing-actions a[href="/search:site"]')).to_be_visible()
        assert p.evaluate("document.documentElement.scrollWidth === innerWidth")
        if output:
            p.screenshot(path=output/"404-390.png", full_page=True)
        response = p.goto("/user:wikiadmin")
        assert response.status == 200 and urlsplit(p.url).path == "/-/users/wikiadmin"
        assert response.request.redirected_from is not None
        assert not errors, errors
        print("PASS dark signup at 390px under light OS; true 404 + search action; old profile redirect", flush=True)
    finally:
        context.close()


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("binary", type=Path)
    ap.add_argument("--sidecar", type=Path, required=True)
    ap.add_argument("--output", type=Path)
    a = ap.parse_args()
    if a.output:
        a.output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as temp, sync_playwright() as pw:
        root = Path(temp)
        with database(root) as env:
            env["MAGNETAR_FTML_SIDECAR"] = str(a.sidecar.resolve())
            password = secrets.token_urlsafe(24)
            bootstrap(a.binary.resolve(), root, env, password)
            with server(a.binary.resolve(), root, env) as base:
                browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM_BIN"))
                try:
                    exercise(browser, base, a.output)
                    author = view(browser, base, 960)
                    try:
                        login(author, base, "wikiadmin", password)
                        api(author, "/pw-api/articles/new", "POST",
                            {"pageId": ARTICLE, "title": TITLE, "source": KEYWORD}, expected=201)
                        api(author, "/pw-api/articles/" + ARTICLE, "PUT",
                            {"pageId": ARTICLE, "title": TITLE, "source": KEYWORD + " revised"})
                    finally:
                        author.context.close()
                    page = view(browser, base, 390, mobile=True)
                    try:
                        page.goto("/search:site")
                        page.locator(".w-search-input").fill(KEYWORD)
                        expect(page.get_by_role("link", name=TITLE, exact=True)).to_be_visible()
                        expect(page.locator(".w-search-result-category")).to_have_text("分类：默认分类")
                        date = page.locator("time.w-search-result-date").first
                        assert "年" in date.get_attribute("title") and date.get_attribute("datetime")
                        assert page.evaluate("document.documentElement.scrollWidth === innerWidth")
                        if a.output:
                            page.screenshot(path=a.output/"search-localized-390.png", full_page=True)
                        print("PASS real FTML search result, Chinese category and date; original article title preserved", flush=True)
                    finally:
                        page.context.close()
                finally:
                    browser.close()


if __name__ == "__main__":
    main()
