#!/usr/bin/env python3
"""Root-only, native admin batch smoke test; no account/service/config mutations.

Run after deploying the parent batch. Imports the sibling database-users helper
without calling its run/cleanup functions. Only randomly named API token fixtures
are mutated. A secret-free evidence file is written even when a check fails.
"""
import csv
import datetime as dt
import importlib.util
import io
import json
import os
import pathlib
import re
import secrets
import sys
import time
import urllib.error
import urllib.parse
import urllib.request


class VerificationFailure(Exception):
    """Messages are fixed labels, never server response bodies or credentials."""


def require(condition, label):
    if not condition:
        raise VerificationFailure(label)


def load_helper():
    require(hasattr(os, 'geteuid') and os.geteuid() == 0, 'run as root on the development node')
    source = pathlib.Path(__file__).resolve().with_name('verify-database-users-dev.py')
    require(source.is_file(), 'sibling database-users helper missing')
    spec = importlib.util.spec_from_file_location('admin_batch_native_helpers', source)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    require(module.key == module.settings['BOOTSTRAP_API_KEY'], 'helper bootstrap settings mismatch')
    return module


def query(path, **params):
    return path + '?' + urllib.parse.urlencode(params)


def timestamp(value):
    require(isinstance(value, str) and bool(re.fullmatch(
        r'\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2})', value)),
        'invalid API timestamp')
    try:
        return dt.datetime.fromisoformat(value.replace('Z', '+00:00'))
    except ValueError:
        raise VerificationFailure('invalid API calendar timestamp') from None


