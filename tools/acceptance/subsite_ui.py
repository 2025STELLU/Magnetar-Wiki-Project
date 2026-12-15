"""Exercise the platform console and delegated site console against disposable PostgreSQL."""

import argparse
import os
from pathlib import Path
import secrets
import subprocess
import tempfile

from playwright.sync_api import expect, sync_playwright

from community import sql
from subsite_isolation import local_page, login
from ui import bootstrap, database, layout, server, session

PATH = "/-/console/subsites"
LINK = f'a[href="{PATH}"]'


def confirm(page, button, message):
    dialogs = []

    def approve(dialog):
        dialogs.append(dialog.message)
        dialog.accept()

    page.once("dialog", approve)
    button.click()
    assert len(dialogs) == 1 and message in dialogs[0], dialogs


def visual(page, stage, output):
    for scheme in ("light", "dark"):
        page.emulate_media(color_scheme=scheme, reduced_motion="reduce")
        for width in (320, 375, 768, 1440):
            layout(page, "subsites-" + stage + "-" + scheme, width, output)
            result = page.locator("#subsite-console").evaluate("""root => {
                const controls = [...root.querySelectorAll("input,select,button")];
                return {
                    overflow: root.scrollWidth - root.clientWidth,
                    offscreen: controls.filter(c => c.getBoundingClientRect().right > innerWidth).map(c => c.id),
                    height: Math.min(...controls.map(c => c.getBoundingClientRect().height))
                };
            }""")
            assert result["overflow"] == 0 and not result["offscreen"], (scheme, width, result)
            assert width > 640 or result["height"] >= 44, result
    page.emulate_media(color_scheme="light", reduced_motion="no-preference")
    print("PASS light/dark, reduced motion and responsive layout:", stage, flush=True)


def provision(page, output):
    page.locator("main " + LINK).press("Enter")
    slug = page.locator("#subsite-slug")
    status = page.locator("#subsite-status")
    create = page.locator("#subsite-create")
    expect(create).to_be_disabled()
    slug.fill("bad.host")
    expect(status).to_have_attribute("data-state", "invalid")
    slug.fill("www")
    expect(status).to_have_attribute("data-state", "reserved")
    page.route("**/pw-api/console/subsites/check?slug=polar", lambda r: r.abort(), times=1)
    slug.fill("polar")
    expect(status).to_have_attribute("data-state", "check_failed")
    status.get_by_role("button").click()
    expect(status).to_have_attribute("data-state", "available")
    expect(page.locator("#subsite-hosts dd")).to_have_text(["polar.localhost", "media-polar.localhost"])
    title = page.locator("#subsite-title")
    owner = page.locator("#subsite-owner")
    title.fill("北极观测站")
    owner.fill("wikiadmin")
    confirm(page, create, "polar.localhost")
    expect(page.locator("#subsite-console [role=alert]")).to_contain_text("普通账号")
    owner.fill("wikireader")
    owner.blur()
    visual(page, "preview", output)
    page.once("dialog", lambda d: d.dismiss())
    create.click()
    expect(owner).to_have_value("wikireader")
    confirm(page, create, "@wikireader")
    expect(page.locator("#subsite-created")).to_contain_text("polar.localhost")
    expect(page.locator("#subsite-assignments")).to_contain_text("wikireader")
    slug.fill("polar")
    expect(status).to_have_attribute("data-state", "taken")
    expect(create).to_be_disabled()
    print("PASS preview, reserved, retry, cancel, superuser rejection, creation and collision", flush=True)


