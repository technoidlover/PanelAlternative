# Baseline UI mới — triển khai song song, ngày15/12/2026

Đã deploy Modify an Account ba tab contact/quota/password và tiện ích Sao chép gói trong Packages; AGY sửa backup Stop trước send giữ pending. UI `index-DjZzXtxi.js`/`index-ov4-vyR4.css`. Backup index `/opt/hosting-native/backups/admin-parallel-ui-20261215T163823Z`. Backend/schema/hashes giữ Session3. [Báo cáo](admin-parallel-verification.md), [receipt](reference/admin-parallel-acceptance.json).

437frontendPASS1skip, focused19PASS, finalbuild/typecheckPASS. Publiccloneđúng5limits/contactupdated/quota128MiBterminalnativejob/passwordtabload/mobile390px/0pageerrorsPASS. Fixtureshosting+plan đãcleanup. Passwordmutation và nativebackupcancellation khôngtestlại đợtnày. Hai checklistrows Modify cập nhậtpartial, sốaccepted/MVPkhôngđổi. Gói02 chưahoàntất. Feynman/Lagrange/AGYđãbàngiao, Codexđãreview/integrate/deploy; khôngtasknềnngầmtiếptục.

Tái tạo `record-admin-parallel-evidence.py` rồiparity/progress/MVP/work-packagesgenerators. Thứtự12gói vẫnnhưchecklist-work-packages.md. Runtimealwaysopen,emaildeferred. Giữprivatecredentialscripts/logstrong.local,khôngin/stage.

---

# Lịch sử UI — Backup run, ngày 15/12/2026

Đã triển khai Backup → Backup User Selection: chọn một hosting, xác nhận username, tạo tuần tự public_html/app/private rồi các database MariaDB/PostgreSQL, đọc lại kết quả, dừng khi lỗi/chưa rõ và tải biên bản metadata JSON. Không full-account/scheduler/off-site; runtime vẫn mở, email hoãn. Xem [hướng dẫn và nghiệm thu](admin-backup-run.md).

UI cuối `index-CFij_dsL.js` / `index-Dmmo6Co0.css`; backend/schema/hashes giữ baseline Session3 bên dưới. Backup index trước bản cuối `/opt/hosting-native/backups/backup-run-ui-20261215T162613Z`. Web401PASS1skip, focused6PASS, finalbuild/typecheckPASS; public fixture3files+2DBsnapshotsready,0pageerrors,mobile390px,cleanup. Public acceptance trước bản sửa phân loại readback failure; bản sửa được focused test và rebuild/deploy.

MVP46/255menu (17readonly,29partial),209unavailable; strict11/454accepted,443open. Implementation16done/56partial/382missing. Không tick SELECT fullWHM từ backup theo yêu cầu một user; policy/lịch chọn nhiềuuser còn thiếu. Parent generators/evidence script `record-admin-backup-run-evidence.py`; `.local` giữ private fixtures/logs. Không deploy lại script cũ dùng baseline hash cũ.

---

# Baseline backend — Session 3/3, ngày 14/12/2026

**Session 3 đã triển khai và kiểm chứng PASS:** native **19 kiểm tra**, public browser **5 workflow, 0 page errors**; fixture đã dọn. Đọc [báo cáo Session 3](admin-session-3-verification.md) trước; các baseline phiên 2 trở về trước bên dưới chỉ là lịch sử.

**Production:** schema **6**; panel SHA256 `516df87793bb6bfb40cbca501d40ad0d5b4cc633d8a86ad10faa3db57d557fd6`; agent SHA256 `ce078beeb53a26cb3912c54ff9d89a39ad527952e3ae5a0377bbad128d7a6f55`. UI `index-CMkZBSa_.js`, CSS `index-CEV093YR.css`. Backup `/opt/hosting-native/backups/admin-session-3-20261214T151247Z`. Không dùng hash cũ làm baseline deploy; giữ journal/receipt/tombstone, không suy ra khả năng downgrade từ cùng schema.

**Phạm vi:** DB admin chooser dùng lại native MariaDB/PostgreSQL, database users và backups. Extension lifecycle dùng root registry, mặc định tắt, xác nhận ID/CAS/frozen retry/readback; không chạy mã plugin bên thứ ba, mã giao diện hoặc executable tải ngoài, chưa có paid store/billing. Gateway đúng 10 operation, chỉ API key toàn cục, không reseller-bound/account-bound keys; giữ scope/handler chuẩn, manifest không cấp quyền cho key. `account_id`/`job_id` dùng query theo operation, body theo API chuẩn. Riêng `create_login_link` trả **201, không idempotent**, không tự resend khi chưa rõ kết quả. Developer API có spec schema tổng quát và runner chỉ đọc `list_accounts`/`list_plans` qua API chuẩn bằng phiên admin; chưa phải WHM API đầy đủ hoặc arbitrary shell.

**Tests:** control **310 PASS / 1 skip**; node **247 PASS / 3 skip**; web **397 PASS / 1 skip**, sau đó **19 focused PASS**; build/typecheck PASS. Lượt focused riêng, không cộng thành unique count.

