"""Exercise the article dock with Chromium and a disposable, loopback wiki."""

import argparse
import json
import os
from pathlib import Path
import secrets
import tempfile
import time
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from ui import bootstrap, database, server, session


SLUG = "dock-motion-test"
VIEWPORTS = ((1440, 900, False), (390, 844, True))
FRAMES = """() => {
  let start = performance.now(), frames = [];
  const height = (id) => document.querySelector(id)?.getBoundingClientRect().height ?? 0;
  const tick = () => {
    const watch = document.querySelector('#watchPage');
    const check = watch?.querySelector('.mw-watch-check');
    const bell = watch?.querySelector('.mw-watch-bell');
    const m = bell ? new DOMMatrix(getComputedStyle(bell).transform) : null;
    frames.push({
      time: Math.round(performance.now() - start), scroll: window.scrollY,
      stage: height('#action-area'), more: height('.mw-more-disclosure'),
      busy: watch?.getAttribute('aria-busy'), watching: watch?.dataset.watching,
      angle: m ? Math.atan2(m.b,m.a) * 180/Math.PI : 0,
      check: check ? Number(getComputedStyle(check).opacity) : 0,
      watchWidth: watch?.getBoundingClientRect().width ?? 0,
    });
    id = requestAnimationFrame(tick);
  };
  let id = requestAnimationFrame(tick);
  window.dockFinish = () => { cancelAnimationFrame(id); return frames; };
}"""


def seed_article(browser, base, password):
    with session(browser, base, password) as p:
        p.goto(f"/{SLUG}/edit/true")
        p.locator("#edit-page-title").fill("Dock motion acceptance")
        p.locator("#edit-page-textarea").fill(
            "\n\n".join(f"Paragraph {i}. The quick brown fox jumps over the lazy dog." for i in range(42))
        )
        p.locator("#edit-save-button").click()
        p.wait_for_url("**/" + SLUG)
        expect(p.locator("#page-content")).to_contain_text("Paragraph 41.")


def reader_page(browser, base, password, width, height, touch, reduced):
    ctx = browser.new_context(
        base_url=base, locale="zh-CN", service_workers="block", device_scale_factor=1,
        viewport={"width": width, "height": height}, is_mobile=touch, has_touch=touch,
        reduced_motion="reduce" if reduced else "no-preference",
    )
    origin = urlsplit(base)
    assert origin.scheme == "http" and origin.hostname == "localhost"

    def local(route):
        u = urlsplit(route.request.url)
        if u.scheme == "http" and u.hostname in ("localhost", "media.localhost", "127.0.0.1") and u.port == origin.port:
            route.continue_()
        else:
            route.abort()

    try:
        ctx.route("**/*", local)
        p = ctx.new_page()
        p.set_default_timeout(6000)
        p.goto("/-/login")
        p.locator("#id_username").fill("wikireader")
        p.locator("#id_password").fill(password)
        with p.expect_navigation(wait_until="domcontentloaded"):
            p.locator("#id_password").press("Enter")
        p.goto("/" + SLUG)
        expect(p.locator("#login-status")).to_contain_text("wikireader")
        p.evaluate("() => document.fonts.ready")
        return ctx, p
    except Exception:
        ctx.close()
        raise


def settle(p, ms=330):
    p.wait_for_timeout(ms)
    p.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")


def between_frames(p):
    return p.evaluate("() => dockFinish()")


def mount_near_bottom(p, locator):
    locator.evaluate("""e => window.scrollTo({
      top: scrollY + e.getBoundingClientRect().bottom - innerHeight + 18,
      behavior: 'instant',
    })""")
    settle(p, 55)


def do_click(locator, touch):
    if touch:
        locator.tap()
    else:
        locator.click()


