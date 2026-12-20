"""Exercise the actual member editor in Chromium; all HTTP responses are local fixtures."""
import os
import subprocess
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

FRONTEND = Path(__file__).resolve().parents[2] / "frontend"
ENTRY = """
import * as React from 'react'
import { createRoot } from 'react-dom/client'
import Member from './reactive/pages/console/ConsoleMember'
function App() {
 const [busy, setBusy] = React.useState(false)
 return <Member user={{id: 17, username: 'before', display_name: '', level: 1}}
   busy={busy} setBusy={setBusy} onProfile={() => {}}
   onIdentityChanged={c => document.querySelector('output').textContent = c.action} />
}
createRoot(document.getElementById('root')).render(<App/>)
"""


def smoke(browser, bundle, delegated):
    page = browser.new_page(viewport={"width": 390 if delegated else 1100, "height": 820})
    identity = dict(username="before", wikidot_username="linked", email="before@example.invalid",
                    editable=True, superuser=False, may_toggle=True, last_login=None, last_address="")
    posts, errors = [], []
    page.on("pageerror", lambda error: errors.append(str(error)))

    def serve(route):
        path = urlsplit(route.request.url).path
        if path == "/":
            return route.fulfill(content_type="text/html", body='<div id="root"></div><output></output>')
        if path.endswith("/users/detail"):
            data = dict(roles=[], sanctions=[], account=None)
            if not delegated:
                data["identity"] = identity
            return route.fulfill(json=data)
        assert path.endswith("/users/update") and not delegated
        body = route.request.post_data_json
        posts.append(body)
        if body["action"] == "superuser":
            identity["superuser"] = body["enabled"]
            identity["editable"] = not body["enabled"]
        else:
            identity[body["action"]] = body["value"]
        return route.fulfill(json={"ok": True})

    page.route("**/*", serve)
    page.goto("http://fixture.test/")
    with page.expect_response(lambda rsp: "/users/detail" in rsp.url):
        page.add_script_tag(content=bundle)
    expect(page.locator("fieldset")).to_be_attached()
    if delegated:
        expect(page.locator('form, input, summary')).to_have_count(0)
        assert not posts
    else:
        page.locator("summary").click()
        forms = page.locator("form")
        expect(forms).to_have_count(3)
        inputs = forms.locator('input[name="value"]')
        expect(inputs.nth(2)).to_have_value("before@example.invalid")
        inputs.first.fill("after")
        page.once("dialog", lambda dialog: dialog.dismiss())
        forms.first.locator("button").click()
        assert not posts
        page.on("dialog", lambda dialog: dialog.accept())
        forms.first.locator("button").click()
        expect(page.locator("output")).to_have_text("username")
        expect(inputs.first).to_have_value("after")
        inputs.nth(2).fill("")
        forms.nth(2).locator("button").click()
        expect(page.locator("output")).to_have_text("email")
        expect(inputs.nth(2)).to_have_value("")
        toggle = page.locator('details[open] > button[type=button]')
        toggle.click()
        expect(inputs.first).to_have_attribute('readonly', '')
        toggle.click()
        expect(inputs.first).to_be_editable()
        assert posts == [
            {"user_id": 17, "action": "username", "value": "after"},
            {"user_id": 17, "action": "email", "value": ""},
            {"user_id": 17, "action": "superuser", "enabled": True},
            {"user_id": 17, "action": "superuser", "enabled": False},
        ], posts
    assert not errors, errors
    page.close()


if __name__ == "__main__":
    bundle = subprocess.check_output(["node_modules/.bin/esbuild", "--bundle", "--loader=tsx", "--minify"],
                                     cwd=FRONTEND, input=ENTRY, text=True)
    with sync_playwright() as pw:
        b = pw.chromium.launch(executable_path=os.environ.get("CHROMIUM"))
        try:
            smoke(b, bundle, False)
            smoke(b, bundle, True)
        finally:
            b.close()
    print("PASS Chromium: account forms, canceled confirmation, explicit update bodies, refresh, grant/revoke, delegated fields absent (fixture HTTP)")
