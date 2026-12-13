"""Release smoke using real binaries, an ephemeral PostgreSQL cluster and Chromium."""

import argparse
from contextlib import contextmanager
import os
from pathlib import Path
import secrets
import socket
import subprocess
import tempfile
import time
from urllib.parse import urlsplit
from urllib.request import build_opener, ProxyHandler

from playwright.sync_api import expect, sync_playwright


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


@contextmanager
def database(root):
    # No inherited credentials or cluster/connection overrides.
    env = {k: v for k, v in os.environ.items()
           if not k.startswith(("PG", "MAGNETAR_", "DATABASE_URL"))}
    env["PGPASSWORD"] = secrets.token_urlsafe(24)
    env["PGUSER"] = "smoke"
    env["PGHOST"] = "127.0.0.1"
    env["PGPORT"] = str(port())
    password = root / "pgpass"
    password.write_text(env["PGPASSWORD"] + "\n")
    data = root / "postgres"

    def run(*args):
        subprocess.run(args, env=env, check=True, stdout=subprocess.DEVNULL)

    run("initdb", "-U", "smoke", "--no-sync", "-D", data, "--pwfile", password,
        "--auth=scram-sha-256", "--encoding=UTF8", "--locale=C", "--no-instructions")
    opts = ("-p " + env["PGPORT"] + " -c listen_addresses=127.0.0.1 "
            "-c unix_socket_directories='' -c jit=off")
    run("pg_ctl", "-D", data, "-o", opts, "-l", root / "postgres.log", "-w", "start")
    try:
        run("createdb", "ui_smoke")
        env["DATABASE_URL"] = "postgresql://smoke@127.0.0.1:" + env["PGPORT"] + "/ui_smoke?sslmode=disable"
        yield env
    finally:
        run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop")


def bootstrap(binary, root, env, password):
    def cli(*args, stdin=None):
        subprocess.run([binary, *args, "-data-dir", root / "wiki", "-database", env["DATABASE_URL"]],
                       env=env, input=stdin, text=True, check=True, stdout=subprocess.DEVNULL)

    cli("createsite", "-slug", "wikit", "-domain", "localhost", "-media-domain", "media.localhost",
        "-title", "MagnetarWiki", "-headline", "Local test site")
    cli("seed", "-site", "wikit")
    for name in ("wikiadmin", "wikireader"):
        cli("admin", "create", "-name", name, "-password-stdin", "-yes", stdin=password + "\n")
    cli("admin", "revoke", "-name", "wikireader")


@contextmanager
def server(binary, root, env):
    base = f"http://localhost:{port()}"
    args = [binary, "serve", "-dev", "-listen", str(urlsplit(base).port),
            "-database", env["DATABASE_URL"], "-data-dir", root / "wiki",
            "-update-check=false", "-update-auto=false"]
    with (root / "server.log").open("w+") as log:
        server_process = subprocess.Popen(args, env=env, stdout=log, stderr=subprocess.STDOUT)
        try:
            opener = build_opener(ProxyHandler({}))
            for _ in range(150):
                if server_process.poll() is not None:
                    break
                try:
                    with opener.open(base + "/-/login", timeout=2) as response:
                        if response.status == 200:
                            break
                except OSError:
                    time.sleep(0.1)
            else:
                raise RuntimeError("Server did not respond")
            if server_process.poll() is not None:
                log.seek(0)
                raise RuntimeError("Server exited: " + log.read()[-1500:])
            yield base
        finally:
            if server_process.poll() is None:
                server_process.terminate()
                server_process.wait(timeout=15)


