export type AdminSystemKind = 'network' | 'time' | 'software' | 'security' | 'certificates';
export type AdminSystemStatus = 'ok' | 'partial' | 'unavailable';

export interface AdminSystemSection {
  id: string;
  title: string;
  status: AdminSystemStatus;
  columns: string[];
  rows: string[][];
  note: string;
}

export interface AdminSystemResponse {
  kind: AdminSystemKind;
  collected_at: string;
  sections: AdminSystemSection[];
}
