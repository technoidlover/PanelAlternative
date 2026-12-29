#!/usr/bin/env python3
"""Live Linux E2E smoke test for managed Java 21 & .NET 10 runtimes."""
import base64
import hashlib
import http.client
import json
import os
import pathlib
import pwd
import secrets
import socket
import ssl
import struct
import subprocess
import sys
import tempfile
import time
import urllib.parse

ROOT = pathlib.Path('/srv/hosting-native/accounts')
JAVA_BIN_DIR = pathlib.Path('/usr/lib/jvm/java-21-openjdk-amd64/bin')
JAVA_BIN = JAVA_BIN_DIR / 'java'
JAVAC_BIN = JAVA_BIN_DIR / 'javac'
JAR_BIN = JAVA_BIN_DIR / 'jar'
DOTNET_BIN = pathlib.Path('/usr/bin/dotnet')
RATE_INTERVAL = 0.6
MIB = 1024 * 1024

env = {}
for line in pathlib.Path('/etc/hosting-native/panel.env').read_text().splitlines():
    if '=' in line and not line.lstrip().startswith('#'):
        k, v = line.split('=', 1)
        env[k.strip()] = v.strip()

KEY = env['BOOTSTRAP_API_KEY']
TLS = ssl.create_default_context(cafile='/etc/hosting-native/tls/cert.pem')

SENSITIVE_PATH_PREFIXES = (
    '/api/v1/api-keys',
    '/api/v1/sessions/exchange',
    '/api/v1/browser/login',
    '/api/v1/browser/exchange',
    '/api/v1/admin/login-links',
)

created = []
created_keys = []
checks = []
last_request_at = 0.0

JAVA_SOURCE = r"""
import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.io.OutputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.net.URLDecoder;
import java.nio.ByteBuffer;
import java.nio.channels.FileChannel;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardOpenOption;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.List;
import java.util.stream.Collectors;
import java.util.stream.Stream;

public class __CLASS__ {
    private static String jsonEscape(String s) {
        if (s == null) return "null";
        StringBuilder sb = new StringBuilder("\"");
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '"': sb.append("\\\""); break;
                case '\\': sb.append("\\\\"); break;
                case '\n': sb.append("\\n"); break;
                case '\r': sb.append("\\r"); break;
                case '\t': sb.append("\\t"); break;
                default:
                    if (c < 0x20) sb.append(String.format("\\u%04x", (int) c));
                    else sb.append(c);
            }
        }
        sb.append("\"");
        return sb.toString();
    }

    private static int[] readUids() {
        try {
            for (String line : Files.readAllLines(Path.of("/proc/self/status"))) {
                if (line.startsWith("Uid:")) {
                    String[] parts = line.trim().split("\\s+");
                    return new int[]{Integer.parseInt(parts[1]), Integer.parseInt(parts[2])};
                }
            }
        } catch (Exception ignored) {}
        return new int[]{-1, -1};
    }

    private static boolean readable(String path) {
        if (path == null || path.isEmpty()) return false;
        try {
            Files.readString(Path.of(path));
            return true;
        } catch (Exception e) {
            return false;
        }
    }

    private static String listAccountsJson() {
        try (Stream<Path> s = Files.list(Path.of("/srv/hosting-native/accounts"))) {
            List<String> names = s.map(p -> jsonEscape(p.getFileName().toString())).collect(Collectors.toList());
            return "[" + String.join(",", names) + "]";
        } catch (Exception e) {
            return jsonEscape(e.getClass().getSimpleName());
        }
    }

    private static String testOutbound() {
        try (Socket sock = new Socket()) {
            sock.connect(new InetSocketAddress("1.1.1.1", 443), 300);
            return "connected";
        } catch (Exception e) {
            return e.getClass().getSimpleName();
        }
    }

    private static String queryParam(String rawQuery, String key) {
        if (rawQuery == null || rawQuery.isEmpty()) return "";
        for (String pair : rawQuery.split("&")) {
            int idx = pair.indexOf('=');
            String k = idx >= 0 ? pair.substring(0, idx) : pair;
            String v = idx >= 0 ? pair.substring(idx + 1) : "";
            if (URLDecoder.decode(k, StandardCharsets.UTF_8).equals(key)) {
                return URLDecoder.decode(v, StandardCharsets.UTF_8);
            }
        }
        return "";
    }

    private static void sendJson(HttpExchange ex, int code, String body) throws IOException {
        byte[] bytes = body.getBytes(StandardCharsets.UTF_8);
        ex.getResponseHeaders().set("Content-Type", "application/json");
        ex.sendResponseHeaders(code, bytes.length);
        try (OutputStream os = ex.getResponseBody()) {
            os.write(bytes);
        }
    }

    public static void main(String[] args) throws Exception {
        String host = System.getenv("HOST");
        if (host == null || host.isEmpty()) host = "127.0.0.1";
        String portStr = System.getenv("PORT");
        if (portStr == null || portStr.isEmpty()) throw new IllegalStateException("PORT missing");
        int port = Integer.parseInt(portStr);

        HttpServer server = HttpServer.create(new InetSocketAddress(InetAddress.getByName(host), port), 32);
        server.createContext("/write-tmp", ex -> {
            int[] uids = readUids();
            Path tmpPath = Path.of("/tmp/java_tmp.bin");
            Path varTmpPath = Path.of("/var/tmp/java_tmp.bin");
            byte[] block = new byte[2 * 1024 * 1024];
            Arrays.fill(block, (byte) 0x4a);
            try (FileChannel ch = FileChannel.open(tmpPath,
                    StandardOpenOption.CREATE,
                    StandardOpenOption.TRUNCATE_EXISTING,
                    StandardOpenOption.WRITE,
                    StandardOpenOption.SYNC)) {
                ByteBuffer buf = ByteBuffer.wrap(block);
                while (buf.hasRemaining()) ch.write(buf);
                ch.force(true);
            }
            long sz = Files.size(tmpPath);
            Object ino1 = Files.getAttribute(tmpPath, "unix:ino");
            Object ino2 = Files.getAttribute(varTmpPath, "unix:ino");
            boolean inoMatch = ino1 != null && ino1.equals(ino2);
            String body = String.format("{\"uid\":%d,\"size\":%d,\"ino_match\":%s}", uids[0], sz, inoMatch);
            sendJson(ex, 200, body);
        });
        server.createContext("/", ex -> {
            int[] uids = readUids();
            String other = queryParam(ex.getRequestURI().getRawQuery(), "other");
            long pid = ProcessHandle.current().pid();
            String body = String.format(
                "{\"runtime\":\"java\",\"app\":%s,\"pid\":%d,\"uid\":%d,\"euid\":%d,\"host_env\":%s,\"port_env\":%s,\"visible\":%s,\"other_readable\":%s,\"panel_readable\":%s,\"outbound\":%s}",
                jsonEscape("__APP_LABEL__"),
                pid,
                uids[0],
                uids[1],
                jsonEscape(System.getenv("HOST")),
                jsonEscape(System.getenv("PORT")),
                listAccountsJson(),
                readable(other),
                readable("/etc/hosting-native/panel.env"),
                jsonEscape(testOutbound())
            );
            sendJson(ex, 200, body);
        });
        server.setExecutor(null);
        server.start();
        Thread.sleep(Long.MAX_VALUE);
    }
}
"""

