"""Stage authorized fixture sources in PostgreSQL; optionally test actual ftml in Chromium."""

import argparse
import base64
from contextlib import contextmanager
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import time
from urllib.parse import urlsplit
from urllib.request import ProxyHandler, Request, build_opener

from playwright.sync_api import expect, sync_playwright
from ui import database, port

ROOT = Path(__file__).resolve().parents[2]
FIXTURE = Path(__file__).resolve().parent / "fixtures/layout"
HOST = "fmv-stage.localhost"
OTHER_HOST = "layout-control.localhost"
ARCHIVES = {'major': 'N3q8ryccAANwB/KP+QAAAAAAAAAhAAAAAAAAAIBg8AIAJ5sIggMEEJv2glYZNY1EWE2yW6+dg/enCkq0c+L8GTCaXGktV3rcwPja7TuugyNMZRN3wIqlb3/PSBJwvhNTn8gJQ2FOrtPxByrEyLRejN/ydq9n//vzcG6ffTJ9+yeBZTrnsLVFLlh5CXQDeISKjhw9ZL/E2iIsBWQ+bl6AGvoFGc8LM59zXy3oYoTtKHF5qaiMmVz2vFu9EaUDlDcR//zvklAAAIEzB64P1TB5Vlck0/6zfi+Jkr6+PNqYZWb5guo8T1cakiNX1UvBrw2TFEV8Cpzt04D9u6FKOr5mxDwFrNHzBxTCxGdmkGYPGPHSoegf/21YAAAXBoClAQlUAAcLAQABIwMBAQVdAACAAAxYCgHOvNWxAAA=', 'nav': 'N3q8ryccAAPal8BKnwAAAAAAAAAgAAAAAAAAAC6oJpgAJ5sIggMMTr34h9krAPF299rZx1tmOhvthdISwTy8j14z6zGKrrELzVB2l+u8ANPrvBORtEG3rqYNioiTv3AhlfRL/PjtgOj//zyWAAAAAIEzB64P0qehfUDAkNNDxOH56LIAWSk2gkumQWawnappVIiB/3jxRR5bu+DtvkqYWxeE01vhlnK/n5nWMuE+DxZRS/jG+aE9zCf///pNQAAXBk4BCVEABwsBAAEjAwEBBV0AAIAADFYKAR/FnfcAAA=='}  # Synthetic archives of fixture text only


def source_files(temp, marker=""):
    if not marker:
        return FIXTURE/"major.txt", FIXTURE/"nav.txt"
    files = []
    for name in ("major", "nav"):
        original = (FIXTURE/(name+".txt")).read_bytes()
        file = temp/(name+"-next.txt")
        file.write_bytes(original.replace(b"Layout fixture ", marker.encode()+b" "))
        files.append(file)
    return files


def exported(temp):
    root = temp/"fmv-source"
    (root/"meta/pages").mkdir(parents=True)
    (root/"pages").mkdir()
    (root/"meta/site.json").write_text(json.dumps({"slug":"fmv-source","home_page":"major"}))
    for name, ref in [("major", "major"), ("nav", "nav:side")]:
        revisions = [
            {"revision": 1, "author": 212, "stamp": 1660000001, "flags": "S", "commentary": "CSS revision"},
            {"revision": 0, "author": 212, "stamp": 1660000000, "flags": "N", "commentary": "Original layout"},
        ]
        meta = {"name": ref, "title": ref, "revisions": revisions}
        (root/"meta/pages"/(name+".json")).write_text(json.dumps(meta))
        (root/"pages"/(name+".7z")).write_bytes(base64.b64decode(ARCHIVES[name]))
    return root


