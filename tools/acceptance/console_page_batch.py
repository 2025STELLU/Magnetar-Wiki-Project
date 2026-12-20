"""Exercise compiled React batch actions and category filters with synthetic local responses."""
import os
import json
import subprocess
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect, sync_playwright
from console_pages import ENTRY, FRONTEND, ROWS


def exercise(page):
    reads = []
    writes = []
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))

    def serve(route):
        url = urlsplit(route.request.url)
        q = parse_qs(url.query)
        if url.path == "/":
            route.fulfill(content_type="text/html", body='<div id="root"></div>')
        elif url.path.endswith("/pages/list"):
            reads.append(q)
            rows = ROWS[:2] if q.get("c") else ROWS
            route.fulfill(json={"pages": rows, "total": len(rows), "can_manage_permissions": False,
                                "can_batch": True, "categories": ["_default", "wiki"]})
        elif url.path.endswith("/pages/batch") and route.request.method == "POST":
            payload = json.loads(route.request.post_data)
            writes.append(payload)
            route.fulfill(json={"results": [{"id": 1, "state": "ok"}, {"id": 2, "state": "no_history"}]})
        else:
            route.abort()

    bundle = subprocess.check_output(
        ["node_modules/.bin/esbuild", "--bundle", "--loader=tsx", "--log-level=warning", "--minify"],
        cwd=FRONTEND, input=ENTRY, text=True,
    )
    page.route("**/*", serve)
    page.goto("http://127.0.0.1/")
    page.add_script_tag(content=bundle)
    page.get_by_role("combobox", name="页面分类").select_option("wiki")
    expect(page.get_by_role("button", name="gamma", exact=True)).to_have_count(0)
    assert reads[-1]["c"] == ["wiki"]
    assert not writes
    page.get_by_role("checkbox", name="选择当前页全部条目").check()
    expect(page.get_by_role("checkbox", name="选择 alpha")).to_be_checked()
    expect(page.get_by_role("checkbox", name="选择 beta")).to_be_checked()
    assert page.locator("#console-page-detail").count() == 0
    page.get_by_role("combobox", name="批量操作类型").select_option("revert")
    page.get_by_role("spinbutton").fill("51")
    review = page.get_by_role("button", name="核对批量操作")
    expect(review).to_be_disabled()
    page.get_by_role("spinbutton").fill("2")
    review.click()
    dialog = page.get_by_role("dialog")
    expect(dialog).to_be_visible()
    assert "alpha" in dialog.inner_text() and "beta" in dialog.inner_text()
    page.keyboard.press("Escape")
    expect(dialog).to_have_count(0)
    assert not writes
    review.click()
    dialog.get_by_role("button", name="确认执行").click()
    expect(dialog).to_have_count(0)
    expect(page.get_by_text("批量操作完成：1/2 页成功")).to_be_visible()
    expect(page.get_by_text("beta · 历史版本不足")).to_be_visible()
    expect(page.get_by_role("checkbox", name="选择 alpha")).not_to_be_checked()
    assert writes == [{"confirmed": True, "action": "revert", "steps": 2, "pages": [
        {"id": 1, "name": "alpha"}, {"id": 2, "name": "beta"}
    ]}]
    assert reads[-1]["c"] == ["wiki"]
    assert not errors, errors


if __name__ == "__main__":
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        try:
            page = browser.new_page(viewport={"width": 390, "height": 844}, service_workers="block")
            page.set_default_timeout(5000)
            exercise(page)
        finally:
            browser.close()
    print("PASS category filter, page selection, cancellation, one confirmed mutation, per-page outcomes and category-preserving refresh")
