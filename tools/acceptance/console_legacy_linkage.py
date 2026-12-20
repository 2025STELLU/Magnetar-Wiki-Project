"""Check legacy-compatible selectors in the real React components with local API fixtures."""
import os
from pathlib import Path
import subprocess
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect, sync_playwright

FRONTEND = Path(__file__).resolve().parents[2] / "frontend"
ENTRY = """
import React from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Routes, Route } from 'react-router-dom'
import Config from './reactive/config'
import Users from './reactive/pages/console/ConsoleUsers'
import Roles from './reactive/pages/console/ConsoleRoles'
import Invites from './reactive/pages/console/ConsoleInvites'
createRoot(document.getElementById('root')).render(
 <Config config={{ user: { staff: true }, consoleTools: ['users','newuser','newbot','invites','roles'] }}>
  <BrowserRouter basename="/-"><Routes>
    <Route path="/console/users" element={<Users />} />
    <Route path="/console/invites" element={<Invites />} />
    <Route path="/console/roles" element={<Roles />} />
  </Routes></BrowserRouter>
 </Config>)
"""


def exercise(page, bundle):
    reads, errors = [], []
    page.on("pageerror", lambda exc: errors.append(str(exc)))

    def serve(route):
        url = urlsplit(route.request.url)
        q = parse_qs(url.query)
        if url.path.startswith("/-/console"):
            route.fulfill(body='<div id="root"></div>', content_type="text/html")
            return
        assert route.request.method == "GET"
        path = url.path.removeprefix("/pw-api/console/")
        reads.append((path, q))
        if path == "users/detail" and q.get("selection") == ["1"]:
            if q.get("user_id") == ["42"]:
                route.fulfill(json={"id": 42, "username": "bookmark-user", "display_name": "Bookmark"})
            else:
                route.fulfill(status=403, json={"error": "denied"})
            return
        outputs = {
            "users/list": {"users": [], "roles": [], "total": 0, "page": 1, "page_size": 50, "see_email": False},
            "users/detail": {"roles": [], "sanctions": [], "account": None},
            "users/style": {"style": None},
            "roles/list": {"roles": [{"id": 109, "name": "Bookmarked Role", "slug": "bookmarked",
                                      "description": "", "category_id": None, "permissions": [], "deny": [], "index": 4}],
                           "categories": [], "may_grant": False},
            "roles/permissions": {"permissions": []},
            "invites/list": {"invites": [], "more": False},
            "invites/options": {"can_claim": True, "can_invite": True, "mail_available": True, "roles": [], "waiting": []},
            "invites/suspicious": {"users": [{"id": 1, "username": "known-user", "ip": "192.0.2.12"}]},
        }
        if path not in outputs:
            route.abort()
            return
        route.fulfill(json=outputs[path])

    def open_url(path):
        page.goto("http://127.0.0.1/-/console/" + path)
        page.add_script_tag(content=bundle)

    page.route("**/*", serve)
    open_url("users?id=42")
    expect(page.get_by_text("正在编辑：bookmark-user", exact=True)).to_be_visible()
    expect(page.locator('a[href^="/-/admin/"]')).to_have_count(0)
    expect(page.get_by_role("link", name="邮件邀请")).to_have_attribute("href", "/-/console/invites?mode=mail")
    expect(page.get_by_role("link", name="账号认领链接")).to_have_attribute("href", "/-/console/invites?mode=claim")
    assert ("users/detail", {"user_id": ["42"]}) in reads
    open_url("users?id=88")
    expect(page.get_by_text("无法读取管理选项，请重新选择用户。")).to_be_visible()
    expect(page.get_by_text("正在编辑：bookmark-user", exact=True)).to_have_count(0)
    open_url("roles?edit=109")
    expect(page.locator("#role-name")).to_have_value("Bookmarked Role")
    open_url("invites?tab=suspicious")
    expect(page.get_by_text("192.0.2.12", exact=True)).to_be_visible()
    page.get_by_role("button", name="邀请链接").click()
    expect(page.locator("#invite-mode")).to_be_visible()
    page.evaluate("history.back()")
    expect(page.get_by_text("192.0.2.12", exact=True)).to_be_visible()
    assert not errors, errors


if __name__ == "__main__":
    bundle = subprocess.check_output(["node_modules/.bin/esbuild", "--bundle", "--loader=tsx", "--minify"],
                                     cwd=FRONTEND, input=ENTRY, text=True)
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        try:
            page = browser.new_page(service_workers="block")
            page.set_default_timeout(5000)
            exercise(page, bundle)
        finally:
            browser.close()
    print("PASS member/role deep links, local invite modes, rejected account selection, suspicious tab with Back")