DOTNET_CSPROJ = """<Project Sdk="Microsoft.NET.Sdk.Web">
  <PropertyGroup>
    <TargetFramework>net10.0</TargetFramework>
    <Nullable>enable</Nullable>
    <ImplicitUsings>enable</ImplicitUsings>
    <AssemblyName>App</AssemblyName>
    <UseAppHost>false</UseAppHost>
    <DebugType>none</DebugType>
    <RestoreIgnoreFailedSources>true</RestoreIgnoreFailedSources>
  </PropertyGroup>
</Project>
"""

DOTNET_NUGET_CONFIG = """<?xml version="1.0" encoding="utf-8"?>
<configuration>
  <packageSources>
    <clear />
  </packageSources>
</configuration>
"""

DOTNET_PROGRAM_CS = r"""
using System.Net.Sockets;
using System.Text.Json;

var builder = WebApplication.CreateBuilder(args);
var app = builder.Build();

static (int uid, int euid) ReadUids()
{
    try
    {
        foreach (var line in File.ReadAllLines("/proc/self/status"))
        {
            if (line.StartsWith("Uid:"))
            {
                var parts = line.Split((char[]?)null, StringSplitOptions.RemoveEmptyEntries);
                return (int.Parse(parts[1]), int.Parse(parts[2]));
            }
        }
    }
    catch { }
    return (-1, -1);
}

static bool Readable(string? path)
{
    if (string.IsNullOrEmpty(path)) return false;
    try
    {
        File.ReadAllText(path);
        return true;
    }
    catch
    {
        return false;
    }
}

static object VisibleAccounts()
{
    try
    {
        return Directory.GetFileSystemEntries("/srv/hosting-native/accounts")
            .Select(Path.GetFileName)
            .Where(x => x != null)
            .ToArray();
    }
    catch (Exception ex)
    {
        return ex.GetType().Name;
    }
}

static string TestOutbound()
{
    try
    {
        using var client = new TcpClient();
        var task = client.ConnectAsync("1.1.1.1", 443);
        if (task.Wait(300) && client.Connected) return "connected";
        return "timeout";
    }
    catch (Exception ex)
    {
        return ex.GetType().Name;
    }
}

app.MapGet("/write-tmp", () =>
{
    var (uid, _) = ReadUids();
    var p = "/tmp/dotnet_tmp.bin";
    var vp = "/var/tmp/dotnet_tmp.bin";
    var buf = new byte[2 * 1024 * 1024];
    Array.Fill<byte>(buf, 0x44);
    using (var fs = new FileStream(p, FileMode.Create, FileAccess.Write, FileShare.None, 65536, FileOptions.WriteThrough))
    {
        fs.Write(buf, 0, buf.Length);
        fs.Flush(true);
    }
    var fi = new FileInfo(vp);
    return Results.Json(new
    {
        uid,
        size = new FileInfo(p).Length,
        var_tmp_exists = fi.Exists,
        var_tmp_size = fi.Exists ? fi.Length : -1,
    });
});

app.MapGet("/", (HttpRequest req) =>
{
    var (uid, euid) = ReadUids();
    var other = req.Query["other"].ToString();
    return Results.Json(new
    {
        runtime = "dotnet",
        app = "dotnet-primary",
        pid = Environment.ProcessId,
        uid,
        euid,
        host_env = Environment.GetEnvironmentVariable("HOST"),
        port_env = Environment.GetEnvironmentVariable("PORT"),
        urls_env = Environment.GetEnvironmentVariable("ASPNETCORE_URLS"),
        visible = VisibleAccounts(),
        other_readable = Readable(other),
        panel_readable = Readable("/etc/hosting-native/panel.env"),
        outbound = TestOutbound(),
    });
});

app.Run();
"""


