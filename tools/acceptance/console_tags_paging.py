"""Real React/Chromium tags-page checks against an isolated HTTP fixture."""

import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect, sync_playwright


ROOT = Path(__file__).resolve().parents[2]
BUILD = """
require('esbuild').buildSync({
  stdin: {contents: `
    import React from 'react';
    import {createRoot} from 'react-dom/client';
    import Tags from './reactive/pages/console/ConsoleTags';
    createRoot(document.getElementById('root')).render(<Tags/>);
  `, resolveDir:process.cwd(), loader:'tsx'},
  bundle:true, minify:true, define:{'process.env.NODE_ENV':'"production"'}, outfile:process.argv[1]})
"""


def exercise(browser, bundle):
    rows = [
        dict(id=n, name=f"bulk-{n:05d}", category_id=8, category_name="_default", articles=0, is_indexed=True)
        for n in range(1, 5004)
    ]
    rows.append(dict(id=6000, name="zz中文-100%", category_id=7,
                     category_name="测试分类", articles=1, is_indexed=True))
    cats = [dict(id=7, name="测试分类", slug="test", description="", priority=None, tags=1),
            dict(id=8, name="_default", slug="_default", description="", priority=None, tags=5003)]
    seen, posts = [], []

    def serve(route):
        path = urlsplit(route.request.url)
        if path.path == "/-/console/tags":
            return route.fulfill(content_type="text/html; charset=utf-8",
                                 body='<div id="root"></div><script src="/app.js"></script>')
        if path.path == "/app.js":
            return route.fulfill(content_type="text/javascript", body=bundle)
        if path.path == "/pw-api/console/tags/list":
            query = {k: v[0] for k, v in parse_qs(path.query, keep_blank_values=True).items()}
            seen.append(query)
            q = query["q"].strip().casefold()
            category = query.get("category_id")
            off, limit = int(query["offset"]), int(query["limit"])
            subset = [r for r in rows if q in r["name"].casefold() and
                      (category is None or str(0 if r["category_id"] == 8 else r["category_id"]) == category)]
            return route.fulfill(json=dict(tags=subset[off:off+limit], categories=cats,
                                           total=len(subset), offset=off, limit=limit))
        if path.path == "/pw-api/console/tags/save":
            body = json.loads(route.request.post_data)
            posts.append(body)
            row = next(r for r in rows if r["id"] == body["id"])
            row.update(name=body["name"], is_indexed=body["is_indexed"])
            return route.fulfill(json={"ok": True})
        if path.path == "/pw-api/console/tags/delete":
            body = route.request.post_data_json
            posts.append(body)
            rows[:] = [r for r in rows if r["id"] != body["id"]]
            return route.fulfill(json={"ok": True})
        return route.fulfill(status=404, body="")

    page = browser.new_page()
    page.route("**/*", serve)
    page.goto("http://fixture.test/-/console/tags")
    expect(page.get_by_text("第 1–50 条，共 5004 条标签")).to_be_visible()
    assert len(seen) == 1 and seen[0] == {"q":"", "offset":"0", "limit":"50"}, seen
    page.get_by_role("button", name="下一页").click()
    expect(page.get_by_role("button", name="bulk-00051")).to_be_visible()
    expect(page.get_by_text("第 51–100 条，共 5004 条标签")).to_be_visible()
    search = page.get_by_role("textbox", name="搜索标签……")
    search.fill("ZZ中文")
    expect(page.get_by_role("button", name="zz中文-100%")).to_be_visible()
    assert seen[-1] == {"q":"ZZ中文", "offset":"0", "limit":"50"}, seen
    assert search.evaluate("el => document.activeElement === el")
    category = page.get_by_role("combobox", name="按标签分类筛选")
    expect(category.get_by_role("option", name="_default", exact=True)).to_have_count(0)
    category.select_option("0")
    expect(page.get_by_text("没有匹配的标签。")).to_be_visible()
    category.select_option("7")
    page.get_by_role("button", name="zz中文-100%").click()
    expect(page.get_by_role("checkbox", name="参与索引（可在标签页列出）")).to_be_checked()
    expect(page.get_by_role("heading", name="编辑标签：zz中文-100%")).to_be_visible()
    # The edit may move the result outside the active filter; the UI must safely refresh.
    page.get_by_role("textbox").nth(1).fill("new-name")
    page.get_by_role("button", name="保存", exact=True).click()
    expect(page.get_by_text("已保存。")).to_be_visible()
    expect(page.get_by_text("没有匹配的标签。")).to_be_visible()
    assert posts[-1] == {"id":6000, "name":"new-name", "category_id":7, "is_indexed":True}, posts
    search.fill("new-name")
    page.get_by_role("button", name="new-name", exact=True).click()
    page.once("dialog", lambda dialog: dialog.accept())
    page.get_by_role("button", name="删除", exact=True).click()
    expect(page.get_by_text("已删除。")).to_be_visible()
    expect(page.get_by_text("没有匹配的标签。")).to_be_visible()
    assert posts[-1] == {"id":6000}, posts
    print("PASS Chromium tags: 50 rows/page, iterating and searching beyond 5000, category, focus, index preserved, edit/delete reload")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chromium", default=os.environ.get("CHROMIUM_PATH"))
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        bundle = Path(tmp)/"app.js"
        subprocess.run(["node", "-e", BUILD, str(bundle)], cwd=ROOT/"frontend", check=True)
        with sync_playwright() as p:
            browser = p.chromium.launch(executable_path=args.chromium, args=["--disable-dev-shm-usage"])
            try:
                exercise(browser, bundle.read_bytes())
            finally:
                browser.close()


if __name__ == "__main__":
    main()