def grants(page, base, output):
    expect(page.locator("#subsite-console a[target=_blank]")).to_have_attribute("href", base.replace("localhost", "polar.localhost") + "/")
    assigned = page.locator("#subsite-assignments")
    confirm(page, assigned.get_by_role("button"), "@wikireader")
    expect(page.locator("#subsite-console [role=alert]")).to_contain_text("至少需要一名管理员")
    expect(assigned).to_contain_text("@wikireader")
    expect(page.locator("#subsite-username")).to_be_editable()
    page.locator("#subsite-username").fill("observer")
    role = page.locator("#subsite-role")
    role.select_option(value=role.locator("option").filter(has_text="member").get_attribute("value"))
    confirm(page, page.locator("#subsite-grant"), "@observer")
    expect(assigned).to_contain_text("@observer")
    expect(assigned).to_contain_text("@wikireader")
    page.locator("#subsite-slug").fill("archive")
    page.locator("#subsite-title").fill("深空档案馆")
    page.locator("#subsite-owner").fill("observer")
    expect(page.locator("#subsite-status")).to_have_attribute("data-state", "available")
    page.locator("#subsite-owner").blur()
    visual(page, "roles", output)
    page.set_viewport_size({"width": 320, "height": 820})
    page.locator('a[href="#subsite-members"]').press("Enter")
    expect(page.locator("#subsite-members")).to_be_in_viewport()
    expect(page.locator("#subsite-members")).to_be_focused()
    page.set_viewport_size({"width": 1440, "height": 900})
    user_filter = page.locator("#subsite-filter")
    user_filter.fill("observer")
    user_filter.press("Enter")
    expect(assigned).not_to_contain_text("@wikireader")
    expect(assigned).to_contain_text("@observer")
    confirm(page, assigned.get_by_role("button"), "@observer")
    expect(assigned).not_to_contain_text("@observer")
    page.get_by_role("button", name="显示全部").click()
    expect(assigned).to_contain_text("@wikireader")
    confirm(page, page.locator("#subsite-create"), "@observer")
    expect(assigned).to_contain_text("@observer")
    expect(assigned).not_to_contain_text("@wikireader")
    picker = page.locator("#subsite-select")
    picker.select_option(value=picker.locator("option").filter(has_text="polar.localhost").get_attribute("value"))
    expect(assigned).to_contain_text("@wikireader")
    expect(assigned).not_to_contain_text("@observer")
    print("PASS last-admin protection, grant, exact filter, revoke, switch between sites", flush=True)


def delegates(browser, base, password, env):
    child = base.replace("localhost", "polar.localhost")
    page = local_page(browser, base)
    try:
        login(page, child, "wikireader", password)
        page.goto(child + "/-/console/site")
        expect(page.locator("#site-title")).to_be_editable()
        for field in ("slug", "domain", "media_domain"):
            expect(page.locator("#site-" + field)).not_to_be_editable()
        expect(page.locator("#site-address-note")).to_be_visible()
        expect(page.locator(LINK)).to_have_count(0)
        page.goto(child + PATH)
        expect(page.locator("#console-main h1")).to_be_visible()
        expect(page.locator("#subsite-console")).to_have_count(0)
    finally:
        page.context.close()

    # Only the right to review membership applications on the primary site.
    sql(env, """
        INSERT INTO web_role_permissions (role_id, permission_id)
        SELECT r.id, p.id FROM web_role r JOIN web_site s ON s.id = r.site_id
        CROSS JOIN auth_permission p JOIN django_content_type c ON c.id = p.content_type_id
        WHERE s.slug = 'wikit' AND r.slug = 'member' AND c.app_label = 'web'
          AND c.model = 'roles' AND p.codename = 'review_membership_applications'
        ON CONFLICT DO NOTHING;
        INSERT INTO web_user_roles (user_id, role_id)
        SELECT u.id, r.id FROM web_user u CROSS JOIN web_role r JOIN web_site s ON s.id = r.site_id
        WHERE s.slug = 'wikit' AND r.slug = 'member' AND u.username = 'observer'
        ON CONFLICT DO NOTHING;
    """)
    page = local_page(browser, base)
    try:
        login(page, base, "observer", password)
        page.goto(base + "/-/console")
        expect(page.locator("#workbench-title")).to_be_visible()
        expect(page.locator(LINK)).to_have_count(0)
        expect(page.locator("[data-console-stat]")).to_have_count(1)
        with page.expect_response("**/pw-api/console/tickets/list?type=application*") as result:
            page.locator('#console-sections a[href="/-/console/tickets"]').click()
        assert result.value.status == 200
        expect(page.get_by_role("button", name="工单", exact=True)).to_have_count(0)
        expect(page.get_by_role("button", name="入站申请", exact=True)).to_be_visible()
        print("PASS site operator address lock, hidden platform route, application-only reviewer", flush=True)
    finally:
        page.context.close()


