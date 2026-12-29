"""Partition every parity row exactly once; preserve the master acceptance ledger."""
import json
from pathlib import Path
from collections import Counter

root = Path(__file__).resolve().parents[1]
spec = [
 ('02', 'Tài khoản, gói và hạn mức', ['Account Functions','Account Information','Multi Account Functions','Packages'], 'Chốt account/package CRUD, quota/recovery, bulk và Feature Manager; runtime luôn mở.'),
 ('04', 'Runtime, web stack và dịch vụ', ['Software','Service Configuration','Restart Services','SOFTWARE','ADVANCED'], 'Quản lý native runtime/version/process, web server, service config/restart và cron; ưu tiên hoàn thiện luồng có backend trước.'),
 ('06', 'Bảo mật và SSL/TLS', ['Security Center','SSL/TLS','SECURITY'], 'Tách SSL website khỏi CSR; triển khai cấp/cài/gia hạn, quyền, sessions, SSH/SFTP và WAF theo từng lát cắt kiểm được.'),
 ('05', 'Domain, DNS, mạng và cluster', ['DNS Functions','Networking Setup','IP Functions','Clusters','DOMAINS'], 'Domain lifecycle, đầy đủ DNS record/TTL/template, IP mapping rồi mới cluster; mutation có readback và recovery.'),
 ('08', 'Database', ['Database Services','SQL Services (legacy)','DATABASES'], 'MariaDB/PostgreSQL admin hoàn chỉnh trước; grants/remote/import-export/repair, sau đó MongoDB và SQL Server với adapter native riêng.'),
 ('07', 'Backup, file và di chuyển', ['Backup','Transfers','FILES'], 'Mở rộng backup theo lượt thành restore có kiểm chứng, lịch/retention/off-site và full-account; migration có dry-run và báo cáo xung đột.'),
 ('03', 'Reseller và phân cấp quyền', ['Resellers'], 'Schema ownership, scoped keys, ACL và ngân sách tài nguyên; kiểm chống vượt tenant trước khi mở mutation.'),
 ('11', 'API, plugin và store', ['Development','Market','Plugins'], 'Hoàn chỉnh OpenAPI/SDK, webhook, plugin permissions/lifecycle; store/license/billing sau, không chạy mã ngoài bằng quyền root trực tiếp.'),
 ('10', 'Giám sát và vận hành', ['Server Status','System Health','System Reboot','METRICS'], 'Metrics/logs/jobs/service health thật, retention/cảnh báo và thao tác vận hành có phạm vi, không lấy số 0 thay unavailable.'),
 ('12', 'Cấu hình máy chủ và hỗ trợ', ['Server Configuration','Server Contacts','Support'], 'Cấu hình hệ thống, thông báo, support và update/recovery; thay đổi root/network có preflight và rollback phù hợp.'),
 ('01', 'Giao diện, đăng nhập và tùy chọn', ['Themes','Locales','The WHM Interface','cPanel','LOGIN','MERIDIAN','PREFERENCES'], 'Jupiter/Meridian và admin WHM: đối chiếu màn hình, text, UX, responsive, locale; quyền vẫn kiểm trên backend.'),
 ('09', 'Email', ['Email','EMAIL'], 'Mailbox/routing/filters/spam/queue/deliverability/webmail; đang hoãn theo yêu cầu, giữ nguyên toàn bộ phạm vi.'),
]
data = json.loads((root/'docs/reference/cpanel-whm-release-checklist.json').read_text(encoding='utf-8'))['items']
mapping = {}
for code, title, groups, goal in spec:
 for group in groups:
  assert group not in mapping, group
  mapping[group] = code
assert set(x['group'] for x in data) <= mapping.keys()
packages=[]
out=['# Checklist theo 12 gói công việc lớn', '',
 'Nguồn duy nhất về nghiệm thu vẫn là [checklist gốc](checklist-cpanel-whm.md). Mỗi thao tác được gán đúng một gói; không bỏ legacy, không thay mẫu số. Tỷ lệ bên dưới đếm dòng, không ước lượng thời gian.', '',
 'Ưu tiên admin trước. Thứ tự bảng là thứ tự triển khai; gói UI và QA có thể chạy song song trong file riêng. Email giữ trạng thái hoãn. Runtime mở cho mọi user, không dùng feature/package để thu hẹp runtime.', '',
 '| Gói | Phạm vi | Admin còn/tổng | User còn/tổng | Nghiệm thu/tổng |', '|---|---|---:|---:|---:|']
for code,title,groups,goal in spec:
 rows=[x for x in data if mapping[x['group']]==code]
 admin=[x for x in rows if x['id'].startswith('WHM.')]; user=[x for x in rows if not x['id'].startswith('WHM.')]
 done=lambda xs:sum(x['release_status']=='accepted' for x in xs)
 p={'id':code,'title':title,'groups':groups,'goal':goal,'total':len(rows),'accepted':done(rows),'admin_total':len(admin),'admin_remaining':len(admin)-done(admin),'user_total':len(user),'user_remaining':len(user)-done(user),'implementation_counts':dict(Counter(x['implementation_status'] for x in rows)),'items':[x['id'] for x in rows]}
 packages.append(p)
 out.append(f'| {code} | {title} | {p["admin_remaining"]}/{len(admin)} | {p["user_remaining"]}/{len(user)} | {done(rows)}/{len(rows)} |')
out += ['', '## Quy tắc hoàn thành một gói', '',
 '- Làm theo lát cắt backend → API → UI → kiểm thử native/public → cập nhật từng ID. Chỉ tích `[x]` khi tất cả các dòng trong gói đã accepted; partial giữ nguyên.',
 '- Mỗi task có danh sách file sở hữu và contract cố định. Không cho Codex/subagent/AGY sửa chồng file. Codex tích hợp, review và triển khai.',
 '- Có kiểm quyền, input lỗi, retry/job, trạng thái unavailable, cleanup fixture và biên bản. Dùng thư viện/dịch vụ mã nguồn mở phù hợp nhưng adapter native, phạm vi quyền và trách nhiệm vận hành phải rõ.',
 '- Task UI chỉ được xác nhận UI; unit test không thay native/public acceptance. Không gọi menu hoặc mock test là đã hoàn thành cả gói.', '', '## Phạm vi và checklist từng gói', '']
for p in packages:
 out += [f'### {p["id"]} — {p["title"]}', '', f'- [{"x" if p["accepted"]==p["total"] else " "}] Hoàn tất gói ({p["accepted"]}/{p["total"]} dòng accepted).', f'- Mục tiêu: {p["goal"]}', f'- Nhóm gốc: {", ".join(p["groups"])}.', f'- IDs đầy đủ: `reference/work-packages.json`, gói `{p["id"]}`.', '']
assert sum(p['total'] for p in packages)==len(data)
ids=[i for p in packages for i in p['items']];assert len(set(ids))==len(data)
(root/'docs/reference/work-packages.json').write_text(json.dumps({'source':'cpanel-whm-release-checklist.json','total':len(data),'packages':packages},ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
(root/'docs/checklist-work-packages.md').write_text('\n'.join(out)+'\n',encoding='utf-8')
print(json.dumps({'packages':len(packages),'rows':len(ids),'unique_rows':len(set(ids))}))
