import { NavLink, useLocation } from 'react-router-dom'
import { ScanSearch, Inbox, ListChecks, Link2 } from 'lucide-react'
import { useAuth } from '../lib/auth'

// 仅在 /sourcing/* 且非款式详情页的窄屏（≤720px）显示，避免与详情页底部操作条重叠。
export function SourcingTabbar() {
  const loc = useLocation()
  const { can } = useAuth()
  const inSourcing = loc.pathname === '/sourcing' || loc.pathname.startsWith('/sourcing/')
  const isDetail = /^\/sourcing\/items\/\d+/.test(loc.pathname)
  if (!inSourcing || isDetail || !can('sourcing.view')) return null

  return (
    <nav className="sourcing-tabbar" aria-label="选品导航">
      <NavLink to="/sourcing" end className={({ isActive }) => 'st-item' + (isActive ? ' active' : '')}>
        <ScanSearch />
        <span>总览</span>
      </NavLink>
      <NavLink to="/sourcing/inbox" className={({ isActive }) => 'st-item' + (isActive ? ' active' : '')}>
        <Inbox />
        <span>待审</span>
      </NavLink>
      <NavLink to="/sourcing/items" className={({ isActive }) => 'st-item' + (isActive ? ' active' : '')}>
        <ListChecks />
        <span>在选</span>
      </NavLink>
      <NavLink to="/sourcing/feed" className={({ isActive }) => 'st-item' + (isActive ? ' active' : '')}>
        <Link2 />
        <span>投喂</span>
      </NavLink>
    </nav>
  )
}