@contextmanager
def session(browser, base, password, modern=False):
    ctx = browser.new_context(base_url=base, locale="zh-CN", service_workers="block",
                              viewport={"width": 1440, "height": 960})
    errors = []

    def local(route):
        dest = urlsplit(route.request.url)
        if dest.hostname in ("localhost", "media.localhost", "127.0.0.1") and dest.port == urlsplit(base).port:
            route.continue_()
        else:
            route.abort()

    ctx.route("**/*", local)
    p = ctx.new_page()
    p.set_default_timeout(9000)
    p.on("pageerror", lambda err: errors.append(str(err)[:200]))
    p.on("response", lambda resp: errors.append(f"{resp.status}: {urlsplit(resp.url).path}")
         if resp.status >= 500 else None)
    try:
        p.goto("/-/console")
        expect(p.locator("#id_username")).to_be_visible()
        if modern:
            p.emulate_media(reduced_motion="reduce")
            layout(p, "login", 375, None)
            layout(p, "login", 1440, None)
            p.emulate_media(reduced_motion="no-preference")
            show = p.locator(".mw-reveal")
            show.press("Enter")
            expect(p.locator("#id_password")).to_have_attribute("type", "text")
            show.press("Enter")
            expect(p.locator("#id_password")).to_have_attribute("type", "password")
        p.locator("#id_username").fill("wikiadmin")
        p.locator("#id_password").fill(password)
        p.locator("#id_password").press("Enter")
        expect(p.locator("main h1").first).to_be_visible()
        yield p
        if errors:
            raise AssertionError(errors)
    except Exception:
        print("At", urlsplit(p.url).path, "browser errors:", errors, flush=True)
        raise
    finally:
        ctx.close()


SLUG = "magnetar-acceptance"
TITLE = "Magnetar Acceptance"
SOURCE = "+ 核心测试\n\nMagnetarAcceptance 原文 **保留**\n\n++ 参考\n\n[[[main|首页]]]"


def write(p, create, through_menu=False):
    if create:
        if through_menu:
            p.goto("/")
            expect(p.locator(".mw-start-hero h1")).to_be_visible()
            p.locator("#mw-create summary").press("Enter")
            name = p.locator("#mw-page-name")
            expect(name).to_be_focused()
            name.fill(SLUG)
            name.press("Enter")
        else:
            p.goto(f"/{SLUG}/edit/true")
        p.locator("#edit-page-title").fill(TITLE)
        content = SOURCE
    else:
        p.goto("/" + SLUG)
        p.locator("#edit-button").click()
        expect(p.locator("#edit-page-textarea")).to_have_value(SOURCE)
        content = SOURCE + "\n\n修订成功"
    p.locator("#edit-page-textarea").fill(content)
    if through_menu:
        p.locator("#edit-page-textarea").press("Control+Enter")
    else:
        p.locator("#edit-preview-button").click()
    expect(p.locator("#page-content")).to_contain_text("MagnetarAcceptance" if create else "修订成功")
    with p.expect_navigation(wait_until="domcontentloaded"):
        p.locator("#edit-save-button").click()
    expect(p.locator("#page-content")).to_contain_text("原文" if create else "修订成功")
    print("PASS", "create + preview + save" if create else "edit + preview + save", flush=True)


def verify(p):
    p.goto("/" + SLUG)
    expect(p.locator("#page-content")).to_contain_text("修订成功")
    expect(p.locator("#page-content a[href='/main']").first).to_be_visible()
    p.goto("/search:site")
    p.locator(".w-search-input").fill("MagnetarAcceptance")
    expect(p.locator(".w-search-result-title").filter(has_text=TITLE).first).to_be_visible()
    print("PASS restart, rendering, internal link and search", flush=True)


def layout(p, label, width, output):
    p.set_viewport_size({"width": width, "height": 900})
    p.evaluate("document.fonts.ready")
    p.evaluate("new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))")
    measurements = p.evaluate("""() => {
        const html = document.documentElement;
        return {
            overflow: html.scrollWidth - html.clientWidth,
            offenders: Array.from(document.body.querySelectorAll('*'))
              .filter(e => e.getBoundingClientRect().right > html.clientWidth + 1)
              .slice(0, 6).map(e => e.id || e.className || e.tagName),
            animation: document.getAnimations()
              .filter(a => a.playState === 'running' && a.effect.getTiming().duration > 30)
              .map(a => a.animationName || a.transitionProperty)
        }
    }""")
    if output:
        p.screenshot(path=output / f"{label}-{width}.png", full_page=True)
    if measurements["overflow"] > 1 or measurements["animation"]:
        raise AssertionError(f"{label}, {width}px, reduced motion: {measurements}")


