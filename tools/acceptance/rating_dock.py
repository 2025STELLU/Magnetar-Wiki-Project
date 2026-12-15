"""Check confirmed ratings in Chromium against a disposable PostgreSQL wiki."""
import argparse
import os
from pathlib import Path
import secrets
import tempfile
import time
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import Error, expect, sync_playwright

from community import sql
from subsite_isolation import api, login
from ui import bootstrap, database, server


SLUG = "rating-dock-acceptance"
SOURCE = "+ 评分交互验收\n\n这是一篇测试条目。\n\n[[module Rate]]"
PANEL = '.mw-tool-panel[data-tool="rating"]'
DOCK = "#pagerate-button"


def new_page(browser, base, password=None, username=None, mobile=False):
    width, height = (390, 844) if mobile else (1440, 900)
    ctx = browser.new_context(base_url=base, locale="zh-CN", service_workers="block",
                              viewport={"width": width, "height": height},
                              screen={"width": width, "height": height},
                              is_mobile=mobile, has_touch=mobile, reduced_motion="reduce")

    def local(route):
        url = urlsplit(route.request.url)
        if url.scheme == "http" and url.port == urlsplit(base).port and url.hostname in ("localhost", "media.localhost"):
            route.continue_()
        else:
            route.abort()

    ctx.route("**/*", local)
    page = ctx.new_page()
    page.set_default_timeout(6000)
    if username:
        login(page, base, username, password)
    return page


def open_rating(page, reload=True):
    if reload:
        page.goto("/" + SLUG)
    page.locator(DOCK).click()
    area = page.locator(PANEL)
    expect(area).to_be_visible()
    return area


def button(area, name):
    return area.get_by_role("button", name=name, exact=True)


def totals(page, total, tally=None):
    expected = f"{total:+d}"
    expect(page.locator(DOCK)).to_contain_text(expected)
    expect(page.locator(f"{PANEL} .number")).to_have_text(expected)
    if tally is not None:
        expect(page.locator(f"{PANEL} #who-rated-page-area h2")).to_have_text(f"其他用户的评分 ({tally})")


def stored(env, count, value):
    found = sql(env, f"""SELECT count(*), COALESCE(sum(v.rate), 0)
                        FROM web_vote v JOIN web_article a ON a.id = v.article_id WHERE a.name = '{SLUG}'""")
    assert found == f"{count}|{value}", found


def screenshot(page, output, name):
    if output:
        page.locator(DOCK).scroll_into_view_if_needed()
        page.locator(PANEL).scroll_into_view_if_needed()
        page.screenshot(path=output / name)


def race(member, env):
    held_reads = []
    held_votes = []
    writes = []
    force_error = False

    def handle(route):
        data = route.request.post_data_json
        action = data.get("method")
        if action == "get_votes" and not held_reads:
            response = route.fetch()
            held_reads.append((route, response))
        elif action == "rate":
            writes.append(data["params"]["value"])
            if force_error:
                route.fulfill(status=503, json={"error": "本地模拟：评分暂不可用"})
            elif not held_votes:
                held_votes.append((route, route.fetch()))
            else:
                route.continue_()
        else:
            route.continue_()

    def await_held(entries):
        deadline = time.monotonic() + 5
        while not entries and time.monotonic() < deadline:
            member.wait_for_timeout(20)
        assert entries, "Timed out waiting for the intercepted response"

    member.route("**/pw-api/modules", handle)
    area = open_rating(member)
    await_held(held_reads)
    button(area, "喜欢").tap()
    await_held(held_votes)
    expect(area.get_by_role("status")).to_have_text("正在保存评分…")
    expect(button(area, "喜欢")).to_have_attribute("aria-disabled", "true")
    # While the real write response is held, the user only sees the prior confirmed number.
    totals(member, 0)
    stored(env, 1, 1)
    bounds = button(area, "不喜欢").bounding_box()
    member.touchscreen.tap(bounds["x"] + bounds["width"] / 2, bounds["y"] + bounds["height"] / 2)
    member.locator("#favourite-button").tap()
    expect(member.locator('.mw-tool-panel[data-tool="favourite"]')).to_be_visible()
    open_rating(member, reload=False)
    expect(area.get_by_role("status")).to_have_text("正在保存评分…")
    totals(member, 0)
    assert writes == [1], writes
    route, response = held_votes[0]
    route.fulfill(response=response)
    totals(member, 1, 1)
    expect(button(area, "喜欢")).to_have_attribute("aria-pressed", "true")
    assert held_reads and held_reads[0][1].json()["rating"] == 0
    # The read returning a zero was started before the write; it has no authority over +1.
    try:
        held_reads[0][0].fulfill(response=held_reads[0][1])
    except Error:
        pass  # Browser discarded the aborted request.
    totals(member, 1, 1)

    force_error = True
    button(area, "不喜欢").tap()
    expect(area.get_by_role("alert")).to_contain_text("本地模拟：评分暂不可用")
    totals(member, 1, 1)
    stored(env, 1, 1)
    button(area, "重新加载评分").click()
    expect(area.get_by_role("alert")).to_have_count(0)
    totals(member, 1, 1)
    assert writes == [1, -1], writes  # Refresh did not resend a failed write.
    member.unroute("**/pw-api/modules", handle)
    print("PASS touch, confirmed-only totals, write lock across tabs, stale read suppression and 503 recovery", flush=True)


