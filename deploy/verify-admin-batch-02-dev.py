#!/usr/bin/env python3
"""Native admin batch02 fixture; run as root only AFTER the parent deploys.

Creates three private plans and one static hosting. Exercises quota downgrade,
file recovery, independent suspension, and guarded plan deletion. Finally removes
native hosting through its job, archives both used packages, and deletes only the
never-assigned package. Deleted hosting rows retain plan_name: the final package
therefore remains referenced and cannot be truly deleted (plan_in_use 409).
No SQL writes, service commands, reseller fixtures or shared config edits.
"""
import base64
import ctypes
import datetime as dt
import errno
import hashlib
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

MIB = 1024 * 1024
ROOT = pathlib.Path('/srv/hosting-native/accounts')
LOCAL = pathlib.Path('/opt/hosting-native/.local')
RESULT = LOCAL / 'admin-batch-02-native-result.json'
FIXTURE = LOCAL / 'admin-batch-02-fixture-rootonly.json'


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
    spec = importlib.util.spec_from_file_location('batch02_helpers', path)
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
    (root/'public_html'/'index.html').write_text('ADMIN_BATCH02_OWN_STATIC_OK\n')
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


class Verifier:
    def __init__(self, h):
        self.h = h
        self.root_key = h.settings['BOOTSTRAP_API_KEY']
        self.sensitive = [h.settings[k] for k in ('BOOTSTRAP_API_KEY', 'DATABASE_URL') if h.settings.get(k)]
        suffix = secrets.token_hex(8)
        self.username = 'ab02' + suffix
        self.hostname = self.username + '.example.test'
        self.names = {kind: 'ab02_' + suffix + '_' + kind for kind in ('large', 'small', 'unused')}
        self.attempted_plans = set()
        self.account_attempted = False
        self.account_id = None
        self.uid = None
        self.device = None
        self.stage = 'preflight'
        self.checks = []
        self.summary = {}
        self.cleanup_errors = []
        self.archived_plans = set()
        self.started = dt.datetime.now(dt.timezone.utc).isoformat()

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

    def info(self, state):
        # Metadata only, private 0600; default run has no pause or live fixture left.
        private_json(FIXTURE, dict(state=state, started_at=self.started, stage=self.stage,
            account_id=self.account_id, username=self.username, hostname=self.hostname,
            plans=self.names, uid=self.uid, default_run_cleans_up=True,
            used_packages_cleanup_strategy='archive', cleanup_errors=self.cleanup_errors))

    def catalog(self):
        out = self.api('GET', '/api/v1/plans')
        require(isinstance(out.get('data'), list), 'invalid plan catalog')
        return out

    def own_plan(self, kind):
        name = self.names[kind]
        require(name in self.attempted_plans, 'unowned plan access')
        matches = [p for p in self.catalog()['data'] if p['name'] == name]
        require(len(matches) <= 1, 'duplicate fixture plan')
        return matches[0] if matches else None

    def plan_create(self, kind, **overrides):
        name = self.names[kind]
        self.attempted_plans.add(name)
        self.info('creating')
        body = dict(name=name, cpu_percent=100, memory_bytes=128*MIB,
                    tasks_max=64, disk_bytes=9*MIB, inodes=64)
        body.update(overrides)
        idem = secrets.token_hex(16)
        first = self.api('POST', '/api/v1/plans', body, 201, idem)
        require(first == self.api('POST', '/api/v1/plans', body, 201, idem), 'plan create replay mismatch')
        p = first.get('plan', {})
        require(p.get('version') == 1 and p.get('active') is True and all(p.get(k) == v for k,v in body.items()),
                'plan create metadata mismatch')
        return p

    def delete_plan(self, kind, expected=200, body=None, idem=None):
        p = self.own_plan(kind)
        name = self.names[kind]
        require(p is not None or body is not None, 'owned plan absent before delete')
        if body is None:
            body = dict(expected_version=p['version'], confirm_name=name)
        return self.api('DELETE', '/api/v1/plans/' + quoted(name), body, expected, idem)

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

    def verify_limits(self, plan):
        a = self.account()
        require(a['plan_name'] == plan['name'] and a['plan_version'] == plan['version']
                and all(a['plan'][k] == plan[k] for k in ('name','version','cpu_percent','memory_bytes','tasks_max','disk_bytes','inodes')),
                'account plan pin mismatch')
        sample = self.usage()
        require(sample['filesystem_quota'] is True and sample['plan_disk_limit_bytes'] == plan['disk_bytes']
                and sample['disk_limit_bytes'] == plan['disk_bytes']
                and sample['inodes_limit'] == plan['inodes'], 'actual quota sample mismatch')
        native = kernel_quota(self.device, self.uid)
        require(native['bhard'] == plan['disk_bytes']//1024 and native['ihard'] == plan['inodes'],
                'kernel UID quota mismatch')
        out = subprocess.run(['/usr/bin/systemctl', 'show', 'hosting-native-' + self.username + '.slice',
                '--property=MemoryMax,TasksMax,CPUQuotaPerSecUSec'], capture_output=True, text=True, timeout=10)
        require(out.returncode == 0, 'fixture slice read failed')
        fields = dict(line.split('=',1) for line in out.stdout.splitlines() if '=' in line)
        require(fields.get('MemoryMax') == str(plan['memory_bytes']) and fields.get('TasksMax') == str(plan['tasks_max']),
                'native slice limits mismatch')
        # CPUQuotaPerSecUSec is formatted as a duration (100%=1s, 200%=2s).
        require(fields.get('CPUQuotaPerSecUSec') == ('1s' if plan['cpu_percent'] == 100 else '2s'),
                'native slice CPU quota mismatch')

    def files(self, suffix='', **params):
        return self.api('GET', query('/api/v1/hosting-accounts/' + quoted(self.account_id) + '/files' + suffix, **params))

    def wait_recovery(self):
        deadline = time.monotonic() + 120
        while True:
            a = self.account()
            if a['lifecycle'] == 'ready' and a['restrictions'] == [] and not self.usage()['over_limit']:
                self.idle()
                self.website(200)
                return
            require(time.monotonic() < deadline, 'automatic quota recovery timeout')
            time.sleep(2)

    def run(self):
        self.stage = 'preflight and private plans'
        catalog = self.catalog()
        require(len(catalog['data']) <= 197, 'catalog lacks room for three private fixture plans')
        require(catalog.get('enforcement', {}).get('disk_quota') is True, 'native filesystem quota capability required')
        marker = ROOT / '.hosting-native-quota-volume'
        require(marker.is_file() and not marker.is_symlink(), 'quota volume marker missing')
        for line in pathlib.Path('/proc/self/mountinfo').read_text().splitlines():
            left, sep, right = line.partition(' - ')
            if sep and left.split()[4] == str(ROOT):
                require(right.split()[0] == 'ext4', 'ext4 quota mount required')
                self.device = right.split()[1]
                break
        require(self.device is not None, 'native account quota mount missing')
        small = self.plan_create('small')
        large = self.plan_create('large', cpu_percent=200, memory_bytes=256*MIB,
                                 tasks_max=128, disk_bytes=32*MIB, inodes=4096)
        unused = self.plan_create('unused')
        self.passed('three private packages created with replay; small package is 9 MiB/100%/128 MiB/64 inodes')

        self.stage = 'unreferenced package true delete validation'
        path = '/api/v1/plans/' + quoted(unused['name'])
        publish = {k:unused[k] for k in ('cpu_percent','memory_bytes','tasks_max','disk_bytes','inodes')}
        publish.update(expected_version=1, disk_bytes=10*MIB)
        unused = self.api('POST', path + '/versions', publish, 201)['plan']
        require(unused['version'] == 2, 'unused plan publish failed')
        self.delete_plan('unused', 400, dict(expected_version=2, confirm_name='wrong'))
        self.delete_plan('unused', 400, dict(expected_version=0, confirm_name=unused['name']))
        stale = self.delete_plan('unused', 409, dict(expected_version=1, confirm_name=unused['name']))
        require(stale.get('code') == 'version_conflict', 'plan stale version error mismatch')
        body = dict(expected_version=2, confirm_name=unused['name'])
        idem = secrets.token_hex(16)
        result = self.delete_plan('unused', body=body, idem=idem)
        require(result == dict(name=unused['name'], version=2, deleted=True), 'true plan delete result mismatch')
        require(self.delete_plan('unused', body=body, idem=idem) == result, 'true plan delete replay mismatch')
        require(self.own_plan('unused') is None, 'deleted unused package still listed')
        self.api('DELETE', path, body, 404)
        recreate = {k:unused[k] for k in ('name','cpu_percent','memory_bytes','tasks_max','disk_bytes','inodes')}
        self.api('POST', '/api/v1/plans', recreate, 409)
        self.passed('unused package true delete, exact replay, bad confirmation 400 and stale-version 409')

        self.stage = 'own static account provisioning'
        self.account_attempted = True
        self.info('creating')
        create = dict(username=self.username, hostname=self.hostname, email='batch02@example.invalid', plan_name=large['name'])
        idem = secrets.token_hex(16)
        accepted = self.api('POST', '/api/v1/hosting-accounts', create, 202, idem)
        self.account_id = accepted['account_id']
        self.info('provisioning')
        require(self.api('POST', '/api/v1/hosting-accounts', create, 202, idem)['job_id'] == accepted['job_id'],
                'account create replay mismatch')
        self.h.wait(accepted['job_id'])
        self.idle()
        account = self.account()
        require(account['runtime'] == 'static' and account['lifecycle'] == 'ready' and not account['restrictions'],
                'static account provision failed')
        user = pwd.getpwnam('hp_' + self.username)
        self.uid = user.pw_uid
        require(user.pw_dir == str(ROOT / self.username) and self.uid >= 1000, 'native fixture UID/home mismatch')
        self.info('ready')
        self.verify_limits(large)
        self.native('seed')
        self.website(200)
        before = self.usage()
        require(before['disk_used_bytes'] > 9*MIB and not before['over_limit'], 'native payload did not exceed small plan')
        self.passed('own static hosting provisioned; real UID allocated 12 MiB under larger kernel quota')
        # This active assignment MUST block deletion.
        denied = self.delete_plan('large', 409)
        require(denied.get('code') == 'plan_in_use', 'assigned plan deletion did not return plan_in_use')

        self.stage = 'quota downgrade and recovery file access'
        state = self.mutate('/change-plan', dict(plan_name=small['name']))
        require('disk_over_limit' in state['restrictions'] and self.usage()['over_limit'], 'downgrade did not enforce over-limit')
        self.verify_limits(small)
        self.website(503)
        self.native('deny')
        self.idle()
        listing = self.files(area='app')['data']
        require({'payload-a.bin','payload-b.bin','recovery.txt'} <= {e['name'] for e in listing}, 'over-quota listing denied')
        read = self.files('/content', area='app', path='recovery.txt')
        require(base64.b64decode(read['content_base64'], validate=True) == b'OWN recovery text\n', 'over-quota file read failed')
        # Empty replacement needs an inode but no new data blocks; never claim
        # arbitrary nonempty writes can bypass the kernel's hard byte quota.
        write = dict(area='app', path='recovery.txt', content_base64='', expected_sha256=read['sha256'])
        result = self.api('PUT', '/api/v1/hosting-accounts/' + quoted(self.account_id) + '/files/content', write)
        require(result.get('sha256') == hashlib.sha256(b'').hexdigest() and result.get('size') == 0, 'over-quota shrinking edit failed')
        require(self.files('/content', area='app', path='recovery.txt')['size'] == 0, 'shrinking edit readback failed')
        entry = next(e for e in self.files(area='app')['data'] if e['name'] == 'recovery.txt')
        deleted = self.api('DELETE', query('/api/v1/hosting-accounts/' + quoted(self.account_id) + '/files',
                           area='app', path='recovery.txt', expected_version=entry['version']))
        require(deleted.get('status') == 'deleted' and self.usage()['over_limit'], 'over-quota file delete did not work')
        self.passed('downgrade enforces actual quota and HTTP 503; file viewing, shrinking edit and delete remain available')
        self.native('trim')
        # Do NOT POST reconcile: recovery must come from the background quota sweep.
        self.wait_recovery()
        self.verify_limits(small)
        self.summary['automatic_quota_recovery'] = True
        self.passed('owned UID trim drops usage below 9 MiB; background reconciliation restores native HTTP 200')

        self.stage = 'independent admin and billing suspension'
        self.mutate('/suspend', dict(reason='billing_suspended'))
        state = self.mutate('/suspend', dict(reason='admin_suspended'))
        require(set(state['restrictions']) == {'billing_suspended','admin_suspended'}, 'independent suspension reasons missing')
        self.website(503)
        state = self.mutate('/unsuspend', dict(reason='billing_suspended'))
        require(state['restrictions'] == ['admin_suspended'], 'billing unsuspend cleared admin suspension')
        self.website(503)
        state = self.mutate('/unsuspend', dict(reason='admin_suspended'))
        require(state['restrictions'] == [], 'final unsuspend failed')
        self.website(200)
        self.passed('billing/admin suspension reasons compose; clearing one preserves the other and native HTTP 503')
        self.stage = 'terminate owned hosting and retained plan reference'
        self.terminate()
        retained = self.delete_plan('small', 409)
        require(retained.get('code') == 'plan_in_use', 'retained deleted-account FK did not block plan deletion')
        self.summary['retained_deleted_account_blocks_package_delete'] = True
        self.passed('native hosting terminated; retained deleted-account reference rejects package delete with plan_in_use 409')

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

    def cleanup(self):
        self.stage = 'fixture cleanup'
        try:
            self.recover_account()
            if self.account_id is not None:
                self.terminate()
        except Exception:
            self.cleanup_errors.append('owned account termination')
        # Never move the account onto basic or delete historical used packages.
        for kind in ('small','large'):
            if self.names[kind] not in self.attempted_plans:
                continue
            try:
                p = self.own_plan(kind)
                if p is not None and p['active']:
                    self.api('PATCH', '/api/v1/plans/' + quoted(p['name']),
                             dict(expected_version=p['version'], active=False))
                p = self.own_plan(kind)
                require(p is None or p['active'] is False, 'used fixture plan not archived')
                if p is not None:
                    self.archived_plans.add(kind)
            except Exception:
                self.cleanup_errors.append('used fixture package archive')
        if self.names['unused'] in self.attempted_plans:
            try:
                p = self.own_plan('unused')
                if p is not None:
                    self.delete_plan('unused')
                require(self.own_plan('unused') is None, 'unreferenced fixture package remains')
            except Exception:
                self.cleanup_errors.append('unreferenced fixture package deletion')
        self.summary['cleanup_errors'] = len(self.cleanup_errors)
        self.summary['used_packages_archived'] = len(self.archived_plans)
        self.summary['used_packages_retired_not_deleted'] = len(self.archived_plans) == 2
        self.info('cleanup_failed' if self.cleanup_errors else 'cleaned')
        if not self.cleanup_errors:
            self.passed('owned native account removed; both used packages archived; only never-assigned package truly deleted')


def main():
    evidence = dict(success=False, checks=[], summary={}, failure_stage=None)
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
        evidence.update(checks=verifier.checks, summary=verifier.summary)
        failed = failed or bool(verifier.cleanup_errors)
        if verifier.cleanup_errors and evidence['failure_stage'] is None:
            evidence['failure_stage'] = 'fixture cleanup'
        evidence['success'] = not failed
    except BaseException:
        failed = True
        evidence['failure_stage'] = evidence['failure_stage'] or 'helper initialization or cleanup'
    evidence['completed_at'] = dt.datetime.now(dt.timezone.utc).isoformat()
    try:
        private_json(RESULT, evidence)
    except Exception:
        print('FAIL private batch02 evidence write failed', flush=True)
        return 1
    print(('FAIL' if failed else 'PASS') + ' admin batch02 native verifier; evidence: ' + str(RESULT), flush=True)
    return int(failed)


if __name__ == '__main__':
    sys.exit(main())
