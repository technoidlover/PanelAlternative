"""Report mapped WHM menu availability, never strict parity or native acceptance.

Only writes docs/admin-mvp.md and docs/reference/admin-mvp.json. The action
mapping deliberately uses a strict, one-entry-per-line parser: source format
changes must fail visibly rather than silently reducing the enabled count.
"""
import ast
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
EXPECTED_MENU_TOOLS = 255
STATUSES = ('enabled_readonly', 'enabled_partial', 'not_available')
READ_ACTIONS = {
    'accounts', 'suspended', 'overview', 'plans', 'server', 'services',
    'processes', 'disks', 'queue', 'inventory-aliases', 'inventory-domains',
    'inventory-over-quota', 'system-network', 'system-time', 'system-software',
    'system-security', 'system-certificates',
}
TS_STRING = r"'(?:[^'\\\r\n]|\\[^\r\n])*'"
ENTRY = re.compile(
    rf"^  (?P<label>{TS_STRING}): \{{ action:(?P<action>{TS_STRING}), "
    rf"scopes:\[(?P<scopes>(?:{TS_STRING}(?:,{TS_STRING})*)?)\], "
    rf"note:(?P<note>{TS_STRING}) \}},$"
)


def normalize(label):
    return re.sub(r' for WHM$', '', re.sub('[®™]', '', label))


def parse_actions(source):
    declarations = re.findall(r'^export type WhmAction = (.+);$', source, re.M)
    if len(declarations) != 1 or not re.fullmatch(rf'{TS_STRING}(?: \| {TS_STRING})*', declarations[0]):
        raise ValueError('Cannot strictly parse WhmAction union')
    declared = {ast.literal_eval(token) for token in re.findall(TS_STRING, declarations[0])}
    start = 'const actions: Record<string, { action: WhmAction; scopes: string[]; note: string }> = {'
    lines = source.splitlines()
    if lines.count(start) != 1:
        raise ValueError('Cannot locate exactly one WHM actions mapping')
    entries = {}
    closed = False
    for number in range(lines.index(start) + 1, len(lines)):
        line = lines[number]
        if line == '};':
            closed = True
            break
        if not line.strip():
            continue
        match = ENTRY.fullmatch(line)
        if not match:
            raise ValueError(f'Unparsed WHM mapping at line {number + 1}; expected one strict entry per line')
        label, action, note = (ast.literal_eval(match[name]) for name in ('label', 'action', 'note'))
        scopes = [ast.literal_eval(token) for token in re.findall(TS_STRING, match['scopes'])]
        if label in entries:
            raise ValueError(f'Duplicate WHM action label: {label}')
        if action not in declared:
            raise ValueError(f'Unknown WHM action: {action}')
        if not label or not note or not scopes or len(scopes) != len(set(scopes)):
            raise ValueError(f'Incomplete WHM mapping: {label}')
        entries[label] = {'action': action, 'scopes': scopes, 'note': note}
    if not closed or not entries:
        raise ValueError('Empty or unterminated WHM actions mapping')
    return entries