def exercise(admin, member, guest, env, output):
    errors = []
    for page in (admin, member, guest):
        page.on("pageerror", lambda e: errors.append(str(e)))
    api(admin, "/pw-api/articles/new", "POST", {"pageId": SLUG, "title": "评分交互验收", "source": SOURCE}, expected=201)

    guest_area = open_rating(guest)
    expect(button(guest_area, "喜欢")).to_have_count(0)
    login_link = guest_area.get_by_role("link", name="登录后评分")
    expect(login_link).to_be_visible()
    assert urlsplit(parse_qs(urlsplit(login_link.get_attribute("href")).query)["to"][0]).path == "/" + SLUG
    totals(guest, 0)
    expect(guest.locator("#page-content .rateup a")).to_be_hidden()
    expect(guest.locator("#page-content a.mw-legacy-rating-note")).to_be_visible()
    race(member, env)

    admin_area = open_rating(admin)
    totals(admin, 1, 1)
    button(admin_area, "喜欢").press("Space")
    totals(admin, 2, 2)
    stored(env, 2, 2)
    # Another browser's initial page is already old, but opening the panel refreshes both values.
    member.locator("#favourite-button").click()
    member_area = open_rating(member, reload=False)
    totals(member, 2, 2)
    button(member_area, "不喜欢").tap()
    totals(member, 0, 0)
    stored(env, 2, 0)
    expect(member.locator("#page-content .number")).to_have_text("+0")
    screenshot(member, output, "ratings-mobile-split.png")
    button(member_area, "取消评分").tap()
    totals(member, 1, 1)
    stored(env, 1, 1)
    expect(button(member_area, "取消评分")).to_have_attribute("aria-disabled", "true")
    member_area = open_rating(member)
    totals(member, 1, 1)
    screenshot(member, output, "ratings-mobile-retract.png")

    admin_area = open_rating(admin)
    button(admin_area, "重置评分").click()
    admin.get_by_text("是的，我确认重置", exact=True).click()
    totals(admin, 0)
    stored(env, 0, 0)
    expect(admin_area.locator("#who-rated-page-area h2")).to_have_count(0)

    # Retain the existing wikitext Rate module and refresh the dock after its confirmed vote.
    admin.locator("#page-content .rateup a").click()
    totals(admin, 1, 1)
    stored(env, 1, 1)
    assert not errors, errors
    print("PASS two accounts +1/+1, split vote, withdraw and readback, admin reset, inline modules and no JS errors", flush=True)


def stars_and_denied(admin, member, guest, env, output):
    sql(env, """UPDATE web_settings SET rating_mode='stars'
                WHERE site_id=(SELECT id FROM web_site WHERE slug='wikit')""")
    api(admin, f"/pw-api/articles/{SLUG}/votes", "DELETE")
    member_area = open_rating(member)
    rating = member_area.get_by_role("combobox", name="选择星级")
    rating.select_option("4.5")
    button(member_area, "提交评分").tap()
    expect(member.locator(DOCK)).to_contain_text("(4.5)")
    expect(member_area.locator(".w-stars-rate-rating .w-stars-rate-number")).to_have_text("4.5")
    stored(env, 1, 4.5)

    admin_area = open_rating(admin)
    rating = admin_area.get_by_role("combobox", name="选择星级")
    rating.select_option("3.5")
    button(admin_area, "提交评分").press("Enter")
    expect(admin.locator(DOCK)).to_contain_text("(4.0)")
    expect(admin_area.locator(".w-stars-rate-rating .w-stars-rate-number")).to_have_text("4.0")
    expect(admin.locator("#page-content .w-stars-rate-rating .w-stars-rate-number")).to_have_text("4.0")
    expect(admin_area.locator("#who-rated-page-area h2")).to_have_text("其他用户的评分 (4.0)")
    stored(env, 2, 8)
    screenshot(admin, output, "ratings-stars.png")

    sql(env, """DELETE FROM web_user_roles WHERE user_id=(SELECT id FROM web_user WHERE username='wikireader')
                AND role_id IN (SELECT r.id FROM web_role r JOIN web_site s ON r.site_id=s.id
                                WHERE r.slug='member' AND s.slug='wikit')""")
    member_area = open_rating(member)
    expect(member_area).to_contain_text("没有本页的评分权限")
    expect(member_area.get_by_role("combobox")).to_have_count(0)
    expect(member_area.get_by_role("link", name="登录后评分")).to_have_count(0)
    guest_area = open_rating(guest)
    expect(guest_area.get_by_role("link", name="登录后评分")).to_be_visible()
    expect(guest_area.get_by_role("combobox")).to_have_count(0)
    expect(guest.locator("#page-content .w-stars-rate-cancel")).to_be_hidden()
    stored(env, 2, 8)
    screenshot(guest, output, "ratings-guest.png")
    print("PASS half-stars, keyboard submit, actual guest and read-only signed-in presentation", flush=True)


def run(binary, output):
    if output:
        output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="magnetar-rating-dock-") as temp, sync_playwright() as pw:
        root, password = Path(temp), secrets.token_urlsafe(24)
        with database(root) as env:
            bootstrap(binary, root, env, password)
            sql(env, """
                INSERT INTO web_user_roles (user_id, role_id)
                SELECT u.id, r.id FROM web_user u CROSS JOIN web_role r JOIN web_site s ON s.id = r.site_id
                WHERE u.username = 'wikireader' AND s.slug = 'wikit' AND r.slug = 'member'
                ON CONFLICT DO NOTHING;
            """)
            with server(binary, root, env) as base:
                browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
                admin = new_page(browser, base, password, "wikiadmin")
                member = new_page(browser, base, password, "wikireader", mobile=True)
                guest = new_page(browser, base, mobile=True)
                try:
                    exercise(admin, member, guest, env, output)
                    stars_and_denied(admin, member, guest, env, output)
                finally:
                    browser.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    run(args.binary.resolve(), args.screenshots)
