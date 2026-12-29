"""Record bounded database/extension/gateway evidence, not full WHM parity."""
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
REF = ROOT / 'docs/reference'
DOC = 'docs/admin-session-3-verification.md'

def read(path):
    return json.loads(path.read_text(encoding='utf-8-sig'))

def write(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')

native = read(ROOT / '.local/admin-session-3-native-result.json')
assert native['pass'] and native['fixtures_cleaned'] and len(native['checks']) == 19
raw = (ROOT / '.local/admin-session-3-browser.log').read_text(encoding='utf-8-sig')
browser, _ = json.JSONDecoder().raw_decode(raw.split('### Result', 1)[1].lstrip())
assert browser['pass'] and browser['fixtures_cleaned'] and browser['page_errors'] == 0
assert len(browser['checks']) == 5
for name, count in [('control', 310), ('node', 247)]:
    log = (ROOT / f'.local/admin-session-3-{name}-final-test.log').read_text(encoding='utf-8-sig')
    assert log.rstrip().endswith('PASS') and len(re.findall(r'^--- PASS:', log, re.M)) == count
web = (ROOT / '.local/admin-session-3-web-tests.log').read_text(encoding='utf-8-sig')
assert re.search(r'\bpass 397\b', web) and re.search(r'\bfail 0\b', web)
write(REF / 'admin-session-3-acceptance-record.json', {
    'recorded_at': '2026-12-14',
    'scope': 'Admin database workspace, declarative extension lifecycle and fixed provisioning gateway; no foreign code execution or full WHM API shell',
    'native': {'pass': True, 'checks': native['checks'], 'fixtures_cleaned': True},
    'public_browser': {'pass': True, 'checks': browser['checks'], 'page_errors': 0, 'fixtures_cleaned': True},
    'tests': {'control_linux_postgresql_pass': 310, 'control_opt_in_skipped': 1,
              'node_linux_root_pass': 247, 'node_default_skipped': 3,
              'frontend_pass': 397, 'frontend_opt_in_skipped': 1, 'final_frontend_focused_pass': 19},
    'deployment': {'schema': 6,
        'panel_sha256': '516df87793bb6bfb40cbca501d40ad0d5b4cc633d8a86ad10faa3db57d557fd6',
        'agent_sha256': 'ce078beeb53a26cb3912c54ff9d89a39ad527952e3ae5a0377bbad128d7a6f55',
        'js': 'index-CMkZBSa_.js', 'css': 'index-CEV093YR.css'},
    'new_full_parity_releases': [],
})
notes = {
    'WHM.CPANEL.MANAGE_PLUGINS.INSTALL': 'MVP cài manifest khai báo vào root-only registry, mặc định tắt; bật/tắt CAS, scope/CSRF/idempotency/audit và public/native readback đã kiểm. Không chạy mã plugin, không WHM RPM installer, paid store, license hoặc billing.',
    'WHM.CPANEL.MANAGE_PLUGINS.UNINSTALL': 'MVP gỡ extension khai báo sau khi tắt, exact ID + CAS, registry readback và gateway deny đã kiểm. Không gỡ package/plugin thực thi kiểu WHM, không có marketplace lifecycle hoàn chỉnh.',
    'WHM.DATABASE_SERVICES.MANAGE_DATABASES.VIEW': 'Admin workspace chọn/tìm hosting rồi xem/tạo/xóa MariaDB/PostgreSQL bằng native jobs; public GUI PostgreSQL và native cả hai engine đã kiểm. Không inventory SQL root toàn máy, rename/repair/grants/import-export đầy đủ; MongoDB/SQL Server chưa có.',
    'WHM.DATABASE_SERVICES.MANAGE_DATABASE_USERS.VIEW': 'Admin workspace chọn hosting, xem/tạo/đổi mật khẩu/xóa DB user qua backend hiện có; public tạo PG user và native authentication cả MariaDB/PostgreSQL đã kiểm. Không root-wide SQL inventory, custom grants, shared multi-DB user hoặc remote profiles.',
    'WHM.DEVELOPMENT.API_SHELL_FOR_WHM.CALL': 'Developer API có OpenAPI3.1 cho 10 thao tác provisioning và public runner hai GET cố định list_plans/list_accounts. Gateway nhận global API key, kiểm scope/IP và manifest bật. Không arbitrary API shell/WHM API1; request schema còn generic, chưa reseller-bound/plugin-bound keys, webhook, SDK hay plugin execution.',
}
updates = read(REF / 'checklist-implementation-updates.json')
accepted = read(REF / 'checklist-completions.json')
for ident, note in notes.items():
    assert ident not in accepted
    updates[ident] = {'status': 'partial', 'note_vi': note, 'evidence_docs': [DOC], 'date': '2026-12-14'}
write(REF / 'checklist-implementation-updates.json', updates)
contexts = read(REF / 'survey-ui-acceptance.json')
for row in contexts:
    if row.get('product') == 'WHM' and row.get('feature') in {'Manage Plugins', 'Manage Databases', 'Manage Database Users', 'API Shell for WHM'}:
        row['native_ui_status'] = 'partial'
        row['native_ui_note_vi'] = 'Phiên3 đã kiểm public/native workspace database hoặc declarative gateway; phạm vi MVP và giới hạn xem admin-session-3-verification.md. Full WHM UI/UX vẫn mở.'
write(REF / 'survey-ui-acceptance.json', contexts)
print(json.dumps({'native_checks': 19, 'public_workflows': 5, 'new_full_parity_releases': 0, 'partial_rows_updated': len(notes)}))
