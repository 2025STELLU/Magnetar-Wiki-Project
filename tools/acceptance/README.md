# Browser acceptance

## Docker persistence (no browser required)

From the repository root, use Python 3.10+ and Compose v2.26+ on Linux. To check
the merged Compose configuration without starting an engine, run:

```sh
python3 tools/acceptance/container_persistence.py --check-config
```

For a full test use a local Docker Engine on a Unix socket, with
`DOCKER_CONTEXT` unset. Prepare the two local images first:

```sh
docker build -t magnetar:smoke .
docker pull postgres:18
python3 tools/acceptance/container_persistence.py
```

The runner overlays `docker/compose.yaml` under a random project name, binds
only dynamic loopback ports, generates disposable credentials and disables
automatic updates. It replaces just the app container, checks the original
admin cookie and attachment, compares secret and config hashes, then restores
a verified backup into a **different database and volume**. The restored site
must reject the original session and allow a fresh login. On exit it removes
only its own test project and volumes; it does not accept a live DSN or site.
Configuration validation alone is not a container test.

## Browser suites

Run these checks as an unprivileged user on Linux. Use a Magnetar executable built
with embedded web assets and the linked renderer. Put PostgreSQL 17 or 18
(`initdb`, `pg_ctl`, `createdb`, `psql`) on PATH. Install Playwright for Python in a
test environment and install its Chromium browser, or set `CHROMIUM` to an
existing compatible executable. This suite was exercised with Python 3.12
and Playwright 1.62.

```sh
python tools/acceptance/ui.py ./dist/magnetar --screenshots /tmp/magnetar-fresh
python tools/acceptance/ui.py ./dist/magnetar --previous ./old/magnetar
```

Use absolute paths if the executables are outside the checkout. With
`--previous`, the first start, site creation, administrator, reader, and
initial page revision use the previous build. The candidate then opens that
same test site, verifies the source, makes an edit and restarts. Test the
fresh and upgrade paths separately: an existing wiki must retain its own
homepage rather than being overwritten by the new starter page.

Additional end-to-end suites:

```sh
node tools/acceptance/editor-markup.cjs
python tools/acceptance/editor_library.py ./dist/magnetar --previous ./old/magnetar
python tools/acceptance/dock_motion.py ./dist/magnetar
python tools/acceptance/community.py ./dist/magnetar --screenshots /tmp/magnetar-community
python tools/acceptance/rating_dock.py ./dist/magnetar --screenshots /tmp/magnetar-ratings
python tools/acceptance/subsite_ui.py ./dist/magnetar --screenshots /tmp/magnetar-subsites
python tools/acceptance/subsite_isolation.py ./dist/magnetar
python tools/acceptance/page_access_preview.py ./dist/magnetar --screenshots /tmp/magnetar-access
python tools/acceptance/console_permission_navigation.py ./dist/magnetar --screenshots /tmp/magnetar-console-navigation
python tools/acceptance/xp_history.py ./dist/magnetar --screenshots /tmp/magnetar-xp
```

`editor_library.py` can seed a bookmark on the previous build and check the folder
migration. `dock_motion.py` measures the article dock's geometry, keyboard focus
and rapid direction changes. It confirms that watching survives reloads and
stays unchanged on slow, failed, or malformed responses. It also compares
default and reduced motion in desktop and touch-sized Chromium contexts.
`community.py` checks the workbench, revision thanks, wall, comments,
blog and anonymous access. Omit `--previous` for a fresh database; optionally
pass it to the community suite to cover upgrading an existing wiki.

`rating_dock.py` checks guest and member actions, binary and half-star votes,
withdrawing a vote, administrator reset and the wiki-text rating module. Its
local response harness checks that pending, aborted and failed requests leave
confirmed numbers consistent, and verifies the resulting PostgreSQL rows.

`page_access_preview.py` compares the page console's read-only access check
with actual edits. It covers a role denial, a saved personal exception, a
subsequent lock, a protected homepage, stale selections, redirects and
same-name pages on sibling sites. The preview never searches accounts.
It uses the viewer, guests or a subject on a saved rule.
Inspecting another member also requires user management, current site
membership and sufficient rank. “Manage rules” means permission to change
at least one ACL action on this page, not site administration. Run
`TestConsolePagePreview` with the disposable write fixture for additional
checks: the handler itself only receives a read-only PostgreSQL connection.

`console_permission_navigation.py` exercises the console through a real
page list on touch and desktop viewports. Selection focuses the details,
the return control focuses the chosen row, and cancelling navigation via
the sidebar, search or browser Back keeps the draft with no write. A
confirmed exit discards only the draft; a pending save is not interrupted.

`xp_history.py` checks the signed-in Settings → My XP tab with two sessions
and a subsite. It compares actual check-in and page creation awards, verifies
the account-wide balance, and checks guest redirects, private cache headers,
locked-down selectors and the public profile. Ledger rows are newest first;
their displayed date is the recorded calendar day, not the viewing site's
time zone. The `TestRecentXP` database fixture covers an imported balance with
no rows, stable ties and the 20-row limit in a read-only session.

The two subsite suites use a fresh instance and Chromium's loopback
`*.localhost` hosts. They require no public domain or DNS configuration.
`subsite_ui.py` checks creation, assignment and revocation of roles, the
delegated site console, an applications-only reviewer and responsive light
and dark layouts with reduced motion. The screenshots directory is optional.
`subsite_isolation.py` gives a contributor different rights on two hosts and
checks identical article and file names, public search, scoped file usage,
unknown hosts and a single-site restore into a new database and data directory.

The test uses disposable local data, generated credentials and an isolated
loopback PostgreSQL cluster, not an existing installation. It blocks external
browser requests. It covers login, preview, persistence, search, keyboard
navigation, small and large layouts, reduced motion, preset activation,
copying CSS into the editor, creating a forum section, category and thread,
keyboard focus return on rating panel close, rapid mobile drawer reversals, console hover and motion, existing blank and
custom license footers, and refusal of admin data to an ordinary reader.
Optional screenshots contain only generated fixtures. `--core-only` checks
the older common workflow and is not a substitute for either release run.

This does not test native Windows process handling, embedded PostgreSQL
installation, touch hardware or every user-authored theme.