def surfaces(p, output):
    checks = [
        ("home", "/", "#page-content"),
        ("article", "/" + SLUG, "#page-content"),
        ("search", "/search:site", ".w-search-input"),
        ("missing", "/sample-missing", "#create-it-now-link a"),
        ("forum", "/forum/start", ".forum-start-box"),
        ("profile", "/-/profile/edit", "#id_full_name"),
        ("console", "/-/console/", "#console-main h1"),
        ("users", "/-/console/users", "#console-main h1"),
        ("roles", "/-/console/roles", "#role-category-editor"),
        ("themes", "/-/console/themes", '[data-mw-preset="night"]'),
        ("editor", "/" + SLUG + "/edit/true", "#edit-page-textarea"),
    ]
    errors = []
    p.emulate_media(reduced_motion="reduce")
    for label, path, selector in checks:
        p.goto(path)
        p.locator(selector).first.wait_for()
        if label == "missing":
            link = p.locator("#create-it-now-link a").first.get_attribute("href")
            if link != "/sample-missing/edit/true":
                errors.append(f"Wrong creation link: {link}")
        for width in (1440, 768, 375):
            try:
                layout(p, label, width, output)
            except AssertionError as failure:
                errors.append(str(failure))
    if errors:
        raise AssertionError("\n".join(errors))
    print("PASS", len(checks), "responsive surfaces x 3 widths, reduced motion", flush=True)


def rating_panel(p, output):
    trigger = p.locator("#pagerate-button")
    close = p.locator(".action-area-close").first
    for motion in ("no-preference", "reduce"):
        p.emulate_media(reduced_motion=motion)
        trigger.press("Enter")
        expect(trigger).to_have_attribute("aria-expanded", "true")
        expect(close).to_be_visible()
        if output and motion == "no-preference":
            p.evaluate("window.scrollTo({top: 0, behavior: 'instant'})")
            p.screenshot(path=output / "article-rating.png", full_page=True, animations="disabled")
        close.press("Enter")
        expect(trigger).to_be_focused()
        expect(trigger).to_have_attribute("aria-expanded", "false")
        expect(close).to_be_hidden()
    print("PASS rating panel keyboard close returns to opener, normal and reduced motion", flush=True)


def drawer(p):
    p.set_viewport_size({"width": 375, "height": 812})
    p.goto("/")
    toggle = p.locator("#mw-nav-toggle")
    side = p.locator("#side-bar")
    close = p.locator("#mw-nav-close")
    for motion in ("no-preference", "reduce"):
        p.emulate_media(reduced_motion=motion)
        toggle.press("Enter")
        expect(close).to_be_focused()
        expect(side).to_have_attribute("aria-modal", "true")
        # Sample active transitions before they finish, then reverse mid-flight.
        sliding = side.evaluate("""el => el.getAnimations().some(a =>
            a.transitionProperty === 'transform' && a.effect.getTiming().duration > 30)""")
        if sliding != (motion == "no-preference"):
            raise AssertionError(f"Unexpected drawer transition: {motion}, sliding={sliding}")
        close.press("Enter")
        toggle.press("Enter")
        expect(close).to_be_focused()
        expect(side).to_have_css("opacity", "1")
        expect(p.locator("#main-content")).to_have_js_property("inert", True)
        p.keyboard.press("Escape")
        expect(toggle).to_be_focused()
        expect(toggle).to_have_attribute("aria-expanded", "false")
        expect(side).to_be_hidden()
        expect(p.locator("#mw-shade")).to_be_hidden()
        expect(p.locator("#main-content")).to_have_js_property("inert", False)
    print("PASS rapid drawer reversal and reduced motion at 375px", flush=True)


