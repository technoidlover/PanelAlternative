"""Build the dated cPanel/WHM survey from evidence, without contacting servers."""
import argparse
import collections
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
REF = ROOT / 'docs/reference'


def read(path):
    return json.loads(path.read_text(encoding='utf-8'))


def write(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')


def clean(value):
    if isinstance(value, dict):
        return {k: clean(v) for k, v in value.items()}
    if isinstance(value, list):
        return [clean(v) for v in value]
    if isinstance(value, str):
        value = re.sub(r'/cpsess\d+', '/[session]', value)
        value = re.sub(r'svy1af7a688(?:_[a-zA-Z0-9]+)?', '[fixture]', value)
        value = value.replace('svypkg_1af7a688', '[fixture-package]')
    return value


def normalize_evidence(raw):
    rows = []
    for original in raw:
        row = clean(original.copy())
        row['observed_result'] = row['result']
        if row['kind'] == 'API2' and row['function'] == 'fileop' and not row.get('verification'):
            row.update(result='INCONCLUSIVE', verification='outer_envelope_only')
            row['review_note_vi'] = 'Probe ban đầu chỉ đọc envelope; không chứng minh kết quả thao tác bên trong. Dùng postcondition riêng để kết luận.'
        if row['id'] in ('LIVE-182', 'LIVE-225'):
            row.update(result='INCONCLUSIVE', verification='prerequisite_failed')
            row['review_note_vi'] = 'Điều kiện tiền đề chưa thành công; không dùng kết quả này để kết luận từ chối quyền hoặc đình chỉ HTTP.'
        if row['result'] == 'FAILED':
            err = row.get('error', '')
            if 'Unknown app' in err or 'could not find the function' in err:
                row['classification'] = 'probe_api_name_mismatch'
            elif 'does not support' in err or 'do not have the feature' in err:
                row['classification'] = 'environment_disabled'
            elif row['function'] == 'ftps_upload_download':
                row['classification'] = 'transport_connection_refused'
            else:
                row['classification'] = 'probe_or_postcondition_unresolved'
        rows.append(row)
    return rows


def title(name):
    return name.replace('_', ' ').title() if name.isupper() else name


def flat(text):
    return str(text).replace('|', '\\|').replace('\n', ' ').strip()


def link(path):
    return f'[{path}](../{path})'


def related_live(feature, rows):
    # These are feature-level leads, never assertions that every child passed.
    names = {
        'FILE_MANAGER': ['Fileman', 'file_content_roundtrip', 'file_copy_rename', 'file_chmod', 'file_zip'],
        'MYSQL': ['Mysql', 'mysql_authenticated_roundtrip', 'mysql_privilege_denial'],
        'MYSQL_USER': ['Mysql', 'mysql_authenticated_roundtrip', 'mysql_privilege_denial'],
        'POSTGRESQL': ['Postgresql'], 'FTP': ['Ftp', 'ftps_upload_download'],
        'FTP_CONNECTIONS': ['list_sessions'], 'ACCOUNTS': ['Email', 'imap_append_read', 'smtp_local_submission_delivery'],
        'FORWARDERS': ['list_forwarders', 'add_forwarder', 'delete_forwarder'],
        'AUTORESPONDERS': ['list_auto_responders', 'add_auto_responder', 'delete_auto_responder'],
        'CRON': ['Cron', 'cron_schedule_stored'], 'ZONE_EDITOR': ['parse_zone', 'addzonerecord', 'dns_txt_postcondition'],
        'DELIVERABILITY': ['validate_current_dkims', 'validate_current_spfs', 'validate_current_dmarcs'],
        'SSL_STATUS': ['installed_hosts', 'get_autossl_excluded_domains'],
        'SSL_TLS': ['SSL'], 'MFA': ['TwoFactorAuth'], 'API_TOKENS': ['Tokens'],
        'BACKUP': ['Backup'], 'DISK_USAGE': ['StatsBar'], 'RESOURCE_USAGE': ['ResourceUsage'],
        'USER_MANAGER': ['UserManager'], 'TEAM_MANAGER': ['Team'], 'GIT': ['VersionControl'],
        'PASSENGER': ['PassengerApps'], 'DIRECTORY_PRIVACY': ['DirectoryPrivacy'],
        'List Accounts': ['listaccts', 'accountsummary'], 'List Suspended Accounts': ['listsuspended'],
        'Create a New Account': ['createacct'], 'Modify an Account': ['modifyacct', 'account_contact_postcondition'],
        'Manage Account Suspension': ['suspendacct', 'unsuspendacct', 'website_fixture_http', 'suspend_website_http', 'unsuspend_website_http'],
        'Terminate Accounts': ['removeacct'], 'Upgrade/Downgrade an Account': ['changepackage'],
        'Add a Package': ['addpkg'], 'Edit a Package': ['editpkg'], 'Delete a Package': ['killpkg'],
        'Feature Manager': ['get_featurelists', 'get_featurelist_data'],
        'DNS Zone Manager': ['dumpzone', 'dns_txt_postcondition'],
        'Mail Queue Manager': ['fetch_mail_queue'], 'Manage AutoSSL': ['get_autossl_providers', 'get_autossl_metadata'],
        'MultiPHP Manager': ['php_get_installed_versions', 'php_get_vhost_versions'],
        'Backup Configuration': ['backup_config_get'], 'Backup Restoration': ['backup_date_list'],
        'Service Status': ['servicestatus'], 'Show Current Disk Usage': ['getdiskusage'],
        'Server Information': ['version', 'installed_versions'],
    }
    keys = names.get(feature, [])
    candidates = [r for r in rows if r.get('module') in keys or r['function'] in keys]
    # Postconditions first; retain both pass and failure evidence.
    candidates.sort(key=lambda r: (r['kind'] != 'POSTCHECK', r['id']))
    return [r['id'] for r in candidates[:12]]


def build():
    parser = argparse.ArgumentParser()
    parser.add_argument('--live-input', type=Path)
    args = parser.parse_args()
    live_path = REF / 'survey-live-evidence.json'
    if args.live_input:
        live = normalize_evidence(read(args.live_input))
        write(live_path, live)
    else:
        live = read(live_path)
    cp = read(REF / 'survey-cpanel-catalog.json')
    whm = read(REF / 'survey-whm-catalog.json')
    native = read(REF / 'survey-native-evidence.json')[:117]
    parity = {r['id']: r for r in read(REF / 'survey-parity-map.json')}
    catalog = cp + whm
    assert len(catalog) == len({r['id'] for r in catalog}) == len(parity) == 707
    assert set(parity) == {r['id'] for r in catalog}
    for r in catalog:
        assert parity[r['id']]['status'] in ('done', 'partial', 'missing')
    stats = collections.Counter(r['status'] for r in parity.values())
    ui_cp = read(REF / 'survey-cpanel-pages.json')
    ui_whm = read(REF / 'survey-whm-pages.json')
    source_urls = sorted({r['doc_url'] for r in catalog})
    source_ids = {u: f'S{i:03}' for i, u in enumerate(source_urls, 1)}
    status_name = {'done': 'Đã có trong native', 'partial': 'Một phần', 'missing': 'Chưa có bằng chứng triển khai'}
    risk_name = {'read': 'Chỉ đọc', 'fixture': 'Chỉ đối tượng thử', 'global': 'Cấu hình/toàn máy chủ'}
    combined = []
    for row in catalog:
        p = parity[row['id']]
        combined.append({**row, 'native_status': p['status'], 'native_capabilities': p['capabilities'],
                         'native_note_vi': p['note_vi'], 'native_evidence_docs': p['evidence_docs'],
                         'reference_related_attempts': related_live(row['feature'], live),
                         'reference_acceptance': 'NOT_ASSERTED_PER_ROW'})
    write(REF / 'survey-checklist.json', combined)
    lines = []
    def add(text=''):
        lines.append(text)
    add('# Khảo sát cPanel/WHM và checklist Hosting Native')
    add()
    add('**Checklist nghiệm thu hiện hành:** [UI giống cPanel/WHM và chức năng đầy đủ](checklist-cpanel-whm.md). Tài liệu này giữ snapshot khảo sát gốc; không dùng nhãn native done của snapshot để tick release parity.')
    add()
    add('Ngày chốt: **06/12/2026, Asia/Saigon**. Đây là baseline khảo sát để lập kế hoạch thay thế các checklist chức năng quá gộp trước đây. Phiên này tạo tài liệu và bằng chứng; chưa sửa hay triển khai lại UI/backend ứng dụng.')
    add('Quyết định sản phẩm cập nhật sau khảo sát: mọi tài khoản hosting được dùng toàn bộ runtime hệ thống hỗ trợ; package không giới hạn loại runtime. Trạng thái 707 dòng bên dưới là snapshot khảo sát, không tự cập nhật theo các đợt triển khai sau. Xem [kiểm chứng runtime self-service và login](tenant-runtime-verification.md) cho mốc tiếp theo.')
    add()
    add('## 1. Phạm vi, cách đọc và kết luận')
    add()
    add(f'Danh mục gồm **707 thao tác kiểm kê: 264 cPanel, 443 WHM**, chia theo nhóm → công cụ → thao tác. Đối chiếu native hiện ghi **{stats["done"]} đã có, {stats["partial"]} một phần, {stats["missing"]} chưa có bằng chứng triển khai**. Các con số mô tả checklist này, không phải phần trăm hoàn thành sản phẩm hay cam kết bao phủ mọi plugin của nhà cung cấp.')
    add()
    add('Danh mục được tổng hợp từ tài liệu chính thức, menu/trang trên máy mẫu và API được cài thực tế. Bao gồm mục tùy chọn, plugin thương mại và legacy để không bỏ sót khi quyết định phạm vi; những mục này phải được duyệt phạm vi trước khi thành yêu cầu phát hành. Không sao chép mã, biểu tượng hay nhãn hiệu độc quyền; giữ thuật ngữ nghiệp vụ quen thuộc và hành vi đã được kiểm chứng.')
    add()
    add('| Sản phẩm | Đã có | Một phần | Chưa có bằng chứng | Tổng |')
    add('|---|---:|---:|---:|---:|')
    for label, rows in [('cPanel', cp), ('WHM', whm)]:
        counts = collections.Counter(parity[r['id']]['status'] for r in rows)
        add(f'| {label} | {counts["done"]} | {counts["partial"]} | {counts["missing"]} | {len(rows)} |')
    add()
    add('| Ký hiệu | Ý nghĩa |')
    add('|---|---|')
    add('| `[x] Đã có` | Có bằng chứng source/verification native cho đúng thao tác; không đồng nghĩa UI giống cPanel, không khẳng định vừa chạy lại acceptance trên VPS. |')
    add('| `[ ] Một phần` | Đã có nền tảng nhưng thiếu hành vi, vai trò, phạm vi hoặc UI. Xem giới hạn từng dòng. |')
    add('| `[ ] Chưa có bằng chứng` | Chưa tìm thấy triển khai tương ứng trong inventory; cần thực hiện hoặc xác minh thêm. |')
    add('| API / POSTCHECK / UI_OPEN | API trả trạng thái / đã kiểm tra hậu điều kiện / chỉ mở quan sát trang. Ba mức này không thay thế nhau. |')
    add('| INCONCLUSIVE / FAILED | Không đủ điều kiện kết luận / lần probe không đạt. Có thể là lỗi tham số hoặc môi trường; không tự suy ra sản phẩm không hỗ trợ. |')
    add()
    add('**Khoảng cách UI còn lớn:** chọn được hai theme không chứng minh giống Meridian/Jupiter. WHM ở 2087 là shell quản trị riêng; Meridian/Jupiter là giao diện cPanel người dùng ở 2083. Native hiện chưa đạt cấu trúc điều hướng WHM, độ phủ công cụ hay thành phần đăng nhập của mẫu. Kết quả tải lại public cho thấy cùng bundle `index-DaU-xpex.js` / `index-DZkmWoOI.css` trên hai cổng; không có bằng chứng để quy lỗi người dùng nhìn thấy giao diện cũ cho cache.')
    add()
    add('## 2. Máy mẫu, bằng chứng và giới hạn khảo sát')
    add()
    add('- Máy mẫu: `118.27.117.204`, cPanel & WHM **11.138.0.36**. Trang API chính thức cũng mô tả version 138 tại thời điểm khảo sát. Máy native public: `hostingmail.minhtech.com.vn`, cổng 2087/2083.')
    add('- Có một tài khoản gốc trước khảo sát. Tạo riêng tài khoản, package, mailbox, DB và tệp thử; không dùng tài khoản có sẵn để ghi dữ liệu. Đã xóa tài khoản/package thử, list accounts trở về một tài khoản; metadata bảo vệ của tài khoản gốc khớp trước/sau. Đây là kiểm tra metadata, không phải so sánh byte toàn filesystem.')
    add('- 230 lần gọi/probe trên mẫu, gồm cả lần sai tên API, sai tham số và retry. Không phải 230 chức năng đã nghiệm thu. Nhật ký gốc: 196 PASS/34 FAILED trước review; bảng dưới dùng kết quả đã chuẩn hóa bảo thủ.')
    add(f'- Browser: WHM mở quan sát **{len(ui_whm)} trang**; cPanel **{len(ui_cp)} lần điều hướng: 59 UI_OPEN, 17 UI_ERROR**. Một số trang chỉ đến bước chọn tài khoản/landing. Không submit cấu hình toàn máy chủ. Menu WHM thu 533 anchor có nhãn, bao gồm trùng/nhóm/liên kết ngoài; Jupiter 92 link, Meridian 18 link; không dùng số link làm số tính năng.')
    add('- Native đối chiếu inventory source và hồ sơ kiểm thử cũ: mốc gần nhất ghi 163 nhóm control/169 frontend tại `docs/account-contact-verification.md`. Không chạy lại toàn bộ bộ test đó trong phiên khảo sát này. Có 117 capability native độc lập; 140 bản ghi còn lại trong inventory là map cũ 111 cPanel flags/29 nhóm WHM, không cộng vào số capability.')
    add('- Browser dùng cấu hình chấp nhận chứng chỉ máy mẫu để quan sát; không phải kiểm toán TLS. Không lưu mật khẩu, API key, cookie, URL SSO hay khóa riêng vào tài liệu phát hành.')
    add()
    add('### 2.1 Các luồng có dữ liệu thực tế')
    add()
    add('| Luồng | Bằng chứng | Kết luận giới hạn |')
    add('|---|---|---|')
    for row in [
        ('Đăng nhập mật khẩu cPanel fixture', 'BROWSER-LOGIN-01', 'Đăng nhập thành công đến cPanel Dashboard. Không thử mật khẩu root hay toàn bộ RBAC/reseller.'),
        ('Upload/đọc tệp qua phiên browser', 'BROWSER-UPLOAD-01', 'HTTP 200, upload/read status=1, nội dung khớp. Không kiểm tra giới hạn file lớn hay mọi loại mã hóa.'),
        ('Đọc/ghi, copy/rename, chmod, ZIP', 'LIVE-174–177,197,199–200', 'Đã đọc nội dung, kiểm tra tên cũ/mới, mode 0640 và ZIP đọc được. Retry trên tên đã tồn tại có lỗi; không kết luận thao tác idempotent.'),
        ('MySQL/MariaDB với user thử', 'LIVE-201–207', 'Đăng nhập đúng user, INSERT/SELECT thành công; CREATE bị từ chối khi chưa cấp quyền. Chưa thử tải lớn, engine khác, transaction/backup restore.'),
        ('Mailbox qua IMAPS', 'LIVE-186,209', 'AUTH, APPEND và đọc lại thư thử. Chưa phải kiểm chứng email Internet.'),
        ('SMTP submission nội bộ', 'LIVE-187,210', 'STARTTLS+AUTH và gửi chính mailbox thử tới nó; xác nhận IMAP nhận thư. Không gửi ra ngoài, không kiểm tra deliverability/antispam.'),
        ('Cron, DNS TXT, contact', 'LIVE-218,220,222', 'Lịch cron được lưu, TXT có trong zone local, contact đọc lại đúng. Chưa chờ cron chạy, chưa kiểm tra delegation/resolver Internet.'),
        ('Package/tài khoản', 'LIVE-001–002,159–165,224,226,228,230', 'API tạo/đổi gói/modify/suspend/unsuspend/xóa chấp nhận. Hành vi website khi suspend chưa được chứng minh end-to-end.'),
        ('Chuyển Meridian', 'LIVE-192,215; ảnh Meridian', 'Chỉ chuyển theme fixture, quan sát dashboard. Không đổi theme tài khoản đang có và không nghiệm thu từng widget.')]:
        add('| ' + ' | '.join(row) + ' |')
    add()
    add('### 2.2 Không đạt, bị chặn hoặc chưa thử')
    add()
    add('- **FTPS:** localhost:21 từ chối kết nối (`LIVE-190,213`); API tạo/quota/xóa FTP có phản hồi thành công nhưng upload/download transport chưa đạt. SFTP native không thay thế bằng chứng FTP/FTPS.')
    add('- **HTTP fixture:** `LIVE-223,227` không đọc được tệp mong đợi qua localhost + Host header. Nguyên nhân vhost/routing của probe chưa được xác minh; `LIVE-225` bị hạ thành INCONCLUSIVE vì tiền đề HTTP trước suspend đã thất bại. Chưa khẳng định website bị chặn/mở đúng.')
    add('- **Probe ban đầu:** API2 Fileman chỉ kiểm envelope nên các dòng thiếu inner verification hạ thành INCONCLUSIVE. `LIVE-182` cũng hạ vì bước đăng nhập DB trước đó lỗi cấu hình client; bản thử lại `LIVE-204,205` mới chứng minh được quyền. Sai API alias/thiếu tham số/cleanup package sai tên tham số được giữ lại trong ledger để truy vết, không coi là lỗi tính năng.')
    add('- **Môi trường mẫu:** PostgreSQL báo không hỗ trợ trên cấu hình hiện tại; PassengerApps và Team Manager chưa được bật. WebDisk/GPG và các alias cũ không có API được gọi; chưa chứng minh không có giao diện hay không thể cài thêm.')
    add('- **Không thực thi:** reboot, thay firewall/IP/network, thay hostname toàn máy chủ, bật/tắt dịch vụ thật, cluster/DNSSEC delegation, AutoSSL issuance, external SMTP, global backup/restore/migration, root password, cPHulk enforcement, reseller ACL, 2FA enrollment, SSH terminal commands, plugin billing/store. Chỉ đọc/mở trang khi có bằng chứng tương ứng.')
    add('- **17 lỗi tự động hóa browser:** ' + '; '.join(x['name'] for x in ui_cp if x['result'] != 'UI_OPEN') + '. Đây là UI_ERROR/chưa xác minh; không suy ra tính năng hỏng hay thiếu trong cPanel. Các lỗi xảy ra trong đợt điều hướng hàng loạt, có phiên browser bị đóng ngoài dự kiến.')
    add()
    add('### 2.3 Ảnh và dữ liệu quan sát')
    add()
    for label, filename in [('Đăng nhập WHM mẫu','survey-login-sample-whm.png'), ('Đăng nhập cPanel mẫu','survey-login-sample-cpanel.png'), ('Đăng nhập native admin','survey-login-native-admin.png'), ('Đăng nhập native user','survey-login-native-user.png'), ('Meridian mẫu','survey-cpanel-meridian.png')]:
        add(f'- [{label}](../output/playwright/{filename})')
    add()
    add('Dữ liệu quan sát chi tiết, đã bỏ session: [WHM navigation](reference/survey-whm-ui.json), [26 trang WHM](reference/survey-whm-pages.json), [Jupiter](reference/survey-cpanel-ui.json), [76 trang cPanel](reference/survey-cpanel-pages.json), [Meridian](reference/survey-meridian-ui.json), [login](reference/survey-login-ui.json), [ledger probe đã review](reference/survey-live-evidence.json). Nhật ký API không lưu giá trị mật khẩu/tokens; chỉ giữ tên tham số và kết quả.')
    add('Xác nhận riêng: [browser roundtrip](reference/survey-browser-evidence.json) và [cleanup/metadata trước–sau](reference/survey-cleanup-evidence.json).')
    add()
    add('## 3. Plan triển khai và các cổng nghiệm thu')
    add()
    phases = [
        ('P0-A — Sửa nền UI và đăng nhập', [
            'Tách shell WHM 2087 khỏi hai shell người dùng Meridian/Jupiter 2083; dựng hierarchy đầy đủ theo danh mục, quyền quyết định công cụ hiển thị. Chưa triển khai không được giả lập nút thành công.',
            'Login mặc định Username, Password, Log in; nhận diện admin/user và chọn ngôn ngữ. Tách API key sang quản lý tích hợp; SSO nhận link/token tự động thay vì bắt người dùng hiểu token 64 ký tự. Recovery/MFA chỉ hiển thị khi backend hỗ trợ.',
            'WHM: search công cụ và tài khoản, sidebar theo nhóm, breadcrumb, chọn account, action table, confirm đối tượng/phạm vi, phản hồi job và lỗi rõ ràng. Meridian: dashboard theo mục tiêu. Jupiter: Tools theo nhóm và tìm kiếm.',
            'Chuẩn hóa English labels tương ứng cPanel và bản dịch Việt ngắn gọn; bỏ thông tin nội bộ như cookie/ASCII/role-token khỏi helper mặc định. Lỗi validation phải nêu cách sửa.',
            'Gate: chụp so sánh đúng ba shell/login mẫu và native ở desktop/mobile; kiểm tra bàn phím, focus, contrast, lỗi/rỗng/loading, tìm công cụ và đổi theme giữ preference. Không chấp nhận đổi màu rồi đánh dấu parity.'
        ]),
        ('P0-B — Tài khoản, package, quyền và vận hành', [
            'Hoàn thiện Account Information/Functions, danh sách/sort/filter, bulk có preview, create/modify/terminate, suspend theo dịch vụ, khóa tài khoản, password OS/panel và session revocation theo thiết kế nhất quán.',
            'Packages + Feature Manager: hạn mức websites/DB/mail/FTP/bandwidth, enable feature theo gói nhưng không giới hạn loại runtime; version/rollback và hạ gói over-quota cho phép xem–sửa–xóa, tự mở khi đủ hạn mức.',
            'Admin/reseller ACL, audit có actor/request ID/đối tượng, job idempotency/retry/rollback, secret handling. API key scopes + IP/CIDR và rate limit; admin SSO quyền riêng, token dùng một lần.',
            'Gate: integration native tạo→đổi gói→vượt hạn mức→giảm tài nguyên→tự phục hồi→suspend→unsuspend→xóa; kiểm cả process/file/DB/network và quyền chéo tenant. Backup trước bài xóa fixture.'
        ]),
        ('P1-A — Website, file, DNS và database', [
            'File Manager đủ rename/move/copy/chmod/archive/extract/trash/search/quota/large upload; symlink/path traversal và phân quyền trên home. FTP/FTPS chỉ thêm khi đã chọn server và test transport; SFTP là capability riêng.',
            'Domains/subdomains/alias/redirect/document root, DNS zone CRUD/CNAME/MX/TXT/SRV/CAA, authoritative service, TTL/serial/DNSSEC và DNS cluster theo pha. Website SSL/CSR/cert/key/AutoSSL có renewal và cảnh báo.',
            'User được CRUD database/users/grants/password trong quota, wizard, remote allowlist, kiểm tra/repair theo engine, phpMyAdmin/phpPgAdmin SSO, export/import/backup restore theo owner; không lấy admin-only CRUD đánh dấu xong user UI.',
            'Gate: domain trỏ thật + HTTP/HTTPS/redirect; renew và lỗi ACME; archive độc hại bị chặn; DB user đăng nhập thật, revoke hiệu lực, restore đọc dữ liệu và không đè tenant khác.'
        ]),
        ('P1-B — Email sau khi hoàn thành các mục được ưu tiên trước', [
            'Email Accounts, webmail, device config, quotas, forwarder/autoresponder/filter/default address/routing/MX, DKIM/SPF/DMARC, track delivery, spam/virus, queue và rate limits.',
            'Giữ email Internet là cổng nghiệm thu riêng: user đã yêu cầu tạm bỏ email trước đây; SMTP/IMAP nội bộ không đủ để công bố đầy đủ email hosting.',
            'Gate: SMTP/Submission/IMAPS/Webmail public, gửi/nhận ngoài hai nhà cung cấp, PTR/TLS/DNS và chống open relay; quota/suspend từng chiều và phục hồi, vòng lặp forwarder/bounce.'
        ]),
        ('P1-C — Vận hành máy chủ và an toàn', [
            'Service Manager/status/restart có ACL, process viewer, logs/metrics/bandwidth, firewall/cPHulk/ModSecurity, TLS dịch vụ, alert/contact, cron, terminal giới hạn, backup schedule/retention/remote destination/restore.',
            'Gate: thử trên máy lab độc lập có snapshot; chặn thao tác global ngoài quyền, khôi phục được khi cấu hình sai, restore rehearsal có đo RPO/RTO, kiểm log không lộ secrets.'
        ]),
        ('P2 — Reseller, chuyển máy, cluster và hệ sinh thái', [
            'Reseller ownership/ACL/quota, transfer/restore account, DNS cluster, multiple nodes/profiles, locale/branding; các mục legacy và plugin thương mại chọn theo nhu cầu thực tế.',
            'Plugin SDK + manifest/version/capability scopes, signed packages, install/update/uninstall rollback, hooks/jobs/webhooks, migrations, store entitlements/license/subscription; dev gateway auth/scopes/rate limit/IP/audit/versioning.',
            'Gate: plugin từ bên thứ ba chỉ chạm capability được cấp; kiểm upgrade lỗi/rollback/revoke/uninstall giữ hoặc xóa dữ liệu theo policy; gateway từ chối cross-tenant và replay webhook.'
        ])]
    for heading, tasks in phases:
        add(f'### {heading}')
        add()
        for task in tasks:
            add('- [ ] ' + task)
        add()
    add('## 4. Mở rộng riêng của Hosting Native')
    add()
    add('Các mục dưới là mục tiêu riêng, không tính thêm vào 707 thao tác tham chiếu cPanel/WHM. Go là backend duy nhất của control plane; Node.js dùng công cụ build/frontend, không cần SSR chạy Node cho mọi màn hình. Không chạy Docker để provision dịch vụ tenant.')
    add('Chính sách runtime cần theo [vòng đời hỗ trợ .NET chính thức](https://dotnet.microsoft.com/en-us/platform/support/policy/dotnet-core); yêu cầu chạy phiên bản cũ cần được tách khỏi phiên bản được hỗ trợ an toàn mặc định.')
    add()
    for task in [
        'Runtime native có adapter/version lifecycle: static, PHP, Node.js, Java và .NET 6+ khi OS/vendor còn hỗ trợ; .NET 6 đã hết hỗ trợ nên phải cảnh báo lifecycle và mặc định phiên bản còn hỗ trợ. Source hiện có managed PHP 8.3/Node 24/Java 21/.NET 10 ở phạm vi hẹp; chưa có toàn bộ version selector/build/deploy/logs/worker/rollback theo domain.',
        'Engines: MariaDB, PostgreSQL, MongoDB, SQL Server; adapter riêng theo license, OS, memory và backup model. MongoDB/SQL Server chưa có; cPanel sample PostgreSQL chưa bật không làm mất yêu cầu PostgreSQL native.',
        'Giới hạn kiểu CloudLinux: cgroups v2/systemd CPU/RAM/PIDs/I/O, filesystem quota/inodes, per-user process isolation, namespace/chroot và resource accounting; benchmark noisy-neighbor. Có quota/package cơ bản không đồng nghĩa đã có LVE/CageFS tương đương.',
        'API bán hosting: username + email liên hệ + package name; một email nhiều hosting; đổi gói theo tên/version, suspend/unsuspend/delete, one-use login có admin scope riêng, list packages/accounts/status, idempotency và callback trạng thái.',
        'Store/plugin/developer gateway: tách marketplace listing/billing/entitlement khỏi privileged native agent; không cho extension root tùy ý. Sandbox và hợp đồng capability phải có trước mở store công khai.',
        'Performance: đo p50/p95/p99 đăng nhập/list accounts/provision, tải đồng thời, job throughput, RAM idle, I/O và noisy-neighbor trên cùng cấu hình. Chưa có số benchmark xác nhận nhanh hơn cPanel; không tuyên bố chỉ dựa vào chọn Go.'
    ]:
        add('- [ ] ' + task)
    add()
    add('## 5. Checklist chi tiết cPanel và WHM')
    add()
    add('Mỗi dòng thao tác có ID ổn định. “Tham chiếu mẫu liên quan” là đầu mối để đọc ledger cùng công cụ; **không chứng minh acceptance của từng dòng**. Không có ID liên quan nghĩa là chưa nối được bằng chứng thử riêng, không có nghĩa công cụ không tồn tại. Acceptance lấy từ catalog, còn phải bổ sung fixture, input/output và negative cases cụ thể khi triển khai. Trạng thái native độc lập kết quả thử trên máy cPanel mẫu.')
    add()
    add('| Sản phẩm / nhóm | Đã có | Một phần | Chưa có bằng chứng | Tổng |')
    add('|---|---:|---:|---:|---:|')
    for label, entries in [('cPanel', cp), ('WHM', whm)]:
        for group in dict.fromkeys(r['group'] for r in entries):
            rows = [r for r in entries if r['group'] == group]
            counts = collections.Counter(parity[r['id']]['status'] for r in rows)
            add(f'| {label} / {group} | {counts["done"]} | {counts["partial"]} | {counts["missing"]} | {len(rows)} |')
    add()
    for product, entries in [('cPanel / 2083', cp), ('WHM / 2087', whm)]:
        add(f'### {product}')
        add()
        groups = list(dict.fromkeys(r['group'] for r in entries))
        for group in groups:
            group_rows = [r for r in entries if r['group'] == group]
            add(f'#### {group} — {len(group_rows)} thao tác')
            add()
            for feature in dict.fromkeys(r['feature'] for r in group_rows):
                add(f'##### {title(feature)}')
                add()
                for row in (r for r in group_rows if r['feature'] == feature):
                    p = parity[row['id']]
                    check = 'x' if p['status'] == 'done' else ' '
                    add(f'- [{check}] **`{row["id"]}` — {status_name[p["status"]]}** · {row["priority"]}')
                    add(f'  - Mô tả: {flat(row["description_vi"])}')
                    add(f'  - Native: {flat(p["note_vi"])}')
                    caps = ', '.join(f'`{c}`' for c in p['capabilities'])
                    if caps:
                        add('  - Capability đối chiếu: ' + caps + '.')
                    evidence = [f'[{Path(d).name}](../{d})' for d in p['evidence_docs'] if d != 'docs/reference/survey-native-evidence.json']
                    if evidence:
                        add('  - Hồ sơ native: ' + ', '.join(evidence) + '.')
                    probes = related_live(feature, live)
                    add('  - Mẫu: ' + (', '.join(probes) + ' (liên quan cấp công cụ; xem kết quả từng probe).' if probes else 'Chưa có probe được gắn trực tiếp; chưa nghiệm thu thao tác này trên mẫu.'))
                    add(f'  - Nghiệm thu cần đạt: {flat(row["acceptance_vi"])}')
                    deps = row.get('dependencies') or []
                    add(f'  - Phạm vi thử: {risk_name.get(row["risk"],row["risk"])}' + ('; phụ thuộc: ' + '; '.join(deps) if deps else '') + '.')
                    if row.get('optional_or_legacy'):
                        add('  - Điều kiện phạm vi: ' + flat(row['optional_or_legacy']) + '.')
                    sid = source_ids[row['doc_url']]
                    add(f'  - Nguồn [{sid}]({row["doc_url"]}).')
                add()
    add('## 6. Inventory native và bằng chứng hiện có')
    add()
    add('117 capability dưới đây là góc nhìn triển khai native, có thể liên quan nhiều thao tác cPanel/WHM. Không cộng với 707 để tính tiến độ. Nhãn done chỉ áp dụng mô tả cụ thể, không phải cả nhóm. Đây là rà source/inventory và hồ sơ test trước đó, chưa phải chạy lại live acceptance.')
    add()
    for n in native:
        add(f'- [{"x" if n["status"] == "done" else " "}] **`{n["capability"]}` — {status_name[n["status"]]}**: {n["description_vi"]}')
        if n.get('implemented_actions'):
            add('  - Đã có: ' + '; '.join(map(flat, n['implemented_actions'])) + '.')
        if n.get('missing_actions'):
            add('  - Còn thiếu: ' + '; '.join(map(flat, n['missing_actions'])) + '.')
        for field, label in [('backend_paths','Backend'),('frontend_paths','Frontend'),('test_paths','Test'),('verification_docs','Hồ sơ')]:
            if n.get(field):
                add(f'  - {label}: ' + ', '.join(link(p) for p in n[field]) + '.')
    add()
    add('## 7. Nhật ký thử trên máy mẫu')
    add()
    totals = collections.Counter(r['result'] for r in live)
    add('Kết quả sau review: ' + ', '.join(f'**{v} {k}**' for k,v in sorted(totals.items())) + '. PASS API chỉ là status API; POSTCHECK là kiểm hậu điều kiện ghi ở note, không đại diện toàn bộ tính năng. FAILED giữ cả lỗi harness/alias và transport. Thứ tự ID phản ánh lần thử, không phải danh sách feature độc lập.')
    add()
    add('| ID | Lớp / module / function | Kết quả | Mức chứng minh / ghi chú |')
    add('|---|---|---|---|')
    for r in live:
        detail = r.get('review_note_vi') or r.get('note') or ''
        if r.get('error'):
            detail += ' — ' + str(r['error'])
        add(f'| {r["id"]} | {r["kind"]} / {r.get("module") or "—"} / `{r["function"]}` | {r["result"]} | {flat(r.get("verification", "api_status_only"))}: {flat(detail)} |')
    add('| BROWSER-LOGIN-01 | Browser / fixture password | PASS | Đến cPanel Dashboard; credential của fixture đã bị xóa cùng tài khoản. |')
    add('| BROWSER-UPLOAD-01 | Browser / Fileman upload + read | PASS | HTTP 200; upload/read status=1, nội dung khớp. |')
    add()
    add('### Trang WHM đã quan sát')
    add()
    add('| Công cụ | Kết quả | Heading / số field / số action quan sát |')
    add('|---|---|---|')
    for r in ui_whm:
        add(f'| {flat(r["name"])} | {r["result"]} | {flat(", ".join(r.get("headings",[])))} / {len(r.get("fields",[]))} / {len(r.get("actions",[]))} |')
    add()
    add('### Trang cPanel đã điều hướng')
    add()
    add('| Công cụ | Kết quả | Path / ghi chú |')
    add('|---|---|---|')
    for r in ui_cp:
        add(f'| {flat(r["name"])} | {r["result"]} | {flat(r.get("path",r.get("error","")))} |')
    add()
    add('## 8. Nguồn, tệp máy đọc và cập nhật về sau')
    add()
    add('Tài liệu chính thức là nguồn thuật ngữ và hành vi; mẫu cài đặt quyết định mục nào hiện có/bật trên máy đó. Từng URL catalog đã được kiểm tra HTTP 200 trong đợt thu thập; HTTP 200 không xác nhận mọi câu mô tả và không đảm bảo URL không thay đổi sau này. Có giao diện legacy/phiên bản/giấy phép khác nhau; cần xác định support matrix trước khi triển khai.')
    add()
    add('- [WHM documentation](https://docs.cpanel.net/whm/) và [cPanel documentation](https://docs.cpanel.net/cpanel/).')
    add('- [WHM interface](https://docs.cpanel.net/whm/the-whm-interface/the-whm-interface/); [Navigating Meridian](https://docs.cpanel.net/cpanel/meridian/getting-started/navigating-meridian/).')
    add('- [API portal](https://api.docs.cpanel.net/), [UAPI introduction](https://api.docs.cpanel.net/cpanel/introduction), [WHM API introduction](https://api.docs.cpanel.net/whm/introduction), [SSO lifecycle](https://api.docs.cpanel.net/guides/guide-to-api-authentication/guide-to-api-authentication-single-sign-on).')
    add('- [Checklist JSON đầy đủ](reference/survey-checklist.json); [native mapping](reference/survey-parity-map.json); [capability inventory](reference/survey-native-evidence.json).')
    add('- Tái tạo Markdown từ JSON đã review: `python scripts/build-cpanel-survey.py`. Chỉ dùng `--live-input` với ledger riêng tư đã được thu thập; script không tự SSH/chạy thử hay cấp quyền.')
    add('- Khi cập nhật checkbox phải ghi source + kết quả native test mới + giới hạn. Không chuyển done dựa vào tên route, feature flag, một API status hoặc kết quả máy mẫu.')
    add()
    add(f'### {len(source_urls)} URL tài liệu trong catalog')
    add()
    for url in source_urls:
        add(f'- [{source_ids[url]} — {url.split(".net/")[-1].strip("/")}]({url})')
    dest = ROOT / 'docs/khao-sat-cpanel-whm.md'
    dest.write_text('\n'.join(lines) + '\n', encoding='utf-8')
    print(json.dumps({'file':str(dest), 'catalog':len(catalog), 'native_status':dict(stats), 'live_reviewed':dict(totals), 'lines':len(lines)}, ensure_ascii=True))


if __name__ == '__main__':
    build()
