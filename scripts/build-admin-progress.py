"""Report strict admin-only progress; never infer completion from menus or tests."""
import collections
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def build():
    source = json.loads((ROOT / 'docs/reference/cpanel-whm-release-checklist.json').read_text(encoding='utf-8'))
    rows = [row for row in source['items'] if row['id'].startswith('WHM.')]
    tools = collections.defaultdict(list)
    groups = collections.defaultdict(list)
    for row in rows:
        tools[row['ui_key']].append(row)
        groups[row['group']].append(row)
    accepted = lambda items: sum(row['release_status'] == 'accepted' for row in items)
    tool_done = sum(accepted(items) == len(items) for items in tools.values())
    total, done = len(rows), accepted(rows)
    implementation = collections.Counter(row['implementation_status'] for row in rows)
    table = []
    for group, items in sorted(groups.items()):
        gt = {row['ui_key'] for row in items}
        table.append({'group': group, 'tools': len(gt), 'tools_complete': sum(accepted(tools[k]) == len(tools[k]) for k in gt),
                      'actions': len(items), 'accepted': accepted(items), 'remaining': len(items) - accepted(items),
                      'remaining_percent': round(100 * (len(items) - accepted(items)) / len(items), 2)})
    result = {'scope': 'WHM admin only; equal-weight checklist counts, not effort/time estimates',
              'actions_total': total, 'actions_accepted': done, 'actions_remaining': total - done,
              'actions_remaining_percent': round(100 * (total - done) / total, 2),
              'tools_total': len(tools), 'tools_complete': tool_done, 'tools_remaining': len(tools) - tool_done,
              'tools_remaining_percent': round(100 * (len(tools) - tool_done) / len(tools), 2),
              'groups_total': len(groups), 'groups': table}
    result['implementation_counts'] = dict(implementation)
    result['implementation_missing_percent'] = round(100 * implementation['missing'] / total, 2)
    (ROOT / 'docs/reference/admin-progress.json').write_text(json.dumps(result, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    out = ['# Tiến độ admin WHM', '',
           '**Ưu tiên admin trước.** Các chức năng user còn mở được tạm xếp sau, không bị bỏ khỏi phạm vi sản phẩm.', '',
           f'- Thao tác con: **{done}/{total}** nghiệm thu; còn **{total-done} ({result["actions_remaining_percent"]}%)**.',
           f'- Đầu mục công cụ/ngữ cảnh: **{tool_done}/{len(tools)}** đã nghiệm thu mọi thao tác con được liệt kê; còn **{len(tools)-tool_done} ({result["tools_remaining_percent"]}%)**. Đây chưa phải số công cụ đạt toàn bộ UI/UX WHM.',
           f'- Nhóm menu lớn: **{len(groups)}**. Số lượng test, menu mở được hoặc code đã có không tự làm tăng tỷ lệ.', '',
           f'Trạng thái triển khai ghi trong checklist: **{implementation["missing"]} chưa có triển khai theo dòng ({result["implementation_missing_percent"]}%)**, **{implementation["partial"]} một phần**, **{implementation["done"]} có triển khai kỹ thuật**. Đây là đối chiếu theo từng thao tác, không phải đếm module/code nền; có triển khai kỹ thuật vẫn chưa đồng nghĩa đã nghiệm thu UI/parity.', '',
           'Phần trăm là tỷ lệ đếm dòng có trọng số bằng nhau, **không phải** phần trăm khối lượng kỹ thuật hoặc thời gian còn lại. Cột đầu mục tính mọi thao tác con trong catalogue đã nghiệm thu; đánh giá đầy đủ UI/UX theo từng ngữ cảnh nằm riêng trong survey-ui-acceptance.json. Legacy/phụ thuộc môi trường vẫn tính mở cho tới khi chốt phạm vi rõ.', '',
           '| Nhóm admin | Đầu mục hoàn tất/tổng | Thao tác nghiệm thu/tổng | Còn mở | Tỷ lệ còn mở |',
           '|---|---:|---:|---:|---:|']
    out += [f'| {r["group"]} | {r["tools_complete"]}/{r["tools"]} | {r["accepted"]}/{r["actions"]} | {r["remaining"]} | {r["remaining_percent"]}% |' for r in table]
    out += ['', '## Đợt mới nhất', '',
            'Đợt song song15/12: hai subagent làm Modify an Account ba tab và sao chép gói; AGY sửa backup Stop trước send; Codex tích hợp/review/deploy. Frontend437PASS1skip, publicclone/contact/quota-native/passwordtab/mobilePASS. Hai dòng Modify vẫn partial, không thêm strict releases. [Báo cáo](admin-parallel-verification.md).', '',
            'Ngày 15/12: thêm Backup User Selection cho một lượt ba vùng tệp + database MariaDB/PostgreSQL, tiến trình từng bước, dừng khi lỗi/chưa rõ và biên bản JSON. Public fixture xác nhận 3 file + 2 DB snapshot ready; mobile390px PASS. MVP46/255menu; chưa lịch/off-site/full-account backup nên SELECT chỉ partial. [Hướng dẫn và kết quả](admin-backup-run.md).', '',
            'Phiên tăng tốc 3/3 đã deploy workspace database admin (MariaDB/PostgreSQL, DB user, backup), lifecycle extension khai báo và gateway provisioning cố định 10 thao tác; Developer API có OpenAPI và hai GET thử trực tiếp. Native19checks/public5workflow PASS, MVP45/255menu. Không chạy plugin code, chưa paid store/reseller, không phải WHM API shell đầy đủ; các dòng chỉ partial. [Báo cáo phiên3](admin-session-3-verification.md).', '',
            'Phiên tăng tốc 2/3 đã deploy ZIP backup theo vùng, root-only archive, restore-to-private không ghi đè, delete/cleanup hosting và tạo CSR ECDSA-P256. Native17checks/public4workflow PASS; MVP43/255menu. Full-account restore/schedule/off-site và CA issuance/install/renew vẫn mở, ba dòng master chỉ partial. [Báo cáo phiên2](admin-session-2-verification.md).', '',
            'Phiên tăng tốc 1/3: năm màn hình native read-only (mạng/time/software/security/certificates), bảy menu nối vào dữ liệu thật, public desktop/mobile PASS. Sổ MVP có40/255 menu nối workflow cơ bản; tách khỏi full parity. Bảy dòng implementation chuyển partial, không tick mutation từ dữ liệu chỉ xem. [Báo cáo phiên1](admin-session-1-verification.md) · [Kế hoạch3phiên](admin-three-session-plan.md) · [Sổ MVP](admin-mvp.md).', '',
            'Đợt 06 bổ sung native SRV/CAA, typed fields, xác nhận/cancel khi gỡ bản ghi và thu gọn lịch sử DNS. Kiểm public desktop/mobile và truy vấn ngoài VPS qua UDP/TCP; nghiệm thu atomic DNS record DELETE. CREATE/EDIT vẫn partial vì catalogue còn nhiều loại RR khác; không đóng toàn DNS Zone Manager. [Báo cáo đợt06](admin-batch-06-verification.md).', '',
            'Đợt 05 đã triển khai schema6, BIND9 authoritative native, bulk package có CAS, pidfd signal và login Việt/English. Native/public DNS, hai account bulk, hosting process, desktop/mobile và cleanup đã kiểm. DNS/types/owner/DNSSEC, bulk owner/locale/theme và system process parity vẫn partial. [Báo cáo đợt05](admin-batch-05-verification.md).', '',
            'Đợt 04 đã triển khai quota Unlimited=0/reset=null, Feature Manager sáu nhóm native (runtime luôn mở), service operations durable và diagnostics sampling. Nghiệm thu thêm atomic Quota SET + Feature CREATE/DELETE; full WHM contexts vẫn tách riêng. [Báo cáo đợt04](admin-batch-04-verification.md).', '',
            'Lịch sử đợt 03: schema4, initial panel password khi CREATE và công cụ quota/password/contact. Khi đó Quota Unlimited còn mở; đã được bổ sung ở đợt04. OS/SFTP password và domain/locale vẫn thiếu. [Báo cáo đợt03](admin-batch-03-verification.md).', '',
            'Đợt 02 đã triển khai công cụ riêng Account Functions và Packages; nghiệm thu CHANGE package, UNSUSPEND, DELETE hosting và DELETE package. Native quota/recovery, public desktop/mobile và negative PASS. Add/Edit Package đầy đủ, reseller ACL và Keep DNS vẫn mở. [Báo cáo đợt02](admin-batch-02-verification.md).', '',
            'Đợt 01: token manager, diagnostics, jobs và CSV đã kiểm native/public; chỉ EXPORT nghiệm thu release, token full visual/diagnostics/queue semantics vẫn mở. [Báo cáo đợt01](admin-batch-01-verification.md).', '',
            '## Hàng đợi triển khai admin', '',
            '1. Account Information/Functions, Packages và Security: hoàn thiện các luồng quản trị đã có nền tảng.',
            '2. Server Status/System Health/Service Configuration: diagnostics, queue, service management và logs có phân quyền.',
            '3. DNS/SSL, backup/restore, database administration; email giữ thứ tự sau theo yêu cầu tạm hoãn trước đây.',
            '4. Reseller, transfers, IP, clusters, marketplace/plugins/developer gateway, production hardening.', '',
            'Mỗi đợt triển khai phải có báo cáo phần hoàn tất, phần chưa đạt và giới hạn thực tế. Các thao tác restart/kill/reboot/migration phải thử trên fixture/phạm vi phù hợp, không đánh dấu từ màn hình chỉ đọc.', '',
            'Nguồn: [checklist chi tiết](checklist-cpanel-whm.md), [dữ liệu tiến độ](reference/admin-progress.json). Tái tạo bằng `python scripts/build-parity-checklist.py` rồi `python scripts/build-admin-progress.py`.']
    (ROOT / 'docs/admin-progress.md').write_text('\n'.join(out) + '\n', encoding='utf-8')
    print(json.dumps({k: v for k, v in result.items() if k != 'groups'}))


if __name__ == '__main__':
    build()
