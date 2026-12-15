"""Verify page selection and unsaved permission navigation using PostgreSQL and Chromium."""

import argparse
import os
from pathlib import Path
import secrets
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from community import sql
from subsite_isolation import ACL, SLUG, api, login
from ui import bootstrap, database, server


def choose(page, keyboard=True, screenshot=None):
    row = page.get_by_role("button", name=SLUG, exact=True)
    if keyboard:
        row.press("Enter")
    else:
        row.tap()
    heading = page.locator("#console-page-detail-title")
    expect(heading).to_be_focused()
    expect(heading).to_be_in_viewport()
    expect(page.locator("#acl-toggle")).to_be_in_viewport()
    expect(row).to_have_attribute("aria-expanded", "true")
    if screenshot:
        page.screenshot(path=screenshot, animations="disabled")
    page.keyboard.press("Tab")
    back = page.get_by_role("button", name="返回选中行")
    expect(back).to_be_focused()
    back.press("Enter")
    expect(row).to_be_focused()
    expect(row).to_be_in_viewport()
    row.press("Enter")
    expect(heading).to_be_focused()
    page.locator("#acl-toggle").click()
    page.locator("#acl-subjects").get_by_role("button", name="@wikireader").click()
    expect(page.locator("#acl-edit_articles")).to_be_visible()


def menu(page, mobile):
    button = page.locator("#console-menu")
    if mobile and button.get_attribute("aria-expanded") == "false":
        button.tap()


def routes(page, base, mobile, output):
    page.goto(base + "/-/console")
    workbench = page.locator('main section[data-group="content"] a[href="/-/console/pages"]')
    page.locator("main input[type=search]").fill("页面管理")
    expect(workbench).to_have_text("页面管理")
    workbench.press("Enter")
    expect(page).to_have_url(base + "/-/console/pages")
    expect(page.locator("#console-main tbody").first.locator("tr")).to_have_count(20)
    screenshot = output / f"console-detail-{page.viewport_size['width']}.png" if output else None
    choose(page, not mobile, screenshot)
    action = page.locator("#acl-edit_articles")
    save = page.locator("#acl-save")
    original = api(page, ACL)
    writes = []
    page.on("request", lambda req: writes.append(req) if req.method == "PUT" and "/pages/permissions?" in req.url else None)

    def unchanged():
        expect(page).to_have_url(base + "/-/console/pages")
        expect(action).to_have_value("allow")
        expect(save).to_be_enabled()
        assert not writes and api(page, ACL) == original

    def open_dialog():
        dialog = page.get_by_role("dialog", name="权限更改尚未保存")
        stay = dialog.get_by_role("button", name="留在此页")
        expect(stay).to_be_focused()
        expect(dialog).to_be_in_viewport()
        assert page.evaluate("document.documentElement.scrollWidth === innerWidth")
        return dialog, stay

    action.select_option("allow")
    unchanged()
    menu(page, mobile)
    page.locator('#console-sections a[href="/-/console/roles"]').click()
    dialog, stay = open_dialog()
    if output:
        page.screenshot(path=output / f"console-leave-{page.viewport_size['width']}.png", animations="disabled")
    stay.click()
    expect(dialog).to_have_count(0)
    unchanged()

    menu(page, mobile)
    finder = page.locator("#console-find")
    finder.fill("角色管理")
    finder.press("Enter")
    dialog, stay = open_dialog()
    stay.press("Escape")
    expect(dialog).to_have_count(0)
    unchanged()

    # The first Back stays here; a second Back may leave only when confirmed.
    page.evaluate("history.back()")
    dialog, stay = open_dialog()
    stay.press("Enter")
    expect(dialog).to_have_count(0)
    unchanged()
    page.evaluate("history.back()")
    dialog, _ = open_dialog()
    dialog.get_by_role("button", name="放弃并离开").click()
    expect(page).to_have_url(base + "/-/console")
    assert not writes and api(page, ACL) == original
    page.evaluate("history.forward()")
    expect(page).to_have_url(base + "/-/console/pages")
    choose(page)
    expect(action).to_have_value("inherit")
    expect(save).to_be_disabled()
    print("PASS", page.viewport_size["width"], "selection focus/return and discard confirmation; no PUT", flush=True)