**Nghiệm thu:** MariaDB và PostgreSQL đều xác thực native, đọc giá trị **17**; backup clone giữ **17**, source **99**. Key thiếu scope bị từ chối; gateway create/replay/package/suspend/unsuspend/login201/delete và disable CAS PASS. Public GUI extension lifecycle, cookie gateway403, hai API chỉ đọc + OpenAPI, PG database/user/snapshot ready/job terminal đều PASS; màn hình **390px** vừa nội dung. Fixture đã dọn. Parent ghi acceptance receipt và checklist **partial**, không thêm strict accepted từ lát cắt này.

**Progress:** MVP **45/255 = 17 readonly + 28 partial**, **210 unavailable**. Strict vẫn **11/454 accepted**, **443 mở**. Mapping/test count không phải full WHM parity.

**Backlog:** reseller ownership/delegation/ACL; transfers; clusters; IP mutation; full SSL issuance/install/renew/revoke; full-account backup/restore, lịch/retention/off-site. DB grants/remote SQL/import-export rộng hơn, MongoDB và MSSQL vẫn mở. Email tiếp tục hoãn. Developer API còn thiếu schema chi tiết; thực thi plugin, paid store/license/billing chưa hỗ trợ. Account/package/security/service/DNS còn thiếu theo checklist vẫn mở; mọi runtime tiếp tục mở theo chính sách hiện hành.

Receipt đã lọc secrets: [kết quả phiên 3](reference/admin-session-3-acceptance-record.json). Tái tạo evidence bằng `scripts/record-admin-session-3-evidence.py`, sau đó chạy parity/progress/MVP generators. Chỉ chạy lại acceptance khi có thay đổi hoặc nghi vấn mới; dữ liệu fixture cũ đã được dọn. Lịch sử dưới đây giữ nguyên; kế hoạch “phiên 3 là đợt tiếp” của phiên 2 đã được thay bằng kết quả Session 3 ở trên.

---

# Tiếp tục admin — phiên tăng tốc 2/3

## Baseline hiện tại — tăng tốc phiên2/3, ngày13/12/2026

Yêu cầu tiếp tục admin thực dụng trong3phiên, không cần hoàn hảo; phiên2đãtriểnkhai látcắtfilebackup/CSR. **Phiên3làđợttiếp**, ưu tiênDBadmin/API/plugin/reseller vàchốtbacklog. Khônghứa đủ454actions. Đọc [báo cáo2](admin-session-2-verification.md), [kế hoạch](admin-three-session-plan.md), [MVP](admin-mvp.md), checklist.

**Đã chạy native/public:** ZIPsnapshot public_html/app/private dưới UIDtenant quaexistinganchoredZIPhelper; root-onlystore `/var/lib/hosting-native-file-backups`; SHA256/metadata/journal, create/list/delete, restorevào`private/recovered_<op>`khôngđèsource. Cleanuphostingpurgesarchive, tombstone/receiptgiữ. CSR một hostname ECDSA-P256; rootprivatekey `/var/lib/hosting-native-tls-requests`khôngexport; publicCSR/DERfingerprintverifiedGo+OpenSSL,replaystable. No CAcalls, noSSLinstall/renew/selfsigned, fullhostingbackup chưa có. Runtime/userSSH/UFW/emailpolicygiữnhưtrước; emailhoãn, antislopkhôngdùng.

**Đang chạy:** panel SHA256 `26bf966959d1058f1b73925e21e5bacdc98496d8d6f18a1a7a28cd40c953c10d`; agent `318b6944f1f664e7b980b73b9833c896f22b9b4b9e2b30d8a3cfb809e75affbe`; schema6khôngđổi migration; UI `index-DWb2jbUg.js`, CSS `index-CiFoHYsE.css`. Root-onlybackup `/opt/hosting-native/backups/admin-session-2-20261213T160242Z`; finalUIbackup `/opt/hosting-native/backups/admin-session-2-ui-20261213T160718Z`. Health2087/2083 vàpanel/agent/named active. Roll-forward; oldbinarykhôngcleanupbackupkhideletehosting. Khôngrerundeployoldhashguard hoặc xóa journalđểdowngrade.

**Tests:**303controlPG fullPASS/1optinskip, final5focusedcontrolPGPASSsauidentity+CacheControlpatch;242nodeLinuxrootPASS/3defaultskip;378frontendPASS/1browseroptinskip, final10focusedPASSsauPublicCSRaccessiblelabel;build/typecheck/vetPASS. Native17checksPASS,public4workflowsPASS/0pageerrors; actualrestoredbytesold/livebytesnew,SQL/nativekeyreplay,archivecleanup,CSRsignature/fingerprint/rootmode. 3ownhostingfixturesđãdelete(gồmlượtCLIđầulỗi labelđãfix),2browserCSR+1nativeCSRfixtuređãdọnexactID/hostnamebằnghelpers. Khôngrestore/deleteuserdata cósẵn.

