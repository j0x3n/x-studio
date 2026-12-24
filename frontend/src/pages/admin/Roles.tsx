import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Plus, Trash2 } from 'lucide-react'
import { api, type Page } from '../../lib/api'
import { useToast, errText } from '../../lib/toast'
import type { Permission, Role } from '../../lib/types'
import { Drawer, Empty, Field, Loading, Pill } from '../../components/ui'
import { scopeName } from '../../lib/format'
import { DirtyBar } from '../settings/DirtyBar'

function ModuleCheckbox({
  checked,
  indeterminate,
  disabled,
  label,
  onChange,
}: {
  checked: boolean
  indeterminate: boolean
  disabled: boolean
  label: string
  onChange: () => void
}) {
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = indeterminate
  }, [indeterminate])
  return (
    <label className="rbac-module-toggle">
      <input
        ref={ref}
        type="checkbox"
        className="check"
        checked={checked}
        disabled={disabled}
        onChange={onChange}
      />
      <span>{label}</span>
    </label>
  )
}

export function RolesTab() {
  const toast = useToast()
  const [roles, setRoles] = useState<Role[] | null>(null)
  const [perms, setPerms] = useState<Permission[]>([])
  const [selectedId, setSelectedId] = useState<number>(0)
  const [draft, setDraft] = useState<Record<number, string[]>>({})
  const [saving, setSaving] = useState(false)
  const [creating, setCreating] = useState(false)

  const load = useCallback(() => {
    api<Page<Role>>('/api/roles?page_size=200')
      .then(r => {
        const items = r.items || []
        setRoles(items)
        setDraft({})
        setSelectedId(id => (items.some(x => x.id === id) ? id : items[0]?.id || 0))
      })
      .catch(() => setRoles([]))
    api<Permission[]>('/api/permissions').then(setPerms).catch(() => {})
  }, [])
  useEffect(load, [load])

  const groups = useMemo(() => {
    const map = new Map<string, Permission[]>()
    for (const p of perms) {
      const list = map.get(p.group) || []
      list.push(p)
      map.set(p.group, list)
    }
    return [...map.entries()]
  }, [perms])

  if (!roles) return <Loading />

  const currentRole = roles.find(r => r.id === selectedId) || roles[0] || null
  const isAdminRole = currentRole?.key === 'admin'
  const allKeys = perms.map(p => p.key)

  const permsOf = (r: Role) => draft[r.id] ?? r.perms
  const dirtyCount = Object.keys(draft).length

  const updateRolePerms = (r: Role, nextPerms: string[]) => {
    const normA = [...new Set(nextPerms)].sort()
    const normB = [...new Set(r.perms)].sort()
    setDraft(prev => {
      if (JSON.stringify(normA) === JSON.stringify(normB)) {
        const copy = { ...prev }
        delete copy[r.id]
        return copy
      }
      return { ...prev, [r.id]: normA }
    })
  }

  const togglePerm = (r: Role, key: string) => {
    const cur = permsOf(r)
    updateRolePerms(r, cur.includes(key) ? cur.filter(k => k !== key) : [...cur, key])
  }

  const toggleGroup = (r: Role, list: Permission[]) => {
    const cur = permsOf(r)
    const keys = list.map(p => p.key)
    const allChecked = keys.every(k => cur.includes(k))
    const next = allChecked ? cur.filter(k => !keys.includes(k)) : [...cur, ...keys]
    updateRolePerms(r, next)
  }

  const save = async () => {
    const entries = Object.entries(draft)
    if (!entries.length || saving) return
    setSaving(true)
    try {
      for (const [id, p] of entries) {
        await api(`/api/roles/${id}`, { method: 'PATCH', body: { perms: p } })
      }
      toast(`已保存 ${entries.length} 个角色权限，相关成员需重新登录生效`, 'ok')
      load()
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setSaving(false)
    }
  }

  const remove = async (r: Role) => {
    if (!confirm(`确认删除自定义角色「${r.name}」？`)) return
    try {
      await api(`/api/roles/${r.id}`, { method: 'DELETE' })
      toast('角色已删除', 'ok')
      load()
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const activePerms = currentRole ? (isAdminRole ? allKeys : permsOf(currentRole)) : []

  return (
    <div className="stack">
      <div className="rbac-layout">
        <section className="panel rbac-roles">
          <div className="panel-head">
            <div className="titles">
              <div className="panel-title">角色列表</div>
              <div className="panel-sub">{roles.length} 个角色</div>
            </div>
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => setCreating(true)}>
              <Plus />新建
            </button>
          </div>
          <div className="rbac-role-list" role="tablist" aria-label="角色列表">
            {roles.map(r => {
              const active = r.id === currentRole?.id
              const roleDirty = r.id in draft
              const count = r.key === 'admin' ? '全部权限' : `${permsOf(r).filter(k => allKeys.includes(k)).length} / ${allKeys.length}`
              return (
                <button
                  key={r.id}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  className={'rbac-role-item' + (active ? ' active' : '')}
                  onClick={() => setSelectedId(r.id)}
                >
                  <div className="rbac-role-head">
                    <span className="rbac-role-name">{r.name}</span>
                    {r.builtin && <Pill kind="pill-neutral" dot={false}>内置</Pill>}
                    <span className="grow" />
                    {roleDirty && <span className="rbac-dirty-dot" title="有未保存修改" />}
                  </div>
                  <div className="rbac-role-meta">
                    <span>{scopeName[r.scope] || r.scope}</span>
                    <span className="mono">{count}</span>
                  </div>
                </button>
              )
            })}
          </div>
        </section>

        <section className="panel">
          {!currentRole ? (
            <Empty title="暂无角色" desc="点击左侧「新建」创建角色。" />
          ) : (
            <>
              <div className="panel-head">
                <div className="titles">
                  <div className="panel-title inline">
                    <span>{currentRole.name}</span>
                    <span className="mono fs-12 t4">{currentRole.key}</span>
                    <Pill kind="pill-info" dot={false}>{scopeName[currentRole.scope] || currentRole.scope}</Pill>
                  </div>
                  <div className="panel-sub">
                    {isAdminRole
                      ? '管理员角色固定拥有系统全部权限，不可修改。'
                      : '按模块勾选授权项；保存后，关联成员需重新登录生效。'}
                  </div>
                </div>
                {!isAdminRole && (
                  <div className="inline">
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => updateRolePerms(currentRole, allKeys)}>全选</button>
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => updateRolePerms(currentRole, [])}>清空</button>
                    {!currentRole.builtin && (
                      <button type="button" className="btn btn-danger btn-sm" onClick={() => void remove(currentRole)}>
                        <Trash2 />删除
                      </button>
                    )}
                  </div>
                )}
              </div>

              <div className="table-wrap">
                <table className="rbac-table">
                  <thead>
                    <tr>
                      <th className="rbac-module-cell">功能模块</th>
                      <th>权限项</th>
                    </tr>
                  </thead>
                  <tbody>
                    {groups.map(([group, list]) => {
                      const keys = list.map(p => p.key)
                      const checkedCount = keys.filter(k => activePerms.includes(k)).length
                      const allChecked = list.length > 0 && checkedCount === list.length
                      const partial = checkedCount > 0 && checkedCount < list.length
                      return (
                        <tr key={group}>
                          <td className="rbac-module-cell">
                            <ModuleCheckbox
                              label={group}
                              checked={allChecked}
                              indeterminate={partial}
                              disabled={isAdminRole}
                              onChange={() => toggleGroup(currentRole, list)}
                            />
                          </td>
                          <td>
                            <div className="rbac-perm-chips">
                              {list.map(p => (
                                <label key={p.key} className="rbac-perm-chip" title={p.key}>
                                  <input
                                    type="checkbox"
                                    className="check"
                                    checked={activePerms.includes(p.key)}
                                    disabled={isAdminRole}
                                    onChange={() => togglePerm(currentRole, p.key)}
                                  />
                                  <span>{p.name}</span>
                                </label>
                              ))}
                            </div>
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
            </>
          )}
        </section>
      </div>

      <DirtyBar
        dirty={dirtyCount > 0}
        saving={saving}
        label={`有 ${dirtyCount} 个角色的权限变更未保存`}
        saveLabel="保存权限"
        onSave={save}
        onReset={() => setDraft({})}
      />

      {creating && (
        <NewRole
          perms={perms}
          onClose={() => setCreating(false)}
          onDone={createdId => {
            setCreating(false)
            if (createdId) setSelectedId(createdId)
            load()
          }}
        />
      )}
    </div>
  )
}

function NewRole({ perms, onClose, onDone }: { perms: Permission[]; onClose: () => void; onDone: (id?: number) => void }) {
  const toast = useToast()
  const [name, setName] = useState('')
  const [key, setKey] = useState('')
  const [scope, setScope] = useState<'shops' | 'shares'>('shops')
  const [busy, setBusy] = useState(false)

  const save = async () => {
    setBusy(true)
    try {
      const r = await api<{ role?: { id: number } }>('/api/roles', {
        body: { key: key.trim(), name: name.trim(), scope, perms: perms.filter(p => p.key === 'product.view').map(p => p.key) },
      })
      toast('角色已创建，请勾选授权项后保存', 'ok')
      onDone(r?.role?.id)
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Drawer
      title="新建角色"
      width={400}
      onClose={onClose}
      foot={
        <>
          <button type="button" className="btn btn-secondary" onClick={onClose}>取消</button>
          <button type="button" className="btn btn-primary" disabled={busy || !name.trim() || !/^[a-z][a-z0-9_]{1,30}$/.test(key)} onClick={() => void save()}>
            创建
          </button>
        </>
      }
    >
      <Field label="角色名称" req>
        <input className="input" autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="如：客服" />
      </Field>
      <Field label="角色标识" req hint="小写字母开头，支持小写字母、数字与下划线，如 service">
        <input className="input mono" value={key} onChange={e => setKey(e.target.value)} />
      </Field>
      <Field label="数据范围">
        <select className="input" value={scope} onChange={e => setScope(e.target.value as 'shops' | 'shares')}>
          <option value="shops">指定店铺</option>
          <option value="shares">外部协作（仅限分享商品）</option>
        </select>
      </Field>
    </Drawer>
  )
}
