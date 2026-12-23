import { useSearchParams } from 'react-router-dom'
import { useAuth } from '../lib/auth'
import { Topbar, Tabs } from '../components/ui'
import { UsersTab } from './admin/Users'
import { RolesTab } from './admin/Roles'
import { ShopsTab } from './admin/Shops'
import { UsageTab } from './admin/Usage'
import { AuditTab } from './admin/Audit'

type Key = 'users' | 'roles' | 'shops' | 'usage' | 'audit'

export function Admin() {
  const { can } = useAuth()
  const items = ([
    { key: 'users', label: '账号', perm: 'admin.users' },
    { key: 'roles', label: '角色和权限', perm: 'admin.users' },
    { key: 'shops', label: '店铺和渠道', perm: 'admin.shops' },
    { key: 'usage', label: 'AI 用量', perm: 'admin.users' },
    { key: 'audit', label: '操作日志', perm: 'admin.audit' }
  ] as { key: Key; label: string; perm: string }[]).filter(i => can(i.perm))
  const [params, setParams] = useSearchParams()
  const tab = items.find(i => i.key === params.get('tab'))?.key || items[0]?.key || 'users'
  const setTab = (key: Key) => setParams(previous => { const next = new URLSearchParams(previous); next.set('tab', key); return next })
  return (
    <>
      <Topbar title="账号与权限" sub="管账号、角色、店铺分配、AI 额度和操作记录" />
      <div className="scroll"><main className="content">
        <Tabs value={tab} onChange={setTab} items={items} />
        {tab === 'users' && <UsersTab />}
        {tab === 'roles' && <RolesTab />}
        {tab === 'shops' && <ShopsTab />}
        {tab === 'usage' && <UsageTab />}
        {tab === 'audit' && <AuditTab />}
      </main></div>
    </>
  )
}