**Scope/API:** global`hosting.read`GET filebackups; thêm`backups.manage`create/restore/deleteexactusername; global`ssl.manage`POSTCSRexacthostname. Newscopes nằmadminKeyUI,khôngtenantwhitelist. Filebackupbounded8MiBZIP/32MiBraw/1000entries,10present/40records/200opsperaccount. Restorequota/inodeđủ; links/specialfilesbịchặn. Rootjournalrunningreplayfailclosed; uncertaintyrequiresread/cleanup/operator, khôngautoapplylại. Cóthểdeletecreateuncertainrecord; failedrestoreimportfileprivatecóthểcầndọnnếuctxexpired. KhôngfullDB/mail/DNS/settings/schedules/offsite/download/overwrite/individual-filebrowse. CSRchưaRSA/fullsubject/selfsignedcertificate/install/revoke/renew/list-exportprivatekey.

**Progress:** MVP43/255menumapped(17read,26partial),212unavailable; strict11/454accepted443mở97,58%,16done/52partial/386missing. Chỉ3newstrictrows chuyểnpartial; khôngtickfullrestorationhoặcGeneratekey+CSR+selfsignedtừZIPprivate/CSRonly. [receipt](reference/admin-session-2-acceptance-record.json)sanitized. Sources `node/file_backups*`, `files_backup_export_linux*`, `tls_csr*`; `control/admin_file_backups*`, `admin_tls_csr*`; newpagesAdminFileBackups/CSR, utils/types/tests; parentApp/client/whm/scopeswiringdone. Reconciler.Deletepurgesactualarchivesonly;historyretained.

Tái tạo `scripts/record-admin-session-2-evidence.py`, rồiparity/progress/MVPgenerators. `.local`credentiallogs/scriptsprivategitignoredkhôngin/stage. Do notrerunhelperoldcredentialdeletionblocked. AllnewCSRcleanuphelperschỉownedunpublishedfixture,nevermassdeletekeys. ThreeagentsTuring(export),Sartre(backupUI),Hume(CSRbackend)đãbàngiao. AGYkhôngdùngđợtnàykhôngclaim.


## Lịch sử phiên1 — không dùng hash cũ để deploy

Yêu cầu mới: **admin thực dụng trong3phiên, không cần hoàn hảo**, ưu tiên chức năng và mã nguồn mở. Phiên1đãdeploy; phiên2/3là hai đợt tiếp theo. Không đánh dấu fullWHM từ MVP. Đọc [kế hoạch](admin-three-session-plan.md), [MVP](admin-mvp.md), [báo cáo phiên1](admin-session-1-verification.md), checklist.

**Đã chạy public/native:** năm màn hình network/time/software/security/certificates;7menuhiệncó và switch5kind trongtrang. ShowIP/resolver/route; clocktimezoneNTP;8packageversions thật; SSHglobalsettings/kernel/UFW;2nguồn public/nodecertmetadata. Chỉđọc, không sửa config/IP/install/SSLkey. Không đổi runtime/SSH/UFW của user. Mọi runtime vẫn mở; email hoãn; không antislop.

**Deploy:** schema6khôngmigration; panel SHA256 `5621b1347ad6b90dca186d962b1dd172ab5a65e8638790f79416ec844497ce6c`; agent `44ef661e701ad9bf66f98ace4f1c69b30e4623c524f7d0cbfeb3f7799cd09f00`; root-onlybackup `/opt/hosting-native/backups/admin-session-1-20261213T143803Z`. Binary/index/controlDB đã backup, health2087/2083 và panel/agent/named active. Scriptdeploy1guard baselineđợt06 nên không chạy lại tùy tiện. SRV/CAA oldparserdowngrade restrictions vẫn giữ dù cùngschema6.

**Tests:** 298controlPG PASS/1optinskip;231nodeLinuxroot PASS/3defaultskip;368frontend PASS/1browseroptinskip;9focusedUItests sauin-pagenav PASS;1sharedsystemviewcontract PASS;typecheck/build/vet PASS. Native15checks vàpublic10checks PASS,0pageerrors; không tạo fixture hosting. Fingerprintpubliccert khớpOpenSSL, nginxversionkhớpdpkg,IPkhớpOS. Receipt côngkhai `reference/admin-session-1-acceptance-record.json`, `.local` private logs không in/copy vào public.

**Progress:** sổMVP40/255menucómapping (17read/list,23partialworkflow),215notavailable. Chỉmapping menu,khôngfullimplementation. Strict11/454accepted,443mở97,58%;16done/49partial/389missing.7dòng mới chỉpartial; không tickInstall/Delete/Configuretừread-onlyUI. ServerTime không có trongcatalogue255, truycập bằngswitchtrongtrang; không thêmđếm menuảo. Sources `internal/systemview`, node/system_*, control/admin_system*, web/AdminSystemPage và utils/types/tests; App/client/whm wiring đã xong.

