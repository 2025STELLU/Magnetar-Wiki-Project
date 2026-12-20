"""Check ticket notification URLs against the real React screen and a local fixture."""
import os
from pathlib import Path
import subprocess
import tempfile
from urllib.parse import urlsplit, parse_qs

from playwright.sync_api import expect, sync_playwright

ROOT = Path(__file__).resolve().parents[2]
BUILD = """
require('esbuild').buildSync({
  stdin: {contents: `
    import React from 'react';
    import {createRoot} from 'react-dom/client';
    import {BrowserRouter, Link} from 'react-router-dom';
    import ConfigContext from './reactive/config/ConfigContext.context';
    import Tickets from './reactive/pages/console/ConsoleTickets';
    const kinds = new URLSearchParams(location.search).has('single') ? ['ticket'] : ['ticket','application'];
    createRoot(document.getElementById('root')).render(
      <BrowserRouter basename="/-"><ConfigContext.Provider value={{consoleTicketKinds:kinds}}>
        <Link to="/console/tickets?type=ticket&id=41">Other ticket</Link>
        <Tickets/>
      </ConfigContext.Provider></BrowserRouter>
    );
  `, resolveDir:process.cwd(), loader:'tsx'},
  bundle:true, define:{'process.env.NODE_ENV':'"production"'}, outfile:process.argv[1]})
"""


def exercise(browser, bundle):
    page = browser.new_page()
    by_id = {"42": "Application fixture", "41": "Support fixture"}
    details = []
    lists = []

    def serve(route):
        url = urlsplit(route.request.url)
        if url.path == "/-/console/tickets":
            return route.fulfill(content_type="text/html",
                                 body='<div id="root"></div><script src="/app.js"></script>')
        if url.path == "/app.js":
            return route.fulfill(content_type="text/javascript", body=bundle)
        if url.path.endswith("/list"):
            lists.append(parse_qs(url.query)["type"][0])
            return route.fulfill(json={"items": [], "total": 0})
        if url.path.endswith("/detail"):
            ticket_id = parse_qs(url.query)["id"][0]
            details.append(ticket_id)
            return route.fulfill(json={"ticket": {"id": int(ticket_id), "subject": by_id[ticket_id],
                                         "author": "Fixture", "messages": [], "status": "pending"}})
        return route.fulfill(status=404, body="")

    page.route("**/*", serve)
    base = "http://fixture.test/-/console/tickets"
    page.goto(base + "?type=application&id=42")
    expect(page.get_by_text(by_id["42"], exact=True)).to_be_visible()
    assert lists[-1] == "application", lists
    page.get_by_role("link", name="Other ticket").click()
    expect(page.get_by_text(by_id["41"], exact=True)).to_be_visible()
    expect(page.get_by_text(by_id["42"], exact=True)).to_have_count(0)
    assert details == ["42", "41"], details
    page.goto(base + "?type=application&id=42&single")
    expect(page.get_by_role("link", name="Other ticket")).to_be_visible()
    expect(page.get_by_text(by_id["42"], exact=True)).to_have_count(0)
    assert details == ["42", "41"], details
    print("PASS: application deep link, same-screen ticket navigation, unavailable kind")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as temp:
        bundle = Path(temp) / "app.js"
        subprocess.run(["node", "-e", BUILD, str(bundle)], cwd=ROOT/"frontend", check=True)
        with sync_playwright() as p:
            browser = p.chromium.launch(executable_path=os.environ.get("CHROMIUM_PATH"))
            try:
                exercise(browser, bundle.read_bytes())
            finally:
                browser.close()
