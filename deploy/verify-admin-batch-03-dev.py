#!/usr/bin/env python3
"""Run as root only AFTER migration 4 and the batch03 parent deployment.

One owned static account; existing basic/business packages are read, never edited.
Exercises native effective disk quota, file recovery, independent restrictions,
tenant panel-password rotation/disable and contact CAS. No new plans, SSH,
SQL writes or manual global service/config mutations.
Default execution ALWAYS attempts native account deletion in finally.
"""
import base64
import ctypes
import datetime as dt
import errno
import hashlib
import http.cookiejar
import importlib.util
import json
import os
import pathlib
import pwd
import re
import secrets
import subprocess
import sys
import time
import urllib.parse
import urllib.request
import urllib.error

MIB = 1024 * 1024
ROOT = pathlib.Path('/srv/hosting-native/accounts')
LOCAL = pathlib.Path('/opt/hosting-native/.local')
RESULT = LOCAL / 'admin-batch-03-native-result.json'
FIXTURE = LOCAL / 'admin-batch-03-fixture-rootonly.json'


class Failure(Exception):
    pass


def require(condition, label):
    if not condition:
        raise Failure(label)


def private_json(path, value):
    path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | getattr(os, 'O_NOFOLLOW', 0), 0o600)
    with os.fdopen(fd, 'w', encoding='utf-8') as stream:
        os.fchmod(stream.fileno(), 0o600)
        json.dump(value, stream, indent=2)
        stream.write('\n')


def load_helper():
    require(hasattr(os, 'geteuid') and os.geteuid() == 0, 'run as root on development VPS')
    path = pathlib.Path(__file__).resolve().with_name('verify-database-users-dev.py')
    spec = importlib.util.spec_from_file_location('batch03_helpers', path)
    h = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(h)
    return h


def quoted(value):
    return urllib.parse.quote(value, safe='')


def query(endpoint, **values):
    return endpoint + '?' + urllib.parse.urlencode(values)


def kernel_quota(device, uid):
    # Read-only Linux Q_GETQUOTA; never Q_SETQUOTA.
    class Dqblk(ctypes.Structure):
        _fields_ = [(n, ctypes.c_uint64) for n in (
            'bhard', 'bsoft', 'curspace', 'ihard', 'isoft', 'curinodes', 'btime', 'itime')] + [('valid', ctypes.c_uint32)]
    libc = ctypes.CDLL('libc.so.6', use_errno=True)
    libc.quotactl.argtypes = [ctypes.c_int, ctypes.c_char_p, ctypes.c_int, ctypes.c_void_p]
    libc.quotactl.restype = ctypes.c_int
    data = Dqblk()
    result = libc.quotactl(ctypes.c_int(0x800007 << 8).value, device.encode(), uid, ctypes.byref(data))
    if result != 0:
        require(ctypes.get_errno() == errno.ESRCH, 'kernel quota read failed')
        return dict(bhard=0, bsoft=0, ihard=0, isoft=0, curspace=0, curinodes=0)
    return {k: getattr(data, k) for k in ('bhard', 'bsoft', 'ihard', 'isoft', 'curspace', 'curinodes')}


# Runs under the OWN fixture UID. No root-owned writes or sparse payloads.
TENANT = r'''
import errno, os, pathlib, sys
root=pathlib.Path(sys.argv[1]); action=sys.argv[2]
assert root.resolve()==root and root.name==sys.argv[3] and root.parent==pathlib.Path('/srv/hosting-native/accounts')
assert os.geteuid()==int(sys.argv[4]) and os.geteuid()!=0
app=root/'app'
if action=='seed':
    (root/'public_html'/'index.html').write_text('ADMIN_BATCH03_OWN_STATIC_OK\n')
    (app/'recovery.txt').write_text('OWN recovery text\n')
    chunk=b'x'*(64*1024)
    for name in ('payload-a.bin','payload-b.bin'):
        with (app/name).open('xb') as f:
            for _ in range(96): f.write(chunk)
            f.flush(); os.fsync(f.fileno())
elif action=='deny':
    target=app/'allocation-denied.bin'; denied=False
    try:
        with target.open('xb') as f:
            f.write(b'z'*(64*1024)); f.flush(); os.fsync(f.fileno())
    except OSError as e:
        assert e.errno in (errno.EDQUOT,errno.ENOSPC)
        denied=True
    finally:
        target.unlink(missing_ok=True)
    assert denied
elif action=='trim':
    with (app/'payload-a.bin').open('r+b') as f:
        f.truncate(1024*1024); f.flush(); os.fsync(f.fileno())
else: raise AssertionError('unsupported fixture action')
'''



