"""Exercise the page tools and private folders against a real local wiki."""
import argparse
import os
from pathlib import Path
import re
import secrets
import tempfile
from urllib.parse import urlencode

from playwright.sync_api import expect, sync_playwright

from ui import SLUG, TITLE, bootstrap, database, default_footer, layout, reader_access, server, session, write


FOOTER_API = "/pw-api/favourites"


def authenticated_json(page, path, payload=None):
    return page.evaluate("""async ([url, data]) => {
        const cookie = document.cookie.split('; ').find(x => x.startsWith('magnetar_csrftoken='));
        const res = await fetch(url, data ? {
            method: 'POST', headers: { 'Content-Type':'application/json',
                'X-CSRFToken': cookie ? decodeURIComponent(cookie.slice(cookie.indexOf('=') + 1)) : '' },
            body: JSON.stringify(data)
        } : { cache: 'no-store' });
        return [res.status, await res.json()];
    }""", [path, payload])


def json_ok(page, path, payload=None):
    status, data = authenticated_json(page, path, payload)
    if status != 200:
        raise AssertionError((path, payload, status, data))
    return data


def favourites(page, folder=None, query=None):
    query_params = {"page": 1}
    if folder is not None:
        query_params["folderId"] = folder
    if query is not None:
        query_params["q"] = query
    return json_ok(page, f"{FOOTER_API}?{urlencode(query_params)}")


def star(page):
    return json_ok(page, "/pw-api/modules", {"module": "rate", "method": "favourite", "pageId": SLUG})


def assert_folder_privacy(browser, base, password, folder_id):
    with session(browser, base, password) as p:
        reader_access(p, password)  # Signs into a second account on this isolated test site
        listing = favourites(p)
        assert listing["allCount"] == 0 and listing["folders"] == [], listing
        status, _ = authenticated_json(p, FOOTER_API, {"action": "rename", "folderId": folder_id, "name": "不能改"})
        assert status in (403, 404), status
        p.context.clear_cookies()
        p.goto("/" + SLUG)
        status, _ = authenticated_json(p, FOOTER_API)
        assert status in (401, 403), status


def exercise_folder_lifecycle(p, browser, base, password, output):
    p.goto("/" + SLUG)
    initial = favourites(p, 0)
    assert initial["unfiled"] == 1 and len(initial["favourites"]) == 1, initial
    row, = initial["favourites"]
    article = row["articleId"]
    assert row["folderId"] is None
    assert TITLE in row["title"]
    p.goto("/-/favourites")
    p.get_by_role("button", name="新建收藏夹").click()
    dialog = p.get_by_role("dialog")
    dialog.get_by_role("textbox").fill("长期项目")
    dialog.get_by_role("button", name="保存", exact=True).click()
    expect(dialog).to_have_count(0)
    expect(p.get_by_role("heading", name="长期项目")).to_be_visible()
    values = favourites(p)
    folder, = [f["id"] for f in values["folders"] if f["name"] == "长期项目"]
    status, _ = authenticated_json(p, FOOTER_API, {"action": "create", "name": "长期项目"})
    assert status == 409, status
    p.get_by_role("button", name=re.compile("全部收藏")).click()
    move = p.get_by_role("combobox", name=re.compile("移动《"))
    move.select_option(str(folder))
    expect(move).to_have_value(str(folder))
    json_ok(p, FOOTER_API, {"action": "move", "articleId": article, "folderId": folder})
    assert favourites(p, 0)["total"] == 0
    assert favourites(p, folder, "magnetar")["favourites"][0]["folderId"] == folder
    assert favourites(p, folder, "%")["total"] == 0, "Search should interpret wildcards as literal text"
    p.get_by_role("button", name=re.compile("长期项目")).click()
    p.get_by_role("button", name="重命名", exact=True).click()
    dialog.get_by_role("textbox").fill("星图资料")
    dialog.get_by_role("button", name="保存", exact=True).click()
    expect(dialog).to_have_count(0)
    expect(p.get_by_role("heading", name="星图资料")).to_be_visible()
    item_link = p.get_by_role("link", name=TITLE).first
    expect(item_link).to_be_visible()
    search = p.get_by_role("searchbox")
    search.fill("no-match-demo")
    expect(item_link).to_have_count(0)
    search.fill("Magnetar")
    expect(item_link).to_be_visible()
    if output:
        p.screenshot(path=output / "favourite-library.png", animations="disabled")
    assert_folder_privacy(browser, base, password, folder)
    p.get_by_role("button", name="删除收藏夹", exact=True).click()
    dialog.get_by_role("button", name="删除收藏夹", exact=True).click()
    expect(dialog).to_have_count(0)
    values = favourites(p, 0)
    assert values["folders"] == [] and values["unfiled"] == 1, values
    assert values["favourites"][0]["articleId"] == article
    json_ok(p, FOOTER_API, {"action": "remove", "articleId": article})
    assert favourites(p)["allCount"] == 0
    p.goto("/" + SLUG)
    dock = p.locator("#favourite-button")
    expect(dock).to_have_attribute("data-favourited", "false")
    dock.click()
    star_button = p.locator(".w-favourite-star")
    expect(star_button).to_have_attribute("aria-pressed", "false")
    star_button.click()
    expect(dock).to_have_attribute("data-favourited", "true")
    expect(star_button).to_have_attribute("aria-pressed", "true")
    expect(p.locator('.mw-page-favourite a[href="/-/favourites"]')).to_be_visible()
    star_button.click()
    expect(dock).to_have_attribute("data-favourited", "false")
    expect(p.locator("#watchPage")).to_be_visible()
    print("PASS migrated stars, private folder lifecycle, privacy, and live dock toggle", flush=True)


