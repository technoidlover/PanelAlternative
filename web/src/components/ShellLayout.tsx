import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import type { Role, ServerStatus } from '../api/types';
import { ChevronDown, UserRound } from 'lucide-react';
import '../styles/whm-shell.css';
import { PanelIcon, type PanelIconName } from './PanelIcon';
import { applyTheme, readTheme, saveTheme, THEME_STORAGE_KEY } from '../utils/theme';

export interface NavItem {
  id: string;
  label: string;
  count?: number;
  icon?: PanelIconName;
  group?: string;
  disabled?: boolean;
  description?: string;
}

export interface ShellSearchEntry {
  id: string;
  label: string;
  category: string;
  keywords?: string;
  onSelect: () => void;
  disabled?: boolean;
  description?: string;
}

export interface ShellLayoutProps {
  role: Role;
  scopes: string[];
  navItems: NavItem[];
  activeNav: string;
  onSelectNav: (id: string) => void;
  onLogout: () => void;
  loggingOut: boolean;
  activePollCount: number;
  searchEntries?: ShellSearchEntry[];
  accountLabel?: string;
  serverStatus?: ServerStatus | null;
  children: ReactNode;
}

export function normalizeToolQuery(value: string): string {
  return value.normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/[đĐ]/g, 'd').toLowerCase().trim().replace(/\s+/g, ' ');
}

export function toolSearchResults(entries: readonly ShellSearchEntry[], query: string): ShellSearchEntry[] {
  const terms = normalizeToolQuery(query).split(' ').filter(Boolean);
  return entries.filter(entry => {
    const text = normalizeToolQuery(`${entry.label} ${entry.category} ${entry.keywords ?? ''}`);
    return terms.every(term => text.includes(term));
  }).sort((a,b)=>{
    const rank=(entry:ShellSearchEntry)=>normalizeToolQuery(entry.label)===normalizeToolQuery(query)?0:normalizeToolQuery(entry.label).startsWith(normalizeToolQuery(query))?1:2;
    return rank(a)-rank(b);
  }).slice(0, 10);
}

export function selectFirstToolResult(entries: readonly ShellSearchEntry[], query: string): boolean {
  const first = toolSearchResults(entries, query)[0];
  if (!first || first.disabled) return false;
  first.onSelect();
  return true;
}

export function toolSearchShortcutAllowed(event: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'metaKey' | 'altKey' | 'shiftKey' | 'defaultPrevented' | 'target'>): boolean {
  if (event.defaultPrevented || event.altKey || event.shiftKey) return false;
  if (event.key.toLowerCase() === 'k' && (event.ctrlKey || event.metaKey)) return true;
  if (event.key !== '/' || event.ctrlKey || event.metaKey) return false;
  const target = event.target as HTMLElement | null;
  return !target?.isContentEditable && !target?.closest?.('input, textarea, select, [contenteditable]:not([contenteditable="false"]), [role="textbox"], [role="combobox"]');
}

export function navPanelIcon(id: string): PanelIconName {
  const icons: Record<string, PanelIconName> = { home: 'tools', tools: 'tools', accounts: 'accounts', plans: 'plans', session: 'session', files: 'files', sftp: 'sftp', databases: 'database', database: 'database', domains: 'domains', runtime: 'runtime', usage: 'usage', security: 'security', mail: 'mail', mailboxes: 'mail', 'mail-domains': 'mail', backup: 'backup', limits: 'limits', hosting: 'tools' };
  return icons[id] ?? 'tools';
}