def geometry(p, reduced, touch):
    more = p.locator("#more-options-button")
    disclosure = p.locator(".mw-more-disclosure")
    clip = p.locator(".mw-more-clip")
    panel = p.locator("#action-area .mw-tool-panel")
    history = p.locator("#history-button")
    comments = p.locator("#discuss-button")
    close = panel.locator(".action-area-close").first
    mount_near_bottom(p, more)
    expect(more).to_have_attribute("aria-expanded", "false")
    expect(clip).to_have_js_property("inert", True)
    base_height = disclosure.bounding_box()["height"]
    assert base_height < 1
    p.evaluate(FRAMES)
    # Sample the actual Web Animation at its midpoint. Keep frame telemetry as
    # supporting evidence without assuming the headless host always paints at
    # 60Hz under load.
    disclosure.evaluate("""el => {
      window.moreMidpoint = null;
      el.addEventListener('transitionrun', function sample(e) {
        if (e.target !== el || e.propertyName !== 'grid-template-rows') return;
        el.removeEventListener('transitionrun', sample);
        const transition = el.getAnimations().find(a => a.transitionProperty === 'grid-template-rows');
        const time = transition.currentTime;
        transition.currentTime = transition.effect.getTiming().duration / 2;
        window.moreMidpoint = el.getBoundingClientRect().height;
        transition.currentTime = time;
      });
    }""")
    more.press("Space")
    settle(p)
    frames = between_frames(p)
    expect(more).to_have_attribute("aria-expanded", "true")
    expect(clip).to_have_js_property("inert", False)
    heights = set(round(f["more"], 1) for f in frames)
    halfway = p.evaluate("window.moreMidpoint")
    if reduced:
        assert halfway is None and len(heights) == 2, (halfway, heights)
    else:
        assert halfway and 0 < halfway < disclosure.bounding_box()["height"], (halfway, heights)
    more.press("Enter")
    if not reduced:
        p.emulate_media(reduced_motion="reduce")
        p.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
        assert disclosure.evaluate("e => e.getAnimations({subtree:true}).length") == 0
        assert more.evaluate("e => e.getAnimations({subtree:true}).length") == 0
        p.emulate_media(reduced_motion="no-preference")
    settle(p)
    expect(more).to_have_attribute("aria-expanded", "false")

    # Reverse an in-flight disclosure, twice. It must return to zero height
    # and never expose its links to the keyboard while closed.
    p.evaluate("""async () => {
      const toggle = document.querySelector('#more-options-button');
      for (let i=0; i<4; i++) {
        toggle.click();
        await new Promise(resolve => setTimeout(resolve, 55));
      }
    }""")
    settle(p)
    expect(clip).to_have_js_property("inert", True)
    assert disclosure.bounding_box()["height"] < 1

    mount_near_bottom(p, comments)
    old_scroll = p.evaluate("scrollY")
    do_click(comments, touch)
    expect(panel).to_have_attribute("data-tool", "comments")
    settle(p)
    bounds = panel.bounding_box()
    assert bounds["y"] >= 0 and bounds["y"] + min(bounds["height"], 140) <= p.viewport_size["height"], bounds
    assert 0 < p.evaluate("scrollY") - old_scroll < 285

    # Quick switching from the toolbar must neither leave a stale tool nor
    # restart an unrelated scroll once the next panel has settled.
    p.evaluate("""async () => {
      for (const id of ['history-button', 'files-button', 'discuss-button', 'history-button']) {
        document.getElementById(id).click();
        await new Promise(resolve => setTimeout(resolve, 52));
      }
    }""")
    expect(panel).to_have_attribute("data-tool", "history")
    expect(panel).to_contain_text("页面更改历史")
    if not reduced:
        p.evaluate("""async () => {
          document.querySelector('.mw-tool-panel .action-area-close').click();
          await new Promise(resolve => setTimeout(resolve, 45));
          document.getElementById('history-button').click();
        }""")
        expect(panel).to_have_js_property("inert", False)
        expect(history).to_have_attribute("aria-expanded", "true")
    settle(p)
    assert p.evaluate("() => document.querySelector('#action-area').getAnimations().length") == 0

    # At the scroll limit the viewport used to snap by one panel height after
    # waiting through a fade. Reduced motion should still close immediately.
    p.evaluate("() => window.scrollTo({ top: document.scrollingElement.scrollHeight, behavior: 'instant' })")
    settle(p, 75)
    p.evaluate(FRAMES)
    p.evaluate("""() => {
      window.closeHeight = null;
      const stage = document.getElementById('action-area');
      // The portal's delegated handler is already registered on the stage.
      stage.addEventListener('click', () => {
        const a = stage.getAnimations().find(it => it.effect.getKeyframes().some(k => k.height));
        if (!a) return;
        window.closeHeight = {
          duration: a.effect.getTiming().duration,
          endpoints: a.effect.getKeyframes().map(k => parseFloat(k.height)),
        };
      }, { once:true });
    }""")
    do_click(close, touch)
    settle(p)
    frames = between_frames(p)
    expect(panel).to_have_count(0)
    expect(history).to_have_attribute("aria-expanded", "false")
    y = [f["scroll"] for f in frames]
    travel = abs(y[0] - y[-1])
    largest = max(abs(b - a) for a, b in zip(y, y[1:]))
    assert travel > 120
    close_height = p.evaluate("window.closeHeight")
    if reduced:
        assert close_height is None and len(set(y)) <= 2, y
    else:
        assert close_height and close_height["duration"] >= 150, close_height
        assert close_height["endpoints"][0] > close_height["endpoints"][-1], close_height
        # Large steps spanning blocked frames are reported, not mistaken for
        # a one-frame layout discontinuity in an otherwise real transition.
        gaps = [b["time"] - a["time"] for a, b in zip(frames, frames[1:])]
        for a, b, gap in zip(y, y[1:], gaps):
            assert abs(b - a) < travel * .75 or gap > 60, (y, gaps)
    assert p.evaluate("() => document.querySelector('#action-area').getAnimations().length") == 0

    history.press("Enter")
    expect(panel).to_be_focused()
    close.press("Enter")
    expect(history).to_be_focused()
    expect(panel).to_have_count(0)
    return {"moreHeights": len(heights), "closeTravel": travel, "closeLargestStep": largest,
            "closeScrollPositions": len(set(y))}