**Phiên2 ưu tiên:** native backup/restore một hosting (job/manifest/verify,restorefixture tránhđèdữliệu), SSLrequest/install/renew/revoke trên domainfixture và servicecert, security/service mutation giới hạn. Tận dụng restic/Borg/ACME/etc nếu phù hợp nhưng kiểm license/ownership/native. Phiên3ưu tiên DBadmin/inventory và tối thiểu plugin/gateway/reseller, chốtacceptance/backlog; không hứa đủ454actionsvàkhôngfakebuttonđểđủ3phiên. Cấp root/triểnkhai đã có; khôngxinlại. Khôngresetcredential/inlogsecrets.

Tái tạo sau bằng chứng: `python -X utf8 scripts/record-admin-session-1-evidence.py`; checklist/progress generators; `python -X utf8 scripts/build-admin-mvp.py`. ScriptMVPparserstrict nguồnwhm; đổiformatmapping có thể cần cậpnhậtparser thay vì imlặnggiảmcount. Giữ sourcecatalogue255/454 unchanged. Các agents Peirce(UI+MVPdocs),Raman(nativecert/package)đãbàngiao; không claimAGY/chạytools khikhông dùng.


## Lịch sử đợt06 — schema6, không dùng hash cũ để deploy

Đọc [admin-batch-06-verification.md](admin-batch-06-verification.md), [admin-progress.md](admin-progress.md) và checklist trước. Đã triển khai native SRV/CAA bằng miekg/dns+BIND9, typed UI/API validation, xác nhận/cancel khi gỡ bản ghi, safe focus, chặn lưu khi xác nhận mở, history thu gọn nếu toàn tác vụ đã kết thúc. Copy đã sửa, không còn báo SRV chưa hỗ trợ. Giữ mọi runtime mở, email hoãn và không antislop. Các quyền root/deploy đã được cấp.

**Đang chạy** `/opt/hosting-native/bin/panel` SHA256 `88c5611bf03544a4e9a4ba063e631bdfe2a60eef9d59de53d3e3a1bb1ac5b62b`; agent `7415e3a4ea486b5927f6d12fa250e7d110b08a6f35ed72737f88e0e7ce4767cc`; schema6 không thay; UI `index-BNGuk8F3.js`, CSS `index-BO-B0XaT.css`. Backup root-only `/opt/hosting-native/backups/admin-batch-06-20261213T141907Z` (binaries/index/controlDB/managed BIND tree), UI cuối `/opt/hosting-native/backups/admin-batch-06-ui-20261213T142218Z`.

**Không downgrade parser đợt05 chỉ vì cùng schema6:** DB/catalog/journal có thể đã chứa SRV/CAA, parser cũ từ chối. Roll-forward, không xóa history/tombstone/journal. Migration1–6 không sửa; JSON fields mới omitempty giữ shape/hash zone cũ. Script deploy06 có old-hash guard, không chạy lại trên baseline mới tùy tiện.

**Nghiệm thu:** 295 control Linux/PostgreSQL PASS/1opt-in skip; 221node Linuxroot PASS/3default skip; 359frontend PASS/1browser opt-in skip; final DNS focused12 PASS; build/typecheck/vet PASS. Public Edge tạo/sửa/xóa SRV/CAA qua UI; invalid port/tag, cancel, draft không publish trước save, last apexNS guard và mobile no overflow. Windows ngoài VPS query UDP/TCP53 đều đúng trước/sau UIedit. Native11checks PASS. Hai zone `b06-30619415.example.test` và `b06ui-89d6c596.example.test` đã xóa; screenshot draft cuối hủy không publish. Receipt `reference/admin-batch-06-acceptance-record.json` đã lọc secrets; `.local` logs/scripts private không in hoặc stage.

**Checklist:** thêm atomic `WHM.DNS_FUNCTIONS.DNS_ZONE_MANAGER.DELETE`; tổngadmin **11/454 accepted**, **443mở (97,58%)**, kỹ thuật16done/42partial/396missing. Chỉ3/255côngcụ có mọi atomicrow accepted, không phải fullUIWHM. CREATE/EDIT vẫn partial: còn AFSDB/ALIAS/DNAME/DS/HINFO/HTTPS/LOC/NAPTR/PTR/RP/SOAediting/SVCB/DMARCbuilder; DNSSEC/owner/reseller/template/cluster/autoDNS còn thiếu. Không giảm mẫu số hoặc tick group từ8RR đã làm.

Nguồn tái tạo: `python -X utf8 scripts/record-admin-batch-06-evidence.py` sau khi logs/receipts đủ; `python -X utf8 scripts/build-parity-checklist.py`, rồi `python -X utf8 scripts/build-admin-progress.py`. Script evidence04/05 đã chặn partial cũ ghi đè accepted mới; nếu rerun thứ tự lịch sử, chạy06 sau04/05 để giữ annotation mới nhất.

**Việc tiếp theo:** chọn nhóm có thể hoàn thiện đáng kể: Account Functions/Packages còn field/ACL; DNS RR và SOA/TTL, SSL; backup/restore toàn hosting; Security/service monitoring; reseller/transfers/IP/cluster và store/gateway. Giữ cPanel/WHM làm chuẩn, báo native/workflow limits rõ. Không thay resolver/delegation hoặc test phá root/system services. Không lặp helper tạo fixture nếu không cần, không dọn lịch sử để làm đẹp số liệu. Chi tiết thiết kế feature/quota/process/service và quyền riêng giữ trong hồ sơ đợt04/05 dưới đây.