def page_staff(browser, base, password, operator):
    child = base.replace("localhost", "polar.localhost")
    admin, editor = local_page(browser, base), local_page(browser, base)

    def save_role():
        with admin.expect_response("**/pw-api/console/roles/save") as saved:
            admin.get_by_role("button", name="保存", exact=True).click()
        assert saved.value.status == 200, saved.value.text()
        expect(admin.get_by_role("button", name="pagecrew", exact=True)).to_be_visible()
        return saved.value.request.post_data_json

    try:
        login(admin, child, "wikireader", password)
        admin.goto(child + "/-/console/roles")
        admin.get_by_role("button", name="新建角色", exact=True).click()
        admin.locator("#role-slug").fill("pagecrew")
        admin.locator("#role-name").fill("页面编辑")
        staff = admin.locator("#role-staff")
        staff.check()
        for perm in ("view_articles", "edit_articles"):
            admin.locator(f'label[title^="{perm} "] button').click()
        assert save_role()["is_staff"] is True
        admin.get_by_role("button", name="pagecrew", exact=True).click()
        expect(staff).to_be_checked()
        admin.locator("#role-description").fill("编辑")
        changed = save_role()
        assert "is_staff" not in changed and "permissions" not in changed

        operator.goto(PATH)
        operator.locator("#subsite-username").fill("observer")
        role = operator.locator("#subsite-role")
        role.select_option(value=role.locator("option").filter(has_text="pagecrew").get_attribute("value"))
        confirm(operator, operator.locator("#subsite-grant"), "pagecrew")
        expect(operator.locator("#subsite-assignments")).to_contain_text("pagecrew")
        login(editor, child, "observer", password)
        editor.goto(child + "/-/console")
        expect(editor.locator("#workbench-title")).to_be_visible()
        expect(editor.locator("[data-console-route]")).to_have_count(2)
        expect(editor.locator("[data-console-stat]")).to_have_count(0)
        editor.locator('#console-sections a[href="/-/console/pages"]').click()
        expect(editor.get_by_role("button", name="main", exact=True)).to_be_visible()

        admin.get_by_role("button", name="pagecrew", exact=True).click()
        staff.uncheck()
        assert save_role()["is_staff"] is False
        assert editor.goto(child + "/-/console").status == 403
        print("PASS custom page-only staff: create, grant, restricted tools, edit metadata, remove staff", flush=True)
    finally:
        admin.context.close()
        editor.context.close()


def run(binary, output):
    if output:
        output.mkdir(exist_ok=True, parents=True)
    with tempfile.TemporaryDirectory(prefix="magnetar-subsite-ui-") as tmp, sync_playwright() as pw:
        root = Path(tmp)
        password = secrets.token_urlsafe(24)
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        with database(root) as env:
            bootstrap(binary, root, env, password)
            for args in (["create", "-yes", "-password-stdin"], ["revoke"]):
                subprocess.run([binary, "admin", *args, "-name", "observer", "-data-dir", root / "wiki"],
                               input=password + "\n", text=True, env=env, check=True, stdout=subprocess.DEVNULL)
            with server(binary, root, env) as base, session(browser, base, password) as page:
                expect(page.locator("#workbench-title")).to_be_visible()
                expect(page.locator(LINK)).to_have_count(0)
            env["MAGNETAR_SUBSITE_BASE"] = "localhost"
            with server(binary, root, env) as base, session(browser, base, password) as page:
                provision(page, output)
                grants(page, base, output)
                delegates(browser, base, password, env)
                page_staff(browser, base, password, page)
        browser.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=lambda path: Path(path).resolve())
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    run(args.binary, args.screenshots)