def build_report(catalog, actions):
    if not isinstance(catalog, list) or len(catalog) != EXPECTED_MENU_TOOLS:
        raise ValueError(f'Expected unchanged catalogue denominator: {EXPECTED_MENU_TOOLS}')
    items, seen, used = [], set(), set()
    for tool in catalog:
        if not isinstance(tool, dict) or any(not isinstance(tool.get(k), str) or not tool[k] for k in ('id', 'group', 'label', 'source')) or not isinstance(tool.get('legacy'), bool):
            raise ValueError('Malformed WHM catalogue entry')
        if tool['id'] in seen:
            raise ValueError(f'Duplicate WHM catalogue id: {tool["id"]}')
        seen.add(tool['id'])
        label = normalize(tool['label'])
        mapping = actions.get(label)
        if mapping:
            used.add(label)
            status = 'enabled_readonly' if mapping['action'] in READ_ACTIONS else 'enabled_partial'
            action, scopes, note = mapping['action'], mapping['scopes'], mapping['note']
        else:
            status, action, scopes = 'not_available', None, []
            note = ('Giao diện legacy hoặc phụ thuộc phiên bản; chưa triển khai.' if tool['legacy']
                    else 'Chưa triển khai; chưa có thao tác trên máy chủ.')
        items.append({**tool, 'normalized_label': label, 'status': status, 'action': action, 'scopes': scopes, 'note': note})
    counts = {status: sum(row['status'] == status for row in items) for status in STATUSES}
    groups = []
    for group in sorted({row['group'] for row in items}):
        group_items = [row for row in items if row['group'] == group]
        group_counts = {status: sum(row['status'] == status for row in group_items) for status in STATUSES}
        groups.append({'group': group, 'menu_tools_total': len(group_items), **group_counts})
    return {
        'schema_version': 1,
        'scope': 'WHM admin MVP: basic-enabled MENU tools from static action mappings; not full implementation, acceptance, native verification or deployed availability.',
        'sources': ['web/src/utils/whm.ts', 'web/src/data/whm-tools.json'],
        'normalization': 'Remove ® and ™, then the trailing literal " for WHM", matching whmTools.',
        'status_definitions': {
            'enabled_readonly': 'Có mapping tới màn hình đọc/list hệ thống, diagnostics, queue hoặc inventory/account list. Chỉ đếm lối vào đọc; màn hình có thể có thao tác riêng theo quyền, xem note.',
            'enabled_partial': 'Có mapping tới workflow khác với phạm vi giới hạn; không xác nhận toàn bộ chức năng WHM đã làm hoặc nghiệm thu.',
            'not_available': 'Không có action mapping khớp catalogue; placeholder vẫn chưa khả dụng, kể cả khi menu hiển thị cho admin.',
        },
        'limitations': [
            'Đếm từng entry catalogue, không đếm action duy nhất; nhiều menu có thể mở cùng một trang.',
            'Enabled chỉ là có mapping UI; quyền scopes và global-admin còn được kiểm tra lúc chạy. Báo cáo không chạy native test, browser hoặc deploy.',
            'enabled_readonly mô tả lối vào đọc tối thiểu, không bảo đảm toàn màn hình không có mutation: Process Manager có TERM/KILL với quyền riêng theo note.',
            'Không sửa checklist parity, ledger nghiệm thu hoặc mẫu số 454 thao tác admin / 255 menu. Legacy và placeholder vẫn nằm trong mẫu số.',
        ],
        'menu_tools_total': len(items),
        'basic_enabled_menu_tools': counts['enabled_readonly'] + counts['enabled_partial'],
        'status_counts': counts,
        'mapping_entries_total': len(actions),
        'unused_mapping_labels': sorted(set(actions) - used),
        'inspection_navigation': {
            'catalogue_menu_entries': sum(bool(row['action']) and row['action'].startswith('system-') for row in items),
            'in_page_sections': [
                {'kind': kind, 'title': title} for kind, title in (
                    ('network', 'Networking Setup'), ('time', 'Server Time'),
                    ('software', 'Installed Software'), ('security', 'Security Overview'),
                    ('certificates', 'SSL/TLS Certificates'),
                )
            ],
            'time_access': 'in_page_section_switch',
            'counts_as_catalogue_entry': False,
            'verification': 'Navigation metadata for parent-owned UI integration; this generator does not verify UI behavior or deployed availability.',
        },
        'groups': groups,
        'items': items,
    }


def table_cell(value):
    return str(value).replace('&', '&amp;').replace('<', '&lt;').replace('>', '&gt;').replace('|', '&#124;').replace('\r', ' ').replace('\n', '<br>')


