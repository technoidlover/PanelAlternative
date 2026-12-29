import { useState } from 'react';
import { Activity, ChevronDown, Database, FolderOpen, Package, Server, Settings, ShieldCheck, Star, Users } from 'lucide-react';
import type { ServerStatus } from '../api/types';
import { defaultWhmFavorites, type WhmTool } from '../utils/whm';
import { formatBytes, formatDateTime } from '../utils/format';

const FAVORITES='hosting-native.whm.favorites.v1';
function icon(group:string) {
  if(group.includes('Account')||group==='Resellers')return Users;
  if(group.includes('Database'))return Database;
  if(group==='Packages')return Package;
  if(group.includes('Security')||group==='SSL/TLS')return ShieldCheck;
  if(group.includes('Server')||group.includes('System'))return Server;
  return Settings;
}
function loadFavorites(tools:readonly WhmTool[]):string[] {
  try {const value=JSON.parse(localStorage.getItem(FAVORITES)??'null');if(Array.isArray(value))return value.filter((id:unknown):id is string=>typeof id==='string'&&tools.some(t=>t.id===id&&t.action)).slice(0,12);}catch { /* A blocked preference store does not block server management. */ }
  return defaultWhmFavorites(tools);
}
export function WhmHomePage({ tools, status, error, onRefresh, onOpen }: {
  tools:WhmTool[];status:ServerStatus|null;error:string|null;onRefresh:()=>void;onOpen:(tool:WhmTool)=>void;
}) {
  const [favorites,setFavorites]=useState(()=>loadFavorites(tools));
  const [preferenceError,setPreferenceError]=useState(false);
  const toggle=(tool:WhmTool)=>{
    const next=favorites.includes(tool.id)?favorites.filter(id=>id!==tool.id):[...favorites,tool.id].slice(-12);
    setFavorites(next);try{localStorage.setItem(FAVORITES,JSON.stringify(next));setPreferenceError(false);}catch{setPreferenceError(true);}
  };
  const groups=Array.from(new Set(tools.map(t=>t.group)));
  const chosen=tools.filter(t=>favorites.includes(t.id)&&t.action);
  const count=status?.accounts.status==='available'?status.accounts.value:null;
  return <div className="whm-home">
    <h1>Home</h1>
    {error?<div className="banner error" role="alert"><div className="banner-body">Không tải được thông tin máy chủ. Các giá trị chưa có dữ liệu hiển thị dấu —.</div><button className="btn btn-sm" onClick={onRefresh}>Thử lại</button></div>:null}
    <div className="whm-home-layout">
      <div className="whm-home-primary">
        <section className="whm-home-section" aria-label="Favorites">
          <div className="whm-section-title"><h2>Favorites</h2><span className="field-hint">Dùng biểu tượng sao để chọn công cụ</span></div>
          {preferenceError?<p role="status">Lựa chọn được giữ trong phiên này; trình duyệt chưa lưu được tùy chọn.</p>:null}
          {chosen.length?<div className="whm-favorites">{chosen.map(tool=>{const Icon=icon(tool.group);return <article className="whm-favorite" key={tool.id}><Icon aria-hidden="true"/><div><button type="button" onClick={()=>onOpen(tool)}>{tool.label}</button><p>{tool.note}</p></div><button type="button" className="whm-star" aria-label={`Bỏ yêu thích ${tool.label}`} aria-pressed="true" onClick={()=>toggle(tool)}><Star size={17} fill="currentColor" aria-hidden="true"/></button></article>;})}</div>:<p>Chưa có công cụ yêu thích. Chọn biểu tượng sao trong danh mục Tools.</p>}
        </section>
        <section className="whm-home-section" aria-label="Tools"><h2>Tools</h2>
          {groups.map(group=>{const Icon=icon(group);return <details className="whm-tools-group" key={group}><summary><Icon size={25} aria-hidden="true"/>{group}<ChevronDown aria-hidden="true"/></summary><div className="whm-home-tool-list">{tools.filter(t=>t.group===group).map(tool=><div className="whm-home-tool" key={tool.id}><button type="button" disabled={!tool.action} title={tool.note} onClick={()=>onOpen(tool)}>{tool.label}<small>{tool.action?tool.note:'Chưa triển khai'}</small></button>{tool.action?<button type="button" className="whm-star" aria-label={`${favorites.includes(tool.id)?'Bỏ':'Thêm'} yêu thích ${tool.label}`} aria-pressed={favorites.includes(tool.id)} onClick={()=>toggle(tool)}><Star size={16} fill={favorites.includes(tool.id)?'currentColor':'none'} aria-hidden="true"/></button>:null}</div>)}</div></details>;})}
        </section>
      </div>
      <aside aria-label="Statistics"><h2>Statistics</h2><div className="whm-statistics">
        <div className="whm-status-row"><Activity aria-hidden="true"/><strong>Server Monitoring</strong></div>
        <dl>
          <dt>Hostname</dt><dd>{status?.host.hostname.value??'—'}</dd>
          <dt>Operating System</dt><dd>{status?.host.os||'—'}</dd>
          <dt>Load Averages</dt><dd>{status?.host.load_average.value?.map(n=>n.toFixed(2)).join(' / ')??'—'}</dd>
          <dt>Memory Available</dt><dd>{status?.host.memory.status==='available'?`${formatBytes(status.host.memory.value.available_bytes)} / ${formatBytes(status.host.memory.value.total_bytes)}`:'—'}</dd>
          <dt>Disk Available</dt><dd>{status?.host.root_filesystem.status==='available'?formatBytes(status.host.root_filesystem.value.available_bytes):'—'}</dd>
          <dt>Accounts</dt><dd>{count?`${count.active} hoạt động · ${count.suspended} tạm khóa`:'—'}</dd>
          <dt>Agent / Database</dt><dd>{status?`${status.agent.status} / ${status.database.status}`:'—'}</dd>
          <dt>Last Updated</dt><dd>{status?formatDateTime(status.collected_at):'Chưa có mẫu dữ liệu'}</dd>
        </dl><button className="btn btn-sm" type="button" onClick={onRefresh}>Làm mới thống kê</button>
      </div></aside>
    </div>
    <footer className="field-hint"><FolderOpen size={14} aria-hidden="true"/> Hosting Native · Server Administration</footer>
  </div>;
}
