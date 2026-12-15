"""Community browser checks on a disposable wiki with two separate user sessions."""

import argparse
import os
from pathlib import Path
import re
import secrets
import subprocess
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from editor_library import authenticated_json
from ui import SLUG, TITLE, bootstrap, database, layout, reader_access, server, session, write


WALL = "/-/users/wikiadmin?tab=wall"
BLOG = "/-/blog"
BLOG_TITLE = "夜间观测手记"


def sql(env, command):
    return subprocess.run(["psql", "-XAtq", "-v", "ON_ERROR_STOP=1", "-d", "ui_smoke"],
                          env=env, text=True, input=command, capture_output=True, check=True).stdout.strip()


def responsive(page, name, output):
    page.emulate_media(reduced_motion="reduce")
    for width in (375, 1440):
        layout(page, name, width, output)
    page.emulate_media(reduced_motion="no-preference")


def workbench(page, output):
    page.goto("/-/console")
    panel = page.locator('section[aria-labelledby="workbench-title"]')
    for group in ("wiki", "community", "content"):
        expect(panel.locator(f'[data-group="{group}"]')).to_be_visible()
    for name, path in (("主题管理", "/-/console/themes"), ("顶部导航", "/nav:top/edit/true"),
                       ("侧栏导航", "/nav:side/edit/true"), ("页面管理", "/-/console/pages"),
                       ("社区博客", BLOG)):
        expect(panel.get_by_role("link", name=name, exact=True)).to_have_attribute("href", path)
    responsive(page, "workbench", output)
    search = panel.get_by_role("searchbox", name="筛选工具")
    search.fill("主题管理")
    expect(panel.locator("nav a")).to_have_count(1)
    search.fill("no-such-tool")
    expect(panel.get_by_role("status")).to_be_visible()
    search.fill("")
    name = panel.locator("#workbench-page")
    name.fill(SLUG)
    with page.expect_response(lambda r: urlsplit(r.url).path == "/pw-api/modules") as duplicate:
        name.press("Enter")
    assert duplicate.value.status == 400
    expect(panel.get_by_role("alert")).to_contain_text("此页面已存在")
    name.fill("new-from-workbench")
    panel.get_by_role("button", name="进入编辑器").click()
    page.wait_for_url("**/new-from-workbench/edit/true")
    expect(page.locator("#edit-page-textarea")).to_be_visible()
    print("PASS workbench routes, filtering, duplicate warning and new page editor", flush=True)


def history(page):
    page.goto("/" + SLUG)
    page.locator("#history-button").click()
    expect(page.locator("#revision-list tr[id^=revision-row-]")).to_have_count(2)
    return page.locator("#revision-list .mw-revision-thanks")


def thanks(admin, member, output):
    expect(history(admin)).to_have_count(0)
    buttons = history(member)
    expect(buttons).to_have_count(2)
    dialog = member.locator("dialog.mw-thanks-dialog")
    buttons.first.press("Enter")
    expect(dialog).to_be_visible()
    member.keyboard.press("Escape")
    expect(dialog).to_have_count(0)
    expect(buttons.first).to_be_focused()
    buttons.first.click()
    expect(dialog).to_contain_text("wikiadmin")
    if output:
        member.screenshot(path=output / "revision-thanks.png", animations="disabled")
    path = f"/pw-api/articles/{SLUG}/thanks"
    with member.expect_response(lambda r: urlsplit(r.url).path == path) as sent:
        dialog.locator("[data-send-thanks]").click()
    assert sent.value.ok and sent.value.json()["sent"]
    expect(buttons.first).to_have_attribute("aria-disabled", "true")
    payload = sent.value.request.post_data_json
    # Retrying a successful request must not produce a second notification.
    assert authenticated_json(member, path, payload) == [200, {"sent": True}]
    assert authenticated_json(admin, path, payload)[0] == 403
    buttons = history(member)
    expect(buttons.first).to_have_text("已感谢")
    expect(buttons.last).to_be_enabled()
    admin.goto("/-/notifications/all")
    admin.get_by_text("感谢", exact=True).click()
    notice = admin.get_by_text(re.compile("wikireader 感谢你对"))
    expect(notice).to_have_count(1)
    expect(notice).to_contain_text(TITLE)
    print("PASS cancel and send thanks, self exclusion, retry, persistence and author notification", flush=True)


