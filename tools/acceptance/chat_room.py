"""Browser acceptance on a new, loopback-only Magnetar instance. Never targets a remote server."""
import argparse
from contextlib import ExitStack
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright
from chat_capture import Recording
from editor_library import authenticated_json
from ui import bootstrap, database, server

CHAT = "/-/chat"
API = "/pw-api/chat/rooms"
SIZE = dict(width=1280, height=604)

def fixture(env):
    subprocess.run(["psql","-XAtq","-v","ON_ERROR_STOP=1","-d","ui_smoke"], env=env,
                   input="""INSERT INTO web_user_roles (user_id,role_id)
                   SELECT u.id, r.id FROM web_user u CROSS JOIN web_role r
                   JOIN web_site s ON s.id=r.site_id WHERE u.username='wikireader'
                   AND r.slug='member' AND s.slug='wikit' ON CONFLICT DO NOTHING;""",
                   text=True, check=True, stdout=subprocess.DEVNULL)

def page(stack, browser, base, errors):
    context = browser.new_context(base_url=base, viewport=SIZE, locale="zh-CN", timezone_id="Asia/Shanghai", service_workers="block")
    stack.callback(context.close)
    port = urlsplit(base).port
    def local(route):
        target = urlsplit(route.request.url)
        if target.hostname in ("localhost","127.0.0.1","media.localhost") and target.port == port:
            route.continue_()
        else:
            route.abort()
    context.route("**/*",local)
    p=context.new_page()
    p.set_default_timeout(10000)
    p.on("pageerror", lambda exc: errors.append(str(exc)[:240]))
    return p

def login(p, username, password):
    p.goto("/-/login")
    p.locator("#id_username").fill(username)
    p.locator("#id_password").fill(password)
    with p.expect_navigation(wait_until="domcontentloaded"):
        p.locator("#id_password").press("Enter")
    p.goto("/")
    expect(p.locator("#login-status")).to_contain_text(username)

def run(args):
    if args.capture:
        args.capture.mkdir(parents=True, exist_ok=False)
    with tempfile.TemporaryDirectory(prefix="magnetar-chat-live-") as tmp, sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        root=Path(tmp)
        secret=secrets.token_urlsafe(24)
        errors=[]
        with database(root) as env:
            bootstrap(args.binary,root,env,secret)
            fixture(env)
            if not args.baseline:
                with server(args.binary,root,env) as base, ExitStack() as stack:
                    disabled=page(stack,browser,base,errors)
                    login(disabled,"wikiadmin",secret)
                    for path in (CHAT, API):
                        assert disabled.request.get(path).status==404, "preview unexpectedly accessible without flag: "+path
                    print("PASS preview disabled by default, even for an admin",flush=True)
            with server(args.binary,root,{**env,"MAGNETAR_CHAT_PREVIEW":"1"}) as base, ExitStack() as stack:
                admin=page(stack,browser,base,errors)
                member=page(stack,browser,base,errors)
                login(admin,"wikiadmin",secret); login(member,"wikireader",secret)
                assert admin.request.get("/pw-api/console/overview").status==200
                assert member.request.get("/pw-api/console/overview").status==403
                print("PASS isolated server, separate authenticated Chromium sessions, admin vs member",flush=True)
                recording=Recording({"admin":admin,"member":member},args.capture)
                if args.baseline:
                    with recording.scene("baseline",["admin","member"],"本地录屏检查","环境验证，不是功能演示"):
                        admin.goto("/-/console/roles"); admin.locator("#role-category-editor").first.wait_for()
                        member.wait_for_timeout(1400)
                    assert not errors,errors
                    return
                exercise(admin,member,recording,browser,stack,errors,base,secret)
            if not args.baseline:
                with server(args.binary,root,{**env,"MAGNETAR_CHAT_PREVIEW":"1"}) as base, ExitStack() as stack:
                    fresh=page(stack,browser,base,errors)
                    login(fresh,"wikireader",secret)
                    status,meta=authenticated_json(fresh,API)
                    assert status==200
                    room=next(r for r in meta['rooms'] if r['name']==ROOM)
                    assert room['protected'] and not room['unlocked']
                    denied,_=authenticated_json(fresh,f"{API}/{room['id']}/messages")
                    assert denied==403
                    print("PASS DB and lock survive process restart; new login does not inherit the key",flush=True)
                assert not errors,errors
        browser.close()


ROOM="夜航编辑室"
FIRST="草稿第一版已整理好，今晚可以开始校对了。"
ANSWER="收到了。我来核对索引和引用。"
REPLY="好，修订意见直接留在这个群里。"
REPEAT="请查收修订稿。"

def hold(p, ms, recording):
    if recording.output:
        p.wait_for_timeout(ms)

def enter_text(p, input_, words, recording):
    input_.fill("")
    input_.focus()
    for w in words:
        p.keyboard.insert_text(w)
        hold(p,190,recording)