def console_motion(p, output):
    p.set_viewport_size({"width": 1440, "height": 900})
    p.emulate_media(reduced_motion="no-preference")
    p.goto("/-/console/")
    field = p.locator("#console-main [data-field]").first
    expect(field).to_be_attached()
    if field.evaluate("el => getComputedStyle(el).animationName") == "none":
        raise AssertionError("Missing console illustration animation")
    brand = p.locator('nav:has(#console-menu) a[href="/"]').first
    brand.hover()
    # Settle the finite hover transition before sampling the actual paint.
    brand.evaluate("el => Promise.all(el.getAnimations().map(a => a.finished))")
    background = brand.evaluate("el => getComputedStyle(el).backgroundColor")
    if not background.startswith("rgb(") or max(map(int, background[4:-1].split(","))) > 180:
        raise AssertionError(f"Expected a dark console brand hover, got {background}")
    if output:
        p.screenshot(path=output / "console-hover.png", animations="disabled")
    p.emulate_media(reduced_motion="reduce")
    expect(field).to_have_css("animation-name", "none")
    print("PASS console artwork motion preference and brand hover", background, flush=True)


def default_footer(page):
    notice = page.locator("#license-area")
    expect(page.locator("#footer")).to_contain_text("AGPL-3.0-or-later")
    expect(page.locator("body")).not_to_contain_text("CC BY-SA")
    expect(page.locator("body")).not_to_contain_text("Creative Commons Attribution-ShareAlike 3.0 License")
    expect(page.locator('body a[href*="/licenses/by-sa/"]')).to_have_count(0)
    expect(notice).to_contain_text("CC BY-NC-SA 4.0")
    expect(notice).to_contain_text("第三方")
    expect(notice).to_contain_text("除非本页作者另有明确声明")
    expect(notice).to_contain_text("以其声明为准")
    expect(notice).to_contain_text("软件")
    expect(notice).not_to_contain_text("新增原创")
    expect(notice.locator('a[href="https://creativecommons.org/licenses/by-nc-sa/4.0/"]')).to_be_visible()
    expect(notice.locator('a[rel~="license"]')).to_have_count(0)


def license_fixtures(browser, binary, root, env, output):
    # Only mutate the disposable cluster after all other flows have completed.
    for label, value in (("legacy", ""), ("custom", "保留所有权利")):
        subprocess.run(["psql", "-X", "-v", "ON_ERROR_STOP=1", "-d", "ui_smoke",
                        "-v", "notice=" + value], check=True, env=env, text=True,
                       input="UPDATE web_site SET footer_license = :'notice' WHERE slug = 'wikit';\n")
        with server(binary, root, env) as base:
            page = browser.new_page(base_url=base, locale="zh-CN", viewport={"width": 375, "height": 812})
            try:
                page.route("**/*", lambda route: route.continue_() if
                           route.request.url.startswith(base + "/") else route.abort())
                page.goto("/" + SLUG)
                notice = page.locator("#license-area")
                if value:
                    expect(notice).to_have_text(value)
                else:
                    default_footer(page)
                if output:
                    notice.scroll_into_view_if_needed()
                    page.screenshot(path=output / f"footer-{label}.png")
            finally:
                page.close()
    print("PASS existing unconfigured footer and explicit custom license", flush=True)


def keyboard(p):
    p.set_viewport_size({"width": 375, "height": 812})
    p.goto("/")
    toggle = p.locator("#mw-nav-toggle")
    toggle.press("Enter")
    expect(toggle).to_have_attribute("aria-expanded", "true")
    p.keyboard.press("Escape")
    expect(toggle).to_be_focused()
    expect(toggle).to_have_attribute("aria-expanded", "false")
    p.goto("/-/console")
    menu = p.locator("#console-menu")
    menu.press("Enter")
    expect(menu).to_have_attribute("aria-expanded", "true")
    search = p.locator("#console-find")
    routes = p.locator("#console-sections a[data-console-route]")
    search.press("ArrowDown")
    expect(routes.first).to_be_focused()
    p.keyboard.press("End")
    expect(routes.last).to_be_focused()
    p.keyboard.press("Home")
    expect(routes.first).to_be_focused()
    p.keyboard.press("ArrowUp")
    expect(search).to_be_focused()
    search.fill("roles")
    search.press("Escape")
    expect(search).to_have_value("")
    search.press("Escape")
    expect(menu).to_be_focused()
    expect(menu).to_have_attribute("aria-expanded", "false")
    menu.press("Enter")
    search.fill("pages")
    search.press("Enter")
    p.wait_for_url("**/-/console/pages")
    expect(p.locator("#console-main")).to_be_focused()
    p.set_viewport_size({"width": 1440, "height": 900})
    p.goto("/")
    expect(p.locator("#w-admin-link")).to_be_visible()
    p.keyboard.press("/")
    expect(p.locator("#search-top-box-input")).to_be_focused()
    p.keyboard.press("Escape")
    account = p.locator("#account-topbutton")
    account.press("Enter")
    expect(p.locator("#account-options")).to_be_visible()
    p.keyboard.press("Escape")
    expect(p.locator("#account-options")).to_be_hidden()
    expect(account).to_be_focused()
    print("PASS mobile keyboard menus, focus return, console navigation and search shortcut", flush=True)


