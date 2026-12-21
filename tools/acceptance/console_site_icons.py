"""Check both icon slots and the compact join-password panel in a disposable wiki."""
import argparse
import os
from pathlib import Path
import secrets
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from ui import bootstrap, database, server, session


def exercise(page, base, icon):
    page.goto(base + "/-/console/site")
    slots = page.locator("#site-icons")
    join = page.locator("#membership-password")
    expect(join).to_be_visible()
    for width in (1280, 768, 390, 320):
        page.set_viewport_size({"width": width, "height": 900})
        left, right = [slots.locator("label").nth(i).bounding_box() for i in range(2)]
        if width == 1280:
            assert abs(left["y"] - right["y"]) <= 1
        if width <= 390:
            assert right["y"] > left["y"] + left["height"]
        button = join.get_by_role("button").first.bounding_box()
        assert 34 <= button["height"] <= 48 and button["width"] < .80 * join.bounding_box()["width"]
        for panel in (slots, join):
            assert panel.evaluate("el => el.scrollWidth <= el.clientWidth + 1")
        print(f'{width}px: join action {button["width"]:.0f} x {button["height"]:.0f}', flush=True)
    cdp = page.context.new_cdp_session(page)
    cdp.send("Emulation.setTouchEmulationEnabled", {"enabled": True, "maxTouchPoints": 1})
    assert page.evaluate("matchMedia('(pointer: coarse)').matches")
    assert join.locator("button").first.bounding_box()["height"] >= 44
    assert slots.locator("input[type=file]").first.bounding_box()["height"] >= 44
    print("320px coarse pointer: actions and file picker >= 44px")
    cdp.detach()
    for key in ("icon", "auth_icon"):
        pick = slots.locator("#upload-" + key)
        group = pick.locator("xpath=../..")
        upload = group.locator("button[type=button]").first
        expect(upload).to_be_disabled()
        pick.set_input_files(icon)
        expect(upload).to_be_enabled()
        with page.expect_response(lambda resp: resp.url.endswith("/pw-api/console/site/icons") and resp.request.method == "POST") as post:
            upload.click()
        assert post.value.status == 200
        url = post.value.json()[key]
        response = page.request.get(base + url, headers={"Host": f"media.localhost:{urlsplit(base).port}"}, max_redirects=0)
        assert response.ok and response.body() == icon.read_bytes()
        assert response.headers["content-type"] == "image/svg+xml"
        assert response.headers["x-content-type-options"] == "nosniff"
        assert "sandbox" in response.headers["content-security-policy"]
        img = group.locator("img")
        expect(img).to_have_attribute("src", url)
        img.evaluate("image => image.decode()")
        print(key, "static SVG uploaded, byte-identical, browser decoded")
    page.reload()
    for key in ("icon", "auth_icon"):
        group = slots.locator("#upload-" + key).locator("xpath=../..")
        expect(group.locator("img")).to_have_count(1)
        group.locator("img").evaluate("image => image.decode()")
    page.context.clear_cookies()
    page.goto(base + "/-/login")
    icon_img = page.locator('.mw-account img[src*="icon-"]').first
    expect(icon_img).to_be_visible()
    icon_img.evaluate("image => image.decode()")
    print("PASS: persisted on refresh and login page")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--sidecar", type=Path)
    parser.add_argument("--chromium", type=Path)
    parser.add_argument("--svg", type=Path, help="optional static SVG fixture")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as temp, sync_playwright() as pw:
        root = Path(temp)
        icon = args.svg
        if not icon:
            icon = root / "test.svg"
            icon.write_text('<svg xmlns="http://www.w3.org/2000/svg" role="img" viewBox="0 0 16 16"><circle cx="8" cy="8" r="7"/></svg>')
        binary = args.binary.resolve()
        with database(root) as env:
            if args.sidecar:
                env["MAGNETAR_FTML_SIDECAR"] = str(args.sidecar.resolve())
            password = secrets.token_urlsafe(24)
            bootstrap(binary, root, env, password)
            with server(binary, root, env) as base:
                browser = pw.chromium.launch(executable_path=str(args.chromium.resolve()) if args.chromium else os.environ.get("CHROMIUM_BIN"))
                try:
                    with session(browser, base, password) as page:
                        exercise(page, base, icon.resolve())
                finally:
                    browser.close()


if __name__ == "__main__":
    main()