## Lịch sử đợt04/05 — schema6, không dùng hash dưới đây để deploy

Đọc [báo cáo đợt05](admin-batch-05-verification.md), [đợt04](admin-batch-04-verification.md) và [tiến độ admin](admin-progress.md) trước khi sửa hoặc triển khai. Người dùng yêu cầu tiếp tục admin theo checklist, mọi runtime mở cho mọi user/gói; email tạm hoãn, không dùng antislop. Đã có quyền root và triển khai VPS, không hỏi lại cho công việc trong phạm vi này.

**Đã triển khai thật:** quota hữu hạn/Unlimited=0/reset=null; Feature Manager sáu flag native và binding theo tên gói; service operations durable; sampled diagnostics; BIND9 authoritative native; bulk đổi package có CAS trong transaction; TERM/KILL bằng pidfd cho managed hosting processes; login Việt/English. Public browser đã kiểm CRUD/bind/quota, NGINX reload, DNS create/edit/remove/delete, bulk hai account, process TERM và login desktop/mobile. DNS truy vấn từ Windows tới IP VPS cổng53 trả đúng giá trị trước/sau sửa. Process UI bản mới đã recheck PASS, fixture được xóa. Không tuyên bố toàn bộ WHM đã hoàn tất.

**Bản đang chạy:** VPS `150.95.105.71`, `/opt/hosting-native`; `/opt/hosting-native/bin/panel` SHA256 `724590d95bdafc478195e902bb33938af9534bbba175ffdc0086506ca88b8430`; agent SHA256 `db4244adbde710f576a15bab46ed5430f2f5417f0bf76e8ae0eef28d2f02e958`; schema **6 / admin-dns-process-control**; UI `index-BFeOc73Z.js`, CSS `index-B6n3T2Hr.css`. Control DB `hosting_panel` PostgreSQL socket5432; tenant PostgreSQL5433. Hai HTTPS2087/2083 healthz OK; `hosting-panel`, `hosting-agent`, `named` active, binary hashes đã đối chiếu lại sau public recheck.

Backup root-only trước schema6: `/opt/hosting-native/backups/admin-batch-05-20261210T011650Z`; BIND config: `/opt/hosting-native/backups/admin-dns-provision-20261210T010908Z`; UI mới nhất: `/opt/hosting-native/backups/admin-batch-05-ui-20261213T081810Z`. Migration1–5 frozen. **Không chạy script deploy/rollback đợt02–04 lên schema6.** Có trạng thái quota/feature/DNS/process mới: ưu tiên roll-forward; không xóa journal, tombstones hoặc lịch sử để ép downgrade. Script backend đợt05 cũng có guard baseline cũ nên không chạy lại tùy tiện.

**Kiểm chứng:** 294 control Linux/PostgreSQL PASS (1 opt-in nativeDB cũ skip); 218 node Linux root PASS (2 bài nền tảng khác +1 systemd opt-in skip trong lượt mặc định; systemd chạy riêng PASS); 358 frontend PASS (1 browser opt-in skip, public browser chạy riêng); build/typecheck/vet PASS. Native đợt05 có15 kiểm tra và cleanup. Receipt công khai đã lọc secret trong `reference/admin-batch-04-acceptance-record.json` và `reference/admin-batch-05-acceptance-record.json`. Không chạy lại suite/helper tạo account khi không có thay đổi hoặc nghi vấn mới; mỗi fixture để lại audit/tombstone có chủ đích.

**Tiến độ nghiêm ngặt:** admin **10/454 nghiệm thu**, còn **444 (97,8%)** gồm các dòng partial. Kỹ thuật15done/43partial/396missing. Chỉ3/255 công cụ có mọi atomic rows đã được nghiệm thu; đây không phải khẳng định toàn bộ UI/UX của3 công cụ đạt WHM. Ba atomic mới là Quota SET và Feature CREATE/DELETE. DNS/bulk/process/services vẫn partial cho phạm vi WHM đầy đủ. Không giảm mẫu số hoặc tick từ menu/test count.

**Giới hạn cần giữ rõ:**

- Feature binding theo **tên gói**, ảnh hưởng account pinned phiên bản cũ; plan_version chỉ là concurrency guard. Sáu flag: file_manager, databases, database_backups, domains, mail, sftp; runtime không bị gate. Session features nếu có phải exact6boolean; password scope floor hosting.read.
- Unlimited disk dùng0, reset package dùngnull; inode vẫn có trần. Kernel/readback và file budgets đã sửa tương ứng.
- Service allowlist7 gồm dns(named); NGINX/PostgreSQL chỉ start/reload để giữ dependency controller. Chưa startup enable/disable/monitoring đầy đủ.
- BIND9 authoritative-only, public/local53 và probe local5353; giữ systemd-resolved stub. Managed tree `/etc/bind/hosting-native`, root-only catalog/journal; public zone files0644, directories0755. Không nhận quản lý zone ngoài tree hoặc tự đổi delegation/resolver. Chưa đủ RR (SRV/CAA), owner/reseller, DNSSEC, template/import/cluster/auto-account DNS.
- Bulk tối đa25, tuần tự; four-field guard kiểm account+target cùng transaction. Không atomic rollback toàn batch hoặc bulk owner/locale/theme.
- Process chỉ managed tenant process, boot/start/UID/cgroup/registry+pidfd; không arbitrary root/system kill. UI chỉ báo signal delivered. Request timeout15giây; uncertain cho cảnh báo/rời/đọc lại, không tự phát key mới hay resend. Giữ frozen key/body cho retry.
- Login song ngữ chỉ trang login; chưa full panel i18n/MFA/reset email/SSO.

