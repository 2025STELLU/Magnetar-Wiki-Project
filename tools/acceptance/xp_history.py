"""Exercise the private account ledger on a fresh, disposable wiki only."""

import argparse
import os
from pathlib import Path
import secrets
import tempfile
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect, sync_playwright

from community import sql
from subsite_isolation import SUBSITES, api, local_page, login
from ui import bootstrap, database, layout, server


EDIT = "/-/profile/edit"
HISTORY = EDIT + "?tab=xp"


def private(response, status=200):
    assert response.status == status, (response.url, response.status)
    assert "cookie" in response.headers["vary"].lower()
    assert {"private", "no-store"} <= {s.strip() for s in response.headers["cache-control"].split(",")}


def balances(env):
    return sql(env, """
        SELECT u.username, u.xp, u.level, count(a.user_id), sum(a.amount)
        FROM web_user u LEFT JOIN magnetar_xp_ledger a ON a.user_id = u.id
        WHERE u.username IN ('wikireader', 'wikiadmin')
        GROUP BY u.id ORDER BY u.id;
    """)


def exercise(browser, base, env, password, output):
    admin, member, guest = (local_page(browser, base) for _ in range(3))
    errors = []
    for page in (admin, member, guest):
        page.on("pageerror", lambda err: errors.append(str(err)))
    response = guest.goto(base + HISTORY + "&user_id=9")
    private(response.request.redirected_from.response(), 302)
    assert urlsplit(guest.url).path == "/-/login" and parse_qs(urlsplit(guest.url).query)["to"] == [HISTORY]
    expect(guest.locator(".xp-history")).to_have_count(0)
    login(admin, base, "wikiadmin", password)
    login(member, base, "wikireader", password)
    api(admin, SUBSITES, "POST", {"slug": "polar", "title": "Polar", "owner": "wikireader"}, expected=201)
    polar = base.replace("localhost", "polar.localhost")
    child = member.context.new_page()
    login(child, polar, "wikireader", password)

    # Real check-in on the main site and real page creation on the sibling.
    first = api(member, "/pw-api/checkin/", "POST", {})
    assert first["xp_awarded"] > 0 and api(member, "/pw-api/checkin/", "POST", {})["xp_awarded"] == 0
    api(child, "/pw-api/articles/new", "POST", {
        "pageId": "private-probe-page", "title": "XP sample", "source": "Fixture",
    }, expected=201)
    member.goto(base + EDIT)
    expect(member.locator(".xp-history")).to_have_count(0)
    with member.expect_navigation(wait_until="domcontentloaded") as nav:
        member.get_by_role("link", name="我的经验", exact=True).press("Enter")
    private(nav.value)
    section = member.locator(".xp-history")
    expect(section.locator("tbody tr").filter(has_text="每日签到")).to_have_count(1)
    expect(section).to_contain_text("每日登录")
    expect(section).to_contain_text("新建页面")
    expect(section).to_contain_text("跨分站共享")
    assert "private-probe-page" not in nav.value.text()
    expected = sql(env, "SELECT xp FROM web_user WHERE username='wikireader';")
    expect(section.locator("strong")).to_have_text(expected + " XP")
    private(child.goto(polar + HISTORY))
    assert child.locator(".xp-history").inner_text() == section.inner_text()
    print("PASS single check-in, real creation and the same account balance and rows on two sites")

    # Unknown source, raw references and someone else's activity must stay private.
    sql(env, """
        WITH inserted AS (
            INSERT INTO magnetar_xp_ledger(user_id, day, source, ref_id, amount, created_at)
            SELECT u.id, CURRENT_DATE, d.src, 'never-render:901234567', d.n, now()
            FROM web_user u CROSS JOIN (VALUES
                ('article_edit', 2), ('checkin_streak', 7), ('forum_thread', 3),
                ('forum_post', 1), ('rating_received', 2), ('unknown-private-source', 37)
            ) AS d(src, n)
            WHERE u.username = 'wikireader'
            RETURNING user_id, amount
        )
        UPDATE web_user SET xp = web_user.xp + t.xp FROM
            (SELECT user_id, sum(amount) AS xp FROM inserted GROUP BY user_id) t
        WHERE id = t.user_id;
    """)
    before = balances(env)
    response = member.reload()
    private(response)
    for hidden in ("unknown-private-source", "never-render", "901234567", "ref_id",
                   "user_id", "author_id", "data-user-id", "site_id", "wikiadmin",
                   "rating_received", "article_edit", "checkin_streak", "private-probe-page"):
        assert hidden not in response.text(), hidden
    expect(section.locator("a,form,input,button")).to_have_count(0)
    for source in ("编辑页面", "连续签到奖励", "发表论坛主题", "回复论坛主题", "页面收到好评", "其他经验变动"):
        expect(section).to_contain_text(source)
    recorded = sql(env, "SELECT day FROM magnetar_xp_ledger WHERE source = 'unknown-private-source';")
    expect(section.locator("time").first).to_have_attribute("datetime", recorded)
    expect(section.locator("tr").filter(has_text="其他经验变动")).to_contain_text("+37")
    admin_response = admin.goto(base + HISTORY)
    private(admin_response)
    assert "wikireader" not in admin_response.text()
    expect(admin.locator(".xp-history")).not_to_contain_text("+37")
    for p in (admin, guest):
        p.goto(base + "/-/users/wikireader?tab=xp")
        expect(p.locator(".xp-history")).to_have_count(0)
    for extra in ("&user_id=1", "&username=wikireader", "&site_id=1", "&limit=999", "&tab=email"):
        private(admin.context.request.get(base + HISTORY + extra), 400)
    private(member.context.request.post(base + HISTORY), 405)
    head = member.context.request.head(base + HISTORY)
    private(head)
    assert not head.body()
    assert before == balances(env)
    print("PASS anonymous redirect, no user selector, no refs, no profile disclosure, no writes and no caching")

    member.emulate_media(reduced_motion="reduce")
    for width in (320, 390, 768, 1440):
        layout(member, "xp", width, None)
        assert section.evaluate("e => e.scrollWidth <= e.clientWidth")
        if output and width in (390, 1440):
            member.screenshot(path=output / f"xp-{width}.png", full_page=True)
    assert not errors, errors
    print("PASS keyboard navigation, 320/390/768/1440 widths, reduced motion and no page errors")


def run(binary, output):
    if output:
        output.mkdir(exist_ok=True, parents=True)
    with tempfile.TemporaryDirectory(prefix="magnetar-xp-") as tmp, sync_playwright() as pw:
        root, password = Path(tmp), secrets.token_urlsafe(24)
        with database(root) as env:
            bootstrap(binary, root, env, password)
            env["MAGNETAR_SUBSITE_BASE"] = "localhost"
            with server(binary, root, env) as base:
                browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
                try:
                    exercise(browser, base, env, password, output)
                finally:
                    browser.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    run(args.binary.resolve(), args.screenshots)