def markdown(report):
    counts = report['status_counts']
    out = [
        '# Admin MVP — menu có lối vào cơ bản', '',
        '**Đây là báo cáo mapping menu, không phải tỷ lệ hoàn tất hoặc nghiệm thu cPanel/WHM.**', '',
        f'- Basic-enabled MENU tools: **{report["basic_enabled_menu_tools"]}/{report["menu_tools_total"]}**.',
        *[f'- `{status}`: **{counts[status]}**.' for status in STATUSES], '',
        'Nguồn: `web/src/utils/whm.ts` đối chiếu toàn bộ `web/src/data/whm-tools.json`. Chuẩn hóa bỏ ®/™ và hậu tố ` for WHM`, giống frontend. Không dùng action union đơn thuần để bật placeholder.', '',
        '## Cách đọc', '',
        *[f'- `{status}`: {definition}' for status, definition in report['status_definitions'].items()], '',
        *[f'- {limitation}' for limitation in report['limitations']], '',
        'Đối chiếu riêng [tiến độ nghiêm ngặt](admin-progress.md) và [checklist parity](checklist-cpanel-whm.md). Kế hoạch ưu tiên: [ba phiên admin](admin-three-session-plan.md).', '',
        '## Theo nhóm menu', '',
        '| Nhóm | Tổng menu | enabled_readonly | enabled_partial | not_available |',
        '|---|---:|---:|---:|---:|',
    ]
    for group in report['groups']:
        out.append(f'| {table_cell(group["group"])} | {group["menu_tools_total"]} | {group["enabled_readonly"]} | {group["enabled_partial"]} | {group["not_available"]} |')
    out += ['', '## Toàn bộ menu và giới hạn thực tế', '',
            '| Nhóm | Menu | Action | Trạng thái MVP | Giới hạn / ghi chú mapping |',
            '|---|---|---|---|---|']
    for item in report['items']:
        out.append('| ' + ' | '.join(table_cell(item[key] if item[key] is not None else '—') for key in ('group', 'label', 'action', 'status', 'note')) + ' |')
    out += ['', '## Mapping chưa được catalogue dùng', '']
    out += [f'- {table_cell(label)}' for label in report['unused_mapping_labels']] or ['Không có.']
    if 'Server Time' in report['unused_mapping_labels']:
        navigation = report['inspection_navigation']
        out += ['', f'**Điều hướng phase 1:** {navigation["catalogue_menu_entries"]} menu hiện có mở trang inspection với năm mục trong trang: Networking Setup, Server Time, Installed Software, Security Overview và SSL/TLS Certificates. `Server Time` được truy cập bằng bộ chuyển mục trong trang, không phải entry catalogue thứ tám. Đây là metadata điều hướng cho phần UI do parent tích hợp; generator không kiểm chứng hành vi UI hoặc deploy. Không cộng năm mục trong trang vào số menu enabled hoặc mẫu số 255.']
    out += ['', 'Mapping không khớp không được tính enabled. Alias dùng chung action vẫn đếm riêng theo từng menu catalogue.', '',
            'Tái tạo: `python -X utf8 scripts/build-admin-mvp.py`. JSON: [admin-mvp.json](reference/admin-mvp.json). Generator chỉ ghi hai báo cáo MVP; không ghi file parity/acceptance.', '']
    return '\n'.join(out)


def build():
    actions = parse_actions((ROOT / 'web/src/utils/whm.ts').read_text(encoding='utf-8'))
    catalog = json.loads((ROOT / 'web/src/data/whm-tools.json').read_text(encoding='utf-8'))
    report = build_report(catalog, actions)
    (ROOT / 'docs/reference/admin-mvp.json').write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    (ROOT / 'docs/admin-mvp.md').write_text(markdown(report), encoding='utf-8')
    print(json.dumps({key: report[key] for key in ('menu_tools_total', 'basic_enabled_menu_tools', 'status_counts', 'unused_mapping_labels')}, ensure_ascii=False))


if __name__ == '__main__':
    build()