def subscription(p, reduced, touch):
    watch = p.locator("#watchPage")
    mount_near_bottom(p, watch)
    expect(watch).to_have_attribute("data-watching", "false")
    click_routes = []
    mode = "fail"
    path = "/pw-api/notifications/subscribe"

    def delay(route):
        req = route.request
        assert urlsplit(req.url).hostname == "localhost" and urlsplit(req.url).path == path
        click_routes.append((req.method, req.post_data_json))
        time.sleep(.32)  # Browser time keeps running while the response is held.
        if mode == "fail":
            route.fulfill(status=503, json={"error": "Controlled failure"})
        elif mode == "invalid":
            route.fulfill(status=200, json={"status": "unknown"})
        else:
            route.fulfill(response=route.fetch())

    p.route("**" + path, delay)
    try:
        p.evaluate(FRAMES)
        if not touch:
            watch.hover()
            p.wait_for_timeout(525)

        # The second activation must be ignored even at the same event-loop turn.
        p.evaluate("""() => {
          const button = document.querySelector('#watchPage');
          button.querySelector('svg').dispatchEvent(new MouseEvent('click', {bubbles: true, cancelable: true}));
          button.click();
          setTimeout(() => button.click(), 55);
        }""")
        expect(p.get_by_role("alert")).to_contain_text("Controlled failure")
        expect(watch).to_have_attribute("data-watching", "false")
        expect(watch).to_have_attribute("aria-busy", "false")
        failed = between_frames(p)
        assert click_routes == [("POST", {"pageId": SLUG})]
        assert any(f["busy"] == "true" for f in failed)
        assert all(f["check"] == 0 for f in failed)
        swing = max(abs(f["angle"]) for f in failed)
        assert (swing < .1 if reduced or touch else swing > 8), swing

        mode = "invalid"
        do_click(watch, touch)
        expect(p.get_by_role("alert")).to_contain_text("请重试")
        expect(watch).to_have_attribute("data-watching", "false")

        mode = "pass"
        p.evaluate(FRAMES)
        do_click(watch, touch)
        expect(watch).to_have_attribute("data-watching", "true")
        expect(p.get_by_role("alert")).to_have_count(0)
        settle(p)
        succeeded = between_frames(p)
        assert all(f["check"] == 0 for f in succeeded if f["watching"] == "false")
        assert succeeded[-1]["check"] == 1
        assert max(f["watchWidth"] for f in succeeded) - min(f["watchWidth"] for f in succeeded) < 1
        assert len(set(f["check"] for f in succeeded)) == 2 if reduced else len(set(f["check"] for f in succeeded)) >= 4
        p.reload()
        expect(watch).to_have_attribute("data-watching", "true")

        mode = "fail"
        do_click(watch, touch)
        expect(p.get_by_role("alert")).to_contain_text("Controlled failure")
        expect(watch).to_have_attribute("data-watching", "true")
        mode = "pass"
        do_click(watch, touch)
        expect(watch).to_have_attribute("data-watching", "false")
        p.reload()
        expect(watch).to_have_attribute("data-watching", "false")
        assert [r[0] for r in click_routes] == ["POST", "POST", "POST", "DELETE", "DELETE"]
        return {"swingDegrees": round(swing, 2), "confirmed": 2, "pendingActivationsSuppressed": 2}
    finally:
        p.unroute("**" + path, delay)


def run(binary, output):
    results = []
    with tempfile.TemporaryDirectory(prefix="magnetar-dock-") as tmp, sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        password = secrets.token_urlsafe(24)
        root = Path(tmp)
        with database(root) as env:
            bootstrap(binary, root, env, password)
            with server(binary, root, env) as base:
                seed_article(browser, base, password)
                for w, h, touch in VIEWPORTS:
                    for reduced in (False, True):
                        ctx, p = reader_page(browser, base, password, w, h, touch, reduced)
                        errors = []
                        p.on("pageerror", lambda e: errors.append(str(e)))
                        try:
                            result = {"viewport": [w, h], "touch": touch, "reduced": reduced,
                                      "geometry": geometry(p, reduced, touch),
                                      "watch": subscription(p, reduced, touch)}
                            assert not errors, errors
                            results.append(result)
                            print("PASS", result, flush=True)
                        finally:
                            ctx.close()
        browser.close()
    if output:
        output.write_text(json.dumps(results, indent=2, ensure_ascii=False) + "\n")


if __name__ == "__main__":
    args = argparse.ArgumentParser(description=__doc__)
    args.add_argument("binary", type=lambda path: Path(path).resolve())
    args.add_argument("--output", type=Path)
    options = args.parse_args()
    run(options.binary, options.output)