class Verifier:
    def __init__(self, helper):
        self.h = helper
        self.root = helper.settings['BOOTSTRAP_API_KEY']
        self.sensitive = [helper.settings[k] for k in ('BOOTSTRAP_API_KEY', 'DATABASE_URL') if helper.settings.get(k)]
        self.prefix = 'admin-batch-01-' + secrets.token_hex(12)
        self.attempted_names = set()
        self.owned_ids = set()
        self.checks = []
        self.summary = {}
        self.cleanup_errors = 0
        self.stage = 'initialization'

    def safe_json(self, value):
        forbidden = {'secret', 'secret_hash', 'password', 'password_hash', 'authorization',
                     'access_token', 'refresh_token', 'api_key', 'bootstrap_api_key', 'database_url'}
        def visit(item):
            if isinstance(item, dict):
                require(not any(str(k).lower() in forbidden for k in item), 'secret field in public JSON')
                for child in item.values():
                    visit(child)
            elif isinstance(item, list):
                for child in item:
                    visit(child)
            elif isinstance(item, str):
                require(not any(secret in item for secret in self.sensitive), 'credential in public JSON')
        visit(value)
        return value

    def api(self, method, path, body=None, expected=200, token=None):
        # h.api supplies the incumbent TLS, pacing and status checks. Restore the
        # root credential even after failures; no fixture token enters settings.
        previous = self.h.key
        try:
            self.h.key = self.root if token is None else token
            return self.safe_json(self.h.api(method, path, body, expected))
        finally:
            self.h.key = previous

    def raw(self, method, path, expected=200):
        # h.api unconditionally json.loads even for 204 and text/csv.
        time.sleep(max(0, .65 - (time.monotonic() - self.h.last)))
        self.h.last = time.monotonic()
        headers = {'Authorization': 'Bearer ' + self.root}
        if method != 'GET':
            headers['Idempotency-Key'] = secrets.token_hex(12)
        request = urllib.request.Request('https://127.0.0.1:2087' + path, method=method, headers=headers)
        try:
            with urllib.request.urlopen(request, context=self.h.tls, timeout=50) as response:
                code, raw, headers = response.status, response.read(8 * 1024 * 1024 + 1), response.headers
        except urllib.error.HTTPError as error:
            code, raw, headers = error.code, error.read(16384), error.headers
        require(code == expected, 'unexpected raw HTTP status')
        require(len(raw) <= 8 * 1024 * 1024, 'raw response exceeds byte limit')
        if expected == 204:
            require(not raw, 'revoke returned an unexpected body')
        return raw, headers

    def passed(self, label):
        self.checks.append(label)
        print('PASS ' + label, flush=True)

    def pagination(self, value, page=1, per_page=25):
        require(isinstance(value, dict) and isinstance(value.get('data'), list)
                and isinstance(value.get('pagination'), dict), 'invalid paginated envelope')
        p = value['pagination']
        require(all(type(p.get(k)) is int for k in ('page', 'per_page', 'total', 'total_pages')),
                'invalid pagination types')
        require(p['page'] == page and p['per_page'] == per_page and p['total'] >= 0
                and p['total_pages'] == (p['total'] + per_page - 1) // per_page,
                'pagination does not match request')
        require(len(value['data']) == min(per_page, max(0, p['total'] - (page - 1) * per_page)),
                'pagination row count mismatch')
        return value['data']

    def metadata(self, value):
        fields = {'id', 'name', 'scopes', 'cidrs', 'account_id', 'expires_at', 'revoked_at',
                  'created_at', 'status', 'version'}
        require(isinstance(value, dict) and set(value) == fields, 'invalid token metadata fields')
        require(isinstance(value['id'], str) and value['id'].startswith('key_'), 'reserved token in metadata')
        require(isinstance(value['version'], str) and re.fullmatch('[a-f0-9]{64}', value['version']),
                'invalid metadata version')
        require(isinstance(value['name'], str) and 0 < len(value['name'].encode('utf-8')) <= 100,
                'invalid token name')
        require(isinstance(value['scopes'], list) and 1 <= len(value['scopes']) <= 20
                and len(set(value['scopes'])) == len(value['scopes']), 'invalid token scope list')
        require(isinstance(value['cidrs'], list) and 1 <= len(value['cidrs']) <= 32, 'invalid token CIDR list')
        timestamp(value['created_at'])
        for field in ('expires_at', 'revoked_at'):
            if value[field] is not None:
                timestamp(value[field])
        require(value['status'] in ('active', 'expired', 'revoked'), 'invalid token lifecycle')
        require((value['revoked_at'] is not None) == (value['status'] == 'revoked'), 'revocation status mismatch')
        return value

    def own_listing(self):
        rows = []
        page = 1
        while True:
            value = self.api('GET', query('/api/v1/admin/api-keys', q=self.prefix,
                                         status='all', page=page, per_page=100))
            rows.extend(self.pagination(value, page, 100))
            if page >= value['pagination']['total_pages']:
                return rows
            page += 1
            require(page <= 100, 'fixture discovery exceeded safety bound')

    def read_token(self, kid):
        matches = [self.metadata(row) for row in self.own_listing() if row['id'] == kid]
        require(len(matches) == 1, 'own token metadata missing or duplicated')
        return matches[0]

    def create_token(self):
        name = self.prefix + '-fixture'
        self.attempted_names.add(name)  # before sending: cleanup handles ambiguous creates
        previous = self.h.key
        try:
            self.h.key = self.root
            value = self.h.api('POST', '/api/v1/api-keys', {
                'name': name, 'scopes': ['hosting.read', 'server.read'],
                'cidrs': ['127.0.0.1/32'], 'expires_at': None}, 201)
        finally:
            self.h.key = previous
        if isinstance(value, dict) and isinstance(value.get('id'), str) and value['id'].startswith('key_'):
            self.owned_ids.add(value['id'])
        require(isinstance(value, dict) and set(value) == {'id', 'secret'}
                and isinstance(value['secret'], str) and re.fullmatch('[a-f0-9]{64}', value['secret'])
                and value['id'] in self.owned_ids, 'invalid fixture creation response')
        self.sensitive.append(value['secret'])
        return value['id'], value['secret']

    def update(self, key, **changes):
        require(key['id'] in self.owned_ids, 'refusing to edit an unowned token')
        body = {k: key[k] for k in ('name', 'scopes', 'cidrs', 'expires_at')}
        body.update(changes)
        body['expected_version'] = key['version']
        value = self.metadata(self.api('PATCH', '/api/v1/admin/api-keys/' + urllib.parse.quote(key['id'], safe=''), body))
        require(value['id'] == key['id'] and value['account_id'] == key['account_id']
                and value['created_at'] == key['created_at'], 'immutable token metadata changed')
        require(all(value[k] == body[k] for k in ('name', 'scopes', 'cidrs', 'expires_at')),
                'token update readback mismatch')
        require(value['version'] != key['version'], 'changed metadata retained old version')
        require(self.read_token(key['id']) == value, 'list and update metadata disagree')
        return value

    def tokens(self):
        self.stage = 'API token lifecycle'
        baseline = self.api('GET', '/api/v1/admin/api-keys?per_page=25&page=1&status=all')
        for row in self.pagination(baseline):
            self.metadata(row)
        self.api('GET', '/api/v1/admin/api-keys?per_page=101', expected=400)
        kid, token = self.create_token()
        key = self.read_token(kid)
        require(key['account_id'] is None and key['status'] == 'active', 'fixture is not global and active')
        self.api('GET', '/api/v1/me', token=token)
        self.api('GET', '/api/v1/admin/jobs?per_page=1', token=token)
        original = key
        key = self.update(key, name=self.prefix + '-edited')
        self.attempted_names.add(key['name'])
        stale = {k: original[k] for k in ('name', 'scopes', 'cidrs', 'expires_at')}
        stale['expected_version'] = original['version']
        self.api('PATCH', '/api/v1/admin/api-keys/' + kid, stale, 409)
        require(self.read_token(kid) == key, 'stale request changed token')
        self.passed('token metadata excludes secrets; edit readback and stale-version 409')
        key = self.update(key, scopes=['hosting.read'])
        self.api('GET', '/api/v1/me', token=token)
        self.api('GET', '/api/v1/admin/jobs?per_page=1', expected=403, token=token)
        self.api('GET', '/api/v1/admin/diagnostics/processes', expected=403, token=token)
        self.api('GET', '/api/v1/admin/api-keys', expected=403, token=token)
        key = self.update(key, cidrs=['192.0.2.0/24'])
        self.api('GET', '/api/v1/me', expected=403, token=token)
        key = self.update(key, cidrs=['127.0.0.1/32'])
        self.api('GET', '/api/v1/me', token=token)
        self.passed('live scope reduction and CIDR denial affect subsequent authenticated requests')
        expiry = dt.datetime.now(dt.timezone.utc) + dt.timedelta(seconds=5)
        # Whole seconds avoid harmless RFC3339 formatting differences in readback.
        expiry = expiry.replace(microsecond=0)
        key = self.update(key, expires_at=expiry.isoformat().replace('+00:00', 'Z'))
        deadline = time.monotonic() + 15
        while dt.datetime.now(dt.timezone.utc) <= expiry + dt.timedelta(milliseconds=200):
            require(time.monotonic() < deadline, 'expiry wait exceeded bound')
            time.sleep(.25)
        self.api('GET', '/api/v1/me', expected=401, token=token)
        key = self.read_token(kid)
        require(key['status'] == 'expired', 'expiry not reflected in metadata')
        key = self.update(key, expires_at=None)
        self.api('GET', '/api/v1/me', token=token)
        self.raw('DELETE', '/api/v1/api-keys/' + kid, 204)
        key = self.read_token(kid)
        require(key['status'] == 'revoked', 'revoke readback failed')
        self.api('GET', '/api/v1/me', expected=401, token=token)
        body = {k: key[k] for k in ('name', 'scopes', 'cidrs', 'expires_at')}
        body['expected_version'] = key['version']
        self.api('PATCH', '/api/v1/admin/api-keys/' + kid, body, 409)
        self.passed('expiry denies authentication; expired token renewal and permanent revoke verified')

    def jobs(self):
        self.stage = 'admin jobs'
        value = self.api('GET', '/api/v1/admin/jobs?page=1&per_page=25&status=all')
        rows = self.pagination(value)
        require(rows, 'existing job required for read-only detail validation')
        job = rows[0]
        detail = self.api('GET', '/api/v1/admin/jobs/' + urllib.parse.quote(job['id'], safe=''))
        require(all(detail.get(k) == job.get(k) for k in ('id', 'account_id', 'operation', 'created_at', 'generation')),
                'job detail immutable fields disagree with list')
        for status in ('queued', 'running', 'succeeded', 'failed'):
            value = self.api('GET', query('/api/v1/admin/jobs', status=status, page=1, per_page=25))
            require(all(j['status'] == status for j in self.pagination(value)), 'job status filter mismatch')
        filtered = self.api('GET', query('/api/v1/admin/jobs', q=job['id'], operation=job['operation'], page=1, per_page=25))
        rows = self.pagination(filtered)
        require(any(j['id'] == job['id'] for j in rows)
                and all(j['operation'] == job['operation'] and job['id'].lower() in
                        ' '.join(str(j.get(k) or '') for k in ('id', 'account_id', 'username')).lower() for j in rows),
                'job query or operation filter mismatch')
        self.api('GET', '/api/v1/admin/jobs?status=invalid', expected=400)
        self.api('GET', '/api/v1/admin/jobs?per_page=101', expected=400)
        self.api('GET', '/api/v1/admin/jobs/job_' + secrets.token_hex(12), expected=404)
        self.summary['job_detail_checked'] = True
        self.passed('admin jobs pagination, all status filters, operation/search and existing detail')

    def diagnostics(self):
        self.stage = 'native diagnostics'
        for kind in ('services', 'processes', 'disks'):
            value = self.api('GET', '/api/v1/admin/diagnostics/' + kind)
            require(value.get('kind') == kind and isinstance(value.get('data'), dict), 'invalid diagnostic envelope')
            require(abs((dt.datetime.now(dt.timezone.utc) - timestamp(value['collected_at'])).total_seconds()) < 120,
                    'diagnostics collection timestamp is stale')
            data = value['data']
            require(data.get('status') in ('available', 'partial'), 'native diagnostic data unavailable')
            if kind == 'services':
                require(data.get('host', {}).get('os') == 'linux' and data['host'].get('logical_cpus', 0) > 0,
                        'native host diagnostic data missing')
                services = data.get('services', [])
                panel = next((s for s in services if s.get('unit') == 'hosting-panel.service'), None)
                require(len(services) == 9 and panel and panel.get('status') == 'available'
                        and panel.get('active') == 'active' and type(panel.get('main_pid')) is int
                        and panel['main_pid'] > 0, 'live panel service diagnostic missing')
                self.summary['diagnostic_service_count'] = len(services)
            elif kind == 'processes':
                processes = data.get('processes', [])
                require(processes and data.get('cpu_measurement') == 'cumulative_ticks'
                        and 0 < len(processes) <= 500 and data.get('scanned', 0) >= len(processes)
                        and all(type(p.get('pid')) is int and p['pid'] > 0
                                and type(p.get('rss_bytes')) is int and p['rss_bytes'] >= 0
                                and type(p.get('cpu_ticks')) is int and p['cpu_ticks'] >= 0 for p in processes),
                        'actual process diagnostics missing')
                self.summary['diagnostic_process_count'] = len(processes)
            else:
                mounts = data.get('mounts', [])
                available = [m for m in mounts if m.get('status') == 'available']
                require(available and all(type(m.get('total_bytes')) is int and m['total_bytes'] > 0
                        and 0 <= m['available_bytes'] <= m['free_bytes'] <= m['total_bytes'] for m in available),
                        'actual filesystem diagnostic counters missing')
                self.summary['diagnostic_available_mount_count'] = len(available)
        self.passed('services, processes and disks expose actual native data and fresh timestamps')

    def csv_export(self):
        self.stage = 'read-only account CSV'
        value = self.api('GET', '/api/v1/hosting-accounts?page=1&per_page=1')
        rows = self.pagination(value, 1, 1)
        require(rows, 'existing account required for read-only CSV validation')
        account = rows[0]
        state = account['lifecycle']
        if state in ('deleting', 'provisioning'):
            state = 'provisioning'
        elif state not in ('deleted', 'failed'):
            state = 'suspended' if account['restrictions'] else 'ready'
        params = {'q': account['id'], 'status': state}
        matching = self.api('GET', query('/api/v1/hosting-accounts', **params, page=1, per_page=200))
        expected = {a['id']: a for a in self.pagination(matching, 1, 200)}
        require(account['id'] in expected and len(expected) <= 200, 'account filter prerequisite changed')
        raw, headers = self.raw('GET', query('/api/v1/admin/accounts/export', **params))
        require(headers.get('Content-Type', '').lower().startswith('text/csv')
                and 'attachment;' in headers.get('Content-Disposition', '')
                and headers.get('Cache-Control') == 'no-store' and raw.startswith(b'\xef\xbb\xbf'),
                'CSV headers or BOM missing')
        records = list(csv.reader(io.StringIO(raw.decode('utf-8-sig'), newline='')))
        header = ['id', 'username', 'domain', 'contact_email', 'package', 'package_version',
                  'runtime', 'runtime_version', 'lifecycle', 'restrictions', 'created_at']
        require(records and records[0] == header and all(len(r) == len(header) for r in records), 'CSV schema mismatch')
        require(len(records) - 1 == len(expected) and {r[0] for r in records[1:]} == set(expected), 'CSV filter result mismatch')
        def cell(text):
            text = str(text)
            return "'" + text if (text.lstrip(' \t\r\n')[:1] in ('=', '+', '-', '@')
                                     or text.startswith(('\t', '\r', '\n'))) else text
        for row in records[1:]:
            a = expected[row[0]]
            fields = [a['id'], a['username'], a['hostname'], a['email'], a['plan_name'], a['plan_version'],
                      a['runtime'], a['runtime_version'], a['lifecycle'], ';'.join(a['restrictions'])]
            require(row[:10] == [cell(v) for v in fields]
                    and timestamp(row[10]) == timestamp(a['created_at']).replace(microsecond=0), 'CSV row metadata mismatch')
        empty, _ = self.raw('GET', query('/api/v1/admin/accounts/export', q=self.prefix + '-no-account'))
        require(list(csv.reader(io.StringIO(empty.decode('utf-8-sig')))) == [header], 'empty CSV filter mismatch')
        # Compare stored configuration, ignoring queue-driven lifecycle/restrictions.
        after = self.api('GET', '/api/v1/hosting-accounts/' + urllib.parse.quote(account['id'], safe=''))
        require(all(after.get(k) == account.get(k) for k in ('id', 'username', 'hostname', 'email', 'plan_name', 'plan_version')),
                'existing account configuration changed during read-only checks')
        self.summary['csv_filtered_rows'] = len(records) - 1
        self.passed('CSV headers, exact filtered metadata, formula escaping and empty export; existing account read only')

    def cleanup(self):
        self.stage = 'fixture token cleanup'
        # Recover IDs when creation committed but its response was lost. Discovery
        # uses the cryptographically random run prefix and exact attempted names.
        try:
            for row in self.own_listing():
                if row.get('name') in self.attempted_names and isinstance(row.get('id'), str) and row['id'].startswith('key_'):
                    self.owned_ids.add(row['id'])
        except Exception:
            self.cleanup_errors += 1
        for kid in sorted(self.owned_ids):
            try:
                current = self.read_token(kid)
                if current['status'] != 'revoked':
                    self.raw('DELETE', '/api/v1/api-keys/' + urllib.parse.quote(kid, safe=''), 204)
                require(self.read_token(kid)['status'] == 'revoked', 'fixture cleanup readback failed')
            except Exception:
                # Continue attempting every known owned ID, even when discovery
                # or metadata validation is broken; DELETE itself is ID bounded.
                try:
                    self.raw('DELETE', '/api/v1/api-keys/' + urllib.parse.quote(kid, safe=''), 204)
                    require(self.read_token(kid)['status'] == 'revoked', 'fixture cleanup readback failed')
                except Exception:
                    self.cleanup_errors += 1
        self.summary['owned_fixture_count'] = len(self.owned_ids)
        self.summary['cleanup_errors'] = self.cleanup_errors
        if not self.cleanup_errors:
            self.passed('all discovered own fixture tokens revoked; no account/service/config mutations issued')


