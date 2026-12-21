"""Check the advanced editor while its real Monaco module is delayed."""

import argparse
import os
from pathlib import Path
import secrets
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from ui import SLUG, SOURCE, bootstrap, database, server, session, write

MONACO = "/-/static/mw-monaco.js"
STATUS = ".mw-editor-loading"


def exercise(browser, base, state, viewport, reduced, snapshots, fail=False):
    width, height = viewport
    context = browser.new_context(
        base_url=base, storage_state=state, viewport={"width": width, "height": height},
        is_mobile=width < 500, has_touch=width < 500, locale="zh-CN", service_workers="block",
        reduced_motion="reduce" if reduced else "no-preference",
    )
    page = context.new_page()
    held, external, errors = [], [], []

    def route_request(route):
        url = urlsplit(route.request.url)
        if url.hostname not in ("localhost", "media.localhost", "127.0.0.1") or url.port != urlsplit(base).port:
            external.append(url.hostname)
            route.abort()
        elif url.path == MONACO:
            held.append(route)
        else:
            route.continue_()

    page.route("**/*", route_request)
    page.on("pageerror", lambda err: errors.append(str(err)))

    try:
        page.goto(f"/{SLUG}")
        page.locator("#edit-button").click()

        status = page.locator(STATUS)
        expect(status).to_be_visible()
        expect(status).to_have_attribute("role", "status")
        expect(status).to_have_text("加载中，请稍候...")
        expect(status.locator(".mw-editor-loading-dots")).to_have_attribute("aria-hidden", "true")
        assert "..." not in status.aria_snapshot(), status.aria_snapshot()
        page.locator("#edit-page-form").evaluate(
            "el => Promise.allSettled(el.parentElement.getAnimations().map(a => a.finished))"
        )
        frame, toolbar, stats = page.evaluate("""() => {
          const box = (el) => {
            const { x, y, width, height } = el.getBoundingClientRect();
            const css = getComputedStyle(el);
            return {x, y: y + scrollY, width, height, left: css.borderLeftWidth, right: css.borderRightWidth,
                    color: css.borderLeftColor};
          };
          const status = document.querySelector('.mw-editor-loading');
          const frame = status.parentElement.parentElement;
          return [box(frame), box(document.querySelector('.editor-tools')),
                  box(document.getElementById('edit-stats'))];
        }""")
        assert frame["left"] == frame["right"] == "1px", frame
        assert abs(status.bounding_box()["height"] - 350) < 0.1, frame
        assert abs(frame["height"] - 350) < 0.1, frame
        for other in toolbar, stats:
            assert abs(other["x"] - frame["x"]) < 0.1 and abs(other["width"] - frame["width"]) < 0.1, (frame, other)
            assert all(other[prop] == frame[prop] for prop in ("left", "right", "color")), (frame, other)
        assert abs(toolbar["y"] + toolbar["height"] - frame["y"]) < 0.1, (frame, toolbar)
        assert abs(frame["y"] + frame["height"] - stats["y"]) < 0.1, (frame, stats)

        samples = status.evaluate("""(e) => {
          const label = e.querySelector('.mw-editor-loading-label');
          const dots = e.querySelector('.mw-editor-loading-dots');
          const animations = [...label.getAnimations(), ...dots.getAnimations()];
          animations.forEach(a => a.pause());
          return [0, 500, 1000, 1500].map(t => {
            animations.forEach(a => a.currentTime = t);
            const delta = label.getBoundingClientRect().y - e.getBoundingClientRect().y;
            return { delta, clip: getComputedStyle(dots).clipPath,
                dotsWidth: dots.getBoundingClientRect().width, count: animations.length };
          });
        }""")
        assert len({sample["dotsWidth"] for sample in samples}) == 1, samples
        if reduced:
            assert all(s == samples[0] for s in samples), samples
            assert samples[0]["clip"] == "none" and samples[0]["count"] == 0, samples
        else:
            assert all(s["count"] == 2 for s in samples), samples
            assert len({s["clip"] for s in samples[:3]}) == 3 and samples[0]["clip"] == samples[3]["clip"], samples
            assert 0.1 < max(s["delta"] for s in samples) - min(s["delta"] for s in samples) <= 2.1, samples

        if snapshots:
            status.evaluate("""el => el.scrollIntoView({block:'center',behavior:'instant'})""")
            page.screenshot(path=snapshots / f"article-{width}-{'static' if reduced else 'motion'}.png", full_page=True)
        assert len(held) == 1
        if fail:
            held.pop().abort()
            expect(status).to_have_count(0)
            expect(page.get_by_role("status").filter(has_text="高级编辑器未能加载")).to_be_visible()
            body = page.locator(".advanced-editor > textarea")
            expect(body).to_have_value(SOURCE)
            expect(page.locator('[data-markup="bold"]')).to_be_enabled()
            body.fill(SOURCE + "\n\n回退可编辑")
            expect(body).to_have_value(SOURCE + "\n\n回退可编辑")
            assert not errors and not external, (errors, external)
            print(f"PASS article {width}px: Monaco failure falls back, preserving an editable draft", flush=True)
            return
        with page.expect_response(lambda response: urlsplit(response.url).path == MONACO) as response:
            held.pop().continue_()
        assert response.value.ok
        expect(page.locator(".monaco-editor").first).to_be_visible()
        expect(status).to_have_count(0)
        ready = page.locator(".monaco-editor").first.evaluate("el => el.getBoundingClientRect().height")
        assert abs(ready - frame["height"]) <= 2, (ready, frame)
        stats_after = page.locator("#edit-stats").bounding_box()["y"] + page.evaluate("scrollY")
        assert abs(stats_after - stats["y"]) <= 1, "article stats moved after mount"
        assert not errors and not external, (errors, external)
        print(f"PASS article {width}px reduced={reduced}: frame {frame['width']}x{frame['height']}, "
              f"Monaco {ready}px, clips {[s['clip'] for s in samples]}", flush=True)
    finally:
        for pending in held:
            pending.abort()
        context.close()


def run():
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    if args.screenshots:
        args.screenshots.mkdir(parents=True, exist_ok=True)
    password = secrets.token_urlsafe(24)
    with tempfile.TemporaryDirectory(prefix="magnetar-editor-loading-") as temp:
        root = Path(temp)
        with database(root) as env:
            bootstrap(args.binary.resolve(), root, env, password)
            with server(args.binary.resolve(), root, env) as base, sync_playwright() as pw:
                browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
                try:
                    with session(browser, base, password) as page:
                        write(page, True)
                        page.goto("/-/profile/edit")
                        page.locator("#id_advanced_editor").check()
                        with page.expect_navigation(wait_until="domcontentloaded"):
                            page.locator("form:has(#id_advanced_editor) button[type=submit]").click()
                        state = page.context.storage_state()
                    for viewport in ((1280, 900), (390, 844)):
                        for reduced in (False, True):
                            exercise(browser, base, state, viewport, reduced, args.screenshots)
                    exercise(browser, base, state, (1280, 900), False, None, fail=True)
                finally:
                    browser.close()


if __name__ == "__main__":
    run()
