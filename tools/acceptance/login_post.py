"""Exercise the native login form on two local sites in throwaway PostgreSQL."""

import argparse
from html.parser import HTMLParser
from http.client import HTTPConnection
from http.cookies import SimpleCookie
from pathlib import Path
import secrets
import subprocess
import tempfile
from urllib.parse import parse_qs, urlencode, urlsplit

from ui import bootstrap, database, server


class LoginForm(HTMLParser):
    def __init__(self, html):
        super().__init__()
        self.forms = []
        self.inputs = {}
        self.in_login = False
        self.in_brand = False
        self.brand = []
        self.feed(html)

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == 'form':
            self.in_login = a.get('id') == 'login-form'
            if self.in_login:
                self.forms.append(a)
        if tag == 'a' and self.in_login:
            self.in_brand = 'auth-mark' in a.get('class', '').split()
        if tag == 'input' and self.in_login and a.get('name'):
            name = a['name']
            assert name not in self.inputs
            self.inputs[name] = a

    def handle_data(self, data):
        if self.in_brand:
            self.brand.append(data)

    def handle_endtag(self, tag):
        if tag == 'a':
            self.in_brand = False
        if tag == 'form':
            self.in_login = False


def request(port, host, method, path, fields=None, cookies=None):
    conn = HTTPConnection('127.0.0.1', port, timeout=8)
    try:
        headers = {'Host': host}
        body = None
        if method == 'POST':
            body = urlencode(fields)
            headers.update({'Content-Type': 'application/x-www-form-urlencoded',
                            'Origin': 'http://' + host})
        if cookies:
            headers['Cookie'] = '; '.join(k + '=' + v for k, v in cookies.items())
        conn.request(method, path, body, headers)
        response = conn.getresponse()
        jar = SimpleCookie()
        for value in response.headers.get_all('Set-Cookie', []):
            jar.load(value)
        return response.status, response.getheader('Location'), response.read().decode(), jar
    finally:
        conn.close()


def form(html):
    f = LoginForm(html)
    assert len(f.forms) == 1 and f.forms[0]['method'].lower() == 'post'
    assert f.inputs['username']['autocomplete'] == 'username'
    assert f.inputs['password']['type'] == 'password'
    assert f.inputs['password']['autocomplete'] == 'current-password'
    assert not f.inputs['password'].get('value')
    return f


def check(port, host, title, user, password):
    target = '/-/profile/edit?tab=password&view=compact'
    status, _, html, jar = request(port, host, 'GET', '/-/login?' + urlencode({'to': target}))
    assert status == 200
    f = form(html)
    assert ''.join(f.brand).strip() == title
    action = f.forms[0]['action']
    parts = urlsplit(action)
    assert not parts.netloc and not parts.scheme and parts.path == '/-/login'
    assert parse_qs(parts.query) == {'to': [target]}
    csrf = f.inputs['csrfmiddlewaretoken']['value']
    assert jar['magnetar_csrftoken'].value == csrf
    cookie = {'magnetar_csrftoken': csrf}
    fields = {'username': user, 'password': password}
    status, _, _, _ = request(port, host, 'POST', action, fields, cookie)
    assert status == 403, 'missing CSRF token accepted'
    fields['csrfmiddlewaretoken'] = csrf
    wrong = secrets.token_urlsafe(24)
    status, _, html, jar = request(port, host, 'POST', action, dict(fields, password=wrong), cookie)
    assert status == 200 and 'role="alert"' in html and wrong not in html
    assert not any(c['httponly'] for c in jar.values())
    retry = form(html)
    assert retry.forms[0]['action'] == action
    assert retry.inputs['username']['value'] == user
    status, location, html, jar = request(port, host, 'POST', action, fields, cookie)
    assert status == 302 and location == target and not html
    assert any(c['httponly'] for c in jar.values()), 'no session was issued'


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('binary', type=Path)
    ap.add_argument('--sidecar', type=Path)
    args = ap.parse_args()
    binary = args.binary.resolve()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        with database(root) as env:
            if args.sidecar:
                env['MAGNETAR_FTML_SIDECAR'] = str(args.sidecar.resolve())
            password = secrets.token_urlsafe(24)
            bootstrap(binary, root, env, password)
            subprocess.run([binary, 'createsite', '-slug', 'gods', '-domain', 'gods.localhost',
                            '-media-domain', 'media-gods.localhost', '-title', '0943 Gods Fixture', '-headline', 'Local acceptance',
                            '-data-dir', root / 'wiki', '-database', env['DATABASE_URL']],
                           env=env, check=True, stdout=subprocess.DEVNULL)
            email = 'login-fixture@example.invalid'
            sql = "UPDATE web_user SET email='login-fixture@example.invalid', email_verified_at=now() WHERE username='wikireader';"
            subprocess.run(['psql', '-X', '-v', 'ON_ERROR_STOP=1', '-d', 'ui_smoke', '-c', sql],
                           env=env, check=True, stdout=subprocess.DEVNULL)
            with server(binary, root, env) as base:
                port = urlsplit(base).port
                check(port, 'localhost:' + str(port), 'MagnetarWiki', 'wikiadmin', password)
                check(port, 'gods.localhost:' + str(port), '0943 Gods Fixture', email, password)
                code, _, _, _ = request(port, 'unknown.localhost:' + str(port), 'GET', '/-/login')
                assert code == 404, 'unknown host must not display a known site login'
                print('PASS: main username and subsite verified-email POST; native controls, CSRF, errors, retry, return path and session')


if __name__ == '__main__':
    main()
