import { createContext, useContext, useEffect, useState } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router-dom'
import { Gem, Sun, ListTodo, Package, Wand2, PenLine, LayoutTemplate, Users, Settings, LogOut, ChevronDown, BookOpen, Boxes, ShoppingCart, Truck, Contact, UserRound, Armchair, Hammer, Wallet, PackagePlus, ScanLine, ScanEye, LineChart, Lightbulb, Mountain, ScanSearch, Inbox, Link2, ListChecks, SlidersHorizontal, type LucideIcon } from 'lucide-react'
import { api } from '../lib/api'
import { useAuth } from '../lib/auth'
import { AssistantProvider, useAssistant } from '../lib/assistant'
import { NotifyProvider, useNotify } from '../lib/notify'
import { initials } from '../lib/format'
import type { Home } from '../lib/types'
import { AssistantPanel } from './AssistantPanel'
import { LightboxProvider } from './Lightbox'
import { JobDock } from './JobDock'
import { SourcingTabbar } from './SourcingTabbar'

const MobileNavContext = createContext<(() => void) | null>(null)
export const useMobileNav = () => useContext(MobileNavContext)

// 侧栏 232px（1200px 以下 216px），950px 以下收成 56px 图标栏。没有权限的入口不显示。
// 「素材」「制作」按上新时的先后排：商品库 → 模特库 → 道具库 → 场景库 → 模板库 → 文案库 → 出图队列，左边带步骤号。
// 图片处理、试穿试戴从商品页和模特库进，侧栏不单列；进去时高亮对应的库。
type Item = { to: string; label: string; icon: LucideIcon; perm?: string; anyPerm?: string[]; allPerm?: string[]; internal?: boolean; badge?: 'todo' | 'review' | 'tasks' | 'sourcingInbox'; also?: string[]; step?: number; exact?: boolean }
const GROUPS: { label?: string; items: Item[] }[] = [
  { items: [
    { to: '/', label: '今天', icon: Sun, badge: 'todo' },
    { to: '/tasks', label: '任务', icon: ListTodo, perm: 'task.view', badge: 'tasks' },
    { to: '/products', label: '商品', icon: Package, perm: 'product.view', also: ['/assets', '/process'] }
  ] },
  { label: '资源库', items: [
    { to: '/models', label: '模特库', icon: UserRound, perm: 'model.view', internal: true, also: ['/tryon'] },
    { to: '/props', label: '道具库', icon: Armchair, perm: 'product.view', internal: true },
    { to: '/scenes', label: '场景库', icon: Mountain, perm: 'product.view', internal: true },
    { to: '/templates', label: '模板库', icon: LayoutTemplate, perm: 'product.view' },
    { to: '/copy', label: '文案库', icon: PenLine, perm: 'copy.view' },
    { to: '/creative/review', label: '出图队列', icon: ScanEye, perm: 'creative.review', internal: true }
  ] },
  { label: '选品', items: [
    { to: '/sourcing', label: '总览', icon: ScanSearch, perm: 'sourcing.view', internal: true, exact: true },
    { to: '/sourcing/inbox', label: '待审', icon: Inbox, perm: 'sourcing.view', internal: true, badge: 'sourcingInbox' },
    { to: '/sourcing/items', label: '在选', icon: ListChecks, perm: 'sourcing.view', internal: true },
    { to: '/sourcing/feed', label: '投喂', icon: Link2, perm: 'sourcing.view', internal: true },
    { to: '/sourcing/settings', label: '选品设置', icon: SlidersHorizontal, perm: 'sourcing.admin', internal: true }
  ] },
  { label: '经营', items: [
    { to: '/market', label: '数据', icon: LineChart, perm: 'market.view', internal: true },
    { to: '/advice', label: '运营建议', icon: Lightbulb, perm: 'ops.advice', internal: true },
    { to: '/inventory', label: '库存', icon: Boxes, perm: 'inventory.view' },
    { to: '/replenishment', label: '补货建议', icon: PackagePlus, perm: 'inventory.view', internal: true },
    { to: '/assembly', label: '组装加工', icon: Hammer, perm: 'inventory.view', internal: true },
    { to: '/purchase-orders', label: '采购单', icon: ShoppingCart, perm: 'purchase.manage' },
    { to: '/orders', label: '订单', icon: Truck, perm: 'order.view' },
    { to: '/suppliers', label: '供应商', icon: Contact, anyPerm: ['purchase.manage', 'inventory.view', 'finance.view'], internal: true },
    { to: '/finance', label: '财务', icon: Wallet, perm: 'finance.view', internal: true }
  ] },
  { label: '工具', items: [
    { to: '/purchase-recognize', label: '单据识别', icon: ScanLine, perm: 'purchase.manage', internal: true },
    { to: '/kb', label: '知识库', icon: BookOpen, perm: 'kb.view' }
  ] }
]