def saving(page, base):
    page.goto(base + "/-/console/pages")
    choose(page)
    page.locator("#acl-edit_articles").select_option("allow")
    pending = []
    errors = []
    page.on("requestfailed", lambda req: errors.append(req) if req.method == "PUT" else None)
    page.route("**/console/pages/permissions?*", lambda r: pending.append(r) if r.request.method == "PUT" else r.continue_())
    with page.expect_request(lambda r: r.method == "PUT" and "/console/pages/permissions?" in r.url):
        page.locator("#acl-save").click()
    page.locator('#console-sections a[href="/-/console/roles"]').click()
    dialog = page.get_by_role("dialog", name="正在保存权限")
    expect(dialog.get_by_role("button", name="留在此页")).to_be_focused()
    expect(dialog.get_by_role("button", name="放弃并离开")).to_have_count(0)
    assert len(pending) == 1 and not pending[0].request.failure
    with page.expect_response(lambda r: r.request.method == "PUT" and "/console/pages/permissions?" in r.url) as response:
        pending[0].continue_()
    assert response.value.ok
    expect(dialog).to_have_count(0)
    expect(page.get_by_text("本页权限已保存。")).to_be_visible()
    expect(page).to_have_url(base + "/-/console/pages")
    assert not errors
    assert any(r.get("username") == "wikireader" and r["permission"] == "edit_articles" and r["allowed"]
               for r in api(page, ACL)["rules"])
    print("PASS a blocked route never cancels an in-flight permission save", flush=True)


def create_sample(page):
    for i in range(21):
        name = SLUG if i == 20 else f"station-{i:02d}"
        api(page, "/pw-api/articles/new", "POST",
            {"pageId": name, "title": "观测档案 " + name, "source": "Fixture text"}, expected=201)
    acl = api(page, ACL)
    api(page, ACL, "PUT", {
        "page_id": acl["page_id"], "revision": acl["revision"],
        "rules": [{"username": "wikireader", "permission": "tag_articles", "allowed": True}],
    })


def run(binary, output):
    if output:
        output.mkdir(exist_ok=True, parents=True)
    with tempfile.TemporaryDirectory(prefix="magnetar-console-navigation-") as tmp, sync_playwright() as pw:
        root, password = Path(tmp), secrets.token_urlsafe(24)
        with database(root) as env:
            bootstrap(binary, root, env, password)
            sql(env, """
                INSERT INTO web_user_roles (user_id, role_id)
                SELECT u.id, r.id FROM web_user u CROSS JOIN web_role r
                JOIN web_site s ON s.id = r.site_id
                WHERE u.username = 'wikireader' AND s.slug = 'wikit' AND r.slug = 'member'
                ON CONFLICT DO NOTHING;
            """)
            with server(binary, root, env) as base:
                browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
                for i, (width, height) in enumerate(((390, 844), (320, 680), (1440, 900))):
                    mobile = width < 821
                    context = browser.new_context(
                        viewport={"width": width, "height": height}, is_mobile=mobile, has_touch=mobile,
                        service_workers="block", locale="zh-CN", reduced_motion="reduce",
                    )

                    def local(route):
                        url = urlsplit(route.request.url)
                        if url.scheme == "http" and url.hostname in ("localhost", "media.localhost") and url.port == urlsplit(base).port:
                            route.continue_()
                        else:
                            route.abort()

                    context.route("**/*", local)
                    page = context.new_page()
                    failures = []
                    page.on("pageerror", lambda err: failures.append(str(err)))
                    login(page, base, "wikiadmin", password)
                    if not i:
                        create_sample(page)
                    routes(page, base, mobile, output)
                    if not mobile:
                        saving(page, base)
                    assert not failures, failures
                    context.close()
                browser.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    run(args.binary.resolve(), args.screenshots)