**Hàng đợi tiếp:** hoàn thiện Account Functions/Information và Packages theo từng field/action; DNS RR/owner + SSL; backup/restore toàn hosting; database administration; Security/service monitoring; reseller/transfers/IP/cluster; marketplace/plugins/developer gateway. Giữ cPanel/WHM làm chuẩn khảo sát, không đánh đồng backend có nền với công cụ đủ UX/native acceptance. Tận dụng nguồn mở có license/kiểm chứng; BIND9 và miekg/dns BSD3 đã được ghi nhận trong đợt05.

Checklist nguồn và tái tạo: `scripts/record-admin-batch-04-05-evidence.py` (đọc private logs rồi chỉ ghi pass/checks), `python -X utf8 scripts/build-parity-checklist.py`, `python -X utf8 scripts/build-admin-progress.py`. `reference/checklist-completions.json` chỉ accepted atomic; implementation updates và survey-ui-acceptance giữ partial riêng.

Private `.local` chứa credential scripts/logs, gitignored: không in nguồn/log đầy đủ, không stage. State đăng nhập `/var/lib/hosting-native-test-access/state.json`, không echo; không chạy helper in mật khẩu hoặc retry credential deletion bị approval chặn. Agent ownership đợt04/05 đã bàn giao; vài agent báo usage limit, không retry vòng tránh quota. AGY chỉ source review được cung cấp, không tự đọc repo/chạy native tests. Bằng chứng public dùng Playwright CLI isolated sessions, không dùng browser của người dùng.


## Lịch sử đợt03 — schema4, không dùng làm baseline hiện tại

Đợt03 đã deploy: optional initial panel password trong CREATE (atomic credential revision1/Argon2, credential-keyed HMAC replay khi có password; request cũ giữ legacy hash); quota disk override theo account; các trang Quota/Password/Contact riêng. **301 frontend PASS,251 Linux/PostgreSQL control PASS**,1 test opt-in nativeDB skip; build/typecheck/vet PASS. Agent không đổi. Native kernelquota/HTTP503→200/over-limit file access/reset/changeplan-lock preservation, panel-password login/rotate/revoke và public desktop/mobile/503/context/nav guards đều đã kiểm; xem `admin-batch-03-verification.md` + `reference/admin-batch-03-acceptance-record.json`.

Chỉ CREATE được tick release thêm. Admin **7/454 accepted,447 còn mở (98,46%)**; 2/255 công cụ hoàn tất hết atomic rows,253 còn mở. Kỹ thuật12done/34partial/408missing. Catalogue749 không đổi. Quota hữu hạn hoạt động nhưng SET vẫn partial vì Unlimited/bulk/full WHM UI thiếu; Password chỉ panel, Identity chỉ email.

**Baseline VPS:** panel `b42c7a45cee00fbf34e3b12ff59f4ce81a45202cf8fc4808076b987b3bc3eff9`; agent `dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910`; schema **4 / account-disk-quota**; assets `index-BC52pzTf.js`, `index-CgOQy92R.css`. DB/panel/index backup trước4 `/opt/hosting-native/backups/admin-batch-03-20261208T170852Z` (dump0600root,folder0700,inventory verified); UI backup cuối `/opt/hosting-native/backups/admin-batch-03-ui-20261208T172924Z`.

Migration4 chỉ thêm2 cột+constraints, checksum `41c302b330ad613c22e27b5ece0fd7ba971b1f59d2af9ec4cc9aeb6f74098670`; v1–3 frozen. **Không deploy binary3 hoặc chạy scriptdeployđợt02 lên DB4.** Rehearsal isolatedDB đã kiểm upgrade/down/re-up và từ chối down nếu còn override hoặc ledger rỗng. SQL rollback4 chỉ cho khi TẤT CẢ overridesNULL, kể cả deleted tombstones; sau khi dùng quota tùy chỉnh ưu tiên roll-forward. Không xóa lịch sử hoặc sửa DB để ép rollback. Restoreindexfrontend cũ là bước khác, backend4 vẫn cần giữ.

API POST `/api/v1/hosting-accounts/{id}/quota`, scope global `hosting.quota`, body `{expected_revision,disk_bytes}` chính xác, disk nullable=reset, hữu hạn8MiB..8GiB/bội1024. Account base `plan` giữ nguyên; thêm nullable `disk_quota_override_bytes`, `quota_revision`. Effective quota đưa vào worker payload/usage/reconciliation. Change-plan clears override/increments revision, giữ billing/admin locks; UI có cảnh báo và stale fingerprint/readback kiểm reset. Không gate runtime.

