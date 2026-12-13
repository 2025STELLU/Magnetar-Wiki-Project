"""Verify a primary wiki, a new subdomain, and a restored site in disposable PostgreSQL."""

import argparse
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

from community import sql
from ui import bootstrap, database, server

SUBSITES = "/pw-api/console/subsites"
SLUG = "observatory"
ARTICLE = "/pw-api/articles/" + SLUG
ACL = "/pw-api/console/pages/permissions?name=" + SLUG
QUERY = "MagnetarIsolation"
ROOT = "Aurora"
CHILD = "NorthernLights"


def local_page(browser, base):
    context = browser.new_context(locale="zh-CN", service_workers="block")
    hosts = {"localhost", "media.localhost", "polar.localhost", "media-polar.localhost", "unknown.localhost"}

    def local(route):
        url = urlsplit(route.request.url)
        if url.scheme == "http" and url.hostname in hosts and url.port == urlsplit(base).port:
            route.continue_()
        else:
            route.abort()

    context.route("**/*", local)
    page = context.new_page()
    page.set_default_timeout(10000)
    return page


def login(page, base, name, password):
    page.goto(base + "/-/login")
    page.locator("#id_username").fill(name)
    page.locator("#id_password").fill(password)
    with page.expect_navigation(wait_until="domcontentloaded"):
        page.locator("#id_password").press("Enter")
    assert urlsplit(page.url).path != "/-/login", (base, name)


def api(page, path, method="GET", data=None, expected=200, upload=None):
    status, body = page.evaluate("""async ([path,method,data,upload]) => {
        const opts = {method, cache:'no-store'};
        if (method !== 'GET') {
            const token = document.cookie.split('; ').find(c => c.startsWith('magnetar_csrftoken='));
            opts.headers = {'X-CSRFToken': token.split('=')[1], 'Content-Type': 'application/json'};
            opts.body = JSON.stringify(data);
            if (upload) {
                opts.headers['X-File-Name'] = 'notes.txt';
                opts.headers['Content-Type'] = 'text/plain';
                opts.body = upload;
            }
        }
        const response = await fetch(path, opts);
        return [response.status, await response.text()];
    }""", [path, method, data, upload])
    if status != expected:
        raise AssertionError((page.url, method, path, status, body[:180]))
    return json.loads(body)


def create(page, label):
    api(page, "/pw-api/articles/new", "POST", {
        "pageId": SLUG, "title": label, "source": QUERY + " " + label,
    }, expected=201)
    api(page, ARTICLE + "/files", "POST", upload=label)


def permissions(admin, member, child):
    # The same account can edit via membership here, but only manages the child.
    api(member, ACL, expected=403)
    api(child, SUBSITES, expected=403)
    api(member, ARTICLE, "PUT", {"pageId": SLUG, "source": QUERY + " " + ROOT + " revision"})
    rules = api(admin, ACL)
    role, = [r["id"] for r in rules["roles"] if r["slug"] == "member"]
    deny = {"role_id": role, "permission": "edit_articles", "allowed": False}
    api(admin, ACL, "PUT", {
        "page_id": rules["page_id"], "revision": rules["revision"], "rules": [deny],
    })
    assert api(admin, ACL)["rules"] == [deny]
    api(member, ARTICLE, "PUT", {"pageId": SLUG, "source": "Refused revision"}, expected=403)
    assert api(member, ARTICLE)["source"] == QUERY + " " + ROOT + " revision"
    local = api(child, ACL)
    assert local["page_id"] != rules["page_id"] and local["rules"] == []
    assert role not in {r["id"] for r in local["roles"]}
    api(child, ARTICLE, "PUT", {"pageId": SLUG, "source": QUERY + " " + CHILD + " revision"})
    print("PASS independent site roles, permission matrix and write decisions", flush=True)


def public(page, base, label, other, media):
    assert page.goto(base + "/" + SLUG).status == 200
    content = page.locator("#page-content")
    expect(content).to_contain_text(label + " revision")
    expect(content).not_to_contain_text(other)
    page.goto(base + "/search:site")
    page.locator(".w-search-input").fill(QUERY)
    expect(page.locator(".w-search-result-title")).to_have_text([label])
    expect(page.locator(".w-search-result-excerpt")).to_contain_text(label)
    expect(page.locator(".w-search-results")).not_to_contain_text(other)
    listing = api(page, ARTICLE + "/files")
    row, = listing["files"]
    assert row["name"] == "notes.txt" and row["size"] == len(label)
    assert listing["softUsed"] == listing["hardUsed"] == len(label)
    path = "/local--files/" + SLUG + "/notes.txt"
    status, url, body = page.evaluate("""async path => {
        const r = await fetch(path);
        return [r.status, r.url, await r.text()];
    }""", path)
    assert (status, url, body) == (200, media + path, label), (status, url, body[:80])
    print("PASS public article, search, file list, bytes and media host:", label, flush=True)


