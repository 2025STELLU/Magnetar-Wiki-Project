"""Check sandbox visibility with PostgreSQL and Chromium. Use a binary built with
-tags nocgo,assets and pass --previous to also check a sandbox upgraded in place.
"""
import argparse
from contextlib import ExitStack
from pathlib import Path
import secrets
import subprocess
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from community import sql
from subsite_isolation import api, login
from ui import bootstrap, database, server

WORK = "/pw-api/works"
SUBSITES = "/pw-api/console/subsites"
PRIVATE = "Member notebook fixture"
RESTRICTED = "Staff notice fixture"


def page(browser, base, stack):
    allowed = {"localhost", "sandbox.qa.localhost", "media.localhost", "files.qa.localhost"}
    ctx = browser.new_context(locale="zh-CN", service_workers="block")
    stack.callback(ctx.close)
    def route(r):
        u = urlsplit(r.request.url)
        if u.scheme == "http" and u.hostname in allowed and u.port == urlsplit(base).port:
            r.continue_()
        else:
            r.abort()
    ctx.route("**/*", route)
    p = ctx.new_page()
    p.set_default_timeout(6500)
    return p


def article(p, ref, source):
    return api(p, "/pw-api/articles/new", "POST", {"pageId": ref, "title": ref, "source": source}, 201)


def state(p, ref):
    return api(p, WORK + "?op=work&page=" + ref)


def toggle(p, aid, value, expected=200):
    return api(p, WORK, "POST", {"action": "setSandboxPublic", "articleId": aid, "on": value}, expected)


def exercise(binary, root, env, browser, password, create, old):
    with server(binary, root, env) as base, ExitStack() as stack:
        sub = base.replace("localhost", "sandbox.qa.localhost")
        admin, guest, member, peer = [page(browser, base, stack) for _ in range(4)]
        if create:
            login(admin, base, "wikiadmin", password)
            row = api(admin, SUBSITES, "POST", {"slug":"sandbox","title":"沙盒","owner":"second"},201)
            roles = api(admin, SUBSITES + "/roles?siteId=" + str(row["id"]))["roles"]
            role = next(r["id"] for r in roles if r["slug"]=="member")
            for name in ("wikireader", "observer"):
                api(admin, SUBSITES + "/roles", "POST", {"siteId":row["id"], "roleId":role,
                                                         "action":"grant","username":name})
        login(admin, sub, "wikiadmin", password)
        login(member, sub, "wikireader", password)
        login(peer, sub, "observer", password)
        for who in (guest, admin):
            assert who.goto(sub+"/").status == 200
            expect(who.locator("#page-content")).to_contain_text("把零散的知识，连成星图")
            s = state(who,"main")
            if old:
                assert s["sandbox"]["public"] is False
                expect(who.locator(".w-sandbox-bar")).to_contain_text("私有")
            else:
                assert "sandbox" not in s
                expect(who.locator(".w-sandbox-bar")).to_have_count(0)
        if old:
            toggle(admin, state(admin,"main")["articleId"], True)
            print("PASS old binary: anonymous home content 200, yet header labeled private; obsolete row seeded", flush=True)
            return
        for ref in ("main","nav:top","nav:side","search:site","forum:start"):
            assert guest.goto(sub+"/"+ref).status == 200
            s = state(guest,ref)
            assert "sandbox" not in s
            toggle(admin,s["articleId"],True,403)
            toggle(admin,s["articleId"],False,403)
        print("PASS anonymous home/nav/search/forum readable; no draft bar, admin cannot toggle them", flush=True)

        for ref,msg in (("system:welcome","Welcome to this sandbox"),("nav:custom","Custom sandbox menu"),
                        ("admin:review",RESTRICTED),("system:help","Shared help fixture")):
            article(admin,ref,msg)
        # An explicit category read restriction still governs site-owned pages.
        sql(env, """
            INSERT INTO web_category (site_id,name,is_indexed)
              SELECT id,'admin',false FROM web_site WHERE slug='sandbox' ON CONFLICT DO NOTHING;
            WITH rule AS (
              INSERT INTO web_rolepermissionsoverride (role_id) SELECT r.id FROM web_role r
              JOIN web_site s ON s.id=r.site_id WHERE s.slug='sandbox' AND r.slug='everyone' RETURNING id),
              cat AS (SELECT c.id FROM web_category c JOIN web_site s ON s.id=c.site_id
                      WHERE s.slug='sandbox' AND c.name='admin'),
              link AS (INSERT INTO web_category_permissions_override(category_id,rolepermissionsoverride_id)
                       SELECT cat.id,rule.id FROM cat,rule)
            INSERT INTO web_rolepermissionsoverride_restrictions(rolepermissionsoverride_id,permission_id)
                SELECT rule.id,p.id FROM rule,auth_permission p WHERE p.codename='view_articles';
            UPDATE web_site SET home_page='system:welcome' WHERE slug='sandbox';
            INSERT INTO web_category (site_id,name,is_indexed,nav_top,nav_side)
                 SELECT id,'system',true,'nav:custom','nav:side' FROM web_site WHERE slug='sandbox'
                 ON CONFLICT(site_id,name) DO UPDATE SET nav_top='nav:custom',nav_side='nav:side';
        """)
        assert guest.goto(sub+"/").status==200
        expect(guest.locator("#page-content")).to_contain_text("Welcome to this sandbox")
        expect(guest.locator("#top-bar")).to_contain_text("Custom sandbox menu")
        for who in (guest, peer):
            assert who.goto(sub+"/admin:review").status in (403,404)
            expect(who.locator("body")).not_to_contain_text(RESTRICTED)
            assert who.evaluate("async () => (await fetch('/pw-api/console/subsites')).status") in (401,403)
        assert admin.goto(sub+"/admin:review").status==200
        expect(admin.locator("#page-content")).to_contain_text(RESTRICTED)
        print("PASS configured shared homepage/nav readable, restricted notice and control API remain restricted", flush=True)

        ref="wikireader:notebook"
        member.goto(sub+"/")
        article(member,ref,PRIVATE)
        own = state(member,ref)
        assert own["sandbox"]["canToggle"] and not own["sandbox"]["public"]
        aid=own["articleId"]
        for who in (guest,peer):
            assert who.goto(sub+"/"+ref).status in (403,404)
            expect(who.locator("body")).not_to_contain_text(PRIVATE)
        toggle(member,aid,True)
        assert guest.goto(sub+"/"+ref).status==200
        expect(guest.locator("#page-content")).to_contain_text(PRIVATE)
        toggle(member,aid,False)
        assert guest.goto(sub+"/"+ref).status in (403,404)
        print("PASS owner can share then unshare; anonymous and other members cannot read a private draft",flush=True)

        # Selecting a private notebook as a layout source cannot grant anyone read access.
        sql(env,"UPDATE web_site SET home_page='wikireader:notebook' WHERE slug='sandbox';"
                "UPDATE web_category SET nav_top='wikireader:notebook' WHERE name='system' AND site_id="
                "(SELECT id FROM web_site WHERE slug='sandbox');")
        assert guest.goto(sub+"/").status in (403,404)
        assert guest.goto(sub+"/system:help").status==200
        expect(guest.locator("body")).not_to_contain_text(PRIVATE)
        assert member.goto(sub+"/").status==200
        expect(member.locator("#page-content")).to_contain_text(PRIVATE)
        # Public layout can include both a public guide and a viewer-specific notebook.
        article(admin,"nav:guide","[[include system:help]]\n\n[[include wikireader:notebook]]")
        sql(env,"UPDATE web_category SET nav_top='nav:guide' WHERE name='system' AND site_id="
                "(SELECT id FROM web_site WHERE slug='sandbox');")
        for who,may_read in ((member,True),(guest,False),(peer,False),(member,True)):
            assert who.goto(sub+"/system:welcome").status==200
            nav=who.locator("#top-bar")
            expect(nav).to_contain_text("Shared help fixture")
            if may_read:
                expect(nav).to_contain_text(PRIVATE)
            else:
                expect(who.locator("body")).not_to_contain_text(PRIVATE)
        print("PASS custom nav/home and nested references respect the reader, including warm renders",flush=True)