def main():
    # Fixed output location, private permissions; never serialize API response
    # bodies, fixture IDs, names, errors, process details, emails or credentials.
    output = pathlib.Path('/opt/hosting-native/.local/admin-batch-01-native-result.json')
    evidence = {'success': False, 'checks': [], 'summary': {}, 'failure_stage': None}
    verifier = None
    failure = False
    try:
        verifier = Verifier(load_helper())
        try:
            verifier.tokens()
            verifier.jobs()
            verifier.diagnostics()
            verifier.csv_export()
        except BaseException:
            failure = True
            evidence['failure_stage'] = verifier.stage
        finally:
            verifier.cleanup()
        evidence.update(checks=verifier.checks, summary=verifier.summary)
        failure = failure or verifier.cleanup_errors > 0
        if verifier.cleanup_errors and evidence['failure_stage'] is None:
            evidence['failure_stage'] = 'fixture token cleanup'
        evidence['success'] = not failure
    except BaseException:
        failure = True
        evidence['failure_stage'] = evidence['failure_stage'] or 'helper initialization or cleanup'
    evidence['completed_at'] = dt.datetime.now(dt.timezone.utc).isoformat()
    try:
        output.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        fd = os.open(output, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | getattr(os, 'O_NOFOLLOW', 0), 0o600)
        with os.fdopen(fd, 'w', encoding='utf-8') as stream:
            os.fchmod(stream.fileno(), 0o600)
            json.dump(evidence, stream, indent=2)
            stream.write('\n')
    except Exception:
        print('FAIL could not write private evidence file', flush=True)
        return 1
    print(('FAIL' if failure else 'PASS') + ' admin batch native verifier; evidence: ' + str(output), flush=True)
    return 1 if failure else 0


if __name__ == '__main__':
    sys.exit(main())
