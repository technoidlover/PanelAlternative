"""Record the bounded DNS deletion release only after real acceptance passes."""
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
REF = ROOT/'docs/reference'
DAY = '2026-12-13'
DOC = 'docs/admin-batch-06-verification.md'

def read(path):
    return json.loads(path.read_text(encoding='utf-8-sig'))

def write(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2)+'\n', encoding='utf-8')

def browser(kind):
    raw = (ROOT/'.local'/('admin-batch-06-'+kind+'-browser.log')).read_text(encoding='utf-8-sig')
    value, _ = json.JSONDecoder().raw_decode(raw.split('### Result', 1)[1].lstrip())
    assert value.get('pass') is True
    return {'pass': True, 'checks': value['checks']}

native = read(ROOT/'.local/admin-batch-06-native-result.json')
assert native['pass'] is True and len(native['checks']) == 11
external = [read(ROOT/'.local'/name) for name in ['admin-batch-06-external-create.json', 'admin-batch-06-external-edit.json']]
assert all(item['pass'] is True and len(item['checks']) == 4 for item in external)
ui = [browser('dns-'+kind) for kind in ['create', 'edit', 'delete']]
final_ui = browser('final')
for name, count in [('control-test', 295), ('node-root-test', 221)]:
    log = (ROOT/'.local'/('admin-batch-06-'+name+'.log')).read_text(encoding='utf-8-sig')
    assert log.rstrip().endswith('PASS') and not re.search(r'^--- FAIL:', log, re.M)
    assert len(re.findall(r'^--- PASS:', log, re.M)) == count
web = (ROOT/'.local/admin-batch-06-web-tests.log').read_text(encoding='utf-8-sig')
assert re.search(r'\bpass 359\b', web) and re.search(r'\bfail 0\b', web)
write(REF/'admin-batch-06-acceptance-record.json', {
    'recorded_at': DAY,
    'native': {'pass': True, 'checks': native['checks']},
    'public_browser': ui,
    'final_public_bundle': final_ui,
    'external_dns': [{'pass': True, 'phase': item['phase'], 'checks': item['checks']} for item in external],
    'tests': {'control_linux_postgresql_pass': 295, 'control_opt_in_skipped': 1, 'node_linux_root_pass': 221, 'node_default_skipped': 3, 'frontend_pass': 359, 'frontend_opt_in_skipped': 1, 'final_dns_focused_pass': 12},
    'full_dns_zone_manager_complete': False,
    'full_whm_complete': False,
})

done = read(REF/'checklist-completions.json')
updates = read(REF/'checklist-implementation-updates.json')
ident = 'WHM.DNS_FUNCTIONS.DNS_ZONE_MANAGER.DELETE'
note = 'Gỡ bản ghi có xác nhận/cancel rõ, bản nháp không đổi DNS trước khi lưu; native/public SRV+CAA removal và readback, giữ nguyên các bản ghi khác; gỡ NS bắt buộc bị chặn cả UI/API; global scope/CSRF/version/replay và cleanup đã kiểm. Chỉ atomic DELETE, không đóng toàn DNS Zone Manager hoặc toàn bộ loại RR.'
done[ident] = {'date': DAY, 'ui_accepted': True, 'native_e2e_accepted': True, 'evidence_docs': [DOC, 'docs/admin-batch-05-verification.md'], 'note_vi': note, 'scope': 'record deletion in managed authoritative zones; broader DNS contexts remain partial'}
updates[ident] = {'status': 'done', 'date': DAY, 'note_vi': note, 'evidence_docs': [DOC]}
for ident in ['WHM.DNS_FUNCTIONS.DNS_ZONE_MANAGER.CREATE', 'WHM.DNS_FUNCTIONS.DNS_ZONE_MANAGER.EDIT']:
    updates[ident] = {'status': 'partial', 'date': DAY, 'note_vi': 'Native/public hỗ trợ tám loại A/AAAA/CNAME/MX/NS/TXT/SRV/CAA. SRV priority/weight/port và CAA flags/tag/value có typed validation, native BIND, UDP+TCP truy vấn ngoài VPS trước/sau UI edit. Catalogue yêu cầu nhiều loại khác (AFSDB, ALIAS, DNAME, DS, HINFO, HTTPS, LOC, NAPTR, PTR, RP, SOA editing, SVCB) và DMARC builder chưa đủ, nên không tick CREATE/EDIT.', 'evidence_docs': [DOC]}
write(REF/'checklist-completions.json', done)
write(REF/'checklist-implementation-updates.json', updates)
ui_contexts = read(REF/'survey-ui-acceptance.json')
for item in ui_contexts:
    if item.get('product') == 'WHM' and item.get('feature') == 'DNS Zone Manager':
        item['native_ui_status'] = 'partial'
        item['native_ui_note_vi'] = 'Đợt06 kiểm tám RR types, public form desktop/mobile và native/external DNS. Atomic DELETE đã nghiệm thu; CREATE/EDIT thiếu RR types, DNSSEC và toàn UI WHM vẫn mở. Xem admin-batch-06-verification.md.'
write(REF/'survey-ui-acceptance.json', ui_contexts)
print(json.dumps({'new_atomic_release': 'WHM.DNS_FUNCTIONS.DNS_ZONE_MANAGER.DELETE', 'broader_dns_still_partial': True}))