export function ShellLayout({ role, navItems, activeNav, onSelectNav, onLogout, loggingOut, activePollCount, searchEntries, accountLabel, serverStatus, children }: ShellLayoutProps) {
  const [theme, setTheme] = useState(readTheme);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [searchOpen, setSearchOpen] = useState(false);
  const [navFilter, setNavFilter] = useState('');
  const [expandedGroups, setExpandedGroups] = useState<string[] | null>(null);
  const drawerRef = useRef<HTMLElement>(null);
  const drawerCloseRef = useRef<HTMLButtonElement>(null);
  const drawerOpenerRef = useRef<HTMLButtonElement | null>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const searchRegionRef = useRef<HTMLFormElement>(null);
  const searchId = useId();
  const resultsId = `${searchId}-results`;
  const themeId = useId();

  useEffect(() => {
    applyTheme(theme);
  }, [theme]);

  useEffect(() => {
    const onStorage = (event: StorageEvent) => {
      if (event.key === THEME_STORAGE_KEY || event.key === null) setTheme(readTheme());
    };
    window.addEventListener('storage', onStorage);
    return () => window.removeEventListener('storage', onStorage);
  }, []);

  useEffect(() => {
    if (!drawerOpen) return;
    const previousFocus = drawerOpenerRef.current ?? document.activeElement as HTMLElement | null;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    const visible = (element: HTMLElement) => {
      const style = window.getComputedStyle(element);
      return element.getClientRects().length > 0 && style.visibility === 'visible' && style.display !== 'none' && !element.closest('[inert]');
    };
    const focusables = () => Array.from(drawerRef.current?.querySelectorAll<HTMLElement>('button:not(:disabled), summary, a[href], [tabindex]:not([tabindex="-1"])') ?? []).filter(visible);
    const focusDrawer = () => {
      const close = drawerCloseRef.current;
      const target = close && visible(close) ? close : focusables()[0] ?? drawerRef.current;
      target?.focus({ preventScroll: true });
      if (!drawerRef.current?.contains(document.activeElement)) drawerRef.current?.focus({ preventScroll: true });
    };
    let layoutFrame = 0;
    const firstFrame = window.requestAnimationFrame(() => {
      layoutFrame = window.requestAnimationFrame(focusDrawer);
    });
    const onTransitionEnd = (event: TransitionEvent) => {
      if (event.target === drawerRef.current && !drawerRef.current?.contains(document.activeElement)) focusDrawer();
    };
    const drawer = drawerRef.current;
    drawer?.addEventListener('transitionend', onTransitionEnd);
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') { event.preventDefault(); setDrawerOpen(false); }
      if (event.key === 'Tab') {
        const controls = focusables();
        const target = event.shiftKey ? controls.at(-1) : controls[0];
        const boundary = event.shiftKey ? controls[0] : controls.at(-1);
        if (!controls.length || document.activeElement === drawerRef.current || document.activeElement === boundary || !drawerRef.current?.contains(document.activeElement)) {
          event.preventDefault(); (target ?? drawerRef.current)?.focus({ preventScroll: true });
        }
      }
    };
    const onResize = () => { if (window.innerWidth > 860) setDrawerOpen(false); };
    document.addEventListener('keydown', onKey);
    window.addEventListener('resize', onResize);
    return () => {
      window.cancelAnimationFrame(firstFrame);
      window.cancelAnimationFrame(layoutFrame);
      drawer?.removeEventListener('transitionend', onTransitionEnd);
      document.removeEventListener('keydown', onKey);
      window.removeEventListener('resize', onResize);
      document.body.style.overflow = previousOverflow;
      if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true });
    };
  }, [drawerOpen]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!drawerOpen && toolSearchShortcutAllowed(event)) {
        event.preventDefault(); searchRef.current?.focus(); setSearchOpen(true);
      }
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [drawerOpen]);

  useEffect(() => {
    if (!searchOpen) return;
    const onPointer = (event: PointerEvent) => {
      if (!searchRegionRef.current?.contains(event.target as Node)) setSearchOpen(false);
    };
    document.addEventListener('pointerdown', onPointer);
    return () => document.removeEventListener('pointerdown', onPointer);
  }, [searchOpen]);

  const roleLabel = role === 'admin' ? 'Quản trị máy chủ' : 'Tài khoản hosting';
  const handleNavClick = (id: string) => { setDrawerOpen(false); setSearchOpen(false); onSelectNav(id); };
  const entries = searchEntries ?? navItems.map(item => ({ id: item.id, label: item.label, category: 'Điều hướng', disabled:item.disabled, description:item.description,onSelect: () => handleNavClick(item.id) }));
  const results = toolSearchResults(entries, query);
  const finishSearch = () => { setSearchOpen(false); setQuery(''); searchRef.current?.blur(); };
  const displayedNav=role==='admin'&&navFilter ? navItems.filter(item=>normalizeToolQuery(`${item.label} ${item.group??''} ${item.description??''}`).includes(normalizeToolQuery(navFilter))) : navItems;
  const groups = Array.from(new Set(displayedNav.map(item => item.group ?? '')));
  const navigationItem = (item: NavItem) => <li key={item.id}>
    <button type="button" className="nav-item" disabled={item.disabled} title={item.description} aria-current={activeNav === item.id ? 'page' : undefined} onClick={() => handleNavClick(item.id)}>
      {role!=='admin'?<PanelIcon name={item.icon ?? navPanelIcon(item.id)} size={24} />:null}<span className="nav-label">{item.label}{role==='admin'&&item.disabled?<small className="whm-pending-label">Chưa triển khai</small>:null}</span>
      {typeof item.count === 'number' ? <span className="nav-count">{item.count}</span> : null}
    </button>
  </li>;

  return <div className={`app-shell${role==='admin'?' whm-shell':''}`}>
    <a href="#main-content" className="skip-link">Chuyển đến nội dung chính</a>
    <div className={`drawer-backdrop${drawerOpen ? ' open' : ''}`} aria-hidden="true" onClick={() => setDrawerOpen(false)} />
    <aside ref={drawerRef} tabIndex={-1} id="sidebar-nav" className={`sidebar${drawerOpen ? ' open' : ''}`} aria-label="Điều hướng chính" role={drawerOpen ? 'dialog' : undefined} aria-modal={drawerOpen || undefined}>
      <div className="brand-row"><div className="brand-text"><div className="brand-name">{role==='admin'?'Hosting Native Admin':'Hosting Native'}</div><div className="brand-sub">{role==='admin'?'Server Administration':roleLabel}</div></div></div>
      {drawerOpen ? <button ref={drawerCloseRef} className="btn drawer-close" type="button" onClick={() => setDrawerOpen(false)}><PanelIcon name="close" size={20} />Đóng menu</button> : null}
      {role==='admin'?<div className="whm-sidebar-tools"><div><button type="button" onClick={()=>setExpandedGroups(Array.from(new Set(navItems.map(item=>item.group??''))))}>Expand</button><button type="button" onClick={()=>setExpandedGroups([])}>Collapse</button></div><label className="sr-only" htmlFor={`${searchId}-nav`}>Search Tools</label><input id={`${searchId}-nav`} type="search" placeholder="Search Tools" value={navFilter} onChange={event=>setNavFilter(event.target.value)} /></div>:null}
      <nav aria-label="Danh mục chức năng" className={role === 'admin' ? 'whm-navigation' : undefined}>{groups.map(group => group ? <details className="nav-section" key={group} open={role!=='admin'||Boolean(navFilter)||(expandedGroups===null?displayedNav.some(item=>item.group===group&&item.id===activeNav):expandedGroups.includes(group))}
        onToggle={role==='admin'?event=>{if(navFilter)return;const open=event.currentTarget.open;setExpandedGroups(previous=>{const current=previous??navItems.filter(item=>item.id===activeNav).map(item=>item.group??'');return open?(current.includes(group)?current:[...current,group]):current.filter(value=>value!==group);});}:undefined}><summary>{role==='admin'?<ChevronDown size={15}/>:null}{group}</summary><ul className="nav-list">{displayedNav.filter(item => item.group === group).map(navigationItem)}</ul></details> : <ul className="nav-list" key="home">{displayedNav.filter(item => !item.group).map(navigationItem)}</ul>)}</nav>
      <div className="sidebar-footer"><div className="scope-box"><div className="scope-box-title">{accountLabel ?? roleLabel}</div><div className="scope-box-meta">Giờ Việt Nam · UTC+7</div></div>
        <button type="button" className="btn sidebar-logout" onClick={onLogout} disabled={loggingOut}>{loggingOut ? 'Đang đăng xuất...' : 'Đăng xuất'}</button>
      </div>
    </aside>
    <header className="topbar" inert={drawerOpen}>
      {role==='admin'?<dl className="whm-server-strip"><div><dt>Username</dt><dd>{accountLabel??'—'}</dd></div><div><dt>Hostname</dt><dd>{serverStatus?.host.hostname.value??'—'}</dd></div><div><dt>OS</dt><dd>{serverStatus?.host.os||'—'}</dd></div><div><dt>Panel</dt><dd>Hosting Native 0.1.0</dd></div><div><dt>Load Averages</dt><dd>{serverStatus?.host.load_average.value?.map(value=>value.toFixed(2)).join('  ')??'—'}</dd></div></dl>:null}
      <div className="topbar-left">
        <button type="button" className="menu-toggle" aria-expanded={drawerOpen} aria-controls="sidebar-nav" onClick={event => { drawerOpenerRef.current = event.currentTarget; setSearchOpen(false); setDrawerOpen(value => !value); }}><PanelIcon name="menu" size={22} /><span>Menu</span></button>
        <div className="topbar-identity">{accountLabel ? <span className="topbar-account" title={accountLabel}>{accountLabel}</span> : null}<span className="topbar-context">{roleLabel}</span></div>
      </div>
      <form ref={searchRegionRef} className="tool-search" role="search" aria-label="Tìm công cụ" onSubmit={event => {
        event.preventDefault(); if (selectFirstToolResult(entries, query)) finishSearch();
      }} onBlur={event => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setSearchOpen(false); }} onKeyDown={event => {
        if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); searchRef.current?.focus(); setSearchOpen(false); }
        if (event.key === 'ArrowDown' && event.target === searchRef.current && results.length) {
          event.preventDefault(); setSearchOpen(true);
          window.requestAnimationFrame(() => searchRegionRef.current?.querySelector<HTMLButtonElement>('.tool-search-result')?.focus());
        }
      }}>
        <label className="sr-only" htmlFor={searchId}>Tìm công cụ</label>
        <div className="tool-search-input"><PanelIcon name="search" size={22} />
            <input ref={searchRef} id={searchId} type="search" value={query} placeholder={role==='admin'?'Search Tools and Accounts (/)':'Tìm công cụ (Ctrl+K hoặc /)'} autoComplete="off" aria-keyshortcuts="Control+k Meta+k /" aria-controls={searchOpen ? resultsId : undefined} aria-describedby={`${searchId}-hint`}
            onFocus={() => setSearchOpen(true)} onChange={event => { setQuery(event.target.value); setSearchOpen(true); }} />
          {query ? <button type="button" className="tool-search-clear" aria-label="Xóa tìm kiếm" onClick={() => { setQuery(''); searchRef.current?.focus(); }}><PanelIcon name="close" size={18} /></button> : null}
        </div>
        <span id={`${searchId}-hint`} className="sr-only">Nhấn Ctrl+K hoặc / để tìm. Enter mở kết quả đầu tiên. Escape đóng kết quả.</span>
        {searchOpen ? <div id={resultsId} className="tool-search-results" role="region" aria-label="Kết quả tìm công cụ">
          <p className="tool-search-summary" role="status">{results.length ? `${results.length} kết quả${results.length === 10 ? ' đầu tiên' : ''}` : 'Không tìm thấy công cụ phù hợp với quyền hiện tại.'}</p>
          {results.map(entry => <button key={entry.id} type="button" disabled={entry.disabled} title={entry.description} className="tool-search-result" onClick={() => { entry.onSelect(); finishSearch(); }}><span>{entry.label}</span><span className="tool-search-category">{entry.disabled?'Chưa triển khai · ':''}{entry.category}</span></button>)}
        </div> : null}
      </form>
      <div className="topbar-right">{activePollCount > 0 ? <span className="pill info" aria-live="polite">{activePollCount} tác vụ đang chạy</span> : null}
        {role==='user'?<div className="theme-choice">
          <label htmlFor={themeId}>Giao diện</label>
          <select id={themeId} value={theme} aria-describedby={`${themeId}-hint`} onChange={event => setTheme(saveTheme(event.target.value))}>
            <option value="meridian">Meridian</option>
            <option value="jupiter">Jupiter</option>
          </select>
          <span id={`${themeId}-hint`} className="sr-only">Chọn giao diện bảng điều khiển của bạn. Lựa chọn được lưu trên trình duyệt này.</span>
        </div>:<details className="whm-user-menu" onKeyDown={event=>{if(event.key==='Escape'){event.currentTarget.open=false;event.currentTarget.querySelector('summary')?.focus();}}}><summary aria-label="Tài khoản quản trị"><UserRound size={20}/></summary><div><strong>{accountLabel}</strong><button type="button" onClick={()=>onSelectNav('session')}>Mật khẩu & bảo mật</button><button type="button" onClick={onLogout} disabled={loggingOut}>{loggingOut?'Đang đăng xuất...':'Đăng xuất'}</button></div></details>}
        {role==='user'?<button type="button" className="btn btn-sm" onClick={onLogout} disabled={loggingOut}>{loggingOut ? 'Đang đăng xuất...' : 'Đăng xuất'}</button>:null}
      </div>
    </header>
    <div className="sheet-wrap" inert={drawerOpen}><main id="main-content" className="sheet" tabIndex={-1}>{children}</main></div>
  </div>;
}