def wall_submit(page, form, text=None):
    if text is not None:
        form.locator("textarea[name=body]").fill(text)
    with page.expect_navigation(wait_until="domcontentloaded"):
        form.locator("button[type=submit]").click()


def wall(admin, member, output):
    text = "你好，<b>观测员</b> 🌙"
    reply = "欢迎一起记录流星雨！"
    member.goto(WALL)
    wall_submit(member, member.locator(".mw-wall-compose"), text)
    expect(member).to_have_url(re.compile(r"#wall-\d+$"))
    member.reload()
    expect(member.locator(".mw-wall-body")).to_have_text(text)
    expect(member.locator(".mw-wall-body b")).to_have_count(0)
    admin.goto(WALL)
    form = admin.locator(".mw-wall-reply")
    form.locator("summary").click()
    wall_submit(admin, form, reply)
    posts = admin.locator(".mw-wall-item")
    expect(posts).to_have_count(2)
    expect(posts.first).to_contain_text(text)
    expect(posts.first).to_contain_text(reply)
    responsive(admin, "message-wall", output)
    member.reload()
    expect(member.locator(".mw-wall-item").first.locator(".mw-wall-delete")).to_have_count(0)
    form = posts.last.locator(".mw-wall-delete")
    form.locator("summary").click()
    wall_submit(admin, form)
    member.reload()
    expect(member.locator(".mw-wall-body")).to_have_text(reply)
    expect(member.locator("#wall")).not_to_contain_text(text)
    print("PASS public wall, literal text, owner replies, deletion rights and excerpt removal", flush=True)


def discussion(page):
    page.goto("/" + SLUG)
    page.locator("#discuss-button").click()
    area = page.locator('.mw-tool-panel[data-tool="comments"]')
    expect(area).to_be_visible()
    return area


def comments(admin, member, env, output):
    source = "这一段的出处是什么？"
    answer = "资料在附录中。"
    panel = discussion(member)
    field = member.locator("#mw-comment-source")
    expect(field).to_be_visible()
    expect(member.locator("#mw-comment-submit")).to_be_disabled()
    assert sql(env, "SELECT count(*) FROM web_forumthread WHERE article_id IS NOT NULL;") == "0"
    field.fill(source)
    panel.locator(".action-area-close").click()
    expect(panel).to_have_count(0)
    expect(member.locator("#discuss-button")).to_be_focused()
    member.locator("#discuss-button").click()
    expect(field).to_have_value(source)
    expect(member.locator("#mw-comment-submit")).to_be_enabled()
    field.press("Control+Enter")
    expect(panel.locator(".mw-comment-post")).to_contain_text(source)
    expect(field).to_have_value("")
    expect(member.locator("#discuss-button")).to_contain_text("(1)")
    panel = discussion(admin)
    panel.locator(".mw-comment-reply").click()
    expect(admin.locator("#mw-comment-source")).to_be_focused()
    admin.locator("#mw-comment-source").fill(answer)
    admin.locator("#mw-comment-submit").click()
    posts = panel.locator(".mw-comment-post")
    expect(posts).to_have_count(2)
    expect(posts.filter(has_text=answer)).to_be_visible()
    expect(admin.locator("#discuss-button")).to_contain_text("(2)")
    assert sql(env, """
        SELECT count(*) FROM web_forumpost p JOIN web_forumpost original
        ON original.id = p.reply_to_id AND original.thread_id = p.thread_id;
    """) == "1"
    responsive(admin, "article-comments", output)
    admin.locator("#mw-comment-forum").click()
    expect(admin.locator("#page-content")).to_contain_text(source)
    expect(admin.locator("#page-content")).to_contain_text(answer)
    print("PASS lazy comments, draft retention, member post, threaded admin reply and shared forum", flush=True)


