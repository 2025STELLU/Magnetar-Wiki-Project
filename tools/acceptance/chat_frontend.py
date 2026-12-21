"""Deterministic browser checks for the chat UI; HTTP responses here are fixtures, not server integration."""
import argparse
import json
import mimetypes
import os
import shutil
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlparse, parse_qs

from playwright.sync_api import sync_playwright, expect

ROOT = Path(__file__).resolve().parents[2]
PREFIX = "/pw-api/chat/rooms"
PUBLIC = {"id": 1, "name": "公共频道", "protected": False, "unlocked": True}
PRIVATE = {"id": 2, "name": "校订小组", "protected": True, "unlocked": False}
DATE = "2026-12-20T10:31:00Z"

class Fixture:
    def __init__(self):
        self.rooms=[PUBLIC.copy(), PRIVATE.copy()]
        self.messages={1:[self.row(1,1,3,"编校组","目录里的三条时间线已经对齐。\n接下来核对引文格式。")], 2:[self.row(3,2,3,"编校组","这一条只在小组里可见。")]}
        self.next=10
        self.throttle=False
        self.can_create=True
        self.can_send=True
        self.events=[]
        self.changed=threading.Condition()
    @staticmethod
    def row(id,room,user,name,body): return dict(id=id,room_id=room,user_id=user,username=name,body=body,created_at=DATE)

def serve(fix):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self,*_): pass
        def result(self, data, status=200, mime="application/json", headers=None):
            body=data if isinstance(data,bytes) else json.dumps(data,ensure_ascii=False).encode()
            self.send_response(status);self.send_header("Content-Type",mime);self.send_header("Cache-Control","no-store");self.send_header("Content-Length",str(len(body)))
            for k,v in (headers or {}).items(): self.send_header(k,v)
            self.end_headers()
            try:self.wfile.write(body)
            except (BrokenPipeError,ConnectionResetError): pass
        def do_GET(self):
            path=urlparse(self.path).path
            if path=="/-/chat":
                assets="".join(f'<link rel="stylesheet" href="/-/static/{name}.css">' for name in ("wikidot-base","system","wikit-tokens","wikit-shell","chat"))
                page=f"""<!doctype html><html lang="zh-hans"><meta name="viewport" content="width=device-width,initial-scale=1"><meta charset=utf-8><title>磁星聊天室</title>{assets}<script type=module src="/-/static/app.js"></script><body class="system magnetar-chat-page"><div class=system-container><div class=system-content><div class=heading><h1>磁星聊天室</h1></div><div class=content><div id=magnetar-chat></div></div></div></div></body></html>"""
                return self.result(page.encode(),mime="text/html; charset=utf-8",headers={"Set-Cookie":"magnetar_csrftoken=local-fixture; Path=/; SameSite=Lax"})
            if path.startswith("/-/static/"):
                rel=path[len("/-/static/"):]
                file=(ROOT/"static"/rel).resolve()
                if (ROOT/"static").resolve() not in file.parents or not file.is_file(): return self.result({},404)
                return self.result(file.read_bytes(),mime=mimetypes.guess_type(rel)[0] or "application/octet-stream")
            q=parse_qs(urlparse(self.path).query)
            if path==PREFIX: return self.result(dict(rooms=fix.rooms,user_id=2,can_create=fix.can_create,can_send=fix.can_send))
            if path.startswith(PREFIX+"/") and path.endswith("/messages"):
                ident=int(path.split("/")[-2]); room=next(r for r in fix.rooms if r["id"]==ident)
                if room["protected"] and not room["unlocked"]: return self.result({"code":"room_locked"},403)
                last=int(q.get("after",[-1])[0])
                with fix.changed:
                    if "wait" in q: fix.changed.wait_for(lambda:any(m["id"]>last for m in fix.messages[ident]),timeout=1.5)
                    return self.result({"messages":[m for m in fix.messages[ident] if m["id"]>last]})
            self.result({},404)
        def do_POST(self):
            data=json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            path=urlparse(self.path).path
            if self.headers.get("X-CSRFToken")!="local-fixture": return self.result({"code":"csrf"},403)
            fix.events.append(path)
            if path==PREFIX:
                room={"id":len(fix.rooms)+1,"name":data["name"],"protected":bool(data.get("password")),"unlocked":True}
                fix.rooms.append(room);fix.messages[room["id"]]=[]
                return self.result({"room":room},201)
            ident=int(path.split("/")[-2])
            if path.endswith("/unlock"):
                if data["password"]!="local-fixture-pass":return self.result({"code":"wrong_password"},403)
                next(r for r in fix.rooms if r["id"]==ident)["unlocked"]=True
                return self.result({"ok":True})
            if path.endswith("/messages"):
                if fix.throttle: fix.throttle=False;return self.result({"code":"rate_limited"},429,headers={"Retry-After":"1"})
                with fix.changed:
                    fix.next+=1
                    row=fix.row(fix.next,ident,2,"林岚",data["body"])
                    fix.messages[ident].append(row);fix.changed.notify_all()
                return self.result({"message":row},201)
            self.result({},404)
    srv=ThreadingHTTPServer(("127.0.0.1",0),Handler)
    srv.daemon_threads=True
    threading.Thread(target=srv.serve_forever,daemon=True).start()
    return srv

