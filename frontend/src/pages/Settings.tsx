import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Navigate, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { Search, X } from 'lucide-react'
import { useAuth } from '../lib/auth'
import { Empty, Topbar } from '../components/ui'
import { ALL_SETTINGS_ITEMS, firstSettingsPath, visibleSettingsGroups } from './settings/nav'
import { DirtyGuardContext } from './settings/DirtyBar'
import { ShopsTab } from './admin/Shops'
import { UsersTab } from './admin/Users'
import { RolesTab } from './admin/Roles'
import { AuditTab } from './admin/Audit'
import { CategoriesTab } from './Categories'
import { ShopDetailSection } from './settings/ShopDetailSection'
import { AIRoutingSection } from './settings/AIRoutingSection'
import { CreativeRulesSection } from './settings/CreativeRulesSection'
import { AIUsageSection } from './settings/AIUsageSection'
import { AutomationSection } from './settings/AutomationSection'
import { MarketRulesSection } from './settings/MarketRulesSection'
import { SourcingRulesSection } from './settings/SourcingRulesSection'
import { IntegrationsSection } from './settings/IntegrationsSection'
import { NotificationsSection } from './settings/NotificationsSection'
import '../styles/settings.css'

export function SettingsPage() {
  const { me, can } = useAuth()
  const loc = useLocation()
  const nav = useNavigate()
  const isInternal = me?.role.scope !== 'shares'
  const [query, setQuery] = useState('')
  const [isDirty, setIsDirty] = useState(false)
  const dirtyRef = useRef(false)

  const setDirty = useCallback((v: boolean) => {
    dirtyRef.current = v
    setIsDirty(v)
  }, [])

  const confirmLeave = useCallback(() => {
    if (!dirtyRef.current) return true
    const ok = confirm('当前页面有未保存的更改，确定放弃并离开吗？')
    if (ok) {
      dirtyRef.current = false
      setIsDirty(false)
    }
    return ok
  }, [])

  const guardNavigate = useCallback((to: string) => {
    if (loc.pathname === to) return
    if (!confirmLeave()) return
    nav(to)
  }, [loc.pathname, confirmLeave, nav])

  useEffect(() => {
    if (!isDirty) return
    const onBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = ''
    }
    window.addEventListener('beforeunload', onBeforeUnload)
    return () => window.removeEventListener('beforeunload', onBeforeUnload)
  }, [isDirty])

  const groups = useMemo(() => visibleSettingsGroups(can, isInternal), [can, isInternal])
  const defaultPath = useMemo(() => firstSettingsPath(can, isInternal), [can, isInternal])

  const filteredGroups = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return groups
    return groups
      .map(g => ({
        label: g.label,
        items: g.items.filter(it =>
          it.label.toLowerCase().includes(q) ||
          it.desc.toLowerCase().includes(q) ||
          it.keywords.some(k => k.toLowerCase().includes(q))
        ),
      }))
      .filter(g => g.items.length > 0)
  }, [groups, query])

  const activeItem = useMemo(() => {
    if (loc.pathname.startsWith('/settings/shops/')) {
      return ALL_SETTINGS_ITEMS.find(it => it.key === 'shops')
    }
    return ALL_SETTINGS_ITEMS.find(it => loc.pathname === it.path || loc.pathname.startsWith(it.path + '/'))
  }, [loc.pathname])

  const wide = activeItem && ['categories', 'roles', 'audit', 'users'].includes(activeItem.key)
  const isShopDetail = /^\/settings\/shops\/\d+/.test(loc.pathname)
  const guardValue = useMemo(() => ({ isDirty, setDirty, confirmLeave, guardNavigate }), [isDirty, setDirty, confirmLeave, guardNavigate])

  if (!defaultPath) {
    return (
      <>
        <Topbar title="设置" />
        <div className="scroll">
          <main className="content">
            <Empty title="没有设置访问权限" desc="请联系管理员在「设置 → 角色与权限」中开通对应权限。" />
          </main>
        </div>
      </>
    )
  }

  return (
    <DirtyGuardContext.Provider value={guardValue}>
      <Topbar
        crumbs={isShopDetail ? ['设置', '店铺与渠道', '店铺配置'] : undefined}
        title={isShopDetail ? '店铺配置' : activeItem ? activeItem.label : '设置'}
        sub={activeItem?.desc}
      />
      <div className="settings-shell">
        <aside className="settings-nav" aria-label="设置目录">
          <label className="field settings-search">
            <Search />
            <input
              placeholder="搜索设置项…"
              value={query}
              onChange={e => setQuery(e.target.value)}
              onKeyDown={e => {
                if (e.key === 'Enter') {
                  const first = filteredGroups[0]?.items[0]
                  if (first) guardNavigate(first.path)
                }
              }}
            />
            {query && (
              <button type="button" className="btn btn-ghost btn-icon btn-sm" style={{ width: 20, height: 20 }} aria-label="清空搜索" onClick={() => setQuery('')}>
                <X size={12} />
              </button>
            )}
          </label>

          <div className="settings-nav-groups">
            {filteredGroups.length === 0 ? (
              <div className="settings-nav-empty">没有匹配的设置项</div>
            ) : filteredGroups.map(g => (
              <nav key={g.label} className="nav-group" aria-label={g.label}>
                <div className="nav-label">{g.label}</div>
                {g.items.map(it => {
                  const active = it.key === activeItem?.key
                  return (
                    <button
                      key={it.key}
                      type="button"
                      className={'nav-item' + (active ? ' active' : '')}
                      style={{ border: 0, background: active ? undefined : 'transparent', textAlign: 'left', font: 'inherit' }}
                      onClick={() => guardNavigate(it.path)}
                    >
                      <it.icon />
                      <span>{it.label}</span>
                    </button>
                  )
                })}
              </nav>
            ))}
          </div>
        </aside>

        <div className="settings-main">
          <div className="scroll">
            <main className={'content settings-content' + (wide ? ' wide' : '')}>
              <Routes>
                <Route index element={<Navigate to={defaultPath} replace />} />
                {(can('admin.shops') || can('creative.template')) && (
                  <>
                    <Route path="shops" element={<ShopsTab />} />
                    <Route path="shops/:shopId" element={<ShopDetailSection />} />
                  </>
                )}
                {can('admin.settings') && <Route path="categories" element={<CategoriesTab />} />}
                {can('admin.settings') && <Route path="ai" element={<AIRoutingSection />} />}
                {can('admin.settings') && <Route path="creative" element={<CreativeRulesSection />} />}
                {(can('admin.users') || can('admin.settings')) && <Route path="ai-usage" element={<AIUsageSection />} />}
                {can('admin.settings') && <Route path="automation" element={<AutomationSection />} />}
                {can('admin.settings') && <Route path="operations" element={<MarketRulesSection />} />}
                {isInternal && can('sourcing.admin') && <Route path="sourcing" element={<SourcingRulesSection />} />}
                {can('admin.users') && <Route path="users" element={<UsersTab />} />}
                {can('admin.users') && <Route path="roles" element={<RolesTab />} />}
                {can('admin.audit') && <Route path="audit" element={<AuditTab />} />}
                {isInternal && (can('market.import') || can('sourcing.edit') || can('sourcing.admin')) && (
                  <Route path="integrations" element={<IntegrationsSection />} />
                )}
                {can('admin.settings') && <Route path="notifications" element={<NotificationsSection />} />}
                <Route path="*" element={<Navigate to={defaultPath} replace />} />
              </Routes>
            </main>
          </div>
        </div>
      </div>
    </DirtyGuardContext.Provider>
  )
}