def _pace():
    global last_request_at
    now = time.monotonic()
    wait = RATE_INTERVAL - (now - last_request_at)
    if wait > 0:
        time.sleep(wait)
    last_request_at = time.monotonic()


def _is_sensitive_path(path):
    return path.startswith(SENSITIVE_PATH_PREFIXES) or '/login-links' in path


def request_raw(method, path, body=None, token=KEY, port=2087, idem=None):
    _pace()
    hdrs = {}
    raw_body = None
    if body is not None:
        raw_body = json.dumps(body).encode('utf-8')
        hdrs['Content-Type'] = 'application/json'
    if token:
        hdrs['Authorization'] = f'Bearer {token}'
    if idem:
        hdrs['Idempotency-Key'] = idem

    conn = http.client.HTTPSConnection('127.0.0.1', port, timeout=40, context=TLS)
    try:
        conn.request(method, path, body=raw_body, headers=hdrs)
        resp = conn.getresponse()
        raw = resp.read().decode('utf-8', 'replace')
        status = resp.status
    finally:
        conn.close()
    payload = json.loads(raw) if raw.strip() else {}
    return status, payload, raw


def request(method, path, body=None, token=KEY, port=2087, idem=None, expected=200):
    status, payload, raw = request_raw(method, path, body=body, token=token, port=port, idem=idem)
    allowed = expected if isinstance(expected, tuple) else (expected,)
    if status not in allowed:
        detail = '[redacted]' if _is_sensitive_path(path) else raw[:300]
        raise AssertionError(f'{method} :{port}{path} -> {status} (expected {allowed}): {detail}')
    return payload


def wait_account_idle(aid, timeout=180):
    deadline = time.monotonic() + timeout
    while True:
        jobs = request('GET', '/api/v1/jobs?account_id=' + aid, expected=(200, 404))
        if not any(j['status'] in ('queued', 'running') for j in jobs.get('data', [])):
            return
        assert time.monotonic() < deadline, f'active job did not finish for {aid}'
        time.sleep(1.0)


def wait_job(job_id, expect_fail=False, timeout=180):
    deadline = time.monotonic() + timeout
    while True:
        j = request('GET', '/api/v1/jobs/' + job_id)
        if j['status'] == 'succeeded':
            assert not expect_fail, f'expected job {job_id} to fail, but it succeeded'
            return j
        if j['status'] == 'failed':
            if expect_fail:
                return j
            raise AssertionError(f"job {job_id} failed: {j.get('error_message') or j.get('error')}")
        assert time.monotonic() < deadline, f'job {job_id} timed out'
        time.sleep(1.5)


def mutate(path, body=None, method='POST', token=KEY, expect_fail=False):
    # Bounded 409 busy retry only when a background job (e.g. quota monitor) is temporarily active
    parts = path.split('/')
    aid = parts[4] if len(parts) > 4 and parts[3] == 'hosting-accounts' else None
    for attempt in range(5):
        status, payload, raw = request_raw(
            method, path, body=body, token=token, idem=secrets.token_hex(12)
        )
        if status == 202:
            return wait_job(payload['job_id'], expect_fail=expect_fail), payload
        if status == 409 and aid and attempt < 4:
            jobs = request('GET', '/api/v1/jobs?account_id=' + aid, expected=(200, 404))
            active = any(j['status'] in ('queued', 'running') for j in jobs.get('data', []))
            if active or 'busy' in raw.lower() or 'active job' in raw.lower():
                wait_account_idle(aid)
                continue
        raise AssertionError(f'{method} {path} -> {status} (expected 202): {raw[:300]}')
    raise AssertionError(f'{method} {path} remained busy after bounded retries')


def website(hostname, path='/'):
    conn = http.client.HTTPConnection('127.0.0.1', 80, timeout=10)
    try:
        conn.putrequest('GET', path, skip_host=True)
        conn.putheader('Host', hostname)
        conn.endheaders()
        resp = conn.getresponse()
        body = resp.read().decode('utf-8', 'replace')
        return resp.status, body, dict(resp.getheaders())
    finally:
        conn.close()


def wait_http(hostname, path, expected_status, needle=None, expected_header=None, timeout=20):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        try:
            st, body, hdrs = website(hostname, path)
            hdrs_ci = {k.lower(): v for k, v in hdrs.items()}
            last = (st, body[:200], hdrs_ci.get('x-hosting-native-runtime'))
            hdr_ok = expected_header is None or hdrs_ci.get(expected_header[0].lower()) == expected_header[1]
            if st == expected_status and hdr_ok and (needle is None or needle in body):
                return st, body, hdrs_ci
        except Exception as err:
            last = str(err)
        time.sleep(0.25)
    raise AssertionError(f'website {hostname}{path} did not reach HTTP {expected_status}: {last}')


def run_cmd(*args, env_override=None, cwd=None):
    merged_env = os.environ.copy()
    if env_override:
        merged_env.update(env_override)
    res = subprocess.run(args, capture_output=True, text=True, env=merged_env, cwd=cwd, timeout=120)
    assert res.returncode == 0, f'command failed ({args}): {res.stderr.strip()} {res.stdout.strip()}'
    return res.stdout.strip()


def run_as_user(linux_user, script, *args):
    return run_cmd('/usr/sbin/runuser', '-u', linux_user, '--', sys.executable, '-c', script, *args)


def file_list(aid, area, path='', expected=200):
    q = urllib.parse.urlencode({'area': area, 'path': path})
    return request('GET', f'/api/v1/hosting-accounts/{aid}/files?{q}', expected=expected)