def page_dock(p, output):
    p.emulate_media(reduced_motion="no-preference")
    p.set_viewport_size({"width": 1440, "height": 900})
    p.goto("/" + SLUG)
    rate = p.locator("#pagerate-button")
    hint = p.locator("#mw-dock-hint")
    more = p.locator("#more-options-button")
    row = p.locator("#page-options-bottom-2")
    rate.scroll_into_view_if_needed()
    # Same synchronous task checks the pause before the tooltip appears.
    hidden_immediately = rate.evaluate("""el => {
        el.dispatchEvent(new PointerEvent('pointerenter', {pointerType: 'mouse'}));
        return document.querySelector('#mw-dock-hint').getAttribute('aria-hidden');
    }""")
    assert hidden_immediately == "true"
    expect(hint).to_have_attribute("aria-hidden", "false")
    expect(rate).to_have_attribute("aria-describedby", re.compile(r"\bmw-dock-hint\b"))
    assert hint.evaluate("""el => getComputedStyle(el).transitionDuration.split(',')
        .some(d => parseFloat(d) >= (d.trim().endsWith('ms') ? 120 : .12))""")
    p.keyboard.press("Escape")
    expect(hint).to_have_attribute("aria-hidden", "true")
    more.click()
    expect(more).to_have_attribute("aria-expanded", "true")
    expect(row).to_be_visible()
    borders = row.evaluate("el => [getComputedStyle(el).borderLeftWidth, getComputedStyle(el).borderRightWidth]")
    assert borders[0] == borders[1], borders
    if output:
        row.screenshot(path=output / "page-options-expanded.png", animations="disabled")
    p.emulate_media(reduced_motion="reduce")
    p.set_viewport_size({"width": 375, "height": 812})
    layout(p, "page-options-open", 375, output)
    more.press("Enter")
    expect(row).to_be_hidden()
    expect(row.locator("..")).to_have_js_property("inert", True)
    expect(more).to_have_attribute("aria-expanded", "false")
    print("PASS delayed compact hint, escape, balanced options dock and reduced motion", flush=True)


def editor(p, output):
    p.emulate_media(reduced_motion="no-preference")
    p.set_viewport_size({"width": 1440, "height": 900})
    p.goto("/" + SLUG)
    default_footer(p)
    p.locator("#edit-button").click()
    box = p.locator("#edit-page-textarea")
    expect(box).to_be_visible()
    family = box.evaluate("el => getComputedStyle(el).fontFamily")
    assert re.search(r"(sans|YaHei|PingFang|Noto)", family, re.I), family
    bar = p.locator(".editor-tools")
    commands = bar.locator("button[data-markup]")
    expect(commands.first).to_be_visible()
    for i in range(commands.count()):
        btn = commands.nth(i)
        if not btn.is_visible():
            continue
        expect(btn.locator("svg")).to_have_count(1)
        assert btn.inner_text().strip(), "Button needs a text label"
    box.fill("重点测试")
    box.evaluate("el => { el.focus(); el.setSelectionRange(0, 2) }")
    bar.locator('[data-markup="bold"]').first.click()
    expect(box).to_have_value("**重点**测试")
    expect(box).to_be_focused()
    box.press("Control+z")
    expect(box).to_have_value("重点测试")
    p.locator('[data-toolset="structure"]').click()
    expect(bar.locator('[data-markup="table"]')).to_be_visible()
    expect(bar.locator('[data-markup="toc"]')).to_be_visible()
    p.locator('[data-toolset="technical"]').click()
    expect(bar.locator('[data-markup="math"]')).to_be_visible()
    if output:
        bar.scroll_into_view_if_needed()
        p.screenshot(path=output / "editor-toolbar.png", animations="disabled")
    p.emulate_media(reduced_motion="reduce")
    layout(p, "editor-tools", 375, output)
    layout(p, "editor-tools", 768, output)
    print("PASS editor text, SVG actions, undo, categorized tools and responsive controls", flush=True)


def run(args):
    if args.screenshots:
        args.screenshots.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="magnetar-polish-") as tmp, sync_playwright() as pw:
        root = Path(tmp)
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        password = secrets.token_urlsafe(24)
        with database(root) as env:
            first = args.previous or args.binary
            bootstrap(first, root, env, password)
            with server(first, root, env) as base, session(browser, base, password) as p:
                write(p, create=True)
                write(p, create=False)
                star(p)
            with server(args.binary, root, env) as base, session(browser, base, password) as p:
                exercise_folder_lifecycle(p, browser, base, password, args.screenshots)
                page_dock(p, args.screenshots)
                editor(p, args.screenshots)
        browser.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=lambda path: Path(path).resolve())
    parser.add_argument("--previous", type=lambda path: Path(path).resolve())
    parser.add_argument("--screenshots", type=Path)
    run(parser.parse_args())
