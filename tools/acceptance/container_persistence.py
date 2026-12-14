"""Disposable Compose persistence smoke. Never accepts a site URL, DSN or project name."""

import argparse
from http.client import HTTPConnection, HTTPException
from http.cookies import SimpleCookie
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import subprocess
import time
from urllib.parse import urlencode


HERE = Path(__file__).resolve().parent
ARTICLE = "/pw-api/articles/persistence"
PRIVATE = "/pw-api/console/pages/permissions?name=persistence"
SESSION = "magnetar_sessionid"
CSRF = "magnetar_csrftoken"


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def request(port, path, *, cookies=None, data=None, headers=None, status=200, media=False):
    # Fixed loopback socket, even for the media host. Never follow redirects or use proxies.
    conn = HTTPConnection("127.0.0.1", port, timeout=5)
    fields = {"Host": "media.localhost" if media else "localhost", **(headers or {})}
    if cookies:
        fields["Cookie"] = "; ".join(f"{k}={v}" for k, v in cookies.items())
    if data is not None:
        fields.update({"Origin": "http://localhost", "X-CSRFToken": cookies[CSRF]})
    try:
        conn.request("GET" if data is None else "POST", path, data, fields)
        response = conn.getresponse()
        body = response.read()
        require(response.status == status, f"{path}: expected {status}, got {response.status}")
        if cookies is not None:
            for header in response.headers.get_all("Set-Cookie", []):
                for key, value in SimpleCookie(header).items():
                    cookies[key] = value.value
        return body
    finally:
        conn.close()


def ready(port):
    for _ in range(120):
        try:
            request(port, "/-/login")
            return
        except (OSError, HTTPException):
            time.sleep(0.25)
    raise RuntimeError("login did not become ready")


def login(port, password):
    cookies = {}
    request(port, "/-/login", cookies=cookies)
    form = urlencode({"username": "wikiadmin", "password": password, "csrfmiddlewaretoken": cookies[CSRF]})
    request(port, "/-/login", cookies=cookies, data=form, status=302,
            headers={"Content-Type": "application/x-www-form-urlencoded"})
    require(cookies.get(SESSION), "missing session cookie")
    return cookies


def publish(port, cookies, marker):
    doc = {"pageId": "persistence", "title": "Smoke", "source": marker}
    request(port, "/pw-api/articles/new", cookies=cookies, data=json.dumps(doc), status=201,
            headers={"Content-Type": "application/json"})
    request(port, ARTICLE + "/files", cookies=cookies, data=marker.encode(),
            headers={"X-File-Name": "proof.txt", "Content-Type": "text/plain"})


def verify(port, cookies, marker):
    request(port, PRIVATE, status=401)
    acl = json.loads(request(port, PRIVATE, cookies=cookies.copy()))
    require(acl.get("page_id"), "not an authenticated page manager")
    require(marker.encode() in request(port, "/persistence"), "page did not render")
    listing = json.loads(request(port, ARTICLE + "/files"))["files"]
    require([f["name"] for f in listing] == ["proof.txt"], "attachment metadata missing")
    payload = request(port, "/local--files/persistence/proof.txt", media=True)
    require(payload == marker.encode(), "attachment bytes differ")


def validate(config, project):
    # Fail closed before 'up' or 'down' if the base manifest stops being test-safe.
    require(config["name"] == project, "project override lost")
    require(set(config["volumes"]) == {"data", "restored", "pgdata", "secrets"}, "unexpected volumes")
    for name, volume in config["volumes"].items():
        require(volume == {"name": f"{project}_{name}"}, "expected private named volumes")
    network = config["networks"].get("default", {})
    require(set(config["networks"]) == {"default"} and network.get("name") == project + "_default"
            and not network.get("external"), "unexpected network")
    services = config["services"]
    require(set(services) == {"password", "postgres", "magnetar", "restored", "fingerprint"}, "services changed")
    for name, service in services.items():
        app = name in {"magnetar", "restored"}
        require(service["image"] == ("magnetar:smoke" if app else "postgres:18"), "unexpected image")
        require(service.get("pull_policy") == "never", "automatic image pull")
        require(not any(service.get(key) for key in ("container_name", "build", "privileged")), "unsafe service")
        require(service.get("network_mode") in (None, "none"), "unexpected network mode")
        mounts = service.get("volumes", [])
        require(all(m["type"] == "volume" and m["source"] in config["volumes"] for m in mounts), "host mount")
        ports = service.get("ports", [])
        require(len(ports) == int(app) and all(
            p.get("host_ip") == "127.0.0.1" and not p.get("published") and p["target"] == 8080 for p in ports
        ), "expected dynamic loopback ports only")
        if app:
            db = "magnetar" if name == "magnetar" else "restored"
            env = service["environment"]
            require(not service.get("command") and not service.get("entrypoint"), "expected the image defaults")
            require(env.get("MAGNETAR_UPDATE_CHECK") == env.get("MAGNETAR_UPDATE_AUTO") == "false", "updates enabled")
            require(env["DATABASE_URL"] == f"postgres://magnetar@postgres:5432/{db}?sslmode=disable", "unexpected DSN")
            require(env["MAGNETAR_DATABASE_PASSWORD_FILE"] == "/run/magnetar/db-password", "wrong secret path")
            require({(m["source"], m["target"], m.get("read_only", False)) for m in mounts} ==
                    {("data" if name == "magnetar" else "restored", "/data", False),
                     ("secrets", "/run/magnetar", True)}, "unexpected app mounts")


