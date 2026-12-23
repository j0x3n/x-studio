import { useCallback, useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Archive, ArchiveRestore, Plus, Search } from 'lucide-react'
import { useAuth } from '../lib/auth'
import { useCategories } from '../lib/categories'
import { useToast, errText } from '../lib/toast'
import { BLOCK_KINDS, blockApi, type CopyBlock, type CopyBlockInput, type BlockKind } from '../lib/copyBlocks'
import { fmtAgo } from '../lib/format'
import { Drawer, Empty, Field, Loading, Pill } from './ui'

export function CopyBlocks() {
  const { me, can, isAdmin } = useAuth()
  const [sp] = useSearchParams()
  const [items, setItems] = useState<CopyBlock[] | null>(null)
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [kind, setKind] = useState(() => {
    const key = sp.get('kind') || ''
    return Object.hasOwn(BLOCK_KINDS, key) ? key : ''
  })
  const [shop, setShop] = useState(() => {
    const id = sp.get('shop_id')
    return id && me?.shops.some(s => s.id === Number(id)) ? id : ''
  })
  const [q, setQ] = useState('')
  const [archived, setArchived] = useState(false)
  const [editing, setEditing] = useState<CopyBlock | 'new' | null>(null)
  const [error, setError] = useState('')
  const edit = can('copy.edit')
  const global = isAdmin || me?.role.scope === 'all'
  const shopName = (id: number | null) => id === null ? '全局共用' : me?.shops.find(s => s.id === id)?.name || `店铺 ${id}`
  const load = useCallback(() => {
    setError('')
    blockApi.list({ kind, shop_id: shop === '' ? undefined : Number(shop), q: q.trim(), archived, page }).then(r => { setItems(r.items); setTotal(r.total) }).catch(e => { setError(errText(e)); setItems([]) })
  }, [kind, shop, q, archived, page])
  useEffect(() => { const timer = setTimeout(load, 160); return () => clearTimeout(timer) }, [load])
  return <div className="lib-main">
    <div className="lib-toolbar">
      <div className="titles"><div className="panel-title">公共文案段</div><div className="t3 fs-12">在出图方案或商品覆盖中引用；修改影响新套装，已有套装保留原文</div></div>
      <span className="grow" />{edit && <button className="btn btn-primary" onClick={() => setEditing('new')}><Plus />新建文案段</button>}
    </div>
    <div className="scroll"><main className="content"><div className="toolbar copy-block-filters">
      <select className="input" value={kind} aria-label="用途" onChange={e => { setKind(e.target.value); setPage(1) }}><option value="">全部用途</option>{Object.entries(BLOCK_KINDS).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
      <select className="input" value={shop} aria-label="店铺范围" onChange={e => { setShop(e.target.value); setPage(1) }}><option value="">全部可见范围</option><option value="0">仅全局共用</option>{me?.shops.map(s => <option key={s.id} value={s.id}>{s.name}（含全局）</option>)}</select>
      <label className="field"><Search /><input placeholder="搜名称或正文" value={q} onChange={e => { setQ(e.target.value); setPage(1) }} /></label>
      <div className="segmented"><button className={!archived ? 'active' : ''} onClick={() => { setArchived(false); setPage(1) }}>使用中</button><button className={archived ? 'active' : ''} onClick={() => { setArchived(true); setPage(1) }}>已归档</button></div>
    </div>
      {error && <div className="cr-warn">{error}<button className="btn btn-ghost btn-sm" onClick={load}>重试</button></div>}
      {!items ? <Loading /> : !items.length ? <Empty title={archived ? '没有归档的文案段' : '还没有符合条件的文案段'} desc="保养、售后、品牌介绍和鉴别说明可供多个商品引用。" /> : <div className="panel copy-block-table"><table className="table"><thead><tr><th>文案段</th><th>用途</th><th>范围</th><th>版本</th><th>更新</th></tr></thead><tbody>{items.map(b => <tr key={b.id} className="clickable" onClick={() => setEditing(b)}><td><div className="cell-title">{b.name}</div><div className="t3 fs-12 copy-block-excerpt">{b.body}</div></td><td>{BLOCK_KINDS[b.kind]}</td><td>{shopName(b.shop_id)}</td><td className="mono">v{b.version}</td><td className="t3 fs-12">{fmtAgo(b.updated_at)}</td></tr>)}</tbody></table></div>}
      {total > 200 && <div className="toolbar"><button className="btn btn-secondary btn-sm" disabled={page <= 1} onClick={() => setPage(page - 1)}>上一页</button><span className="mono fs-12">{page} / {Math.ceil(total / 200)}</span><button className="btn btn-secondary btn-sm" disabled={page * 200 >= total} onClick={() => setPage(page + 1)}>下一页</button></div>}
    </main></div>
    {editing && <BlockDrawer key={editing === 'new' ? 'new' : `${editing.id}-${editing.version}`} block={editing === 'new' ? undefined : editing} initialKind={kind ? kind as BlockKind : 'care'} initialShop={Number(shop) || null} canEdit={edit && (editing === 'new' || editing.shop_id !== null || global)} onClose={() => setEditing(null)} onSaved={block => { setEditing(block); load() }} />}
  </div>
}

function BlockDrawer({ block, initialKind, initialShop, canEdit, onClose, onSaved }: { block?: CopyBlock; initialKind: BlockKind; initialShop: number | null; canEdit: boolean; onClose: () => void; onSaved: (block: CopyBlock) => void }) {
  const { me, isAdmin } = useAuth()
  const { items: cats } = useCategories()
  const toast = useToast()
  const global = isAdmin || me?.role.scope === 'all'
  const init: CopyBlockInput = { name: block?.name || '', kind: block?.kind || initialKind, title: block?.title || '', body: block?.body || '', categories: block?.categories || [], shop_id: block ? block.shop_id : initialShop ?? (global ? null : me?.shops[0]?.id || null) }
  const [v, setV] = useState(init)
  const [busy, setBusy] = useState(false)
  const dirty = JSON.stringify(v) !== JSON.stringify(init)
  const save = async () => {
    setBusy(true)
    try { const saved = block ? await blockApi.patch(block.id, block.version, v) : await blockApi.create(v); toast('文案段已保存，新套装会使用新内容', 'ok'); onSaved(saved) }
    catch (e) { toast(errText(e), 'error') } finally { setBusy(false) }
  }
  const archive = async () => {
    if (!block) return
    setBusy(true)
    try { const saved = await blockApi.patch(block.id, block.version, { archived: !block.archived }); toast(saved.archived ? '已归档；引用它的方案需重新选择文案' : '已恢复使用', 'ok'); onSaved(saved) }
    catch (e) { toast(errText(e), 'error') } finally { setBusy(false) }
  }
  return <Drawer title={block ? '公共文案段' : '新建公共文案段'} width={600} onClose={onClose} foot={<>{block && canEdit && <button className="btn btn-ghost" disabled={busy || dirty} onClick={archive}>{block.archived ? <ArchiveRestore /> : <Archive />}{block.archived ? '恢复使用' : '归档'}</button>}<span className="grow" /><button className="btn btn-secondary" onClick={onClose}>关闭</button>{canEdit && <button className="btn btn-primary" disabled={busy || !v.name.trim() || !v.body.trim() || (!!block && !dirty)} onClick={save}>{busy ? '保存中…' : '保存'}</button>}</>}>
    <div className="stack">
      {block && <div className="inline"><Pill kind={block.archived ? 'pill-neutral' : 'pill-success'}>{block.archived ? '已归档' : '使用中'}</Pill><span className="mono t3 fs-12">v{block.version}</span></div>}
      <Field label="名称" req hint="用于在文案库和方案中查找"><input className="input" maxLength={100} disabled={!canEdit} value={v.name} onChange={e => setV({ ...v, name: e.target.value })} placeholder="如：耳饰日常保养" /></Field>
      <div className="form-row"><Field label="用途"><select className="input" disabled={!canEdit} value={v.kind} onChange={e => setV({ ...v, kind: e.target.value as BlockKind })}>{Object.entries(BLOCK_KINDS).map(([k, label]) => <option key={k} value={k}>{label}</option>)}</select></Field><Field label="谁能用"><select className="input" disabled={!canEdit} value={v.shop_id ?? 0} onChange={e => setV({ ...v, shop_id: Number(e.target.value) || null })}>{global && <option value={0}>全局共用</option>}{!global && v.shop_id === null && <option value={0}>全局共用（只读）</option>}{me?.shops.map(s => <option key={s.id} value={s.id}>{s.name}</option>)}</select></Field></div>
      <Field label="页面标题" hint="不填则使用该用途的标题"><input className="input" maxLength={120} disabled={!canEdit} value={v.title} onChange={e => setV({ ...v, title: e.target.value })} /></Field>
      <Field label="正文" req hint={`${v.body.length} / 4000 字；换行会保留在详情排版中`}><textarea className="input" rows={10} maxLength={4000} disabled={!canEdit} value={v.body} onChange={e => setV({ ...v, body: e.target.value })} /></Field>
      <div className="form-field"><span className="label">适用品类</span><div className="inline">{cats?.map(c => <label key={c.id} className="filter-opt"><input type="checkbox" className="check" disabled={!canEdit} checked={v.categories.includes(c.key)} onChange={e => setV({ ...v, categories: e.target.checked ? [...v.categories, c.key] : v.categories.filter(k => k !== c.key) })} />{c.name}</label>)}</div><span className="help">都不勾 = 全部品类；选择后仅用于这些品类的新套装</span></div>
      <div className="fs-12 t3">保存后在「模板库 → 出图方案」或商品的「出图方案」里引用。修改影响之后新建的套装；已有套装保存原版本。</div>
      {v.kind === 'authenticity' && <div className="status-note">鉴别说明只作为文字说明；缺少真实证据图时仍会略过对应位置。</div>}
    </div>
  </Drawer>
}