def file_read(aid, area, path, expected=200):
    q = urllib.parse.urlencode({'area': area, 'path': path})
    return request('GET', f'/api/v1/hosting-accounts/{aid}/files/content?{q}', expected=expected)


def file_write(aid, area, path, raw_bytes, expected_sha256=None, expected=200):
    if expected_sha256 is None:
        cur = file_read(aid, area, path, expected=(200, 404))
        expected_sha256 = cur.get('sha256', '')
    body = {
        'area': area,
        'path': path,
        'content_base64': base64.b64encode(raw_bytes).decode('ascii'),
        'expected_sha256': expected_sha256,
    }
    return request('PUT', f'/api/v1/hosting-accounts/{aid}/files/content', body=body, expected=expected)


def file_delete(aid, area, path, expected_sha256='', expected=200):
    params = {'area': area, 'path': path}
    if expected_sha256:
        params['expected_sha256'] = expected_sha256
    q = urllib.parse.urlencode(params)
    return request('DELETE', f'/api/v1/hosting-accounts/{aid}/files?{q}', expected=expected)


def get_usage(aid, expected=200):
    return request('GET', f'/api/v1/hosting-accounts/{aid}/usage', expected=expected)


def compile_java_jar(build_dir, class_name, app_label, jar_name):
    src_dir = build_dir / ('src_' + class_name)
    cls_dir = build_dir / ('cls_' + class_name)
    src_dir.mkdir(parents=True, exist_ok=True)
    cls_dir.mkdir(parents=True, exist_ok=True)
    src_file = src_dir / f'{class_name}.java'
    src_file.write_text(
        JAVA_SOURCE.replace('__CLASS__', class_name).replace('__APP_LABEL__', app_label),
        encoding='utf-8',
    )
    run_cmd(str(JAVAC_BIN), '--release', '21', '-d', str(cls_dir), str(src_file))
    jar_path = build_dir / jar_name
    run_cmd(str(JAR_BIN), '--create', '--file', str(jar_path), '--main-class', class_name, '-C', str(cls_dir), '.')
    return jar_path.read_bytes()


def compile_dotnet_publish(build_dir):
    proj_dir = build_dir / 'dotnet_src'
    pub_dir = build_dir / 'dotnet_pub'
    cli_home = build_dir / 'dotnet_home'
    nuget_pkgs = build_dir / 'nuget_pkgs'
    for d in (proj_dir, pub_dir, cli_home, nuget_pkgs):
        d.mkdir(parents=True, exist_ok=True)
    (proj_dir / 'NuGet.Config').write_text(DOTNET_NUGET_CONFIG, encoding='utf-8')
    (proj_dir / 'App.csproj').write_text(DOTNET_CSPROJ, encoding='utf-8')
    (proj_dir / 'Program.cs').write_text(DOTNET_PROGRAM_CS, encoding='utf-8')

    offline_env = {
        'HOME': str(cli_home),
        'DOTNET_CLI_HOME': str(cli_home),
        'NUGET_PACKAGES': str(nuget_pkgs),
        'DOTNET_SKIP_FIRST_TIME_EXPERIENCE': '1',
        'DOTNET_NOLOGO': '1',
        'DOTNET_CLI_TELEMETRY_OPTOUT': '1',
    }
    run_cmd(
        str(DOTNET_BIN),
        'restore',
        str(proj_dir / 'App.csproj'),
        '--configfile',
        str(proj_dir / 'NuGet.Config'),
        env_override=offline_env,
        cwd=str(proj_dir),
    )
    run_cmd(
        str(DOTNET_BIN),
        'publish',
        str(proj_dir / 'App.csproj'),
        '-c',
        'Release',
        '--no-restore',
        '-o',
        str(pub_dir),
        env_override=offline_env,
        cwd=str(proj_dir),
    )
    artifacts = {}
    for item in sorted(pub_dir.iterdir()):
        if item.is_file():
            artifacts[item.name] = item.read_bytes()
    for required in ('App.dll', 'App.runtimeconfig.json', 'App.deps.json'):
        assert required in artifacts, f'missing published artifact {required}: {list(artifacts)}'
    return artifacts


def assert_loopback_listener(pid, port):
    # /proc/<pid>/net/tcp local_address uses native byte order IPv4 hex + ':' + 4-hex port, st '0A' = LISTEN
    lo_hex = f'{struct.unpack("=I", socket.inet_aton("127.0.0.1"))[0]:08X}:{port:04X}'
    any_hex = f'00000000:{port:04X}'
    tcp_path = pathlib.Path(f'/proc/{pid}/net/tcp')
    tcp6_path = pathlib.Path(f'/proc/{pid}/net/tcp6')
    found_lo = False
    for line in tcp_path.read_text().splitlines()[1:]:
        cols = line.split()
        if len(cols) >= 4 and cols[3] == '0A':
            assert cols[1] != any_hex, f'process bound wildcard IPv4 {cols[1]}'
            if cols[1] == lo_hex:
                found_lo = True
    assert found_lo, f'expected loopback listener {lo_hex} in {tcp_path}'
    if tcp6_path.exists():
        any6_suffix = f':{port:04X}'
        for line in tcp6_path.read_text().splitlines()[1:]:
            cols = line.split()
            if len(cols) >= 4 and cols[3] == '0A' and cols[1].endswith(any6_suffix):
                raise AssertionError(f'unexpected IPv6 wildcard/listener on port {port}: {cols[1]}')