def checks(binary, temp, env):
    def cli(*args, ok=True):
        cmd = [binary, *map(str, args)]
        r = subprocess.run(cmd, env=env, capture_output=True, text=True)
        assert (r.returncode == 0) == ok, r.stdout + r.stderr
        return r.stdout + r.stderr

    def sql(command):
        r = subprocess.run(["psql", "-XAtq", "-v", "ON_ERROR_STOP=1", "-d", "ui_smoke", "-c", command],
                           env=env, capture_output=True, text=True, check=True)
        return r.stdout.strip()

    dsn = env["DATABASE_URL"]
    for slug, domain in [("fmv-stage", HOST), ("layout-control", OTHER_HOST),
                         ("archive-stage", "archive-stage.localhost")]:
        cli("createsite", "-slug", slug, "-domain", domain, "-title", slug, "-headline", slug,
            "-database", dsn, "-data-dir", temp/"wiki")
    # A same-ID reference on another site is a real isolation witness.
    cli("seed", "-site", "layout-control", "-database", dsn, "-data-dir", temp/"wiki")
    control = sql("SELECT count(*) FROM web_article a JOIN web_site s ON s.id=a.site_id WHERE s.slug='layout-control'")
    assert int(control) > 0

    def history(slug):
        raw = sql("SELECT coalesce(json_agg(json_build_array(a.name,e.rev_number,e.comment,v.source) "
                  "ORDER BY a.name,e.rev_number)::text,'[]') FROM web_article a "
                  "JOIN web_site s ON s.id=a.site_id JOIN web_articlelogentry e ON e.article_id=a.id "
                  "JOIN web_articleversion v ON v.id=(e.meta->>'version_id')::bigint "
                  f"WHERE s.slug='{slug}'")
        return json.loads(raw)

    major, nav = source_files(temp)
    src = ["-major", major, "-nav", nav]
    dest = ["-site", "fmv-stage", "-domain", HOST, "-database", dsn]
    assert "no database connected" in cli("import-layout", *src)
    assert "no rows written" in cli("import-layout", *src, *dest)
    assert "only an explicit disposable" in cli("import-layout", *src, "-site", "fmv-stage", "-domain",
                                                 HOST, "-database", "postgres://other.example:5432/wiki?sslmode=disable", ok=False)
    assert history("fmv-stage") == []
    cli("import-layout", *src, *dest, "-apply")
    original = history("fmv-stage")
    assert len(original) == 2
    assert [r[3].encode() for r in original] == [major.read_bytes(), nav.read_bytes()], original
    assert cli("import-layout", *src, *dest, "-apply").count("unchanged") == 2
    next_major, next_nav = source_files(temp, "Updated fixture")
    next_src = ["-major", next_major, "-nav", next_nav]
    sha = lambda file: hashlib.sha256(file.read_bytes()).hexdigest()
    assert "conflict-current-sha" in cli("import-layout", *next_src, *dest, "-apply",
                                        "-expect-major", sha(major), "-expect-nav", "f"*64, ok=False)
    assert history("fmv-stage") == original
    cli("import-layout", *next_src, *dest, "-apply", "-expect-major", sha(major), "-expect-nav", sha(nav))
    latest = history("fmv-stage")
    assert [r for r in latest if r[1] == 0] == original
    assert [r[3].encode() for r in latest if r[1] == 1] == [next_major.read_bytes(), next_nav.read_bytes()]
    assert sql("SELECT count(*) FROM web_article a JOIN web_site s ON s.id=a.site_id WHERE s.slug='layout-control'") == control

    archive_root = exported(temp)
    archive_dest = ["-site", "archive-stage", "-domain", "archive-stage.localhost", "-database", dsn]
    cli("import-layout", "-archive", archive_root, *archive_dest, "-apply")
    archived = history("archive-stage")
    assert len(archived) == 4
    assert [r[3].encode() for r in archived if r[1] == 1] == [major.read_bytes(), nav.read_bytes()]
    assert [r[2] for r in archived if r[1] == 0] == ["Original layout"] * 2
    assert "conflict-existing-history" in cli("import-layout", "-archive", archive_root, *archive_dest, "-apply", ok=False)
    assert history("archive-stage") == archived
    assert sql("SELECT count(*) FROM web_user") == "0"

    # The CLI doesn't change home-page routing. Give this fixture an explicit
    # landing page the same way a staging site administrator would.
    sql("UPDATE web_site SET home_page='major' WHERE slug='fmv-stage'")
    print("PASS CLI dry run, atomic conflict, raw byte equality, idempotency, source revision histories, site and account isolation",
          flush=True)


@contextmanager
def app(binary, sidecar, temp, env):
    listen = port()
    log = temp/"renderer.log"
    cmd = [binary, "serve", "-dev", "-listen", str(listen), "-database", env["DATABASE_URL"],
           "-data-dir", temp/"wiki", "-static-dir", ROOT/"static", "-sidecar", sidecar,
           "-update-check=false", "-update-auto=false"]
    with log.open("w+") as output:
        process = subprocess.Popen(cmd, env=env, stdout=output, stderr=subprocess.STDOUT)
        try:
            base = f"http://{HOST}:{listen}"
            probe = build_opener(ProxyHandler({}))
            last_probe = None
            for _ in range(60):
                if process.poll() is not None:
                    break
                try:
                    with probe.open(Request(f"http://127.0.0.1:{listen}/major", headers={"Host": f"{HOST}:{listen}"}), timeout=3) as r:
                        if r.status == 200:
                            break
                except OSError as exc:
                    last_probe = str(exc)
                    time.sleep(0.15)
            else:
                output.seek(0)
                raise RuntimeError("staged /major did not start: " + str(last_probe) + "\n" + output.read()[-6500:])
            if process.poll() is not None:
                output.seek(0)
                raise RuntimeError(output.read()[-4000:])
            yield base
        finally:
            if process.poll() is None:
                process.terminate()
                process.wait(timeout=15)


def browser_check(base, chromium):
    with sync_playwright() as p, p.chromium.launch(executable_path=chromium) as b:
        page = b.new_page(viewport={"width": 1440, "height": 960}, service_workers="block")

        def route(r):
            u = urlsplit(r.request.url)
            if u.hostname in (HOST, OTHER_HOST, "unknown-layout.localhost") and u.port == urlsplit(base).port:
                r.continue_()
            else:
                r.abort()

        page.route("**/*", route)
        response = page.goto(base+"/major")
        assert response.status == 200
        card = page.locator(".layout-fixture-card")
        sidebar = page.locator("#side-bar .side-block").filter(has_text="Updated fixture navigation")
        expect(card).to_have_text("Updated fixture major content")
        expect(card).to_have_css("border-left-color", "rgb(19, 113, 181)")
        expect(sidebar).to_have_css("border-top-width", "4px")
        expect(sidebar).to_have_css("border-top-color", "rgb(19, 113, 181)")
        expect(sidebar).to_be_visible()
        assert page.goto(base+"/").status == 200
        expect(card).to_be_visible()
        assert page.goto(base.replace(HOST, OTHER_HOST)+"/major").status == 404
        assert page.goto(base.replace(HOST, "unknown-layout.localhost")+"/major").status == 404
        print("PASS actual ftml + Chromium: /major and / land, CSS applies to same-site sidebar, other/unknown host returns 404",
              flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True)
    parser.add_argument("--sidecar")
    parser.add_argument("--chromium")
    args = parser.parse_args()
    binary = Path(args.binary).resolve()
    with tempfile.TemporaryDirectory() as d:
        d = Path(d)
        with database(d) as env:
            checks(binary, d, env)
            if args.sidecar:
                with app(binary, Path(args.sidecar).resolve(), d, env) as base:
                    browser_check(base, args.chromium)


if __name__ == "__main__":
    main()
