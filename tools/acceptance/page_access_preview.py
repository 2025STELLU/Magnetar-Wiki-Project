"""Compare the console's read-only preview with real page edits on a disposable wiki."""

import argparse
from http.client import HTTPConnection
import os
from pathlib import Path
import secrets
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from community import sql
from subsite_isolation import ACL, ARTICLE, SLUG, SUBSITES, api, local_page, login
from ui import bootstrap, database, layout, server


def boundaries(admin, reader, base, password):
    # Even a personal edit grant cannot bypass the homepage protection.
    home = "/pw-api/console/pages/permissions?name=main"
    initial = api(reader, "/pw-api/articles/main")["source"]
    acl = api(admin, home)
    assert acl["protected"] and not acl["rules"]
    api(admin, home, "PUT", {
        "page_id": acl["page_id"], "revision": acl["revision"],
        "rules": [{"username": "wikireader", "permission": "edit_articles", "allowed": True}],
    })
    acl = api(admin, home)
    decision = api(admin, home.replace("permissions?", "permissions/preview?"), "POST", {
        "page_id": acl["page_id"], "revision": acl["revision"], "as": "member", "rule": 0,
    })
    assert decision["read"]["allowed"] and decision["edit"] == {"allowed": False, "reason": "protected"}
    api(reader, "/pw-api/articles/main", "PUT", {"pageId": "main", "source": "Wrong"}, expected=403)
    assert api(reader, "/pw-api/articles/main")["source"] == initial
    print("PASS homepage readable but protected even with a personal edit grant")

    # The same account can manage the sibling only. Page IDs and saved
    # revisions cannot be carried between identically named pages.
    api(admin, SUBSITES, "POST", {"slug": "polar", "title": "Polar", "owner": "wikireader"}, expected=201)
    child = reader.context.new_page()
    login(child, base.replace("localhost", "polar.localhost"), "wikireader", password)
    api(child, "/pw-api/articles/new", "POST",
        {"pageId": SLUG, "title": "Polar", "source": "Child revision"}, expected=201)
    path = ACL.replace("permissions?", "permissions/preview?")
    source, target = api(admin, ACL), api(child, ACL)
    assert source["page_id"] != target["page_id"] and not target["rules"]
    packet = {"page_id": source["page_id"], "revision": source["revision"], "as": "self"}
    api(reader, path, "POST", packet, expected=403)
    api(child, path, "POST", packet, expected=409)
    packet.update(page_id=target["page_id"], revision=target["revision"])
    assert api(child, path, "POST", packet)["manage"]["allowed"]
    api(admin, path, "POST", packet, expected=409)
    child.close()
    port = urlsplit(base).port
    for media, canonical in (("media", "localhost"), ("media-polar", "polar.localhost")):
        connection = HTTPConnection("127.0.0.1", port, timeout=5)
        try:
            connection.request("POST", path, b'{"as":"guest"}', headers={"Host": f"{media}.localhost:{port}"})
            reply = connection.getresponse()
            assert reply.status == 302 and reply.getheader("Location") == f"//{canonical}:{port}{path}"
            assert not reply.read() and not reply.getheader("Set-Cookie")
        finally:
            connection.close()
    print("PASS same account and slug on two sites; replay refused, media redirects stay local")