def main():
    ap=argparse.ArgumentParser()
    ap.add_argument("--binary", required=True, type=Path)
    ap.add_argument("--previous", type=Path)
    ap.add_argument("--browser", type=Path, required=True)
    ap.add_argument("--sidecar", type=Path, required=True)
    args=ap.parse_args()
    with sync_playwright() as pw:
        browser=pw.chromium.launch(executable_path=str(args.browser.resolve()))
        for previous in ([args.previous,None] if args.previous else [None]):
            with tempfile.TemporaryDirectory() as tmp, database(Path(tmp)) as env:
                root=Path(tmp)
                password=secrets.token_urlsafe(20)
                old=previous.resolve() if previous else None
                fixed=args.binary.resolve()
                env.update(MAGNETAR_SUBSITE_BASE="qa.localhost",MAGNETAR_FILES_DOMAIN="files.qa.localhost",
                           MAGNETAR_FTML_SIDECAR=str(args.sidecar.resolve()))
                bootstrap(old or fixed,root,env,password)
                for name in ("second","observer"):
                    flags=["-data-dir",root/"wiki","-database",env["DATABASE_URL"]]
                    subprocess.run([old or fixed,"admin","create","-name",name,"-password-stdin","-yes",*flags],
                                   env=env,input=password+"\n",text=True,stdout=subprocess.DEVNULL,check=True)
                    subprocess.run([old or fixed,"admin","revoke","-name",name,*flags],env=env,
                                   stdout=subprocess.DEVNULL,check=True)
                if old:
                    exercise(old,root,env,browser,password,True,True)
                exercise(fixed,root,env,browser,password,not old,False)
                print("PASS", "existing sandbox upgrade" if old else "new sandbox provision",flush=True)
        browser.close()

if __name__ == "__main__":
    main()