class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise Failure('unexpected user-browser redirect')


class Verifier:
    def __init__(self, h):
        self.h = h
        self.root_key = h.settings['BOOTSTRAP_API_KEY']
        self.sensitive = [h.settings[k] for k in ('BOOTSTRAP_API_KEY','DATABASE_URL') if h.settings.get(k)]
        self.username = 'ab03' + secrets.token_hex(8)
        self.hostname = self.username + '.example.test'
        self.account_attempted = False
        self.account_id = self.uid = self.device = None
        self.checks = []
        self.summary = {}
        self.cleanup_errors = []
        self.stage = 'preflight'
        self.started = dt.datetime.now(dt.timezone.utc).isoformat()
        self.basic = self.business = None
        self.last_password_login = 0.0
        self.jars = []
        self.initial_password = 'Initial!' + secrets.token_hex(24)
        self.sensitive.append(self.initial_password)
        self.initial_session = None

    def info(self, state):
        private_json(FIXTURE, dict(state=state, started_at=self.started, stage=self.stage,
            account_id=self.account_id, username=self.username, hostname=self.hostname,
            uid=self.uid, default_run_cleans_up=True, existing_packages_only=True,
            cleanup_errors=self.cleanup_errors))

    def safe(self, value):
        if isinstance(value, dict):
            require(not {'secret','secret_hash','password','password_hash','api_key','access_token'}.intersection(value),
                    'credential field in public response')
            for v in value.values():
                self.safe(v)
        elif isinstance(value, list):
            for v in value:
                self.safe(v)
        elif isinstance(value, str):
            require(not any(secret in value for secret in self.sensitive), 'credential in response')
        return value

    def api(self, method, path, body=None, expected=200, idem=None):
        old = self.h.key
        try:
            self.h.key = self.root_key
            return self.safe(self.h.api(method, path, body, expected, idem))
        finally:
            self.h.key = old

    def passed(self, label):
        self.checks.append(label)
        print('PASS ' + label, flush=True)

    def recover_account(self):
        if self.account_id is not None or not self.account_attempted:
            return
        page = 1
        while True:
            value = self.api('GET', query('/api/v1/hosting-accounts', q=self.username, status='all', page=page, per_page=100))
            for a in value['data']:
                if a['username'] == self.username and a['hostname'] == self.hostname:
                    require(self.account_id in (None, a['id']), 'ambiguous fixture account identity')
                    self.account_id = a['id']
            if page >= value['pagination']['total_pages']:
                return
            page += 1
            require(page < 100, 'fixture discovery bound exceeded')

    def account(self):
        require(self.account_id is not None, 'fixture account ID absent')
        a = self.api('GET', '/api/v1/hosting-accounts/' + quoted(self.account_id))
        require(a['username'] == self.username and a['hostname'] == self.hostname
                and a['id'] == self.account_id, 'fixture identity changed')
        return a

    def idle(self, timeout=180):
        deadline = time.monotonic() + timeout
        while True:
            jobs = self.api('GET', query('/api/v1/jobs', account_id=self.account_id))
            require(all(j['account_id'] == self.account_id for j in jobs['data']), 'job account filter mismatch')
            if not any(j['status'] in ('queued','running') for j in jobs['data']):
                return
            require(time.monotonic() < deadline, 'fixture job idle timeout')
            time.sleep(1)

    def mutate(self, action='', body=None, method='POST'):
        self.account()  # exact identity before EVERY account mutation
        self.idle()
        result = self.api(method, '/api/v1/hosting-accounts/' + quoted(self.account_id) + action,
                          body, 202, secrets.token_hex(16))
        require(result.get('account_id') == self.account_id, 'mutation returned another account')
        self.h.wait(result['job_id'])
        self.idle()
        return self.account()

    def native(self, action):
        require(self.uid is not None and self.uid > 0, 'fixture UID unavailable')
        require(self.account()['lifecycle'] == 'ready', 'fixture not ready for native file operation')
        own = ROOT / self.username
        require(not own.is_symlink() and own.resolve() == own
                and pwd.getpwnam('hp_' + self.username).pw_uid == self.uid, 'native fixture ownership mismatch')
        out = subprocess.run(['/usr/sbin/runuser', '-u', 'hp_' + self.username, '--',
            '/usr/bin/python3', '-c', TENANT, str(own), action, self.username, str(self.uid)],
            capture_output=True, text=True, timeout=40)
        require(out.returncode == 0, 'owned UID file operation failed')

    def website(self, expected=None, deleted=False, timeout=25):
        deadline = time.monotonic() + timeout
        while True:
            out = subprocess.run(['/usr/bin/curl', '--silent', '--show-error', '--noproxy', '*',
                '--max-time', '5', '--dump-header', '-', '--output', '/dev/null',
                '--write-out', '\n%{http_code}', '--header', 'Host: ' + self.hostname, 'http://127.0.0.1/'],
                capture_output=True, text=True, timeout=8)
            if out.returncode == 0:
                headers, _, code = out.stdout.rpartition('\n')
                fields = {line.split(':',1)[0].lower():line.split(':',1)[1].strip()
                          for line in headers.splitlines() if ':' in line}
                identity = fields.get('x-hosting-native-account')
                if deleted and identity != self.username:
                    return
                if not deleted and code == str(expected) and identity == self.username:
                    require(fields.get('x-hosting-native-state') == ('active' if expected == 200 else 'suspended'),
                            'native website state header mismatch')
                    return
            require(time.monotonic() < deadline, 'native fixture website state timeout')
            time.sleep(.5)

    def usage(self):
        return self.api('GET', '/api/v1/hosting-accounts/' + quoted(self.account_id) + '/usage')

    def files(self, suffix='', **params):
        return self.api('GET', query('/api/v1/hosting-accounts/' + quoted(self.account_id) + '/files' + suffix, **params))

    def terminate(self):
        self.account()
        self.idle()
        if self.account()['lifecycle'] != 'deleted':
            require(self.mutate(method='DELETE')['lifecycle'] == 'deleted', 'owned account termination failed')
        require(not (ROOT / self.username).exists(), 'native fixture directory remains')
        try:
            pwd.getpwnam('hp_' + self.username)
        except KeyError:
            pass
        else:
            raise Failure('native fixture UID remains')
        require(not pathlib.Path('/etc/nginx/conf.d/hosting-native-' + self.username + '.conf').exists(), 'fixture vhost remains')
        require(not pathlib.Path('/etc/systemd/system/hosting-native-' + self.username + '.slice').exists(), 'fixture slice remains')
        if self.uid is not None and self.device is not None:
            limits = kernel_quota(self.device, self.uid)
            require(all(limits[k] == 0 for k in ('bhard','bsoft','ihard','isoft')), 'terminated UID quota limits remain')
        self.website(deleted=True)
        self.summary['native_account_removed'] = True

    def verify_effective(self, plan, disk):
        a = self.account()
        require(a['plan_name'] == plan['name'] and a['plan_version'] == plan['version']
                and a['plan'] == plan, 'base package snapshot changed unexpectedly')
        u = self.usage()
        require(u['filesystem_quota'] is True and u['quota_scope'] == 'account_volume'
                and u['disk_limit_bytes'] == disk and u['applied_disk_limit_bytes'] == disk
                and u['plan_disk_limit_bytes'] == plan['disk_bytes']
                and u['inodes_limit'] == plan['inodes'], 'effective/base/applied quota sample mismatch')
        k = kernel_quota(self.device, self.uid)
        require(k['bhard'] == disk//1024 and k['ihard'] == plan['inodes'], 'actual kernel UID quota mismatch')

    def set_quota(self, disk, replay=False):
        self.idle()
        before = self.account()
        revision = before['quota_revision']
        path = '/api/v1/hosting-accounts/' + quoted(self.account_id) + '/quota'
        body = dict(expected_revision=revision, disk_bytes=disk)
        idem = secrets.token_hex(16)
        accepted = self.api('POST', path, body, 202, idem)
        require(accepted.get('account_id') == self.account_id and accepted.get('job_id'), 'quota acceptance identity mismatch')
        if replay:
            again = self.api('POST', path, body, 202, idem)
            require(again.get('job_id') == accepted['job_id'] and again.get('replayed') == 'true',
                    'quota replay changed job')
        self.h.wait(accepted['job_id'])
        self.idle()
        after = self.account()
        require(after['quota_revision'] == revision+1 and after['disk_quota_override_bytes'] == disk
                and after['plan'] == before['plan'] and after['plan_name'] == before['plan_name']
                and after['plan_version'] == before['plan_version'], 'quota mutation changed revision or package incorrectly')
        external = lambda a: {r for r in a['restrictions'] if r != 'disk_over_limit'}
        require(external(after) == external(before), 'quota mutation changed independent locks')
        self.verify_effective(before['plan'], disk if disk is not None else before['plan']['disk_bytes'])
        return after

    def wait_recovery(self):
        deadline = time.monotonic()+120
        while True:
            a = self.account()
            if a['lifecycle'] == 'ready' and a['restrictions'] == [] and not self.usage()['over_limit']:
                self.idle()
                self.website(200)
                return
            require(time.monotonic() < deadline, 'automatic quota recovery timeout')
            time.sleep(2)

    def browser(self, jar, method, path, body=None, expected=200):
        origin = 'https://127.0.0.1:2083'
        require(method == 'GET' or (method == 'POST' and path == '/api/v1/browser/password-login'),
                'unexpected tenant browser mutation')
        time.sleep(max(0, .65-(time.monotonic()-self.h.last)))
        self.h.last = time.monotonic()
        request = urllib.request.Request(origin+path, method=method,
            headers={'Content-Type':'application/json','Origin':origin,'Sec-Fetch-Site':'same-origin'},
            data=None if body is None else json.dumps(body).encode('utf-8'))
        jar.add_cookie_header(request)
        require(not request.has_header('Authorization'), 'tenant request unexpectedly contains bearer header')
        if method == 'GET':
            require(request.has_header('Cookie'), 'tenant session cookie missing from probe')
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(),
            urllib.request.HTTPSHandler(context=self.h.tls), urllib.request.HTTPCookieProcessor(jar))
        opener.addheaders = []
        try:
            with opener.open(request, timeout=50) as response:
                code, raw = response.status, response.read(1024*1024+1)
        except urllib.error.HTTPError as error:
            code, raw = error.code, error.read(16384)
        require(code == expected and len(raw) <= 1024*1024, 'unexpected tenant password/session HTTP result')
        try:
            value = json.loads(raw)
        except (ValueError, UnicodeError):
            raise Failure('tenant password/session reply is not JSON') from None
        return self.safe(value)

    def login(self, password, expected=200):
        # Existing password auth permits ten requests/minute/IP. Keep this suite
        # below that limit independently of the shared general request pacing.
        time.sleep(max(0, 7-(time.monotonic()-self.last_password_login)))
        self.last_password_login = time.monotonic()
        jar = http.cookiejar.CookieJar()
        self.jars.append(jar)
        payload = self.browser(jar, 'POST', '/api/v1/browser/password-login',
                               dict(username=self.username, password=password), expected)
        if expected != 200:
            require(not list(jar), 'rejected password login minted a session')
            return jar
        cookies = list(jar)
        require(payload.get('role') == 'user' and payload.get('hosting', {}).get('id') == self.account_id
                and isinstance(payload.get('csrf_token'),str) and re.fullmatch('[a-f0-9]{64}',payload['csrf_token'])
                and len(cookies) == 1, 'invalid tenant login payload')
        cookie = cookies[0]
        require(cookie.name == '__Host-hn_user' and cookie.secure and cookie.path == '/'
                and not cookie.domain_specified and cookie.has_nonstandard_attr('HttpOnly')
                and cookie.get_nonstandard_attr('SameSite') == 'Strict'
                and re.fullmatch('[a-f0-9]{64}',cookie.value), 'invalid tenant session cookie attributes')
        self.sensitive.append(cookie.value)
        require(self.browser(jar,'GET','/api/v1/me').get('hosting',{}).get('id') == self.account_id,
                'password session resolved to another account')
        return jar

    def passwords(self):
        self.stage = 'tenant initial panel password rotate/disable'
        self.account()
        path = '/api/v1/hosting-accounts/' + quoted(self.account_id) + '/panel-password'
        before = self.api('GET',path)
        require(before['enabled'] is True and before['revision'] == 1,
                'create-time panel credential must remain enabled at revision 1')
        require(self.initial_session is not None, 'create-time password session missing')
        first = self.initial_password
        second = 'Rotated!' + secrets.token_hex(24)
        self.sensitive.append(second)
        old = self.initial_session
        require(self.browser(old,'GET','/api/v1/me').get('hosting',{}).get('id') == self.account_id,
                'initial password session unavailable before rotation')
        rotated = self.api('POST',path,dict(expected_revision=1,password=second))
        require(rotated['enabled'] is True and rotated['revision'] == 2, 'panel credential rotation revision mismatch')
        self.browser(old,'GET','/api/v1/me',expected=401)
        self.login(first,401)
        fresh = self.login(second)
        self.passed('own tenant panel password rotation: old password/cookie 401, new password and cookie 200')
        disabled = self.api('DELETE',path,dict(expected_revision=2))
        require(disabled['enabled'] is False and disabled['revision'] == 3, 'panel credential disable revision mismatch')
        self.browser(fresh,'GET','/api/v1/browser/session',expected=401)
        self.browser(fresh,'GET','/api/v1/me',expected=401)
        self.login(second,401)
        metadata = self.api('GET',path)
        require(metadata['enabled'] is False and metadata['revision'] == 3, 'panel credential disable readback failed')
        self.summary['tenant_password_session_revocation'] = True
        self.passed('disabling own tenant password invalidates current session and rejects password login')

    def contact(self):
        self.stage = 'own contact optimistic update'
        self.idle()
        before = self.account()
        email = self.username + '-updated@example.invalid'
        body = dict(email=email,expected_email=before['email'])
        path = '/api/v1/hosting-accounts/' + quoted(self.account_id) + '/contact'
        idem = secrets.token_hex(16)
        value = self.api('PATCH',path,body,200,idem)
        require(value == dict(account_id=self.account_id,email=email)
                and self.api('PATCH',path,body,200,idem) == value, 'contact update/replay mismatch')
        after = self.account()
        require(after['email'] == email and {k:v for k,v in after.items() if k!='email'} ==
                {k:v for k,v in before.items() if k!='email'}, 'contact update changed unrelated account metadata')
        stale = self.api('PATCH',path,dict(email=before['email'],expected_email=before['email']),409)
        require(stale.get('code') == 'contact_conflict' and self.account()['email'] == email,
                'stale contact compare-and-set changed account')
        self.passed('own contact update uses expected email, replays exactly and rejects stale comparison')

    def run(self):
        self.stage = 'migration 4/native preflight'
        catalog = self.api('GET','/api/v1/plans')
        require(catalog.get('enforcement',{}).get('disk_quota') is True, 'native quota capability required')
        plans = {p['name']:p for p in catalog['data']}
        require('basic' in plans and 'business' in plans and plans['basic']['active'] and plans['business']['active'],
                'existing active basic/business packages required')
        require(plans['basic']['disk_bytes'] == 128*MIB, 'basic package must provide expected 128 MiB baseline')
        marker = ROOT/'.hosting-native-quota-volume'
        require(marker.is_file() and not marker.is_symlink(), 'native quota volume marker missing')
        for line in pathlib.Path('/proc/self/mountinfo').read_text().splitlines():
            left,sep,right = line.partition(' - ')
            if sep and left.split()[4] == str(ROOT):
                require(right.split()[0] == 'ext4', 'native ext4 quota mount required')
                self.device = right.split()[1]
                break
        require(self.device is not None, 'native quota mount missing')
        self.account_attempted = True
        self.info('creating')
        body = dict(username=self.username,hostname=self.hostname,email='batch03@example.invalid',
                    plan_name='basic',password=self.initial_password)
        accepted = self.api('POST','/api/v1/hosting-accounts',body,202,secrets.token_hex(16))
        self.account_id = accepted['account_id']
        self.info('provisioning')
        initial = self.api('GET','/api/v1/hosting-accounts/'+quoted(self.account_id)+'/panel-password')
        require(initial['enabled'] is True and initial['revision'] == 1,
                'accepted create lacks its initial revision 1 panel credential')
        self.h.wait(accepted['job_id'])
        self.idle()
        a = self.account()
        require(a['runtime'] == 'static' and a['lifecycle'] == 'ready' and not a['restrictions']
                and a.get('quota_revision') == 0 and a.get('disk_quota_override_bytes','missing') is None,
                'new static fixture or migration 4 quota metadata invalid')
        self.basic = a['plan']
        self.business = {k:plans['business'][k] for k in self.basic}
        user = pwd.getpwnam('hp_'+self.username)
        self.uid = user.pw_uid
        require(self.uid >= 1000 and user.pw_dir == str(ROOT/self.username), 'owned native UID/home mismatch')
        self.info('ready')
        self.verify_effective(self.basic,128*MIB)
        self.stage = 'initial panel credential created atomically with hosting'
        job = self.api('GET','/api/v1/jobs/'+quoted(accepted['job_id']))
        require(job.get('account_id') == self.account_id and job.get('status') == 'succeeded',
                'initial hosting job identity or completion mismatch')
        credential = self.api('GET','/api/v1/hosting-accounts/'+quoted(self.account_id)+'/panel-password')
        require(credential['enabled'] is True and credential['revision'] == 1,
                'create-time panel credential missing or not revision 1')
        self.initial_session = self.login(self.initial_password)
        self.summary['create_time_panel_password_login'] = True
        self.passed('optional create password provisions revision 1 atomically; tenant password login succeeds after native job')
        self.contact()
        self.stage = 'quota override/replay/stale revision'
        self.native('seed')
        require(self.usage()['disk_used_bytes'] > 9*MIB and not self.usage()['over_limit'], 'owned UID payload did not exceed 9 MiB')
        self.website(200)
        a = self.set_quota(9*MIB,replay=True)
        require('disk_over_limit' in a['restrictions'] and self.usage()['over_limit'], 'override did not enforce over-limit')
        self.website(503)
        self.native('deny')
        ep = '/api/v1/hosting-accounts/'+quoted(self.account_id)+'/quota'
        stale = self.api('POST',ep,dict(expected_revision=0,disk_bytes=None),409)
        require(stale.get('code') == 'revision_conflict' and self.account()['quota_revision'] == 1,
                'stale quota update changed revision')
        self.api('POST',ep,dict(expected_revision=1),400)
        self.passed('9 MiB override preserves package; actual kernel limit and HTTP 503, exact replay and stale 409 verified')

        self.stage = 'over-limit file recovery and automatic native restore'
        self.idle()
        listing = self.files(area='app')['data']
        require({'payload-a.bin','payload-b.bin','recovery.txt'} <= {e['name'] for e in listing}, 'over-limit listing failed')
        read = self.files('/content',area='app',path='recovery.txt')
        require(base64.b64decode(read['content_base64'],validate=True) == b'OWN recovery text\n', 'over-limit viewing failed')
        write = dict(area='app',path='recovery.txt',content_base64='',expected_sha256=read['sha256'])
        edited = self.api('PUT','/api/v1/hosting-accounts/'+quoted(self.account_id)+'/files/content',write)
        require(edited.get('sha256') == hashlib.sha256(b'').hexdigest()
                and self.files('/content',area='app',path='recovery.txt')['size'] == 0, 'over-limit shrinking edit failed')
        entry = next(e for e in self.files(area='app')['data'] if e['name']=='recovery.txt')
        result = self.api('DELETE',query('/api/v1/hosting-accounts/'+quoted(self.account_id)+'/files',
                          area='app',path='recovery.txt',expected_version=entry['version']))
        require(result.get('status') == 'deleted' and self.usage()['over_limit'], 'over-limit file deletion failed')
        self.native('trim')
        self.wait_recovery()  # no explicit reconcile: exercise the background sweep
        self.verify_effective(self.basic,9*MIB)
        self.summary['automatic_quota_recovery'] = True
        self.passed('over-limit file viewing/shrinking edit/delete work; owned UID trim triggers automatic HTTP 200 recovery')

        self.stage = 'quota reset/plan change preserve independent locks'
        self.mutate('/suspend',dict(reason='billing_suspended'))
        self.mutate('/suspend',dict(reason='admin_suspended'))
        self.website(503)
        reset = self.set_quota(None)
        require(reset['disk_quota_override_bytes'] is None and reset['quota_revision'] == 2
                and set(reset['restrictions']) == {'billing_suspended','admin_suspended'}, 'null reset cleared independent locks')
        self.website(503)
        override = self.set_quota(9*MIB)
        require(override['quota_revision'] == 3, 'second override revision mismatch')
        changed = self.mutate('/change-plan',dict(plan_name='business'))
        require(changed['disk_quota_override_bytes'] is None and changed['quota_revision'] == 4
                and changed['plan'] == self.business
                and set(changed['restrictions']) == {'billing_suspended','admin_suspended'},
                'package change did not clear override/advance revision/preserve locks')
        self.verify_effective(self.business,self.business['disk_bytes'])
        self.api('POST',ep,dict(expected_revision=3,disk_bytes=9*MIB),409)
        self.website(503)
        a = self.mutate('/unsuspend',dict(reason='billing_suspended'))
        require(a['restrictions'] == ['admin_suspended'], 'billing unlock cleared admin lock')
        self.website(503)
        a = self.mutate('/unsuspend',dict(reason='admin_suspended'))
        require(not a['restrictions'], 'final unlock failed')
        self.website(200)
        self.passed('null restores base 128 MiB; business clears override and bumps revision while preserving billing/admin locks')
        self.passwords()
        # No plan mutations are ever issued; ensure the shared packages remained identical.
        latest = {p['name']:p for p in self.api('GET','/api/v1/plans')['data']}
        require(latest.get('basic') == plans['basic'] and latest.get('business') == plans['business'],
                'existing package catalog changed during verification')
        self.summary['existing_packages_unchanged'] = True

    def cleanup(self):
        self.stage = 'owned fixture cleanup'
        try:
            self.recover_account()
            if self.account_id is not None:
                self.terminate()
        except Exception:
            self.cleanup_errors.append('owned account native termination')
        for jar in self.jars:
            jar.clear()
        self.initial_session = self.initial_password = None
        self.summary['cleanup_errors'] = len(self.cleanup_errors)
        self.info('cleanup_failed' if self.cleanup_errors else 'cleaned')
        if not self.cleanup_errors:
            self.passed('own native account/UID/vhost/slice/quota removed; tenant credentials disabled; no packages created')


def main():
    evidence = dict(success=False,checks=[],summary={},failure_stage=None)
    failed = False
    verifier = None
    try:
        verifier = Verifier(load_helper())
        try:
            verifier.run()
        except BaseException:
            failed = True
            evidence['failure_stage'] = verifier.stage
        finally:
            verifier.cleanup()
        evidence.update(checks=verifier.checks,summary=verifier.summary)
        failed = failed or bool(verifier.cleanup_errors)
        if verifier.cleanup_errors and evidence['failure_stage'] is None:
            evidence['failure_stage'] = 'owned fixture cleanup'
        evidence['success'] = not failed
    except BaseException:
        failed = True
        evidence['failure_stage'] = evidence['failure_stage'] or 'helper initialization or cleanup'
    evidence['completed_at'] = dt.datetime.now(dt.timezone.utc).isoformat()
    try:
        private_json(RESULT,evidence)
    except Exception:
        print('FAIL private batch03 evidence write failed',flush=True)
        return 1
    print(('FAIL' if failed else 'PASS')+' admin batch03 native verifier; evidence: '+str(RESULT),flush=True)
    return int(failed)


if __name__ == '__main__':
    sys.exit(main())