def preset(p):
    p.goto("/-/console/themes")
    card = p.locator('[data-mw-preset="night"]')
    card.locator('a[href$="?preset=night"]').click()
    if not p.locator("#id_css").input_value().startswith("/* magnetar:reader */"):
        raise AssertionError("The preset was not copied to the CSS editor")
    p.goto("/-/console/themes")
    with p.expect_response(lambda r: r.request.method == "POST"
                           and urlsplit(r.url).path == "/pw-api/console/themes/activate") as response:
        card.locator("button").first.click()
    if not response.value.ok or response.value.json().get("ok") is not True:
        raise AssertionError("Theme activation failed")
    p.reload()
    expect(card).to_have_attribute("data-active", "true")
    with p.expect_response(lambda r: urlsplit(r.url).path.endswith("/mw-preset-night.css")) as css:
        p.goto("/" + SLUG)
    if not css.value.ok:
        raise AssertionError("Preset CSS missing")
    expect(p.locator("#page-content")).to_contain_text("修订成功")
    print("PASS built-in theme persisted and its stylesheet loaded on article", flush=True)


def forum(p):
    p.set_viewport_size({"width": 1440, "height": 900})
    p.goto("/-/console/forum")
    main = p.locator("#console-main")
    for button, name in (("新建版块", "验收专用版块"), ("新建分类", "验收专用分类")):
        main.get_by_role("button", name=button, exact=True).click()
        main.locator("input").first.fill(name)
        main.get_by_role("button", name="保存", exact=True).click()
        expect(main.get_by_text(name, exact=True).first).to_be_visible()
    p.goto("/forum/start")
    p.locator(".forum-start-box").get_by_role("link", name="验收专用分类").first.click()
    p.locator('a[href^="/forum:new-thread/c/"]').first.click()
    p.locator("#np-subject").fill("验收专用主题")
    p.locator("#np-text").fill("从图形后台到论坛")
    p.locator("#new-thread-form #edit-save-button").click()
    expect(p.locator("#page-content")).to_contain_text("从图形后台到论坛")
    p.reload()
    expect(p.locator("#page-content")).to_contain_text("从图形后台到论坛")
    print("PASS console section and category creation, forum post and reload", flush=True)


def advanced_editor(p):
    p.set_viewport_size({"width": 1440, "height": 900})
    p.goto("/-/profile/edit")
    p.locator("#id_advanced_editor").check()
    with p.expect_navigation(wait_until="domcontentloaded"):
        p.locator('form:has(#id_advanced_editor) button[type=submit]').click()
    p.goto("/" + SLUG)
    with p.expect_response(lambda r: urlsplit(r.url).path == "/-/static/mw-monaco.js") as js:
        p.locator("#edit-button").click()
    if not js.value.ok:
        raise AssertionError("Monaco failed to load")
    p.locator(".advanced-editor .monaco-editor").first.wait_for()
    expect(p.locator('[data-markup="bold"]')).to_be_enabled()
    p.locator(".editor-toggle").click()
    expect(p.locator("#edit-page-textarea")).to_have_value(SOURCE + "\n\n修订成功")
    print("PASS opt-in local Monaco and lossless return to plain text", flush=True)


