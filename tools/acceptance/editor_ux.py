"""Test editor preview, save feedback and stable toolbar against a real disposable wiki."""

import argparse
import asyncio
from pathlib import Path
import os
import secrets
import tempfile
from urllib.parse import urlsplit

from playwright.async_api import Error, expect, async_playwright

from ui import bootstrap, database, server


async def exercise(browser, base, password, width, height, touch, reduced, output):
    key = str(width)
    slug = "editor-workflow-" + key
    context = await browser.new_context(
        base_url=base, locale="zh-CN", viewport={"width": width, "height": height},
        has_touch=touch, is_mobile=touch, service_workers="block",
        reduced_motion="reduce" if reduced else "no-preference",
    )

    async def local(route):
        url = urlsplit(route.request.url)
        if url.hostname in ("localhost", "media.localhost", "127.0.0.1") and url.port == urlsplit(base).port:
            await route.continue_()
        else:
            await route.abort()

    await context.route("**/*", local)
    page = await context.new_page()
    page.set_default_timeout(9000)
    errors, writes = [], []
    page.on("pageerror", lambda error: errors.append(str(error)))

    def record(request):
        if request.method in ("POST", "PUT") and urlsplit(request.url).path.startswith("/pw-api/articles/"):
            writes.append(request.post_data_json)

    page.on("request", record)

    async def snap(name, full=False):
        if output:
            await page.evaluate("document.fonts.ready")
            await page.screenshot(path=output / f"editor-{key}-{name}.png", full_page=full)

    async def act(control):
        if touch:
            await control.tap()
        else:
            await control.click()

    async def frames():
        await page.evaluate("new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")

    try:
        await page.goto("/-/login")
        await page.locator("#id_username").fill("wikiadmin")
        await page.locator("#id_password").fill(password)
        async with page.expect_navigation(wait_until="domcontentloaded"):
            await page.locator("#id_password").press("Enter")
        await page.goto("/")
        await act(page.locator("#mw-create summary"))
        await page.locator("#mw-page-name").fill(slug)
        await page.locator("#mw-page-name").press("Enter")
        title = page.locator("#edit-page-title")
        body = page.locator("#edit-page-textarea")
        comment = page.locator("#edit-page-comments")
        article = page.locator("#page-content")
        pubtitle = page.locator("#page-title")
        toolbar = page.locator(".editor-tools")
        preview = page.locator("#edit-preview-button")
        save = page.locator("#edit-save-button")
        notice = page.locator(".editor-preview-notice")
        preview_status = page.locator("#editor-preview-status")
        close_preview = page.locator(".editor-preview-state button")
        await expect(body).to_be_visible()
        await title.fill("六月观测笔记")
        original = "+ 夏至前夜\n\n山顶的灯都灭了。北面的云层很薄，几颗星星露出来。\n\n++ 观测记录\n\n* 21:14　辨认夏季大三角\n* 21:32　找到织女星\n\n> 用红光看星图，给眼睛留一点时间。"
        latest = original.replace("织女星", "**织女星**")
        await body.fill(original)
        await act(body)
        await expect(body).to_be_focused()
        await expect(body).to_have_css("outline-style", "none")
        if not touch:
            await title.press("Tab")
            for _ in range(32):
                if await body.evaluate("e => e === document.activeElement"):
                    break
                await page.keyboard.press("Tab")
            await expect(body).to_be_focused()
            await expect(body).to_have_css("outline-style", "solid")
        await act(body)
        await expect(body).to_have_css("outline-style", "none")
        await toolbar.evaluate("el => el.closest('section').scrollIntoView({block:'start',behavior:'instant'})")
        await frames()
        await snap("toolbar",full=True)

        bounds, all_tools = [], set()
        for group in ("text", "structure", "media", "technical", "layout", "text"):
            tab = toolbar.locator(f'[data-toolset="{group}"]')
            await act(tab)
            await expect(tab).to_have_attribute("aria-selected","true")
            raw = await toolbar.evaluate("""e => {
              const visible = e.querySelector('[role=tabpanel][aria-hidden=false]');
              const all = Array.from(e.querySelectorAll('button[data-markup]:enabled'));
              const a = e.getBoundingClientRect();
              const b = document.querySelector('#edit-page-textarea').getBoundingClientRect();
              return { height: a.height, top: b.top + scrollY, overflow: document.documentElement.scrollWidth - innerWidth,
                animation: getComputedStyle(visible).animationName,
                tools: all.map(b => [b.dataset.markup, b.innerText.trim(), b.querySelectorAll('svg').length]) };
            }""")
            bounds.append([raw["height"],raw["top"]])
            assert raw["overflow"] <= 1, (width, group, raw)
            assert (raw["animation"] == "none") == reduced, (width, raw["animation"])
            assert all(label and icons == 1 for _,label,icons in raw["tools"]), (width,raw)
            all_tools.update(name for name,_,_ in raw["tools"])
            if group in ("structure","text"):
                await frames()
                await snap("tools-" + group)
        assert len(set(map(tuple,bounds))) == 1 and len(all_tools) == 51, (width,bounds,all_tools)

        await body.evaluate("""e=>{const i=e.value.indexOf('织女星'); e.setSelectionRange(i,i+3)}""")
        await act(toolbar.locator('[data-markup="bold"]'))
        await expect(body).to_have_value(latest)
        if not touch:
            await body.press("Control+z")
            await expect(body).to_have_value(original)
            await body.press("Control+y")
            await expect(body).to_have_value(latest)
        await comment.fill("补充观测时间")

        # Hold a real rendering while a new draft is typed, then allow a fresh preview before the old one finishes.
        pending, release = asyncio.Event(), asyncio.Event()

        async def slow_preview(route):
            response = await route.fetch()
            pending.set()
            await release.wait()
            try:
                await route.fulfill(response=response)
            except Error:  # Superseded request may already have been canceled by Chromium.
                pass

        await page.route("**/pw-api/preview", slow_preview, times=1)
        await act(preview)
        await asyncio.wait_for(pending.wait(), timeout=8)
        await expect(save).to_be_disabled()
        await expect(preview).to_have_value("预览中…")
        await title.fill("修订后的观测")
        await expect(preview).to_have_value("更新预览")
        await expect(notice).to_have_count(0)
        await expect(save).to_be_disabled()
        await expect(preview_status).to_contain_text("请更新预览")
        if touch:
            await act(preview)
        else:
            await body.press("Control+Enter")
        await expect(pubtitle).to_have_text("修订后的观测")
        await expect(article.locator("strong")).to_have_text("织女星")
        await expect(notice).to_have_attribute("data-stale","false")
        release.set()
        await frames()
        await expect(pubtitle).to_have_text("修订后的观测")
        await expect(save).to_be_enabled()
        await snap("preview")

        await act(notice.get_by_role("button", name="返回编辑"))
        await expect(body).to_be_focused()
        await body.fill(latest + "\n\n补记：露水。")
        await expect(notice).to_have_attribute("data-stale","true")
        await expect(notice).to_contain_text("预览已过期")
        await expect(article).not_to_contain_text("补记：露水")
        await expect(save).to_be_disabled()
        await snap("stale",full=True)
        await act(preview)
        await expect(article).to_contain_text("补记：露水")
        await expect(notice).to_have_attribute("data-stale","false")
        await comment.fill("只改摘要也可以保存")
        await expect(save).to_be_enabled()
        data = {"pageId":slug,"title":"修订后的观测","source":latest + "\n\n补记：露水。","comment":"只改摘要也可以保存"}

        gate = asyncio.Event()
        results = [(403,"临时令牌已失效。"),(503,"服务暂时不可用。")]

        async def save_fixture(route):
            if results:
                status, detail = results.pop(0)
                await route.fulfill(status=status, json={"error":detail})
            else:
                await gate.wait()
                await route.continue_()

        await page.route("**/pw-api/articles/new", save_fixture)
        failure = page.get_by_role("alertdialog")
        for detail in ("临时令牌已失效","服务暂时不可用"):
            await act(save)
            await expect(failure).to_be_visible()
            await expect(failure).to_contain_text(detail)
            dismiss = failure.get_by_role("button",name="返回编辑")
            await expect(dismiss).to_be_focused()
            await page.keyboard.press("Tab")
            await expect(dismiss).to_be_focused()
            await page.keyboard.press("Shift+Tab")
            await expect(dismiss).to_be_focused()
            await snap("error")
            await page.keyboard.press("Escape")
            await expect(failure).to_have_count(0)
            await expect(save).to_be_focused()
            await expect(title).to_have_value(data["title"])
            await expect(body).to_have_value(data["source"])
            await expect(comment).to_have_value(data["comment"])

        await act(save)
        receipt = page.locator(".editor-receipt")
        await expect(receipt).to_have_attribute("data-state","saving")
        await expect(receipt).to_have_text("正在保存…")
        await expect(save).to_be_disabled()
        await frames()
        first_box = await receipt.bounding_box()
        await snap("saving")
        gate.set()
        await expect(receipt).to_have_attribute("data-state","saved")
        await expect(receipt).to_have_text("页面已保存")
        second_box = await receipt.bounding_box()
        assert abs(first_box["width"] - second_box["width"]) < .1 and abs(first_box["height"] - second_box["height"]) < .1, (width,first_box,second_box)
        await snap("saved")
        await page.wait_for_url("**/" + slug)
        await expect(article).to_contain_text("补记：露水")
        assert writes == [data] * 3, (width, writes)
        await act(page.locator("#edit-button"))
        await expect(title).to_have_value(data["title"])
        await expect(body).to_have_value(data["source"])

        # A preview is optional. Explicitly exit a stale preview, then save the new text directly.
        await act(preview)
        await expect(notice).to_have_attribute("data-stale","false")
        alternate = data["source"] + "\n\n第二次观测。"
        await body.fill(alternate)
        await expect(save).to_be_disabled()
        await act(close_preview)
        await expect(save).to_be_focused()
        await expect(notice).to_have_count(0)
        await expect(article).not_to_contain_text("第二次观测")
        async with page.expect_navigation(wait_until="domcontentloaded"):
            await act(save)
        await expect(article).to_contain_text("第二次观测")
        await act(page.locator("#edit-button"))
        await expect(body).to_have_value(alternate)
        assert writes[-1]["source"] == alternate and len(writes) == 4, (width,writes)
        assert not errors, (width, errors)
        print(f"PASS {width}px: tools={len(all_tools)}, toolbar/text top={bounds[0]}, receipt={first_box['width']}x{first_box['height']}, stale preview, recoverable failures and exact draft", flush=True)
    except Exception:
        await snap("failure", full=True)
        raise
    finally:
        await context.close()


async def run_chromium(base, password, output):
    async with async_playwright() as pw:
        browser = await pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        try:
            for width, height, touch, reduced in ((1440,900,False,False),(390,844,True,False),(320,680,True,True)):
                await exercise(browser, base, password, width, height, touch, reduced, output)
        finally:
            await browser.close()


def run():
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    if args.screenshots:
        args.screenshots.mkdir(parents=True, exist_ok=True)
    password = secrets.token_urlsafe(24)
    with tempfile.TemporaryDirectory(prefix="magnetar-editor-ux-") as temp:
        root = Path(temp)
        with database(root) as env:
            bootstrap(args.binary.resolve(), root, env, password)
            with server(args.binary.resolve(), root, env) as base:
                asyncio.run(run_chromium(base, password, args.screenshots))


if __name__ == "__main__":
    run()
