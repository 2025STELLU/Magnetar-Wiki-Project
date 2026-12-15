"""Exercise the site search in Chromium with an isolated database and two seeded articles."""

import argparse
from pathlib import Path
import re
import secrets
import tempfile
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect, sync_playwright

from ui import bootstrap, database, server, session

ARTICLE = "nav-search-fixture"
TITLE = "Northern Skies Navigation Fixture"
KEYWORD = "PolarNavigationFixture"
EMBED = "local-search-fixture"


def prepare(browser, base, password):
    with session(browser, base, password) as page:
        for slug, title, body in [
            (ARTICLE, TITLE, KEYWORD + ": a clickable search excerpt"),
            (EMBED, "An independent search module", '[[module search q="Fixture original" tags="fixture-tag" category="_default"]]'),
        ]:
            page.goto(f"/{slug}/edit/true")
            editor = page.locator("#edit-page-textarea")
            page.locator("#edit-page-title").fill(title)
            editor.fill(body)
            with page.expect_navigation(wait_until="domcontentloaded"):
                page.locator("#edit-save-button").click()
            expect(page.locator("#page-title")).to_contain_text(title)
            if slug == ARTICLE:
                expect(page.locator("#page-content")).to_contain_text(KEYWORD)
                # A normal update ensures the fixture has a populated search index,
                # including on installations whose create path does not index yet.
                page.goto(f"/{slug}/edit/true")
                page.locator("#edit-page-textarea").fill(body + "\n\nIndexed revision.")
                with page.expect_navigation(wait_until="domcontentloaded"):
                    page.locator("#edit-save-button").click()
                expect(page.locator("#page-content")).to_contain_text("Indexed revision.")


def view(browser, base, width, mobile=False):
    context = browser.new_context(
        base_url=base,
        locale="zh-CN",
        viewport={"width": width, "height": 844 if mobile else 900},
        is_mobile=mobile,
        has_touch=mobile,
        service_workers="block",
    )
    # Nothing in this test should reach a production instance or external asset.
    def local(route):
        parsed = urlsplit(route.request.url)
        if parsed.hostname in ("localhost", "media.localhost", "127.0.0.1") and parsed.port == urlsplit(base).port:
            route.continue_()
        else:
            route.abort()

    context.route("**/*", local)
    page = context.new_page()
    return page


def query(page):
    return page.locator(".w-search-input")


def parameters(page):
    return parse_qs(urlsplit(page.url).query, keep_blank_values=True)


def goto_search(page, path="/search:site"):
    page.goto(path)
    expect(query(page)).to_be_visible()


def wait_address(page, key, value):
    page.wait_for_function(
        "([key,value]) => new URL(location.href).searchParams.get(key) === value",
        arg=[key, value],
    )


def assert_result(page):
    expect(page.get_by_role("link", name=TITLE, exact=True)).to_be_visible()


def save(page, output, stem):
    if output:
        page.screenshot(path=output / f"{stem}.png", animations="disabled")


