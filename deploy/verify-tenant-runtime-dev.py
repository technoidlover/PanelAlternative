#!/usr/bin/env python3
"""Exercise tenant runtime changes using only a freshly owned native fixture."""
import base64
import http.client
import importlib.util
import json
import pathlib
import secrets
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

spec = importlib.util.spec_from_file_location('support', pathlib.Path(__file__).with_name('verify-database-users-dev.py'))
h = importlib.util.module_from_spec(spec)
spec.loader.exec_module(h)
created = None
cookie = csrf = None
last = 0.0


def user(method, path, body=None, expected=200, key=None, bad_csrf=False):
    global last
    time.sleep(max(0, .65 - (time.monotonic() - last)))
    last = time.monotonic()
    connection = http.client.HTTPSConnection('127.0.0.1', 2083, context=h.tls, timeout=45, source_address=('127.0.0.3', 0))
    headers = {'Content-Type': 'application/json', 'Origin': 'https://127.0.0.1:2083'}
    if cookie:
        headers['Cookie'] = cookie
    if csrf:
        headers['X-CSRF-Token'] = 'invalid' if bad_csrf else csrf
    if method not in ('GET', 'DELETE'):
        headers['Idempotency-Key'] = key or secrets.token_hex(12)
    try:
        connection.request(method, path, None if body is None else json.dumps(body).encode(), headers)
        response = connection.getresponse()
        code, raw, session_cookie = response.status, response.read(), response.getheader('Set-Cookie')
    finally:
        connection.close()
    assert code == expected, f'tenant API {method} returned {code}, expected {expected}'
    return (json.loads(raw) if raw else None), session_cookie


def upload(base, area, filename, data):
    user('PUT', base + '/files/content', {'area': area, 'path': filename, 'content_base64': base64.b64encode(data).decode(), 'expected_sha256': ''})


def site(hostname, runtime, marker):
    request = urllib.request.Request('http://127.0.0.1/' + ('index.php' if runtime == 'php' else ''), headers={'Host': hostname})
    with urllib.request.urlopen(request, timeout=15) as response:
        assert response.status == 200
        assert response.headers['X-Hosting-Native-Runtime'] == runtime
        assert marker in response.read().decode()