def run(output):
    fix=Fixture()
    srv=serve(fix)
    try:
        with sync_playwright() as p:
            exe=os.environ.get("CHROMIUM") or shutil.which("chromium") or shutil.which("chromium-browser")
            b=p.chromium.launch(executable_path=exe, headless=True, args=["--no-sandbox"])
            page=b.new_page(viewport={"width":1280,"height":800}, locale="zh-CN",color_scheme="light")
            errors=[]
            page.on("pageerror",lambda ex:errors.append(str(ex)))
            page.goto(f"http://127.0.0.1:{srv.server_port}/-/chat")
            by=page.get_by_test_id
            expect(by("chat-link-state")).to_have_text("实时连接",timeout=20000)
            expect(by("chat-log")).to_contain_text("目录里的三条时间线")
            expect(by("chat-room")).to_have_count(2)
            by("chat-create").click()
            expect(by("chat-room-name")).to_be_focused()
            page.keyboard.press("Escape")
            expect(by("chat-room-name")).to_have_count(0)
            expect(by("chat-create")).to_be_focused()
            by("chat-create").click();by("chat-room-name").fill("临时校稿组");by("chat-create-password").fill("local-fixture-pass")
            by("chat-create-submit").click();expect(page.locator(".chat-room-head h2")).to_have_text("临时校稿组")
            expect(by("chat-room")).to_have_count(3)
            by("chat-room").filter(has_text="校订小组").click()
            expect(by("chat-log")).to_have_count(0)
            expect(page.get_by_text("这一条只在小组里可见。")).to_have_count(0)
            if output:page.screenshot(path=str(output/"locked-desktop.png"))
            by("chat-unlock-password").fill("wrong-fixture-password")
            by("chat-unlock-submit").click();expect(by("chat-notice")).to_contain_text("不正确")
            expect(by("chat-unlock-password")).to_be_focused()
            by("chat-unlock-password").fill("local-fixture-pass")
            by("chat-unlock-submit").click();expect(by("chat-log")).to_contain_text("这一条只在小组里可见。")
            text="标题 <2026> & 科幻\n林岚：已校对。"
            by("chat-message-body").fill(text)
            by("chat-message-body").evaluate('(e)=>e.dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",keyCode:229,isComposing:true,bubbles:true,cancelable:true}))')
            assert fix.events.count(PREFIX+"/2/messages")==0
            by("chat-send").click()
            expect(by("chat-message-text").filter(has_text="标题 <2026>")).to_have_count(1)
            expect(by("chat-message-body")).to_have_value("")
            fix.throttle=True
            by("chat-message-body").fill("这句先保留在输入框")
            by("chat-message-body").press("Enter")
            expect(by("chat-notice")).to_contain_text("防刷屏")
            expect(by("chat-send")).to_be_disabled()
            expect(by("chat-message-body")).to_have_value("这句先保留在输入框")
            expect(by("chat-send")).to_be_enabled(timeout=4000)
            by("chat-message-body").press("Enter")
            expect(by("chat-log")).to_contain_text("这句先保留在输入框")
            if output:page.screenshot(path=str(output/"open-desktop.png"))
            for width,height in [(320,700),(390,844),(680,768),(768,650),(1280,800)]:
                page.set_viewport_size({"width":width,"height":height})
                assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth"),width
                if width<=680:
                    page.get_by_role("button",name="展开群列表").click()
                    expect(by("chat-room").first).to_be_visible()
                    by("chat-room").filter(has_text="公共频道").click()
                    expect(page.locator(".chat-room-head h2")).to_have_text("公共频道")
                    expect(by("chat-room").first).not_to_be_visible()
                    if output and width==390:page.screenshot(path=str(output/"mobile.png"))
            by("chat-message-body").fill("字"*2000+"🧭")
            expect(by("chat-send")).to_be_disabled()
            by("chat-message-body").fill("字"*1999+"🧭")
            expect(by("chat-send")).to_be_enabled()
            fix.can_create=fix.can_send=False
            by("chat-refresh").click()
            expect(by("chat-create")).to_have_count(0);expect(by("chat-message-body")).to_have_count(0);expect(by("chat-log")).to_be_visible()
            assert not errors, errors
            b.close()
        print("PASS: create, focus return, capability gating, separate password, hidden history, IME, plain text, send/echo, 429 draft & cooldown, mobile layouts 320–1280, Unicode length, read-only. Browser used fixture endpoints.")
    finally:srv.shutdown();srv.server_close()
if __name__=="__main__":
    parser=argparse.ArgumentParser();parser.add_argument("--screenshots",type=Path)
    opts=parser.parse_args()
    if opts.screenshots:opts.screenshots.mkdir(parents=True,exist_ok=True)
    run(opts.screenshots)