Frontend mới `AdminAccountSettingsPage` +utils/tests, App/whm wiring, client `setAccountQuota`, optionalAccountfields/newscope inadminKeys. Shared PanelPasswordSection/AccountContactSection có optional `onDirtyChange`; settings page dùng callbacks, không bắt mọi click làm dirty. CREATE UI `AccountsPage` giữ frozen key/payload/secret chỉmemory khi uncertain, clears inputs; optional navigation guard passed từApp và create nonce mở lại menu. Cancel uncertain lookup luôn forceGET kể cả query đã active. Tests phủ late credential completion/secret forgetting/no duplicate/masked errors. API create accepts optional thirdidempotencykey, sensitive mode khi passwordpresent, strict202account/jobstatus.

Backend mới `account_quota.go`/tests, `create_password.go`/tests, model/store/worker/quota/mutations/auth/migration plumbing. Read source trước khi tiếp tục; không sửa baselineSQL. Native helper `verify-admin-batch-03-dev.py` đã hoàn tất/cleanup, không tạo thêm packages; browser cleanup readonly xác nhận6 ownhosts không cònhome/UID/vhost/slice và credential disabled. Một số deleted fixture giữ override tronghistory: đừng gọi là native leak hoặc xóa để làm đẹp quota rollback.

Ưu tiên đợt04: xem gate nguồn rồi chọn một nhóm lớn khả thi (Create/Modify primary domain/locale/manual limits; hoặc Feature Manager; hoặc Unlimited quota + agent support). Password OS/SFTP/Digest phải có thiết kế an toàn riêng, hiện không có. Không tick từ scoped panel-password/finite quota/contact đã làm. Admin tiếp tục trước user/email, không antislop; giữ WHM chuẩn. Ba agents complete; AGY review source supplied only, headless không tựđọcrepo. Private.local chứa credentialscripts/logs, không commit/đọc ra stdout; không retry credentialdeletion đã bị approvalblock. Browser adminlive03/adminref03 được đóng sauverification.

## Đợt02 và trước — hồ sơ lịch sử, không dùng hash/count cũ để deploy

## Trạng thái mới nhất — ưu tiên phần này

Đợt02 đã triển khai và nghiệm thu riêng 4 thao tác: CHANGE package, UNSUSPEND, DELETE hosting và DELETE package. Đọc `admin-batch-02-verification.md` + `reference/admin-batch-02-acceptance-record.json`. Tổng admin454: **6 accepted / 448 còn mở (98,68%)**, công cụ hoàn tất thao tác2/255, còn253; kỹ thuật11done/35partial/408missing. Catalogue toàn sản phẩm749 không thay. Không dùng tỷ lệ đếm dòng làm effort/time.

Code mới: `internal/control/plan_delete.go` + tests; `AdminAccountActionsPage`/utils/tests và `AdminPackageActionsPage`/tests. App/whm routing cho Upgrade/Suspension/Terminate và Add/Edit/Delete Package đã tách riêng. Account chooser 2 bước, sau chọn ẩn bảng để tập trung form. Client account mutations nhận optional idempotency key cuối; freeze/replay khi uncertain. Các UI chỉ báo success sau job đúng account+succeeded+fresh metadata. Parent package workflow có context/editor-generation guards và giữ draft khi conflict.

Kiểm chứng cuối: **284 frontend PASS**, build/typecheck và go vet PASS; **236 Linux/PostgreSQL control PASS**,1 test opt-in nativeDB cũ skip. Agent không đổi, không fullagent rerun. Native12MiB→quota9MiB, website503, vẫn view/shrink-edit/delete tệp, trim→background auto-recover200; UID/kernelquota/slice limits được đối chiếu. Billing/admin locks độc lập. Package delete guarded/version/CSRF/replay/FK/concurrency và names reserved. Public Edge desktop/mobile fullworkflow+negative503 frozenkey/readback-onlyretry+wrong-role gate; fixtures cleanup đã so OS.

**Baseline triển khai mới:** panel `55c4a62228894bff1708ac92fdd67b7c462f1408deab3a12365a0778382644fd`; agent vẫn `dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910`; schema3; assets `index-BYVtp_dB.js`, `index-bKXox-AX.css`. Backend/index backup `/opt/hosting-native/backups/admin-batch-02-20261208T005346Z`, final UI backup `/opt/hosting-native/backups/admin-batch-02-final-20261208T010336Z`.

Delete Package là hard-delete catalog, giữ immutable revisions/audit/idempotency. Tên không dùng lại được; bất kỳ account tham chiếu kể cả deleted chặn409. Hai gói native fixture đã dùng được archive (không xóa history hoặc tombstone). Gói browser/never-assigned đã true-delete; ba hosting browser và một hosting native đều không còn OS footprint. Không chạy lại nativehelper nếu không cần vì mỗi lần thêm immutable history/used archived package vào catalog giới hạn200.

