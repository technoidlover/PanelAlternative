"""Record backup-run MVP acceptance without implying full account backup."""
import json
from pathlib import Path

root = Path(__file__).resolve().parents[1]
ref = root / 'docs/reference'
raw = (root / '.local/admin-backup-run-browser.log').read_text(encoding='utf-8-sig')
result, _ = json.JSONDecoder().raw_decode(raw.split('### Result', 1)[1].lstrip())
assert result['pass'] and result['file_snapshots'] == 3 and result['database_snapshots'] == 2 and result['page_errors'] == 0
doc = 'docs/admin-backup-run.md'
def write(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
write(ref / 'admin-backup-run-acceptance.json', {
    'date': '2026-12-15', 'public_browser': result,
    'scope': 'One hosting, three file-area snapshots and two native database snapshots; sequential and local only',
    'new_full_parity_releases': [],
})
p = ref / 'checklist-implementation-updates.json'
updates = json.loads(p.read_text(encoding='utf-8'))
updates['WHM.BACKUP.BACKUP_USER_SELECTION.SELECT'] = {
    'status': 'partial', 'date': '2026-12-15', 'evidence_docs': [doc],
    'note_vi': 'MVP chọn một hosting và chạy tuần tự ba vùng tệp cùng database MariaDB/PostgreSQL, kết quả từng bước, dừng khi lỗi/chưa rõ, biên bản metadata JSON. Public fixture 3 file + 2 DB snapshot ready đã kiểm. Không chọn policy/lịch backup nhiều user kiểu WHM, không full-account/off-site hoặc snapshot đồng thời.',
}
write(p, updates)
print(json.dumps({'public_pass': True, 'partial_updated': 1, 'strict_accepted_added': 0}))
