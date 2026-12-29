"""Record file-backup/CSR MVP evidence without claiming full WHM restore/SSL."""
import json
import re
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]
REF=ROOT/'docs/reference'
DOC='docs/admin-session-2-verification.md'
def read(path):return json.loads(path.read_text(encoding='utf-8-sig'))
def write(path,value):path.write_text(json.dumps(value,ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
native=read(ROOT/'.local/admin-session-2-native-result.json')
assert native['pass'] is True and len(native['checks'])==17 and native['csr_fixture_removed'] is True
raw=(ROOT/'.local/admin-session-2-browser.log').read_text(encoding='utf-8-sig')
browser,_=json.JSONDecoder().raw_decode(raw.split('### Result',1)[1].lstrip())
assert browser['pass'] is True and browser['page_errors']==0
for label,count in [('control-test',303),('node-root-test',242),('control-focused-test',5)]:
    log=(ROOT/'.local'/('admin-session-2-'+label+'.log')).read_text(encoding='utf-8-sig')
    assert log.rstrip().endswith('PASS') and len(re.findall(r'^--- PASS:',log,re.M))==count
web=(ROOT/'.local/admin-session-2-web-tests.log').read_text(encoding='utf-8-sig')
assert re.search(r'\bpass 378\b',web) and re.search(r'\bfail 0\b',web)
write(REF/'admin-session-2-acceptance-record.json',{
 'recorded_at':'2026-12-13','scope':'accelerated admin session2 file-area ZIP backups and ECDSA CSR; not full hosting restore or CA certificate issuance',
 'native':{'pass':True,'checks':native['checks']},'public_browser':{'pass':True,'checks':browser['checks'],'page_errors':0},
 'tests':{'control_linux_postgresql_pass':303,'control_opt_in_skipped':1,'final_control_focused_pass':5,'node_linux_root_pass':242,'node_default_skipped':3,'frontend_pass':378,'frontend_opt_in_skipped':1,'final_frontend_focused_pass':10},
 'new_full_parity_releases':[],'file_backup_restore_mvp_verified':True,'public_only_csr_verified':True,
})
notes={
 'WHM.BACKUP.BACKUP_RESTORATION.ACCOUNT':'MVP native ZIP theo vùng public_html/app/private, root-only archive và SHA256, max10snapshot, restore vào private/recovered mới, giữ nguyên live files. Public/native đã kiểm. Chưa full-account/domain/database/mail restore, scheduler hoặc overwrite.',
 'WHM.BACKUP.FILE_AND_DIRECTORY_RESTORATION_FOR_WHM.RESTORE':'MVP chọn hosting/backup/vùng đã chụp rồi restore toàn vùng vào private mới; API/private file manager đọc được nội dung và UID ownership đúng. Chưa browse backup tree/chọn từng file/path hoặc restore về vị trí gốc như WHM.',
 'WHM.SSL_TLS.GENERATE_AN_SSL_CERTIFICATE_AND_SIGNING_REQUEST.GENERATE':'MVP sinh private ECDSA-P256 key root0600 và public CSR có SAN, signature/DER SHA256 kiểm Go+OpenSSL; replay rootjournal/SQLcache. Chưa self-signed certificate output, RSA/configsubject đầy đủ, cấp/cài/gia hạn/revoke CA certificate.',
}
updates=read(REF/'checklist-implementation-updates.json');accepted=read(REF/'checklist-completions.json')
for ident,note in notes.items():
 assert ident not in accepted
 updates[ident]={'status':'partial','note_vi':note,'evidence_docs':[DOC],'date':'2026-12-13'}
write(REF/'checklist-implementation-updates.json',updates)
contexts=read(REF/'survey-ui-acceptance.json')
features={'Backup Restoration','File and Directory Restoration for WHM','File and Directory Restoration','Generate an SSL Certificate and Signing Request'}
for item in contexts:
 if item.get('product')=='WHM' and item.get('feature') in features:
  item['native_ui_status']='partial'
  item['native_ui_note_vi']='Phiên2 MVP đã kiểm native/public ZIP backup/restore-to-private hoặc CSR; full WHM restore/SSL fields remain open. See admin-session-2-verification.md.'
write(REF/'survey-ui-acceptance.json',contexts)
print(json.dumps({'verified_native_file_backup_restore':True,'verified_csr':True,'new_full_parity_releases':0,'partial_rows_updated':3}))