type Usage = { items: { kind: string; units: number }[] }

export function Shell() {
  return <NotifyProvider><AssistantProvider><LightboxProvider><ShellInner /></LightboxProvider></AssistantProvider></NotifyProvider>
}

function ShellInner() {
  const { me, can, logout } = useAuth()
  const { open } = useAssistant()
  const { latest } = useNotify()
  const loc = useLocation()
  const [mobileNavOpen, setMobileNavOpen] = useState(false)
  useEffect(() => { setMobileNavOpen(false) }, [loc.pathname])
  useEffect(() => {
    if (!mobileNavOpen) return
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') setMobileNavOpen(false) }
    addEventListener('keydown', onKey)
    return () => removeEventListener('keydown', onKey)
  }, [mobileNavOpen])
  // 分组手风琴：一次只展开一组，记在本机浏览器；进入某个页面时自动切到它所在的组
  const [expanded, setExpanded] = useState<Set<string>>(() => {
    // 第一次默认展开「素材」；之后按用户自己的展开收起记住
    try { return new Set((JSON.parse(localStorage.getItem('nav-expanded') || '["资源库"]') as string[]).slice(0, 1)) } catch { return new Set(['资源库']) }
  })
  const toggleGroup = (label: string) => setExpanded(old => {
    const next = new Set(old)
    if (next.has(label)) next.delete(label)
    else { next.clear(); next.add(label) }
    try { localStorage.setItem('nav-expanded', JSON.stringify([...next])) } catch { /* 无痕模式 */ }
    return next
  })
  useEffect(() => {
    const group = GROUPS.find(g => g.label && g.items.some(it => [it.to, ...(it.also || [])].some(to => loc.pathname === to || loc.pathname.startsWith(to + '/'))))
    if (group?.label) setExpanded(old => old.size === 1 && old.has(group.label!) ? old : new Set([group.label!]))
  }, [loc.pathname])
  const [home, setHome] = useState<Home | null>(null)
  const [usage, setUsage] = useState<Usage | null>(null)
  const name = me?.user.display_name || me?.user.username || ''
  const admin = can('admin.users') || can('admin.shops') || can('admin.audit')

  // 角标和用量：切换页面时顺手刷新，最多一分钟一次
  const [stamp, setStamp] = useState(0)
  useEffect(() => {
    const now = Date.now()
    if (now - stamp < 60_000) return
    setStamp(now)
    api<Home>('/api/home').then(setHome).catch(() => setHome(null))
    api<Usage>('/api/usage/me').then(setUsage).catch(() => setUsage(null))
  }, [loc.pathname]) // eslint-disable-line react-hooks/exhaustive-deps

  // 「任务」角标：我负责的未完成数。切页面或收到任务通知时刷新
  const [openTasks, setOpenTasks] = useState(0)
  const canTasks = can('task.view')
  useEffect(() => {
    if (!canTasks) return
    api<{ total: number }>('/api/tasks?view=mine&status=open&page_size=1').then(r => setOpenTasks(r.total || 0)).catch(() => setOpenTasks(0))
  }, [loc.pathname, canTasks, latest?.id])

  // 「选品待审」角标
  const [sourcingInbox, setSourcingInbox] = useState(0)
  const canSourcing = can('sourcing.view') && me?.role.scope !== 'shares'
  useEffect(() => {
    if (!canSourcing) return
    api<{ inbox_count: number }>('/api/sourcing/summary').then(r => setSourcingInbox(r.inbox_count || 0)).catch(() => setSourcingInbox(0))
  }, [loc.pathname, canSourcing])

  const units = (k: string) => (usage?.items || []).filter(i => i.kind === k).reduce((a, b) => a + (b.units || 0), 0)
  const badge = (b?: Item['badge']) => {
    if (b === 'tasks') return openTasks
    if (b === 'sourcingInbox') return sourcingInbox
    if (!home || !b) return 0
    return b === 'review' ? home.counts.review_pending ?? 0 : home.todos.filter(t => t.level === 'danger').length
  }
  const link = (it: Item) => {
    const n = badge(it.badge)
    return (
      <NavLink key={it.to} to={it.to} end={it.to === '/' || !!it.exact} onClick={() => setMobileNavOpen(false)} title={it.step ? `第 ${it.step} 步 · ${it.label}` : it.label} className={({ isActive }) => 'nav-item' + (isActive || it.also?.some(to => loc.pathname === to || loc.pathname.startsWith(to + '/')) ? ' active' : '')}>
        <it.icon /><span className="hide-rail">{it.label}</span>
        {n > 0 && <span className={'end badge hide-rail' + (it.badge === 'tasks' ? ' neutral' : '')}>{n}</span>}
      </NavLink>
    )
  }

  return (
    <div className="app">
      <div className="shell">
        {mobileNavOpen && <div className="mobile-nav-mask" onClick={() => setMobileNavOpen(false)} />}
        <aside className={'sidebar' + (mobileNavOpen ? ' mobile-open' : '')}>
          <NavLink to="/" className="brand" onClick={() => setMobileNavOpen(false)}><span className="brand-mark"><Gem /></span><span className="hide-rail">X Studio</span></NavLink>
          <div className="sidebar-nav">
          {GROUPS.map((g, i) => {
            const items = g.items.filter(it => (!it.internal || me?.role.scope !== 'shares') && (it.allPerm ? it.allPerm.every(can) : it.anyPerm ? it.anyPerm.some(can) : !it.perm || can(it.perm)))
            if (!items.length) return null
            const isOpen = !g.label || expanded.has(g.label)
            const GroupIcon = g.label === '资源库' ? LayoutTemplate : g.label === '选品' ? ScanSearch : g.label === '工具' ? Wand2 : Boxes
            return (
              <nav key={i} className="nav-group" aria-label={g.label || '常用'}>
                {g.label && <button className={'nav-section-toggle' + (isOpen ? ' expanded' : '')} aria-expanded={isOpen} aria-controls={`nav-section-${i}`} title={g.label} onClick={() => toggleGroup(g.label!)}><GroupIcon className="rail-group-icon" /><span className="hide-rail">{g.label}</span><ChevronDown className="nav-section-chevron hide-rail" /></button>}
                <div className="nav-section-items" id={`nav-section-${i}`} hidden={!isOpen}>{items.map(link)}</div>
              </nav>
            )
          })}
          </div>
          <div className="sidebar-foot">
          {(admin || can('admin.settings')) && (
            <nav className="nav-group sidebar-admin" aria-label="管理">
              {admin && link({ to: '/admin', label: '账号与权限', icon: Users })}
              {can('admin.settings') && link({ to: '/settings', label: '设置', icon: Settings })}
            </nav>
          )}
            <JobDock />
            {usage && (
              <div className="side-usage hide-rail">
                <span className="t3">本月 AI</span>
                <span className="mono t1">{units('image')}</span><span className="t3">张图</span>
                <span className="mono t1">{units('text')}</span><span className="t3">次文本</span>
              </div>
            )}
            <div className="user-row">
              <span className="avatar lg c1" title={name}>{initials(name)}</span>
              <div className="grow hide-rail" style={{ minWidth: 0 }}>
                <div className="name ellipsis">{name}</div>
                <div className="role ellipsis">{me?.role.name}</div>
              </div>
              <button className="btn btn-ghost btn-icon btn-sm" onClick={logout} title="退出登录" aria-label="退出登录"><LogOut /></button>
            </div>
          </div>
        </aside>
        <MobileNavContext.Provider value={() => setMobileNavOpen(true)}>
          <div className="main">
            <Outlet />
            <SourcingTabbar />
          </div>
        </MobileNavContext.Provider>
        {open && <AssistantPanel />}
      </div>
    </div>
  )
}