**Ưu tiên đợt03:** Create/Modify Account, Password/Quota và package/Feature Manager. Nền runtime vẫn mở cho toàn user. Add/Edit Package vẫn partial (bandwidth/mail/DB/domain/FTP/shell/CGI/locale/IP/feature list/extension values; chưa tự cập nhật hàng loạt các account phiên bản cũ). SUSPEND vẫn partial vì chưa reason text/reseller unsuspend lock; không đồng nhất admin_suspended với reseller ACL. KEEP_DNS và bulk terminate vẫn thiếu. Security/service management, DNS/SSL, backup/restore tiếp sau; email vẫn xếp sau.

AGY batch02 không đọc được repo headless vì command permission; parent đã gửi nội dung source để review không dùng tools. Không ghi AGY tự đọc schema/chạy native. Ba subagents complete, có thể tái sử dụng; ownership cần rõ. Playwright adminlive02/adminref02 được đóng sau verification; .local chứa credential scripts/logs private không commit. Không retry các credential deletion từng bị approval block.

## Hồ sơ đợt01 — baseline lịch sử, không dùng hash/count dưới đây để deploy mới

Đọc `admin-progress.md`, `admin-batch-01-verification.md` và `reference/admin-batch-01-acceptance-record.json` trước. Người dùng yêu cầu làm toàn bộ admin trước, triển khai theo đợt lớn, dùng sub-agents + Antigravity, tận dụng nguồn mở phù hợp; không xin lại quyền root/triển khai đã cấp. Không dùng antislop. Mọi runtime mở cho mọi hosting. Email vẫn ưu tiên sau.

Đợt 01 đã deploy thật: token manager CRUD, diagnostics/services/swap/disks/processes, native jobs monitor, CSV. Đã kiểm 269 frontend + 227 Linux/PostgreSQL; 1 native DB test opt-in cũ không chạy. Không chạy lại full agent suite vì agent không đổi. Browser public/password admin, negative cases, mobile, token live ACL/IP/expiry/revoke + derived cookie 401 và native OS comparisons đã qua; token fixtures đã thu hồi.

Panel hash `75b2a884c36aa4a1cdf1ae543354d00763a63e72577db8077ec4e8c076f990bc`; agent hash `dd28aa073ab33de0276a99d06e5c8f67c5cd18ffb2112fcfc81bae9c86d58910`; schema3; assets `index-BcK-l2W0.js`, `index-DRGsF8U3.css`. VPS `/opt/hosting-native`, root SSH key `150.95.105.71`. Ref cPanel root SSH key `118.27.117.204`, version11.138.0.37, khảo sát chỉ đọc hoặc fixture riêng. Không thay cấu hình/mật khẩu/dữ liệu mẫu.

Tổng admin454 thao tác/255 công cụ/32 nhóm: release2 (Favorites + CSV), còn452 (99,56%). Kỹ thuật theo hồ sơ:10done/35partial/409missing. Tỷ lệ đếm dòng, không phải effort/time. Token ba mutation kỹ thuật done, vẫn **open release** vì full UI/form/ACL layout chưa đủ. Service probes, iostat rates, CPU%/process tree và WHM queue semantics vẫn partial. Không tick từ màn hình read-only.

Ưu tiên đợt02: Account Information/Functions + Packages. Khảo sát UI mẫu, rà API hiện có, gom Create/Modify/Upgrade/Suspend/Terminate và package lifecycle thành workflow admin rõ ràng; chạy fixtures riêng theo quota/ownership/scopes/CSRF/idempotency. Nhiều backend tồn tại nhưng UI chỉ đưa về account overview: không đóng riêng từng công cụ từ menu đó. Hoàn thiện các gate có nền tảng trước, rồi Security/service management, DNS/AutoSSL và backup/restore, sau đó reseller/transfer/IP/cluster/store/gateway.

Checklist nguồn: `reference/checklist-implementation-updates.json` ghi trạng thái kỹ thuật; `reference/checklist-completions.json` chỉ thao tác đủ nghiệm thu; `reference/survey-ui-acceptance.json` theo từng tool. Tái tạo bằng `python scripts/build-parity-checklist.py` rồi `python scripts/build-admin-progress.py`. Không sửa catalogue baseline hoặc âm thầm loại vendor/legacy khỏi mẫu số.

Giữ thông tin đăng nhập trong protected state `/var/lib/hosting-native-test-access/state.json` và environment; không in vào log. Không chạy helper `verify-current-test-logins.py` ra stdout vì nó in credentials. Các token thử mới phải finally revoke; không đụng key người dùng có sẵn. `.local` chứa private scripts/logs không commit. Có các lần xóa file credentials bị approval review chặn ở phiên trước; không tìm đường vòng hoặc lặp lại hành động xóa đó.

Các agent Carver/Parfit/Nash hoàn tất, có thể tái sử dụng theo ownership rõ. Antigravity `agy` có sẵn, review đợt01 là design review theo summary, không phải source audit. Không báo nó đã đọc code nếu chưa đưa code.