def unknown(page, base):
    result = page.goto(base + "/" + SLUG)
    assert result.status == 404 and page.url == base + "/" + SLUG
    body = page.locator("body").inner_text()
    assert "unknown.localhost" in body and ROOT not in body and CHILD not in body


def exercise(browser, base, password):
    def host(subdomain):
        return base.replace("localhost", subdomain + ".localhost")

    admin, member, guest = [local_page(browser, base) for _ in range(3)]
    # One browser, two tabs, one account. The second host still needs a login.
    child = member.context.new_page()
    child.set_default_timeout(10000)
    try:
        login(admin, base, "wikiadmin", password)
        created = api(admin, SUBSITES, "POST", {"slug": "polar", "title": "北极站", "owner": "wikireader"},
                      expected=201)
        assert created["domain"] == "polar.localhost" and created["media_domain"] == "media-polar.localhost"
        login(member, base, "wikireader", password)
        login(child, host("polar"), "wikireader", password)
        create(admin, ROOT)
        create(child, CHILD)
        permissions(admin, member, child)
        public(guest, base, ROOT, CHILD, host("media"))
        public(guest, host("polar"), CHILD, ROOT, host("media-polar"))
        unknown(guest, host("unknown"))
        print("PASS unmapped hostname stays unresolved", flush=True)
    finally:
        for page in (admin, member, guest):
            page.context.close()


def verify_export(browser, binary, root, env):
    archive = root / "primary.pwbak"
    restored = root / "restored"
    restored.mkdir()
    target = dict(env, DATABASE_URL=env["DATABASE_URL"].replace("/ui_smoke?", "/isolated?"))

    def run(*args, config=env):
        result = subprocess.run(args, env=config, text=True, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
        if result.returncode:
            raise AssertionError(result.stderr[-1200:])

    run(binary, "backup", "create", "-site", "wikit", "-data-dir", root / "wiki", "-output", archive)
    run(binary, "backup", "verify", archive)
    run("createdb", "isolated")
    run(binary, "backup", "restore", archive, "-data-dir", restored / "wiki", config=target)
    summary = subprocess.check_output(["psql", "-XAtq", "-d", "isolated", "-v", "ON_ERROR_STOP=1", "-c", """
        SELECT (SELECT string_agg(slug, ',') FROM web_site), (SELECT count(*) FROM web_file),
               (SELECT count(*) FROM magnetar_article_acl WHERE permission='edit_articles' AND NOT allowed),
               (SELECT count(*) FROM web_user WHERE is_superuser OR password != '!' OR api_key IS NOT NULL);
    """], env=target, text=True).strip()
    assert summary == "wikit|1|1|0", summary
    files = restored / "wiki" / "files" / "media"
    payloads = [f.read_bytes() for f in files.rglob("*") if f.is_file()]
    assert payloads == [ROOT.encode()], payloads
    with server(binary, restored, target) as base:
        guest = local_page(browser, base)
        try:
            public(guest, base, ROOT, CHILD, base.replace("localhost", "media.localhost"))
            assert guest.goto(base.replace("localhost", "polar.localhost") + "/" + SLUG).status == 404
        finally:
            guest.context.close()
    print("PASS single-site backup, restore, credentials scrubbed, ACL retained and sibling absent", flush=True)


def run(binary):
    with tempfile.TemporaryDirectory(prefix="magnetar-isolation-") as tmp, sync_playwright() as pw:
        root = Path(tmp)
        password = secrets.token_urlsafe(24)
        browser = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        with database(root) as env:
            bootstrap(binary, root, env, password)
            env["MAGNETAR_SUBSITE_BASE"] = "localhost"
            sql(env, """
                INSERT INTO web_user_roles (user_id, role_id)
                SELECT u.id, r.id FROM web_user u CROSS JOIN web_role r
                JOIN web_site s ON s.id = r.site_id
                WHERE u.username = 'wikireader' AND s.slug = 'wikit' AND r.slug = 'member'
                ON CONFLICT DO NOTHING;
            """)
            with server(binary, root, env) as base:
                exercise(browser, base, password)
            verify_export(browser, binary, root, env)
        browser.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=lambda path: Path(path).resolve())
    run(parser.parse_args().binary)
