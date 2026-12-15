"""Run with Playwright and installed frontend dependencies; no live wiki is used.

Bundle the real ConsolePages component with the project's esbuild and hold API
responses in the browser until a newer search or selection supersedes them.
"""

import os
from pathlib import Path
import subprocess
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect, sync_playwright

FRONTEND = Path(__file__).resolve().parents[2] / "frontend"
ENTRY = """
import * as React from 'react'
import { createRoot } from 'react-dom/client'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import ConsolePages from './reactive/pages/console/ConsolePages'
const root = createRoot(document.getElementById('root'))
const router = createMemoryRouter([{ path: '/', element: <ConsolePages /> }])
root.render(<RouterProvider router={router} />)
window.leaveConsole = () => root.unmount()
"""
ROWS = [
    dict(id=i, name=name, title=name, revisions=1, updated_at="2026-01-01T00:00:00Z")
    for i, name in enumerate(("alpha", "beta", "gamma"), 1)
]


def check(page):
    held = []
    try:
        exercise(page, held)
    finally:
        # Browser-side cancellation does not release Playwright's route handler.
        for route in held:
            route.abort()


def exercise(page, held):
    failed = []
    errors = []
    page.on("pageerror", lambda err: errors.append(str(err)))
    page.on("requestfailed", lambda req: failed.append(req.url))
    reads = []
    page.on("request", lambda req: reads.append(req.url) if "/pages/list" in req.url else None)

    def serve(route):
        url = urlsplit(route.request.url)
        if url.path == "/":
            route.fulfill(content_type="text/html", body='<div id="root"></div>')
            return
        query = parse_qs(url.query)
        if url.path == "/pw-api/console/pages/list":
            if query.get("q", [""])[0].startswith("slow"):
                held.append(route)
            elif query.get("q") == ["failure"]:
                route.fulfill(status=503, json={"error": "test"})
            else:
                route.fulfill(json={"pages": ROWS, "total": 23, "can_manage_permissions": False})
        elif url.path == "/pw-api/console/pages/detail":
            if query["name"][0] != "gamma":
                held.append(route)
            else:
                route.fulfill(json={"page": dict(ROWS[2], summary="final row", can_delete=True, locked=False)})
        elif url.path == "/pw-api/console/pages/delete" and route.request.method == "POST":
            held.append(route)
        else:
            route.abort()

    bundle = subprocess.check_output(
        ["node_modules/.bin/esbuild", "--bundle", "--loader=tsx", "--log-level=warning", "--minify"],
        cwd=FRONTEND, input=ENTRY, text=True,
    )
    page.route("**/*", serve)
    page.goto("http://127.0.0.1/")
    page.add_script_tag(content=bundle)

    def button(name):
        return page.get_by_role("button", name=name, exact=True)

    def search(text):
        field = page.get_by_role("textbox")
        field.fill(text)
        field.press("Enter")

    def supersede(start, replace):
        with page.expect_request(lambda r: "/pw-api/console/pages/" in r.url) as obsolete:
            start()
        with page.expect_event("requestfailed", predicate=lambda r: r == obsolete.value):
            replace()
        assert obsolete.value.failure == "net::ERR_ABORTED", obsolete.value.failure

    expect(button("alpha")).to_be_visible()
    supersede(lambda: search("slow-one"), lambda: search("slow-two"))
    with page.expect_event("requestfailed", predicate=lambda r: "slow-two" in r.url):
        search("current")
    expect(button("alpha")).to_be_visible()
    supersede(button("alpha").click, button("beta").click)
    with page.expect_event("requestfailed", predicate=lambda r: "name=beta" in r.url):
        button("gamma").click()
    expect(page.get_by_text("final row", exact=True)).to_be_visible()
    supersede(button("alpha").click, button("下一页").click)
    expect(button("上一页")).to_be_enabled()
    supersede(button("beta").click, lambda: search("failure"))
    expect(page.get_by_text("页面列表加载失败", exact=True)).to_be_visible()
    search("retry")
    expect(button("alpha")).to_be_visible()
    expect(page.get_by_text("页面列表加载失败", exact=True)).to_have_count(0)
    supersede(lambda: search("slow-leave"), lambda: page.evaluate("leaveConsole()"))
    assert not errors, errors
    assert len(failed) == 7, failed
    print("PASS 7 stale GETs cancelled: search, selection, pagination and unmount; visible failure and retry")

    page.add_script_tag(content=bundle)
    button("gamma").click()
    button("删除页面").click()
    with page.expect_request("**/pages/delete"):
        button("确认删除？").click()
    expect(button("删除中…")).to_be_disabled()
    expect(button("搜索")).to_be_disabled()
    page.evaluate("leaveConsole()")
    before = len(reads)
    with page.expect_response("**/pages/delete") as response:
        held.pop().fulfill(json={"ok": True})
    assert response.value.json() == {"ok": True}
    page.evaluate("() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))")
    assert response.value.ok and len(failed) == 7 and not errors, (failed, errors)
    assert len(reads) == before, "Unexpected post-delete list refresh after unmount"
    print("PASS pending POST was not cancelled by leaving the console")


if __name__ == "__main__":
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        try:
            p = browser.new_page(locale="zh-CN", service_workers="block")
            p.set_default_timeout(4000)
            check(p)
        finally:
            browser.close()