try:
    existing = h.api('GET', '/api/v1/hosting-accounts?per_page=200')['data']
    protected = {a['id']: {k: a.get(k) for k in ('username', 'hostname', 'email', 'plan_name', 'runtime', 'runtime_version', 'entrypoint', 'restrictions', 'lifecycle')} for a in existing}
    name = 'trt' + secrets.token_hex(4)
    created = h.api('POST', '/api/v1/hosting-accounts', {'username': name, 'email': 'runtime-smoke@example.invalid', 'hostname': name + '.example.test', 'plan_name': 'basic'}, 202)
    h.wait(created['job_id'])
    base = '/api/v1/hosting-accounts/' + created['account_id']
    password = 'Fixture!' + secrets.token_hex(16)
    h.api('POST', base + '/panel-password', {'expected_revision': 0, 'password': password})
    session, raw_cookie = user('POST', '/api/v1/browser/password-login', {'username': name, 'password': password})
    assert raw_cookie and 'Secure' in raw_cookie and 'HttpOnly' in raw_cookie
    cookie, csrf = raw_cookie.split(';', 1)[0], session['csrf_token']
    assert 'hosting.runtime' in session['scopes']
    catalog, _ = user('GET', '/api/v1/runtimes')
    assert {o['id'] for o in catalog['data'] if o['installed']} == {'static', 'php', 'node', 'java', 'dotnet'}
    assert (user('GET', base)[0])['plan_name'] == 'basic'
    user('POST', base + '/runtime', {'runtime': 'node'}, 403, bad_csrf=True)
    if protected:
        other_id = next(iter(protected))
        user('POST', '/api/v1/hosting-accounts/' + other_id + '/runtime', {'runtime': 'node'}, 404)
    print('PASS tenant password scopes, all five catalog entries on basic, CSRF and cross-account denial', flush=True)
    upload(base, 'public_html', 'index.html', b'tenant-static-ok')
    upload(base, 'public_html', 'index.php', b'<?php echo "tenant-php-ok";')
    upload(base, 'app', 'server.js', b'const http=require("http");http.createServer((q,s)=>s.end("tenant-node-ok")).listen(Number(process.env.PORT),process.env.HOST);')
    with tempfile.TemporaryDirectory(prefix='tenant-runtime-') as work:
        folder = pathlib.Path(work)
        source = folder / 'Main.java'
        source.write_text('import com.sun.net.httpserver.HttpServer; import java.net.InetSocketAddress; public class Main { public static void main(String[] a)throws Exception {var s=HttpServer.create(new InetSocketAddress(System.getenv("HOST"),Integer.parseInt(System.getenv("PORT"))),0);s.createContext("/",e->{byte[] b="tenant-java-ok".getBytes();e.sendResponseHeaders(200,b.length);e.getResponseBody().write(b);e.close();});s.start();}}')
        subprocess.run(['/usr/lib/jvm/java-21-openjdk-amd64/bin/javac', str(source)], check=True, capture_output=True, timeout=45)
        subprocess.run(['/usr/lib/jvm/java-21-openjdk-amd64/bin/jar', '--create', '--file', str(folder / 'app.jar'), '--main-class', 'Main', '-C', work, 'Main.class'], check=True, capture_output=True, timeout=20)
        upload(base, 'app', 'app.jar', (folder / 'app.jar').read_bytes())
        (folder / 'App.csproj').write_text('<Project Sdk="Microsoft.NET.Sdk.Web"><PropertyGroup><TargetFramework>net10.0</TargetFramework><ImplicitUsings>enable</ImplicitUsings></PropertyGroup></Project>')
        (folder / 'Program.cs').write_text('var b=WebApplication.CreateBuilder(args);var a=b.Build();a.MapGet("/",()=>"tenant-dotnet-ok");a.Run();')
        subprocess.run(['/usr/bin/dotnet', 'publish', str(folder / 'App.csproj'), '-c', 'Release', '--no-self-contained', '--ignore-failed-sources', '-o', str(folder / 'publish')], check=True, capture_output=True, timeout=150)
        for artifact in sorted((folder / 'publish').iterdir()):
            if artifact.is_file() and artifact.suffix in ('.dll', '.json'):
                upload(base, 'app', artifact.name, artifact.read_bytes())
    for runtime in ('static', 'php', 'node', 'java', 'dotnet'):
        before = user('GET', base)[0]
        key = secrets.token_hex(12)
        payload = {'runtime': runtime}
        accepted, _ = user('POST', base + '/runtime', payload, 202, key)
        replay, _ = user('POST', base + '/runtime', payload, 202, key)
        assert replay['job_id'] == accepted['job_id']
        h.wait(accepted['job_id'])
        actual = user('GET', base)[0]
        assert actual['runtime'] == runtime and actual['lifecycle'] == 'ready'
        assert actual['plan'] == before['plan'] and actual['plan_name'] == 'basic'
        site(name + '.example.test', runtime, 'tenant-' + ('dotnet' if runtime == 'dotnet' else runtime) + '-ok')
        print('PASS tenant runtime ' + runtime + ': job, replay, HTTP and unchanged package limits', flush=True)
    user('DELETE', '/api/v1/session', expected=204)
finally:
    if created:
        h.mutate('/api/v1/hosting-accounts/' + created['account_id'], method='DELETE')
        assert h.api('GET', '/api/v1/hosting-accounts/' + created['account_id'])['lifecycle'] == 'deleted'
        print('PASS own runtime fixture deleted', flush=True)
    if 'protected' in globals():
        for account_id, before in protected.items():
            after = h.api('GET', '/api/v1/hosting-accounts/' + account_id)
            assert {k: after.get(k) for k in before} == before
        print('PASS pre-existing account metadata unchanged', flush=True)
print('PASS tenant runtime native smoke completed', flush=True)