def send(p, text, status=201):
    composer=p.get_by_test_id("chat-message-body")
    composer.fill(text)
    with p.expect_response(lambda r: r.request.method=="POST" and urlsplit(r.url).path.endswith("/messages")) as sent:
        p.get_by_test_id("chat-send").click()
    assert sent.value.status==status,(sent.value.status,status)
    return sent.value

def visibility(p, width):
    p.set_viewport_size({"width":width,"height":SIZE["height"]})
    p.evaluate("new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))")
    overflow=p.evaluate("document.documentElement.scrollWidth-document.documentElement.clientWidth")
    assert overflow<=1,(width,overflow)

def exercise(admin,member,recording,browser,stack,errors,base,login_password):
    room_password=secrets.token_urlsafe(14)
    guest=page(stack,browser,base,errors)
    status=guest.request.get(API).status
    assert status in (401,403),("unexpected guest list",status)
    guest.goto(CHAT); expect(guest.locator("#id_username")).to_be_visible()
    for p in (admin,member):
        p.goto(CHAT)
    expect(admin.get_by_test_id("chat-create")).to_be_visible()
    expect(member.get_by_test_id("chat-create")).to_have_count(0)
    status,meta=authenticated_json(member,API)
    assert status==200 and not meta["can_create"] and meta["can_send"]
    status,denied=authenticated_json(member,API,{"name":"未授权群"})
    assert status==403
    print("PASS defaults: guest must log in; ordinary role cannot create, including direct POST",flush=True)
    roles=admin.request.get("/pw-api/console/roles/list").json()["roles"]
    admin_role=next(r for r in roles if r['slug']=='admin')
    admin.goto("/-/console/roles?edit="+str(admin_role['id']))
    key=admin.locator('label[title^="create_chat_rooms"]')
    expect(key).to_contain_text("创建聊天室")
    key.evaluate("e=>e.scrollIntoView({block:'center',behavior:'instant'})")
    key.locator("button").focus()
    key.hover()
    with recording.scene("01-role",["admin"],"谁能建群，由站点角色决定","管理员默认拥有「创建聊天室」；普通成员默认没有。"):
        hold(admin,3600,recording)
    admin.goto(CHAT)
    with recording.scene("02-create",["admin"],"管理员新建「夜航编辑室」","为这个群单独设置口令，不使用账号登录密码。"):
        hold(admin,1400,recording)
        admin.get_by_test_id("chat-create").click()
        n=admin.get_by_test_id("chat-room-name")
        enter_text(admin,n,["夜航","编辑室"],recording)
        pw=admin.get_by_test_id("chat-create-password")
        expect(pw).to_have_attribute("type","password")
        pw.fill(room_password)
        hold(admin,1450,recording)
        with admin.expect_response(lambda r: r.request.method=="POST" and urlsplit(r.url).path==API) as made:
            admin.get_by_test_id("chat-create-submit").click()
        assert made.value.status==201
        rid=made.value.json()['room']['id']
        expect(admin.get_by_test_id("chat-message-body")).to_be_visible()
        hold(admin,530,recording)
        send(admin,FIRST)
        expect(admin.get_by_test_id("chat-log")).to_contain_text(FIRST)
        hold(admin,1450,recording)
    target=f"{API}/{rid}"
    member.goto(CHAT)
    status,meta=authenticated_json(member,API)
    assert status==200
    assert any(r['id']==rid and r['protected'] and not r['unlocked'] for r in meta['rooms'])
    status,_=authenticated_json(member,target+'/messages'); assert status==403
    status,_=authenticated_json(member,target+'/messages',{"body":"should not be sent"}); assert status==403
    assert FIRST not in member.locator("body").inner_text()
    with recording.scene("03-lock",["member"],"成员已登录，仍要输入群口令","验证前无法读历史或发言。输错会留在门外，正确才显示对话。"):
        hold(member,1100,recording)
        member.get_by_test_id("chat-room").filter(has_text=ROOM).click()
        pw=member.get_by_test_id("chat-unlock-password")
        expect(pw).to_be_visible(); expect(pw).to_have_attribute("type","password")
        pw.fill("not-this-room")
        with member.expect_response(lambda r: r.request.method=='POST' and urlsplit(r.url).path.endswith('/unlock')) as bad:
            member.get_by_test_id("chat-unlock-submit").click()
        assert bad.value.status==403
        assert FIRST not in member.locator("body").inner_text()
        hold(member,1400,recording)
        pw.fill(room_password)
        hold(member,900,recording)
        with member.expect_response(lambda r: r.request.method=="POST" and urlsplit(r.url).path.endswith("/unlock")) as ok:
            member.get_by_test_id("chat-unlock-submit").click()
        assert ok.value.status==200
        expect(member.get_by_test_id("chat-log")).to_contain_text(FIRST)
        hold(member,1400,recording)
    print("PASS new protected room, before-unlock write/read denied, incorrect and correct secondary passwords",flush=True)
    for p in (admin,member): visibility(p,634)
    nav={k:0 for k in ("admin","member")}
    def watch(k,p):
        def note(frame):
            if frame==p.main_frame: nav[k]+=1
        p.on('framenavigated',note)
        return lambda: p.remove_listener('framenavigated',note)
    unwatch=[watch("admin",admin),watch("member",member)]
    with recording.scene("04-live",["admin","member"],"两套独立会话，不刷新就能收到对方发言","左：管理员 wikiadmin　／　右：普通成员 wikireader"):
        hold(member,900,recording)
        enter_text(member,member.get_by_test_id("chat-message-body"),["收到了。","我来核对","索引和引用。"],recording)
        member.get_by_test_id("chat-send").click()
        expect(admin.get_by_test_id("chat-log").get_by_text(ANSWER,exact=True)).to_have_count(1,timeout=14000)
        hold(member,1100,recording)
        enter_text(admin,admin.get_by_test_id("chat-message-body"),["好，","修订意见","直接留在这个群里。"],recording)
        admin.get_by_test_id("chat-send").click()
        expect(member.get_by_test_id("chat-log").get_by_text(REPLY,exact=True)).to_have_count(1,timeout=14000)
        hold(admin,2100,recording)
    for stop in unwatch: stop()
    assert nav=={"admin":0,"member":0},nav
    print("PASS bidirectional updates across separate cookie jars, zero top-level navigations and no duplicate renders",flush=True)
    for p in (member,admin): visibility(p,SIZE["width"])
    with recording.scene("05-spam",["member"],"重复刷屏时，服务端拒绝多余的消息","同一内容连续发送三次，前两条入库，第三条被拒。"):
        hold(member,700,recording)
        for i in range(2):
            send(member,REPEAT)
            hold(member,420,recording)
        rejected=send(member,REPEAT,status=429)
        assert int(rejected.headers['retry-after'])>=1
        expect(member.get_by_test_id("chat-notice")).to_be_visible()
        assert member.get_by_test_id("chat-notice").inner_text().strip()
        hold(member,2300,recording)
    status,history=authenticated_json(member,target+'/messages')
    assert status==200 and sum(m['body']==REPEAT for m in history['messages'])==2
    for msg in (FIRST,ANSWER,REPLY):
        assert sum(m['body']==msg for m in history['messages'])==1
    print("PASS duplicate rejection (HTTP 429 + Retry-After); database-backed history includes exactly two accepted repeat messages",flush=True)
    for width in (375,768,1280):
        visibility(member,width)
        expect(member.get_by_test_id("chat-message-body")).to_be_visible()
    print("PASS member chat view at 375 / 768 / 1280 px without document overflow",flush=True)
    # Repair after a real disconnected browser, without replacing the page.
    member.context.set_offline(True)
    try:
        expect(member.get_by_test_id("chat-link-state")).to_have_attribute("data-state","offline")
        send(admin,"网络恢复后，这条消息应当补上。")
        expect(member.get_by_test_id("chat-log").get_by_text("网络恢复后，这条消息应当补上。",exact=True)).to_have_count(0)
    finally:
        member.context.set_offline(False)
    expect(member.get_by_test_id("chat-log").get_by_text("网络恢复后，这条消息应当补上。",exact=True)).to_have_count(1,timeout=40000)
    print("PASS after a temporary browser disconnect, UI catches up without duplicate history",flush=True)
    # Explicitly delegate one capability without making the member a site or platform admin.
    status, grant=authenticated_json(admin,"/pw-api/console/roles/save",
        {"slug":"chat_hosts","name":"群聊主持","description":"只委派建群","permissions":["create_chat_rooms"],"deny":[]})
    assert status==200,(status,grant)
    role=next(r for r in admin.request.get("/pw-api/console/roles/list").json()['roles'] if r['slug']=='chat_hosts')
    uid=meta['user_id']
    ep="/pw-api/console/users/update"
    status,_=authenticated_json(admin,ep,{'user_id':uid,'action':'role','role_id':role['id'],'enabled':True})
    assert status==200
    status,changed=authenticated_json(member,API); assert status==200 and changed['can_create']
    status,public=authenticated_json(member,API,{'name':'公开讨论'})
    assert status==201 and not public['room']['protected']
    assert member.request.get("/pw-api/console/overview").status==403
    status,_=authenticated_json(admin,ep,{'user_id':uid,'action':'role','role_id':role['id'],'enabled':False}); assert status==200
    status,reverted=authenticated_json(member,API); assert status==200 and not reverted['can_create']
    print("PASS role grant and revoke; delegated member can create an unprotected room without console admin access",flush=True)


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary",required=True,type=lambda p: Path(p).resolve(strict=True))
    parser.add_argument("--capture",type=Path)
    parser.add_argument("--baseline",action="store_true",help="verify two sessions and real recording only")
    run(parser.parse_args())
