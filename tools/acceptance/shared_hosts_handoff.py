"""Rehearse shared-media and sandbox routing without a public tunnel or real data."""
import argparse
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
from urllib.error import HTTPError
from urllib.parse import urlsplit
from urllib.request import Request, ProxyHandler, build_opener

from playwright.sync_api import sync_playwright
from subsite_isolation import api, login
from ui import bootstrap, database, server
from search_navigation import view


def read(base, hostname, path):
    port = urlsplit(base).port
    req = Request(base + path, headers={"Host": f"{hostname}:{port}"})
    try:
        res = build_opener(ProxyHandler({})).open(req, timeout=10)
    except HTTPError as e:
        res = e
    with res:
        return res.status, res.read()


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("binary", type=Path)
    p.add_argument("--sidecar", required=True, type=Path)
    args = p.parse_args()
    binary = args.binary.resolve()
    with tempfile.TemporaryDirectory() as temp, sync_playwright() as pw:
        root = Path(temp)
        with database(root) as env:
            password = secrets.token_urlsafe(24)
            bootstrap(binary, root, env, password)

            def cli(*opts):
                subprocess.run([binary, *opts, "-data-dir", root/"wiki",
                                "-database", env["DATABASE_URL"]], env=env,
                               check=True, stdout=subprocess.DEVNULL)

            cli("createsite", "-slug", "sandbox", "-domain", "sandbox.localhost",
                "-title", "Fixture sandbox", "-headline", "Fixture only")
            cli("seed", "-site", "sandbox")
            cli("site", "rebind", "-slug", "wikit", "-domain", "localhost",
                "-media-domain", "files.localhost/wikit")
            cli("site", "rebind", "-slug", "sandbox", "-domain", "sandbox.localhost",
                "-media-domain", "files.localhost/sandbox")
            env.update(MAGNETAR_FILES_DOMAIN="files.localhost",
                       MAGNETAR_SUBSITE_BASE="localhost",
                       MAGNETAR_FTML_SIDECAR=str(args.sidecar.resolve()))
            with server(binary, root, env) as base:
                status, sandbox = read(base, "sandbox.localhost", "/")
                assert status == 200 and b"Fixture sandbox" in sandbox, status
                status, bare_files = read(base, "files.localhost", "/")
                assert status == 404 and b"<title" not in bare_files
                browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM_BIN"))
                try:
                    page = view(browser, base, 960)
                    try:
                        login(page, base, "wikiadmin", password)
                        api(page, "/pw-api/articles/new", "POST",
                            {"pageId":"handoff-media", "title":"Media fixture", "source":"Media fixture"}, expected=201)
                        api(page, "/pw-api/articles/handoff-media/files", "POST", upload="fixture media bytes")
                    finally:
                        page.context.close()
                finally:
                    browser.close()
                path = "/local--files/handoff-media/notes.txt"
                status, media = read(base, "files.localhost", "/wikit" + path)
                assert status == 200 and media == b"fixture media bytes", (status, media[:100])
                assert read(base, "files.localhost", "/sandbox" + path)[0] == 404
                print("PASS real host dispatch for sandbox, missing bare files page, scoped media bytes and wrong-site rejection")


if __name__ == "__main__":
    main()
