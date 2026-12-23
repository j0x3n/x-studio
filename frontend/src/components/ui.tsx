import { useEffect, useRef, type ReactNode } from 'react'
import { X, Inbox, Info, Menu, SlidersHorizontal, Sparkles } from 'lucide-react'
import { useAssistant } from '../lib/assistant'
import { useMobileNav } from './Shell'
import { NoticeBell } from './NoticeBell'

// 顶栏 = 页头；说明按需查看，不占用常驻说明区。
// 只传 crumbs 时最后一项当标题；传了 title 时 crumbs 全部当上级。
export function Topbar({ crumbs = [], title, sub, children }: { crumbs?: ReactNode[]; title?: ReactNode; sub?: ReactNode; children?: ReactNode }) {
  const assist = useAssistant()
  const openNav = useMobileNav()
  const info = useRef<HTMLDetailsElement>(null)
  const positionInfo = () => {
    const panel = info.current?.querySelector<HTMLElement>('.topbar-info-content')
    if (!info.current?.open || !panel) return
    const anchor = info.current.getBoundingClientRect()
    const left = Math.max(16, Math.min(anchor.left, document.documentElement.clientWidth - panel.getBoundingClientRect().width - 16))
    panel.style.left = `${left - anchor.left}px`
  }
  useEffect(() => {
    const closeOutside = (e: PointerEvent) => {
      if (info.current?.open && e.target instanceof Node && !info.current.contains(e.target)) info.current.open = false
    }
    const closeEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && info.current?.open) {
        info.current.open = false
        info.current.querySelector('summary')?.focus()
      }
    }
    document.addEventListener('pointerdown', closeOutside)
    document.addEventListener('keydown', closeEscape)
    window.addEventListener('resize', positionInfo)
    return () => {
      document.removeEventListener('pointerdown', closeOutside)
      document.removeEventListener('keydown', closeEscape)
      window.removeEventListener('resize', positionInfo)
    }
  }, [])
  const parents = title === undefined ? crumbs.slice(0, -1) : crumbs
  const head = title === undefined ? crumbs[crumbs.length - 1] : title
  return (
    <header className="topbar">
      {openNav && (
        <button type="button" className="btn btn-ghost btn-icon mobile-nav-btn" onClick={openNav} aria-label="打开导航菜单" title="菜单">
          <Menu />
        </button>
      )}
      <div className="tb-head">
        {parents.length > 0 && (
          <span className="crumbs">
            {parents.map((c, i) => <span key={i} className="inline">{i > 0 && <span className="sep" />}{c}</span>)}
            <span className="sep" />
          </span>
        )}
        <h1 className="tb-title">{head}</h1>
      </div>
      {sub && <details className="topbar-info" ref={info} onToggle={positionInfo}><summary className="btn btn-ghost btn-icon" role="button" aria-label="页面说明" title="页面说明"><Info /></summary><div className="topbar-info-content">{sub}<button className="btn btn-ghost btn-icon btn-sm topbar-info-close" aria-label="关闭页面说明" onClick={() => { if (info.current) { info.current.open = false; info.current.querySelector('summary')?.focus() } }}><X /></button></div></details>}
      <span className="grow" />
      {children}
      <NoticeBell />
      {assist && !assist.open && (
        <button className="btn btn-secondary assist-toggle" onClick={() => assist.setOpen(true)} title="打开 AI 助手"><Sparkles />助手</button>
      )}
    </header>
  )
}

export function Pill({ kind, children, dot = true }: { kind: string; children: ReactNode; dot?: boolean }) {
  return <span className={`pill ${dot ? 'dot ' : ''}${kind}`}>{children}</span>
}

export function Empty({ title, desc, children }: { title: string; desc?: string; children?: ReactNode }) {
  return (
    <div className="empty">
      <Inbox className="empty-icon" />
      <div className="empty-title">{title}</div>
      {desc && <div className="empty-desc">{desc}</div>}
      {children}
    </div>
  )
}

// 右侧抽屉：Esc 关闭
export function Drawer({ title, width = 420, onClose, children, foot }: { title: ReactNode; width?: number; onClose: () => void; children: ReactNode; foot?: ReactNode }) {
  useEffect(() => {
    const f = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    addEventListener('keydown', f)
    return () => removeEventListener('keydown', f)
  }, [onClose])
  return (
    <div className="mask" onMouseDown={e => e.target === e.currentTarget && onClose()}>
      <aside className="drawer" style={{ width }}>
        <div className="drawer-head">{title}<button className="close-btn" onClick={onClose} aria-label="关闭"><X /></button></div>
        <div className="drawer-body">{children}</div>
        {foot && <div className="drawer-foot">{foot}</div>}
      </aside>
    </div>
  )
}

export function Field({ label, req, hint, children }: { label: string; req?: boolean; hint?: string; children: ReactNode }) {
  return (
    <label className="form-field">
      <span className={'label' + (req ? ' req' : '')}>{label}</span>
      {children}
      {hint && <span className="help">{hint}</span>}
    </label>
  )
}

export function Loading() {
  return <div className="loading">加载中…</div>
}

// 状态标签和筛选共用一条工具区，空间不足时自然换行。
export function PageTools({ children }: { children: ReactNode }) {
  return <div className="page-tools">{children}</div>
}

// 次要筛选放进同一工具栏的浮层，保留功能且不另占一行。
export function FilterMenu({ children, active = 0 }: { children: ReactNode; active?: number }) {
  const ref = useRef<HTMLDetailsElement>(null)
  useEffect(() => {
    const closeOutside = (e: PointerEvent) => {
      if (ref.current?.open && e.target instanceof Node && !ref.current.contains(e.target)) ref.current.open = false
    }
    const closeEscape = (e: KeyboardEvent) => { if (e.key === 'Escape' && ref.current) ref.current.open = false }
    document.addEventListener('pointerdown', closeOutside)
    document.addEventListener('keydown', closeEscape)
    return () => {
      document.removeEventListener('pointerdown', closeOutside)
      document.removeEventListener('keydown', closeEscape)
    }
  }, [])
  return <details className="filter-menu" ref={ref}>
    <summary className={'btn btn-secondary' + (active ? ' is-filtered' : '')} role="button" aria-label="筛选" title="筛选与快捷入口"><SlidersHorizontal /><span className="filter-menu-label">筛选</span>{active > 0 && <span className="filter-count mono">{active}</span>}</summary>
    <div className="filter-menu-content">{children}</div>
  </details>
}

export function Tabs<T extends string>({ value, onChange, items }: { value: T; onChange: (v: T) => void; items: { key: T; label: string; count?: number }[] }) {
  return (
    <div className="tabs">
      {items.map(t => (
        <button key={t.key} className={'tab' + (t.key === value ? ' active' : '')} onClick={() => onChange(t.key)}>
          {t.label}{t.count !== undefined && <span className="count">{t.count}</span>}
        </button>
      ))}
    </div>
  )
}
