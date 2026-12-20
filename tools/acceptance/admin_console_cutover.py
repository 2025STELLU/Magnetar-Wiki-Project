"""Check reversible legacy-admin routing using a real server and disposable DB.

Pass a built Magnetar binary. MAGNETAR_FTML_SIDECAR may select a sidecar for
nocgo builds; these request paths do not render article wikitext.
"""

import argparse
import http.client
import os
from pathlib import Path
import tempfile
from urllib.parse import parse_qs, urlsplit

from ui import database, server


def response(base, verb, path, body=None):
    conn = http.client.HTTPConnection(urlsplit(base).netloc, timeout=5)
    try:
        conn.request(verb, path, body)
        result = conn.getresponse()
        return result.status, result.headers, result.read()
    finally:
        conn.close()


def smoke(binary):
    with tempfile.TemporaryDirectory(prefix="magnetar-admin-cutover-") as temp:
        root = Path(temp)
        with database(root) as env:
            # database() deliberately clears remote connection/credential overrides.
            if sidecar := os.environ.get("MAGNETAR_FTML_SIDECAR"):
                env["MAGNETAR_FTML_SIDECAR"] = sidecar
            import subprocess
            subprocess.run([
                binary, "createsite", "-slug", "wikit", "-domain", "localhost",
                "-media-domain", "media.localhost", "-title", "Cutover test",
                "-headline", "Cutover test", "-data-dir", root / "wiki",
                "-database", env["DATABASE_URL"],
            ], check=True, env=env, stdout=subprocess.DEVNULL)
            with server(binary, root, env) as base:
                r = response(base, "GET", "/-/admin")
                assert r[0] == 301 and r[1]["Location"] == "/-/admin/", r[:2]
                r = response(base, "GET", "/-/admin/reports/47")
                assert r[0] == 302 and parse_qs(urlsplit(r[1]["Location"]).query) == {"to": ["/-/admin/reports/47"]}

            config = root / "wiki" / "magnetar.toml"
            baseline = config.read_text() if config.exists() else ""
            if "[server]" not in baseline:
                baseline += "\n[server]\n"
            config.write_text(baseline.replace("[server]", "[server]\nadmin_console_redirect = true", 1))
            with server(binary, root, env) as base:
                r = response(base, "GET", "/-/admin/reports/47?utm_source=discarded")
                assert r[0] == 302 and r[1]["Location"] == "/-/console/reports?id=47", r[:2]
                assert r[1]["Cache-Control"] == "private, no-store"
                r = response(base, "GET", r[1]["Location"])
                assert r[0] == 302 and urlsplit(r[1]["Location"]).path == "/-/login", r[:2]
                assert parse_qs(urlsplit(r[1]["Location"]).query) == {"to": ["/-/console/reports?id=47"]}
                r = response(base, "HEAD", "/-/admin/legacy-unknown/")
                assert r[0] == 302 and r[1]["Location"] == "/-/console" and not r[2], r[:2]
                r = response(base, "POST", "/-/admin/pages/", body="action=delete")
                assert r[0] == 405 and r[1].get("Location") is None and r[1]["Allow"] == "GET, HEAD", r[:2]
                r = response(base, "GET", "/-/admin/logout/")
                assert r[0] == 302 and r[1]["Location"] == "/-/logout", r[:2]
                r = response(base, "GET", "/-/login")
                assert r[0] == 200, r[:2]

            config.write_text(baseline)
            with server(binary, root, env) as base:
                r = response(base, "GET", "/-/admin")
                assert r[0] == 301 and r[1]["Location"] == "/-/admin/", r[:2]


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    args = parser.parse_args()
    smoke(args.binary.resolve())
    print("PASS default old routes, opt-in no-store redirects, login target, HEAD, old POST 405, canonical login, and rollback")