def desktop(browser, base, output):
    page = view(browser, base, 1440)
    errors = []
    page.on("pageerror", lambda err: errors.append(str(err)))
    try:
        page.goto("/")
        expect(page.locator('#top-bar a[href="/main"]:visible')).to_have_attribute("aria-current", "page")
        expect(page.locator('#side-bar a[href="/main"]')).to_have_attribute("aria-current", "page")

        top = page.locator("#search-top-box-input")
        top.fill(KEYWORD)
        top.press("Enter")
        expect(page).to_have_url(re.compile(r"/search:site/q/" + KEYWORD + "$"))
        expect(query(page)).to_have_value(KEYWORD)
        expect(page.locator('#top-bar a[href="/search:site"]:visible')).to_have_attribute("aria-current", "page")
        expect(page.locator('#side-bar a[href="/search:site"]')).to_have_attribute("aria-current", "page")
        assert_result(page)

        combined = "多语关键词 /? + #% .."
        goto_search(page, "/search:site/q/old/keep/unchanged?locale=fixture#anchor")
        history_length = page.evaluate("history.length")
        query(page).fill("first edit")
        wait_address(page, "q", "first edit")
        query(page).fill(combined)
        wait_address(page, "q", combined)
        assert page.evaluate("history.length") == history_length
        assert urlsplit(page.url).path == "/search:site/keep/unchanged"
        assert parameters(page)["locale"] == ["fixture"]
        assert urlsplit(page.url).fragment == "anchor"
        page.reload()
        expect(query(page)).to_have_value(combined)
        print("PASS canonical home/search links, legacy top-bar search, safe encoding and replace-only history", flush=True)

        goto_search(page)
        query(page).fill(KEYWORD)
        page.get_by_role("combobox", name="作者", exact=True).fill("wikiadmin")
        page.get_by_role("combobox", name=re.compile("^标签")).fill("-unrelated")
        page.get_by_role("combobox", name="分类", exact=True).fill("_default")
        page.get_by_label("起始日期").fill("2000-01-01")
        page.get_by_label("结束日期").fill("2099-12-31")
        wait_address(page, "dateto", "2099-12-31")
        assert parameters(page) == {
            "q": [KEYWORD], "author": ["wikiadmin"], "tags": ["-unrelated"], "category": ["_default"],
            "datefrom": ["2000-01-01"], "dateto": ["2099-12-31"],
        }
        permalink = page.url
        page.reload()
        expect(query(page)).to_have_value(KEYWORD)
        expect(page.get_by_role("combobox", name="作者", exact=True)).to_have_value("wikiadmin")
        expect(page.get_by_role("combobox", name=re.compile("^标签"))).to_have_value("-unrelated")
        expect(page.get_by_role("combobox", name="分类", exact=True)).to_have_value("_default")
        expect(page.get_by_label("起始日期")).to_have_value("2000-01-01")
        expect(page.get_by_label("结束日期")).to_have_value("2099-12-31")
        print("PASS all six criteria round-trip in a copied URL and reload", flush=True)

        page.get_by_label("结束日期").fill("1999-01-01")
        expect(page.get_by_role("alert")).to_contain_text("起始日期不能晚于结束日期")
        wait_address(page, "dateto", "1999-01-01")
        page.reload()
        expect(page.get_by_role("alert")).to_contain_text("起始日期不能晚于结束日期")
        page.locator(".w-search-reset").click()
        assert not parameters(page)
        expect(query(page)).to_be_focused()
        page.reload()
        expect(query(page)).to_have_value("")
        expect(page.locator(".w-search-results")).to_be_empty()
        print("PASS invalid dates remain visible and the clear button resets URL, fields and focus", flush=True)

        goto_search(page, permalink)
        # The exclusion tag may not exist anywhere in a newly seeded wiki.
        # Search without that optional filter to test the independent result and author links.
        page.get_by_role("combobox", name=re.compile("^标签")).fill("")
        page.get_by_role("combobox", name="分类", exact=True).fill("")
        assert_result(page)
        saved_url = page.url
        link = page.get_by_role("link", name=TITLE, exact=True)
        expect(link).to_have_attribute("href", "/" + ARTICLE)
        expect(link.locator("a")).to_have_count(0)
        expect(link.locator("..").get_by_role("link", name="wikiadmin")).to_have_attribute("href", re.compile(r"/-/users/"))
        page.locator(".w-search-filter:focus").blur()
        save(page, output, "search-results-desktop")
        link.focus()
        page.keyboard.press("Enter")
        expect(page).to_have_url(re.compile("/" + ARTICLE + "$"))
        page.go_back()
        expect(page).to_have_url(saved_url)
        expect(query(page)).to_have_value(KEYWORD)
        assert_result(page)
        print("PASS keyboard result navigation and browser Back restore the query and results", flush=True)

        goto_search(page, "/" + EMBED + "?q=not-owned")
        expect(query(page)).to_have_value("Fixture original")
        expect(page.get_by_role("combobox", name=re.compile("^标签"))).to_have_value("fixture-tag")
        expect(page.get_by_role("combobox", name="分类", exact=True)).to_have_value("_default")
        unrelated = page.url
        query(page).fill("independent search edit")
        expect(page.locator(".w-search-status")).to_contain_text("未找到")
        assert page.url == unrelated
        page.reload()
        expect(query(page)).to_have_value("Fixture original")
        assert not errors, errors
        print("PASS an embedded search neither consumes query-string state nor alters the article URL", flush=True)
    finally:
        page.context.close()


def mobile(browser, base, output):
    page = view(browser, base, 390, mobile=True)
    try:
        goto_search(page)
        toggle = page.locator(".w-search-filter-toggle")
        filters = page.locator(".w-search-filters")
        expect(toggle).to_have_attribute("aria-expanded", "false")
        expect(filters).to_be_hidden()
        save(page, output, "search-mobile-empty")
        toggle.tap()
        expect(toggle).to_have_attribute("aria-expanded", "true")
        expect(page.get_by_text("起始日期", exact=True)).to_be_visible()
        expect(page.get_by_text("结束日期", exact=True)).to_be_visible()
        page.get_by_label("起始日期").fill("2000-01-01")
        wait_address(page, "datefrom", "2000-01-01")
        page.reload()
        expect(filters).to_be_visible()
        expect(toggle).to_have_attribute("aria-expanded", "true")
        expect(page.get_by_label("起始日期")).to_have_value("2000-01-01")
        toggle.tap()
        expect(filters).to_be_hidden()
        expect(toggle.locator(".w-search-filter-count")).to_have_text("1")
        query(page).fill(KEYWORD)
        assert_result(page)
        assert page.locator(".w-search-result-link").first.bounding_box()["y"] < 450
        query(page).blur()
        save(page, output, "search-mobile-results")
        link = page.get_by_role("link", name=TITLE, exact=True)
        assert link.bounding_box()["height"] >= 44
        link.locator(".w-search-result-excerpt").tap()
        expect(page).to_have_url(re.compile("/" + ARTICLE + "$"))
        page.go_back()
        expect(query(page)).to_have_value(KEYWORD)
        assert_result(page)
        for width in (320, 375, 390, 600, 601, 800, 801, 1440):
            page.set_viewport_size({"width": width, "height": 844})
            assert page.evaluate("document.documentElement.scrollWidth === innerWidth"), width
        print("PASS small-screen disclosure, visible dates, active count, native excerpt tap and no overflow at 8 widths", flush=True)
    finally:
        page.context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--chromium", type=Path)
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    if args.output:
        args.output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="magnetar-search-navigation-") as temp, sync_playwright() as pw:
        root = Path(temp)
        browser = pw.chromium.launch(executable_path=args.chromium)
        with database(root) as env:
            password = secrets.token_urlsafe(24)
            binary = args.binary.resolve()
            bootstrap(binary, root, env, password)
            with server(binary, root, env) as base:
                prepare(browser, base, password)
                desktop(browser, base, args.output)
                mobile(browser, base, args.output)
        browser.close()


if __name__ == "__main__":
    main()