def legacy_menu(p, output):
    p.set_viewport_size({"width": 375, "height": 812})
    p.emulate_media(reduced_motion="reduce")
    p.goto("/")
    toggle = p.locator("#top-bar .mobile-top-bar > ul > li > a[aria-expanded]").last
    if not toggle.count():
        return  # No nested navigation configured in this baseline.
    expect(toggle).to_have_attribute("aria-expanded", "false")
    toggle.press("ArrowDown")
    expect(toggle).to_have_attribute("aria-expanded", "true")
    submenu = p.locator("#top-bar .mobile-top-bar > ul > li.mw-menu-open > ul").last
    expect(submenu.locator("a").first).to_be_focused()
    frame = submenu.bounding_box()
    if not frame or frame["x"] < 0 or frame["x"] + frame["width"] > 375:
        raise AssertionError(f"Legacy dropdown outside viewport: {frame}")
    layout(p, "open-dropdown", 375, output)
    p.keyboard.press("Escape")
    expect(toggle).to_be_focused()
    expect(toggle).to_have_attribute("aria-expanded", "false")
    layout(p, "closed-dropdown", 375, output)
    print("PASS legacy dropdown positioned on mobile, Escape restored focus", flush=True)


def reader_access(p, password):
    p.context.clear_cookies()
    p.goto("/-/login")
    p.locator("#id_username").fill("wikireader")
    p.locator("#id_password").fill(password)
    with p.expect_navigation(wait_until="domcontentloaded"):
        p.locator("#id_password").press("Enter")
    p.goto("/" + SLUG)
    expect(p.locator("#page-content")).to_contain_text("修订成功")
    expect(p.locator("#login-status")).to_contain_text("wikireader")
    expect(p.locator("#w-admin-link")).to_have_count(0)
    if p.request.get("/pw-api/console/overview").status != 403:
        raise AssertionError("A non-admin should receive HTTP 403 for the admin overview")
    print("PASS ordinary account can read but cannot reach admin data", flush=True)


def run(args):
    with tempfile.TemporaryDirectory(prefix="magnetar-ui-") as tmp, sync_playwright() as pw:
        root = Path(tmp)
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        print("Chromium", browser.version, flush=True)
        password = secrets.token_urlsafe(24)
        with database(root) as env:
            first = args.previous or args.binary
            bootstrap(first, root, env, password)
            with server(first, root, env) as base, session(browser, base, password) as page:
                original_home = page.request.get("/pw-api/articles/main").json()["source"]
                write(page, create=True, through_menu=not args.core_only and not args.previous)
            with server(args.binary, root, env) as base, session(browser, base, password) as page:
                write(page, create=False)
            with server(args.binary, root, env) as base, session(browser, base, password, not args.core_only) as page:
                if page.request.get("/pw-api/articles/main").json()["source"] != original_home:
                    raise AssertionError("Homepage source changed across restarts")
                verify(page)
                if not args.core_only:
                    page.goto("/" + SLUG)
                    default_footer(page)
                    if args.screenshots:
                        page.locator("#license-area").scroll_into_view_if_needed()
                        page.screenshot(path=args.screenshots / "article-bottom.png", animations="disabled")
                    rating_panel(page, args.screenshots)
                    drawer(page)
                    console_motion(page, args.screenshots)
                    keyboard(page)
                    surfaces(page, args.screenshots)
                    preset(page)
                    forum(page)
                    advanced_editor(page)
                    if args.previous:
                        legacy_menu(page, args.screenshots)
                reader_access(page, password)
            if not args.core_only:
                license_fixtures(browser, args.binary, root, env, args.screenshots)
        browser.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=lambda path: Path(path).resolve())
    parser.add_argument("--previous", type=lambda path: Path(path).resolve(), help="bootstrap the test wiki using an older build")
    parser.add_argument("--core-only", action="store_true", help="only the editor + restart flow shared with old builds")
    parser.add_argument("--screenshots", type=Path, help="optional directory for screenshots of test data")
    run(parser.parse_args())
