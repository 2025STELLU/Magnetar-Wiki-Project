"""Probe the actual React page detail by numeric bookmark with local API fixtures."""
import os
import subprocess
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect, sync_playwright
from console_pages import ENTRY, FRONTEND, ROWS


ENTRY = ENTRY.replace(
    "createMemoryRouter([{ path: '/', element: <ConsolePages /> }])",
    "createMemoryRouter([{ path: '/', element: <ConsolePages /> }], { initialEntries: [location.pathname + location.search] })",
)


def check(browser, bundle):
    page = browser.new_page(service_workers="block")
    reads, errors = [], []
    page.on("pageerror", lambda err: errors.append(str(err)))

    def serve(route):
        target = urlsplit(route.request.url)
        params = parse_qs(target.query)
        if target.path == "/":
            route.fulfill(content_type="text/html", body='<div id="root"></div>')
        elif target.path.endswith("/pages/list"):
            route.fulfill(json={"pages": ROWS, "total": 23, "can_manage_permissions": False})
        elif target.path.endswith("/pages/detail"):
            reads.append(params)
            if params.get("id") == ["87"]:
                route.fulfill(json={"page": dict(ROWS[0], id=87, name="outside-list", title="Good title",
                                                summary="Good summary", locked=False, can_delete=True)})
            else:
                route.fulfill(status=404, json={"error": "Page not available"})
        else:
            route.abort()

    page.route("**/*", serve)
    page.goto("http://127.0.0.1/?id=87")
    page.add_script_tag(content=bundle)
    heading = page.locator("#console-page-detail-title")
    expect(heading).to_contain_text("outside-list", timeout=12000)
    expect(heading).to_be_focused()
    expect(page.get_by_text("Good summary", exact=True)).to_be_visible()
    expect(page.locator("#console-page-detail header button")).to_be_disabled()
    assert reads == [{"id": ["87"]}]
    page.goto("http://127.0.0.1/?id=88")
    page.add_script_tag(content=bundle)
    expect(page.get_by_role("alert")).to_be_visible(timeout=12000)
    expect(heading).to_have_count(0)
    assert reads[-1] == {"id": ["88"]}
    assert not errors, errors


if __name__ == "__main__":
    bundle = subprocess.check_output(
        ["node_modules/.bin/esbuild", "--bundle", "--loader=tsx", "--minify"],
        cwd=FRONTEND, input=ENTRY, text=True,
    )
    with sync_playwright() as p:
        browser = p.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        try:
            check(browser, bundle)
        finally:
            browser.close()
    print("PASS numeric bookmark selects an authorized result outside pagination; denied bookmark exposes no detail")
