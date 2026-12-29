import type { ReactNode } from 'react';

export type PanelIconName = 'tools' | 'accounts' | 'plans' | 'session' | 'files' | 'sftp' | 'database' | 'domains' | 'runtime' | 'usage' | 'security' | 'mail' | 'backup' | 'search' | 'menu' | 'close' | 'chevron' | 'limits';

const detail = 'var(--icon-detail, #c85b25)';
const shapes: Record<PanelIconName, ReactNode> = {
  tools: <><path d="m5 5 5 5-1 4 13 13 5-5-13-13-4 1-5-5Zm14 0 5-1 4 4-1 5-5 5M5 23l8-8M4 25l3 3 3-3" /><path stroke={detail} d="m21 21 3 3M5 8l3-3" /></>,
  accounts: <><circle cx="13" cy="10" r="5" /><path d="M3 27v-3c0-5 4-8 10-8 4 0 7 1 9 4M23 6a5 5 0 0 1 0 9" /><path stroke={detail} d="M25 21v8m-4-4h8" /></>,
  plans: <><path d="M6 4h15l5 5v19H6ZM21 4v6h5M10 15h12M10 20h8" /><path stroke={detail} d="m18 25 3 3 6-7" /></>,
  session: <><rect x="4" y="5" width="24" height="19" rx="1" /><path d="M11 28h10m-5-4v4" /><path stroke={detail} d="m9 11 4 4-4 4m8 0h6" /></>,
  files: <><path d="M3 9V6h10l3 3h13v18H3Z" /><path stroke={detail} d="M3 9h26M7 6h6l3 3" /></>,
  sftp: <><path d="M5 5h17v9M5 5v22h17v-5M9 10h7M9 15h5" /><rect x="18" y="19" width="11" height="10" rx="1" /><path stroke={detail} d="M20 19v-3a3.5 3.5 0 0 1 7 0v3m-4 4v2" /></>,
  database: <><ellipse cx="16" cy="6" rx="11" ry="4" /><path d="M5 6v19c0 5 22 5 22 0V6M5 15c0 5 22 5 22 0" /><path stroke={detail} d="M5 22c0 5 22 5 22 0" /></>,
  domains: <><circle cx="16" cy="16" r="12" /><ellipse cx="16" cy="16" rx="5" ry="12" /><path d="M4 16h24M7 9h18" /><path stroke={detail} d="M7 23h18" /></>,
  runtime: <><rect x="3" y="5" width="26" height="22" rx="1" /><path d="M3 10h26m-21-3h1m3 0h1" /><path stroke={detail} d="m10 15-4 4 4 4m12-8 4 4-4 4m-4-9-4 10" /></>,
  usage: <><path d="m8 4-4 18v6h24v-6L24 4ZM4 22h17M9 25h1m3 0h1" /><path stroke={detail} d="M25 18a6 6 0 1 0 6 6h-6Z" /></>,
  security: <><path d="m16 3 11 5v8c0 6-5 10-11 13C10 26 5 22 5 16V8Z" /><path stroke={detail} d="m10 16 4 4 8-9" /></>,
  mail: <><rect x="3" y="6" width="26" height="20" rx="1" /><path stroke={detail} d="m3 7 13 10L29 7" /><path d="m3 26 9-10m17 10-9-10" /></>,
  backup: <><path d="M7 8a12 12 0 1 1-3 12M3 4v7h7" /><path stroke={detail} d="M16 8v9h7" /></>,
  search: <><circle cx="13" cy="13" r="8" /><path d="m19 19 8 8" /></>,
  menu: <path d="M5 8h22M5 16h22M5 24h22" />,
  close: <path d="m7 7 18 18M25 7 7 25" />,
  chevron: <path d="m12 7 9 9-9 9" />,
  limits: <><path d="M5 7h22M5 16h22M5 25h22" /><path stroke={detail} d="M11 3v8m10 1v8m-7 1v8" /></>,
};

export function PanelIcon({ name, size = 30, className }: { name: PanelIconName; size?: number; className?: string }) {
  return <svg className={className ? `panel-icon ${className}` : 'panel-icon'} width={size} height={size} viewBox="0 0 32 32"
    fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
    {shapes[name]}
  </svg>;
}