def exercise(browser, base, password, env, output):
    admin, reader = local_page(browser, base), local_page(browser, base)
    errors = []
    admin.on("pageerror", lambda error: errors.append(str(error)))
    login(admin, base, "wikiadmin", password)
    login(reader, base, "wikireader", password)
    api(admin, "/pw-api/articles/new", "POST",
        {"pageId": SLUG, "title": "观测站", "source": "First revision"}, expected=201)
    acl = api(admin, ACL)
    member, = [r["id"] for r in acl["roles"] if r["slug"] == "member"]
    api(admin, ACL, "PUT", {
        "page_id": acl["page_id"], "revision": acl["revision"],
        "rules": [
            {"role_id": member, "permission": "edit_articles", "allowed": False},
            {"username": "wikireader", "permission": "tag_articles", "allowed": True},
        ],
    })
    before = api(admin, ACL)
    notes = sql(env, "SELECT count(*) FROM magnetar_admin_log;")
    admin.goto(base + "/-/console/pages")
    admin.get_by_role("button", name=SLUG, exact=True).click()
    admin.locator("#acl-toggle").click()
    subject = admin.locator("#acl-preview-subject")
    check = admin.locator("#acl-preview-check")
    panel = admin.locator('[aria-labelledby="acl-preview-title"]')
    status = panel.get_by_role("status")

    def inspect(label, allowed):
        subject.select_option(label=label)
        with admin.expect_response("**/permissions/preview?*") as reply:
            check.press("Enter")
        assert reply.value.status == 200 and "no-store" in reply.value.headers["cache-control"]
        fields = reply.value.request.post_data_json
        assert set(fields) <= {"page_id", "revision", "as", "rule"}
        assert label not in reply.value.url and set(reply.value.json()) == {"read", "edit", "manage"}
        expect(status.locator("b")).to_have_text(["允许" if v else "不允许" for v in allowed])

    inspect("我自己", (True, True, True))
    inspect("未登录访客", (True, False, False))
    inspect("@wikireader", (True, False, False))
    expect(status.locator('[data-access="edit"]')).to_contain_text("本页角色规则")
    assert before == api(admin, ACL) and notes == sql(env, "SELECT count(*) FROM magnetar_admin_log;")
    api(reader, ARTICLE, "PUT", {"pageId": SLUG, "source": "Should fail"}, expected=403)
    print("PASS saved role denial agrees with actual member edit; preview unchanged ACL and audit count")

    admin.emulate_media(reduced_motion="reduce")
    for width in (320, 390, 768, 1440):
        layout(admin, "permissions", width, None)
        assert panel.evaluate("el => el.scrollWidth <= el.clientWidth")
        if output and width in (390, 1440):
            admin.locator("#acl-toggle + div").screenshot(path=output / f"access-{width}.png")
    print("PASS keyboard checks, reduced motion and no horizontal overflow at 320/390/768/1440")

    admin.locator("#acl-subjects").get_by_role("button", name="@wikireader").click()
    admin.locator("#acl-edit_articles").select_option("allow")
    expect(panel).to_have_count(0)
    expect(admin.get_by_text("有未保存的改动。保存或重新载入后，可核对生效权限。")).to_be_visible()
    assert before == api(admin, ACL)
    admin.locator("#acl-save").click()
    expect(admin.get_by_text("本页权限已保存。")).to_be_visible()
    expect(subject.locator("option")).to_have_count(3)
    inspect("@wikireader", (True, True, False))
    expect(status).to_contain_text("本页的个人规则")
    api(reader, ARTICLE, "PUT", {"pageId": SLUG, "source": "Personal grant"})
    print("PASS draft never previewed as saved; personal rule restores editing in browser and API")

    api(admin, ARTICLE, "PUT", {"pageId": SLUG, "locked": True})
    check.click()
    expect(status).to_contain_text("页面或规则已变更")
    expect(status.locator("dl")).to_have_count(0)
    admin.locator("#acl-reload").click()
    inspect("@wikireader", (True, False, False))
    expect(status).to_contain_text("页面已锁定")
    api(reader, ARTICLE, "PUT", {"pageId": SLUG, "source": "Still locked"}, expected=403)
    print("PASS stale results cleared and lock enforced")

    # Only this last request is held deliberately, to exercise a slow response.
    held = []
    admin.route("**/permissions/preview?*", lambda route: held.append(route), times=1)
    try:
        with admin.expect_request("**/permissions/preview?*") as stale:
            check.click()
        with admin.expect_event("requestfailed", predicate=lambda r: r == stale.value):
            subject.select_option(value="guest")
        assert stale.value.failure == "net::ERR_ABORTED"
        expect(status.locator("dl")).to_have_count(0)
        inspect("未登录访客", (True, False, False))
    finally:
        for route in held:
            route.abort()

    # A proxy redirect must not forward the selection or CSRF token.
    redirected = []
    admin.on("request", lambda r: redirected.append(r) if "/unexpected-redirect" in r.url else None)
    admin.route("**/permissions/preview?*", lambda r: r.fulfill(
        status=307, headers={"Location": "/unexpected-redirect"}), times=1)
    check.click()
    expect(status).to_have_text("未能核对，请重试。")
    assert not redirected
    print("PASS unexpected redirect blocked without forwarding the preview POST")
    boundaries(admin, reader, base, password)
    assert not errors, errors
    print("PASS subject change cancelled a delayed preview; no browser errors")


def run(binary, output):
    if output:
        output.mkdir(exist_ok=True, parents=True)
    with tempfile.TemporaryDirectory(prefix="magnetar-preview-") as tmp, sync_playwright() as pw:
        root, password = Path(tmp), secrets.token_urlsafe(24)
        with database(root) as env:
            bootstrap(binary, root, env, password)
            env["MAGNETAR_SUBSITE_BASE"] = "localhost"
            sql(env, """
                INSERT INTO web_user_roles (user_id, role_id)
                SELECT u.id, r.id FROM web_user u CROSS JOIN web_role r
                JOIN web_site s ON s.id = r.site_id
                WHERE u.username = 'wikireader' AND s.slug = 'wikit' AND r.slug = 'member'
                ON CONFLICT DO NOTHING;
            """)
            with server(binary, root, env) as base:
                browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
                try:
                    exercise(browser, base, password, env, output)
                finally:
                    browser.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    run(args.binary.resolve(), args.screenshots)