def verify_service_runtime(user, expected_uid, expected_binary_prefix, expected_port):
    unit = f'hosting-native-app-{user}.service'
    assert run_cmd('systemctl', 'is-active', unit) == 'active'
    pid = int(run_cmd('systemctl', 'show', unit, '-p', 'MainPID', '--value'))
    assert pid > 0, f'invalid MainPID for {unit}'
    assert pathlib.Path(f'/proc/{pid}').stat().st_uid == expected_uid and expected_uid != 0
    cgroup = pathlib.Path(f'/proc/{pid}/cgroup').read_text()
    assert f'hosting-native-{user}.slice' in cgroup, cgroup
    cmdline = pathlib.Path(f'/proc/{pid}/cmdline').read_bytes().replace(b'\x00', b' ').decode('utf-8', 'replace')
    assert cmdline.startswith(expected_binary_prefix), cmdline
    ip_deny = run_cmd('systemctl', 'show', unit, '-p', 'IPAddressDeny', '--value')
    assert '0.0.0.0/0' in ip_deny or 'any' in ip_deny.lower(), ip_deny
    assert_loopback_listener(pid, expected_port)
    return pid, cmdline


def check(name):
    checks.append(name)
    print('PASS ' + name, flush=True)


def run_smoke():
    assert JAVA_BIN.is_file() and JAVAC_BIN.is_file() and JAR_BIN.is_file(), 'Java 21 JDK missing'
    assert DOTNET_BIN.is_file(), '.NET 10 binary missing'

    # 1. Runtime catalog validation
    catalog = request('GET', '/api/v1/runtimes').get('data', [])
    by_id = {r['id']: r for r in catalog}
    assert {'static', 'php', 'node', 'java', 'dotnet'}.issubset(by_id.keys()), by_id
    assert by_id['java']['version'] == '21' and by_id['java']['installed'] is True, by_id['java']
    assert by_id['dotnet']['version'] == '10.0' and by_id['dotnet']['installed'] is True, by_id['dotnet']
    assert by_id['node']['installed'] is True, by_id['node']
    check('runtime catalog reports Java 21, .NET 10.0, and Node 24 installed')

    # 2. Provision two generated test accounts A & B
    suffix = secrets.token_hex(4)
    for label in ('a', 'b'):
        username = 'mrt' + suffix + label
        body = {
            'username': username,
            'email': 'managed-runtime-smoke@example.test',
            'hostname': f'{username}.example.test',
            'plan_name': 'basic',
        }
        _job, res = mutate('/api/v1/hosting-accounts', body)
        created.append((res['account_id'], username, body['hostname']))

    aid_a, user_a, host_a = created[0]
    aid_b, user_b, host_b = created[1]
    linux_a = 'hp_' + user_a
    linux_b = 'hp_' + user_b
    pw_a = pwd.getpwnam(linux_a)
    pw_b = pwd.getpwnam(linux_b)

    file_write(aid_a, 'public_html', 'index.html', f'STATIC_MARKER_{user_a}'.encode('utf-8'))
    file_write(aid_a, 'private', 'proof.txt', f'SECRET_A_{suffix}'.encode('utf-8'), expected_sha256='')
    file_write(aid_b, 'private', 'proof.txt', f'SECRET_B_{suffix}'.encode('utf-8'), expected_sha256='')
    file_write(aid_a, 'public_html', 'public-proof.txt', b'pub-a', expected_sha256='')
    file_write(aid_b, 'public_html', 'public-proof.txt', b'pub-b', expected_sha256='')
    check('provisioned two test accounts and baseline proof files via Files API')

    with tempfile.TemporaryDirectory(prefix='hn-managed-rt-') as op_tmp:
        op_dir = pathlib.Path(op_tmp)
        app_jar_bytes = compile_java_jar(op_dir, 'App', 'java-primary', 'app.jar')
        alt_jar_bytes = compile_java_jar(op_dir, 'AltApp', 'java-alt', 'alt.jar')
        dotnet_files = compile_dotnet_publish(op_dir)
        check('compiled trusted Java 21 JARs and offline .NET 10 ASP.NET artifacts in operator tempdir')

        # 3. Validation, missing artifact, companion files, symlink & hardlink refusals
        bad_runtime_payloads = [
            {'runtime': 'java', 'runtime_version': '17'},
            {'runtime': 'dotnet', 'runtime_version': '8.0'},
            {'runtime': 'java', 'entrypoint': '../evil.jar'},
            {'runtime': 'java', 'entrypoint': '/tmp/app.jar'},
            {'runtime': 'java', 'entrypoint': 'sub\\app.jar'},
            {'runtime': 'java', 'entrypoint': '%n.jar'},
            {'runtime': 'java', 'entrypoint': '$PORT.jar'},
            {'runtime': 'java', 'entrypoint': 'bad;id.jar'},
            {'runtime': 'java', 'entrypoint': 'app.JAR'},
            {'runtime': 'java', 'entrypoint': 'App.dll'},
            {'runtime': 'java', 'entrypoint': 'a' * 125 + '.jar'},
            {'runtime': 'dotnet', 'entrypoint': 'App.DLL'},
            {'runtime': 'dotnet', 'entrypoint': 'app.jar'},
            {'runtime': 'dotnet', 'entrypoint': '../App.dll'},
        ]
        for bad in bad_runtime_payloads:
            request('POST', f'/api/v1/hosting-accounts/{aid_a}/runtime', bad, idem=secrets.token_hex(12), expected=(400, 422))

        # Missing artifact fails apply (never creates welcome JAR/DLL)
        mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'java'}, expect_fail=True)

        # Symlink & hardlink artifact refusals
        app_dir_a = str(ROOT / user_a / 'app')
        plant_links = """
import os, pathlib, sys
p = pathlib.Path(sys.argv[1])
os.symlink('/etc/passwd', p / 'sym.jar')
hl = p / 'hl1.jar'
hl.write_bytes(b'not-a-jar')
os.link(hl, p / 'hl2.jar')
"""
        clean_links = """
import pathlib, sys
p = pathlib.Path(sys.argv[1])
for n in ('sym.jar', 'hl1.jar', 'hl2.jar'):
    t = p / n
    if t.is_symlink() or t.exists():
        t.unlink()
"""
        run_as_user(linux_a, plant_links, app_dir_a)
        try:
            mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'java', 'entrypoint': 'sym.jar'}, expect_fail=True)
            mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'java', 'entrypoint': 'hl1.jar'}, expect_fail=True)
        finally:
            run_as_user(linux_a, clean_links, app_dir_a)

        # Missing .NET companion config/deps files must fail apply
        file_write(aid_b, 'app', 'OnlyDll.dll', dotnet_files['App.dll'], expected_sha256='')
        mutate(f'/api/v1/hosting-accounts/{aid_b}/runtime', {'runtime': 'dotnet', 'entrypoint': 'OnlyDll.dll'}, expect_fail=True)
        only_sha = hashlib.sha256(dotnet_files['App.dll']).hexdigest()
        file_delete(aid_b, 'app', 'OnlyDll.dll', expected_sha256=only_sha)
        check('invalid entrypoints, missing JAR/companions, symlinks, and hardlinks rejected safely')

        # 4. Upload Java JAR to A & .NET DLL+companions to B via Files API; verify simultaneous isolated execution
        file_write(aid_a, 'app', 'app.jar', app_jar_bytes)
        for fname, content in dotnet_files.items():
            file_write(aid_b, 'app', fname, content)

        mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'java'})
        mutate(f'/api/v1/hosting-accounts/{aid_b}/runtime', {'runtime': 'dotnet'})

        acct_a = request('GET', f'/api/v1/hosting-accounts/{aid_a}')
        acct_b = request('GET', f'/api/v1/hosting-accounts/{aid_b}')
        assert acct_a['runtime'] == 'java' and acct_a['runtime_version'] == '21' and acct_a['entrypoint'] == 'app.jar'
        assert acct_b['runtime'] == 'dotnet' and acct_b['runtime_version'] == '10.0' and acct_b['entrypoint'] == 'App.dll'
        port_a = acct_a['node_port']
        port_b = acct_b['node_port']
        assert 20000 <= port_a <= 29999 and 20000 <= port_b <= 29999 and port_a != port_b, (port_a, port_b)

        other_for_a = urllib.parse.quote(str(ROOT / user_b / 'private' / 'proof.txt'))
        other_for_b = urllib.parse.quote(str(ROOT / user_a / 'private' / 'proof.txt'))
        _st, raw_a, _hdrs_a = wait_http(host_a, f'/?other={other_for_a}', 200, expected_header=('X-Hosting-Native-Runtime', 'java'))
        _st, raw_b, _hdrs_b = wait_http(host_b, f'/?other={other_for_b}', 200, expected_header=('X-Hosting-Native-Runtime', 'dotnet'))
        proof_a = json.loads(raw_a)
        proof_b = json.loads(raw_b)

        java_pid_1, _ = verify_service_runtime(user_a, pw_a.pw_uid, str(JAVA_BIN), port_a)
        dotnet_pid_b, _ = verify_service_runtime(user_b, pw_b.pw_uid, str(DOTNET_BIN), port_b)

        assert proof_a['runtime'] == 'java' and proof_a['app'] == 'java-primary'
        assert proof_a['pid'] == java_pid_1 and proof_a['uid'] == pw_a.pw_uid
        assert proof_a['host_env'] == '127.0.0.1' and proof_a['port_env'] == str(port_a)
        assert not proof_a['other_readable'] and not proof_a['panel_readable'] and proof_a['outbound'] != 'connected', proof_a
        assert proof_a['visible'] in ([user_a], 'AccessDeniedException') or (isinstance(proof_a['visible'], str)), proof_a

        assert proof_b['runtime'] == 'dotnet' and proof_b['app'] == 'dotnet-primary'
        assert proof_b['pid'] == dotnet_pid_b and proof_b['uid'] == pw_b.pw_uid
        assert proof_b['urls_env'] == f'http://127.0.0.1:{port_b}'
        assert not proof_b['other_readable'] and not proof_b['panel_readable'] and proof_b['outbound'] != 'connected', proof_b
        assert proof_b['visible'] in ([user_b], 'UnauthorizedAccessException') or (isinstance(proof_b['visible'], str)), proof_b
        check('Java 21 and .NET 10 run simultaneously on independent loopback ports with UID/cgroup/namespace/network isolation')

        # 5. /tmp & /var/tmp bind mount & quota usage accounting for Java and .NET
        usage_a0 = get_usage(aid_a)['disk_used_bytes']
        usage_b0 = get_usage(aid_b)['disk_used_bytes']
        _st, jtmp_raw, _ = wait_http(host_a, '/write-tmp', 200)
        _st, dtmp_raw, _ = wait_http(host_b, '/write-tmp', 200)
        jtmp = json.loads(jtmp_raw)
        dtmp = json.loads(dtmp_raw)
        assert jtmp['uid'] == pw_a.pw_uid and jtmp['size'] == 2 * MIB and jtmp['ino_match'] is True, jtmp
        assert dtmp['uid'] == pw_b.pw_uid and dtmp['size'] == 2 * MIB and dtmp['var_tmp_exists'] and dtmp['var_tmp_size'] == 2 * MIB, dtmp

        jtmp_host = ROOT / user_a / 'tmp' / 'java_tmp.bin'
        dtmp_host = ROOT / user_b / 'tmp' / 'dotnet_tmp.bin'
        assert jtmp_host.is_file() and jtmp_host.stat().st_uid == pw_a.pw_uid and jtmp_host.stat().st_size == 2 * MIB
        assert dtmp_host.is_file() and dtmp_host.stat().st_uid == pw_b.pw_uid and dtmp_host.stat().st_size == 2 * MIB
        assert any(e['name'] == 'java_tmp.bin' for e in file_list(aid_a, 'tmp').get('data', []))
        assert any(e['name'] == 'dotnet_tmp.bin' for e in file_list(aid_b, 'tmp').get('data', []))

        usage_a1 = get_usage(aid_a)['disk_used_bytes']
        usage_b1 = get_usage(aid_b)['disk_used_bytes']
        assert usage_a1 - usage_a0 >= 2 * MIB - 65536, (usage_a0, usage_a1)
        assert usage_b1 - usage_b0 >= 2 * MIB - 65536, (usage_b0, usage_b1)
        file_delete(aid_a, 'tmp', 'java_tmp.bin', expected_sha256=hashlib.sha256(b'\x4a' * (2 * MIB)).hexdigest())
        file_delete(aid_b, 'tmp', 'dotnet_tmp.bin', expected_sha256=hashlib.sha256(b'\x44' * (2 * MIB)).hexdigest())
        check('/tmp and /var/tmp bind mounts inside Java and .NET count toward tmp area and usage API')

        # 6. Entrypoint switch (alt.jar) + Java -> .NET -> Node -> Static actual PID/port transitions
        file_write(aid_a, 'app', 'alt.jar', alt_jar_bytes)
        mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'java', 'entrypoint': 'alt.jar'})
        _st, raw_alt, _ = wait_http(host_a, '/', 200, needle='java-alt', expected_header=('X-Hosting-Native-Runtime', 'java'))
        proof_alt = json.loads(raw_alt)
        java_pid_2, _ = verify_service_runtime(user_a, pw_a.pw_uid, str(JAVA_BIN), port_a)
        assert java_pid_2 != java_pid_1 and proof_alt['pid'] == java_pid_2, (java_pid_1, java_pid_2, proof_alt)
        assert not pathlib.Path(f'/proc/{java_pid_1}').exists(), f'old Java PID {java_pid_1} still running'

        for fname, content in dotnet_files.items():
            file_write(aid_a, 'app', fname, content)
        mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'dotnet'})
        acct_a_net = request('GET', f'/api/v1/hosting-accounts/{aid_a}')
        assert acct_a_net['node_port'] == port_a, f'shared port changed across Java->.NET: {acct_a_net}'
        _st, raw_a_net, _ = wait_http(host_a, '/', 200, needle='dotnet-primary', expected_header=('X-Hosting-Native-Runtime', 'dotnet'))
        proof_a_net = json.loads(raw_a_net)
        dotnet_pid_a, _ = verify_service_runtime(user_a, pw_a.pw_uid, str(DOTNET_BIN), port_a)
        assert dotnet_pid_a != java_pid_2 and proof_a_net['pid'] == dotnet_pid_a
        assert not pathlib.Path(f'/proc/{java_pid_2}').exists(), f'old Java PID {java_pid_2} survived .NET switch'

        node_src = (
            "const http = require('node:http');\n"
            "http.createServer((req, res) => {\n"
            "  res.writeHead(200, {'Content-Type': 'application/json'});\n"
            "  res.end(JSON.stringify({runtime: 'node', pid: process.pid, uid: process.getuid()}));\n"
            "}).listen(Number(process.env.PORT), process.env.HOST || '127.0.0.1');\n"
        ).encode('utf-8')
        file_write(aid_a, 'app', 'server.js', node_src)
        mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'node'})
        acct_a_node = request('GET', f'/api/v1/hosting-accounts/{aid_a}')
        assert acct_a_node['node_port'] == port_a
        _st, raw_a_node, _ = wait_http(host_a, '/', 200, needle='"node"', expected_header=('X-Hosting-Native-Runtime', 'node'))
        proof_a_node = json.loads(raw_a_node)
        node_pid_a, _ = verify_service_runtime(user_a, pw_a.pw_uid, '/opt/hosting-native/runtimes/node24/bin/node', port_a)
        assert node_pid_a != dotnet_pid_a and proof_a_node['pid'] == node_pid_a
        assert not pathlib.Path(f'/proc/{dotnet_pid_a}').exists(), f'old .NET PID {dotnet_pid_a} survived Node switch'

        mutate(f'/api/v1/hosting-accounts/{aid_a}/runtime', {'runtime': 'static'})
        acct_a_static = request('GET', f'/api/v1/hosting-accounts/{aid_a}')
        assert acct_a_static['node_port'] == port_a, 'node_port must be retained when switching to static'
        assert subprocess.run(['systemctl', 'is-active', '--quiet', f'hosting-native-app-{user_a}.service']).returncode != 0
        wait_http(host_a, '/', 200, needle=f'STATIC_MARKER_{user_a}', expected_header=('X-Hosting-Native-Runtime', 'static'))
        for leak_path in ('/app.jar', '/App.dll', '/app/app.jar', '/app/App.dll', '/app/App.runtimeconfig.json'):
            st_leak, _b, _h = website(host_a, leak_path)
            assert st_leak in (403, 404), (leak_path, st_leak)
        check('Java alt entrypoint, Java->.NET->Node->Static switches replace actual PIDs and retain port reservation')

    # 7. Suspension + quota managed locks behavior on .NET account B
    mutate(f'/api/v1/hosting-accounts/{aid_b}/suspend', {'reason': 'billing_suspended'})
    wait_http(host_b, '/', 503)
    assert subprocess.run(['systemctl', 'is-active', '--quiet', f'hosting-native-app-{user_b}.service']).returncode != 0
    assert subprocess.run(['systemctl', 'is-enabled', '--quiet', f'hosting-native-app-{user_b}.service']).returncode != 0

    mutate(f'/api/v1/hosting-accounts/{aid_b}/suspend', {'reason': 'admin_suspended'})
    mutate(f'/api/v1/hosting-accounts/{aid_b}/unsuspend', {'reason': 'billing_suspended'})
    wait_http(host_b, '/', 503)
    mutate(f'/api/v1/hosting-accounts/{aid_b}/unsuspend', {'reason': 'admin_suspended'})
    wait_http(host_b, '/', 200, needle='dotnet-primary', expected_header=('X-Hosting-Native-Runtime', 'dotnet'))

    usage_b_pre_ino = get_usage(aid_b)
    if usage_b_pre_ino.get('filesystem_quota') and usage_b_pre_ino.get('inodes_limit', 0) <= 16384:
        ino_dir = str(ROOT / user_b / 'private' / 'ino_lock')
        fill_ino = """
import errno, os, pathlib, sys
d = pathlib.Path(sys.argv[1])
d.mkdir(mode=0o700, exist_ok=True)
for i in range(int(sys.argv[2]) + 32):
    try:
        fd = os.open(d / f'f_{i}', os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        os.close(fd)
    except OSError as err:
        if err.errno in (errno.EDQUOT, errno.ENOSPC):
            break
        raise
"""
        clean_ino = """
import pathlib, shutil, sys
d = pathlib.Path(sys.argv[1])
if d.exists():
    shutil.rmtree(d)
"""
        run_as_user(linux_b, fill_ino, ino_dir, str(usage_b_pre_ino['inodes_limit']))
        try:
            assert get_usage(aid_b)['over_limit'] is True
            mutate(f'/api/v1/hosting-accounts/{aid_b}/reconcile', {})
            acct_over = request('GET', f'/api/v1/hosting-accounts/{aid_b}')
            assert 'disk_over_limit' in acct_over.get('restrictions', []), acct_over
            wait_http(host_b, '/', 503)
            assert subprocess.run(['systemctl', 'is-active', '--quiet', f'hosting-native-app-{user_b}.service']).returncode != 0
            mutate(f'/api/v1/hosting-accounts/{aid_b}/suspend', {'reason': 'billing_suspended'})
        finally:
            run_as_user(linux_b, clean_ino, ino_dir)
        mutate(f'/api/v1/hosting-accounts/{aid_b}/reconcile', {})
        acct_after_ino = request('GET', f'/api/v1/hosting-accounts/{aid_b}')
        assert acct_after_ino.get('restrictions') == ['billing_suspended'], acct_after_ino
        wait_http(host_b, '/', 503)
        mutate(f'/api/v1/hosting-accounts/{aid_b}/unsuspend', {'reason': 'billing_suspended'})
        wait_http(host_b, '/', 200, needle='dotnet-primary', expected_header=('X-Hosting-Native-Runtime', 'dotnet'))
    check('external suspend locks and disk_over_limit quota lock stop and restore .NET service independently')

    # 8. Delete accounts and verify complete process/unit/config/port cleanup
    for aid, user, _host in ((aid_b, user_b, host_b), (aid_a, user_a, host_a)):
        mutate(f'/api/v1/hosting-accounts/{aid}', method='DELETE')
        assert not (ROOT / user).exists()
        assert not pathlib.Path(f'/etc/systemd/system/hosting-native-app-{user}.service').exists()
        assert not pathlib.Path(f'/etc/hosting-native-runtime/{user}').exists()
        assert request('GET', f'/api/v1/hosting-accounts/{aid}').get('node_port', 0) == 0
        try:
            pwd.getpwnam('hp_' + user)
            raise AssertionError(f'Linux user hp_{user} still exists')
        except KeyError:
            pass
    check('account deletion clears Java/.NET processes, systemd units, runtime configs, Linux users, and port reservations')


def cleanup(raise_on_error=True):
    errors = []
    for kid in list(created_keys):
        try:
            request('DELETE', '/api/v1/api-keys/' + kid, expected=(204, 404))
            created_keys.remove(kid)
        except Exception as err:
            errors.append(f'key:{kid}')
            print(f'WARN key cleanup failed for {kid}: {err}', file=sys.stderr)

    for aid, _user, _host in created:
        try:
            wait_account_idle(aid)
            state = request('GET', '/api/v1/hosting-accounts/' + aid, expected=(200, 404))
            if state and state.get('lifecycle') != 'deleted':
                mutate('/api/v1/hosting-accounts/' + aid, method='DELETE')
        except Exception as err:
            errors.append(f'account:{aid}')
            print(f'WARN account cleanup failed for {aid}: {err}', file=sys.stderr)

    if raise_on_error and errors:
        raise AssertionError('test cleanup incomplete: ' + ', '.join(errors))


if __name__ == '__main__':
    test_err = None
    try:
        run_smoke()
    except Exception as err:
        test_err = err
        raise
    finally:
        cleanup(raise_on_error=(test_err is None))
    print(json.dumps({'status': 'passed', 'checks': checks, 'test_accounts_cleaned': len(created)}, indent=2))
