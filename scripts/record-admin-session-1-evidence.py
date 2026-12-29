"""Record usable read-only admin work without upgrading mutation/parity claims."""
import json
import re
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]
REF=ROOT/'docs/reference'
DOC='docs/admin-session-1-verification.md'

def read(path):return json.loads(path.read_text(encoding='utf-8-sig'))
def write(path,value):path.write_text(json.dumps(value,ensure_ascii=False,indent=2)+'\n',encoding='utf-8')

native=read(ROOT/'.local/admin-session-1-native-result.json')
assert native['pass'] is True and len(native['checks'])==15
raw=(ROOT/'.local/admin-session-1-browser.log').read_text(encoding='utf-8-sig')
browser,_=json.JSONDecoder().raw_decode(raw.split('### Result',1)[1].lstrip())
assert browser['pass'] is True and browser['page_errors']==0
for label,count in [('control-test',298),('node-root-test',231)]:
    log=(ROOT/'.local'/('admin-session-1-'+label+'.log')).read_text(encoding='utf-8-sig')
    assert log.rstrip().endswith('PASS') and len(re.findall(r'^--- PASS:',log,re.M))==count
web=(ROOT/'.local/admin-session-1-web-tests.log').read_text(encoding='utf-8-sig')
assert re.search(r'\bpass 368\b',web) and re.search(r'\bfail 0\b',web)
write(REF/'admin-session-1-acceptance-record.json',{
    'recorded_at':'2026-12-13','scope':'accelerated session1 read-only inspection MVP, not full WHM parity',
    'native':{'pass':True,'checks':native['checks'],'section_statuses':native['section_statuses']},
    'public_browser':{'pass':True,'checks':browser['checks'],'page_errors':0},
    'tests':{'control_linux_postgresql_pass':298,'control_opt_in_skipped':1,'node_linux_root_pass':231,'node_default_skipped':3,'frontend_pass':368,'frontend_opt_in_skipped':1,'systemview_contract_tests_pass':1,'final_focused_frontend_pass':9},
    'new_full_parity_releases':[],'read_only_mvp_verified':True,
})
notes={
 'WHM.NETWORKING_SETUP.RESOLVER_CONFIGURATION.CONFIGURE':'MVP: xem /etc/resolv.conf và upstream systemd-resolved thực, IP/interface/IPv4 route; chưa sửa resolver hoặc workflow validate/configure WHM.',
 'WHM.IP_FUNCTIONS.SHOW_IP_ADDRESS_USAGE.VIEW':'MVP: IP/interface/route native, chưa ánh xạ đầy đủ IP tới website/FTP/services hay dedicated/shared account allocation.',
 'WHM.IP_FUNCTIONS.SHOW_OR_DELETE_CURRENT_IP_ADDRESSES.VIEW':'MVP: xem IP/CIDR/interface/flags/MTU thực; chưa public NAT mapping/dedicated allocation. DELETE và NAT mutation không được bật.',
 'WHM.SECURITY_CENTER.SECURITY_ADVISOR.SCAN':'MVP read-only SSH global defaults/kernel/UFW thực; không CVE/vulnerability scanner, không full WHM Security Advisor recommendations hoặc remediation.',
 'WHM.SOFTWARE.INSTALL_DISTRO_PACKAGES.INSTALL':'MVP: xem installed package versions của tám daemon nền từ dpkg; chưa tìm/cài/gỡ/update package. Nút install không được tạo.',
 'WHM.SSL_TLS.MANAGE_SSL_HOSTS.VIEW':'MVP: metadata hai nguồn cert panel public/node, SAN/issuer/hạn dùng/fingerprint; native fingerprint khớp OpenSSL. Chưa inventory SSL mọi tenant vhost.',
 'WHM.SSL_TLS.SSL_STORAGE_MANAGER.VIEW':'MVP: cert metadata panel, không xuất PEM/private key và không truy cập path tùy ý. Chưa key/CSR/account SSL inventory đầy đủ.',
}
updates=read(REF/'checklist-implementation-updates.json')
accepted=read(REF/'checklist-completions.json')
for ident,note in notes.items():
    assert ident not in accepted
    updates[ident]={'status':'partial','note_vi':note,'evidence_docs':[DOC],'date':'2026-12-13'}
write(REF/'checklist-implementation-updates.json',updates)
contexts=read(REF/'survey-ui-acceptance.json')
features={'Resolver Configuration','Show IP Address Usage','Show or Delete Current IP Addresses','Security Advisor','Install Distro Packages','Manage SSL Hosts','SSL Storage Manager'}
for row in contexts:
    if row.get('product')=='WHM' and row.get('feature') in features:
        row['native_ui_status']='partial'
        row['native_ui_note_vi']='MVP read-only native/public verified in accelerated session1; mutation/full cPanel fields remain open. See admin-session-1-verification.md.'
write(REF/'survey-ui-acceptance.json',contexts)
print(json.dumps({'verified_readonly_kinds':5,'enabled_existing_menu_entries':7,'new_full_parity_releases':0,'partial_rows_updated':len(notes)}))