def run(check_only):
    project = "magnetarqa" + secrets.token_hex(10)
    env = {k: v for k, v in os.environ.items() if not k.startswith(("COMPOSE_", "MAGNETAR_", "DATABASE_URL", "PG"))}
    env.update(MAGNETAR_IMAGE="magnetar:smoke", MAGNETAR_PORT="127.0.0.1:")
    compose = ["docker", "compose"] if shutil.which("docker") else ["docker-compose"]
    compose.extend(["--env-file", os.devnull, "-p", project,
                    "-f", str(HERE.parents[1] / "docker/compose.yaml"), "-f", str(HERE / "persistence.compose.yaml")])

    def call(*args, stdin=""):
        return subprocess.run([*compose, *args], env=env, input=stdin, stdout=subprocess.PIPE,
                              text=True, timeout=150, check=True).stdout.strip()

    validate(json.loads(call("config", "--format", "json")), project)
    print("PASS Compose config: private volumes, loopback only, two test databases, no auto-pulls", flush=True)
    if check_only:
        return
    require(shutil.which("docker"), "full run needs a local Docker engine and CLI")
    require(not env.get("DOCKER_CONTEXT"), "unset DOCKER_CONTEXT and use a local Unix socket")
    host = env.get("DOCKER_HOST") or subprocess.check_output(
        ["docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}"],
        text=True, env=env, timeout=10).strip()
    require(host.startswith("unix:///"), "use a local Unix socket only")
    subprocess.run(["docker", "image", "inspect", "magnetar:smoke", "postgres:18"],
                   env=env, stdout=subprocess.DEVNULL, timeout=15, check=True)

    def once(*args, stdin=""):
        return call("run", "--no-deps", "--rm", "-T", *args, stdin=stdin)

    def start(service, *flags):
        call("up", "-d", "--no-deps", *flags, service)
        address = call("port", service, "8080")
        require(re.fullmatch(r"127\.0\.0\.1:\d+", address), "expected one loopback endpoint")
        port = int(address.split(":")[1])
        ready(port)
        return port

    password = secrets.token_urlsafe(24)
    marker = "MagnetarProbe" + secrets.token_hex(12)
    print("Disposable project:", project, flush=True)
    try:
        call("up", "-d", "postgres")
        call("exec", "-T", "postgres", "sh", "-ec",
             "for i in $(seq 1 90); do pg_isready -h 127.0.0.1 -U magnetar -d magnetar && exit 0; sleep 1; done; exit 1")
        once("magnetar", "createsite", "-slug", "wikit", "-domain", "localhost", "-media-domain", "media.localhost",
             "-title", "Smoke", "-headline", "Test only")
        once("magnetar", "seed", "-site", "wikit")
        once("magnetar", "admin", "create", "-name", "wikiadmin", "-password-stdin", "-yes", stdin=password + "\n")
        port = start("magnetar")
        app, db = call("ps", "-q", "magnetar"), call("ps", "-q", "postgres")
        session = login(port, password)
        publish(port, session.copy(), marker)
        verify(port, session, marker)
        saved = once("fingerprint")
        print("PASS login, guarded API, rendered page and attachment", flush=True)

        port = start("magnetar", "--force-recreate")
        replacement = call("ps", "-q", "magnetar")
        require(app and replacement and app != replacement, "app not replaced")
        require(db and db == call("ps", "-q", "postgres"), "database container changed")
        require(saved and saved == once("fingerprint"), "session key, password file or config changed")
        verify(port, session, marker)
        print("PASS replacement retained original cookie, secrets, config and media", flush=True)

        once("magnetar", "backup", "create", "-output", "/data/probe.pwbak")
        once("magnetar", "backup", "verify", "/data/probe.pwbak")
        call("exec", "-T", "postgres", "createdb", "-U", "magnetar", "restored")
        once("-v", project + "_data:/source:ro", "restored", "backup", "restore", "/source/probe.pwbak")
        restored = start("restored")
        request(restored, PRIVATE, cookies=session.copy(), status=401)
        verify(restored, login(restored, password), marker)
        verify(port, session, marker)
        print("PASS fresh-volume restore, independent login, original instance intact", flush=True)
    finally:
        call("down", "--volumes")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check-config", action="store_true", help="validate only; no engine, containers or volumes")
    try:
        run(parser.parse_args().check_config)
    except (OSError, RuntimeError, subprocess.SubprocessError) as error:
        raise SystemExit(f"FAIL: {error}")