def blog(admin, member, output):
    admin.goto("/-/console")
    admin.locator('section[data-group=content] a[href="/-/blog"]').click()
    expect(admin.locator(".mw-blog-empty")).to_be_visible()
    member.goto(BLOG)
    member.locator(".mw-blog-write").click()
    member.wait_for_url(re.compile(r"/blog:[^/]+/edit/true$"))
    expect(member.locator("#edit-page-title")).to_have_value("")
    member.locator("#edit-page-title").fill(BLOG_TITLE)
    member.locator("#edit-page-textarea").fill("今晚看见了 **双子座流星雨**。")
    with member.expect_navigation(wait_until="domcontentloaded"):
        member.locator("#edit-save-button").click()
    expect(member.locator("#page-content")).to_contain_text("双子座流星雨")
    expect(member.locator('#breadcrumbs a[href="/-/blog"]')).to_be_visible()
    article = urlsplit(member.url).path
    admin.reload()
    entry = admin.locator(".mw-blog-post")
    expect(entry.locator("h2 a")).to_have_text(BLOG_TITLE)
    expect(entry.locator("h2 a")).to_have_attribute("href", article)
    month = entry.locator("time").get_attribute("datetime")[:7]
    entry.locator(".mw-blog-authors a").click()
    expect(admin.locator(".mw-blog-main h1")).to_contain_text("wikireader")
    filters = admin.locator(".mw-blog-filters")
    filters.locator("[name=q]").fill("观测")
    filters.locator("[name=month]").fill(month)
    filters.locator("button[type=submit]").click()
    expect(entry.locator("h2 a")).to_have_text(BLOG_TITLE)
    expect(admin.locator(".mw-blog-main h1")).to_contain_text("wikireader")
    responsive(admin, "community-blog", output)
    filters.locator("[name=month]").fill("2000-01")
    filters.locator("button[type=submit]").click()
    expect(admin.locator(".mw-blog-empty")).to_be_visible()
    admin.goto("/-/users/wikireader")
    admin.locator('a[href^="/-/blog?author="]').first.click()
    entry.locator("h2 a").click()
    expect(admin.locator("#page-content")).to_contain_text("双子座流星雨")
    print("PASS blog via native editor, author page, month and keyword filters, profile link", flush=True)


def anonymous(page):
    page.context.clear_cookies()
    page.goto(BLOG)
    expect(page.locator(".mw-blog-post h2 a")).to_have_text(BLOG_TITLE)
    expect(page.locator(".mw-blog-write")).to_have_count(0)
    assert page.request.get(BLOG + "?write=1").status == 403
    page.goto(WALL)
    expect(page.locator(".mw-wall-body")).to_be_visible()
    expect(page.locator(".mw-wall-compose, .mw-wall-reply, .mw-wall-delete")).to_have_count(0)
    panel = discussion(page)
    expect(panel.locator(".mw-comment-post")).to_have_count(2)
    expect(panel.locator("#mw-comment-source, .mw-comment-reply")).to_have_count(0)
    expect(history(page)).to_have_count(0)
    print("PASS guests read posts, comments and walls without write controls or thanks", flush=True)


def run(args):
    if args.screenshots:
        args.screenshots.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="magnetar-community-") as tmp, sync_playwright() as pw:
        root = Path(tmp)
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        password = secrets.token_urlsafe(24)
        with database(root) as env:
            bootstrap(args.previous or args.binary, root, env, password)
            # Give the second test account normal contributor rights, not admin rights.
            sql(env, """
                INSERT INTO web_user_roles (user_id, role_id)
                SELECT u.id, r.id FROM web_user u CROSS JOIN web_role r
                JOIN web_site s ON s.id = r.site_id
                WHERE u.username = 'wikireader' AND s.slug = 'wikit' AND r.slug = 'member'
                ON CONFLICT DO NOTHING;
            """)
            if args.previous:
                with server(args.previous, root, env) as base, session(browser, base, password) as old:
                    write(old, create=True)
            with server(args.binary, root, env) as base, session(browser, base, password) as admin, \
                    session(browser, base, password) as member:
                if not args.previous:
                    write(admin, create=True)
                write(admin, create=False)
                reader_access(member, password)
                workbench(admin, args.screenshots)
                thanks(admin, member, args.screenshots)
                wall(admin, member, args.screenshots)
                comments(admin, member, env, args.screenshots)
                blog(admin, member, args.screenshots)
                anonymous(member)
        browser.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=lambda path: Path(path).resolve())
    parser.add_argument("--previous", type=lambda path: Path(path).resolve())
    parser.add_argument("--screenshots", type=Path)
    run(parser.parse_args())
