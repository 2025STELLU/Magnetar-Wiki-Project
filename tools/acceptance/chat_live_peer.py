"""Test the PostgreSQL chat feed between two local Magnetar server processes."""

import argparse
from contextlib import ExitStack
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
import time

from playwright.sync_api import sync_playwright

from chat_room import API, fixture, login, page
from editor_library import authenticated_json
from ui import bootstrap, database, server


def wait_for_feeds(env):
    stmt = """SELECT count(*) FROM pg_stat_activity
              WHERE datname=current_database() AND state='idle'
              AND query='LISTEN "magnetar_chat"'"""
    for _ in range(50):
        n = subprocess.check_output(["psql", "-XAtq", "-d", "ui_smoke", "-c", stmt],
                                    env=env, text=True).strip()
        if n == "2":
            return
        time.sleep(0.1)
    raise AssertionError(f"expected two independent LISTEN connections; found {n}")


def start_wait(p, target, after):
    url = f"{target}/messages?after={after}&wait=1"
    with p.expect_request(lambda r: r.url.endswith(url)):
        p.evaluate("""url => {
            window.peerResult = null;
            fetch(url, {cache: 'no-store'}).then(async r => {
                window.peerResult = {status:r.status, data:await r.json()};
            }).catch(() => { window.peerResult = {status:0, data:{}}; });
        }""", url)
    # The requested room and cursor are initially empty.
    p.wait_for_timeout(150)
    assert p.evaluate("window.peerResult === null")


def finish(p):
    p.wait_for_function("window.peerResult !== null", timeout=25000)
    return p.evaluate("window.peerResult")


def run(binary):
    with tempfile.TemporaryDirectory(prefix="magnetar-chat-peers-") as d, sync_playwright() as pw:
        root = Path(d)
        reader_root, writer_root = root / "reader", root / "writer"
        reader_root.mkdir()
        writer_root.mkdir()
        with database(root) as env, ExitStack() as stack:
            pw_login = secrets.token_urlsafe(24)
            bootstrap(binary, reader_root, env, pw_login)
            fixture(env)
            local = {**env, "MAGNETAR_CHAT_PREVIEW": "1"}
            reader_base = stack.enter_context(server(binary, reader_root, local))
            writer_base = stack.enter_context(server(binary, writer_root, local))
            assert reader_base != writer_base
            wait_for_feeds(env)
            browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
            stack.callback(browser.close)
            errors = []
            member = page(stack, browser, reader_base, errors)
            admin = page(stack, browser, writer_base, errors)
            login(admin, "wikiadmin", pw_login)
            login(member, "wikireader", pw_login)
            status, data = authenticated_json(admin, API, {"name": "跨节点讨论"})
            assert status == 201, (status, data)
            target = API + "/" + str(data["room"]["id"])
            # All POSTs hit the writer, all waits hit the other process.
            ids, timings = [], []
            for text in ("跨节点送达一", "跨节点送达二", "跨节点送达三"):
                start_wait(member, target, ids[-1] if ids else 0)
                start = time.monotonic()
                status, data = authenticated_json(admin, target + "/messages", {"body": text})
                assert status == 201
                msg = data["message"]
                result = finish(member)
                timings.append(round(1000 * (time.monotonic() - start)))
                assert result["status"] == 200 and result["data"]["messages"] == [msg]
                assert msg["body"] == text and (not ids or ids[-1] < msg["id"])
                ids.append(msg["id"])
            print("PASS 3/3 real inter-process committed messages, ordered and exact once; "
                  f"observed POST-through-peer-browser ms: {timings}", flush=True)

            # End a real signed session normally while its read is already in flight.
            start_wait(member, target, ids[-1])
            out = member.request.get("/-/logout", max_redirects=0)
            assert out.status in (302, 303)
            status, _ = authenticated_json(admin, target + "/messages", {"body": "退出后不可见"})
            assert status == 201
            result = finish(member)
            assert result["status"] == 401 and result["data"]["code"] == "login_required"
            assert "messages" not in result["data"]
            assert not errors, errors
            print("PASS real session logout during peer long poll: 401 without message content", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    run(parser.parse_args().binary.resolve())
