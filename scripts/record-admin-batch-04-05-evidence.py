"""Record only verified atomic releases; leave broader WHM scopes partial."""
import json
from pathlib import Path

ROOT=Path(__file__).resolve().parents[1]
REF=ROOT/'docs/reference'
DAY='2026-12-13'

def read(path):return json.loads(path.read_text(encoding='utf-8-sig'))
def write(path,value):path.write_text(json.dumps(value,ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
def browser(name):
    raw=(ROOT/'.local'/name).read_text(encoding='utf-8-sig')
    assert '### Result' in raw, 'browser run has no result: '+name
    v,_=json.JSONDecoder().raw_decode(raw.split('### Result',1)[1].lstrip())
    assert v.get('pass') is True, 'browser not accepted: '+name
    return {'pass':True,'checks':v.get('checks',[])}

native4=read(ROOT/'.local/admin-batch-04-native-result.json')
native5=read(ROOT/'.local/admin-batch-05-native-result.json')
assert native4['pass'] and native5['pass']
ui4=browser('admin-batch-04-browser-result-private.log')
quota=browser('admin-batch-04-quota-browser-result-private.log')
dns=[browser('admin-batch-05-dns-'+kind+'-browser.log') for kind in ['create','edit','delete']]
bulk=browser('admin-batch-05-bulk-process-browser.log')
login=browser('admin-batch-05-login-browser.log')
process_recheck=browser('admin-batch-05-process-recheck-browser.log')
write(REF/'admin-batch-04-acceptance-record.json',{'recorded_at':DAY,'native':{'pass':True,'checks':native4['checks']},'public_browser':ui4,'quota_browser':quota,'full_whm_complete':False})
write(REF/'admin-batch-05-acceptance-record.json',{'recorded_at':DAY,'native':{'pass':True,'checks':native5['checks']},'dns_public_browser':dns,'bulk_process_browser':bulk,'login_browser':login,'process_ui_recheck':process_recheck,'external_dns':{'server':'150.95.105.71','port':53,'create_answer':'192.0.2.51','edited_answer':'192.0.2.52','fixture_removed':True},'tests':{'control_linux_postgresql_pass':294,'control_opt_in_skipped':1,'node_linux_root_pass':218,'frontend_pass':358,'frontend_opt_in_skipped':1},'full_whm_complete':False})

done=read(REF/'checklist-completions.json')
updates=read(REF/'checklist-implementation-updates.json')
atomic={
 'WHM.ACCOUNT_FUNCTIONS.QUOTA_MODIFICATION.SET': 'Quota riêng hữu hạn/Unlimited=0/reset package=null; public UI 9MiB→0→package, job và kernel readback, revision/CSRF/replay/role guards. Native tenant ghi vượt trần package khi Unlimited, inode vẫn có trần. Không suy đủ bulk quota/WHM shell parity.',
 'WHM.PACKAGES.FEATURE_MANAGER.CREATE': 'Tạo feature list với sáu nhóm native, exact body/replay/audit, public form và native readback. Runtime không nằm trong flag để luôn mở. Chỉ atomic CREATE; toàn catalogue feature/default/disabled/provider vẫn mở ở EDIT và UI context.',
 'WHM.PACKAGES.FEATURE_MANAGER.DELETE': 'Xóa feature list chưa gán, exact name/version, scope/CSRF/replay; assigned-list conflict được kiểm backend, public sai tên không cho gửi, native/public readback không còn list. Chỉ atomic DELETE, không tuyên bố toàn Feature Manager.'}
for ident,note in atomic.items():
    doc='docs/admin-batch-04-verification.md'
    done[ident]={'date':DAY,'ui_accepted':True,'native_e2e_accepted':True,'evidence_docs':[doc,'docs/admin-batch-05-verification.md'],'note_vi':note,'scope':'verified atomic native operation; complete WHM context remains separately assessed'}
    updates[ident]={'status':'done','note_vi':note,'evidence_docs':[doc],'date':DAY}

partial={
 'WHM.PACKAGES.FEATURE_MANAGER.EDIT':'Sáu flag native thực sự chặn tenant API/phiên cũ và ẩn công cụ; runtime luôn mở. Chưa đủ cPanel flags/default/disabled/provider semantics.',
 'WHM.MULTI_ACCOUNT_FUNCTIONS.MODIFY_UPGRADE_MULTIPLE_ACCOUNTS.MODIFY':'Bulk package tối đa25, CAS4điều kiện cùng transaction, sequential native jobs, frozen retry, pause/resume và fresh readback; public hai account có quota kernel đúng. Owner/locale/theme và thuộc tính khác chưa có.',
 'WHM.DNS_FUNCTIONS.ADD_A_DNS_ZONE.CREATE':'Tạo zone BIND native từ SOA/records và đọc SOA thực, cổng53/5353. Chưa có owner/reseller và wizard domain/IP tự sinh đầy đủ như WHM.',
 'WHM.DNS_FUNCTIONS.DELETE_A_DNS_ZONE.DELETE':'Xóa từng managed zone có version/exact name/job/native absence; public UI đã thử. Chưa đầy đủ bulk selection/owner và toàn bộ UI WHM.',
 'WHM.DNS_FUNCTIONS.DNS_ZONE_MANAGER.LIST':'Tìm và mở zone/bản ghi do app quản lý; version/serial/applied state thật. Chưa nhập và quản lý toàn bộ zone ngoài managed tree hoặc owner/reseller.',
 'WHM.DNS_FUNCTIONS.DNS_ZONE_MANAGER.CREATE':'Tạo A/AAAA/CNAME/MX/NS/TXT có native BIND validation/readback và public UI. Các loại RR cPanel còn thiếu như SRV/CAA chưa hoàn tất.',
 'WHM.DNS_FUNCTIONS.DNS_ZONE_MANAGER.EDIT':'Public UI sửa tên/TTL/value, native serial/version và truy vấn DNS ngoài VPS đúng. Chưa đủ RR/options/UI cPanel.',
 'WHM.DNS_FUNCTIONS.DNS_ZONE_MANAGER.DELETE':'Public gỡ bản ghi khỏi bản nháp rồi publish cả zone, chờ native readback; không fake chỉ xóa UI. Chưa đủ toàn bộ row/type/bulk UI cPanel.',
 'WHM.SYSTEM_HEALTH.PROCESS_MANAGER.KILL':'TERM/KILL trên managed tenant processes bằng pidfd, boot/start identity, owner/cgroup/registry checks và root durable replay. Native isolated tests và app Node/public TERM đã kiểm. Chưa kill theo user hoặc arbitrary system/root processes.',
 'WHM.SYSTEM_HEALTH.PROCESS_MANAGER.VIEW':'Có PID/PPID tree, user/RSS/CPU% sampled, boot/start identity. Không lộ argv/environment; commandline/trace/full WHM view còn thiếu.',
 'WHM.SYSTEM_HEALTH.SHOW_CURRENT_RUNNING_PROCESSES.VIEW':'Có cây PID/PPID và CPU sampling; giới hạn500 record/8192scan ghi truncation, chưa pagination/full commandline semantics WHM.',
 'WHM.SYSTEM_HEALTH.SHOW_CURRENT_DISK_USAGE.VIEW':'Filesystem và I/O cumulative plus sampled rates thật, unavailable/partial rõ; chưa toàn bộ WHM visual/column parity.',
 'WHM.SERVICE_CONFIGURATION.SERVICE_MANAGER.ENABLE':'Bảy dịch vụ native có state/actions thực và audit/durable result. NGINX/PostgreSQL start/reload để giữ controller; startup enable/disable và đầy đủ daemon selection chưa có.',
}
for ident,note in partial.items():
    if ident not in done:
        updates[ident]={'status':'partial','note_vi':note,'evidence_docs':['docs/admin-batch-05-verification.md'],'date':DAY}
write(REF/'checklist-completions.json',done)
write(REF/'checklist-implementation-updates.json',updates)
ui=read(REF/'survey-ui-acceptance.json')
for entry in ui:
    if entry.get('product')=='WHM' and entry.get('feature') in ['Feature Manager','Quota Modification','DNS Zone Manager','Add a DNS Zone','Delete a DNS Zone','Modify/Upgrade Multiple Accounts','Process Manager','Service Manager']:
        entry['native_ui_status']='partial'
        entry['native_ui_note_vi']='Đã kiểm native/public theo đợt04/05; chỉ atomic actions trong completion ledger được tick. Các field/behavior chưa đạt toàn bộ cPanel/WHM vẫn mở. Xem admin-batch-04/05-verification.md.'
write(REF/'survey-ui-acceptance.json',ui)
print(json.dumps({'recorded_at':DAY,'new_atomic_releases':list(atomic),'broader_tools_still_partial':True}))
