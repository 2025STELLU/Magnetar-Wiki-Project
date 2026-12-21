"""Exercise the default reader on two sites with a real avatar and check-in."""
import argparse
import os
import secrets
import tempfile
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright
from community import sql
from subsite_isolation import api, login
from ui import bootstrap, database, server


def main():
    args = argparse.ArgumentParser(description=__doc__)
    args.add_argument("binary", type=Path)
    args.add_argument("--sidecar", required=True, type=Path)
    args.add_argument("--screenshots", type=Path)
    opt = args.parse_args()
    binary = opt.binary.resolve()
    with tempfile.TemporaryDirectory() as temp, sync_playwright() as pw:
        root = Path(temp)
        with database(root) as env:
            password = secrets.token_urlsafe(24)
            bootstrap(binary, root, env, password)
            sql(env, """INSERT INTO magnetar_checkins(user_id,last_checkin_date,streak,total_days)
                SELECT id,current_date,3,3 FROM web_user WHERE username='wikiadmin'""")
            env.update(MAGNETAR_SUBSITE_BASE="qa.localhost", MAGNETAR_FILES_DOMAIN="files.qa.localhost",
                       MAGNETAR_FTML_SIDECAR=str(opt.sidecar.resolve()))
            with server(binary, root, env) as base:
                hosts = {"localhost", "media.localhost", "sandbox.qa.localhost", "files.qa.localhost","atlas.qa.localhost"}
                browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM_BIN"))
                ctx = browser.new_context(locale="zh-CN", service_workers="block", reduced_motion="reduce")
                def local(route):
                    u = urlsplit(route.request.url)
                    if u.hostname in hosts and u.port==urlsplit(base).port and u.scheme=="http":
                        route.continue_()
                    else:
                        route.abort()
                ctx.route("**/*",local)
                p=ctx.new_page()
                p.set_default_timeout(6000)
                broken=[]
                p.on("requestfailed",lambda r: broken.append([r.url,r.failure]) if "/local--files/" in r.url else None)
                primary=base
                sub=base.replace("localhost","sandbox.qa.localhost")
                login(p,primary,"wikiadmin",password)
                for slug in ("sandbox","atlas"):
                    site=api(p,"/pw-api/console/subsites","POST",dict(slug=slug,title="F0921 "+slug,owner="wikireader"),expected=201)
                    assert site["media_domain"]=="files.qa.localhost/"+slug
                p.goto(primary+"/-/profile/edit")
                p.locator("#id_avatar").set_input_files(Path(__file__).resolve().parents[2]/"static/images/wikidot_avatar.png")
                p.locator("dialog.mw-avatar-crop .btn-primary").click()
                p.locator("form:has(#id_avatar) [type=submit]").first.click()
                saved=sql(env,"SELECT avatar FROM web_user WHERE username='wikiadmin'")
                assert saved.startswith("-/users/"),saved
                redirect=ctx.request.get(base+"/local--files/"+saved,headers={"Host":urlsplit(sub).netloc},max_redirects=0)
                assert redirect.status==302 and redirect.headers["location"]==f"//files.qa.localhost:{urlsplit(base).port}/sandbox/local--files/"+saved
                for host,issubsite in ((primary,False),(sub,True),(base.replace("localhost","atlas.qa.localhost"),True)):
                    if host == sub: login(p,host,"wikiadmin",password)
                    assert p.goto(host+"/").status==200
                    expect(p.locator("#account-topbutton")).to_have_text("更多")
                    p.wait_for_function("document.querySelector('#login-status img')?.complete === true")
                    img=p.locator("#login-status .w-user-link img")
                    assert str(img.get_attribute('src')).endswith('/'+saved) and img.evaluate("e=>e.naturalWidth")>0,(host,saved,img.get_attribute('src'),broken)
                    assert p.locator("body[data-mw-subsite]").count()==int(issubsite)
                    checked=p.locator(".checkin-widget .btn")
                    expect(checked).to_be_disabled()
                    expect(p.locator(".mw-checkin-streak")).to_contain_text("3")
                    assert checked.evaluate("e=>getComputedStyle(e).font")==p.locator(".mw-checkin-streak").evaluate("e=>getComputedStyle(e).font")
                    for width in (320,390,768,1280):
                        p.set_viewport_size({"width":width,"height":860})
                        heights=p.evaluate("""() => {
                          const rect=s=>document.querySelector(s).getBoundingClientRect();
                          const [a,b]=['#my-account','#account-topbutton'].map(rect);
                          return {over:document.documentElement.scrollWidth-innerWidth, align:Math.abs(a.top-b.top),
                            right:b.left>=a.right, gap:rect('#top-bar').top-rect('#search-top-box').bottom,
                            search:rect('#search-top-box').width,header:rect('#header').height,mh:b.height};
                        }""")
                        assert heights["over"]<=1 and heights["align"]<1 and heights["right"],(width,host,heights)
                        if width<=800: assert heights["mh"]>=44,(width,heights)
                        if issubsite: assert 0<=heights["gap"]<=6,(width,heights)
                        if width>=801:
                            side=p.locator("#side-bar a[aria-current]").first
                            expect(side).to_be_visible()
                            assert side.evaluate("e=>getComputedStyle(e).boxShadow")=="none"
                            p.keyboard.press("Tab")
                            side.focus()
                            assert side.evaluate("e=>e.matches(':focus-visible') && getComputedStyle(e).outlineStyle !== 'none'")
                        more=p.locator("#account-topbutton")
                        more.click()
                        expect(more).to_have_attribute("aria-expanded","true")
                        expect(p.locator("#account-options")).to_be_visible()
                        more.press("Tab")
                        assert p.evaluate("document.querySelector('#account-options').contains(document.activeElement)")
                        p.keyboard.press("Escape")
                        expect(more).to_be_focused()
                        more.press("Space")
                        expect(p.locator("#account-options")).to_be_visible()
                        p.mouse.click(1,1)
                        expect(more).to_have_attribute("aria-expanded","false")
                        if opt.screenshots:
                            opt.screenshots.mkdir(exist_ok=True,parents=True)
                            p.screenshot(path=str(opt.screenshots / (urlsplit(host).hostname.split(".")[0]+f"-{width}.png")))
                        print("PASS", urlsplit(host).hostname.split(".")[0], width, heights, flush=True)
                # A missing uploaded file must never loop on the same broken request.
                broken_url="**/local--files/"+saved
                attempts=[]
                ctx.route(broken_url,lambda r:(attempts.append(r.request.url),r.fulfill(status=404,body="missing")))
                p.reload()
                expect(p.locator("#login-status .w-user-link img")).to_have_attribute("src","/-/static/images/default_avatar.png")
                p.wait_for_function("document.querySelector('#login-status img')?.naturalWidth > 0")
                assert len(attempts)==1,attempts
                print("PASS same uploaded avatar on both sites, missing avatar falls back once",flush=True)
                browser.close()


if __name__=="__main__":
    main()
