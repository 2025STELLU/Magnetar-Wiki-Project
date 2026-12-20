"""Exercise the real React report screen with a local HTTP fixture, without a live wiki.

Prerequisites: npm ci in frontend and Playwright for Python. Set CHROMIUM_PATH
to a headless Chromium binary or install the default Playwright Chromium.
The separate Go TestConsoleReportReviewAndInbox covers the real PostgreSQL path.
"""

import argparse
import os
from pathlib import Path
import subprocess
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright


ROOT = Path(__file__).resolve().parents[2]
BUILD = """
require('esbuild').buildSync({
  stdin: {contents: `
    import React from 'react';
    import {createRoot} from 'react-dom/client';
    import {BrowserRouter} from 'react-router-dom';
    import Reports from './reactive/pages/console/ConsoleReports';
    createRoot(document.getElementById('root')).render(<BrowserRouter><Reports/></BrowserRouter>);
  `, resolveDir:process.cwd(), loader:'tsx'},
  bundle:true, minify:true, define:{'process.env.NODE_ENV':'"production"'}, outfile:process.argv[1]})
"""


def exercise(browser, bundle):
    state = dict(id=42, reporter="样例用户", reported="另一用户", reason="示例", status="pending",
                 created_at="2026-10-10T00:00:00Z", messages=[], admin_notes="旧备注", reply="旧答复",
                 reviewed_at=None, reviewed_by="")
    posts = []

    def serve(route):
        path = urlsplit(route.request.url).path
        if path == "/-/console/reports":
            return route.fulfill(content_type="text/html; charset=utf-8",
                                 body='<div id="root"></div><script src="/app.js"></script>')
        if path == "/app.js":
            return route.fulfill(content_type="text/javascript", body=bundle)
        if path == "/pw-api/console/reports/list":
            data = {"reports": [state.copy()], "total": 1}
        elif path == "/pw-api/console/reports/detail":
            data = {"report": state.copy()}
        elif path == "/pw-api/console/reports/handle":
            incoming = route.request.post_data_json
            posts.append(incoming)
            state["status"] = {"action_taken":"reviewed", "dismiss":"dismissed", "reopen":"pending"}[incoming["action"]]
            for key, name in (("note", "admin_notes"), ("reply", "reply")):
                if key in incoming:
                    state[name] = incoming[key]
            data = {"ok": True}
        else:
            return route.fulfill(status=404, body="")
        route.fulfill(json=data)

    page = browser.new_page()
    page.route("**/*", serve)
    page.goto("http://fixture.test/-/console/reports?id=42")
    reply = page.locator("#report-public-reply")
    note = page.locator("textarea").first
    expect(reply).to_have_value("旧答复")
    expect(note).to_have_value("旧备注")
    note.fill("内部文字")
    page.get_by_role("button", name="确认处理").click()
    expect(page.get_by_text("已更新举报状态。")).to_be_visible()
    expect(page.get_by_role("button", name="重新打开")).to_be_visible()
    assert posts == [{"id":42, "action":"action_taken", "note":"内部文字"}], posts
    reply.fill("新的公开答复")
    page.get_by_role("button", name="驳回", exact=True).click()
    expect(page.locator("tr").filter(has_text="已驳回").first).to_be_visible()
    expect(page.get_by_text("已更新举报状态。")).to_be_visible()
    assert posts[-1] == {"id":42, "action":"dismiss", "reply":"新的公开答复"}, posts
    page.get_by_role("button", name="重新打开").click()
    expect(page.get_by_role("button", name="重新打开")).to_have_count(0)
    assert posts[-1] == {"id":42, "action":"reopen"}, posts
    print("PASS report deep link, note-only update, reply-only update, reopen and resulting feedback")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chromium", default=os.environ.get("CHROMIUM_PATH"))
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as temp:
        bundle = Path(temp)/"app.js"
        subprocess.run(["node", "-e", BUILD, str(bundle)], cwd=ROOT/"frontend", check=True)
        with sync_playwright() as p:
            browser = p.chromium.launch(executable_path=args.chromium, args=["--disable-dev-shm-usage"])
            try:
                exercise(browser, bundle.read_bytes())
            finally:
                browser.close()


if __name__ == "__main__":
    main()
