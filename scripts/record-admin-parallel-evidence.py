"""Record parallel admin workflow evidence without closing full WHM parity."""
import json
from pathlib import Path
root=Path(__file__).resolve().parents[1]
ref=root/'docs/reference'
raw=(root/'.local/admin-parallel-browser.log').read_text(encoding='utf-8-sig')
result,_=json.JSONDecoder().raw_decode(raw.split('### Result',1)[1].lstrip())
assert result['pass'] and result['clone_limits_match'] and result['contact_updated'] and result['quota_native_job'] and result['password_tab_loaded'] and result['page_errors']==0
def write(path,v):path.write_text(json.dumps(v,ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
write(ref/'admin-parallel-acceptance.json',{'date':'2026-12-15','public_browser':result,'new_full_parity_releases':[], 'scope':'Modify account native contact/quota plus password workspace; package clone convenience; no username/hostname/mailnode/OSpassword parity'})
p=ref/'checklist-implementation-updates.json';updates=json.loads(p.read_text(encoding='utf-8'))
for ident,note in {
 'WHM.ACCOUNT_FUNCTIONS.MODIFY_AN_ACCOUNT.IDENTITY':'Workspace ba tab contact/quota/password panel với guard khi điều hướng và quyền từng tab; public đổi email đã đọc lại, quota native job thành công, password tab tải được. Mỗi tab chọn hosting riêng; chưa đổi username/hostname/mailnode/locale/OS password.',
 'WHM.ACCOUNT_FUNCTIONS.MODIFY_AN_ACCOUNT.LIMITS':'Modify an Account đã nối tab disk quota existingbackend; public áp quota128MiB và terminaljob/readback PASS. CPU/RAM/tasks theo package, chưa đầy đủ mọi hạn mức WHM.'
}.items():updates[ident]={'status':'partial','date':'2026-12-15','note_vi':note,'evidence_docs':['docs/admin-parallel-verification.md']}
write(p,updates)
print('Parallel evidence PASS; 2 partial notes updated; no full-parity releases')
