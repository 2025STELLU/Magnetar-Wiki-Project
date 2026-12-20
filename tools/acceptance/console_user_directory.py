"""React + Chromium directory smoke. Synthetic HTTP responses, no live wiki."""
import os
import subprocess
from pathlib import Path
from urllib.parse import parse_qs, urlsplit
from playwright.sync_api import expect, sync_playwright

FRONTEND = Path(__file__).resolve().parents[2] / "frontend"
ENTRY = """
import * as React from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import Config from './reactive/config'
import Directory from './reactive/pages/console/ConsoleUserDirectory'
const staff = !location.search.includes('delegate')
createRoot(document.getElementById('root')).render(
 <Config config={{user: {staff}, consoleTools: staff ? ['users','newuser','newbot','invites'] : ['users']}}>
  <MemoryRouter basename="/-" initialEntries={['/-/console/users?role=7']}>
   <Directory disabled={false} revision={0} select={u => document.getElementById('selected').textContent = u.username} />
  </MemoryRouter>
 </Config>)
"""


def run(browser, bundle, staff=True):
    page = browser.new_page(viewport={"width": 390, "height": 844}, service_workers="block")
    paths, errors = [], []
    retry = [False]
    page.on("pageerror", lambda error: errors.append(str(error)))
    def serve(route):
        url = urlsplit(route.request.url)
        if url.path == "/":
            route.fulfill(content_type="text/html", body='<div id="root"></div><output id="selected"></output>')
            return
        query = parse_qs(url.query)
        paths.append((url.path, query))
        if url.path.endswith("/users/search"):
            route.fulfill(json={"users": [dict(id=8, username="local", display_name="Local", level=1)]})
            return
        assert url.path.endswith("/users/list")
        if query.get("q") == ["retry"] and not retry[0]:
            retry[0] = True
            route.fulfill(status=503, json={"error": "test"})
            return
        index = int(query.get("page", ["1"])[0])
        picked = "second-page" if index == 2 else "first-page"
        if query.get("type") == ["wikidot"]:
            picked = "Wiki alias"
        rows = [dict(id=index, username="account", display_name="", type="normal", level=3, state="active")]
        rows[0].update(type="wikidot", wikidot_username=picked)
        if query.get("q") == ["empty"]:
            rows = []
        route.fulfill(json={"users": rows, "roles": [{"id": 7, "name": "Editors"}], "total": 51 if rows else 0,
                            "page": index, "page_size": 50, "see_email": False})
    page.route("**/*", serve)
    page.goto("http://127.0.0.1/" + ("" if staff else "?delegate"))
    page.add_script_tag(content=bundle)
    textbox = page.get_by_role("textbox", name="搜索用户")
    expect(textbox).to_be_visible()
    if staff:
        for name, href in [("新建用户", "/-/console/users/new"), ("新建机器人", "/-/console/users/bot"),
                           ("邮件邀请", "/-/console/invites?mode=mail"), ("邀请链接", "/-/console/invites"),
                           ("账号认领链接", "/-/console/invites?mode=claim")]:
            expect(page.get_by_role("link", name=name, exact=True)).to_have_attribute("href", href)
        first = page.get_by_role("button", name="first-page")
        expect(first).to_be_visible()
        assert paths[-1][1]["role"] == ["7"]
        expect(page.get_by_role("columnheader", name="邮箱")).to_have_count(0)
        page.get_by_role("button", name="下一页").click()
        page.get_by_role("button", name="second-page").click()
        expect(page.locator("#selected")).to_have_text("account")
        expect(page.get_by_role("button", name="下一页")).to_be_disabled()
        page.get_by_label("类型", exact=True).select_option("wikidot")
        expect(page.get_by_role("button", name="Wiki alias")).to_be_visible()
        assert paths[-1][1]["page"] == ["1"]
        with page.expect_response(lambda rsp: "state=banned" in rsp.url):
            page.get_by_label("仅看已封禁").check()
        textbox.fill("empty")
        expect(page.get_by_text("没有符合条件的用户。")).to_be_visible()
        textbox.fill("retry")
        expect(page.get_by_role("alert")).to_be_visible()
        page.get_by_role("button", name="重试").click()
        expect(page.get_by_role("button", name="Wiki alias")).to_be_visible()
    else:
        expect(page.get_by_role("link", name="新建用户")).to_have_count(0)
        textbox.fill("lo")
        expect(page.get_by_role("button", name="local · Local · Lv1")).to_be_visible()
        assert paths and all(p.endswith("/users/search") for p, _ in paths)
    assert not errors, errors
    page.close()


if __name__ == "__main__":
    bundle = subprocess.check_output(["node_modules/.bin/esbuild", "--bundle", "--loader=tsx", "--minify"],
                                     cwd=FRONTEND, input=ENTRY, text=True)
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        try:
            run(browser, bundle)
            run(browser, bundle, staff=False)
        finally:
            browser.close()
    print("PASS directory: five entry links, role deep link, visible rows, pagination, selection, filters, hidden email, empty/error/retry, delegated search")
