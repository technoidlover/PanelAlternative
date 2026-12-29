"""Build the release checklist; implementation evidence never implies UI parity."""
import collections
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
REF = ROOT / 'docs/reference'


def read(name):
    return json.loads((REF / name).read_text(encoding='utf-8'))


def safe(value):
    return str(value).replace('|', '\\|').replace('\n', ' ').strip()


def build():
    originals = read('survey-cpanel-catalog.json') + read('survey-whm-catalog.json')
    additions = read('survey-catalog-additions.json')
    rows = originals + additions
    assert len({r['id'] for r in rows}) == len(rows), 'Duplicate checklist ID'
    mapping = {r['id']: r for r in read('survey-parity-map.json')}
    if (REF/'checklist-implementation-updates.json').exists():
        for ident,update in read('checklist-implementation-updates.json').items():
            assert ident in mapping
            mapping[ident]={**mapping[ident],**update}
    completion_path = REF / 'checklist-completions.json'
    completions = read('checklist-completions.json') if completion_path.exists() else {}
    assert set(completions).issubset({r['id'] for r in rows}), 'Unknown completion ID'
    ui = {r['key']: r for r in read('survey-ui-acceptance.json')}
    ui_keys = {('WHM' if r['id'].startswith('WHM.') else 'CP') + '|' + r['group'] + '|' + r['feature'] for r in rows}
    missing_ui = ui_keys - set(ui)
    # New tools found by the catalog audit remain explicit review tasks.
    for key in missing_ui:
        product, group, feature = key.split('|', 2)
        ui[key] = dict(key=key, product=product, group=group, feature=feature,
                       layout_vi=['Đối chiếu trang công cụ thật với shell WHM hoặc Meridian/Jupiter đúng vai trò.'],
                       fields_vi=['Ghi đủ field, default, validation và phụ thuộc trước khi triển khai.'],
                       actions_vi=['Kiểm đủ thao tác con trong bảng chức năng dưới đây.'],
                       states_vi=['Loading, rỗng, lỗi, thiếu quyền, kết quả và rollback khi có.'],
                       native_ui_status='not_verified', native_ui_note_vi='Mục bổ sung từ audit; chưa nghiệm thu UI trên native.',
                       reference_pages=[], verification_required_vi=['Chụp và mô tả màn hình mẫu, sau đó so sánh native cùng viewport.'])
    structured = []
    for r in rows:
        p = mapping.get(r['id'], dict(status='missing', capabilities=[], note_vi='Mục bổ sung; chưa có đối chiếu source riêng, không suy ra thiếu hoàn toàn backend.', evidence_docs=[]))
        key = ('WHM' if r['id'].startswith('WHM.') else 'CP') + '|' + r['group'] + '|' + r['feature']
        completion=completions.get(r['id'])
        if completion:
            assert completion['ui_accepted'] and completion['native_e2e_accepted'] and completion['evidence_docs']
            assert all((ROOT / doc).is_file() for doc in completion['evidence_docs'])
        structured.append({**r, 'ui_key': key, 'implementation_status': 'done' if completion else p['status'], 'implementation_note_vi': completion['note_vi'] if completion else p['note_vi'],
                           'native_evidence_docs': p['evidence_docs'], 'ui_parity_status': 'accepted_atomic_scope' if completion else 'not_accepted',
                           'native_e2e_status': 'accepted_atomic_scope' if completion else 'not_accepted_for_full_row', 'release_status': 'accepted' if completion else 'open',
                           'completion':completion,
                           'scope_status': 'requires_explicit_scope_decision' if r.get('optional_or_legacy') else 'required',
                           'gate_vi': 'Chỉ đóng khi chức năng đúng vai trò + UI đúng mẫu + native E2E/negative cases + quyền/hạn mức + bằng chứng đều đạt.'})
    done=sum(r['release_status']=='accepted' for r in structured)
    report_date=max((c.get('date','2026-12-07') for c in completions.values()),default='2026-12-07')
    (REF / 'cpanel-whm-release-checklist.json').write_text(json.dumps({'version':3,'date':report_date,'release_done':done,'ui_requirements':list(ui.values()),'items':structured},ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
    out=[]
    def add(s=''):out.append(s)
    add('# Checklist triển khai giống cPanel/WHM — UI và chức năng')
    add()
    add('Cập nhật **07/12/2026**. Checklist này là chuẩn nghiệm thu hiện hành theo yêu cầu chủ dự án: **UI giống cPanel/WHM mẫu và chức năng đầy đủ**, không chỉ đổi theme hay có endpoint. [Khảo sát gốc](khao-sat-cpanel-whm.md) giữ vai trò hồ sơ bằng chứng; [backlog](backlog.md) ghi các mốc kỹ thuật đã làm.')
    add()
    add(f'Kiểm kê hiện có **{len(rows)} thao tác**, gồm {sum(r["id"].startswith("CP.") for r in rows)} cPanel và {sum(r["id"].startswith("WHM.") for r in rows)} WHM, thuộc **{len(ui_keys)} công cụ/ngữ cảnh UI**. Đã bổ sung {len(additions)} thao tác sau rà soát. Đây là inventory để kiểm soát thiếu sót, không khẳng định đã nghiệm thu toàn bộ sản phẩm hay mọi plugin ngoài.')
    add()
    add(f'**{done} thao tác con đã được nghiệm thu đúng phạm vi và tick bên dưới; chưa có nhóm công cụ lớn nào được nghiệm thu toàn bộ UI và hành vi.** Các checkbox khác vẫn mở. Không dùng thao tác con đã đạt để tick nhóm cha; bằng chứng triển khai cũ được giữ riêng.')
    add()
    add('## 1. Phạm vi bắt buộc và cách tick')
    add()
    add('- [ ] WHM admin 2087 dùng shell quản trị theo WHM mẫu; không dùng shell cPanel user rồi đổi nhãn Admin.')
    add('- [ ] cPanel user 2083 có đủ Meridian và Jupiter; cùng chức năng và ranh giới quyền, khác bố cục theo từng mẫu.')
    add('- [ ] Mỗi công cụ có đầy đủ trường, tùy chọn, thao tác, quy trình và trạng thái. Không lấy trang read-only thay cho CRUD của user.')
    add('- [ ] UI khớp cấu trúc, vị trí, thứ bậc, khoảng cách, font/cỡ chữ, màu, icon, bảng/form/dialog và hành vi; giữ thương hiệu sản phẩm riêng. Đổi màu/sidebar không đủ.')
    add('- [ ] Các mục hiện không bật/có license/role khác trên mẫu vẫn nằm trong danh mục và yêu cầu kiểm tra môi trường phù hợp; không đánh N/A hoặc bỏ khỏi scope chỉ vì lần khảo sát chưa thấy.')
    add('- [ ] Chỉ loại bỏ giao diện đã retired hoặc tính năng vendor khỏi phạm vi khi có quyết định sản phẩm rõ ràng, ghi lý do và phương án tương đương. Mặc định không loại bỏ âm thầm.')
    add('- [ ] Mọi user được dùng toàn bộ runtime hệ thống hỗ trợ; package giới hạn tài nguyên, không giới hạn loại runtime. Python/Go/Rust và version adapters mới cũng theo nguyên tắc này.')
    add()
    add('| Trạng thái | Dùng để kết luận gì |')
    add('|---|---|')
    add('| Implementation: đã có / một phần / chưa đối chiếu | Có mã và hồ sơ kỹ thuật; không tự suy ra giống UI hoặc đủ tính năng. |')
    add('| UI: chưa nghiệm thu | Cần so ảnh và thao tác đúng mẫu, đúng role/theme và trạng thái. |')
    add('| E2E: chưa nghiệm thu đủ dòng | Có thể đã có test một phần; cần đủ happy/negative/lifecycle và hậu điều kiện của dòng. |')
    add('| `[x]` release | Chỉ tick sau khi cả implementation + UI + native E2E + quyền/quota + bằng chứng đều đạt. |')
    add()
    add('Không dùng số test, số API, số feature flags, số menu link hoặc tỷ lệ checkbox làm phần trăm hoàn thành dự án.')
    add()
    add('### Mốc triển khai mới đã kiểm chứng')
    add()
    add('Các mốc cũ là lịch sử của từng đợt; hiện trạng được xác định bằng completion ledger và bằng chứng mới nhất, không suy từ menu/test count.')
    add('- [x] Admin đợt05: schema6, BIND9 authoritative native + public DNS create/edit/remove/delete, bulk package có CAS4điều kiện, pidfd process signals và login Việt/English. 294 control/218 root-node/358 frontend PASS; public desktop/mobile và fixture cleanup đã kiểm. Các tool vẫn partial khi thiếu owner/RR/DNSSEC/WHM fields. [Bằng chứng](admin-batch-05-verification.md).')
    add('- [x] Admin đợt04: Feature Manager sáu nhóm native với runtime luôn mở, quota hữu hạn/Unlimited/reset, dịch vụ durable và diagnostics/usage sampling. Nghiệm thu atomic Quota SET + Feature CREATE/DELETE; không đóng toàn bộ WHM contexts. [Bằng chứng](admin-batch-04-verification.md).')
    add('- [x] Admin đợt03: CREATE kèm password panel tùy chọn atomic/HMAC, trang riêng quota finite/password/contact; schema4 + backup/rollback rehearsal, native quota/recovery/login/revoke và public desktop/mobile/503 retry đã kiểm. Chỉ nghiệm thu CREATE; Quota Unlimited, OS password và domain/locale vẫn mở. [Bằng chứng](admin-batch-03-verification.md).')
    add('- [x] Admin đợt02: trang riêng đổi gói/đình chỉ/terminate, Add/Edit/Delete Package; native quota503→200 tự phục hồi và public desktop/mobile/negative đã kiểm. Nghiệm thu riêng CHANGE/UNSUSPEND/DELETE hosting/DELETE package; các trường thiếu, reseller ACL và Keep DNS vẫn mở. [Bằng chứng](admin-batch-02-verification.md).')
    add('- [x] Admin đợt 01: native token manager tạo/sửa/thu hồi, diagnostics services/swap/disks/processes, jobs monitor và CSV toàn bộ trang theo bộ lọc đã triển khai/kiểm public. Chỉ tick release EXPORT; token UI toàn bộ, monitored probes, process tree/CPU %, iostat rates và queue semantics WHM còn mở. [Bằng chứng](admin-batch-01-verification.md), [tiến độ admin](admin-progress.md).')
    for text in [
        'WHM shell riêng ở 2087: header hostname/OS/load, nhóm công cụ theo mẫu, menu Expand/Collapse và search. Công cụ chưa có bị vô hiệu hóa và ghi rõ; chưa đạt toàn bộ shell parity.',
        'WHM Favorites thêm/gỡ và lưu qua reload; giao diện đã kiểm native public, không chứa thông tin xác thực trong storage.',
        'User 2083 tự quản MariaDB/PostgreSQL: tạo/xóa database, tạo/xóa user, đổi mật khẩu; ownership/scopes/CSRF/idempotency và job refresh được kiểm chứng. Chưa có rename/check/repair/custom grants, user độc lập nhiều DB hoặc phpMyAdmin.',
        'Tái sử dụng API/worker/native database hiện có và Lucide React cho icon; chưa triển khai Adminer/phpMyAdmin chỉ vì đã tìm thấy phần mềm nguồn mở.'
    ]:add('- [x] '+text)
    add('- [x] File Manager mốc 06/12: rename/copy/move cùng vùng dưới UID tenant, không ghi đè, version/ownership/CSRF, kiểm native và public hai theme; [bằng chứng](file-transfers-verification.md).')
    add('- [x] File Manager 07/12: toolbar chọn một mục, cây thư mục tải lười, dialog có focus/Tab/Escape/pending, preflight move/rename giới hạn đường dẫn con. Đã đối chiếu hộp thoại mẫu 11.138.0.37; kiểm native/public. Chưa tick ba dòng release vì hình thức tổng thể/cột/quy trình đầy đủ còn khác mẫu; [bằng chứng](file-workspace-verification.md).')
    add('- [x] Permissions rwx đơn mục 0000–0777: mode thật, ma trận/ba ô số theo mẫu, owner giữ nguyên, khôi phục 0000, pinned descriptor dưới UID tenant và version có raw mode. Nghiệm thu đúng một thao tác con; [bằng chứng](file-permissions-verification.md).')
    add('- [x] ZIP đơn nguồn: nén, preview readonly đã kiểm CRC và giải nén vào thư mục mới, UID/budget/path/stage; native/public hai theme PASS. COMPRESS/EXTRACT vẫn partial cho định dạng và quy trình còn thiếu; [bằng chứng](file-zip-verification.md).')
    add('- [x] Chọn nhiều mục/chọn tất cả/bỏ chọn và nén chung ZIP nhiều nguồn cùng thư mục; frozen manifest/version, budget chung và stale toàn yêu cầu đã kiểm native/public hai theme. COMPRESS/EXTRACT giữ partial; [bằng chứng](file-multi-zip-verification.md).')
    add('- [x] Editor CodeMirror 6 MIT: số dòng/syntax/search-replace/undo-redo/wrap/Ctrl-S, byte gate/readonly, newline và lazy fallback/CSP nonce đã kiểm native/public hai theme. EDIT_TEXT vẫn partial cho encoding/UI; [bằng chứng](file-code-editor-verification.md), [nguồn mở](opensource-integrations.md).')
    add('- [x] Track DNS Domain Lookup bằng miekg/dns BSD3: native/public hai theme, resolver DNS thật, ownership/errors/cancel/limits; nghiệm thu đúng LOOKUP. Trace Route/Zone Editor và toàn UI vẫn mở; [bằng chứng](dns-lookup-verification.md).')
    add('- [x] SHOW_HIDDEN: Settings/dotfiles list-tree, boolean preference, visible-only selection và draft/dirty guard đã kiểm public hai theme; mọi fixture SHA native giữ nguyên. Chỉ nghiệm thu SHOW_HIDDEN; [bằng chứng](file-hidden-verification.md).')
    add('- [x] CREATE_FILE: toolbar/dialog name-parent, empty native exclusive bốn vùng, conflict/path/pending/timeout, bảo toàn original và editor khác; public hai theme/mobile PASS. Chỉ nghiệm thu CREATE_FILE; [bằng chứng](file-create-verification.md).')
    add('- [x] CREATE_DIRECTORY: cùng dialog name-parent với file, bỏ form inline; native empty bốn vùng đúng mode0755/0700, collision/path/pending/draft, public hai theme/mobile và Create File regression PASS. Chỉ nghiệm thu CREATE_DIRECTORY; [bằng chứng](directory-create-verification.md).')
    add('Bằng chứng: [WHM/database verification](whm-database-verification.md). Những dấu tick mốc này xác nhận mô tả hẹp; trạng thái từng thao tác chuẩn nằm ở phần 5.')
    add()
    add('## 2. Kiểm tra chi tiết bản mẫu và giới hạn bằng chứng')
    add()
    add('**Quan sát mới 07/12:** server mẫu đã lên 11.138.0.37. Đã mở File Manager và các dialog Copy/Rename/Move rồi Cancel, không submit mutation. [Báo cáo và giới hạn](file-workspace-verification.md). Các bản ghi 11.138.0.36 dưới đây là baseline lịch sử, không bị ghi đè.')
    add()
    add('Chuẩn bản cài đặt: **cPanel & WHM 11.138.0.36 trên 118.27.117.204**. Nguồn chính thức: [WHM interface](https://docs.cpanel.net/whm/the-whm-interface/the-whm-interface/), [Jupiter interface](https://docs.cpanel.net/cpanel/the-cpanel-interface/the-cpanel-interface/), [Meridian navigation](https://docs.cpanel.net/cpanel/meridian/getting-started/navigating-meridian/). Mỗi công cụ có link tài liệu riêng trong phần chi tiết.')
    add()
    add('Đợt trước đã có 230 API/probe, 26 trang WHM và 76 lần điều hướng cPanel; không phải mọi thao tác đều đã test thành công. [Ledger đã review](reference/survey-live-evidence.json) giữ PASS API, postcondition, FAILED và INCONCLUSIVE riêng. 17 lỗi browser của đợt trước là chưa xác minh, không phải bằng chứng tính năng thiếu.')
    add()
    for filename in ['checklist-reference-cpanel.json','checklist-reference-whm.json','checklist-reference-meridian.json']:
        p=REF/filename
        if not p.exists():continue
        data=read(filename);pages=data.get('pages',[]);counts=collections.Counter(r['result'] for r in pages)
        add(f'- [Quan sát mới — {data.get("product",filename)}](reference/{filename}): {len(pages)} trang/hub; '+', '.join(f'{n} {k}' for k,n in counts.items())+'. Chỉ đọc UI, không submit cấu hình hệ thống.')
    add('- [Audit phạm vi và nguồn bổ sung](reference/survey-scope-audit.json); [tiêu chí UI từng công cụ](reference/survey-ui-acceptance.json).')
    add('- [Cleanup tài khoản thử và kiểm metadata trước/sau](reference/checklist-reference-cleanup.json). Tài khoản đang có không được dùng để ghi dữ liệu thử.')
    add('- [Retry Jupiter sau khi đổi fixture sang Meridian](reference/checklist-reference-deep-retry.json) giữ riêng lỗi 404 do đường theme không còn phù hợp; không dùng để kết luận sản phẩm không có tính năng hoặc ghi đè quan sát ban đầu.')
    for filename in ['checklist-reference-cpanel.json','checklist-reference-whm.json','checklist-reference-meridian.json']:
        if not (REF/filename).exists():continue
        data=read(filename);unresolved=[p['name']+' ('+p['result']+')' for p in data.get('pages',[]) if p['result']!='UI_OBSERVED_NOT_SUBMITTED']
        if unresolved:add('- Chưa đủ bằng chứng '+data['product']+': '+'; '.join(unresolved)+'. Cần mở lại đúng theme/trạng thái và xác minh UI con.')
    add()
    add('Mục chưa thấy trong menu không đồng nghĩa không có tính năng. Trang mới mở, selector bước đầu, API trả 200 hay test trên máy cPanel không chứng minh native đã hoàn thành. Global reboot/firewall/service changes/restore chưa thực thi trong đợt rà UI này.')
    add()
    add('## 3. Nghiệm thu UI chung — bắt buộc trước khi đóng công cụ')
    add()
    shells={
        'Login admin/user':[
            'Đối chiếu hai trang mẫu riêng: nhận diện dịch vụ, username/password, nút Log in, focus/Enter, lỗi và trạng thái chờ.',
            'Bổ sung đổi ngôn ngữ, MFA/recovery khi backend sẵn sàng; phương thức tích hợp không chiếm form mặc định. Login mới đã gọn nhưng chưa đủ các trạng thái/chức năng này.',
            'So sánh screenshot mẫu và native cùng kích thước; việc đã có hai input không đủ tick giống cPanel.'
        ],
        'WHM admin 2087':[
            'Header theo ngữ cảnh máy chủ/version/user, search features và accounts, notifications, user menu/logout, help và điều hướng về Home.',
            'Sidebar đúng hierarchy nhóm/công cụ WHM; search giữ quyền và đưa đến đúng công cụ, account actions giữ đúng account context.',
            'Home có phần việc cần xử lý, favorites, statistics/server monitoring và Tools theo mẫu, số liệu thật; phần chưa làm phải triển khai trước nghiệm thu.',
            'Account lists/forms/packages/services/backups không bị gộp thành vài trang tổng quát; wizard và trang con có đường dẫn/back/breadcrumb nhất quán.'
        ],
        'Jupiter user 2083':[
            'Header và Main Menu đúng ngữ cảnh user; Tools theo nhóm, feature search, user menu, help/notifications và logout.',
            'General Information và Statistics ở vị trí/phân cấp tương ứng mẫu; dữ liệu đúng hosting, không có số giả.',
            'Đúng các trang Tools riêng và thao tác con; nhóm có thể đóng/mở theo hành vi được quan sát. Preferences/reset settings/theme switch giữ dữ liệu và trạng thái.',
            'Các màn quản lý file, DB, mail, domains dùng bố cục/form/table chuẩn cùng tool, không chỉ thẻ mô tả hoặc thông tin read-only.'
        ],
        'Meridian user 2083':[
            'Dashboard đúng các vùng Action Required, Suggested Next Actions, Resource Usage và Account Overview theo trạng thái tài khoản.',
            'Header có tìm kiếm/command palette, help, notification, display preferences và user menu; sidebar/hub đúng mẫu.',
            'Hubs Websites & Apps, Email, Files, Databases, Security, Performance có màn chi tiết và hành động thật, không chỉ đổi cách gom link Jupiter.',
            'Chuyển về classic Jupiter và các preference phải làm việc đúng quyền, giữ account context và không mất dữ liệu đang sửa.'
        ],
        'Text, trạng thái và responsive':[
            'Duy trì tên tiếng Anh cPanel chuẩn làm từ khóa/nhãn tương đương; bản Việt ngắn gọn và nhất quán. Không đưa thông tin nội bộ API/token/schema vào helper chính.',
            'Đủ loading/empty/error/validation/permission/suspend/quota/success, disabled reason, confirm delete và phản hồi tác vụ dài; không fake nút hoạt động.',
            'Form có label/default/help, required/password generator/show-hide nếu công cụ mẫu có; list có đúng columns/filter/search/sort/pagination/bulk action của công cụ.',
            'Kiểm keyboard/focus/Escape/Enter/tab order/contrast; desktop 1440, tablet 900, mobile 390 không tràn; overlay/scroll và thao tác cảm ứng đúng.',
            'Chụp từng trang với cùng viewport và fixture tương ứng. Chỉ mask dữ liệu động, không mask khác biệt UI; mọi khác biệt cần ghi và sửa trước khi chấp nhận.'
        ]}
    for shell,checks in shells.items():
        add('### '+shell);add()
        for check in checks:add('- [ ] '+check)
        add()
    add('### Luồng liên thông admin ↔ user và các bề mặt ngoài form');add()
    for check in [
        'Đổi package/quota/suspend từ WHM phản ánh đúng trên 2083, runtime/process/database và trạng thái phục hồi; không chỉ đổi nhãn.',
        'Feature Manager/ACL/reseller ownership điều khiển đúng công cụ và hành động user; không được dùng feature list để giới hạn loại runtime theo gói.',
        'SSO 2087→2083 đúng account/quyền/expiry/revoke; cookie/session không dùng chéo vai trò; không mất account context khi quay lại.',
        'API bán hosting, WHM/UAPI compatibility adapters và SDK có OpenAPI/error semantics, permissions, idempotency, pagination/rate limits và callback; không suy ra từ UI routes.',
        'Kiểm tác động thật trên HTTP/HTTPS, SMTP/IMAP/webmail, FTP/FTPS/SFTP, DNS/ACME, cron, WebSocket terminal, daemon/config/reboot/queue theo công cụ; UI thành công chưa đủ.',
        'Mỗi app chạy đúng UID, runtime/version binding và sandbox; CPU/RAM/PIDs/I/O/concurrency/disk/inode/bandwidth/email/DB accounting có kiểm chứng khi thuộc package.',
        'Ngôn ngữ, timezone, đơn vị quota, giới hạn tối đa, lỗi và validation nhất quán giữa hai theme, các role và API; kiểm concurrent edits, failure/retry/restart/restore.'
    ]:add('- [ ] '+check)
    add()
    add('## 4. Danh mục theo nhóm và công cụ')
    add()
    add('| Sản phẩm / nhóm | Công cụ/ngữ cảnh | Thao tác | Thao tác con đã nghiệm thu |')
    add('|---|---:|---:|---:|')
    for product in ['CP','WHM']:
        for group in dict.fromkeys(r['group'] for r in rows if r['id'].startswith(product+'.')):
            entries=[r for r in rows if r['id'].startswith(product+'.') and r['group']==group]
            accepted=sum(r['id'] in completions for r in entries)
            add(f'| {product} / {group} | {len(set(r["feature"] for r in entries))} | {len(entries)} | {accepted} |')
    add()
    add('### Những khoảng trống vẫn cần khảo sát tiếp');add()
    audit=read('survey-scope-audit.json')
    for reason in audit.get('not_exhaustive_reasons',[]):add('- [ ] '+safe(reason))
    add('749 là số thao tác đã ghi nhận, không phải chứng nhận không còn thao tác nào khác. Mọi phát hiện thêm phải được thêm ID, source và acceptance trước khi đóng nhóm. Các mục licensed/vendor/retired vẫn phải được xử lý theo chính sách scope ở phần 1.');add()
    add('## 5. Checklist từng công cụ: UI + thao tác con')
    add()
    labels={'done':'Đã có bằng chứng kỹ thuật','partial':'Một phần','missing':'Chưa đối chiếu/thiếu triển khai'}
    for product in ['CP','WHM']:
        add('### '+('cPanel / 2083' if product=='CP' else 'WHM / 2087'));add()
        entries=[r for r in structured if r['id'].startswith(product+'.')]
        for group in dict.fromkeys(r['group'] for r in entries):
            add('#### '+group);add()
            group_rows=[r for r in entries if r['group']==group]
            for feature in dict.fromkeys(r['feature'] for r in group_rows):
                items=[r for r in group_rows if r['feature']==feature];u=ui[product+'|'+group+'|'+feature]
                add('##### '+feature);add()
                add('- [ ] **Nghiệm thu toàn công cụ:** UI đúng mẫu + đầy đủ thao tác dưới đây + native E2E và quyền/hạn mức.');
                ui_status={'partial':'Một phần','missing':'Chưa có','not_verified':'Chưa kiểm chứng','unverified':'Chưa kiểm chứng'}.get(u['native_ui_status'],u['native_ui_status'])
                add('  - UI native hiện tại: '+safe(ui_status)+' — '+safe(u['native_ui_note_vi']))
                for key,label in [('layout_vi','Bố cục'),('fields_vi','Trường/tùy chọn'),('actions_vi','Thao tác UI'),('states_vi','Trạng thái'),('verification_required_vi','Bằng chứng cần có')]:
                    for text in u.get(key,[]):add(f'- [ ] {label}: {safe(text)}')
                for page in u.get('reference_pages',[]):
                    if page.startswith('/'):
                        add(f'- Route mẫu trên máy tham chiếu: `{safe(page)}` (cần phiên đăng nhập hợp lệ).')
                    else:
                        target=page if page.startswith('http') else '../'+page.split('#',1)[0]
                        add(f'- Mẫu tham chiếu: [{safe(page)}]({target})')
                add()
                for r in items:
                    add(f'- [{"x" if r["completion"] else " "}] **`{r["id"]}`** · {r["priority"]} · {safe(r["description_vi"])}')
                    add(f'  - Backend/native: **{labels[r["implementation_status"]]}**. {safe(r["implementation_note_vi"])}')
                    add('  - Nghiệm thu chức năng: '+safe(r['acceptance_vi']))
                    if r['completion']:
                        add('  - Đã nghiệm thu thao tác con: '+safe(r['completion']['note_vi'])+'; '+', '.join(f'[{Path(doc).name}](../{doc})' for doc in r['completion']['evidence_docs'])+'. Nhóm cha vẫn chưa đạt nếu còn mục mở.')
                    else:
                        add('  - Cổng đóng: đúng role/theme; UI đạt mục trên; test native với hậu điều kiện + validation/thiếu quyền/cross-tenant/quota/lifecycle áp dụng; có ảnh và log. Trạng thái release: **chưa nghiệm thu**.')
                    if r.get('dependencies'):add('  - Phụ thuộc: '+'; '.join(map(safe,r['dependencies']))+'.')
                    if r.get('optional_or_legacy'):add('  - Scope chưa được loại trừ: '+safe(r['optional_or_legacy'])+'. Cần kiểm phiên bản/license/role hoặc quyết định thay thế rõ ràng.')
                    add(f'  - [Tài liệu công cụ]({r["doc_url"]}); bằng chứng backend: '+(', '.join(f'[{Path(p).name}](../{p})' for p in r['native_evidence_docs'] if p!='docs/reference/survey-native-evidence.json') or '[inventory gốc](reference/survey-native-evidence.json)')+'.')
                add()
    add('## 6. Phần mở rộng bắt buộc của Hosting Native')
    add()
    add('Các mục này bổ sung cPanel, không thay thế mục cPanel còn thiếu và không được dùng để bù tiến độ UI.')
    for text in [
        'Tất cả runtime mở cho tất cả user. Đã chạy static/PHP/Node/Java/.NET thật; còn nhiều phiên bản, nhiều app/runtime cùng hosting, build/deploy/env/logs/rollback và Python/Go/Rust.',
        'MariaDB/PostgreSQL/MongoDB/SQL Server đủ CRUD/grants/import/export/backup/restore theo user. Hiện MariaDB/PostgreSQL có nền tảng admin; MongoDB/SQL Server chưa có.',
        'Resource isolation kiểu CloudLinux: CPU/RAM/PIDs/I/O/disk/inode, accounting DB/mail, process/filesystem/network isolation, noisy-neighbor và quota recovery; phải có kiểm chứng.',
        'API bán hosting: một email nhiều tài khoản, username/package-name provisioning, đổi gói/quota recovery, suspend/unsuspend/delete, one-use admin/user login, list/status, scopes/IP/idempotency/audit/webhook đầy đủ.',
        'Plugin SDK/lifecycle/signatures/capabilities, store/entitlement/billing và developer gateway/portal/OpenAPI/versioning/webhook signing/rate limit; đủ install/update/rollback/uninstall/revoke.',
        'Benchmark, upgrade/restore rehearsal, monitoring/alerting, multi-node/mTLS và production acceptance.'
    ]:add('- [ ] '+text)
    add()
    add('## 7. Thứ tự triển khai và quy trình cập nhật')
    add()
    for text in [
        'P0: hoàn thiện ba shell WHM/Meridian/Jupiter và login/locale/MFA/recovery; bộ ảnh chuẩn, routes và trạng thái cho từng công cụ.',
        'P0: account/package/feature manager, quyền user CRUD database/website và file manager đủ thao tác; runtime không bị package gate.',
        'P1: domain/DNS/SSL, cron/Git/deploy, backup account và quản trị service/security/metrics; email vẫn bắt buộc trong sản phẩm đầy đủ dù được tạm hoãn thứ tự thực hiện.',
        'P2: reseller/transfer/cluster/multi-node, marketplace/plugins/gateway và engines/runtime mở rộng.',
        'Mỗi PR/mốc phải ghi ID, đường UI, API/worker, migration/rollback, test positive/negative, ảnh cùng viewport và giới hạn còn lại. Không tick nhóm cha khi còn thao tác con chưa đạt.'
    ]:add('- [ ] '+text)
    add()
    add('Dữ liệu máy đọc: [release checklist v2](reference/cpanel-whm-release-checklist.json). Tái tạo bằng `python scripts/build-parity-checklist.py`; generator không SSH, thay UI hay tự tick hoàn thành. Các hồ sơ 171 control/176 frontend/native runtime ở [mốc runtime/login](tenant-runtime-verification.md) vẫn có giá trị cho đúng phạm vi, chưa đủ đóng toàn công cụ cPanel.')
    dest=ROOT/'docs/checklist-cpanel-whm.md';dest.write_text('\n'.join(out)+'\n',encoding='utf-8')
    print(json.dumps({'file':str(dest),'actions':len(rows),'ui_contexts':len(ui_keys),'added':len(additions),'release_done':done,'ui_review_fallbacks':len(missing_ui),'lines':len(out)}))


if __name__=='__main__':build()
