import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { Plus, RefreshCw, Search, SlidersHorizontal, X } from 'lucide-react'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import {
  CATEGORIES,
  STATUS_LABEL,
  STATUS_PILL,
  coverMedia,
  createItem,
  fmtMoney,
  fmtOptRange,
  fmtRange,
  getSummary,
  hasSupplierQuote,
  listItems,
  priorityKind,
  type BudgetSummary,
  type SourcingItem,
  type SourcingPool,
} from '../../lib/sourcing'
import { Drawer, Empty, Field, FilterMenu, Loading, Pill, Tabs, Topbar } from '../../components/ui'

const POOL_TABS = ['main', 'backup', 'active', 'eliminated'] as const
type PoolTab = (typeof POOL_TABS)[number]

const SORTS = [
  { value: '', label: '默认排序' },
  { value: 'updated_desc', label: '最新更新' },
  { value: 'price_asc', label: '预算从低到高' },
  { value: 'price_desc', label: '预算从高到低' },
  { value: 'slot', label: '按槽位编号' },
]

export function SourcingItems() {
  const { can } = useAuth()
  const toast = useToast()
  const nav = useNavigate()
  const [params, setParams] = useSearchParams()

  const rawPool = params.get('pool') || 'main'
  const pool: PoolTab = (POOL_TABS as readonly string[]).includes(rawPool) ? (rawPool as PoolTab) : 'main'
  const category = params.get('category') || ''
  const status = params.get('status') || ''
  const priority = params.get('priority') || ''
  const q = params.get('q') || ''
  const sort = params.get('sort') || ''

  const [searchInput, setSearchInput] = useState(q)
  const [items, setItems] = useState<SourcingItem[]>([])
  const [summary, setSummary] = useState<BudgetSummary | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [sheetOpen, setSheetOpen] = useState(false)
  const [createOpen, setCreateOpen] = useState(false)

  useEffect(() => { setSearchInput(q) }, [q])

  const updateParams = useCallback((patch: Record<string, string>) => {
    setParams(prev => {
      const next = new URLSearchParams(prev)
      for (const [k, v] of Object.entries(patch)) {
        if (v) next.set(k, v)
        else next.delete(k)
      }
      return next
    }, { replace: true })
  }, [setParams])

  const load = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const [res, sum] = await Promise.all([
        listItems({ pool, category, status, priority, q, sort }),
        getSummary(),
      ])
      setItems(res.items || [])
      setSummary(sum)
    } catch (e) {
      setError(errText(e))
    } finally {
      setLoading(false)
    }
  }, [pool, category, status, priority, q, sort])

  useEffect(() => {
    if (can('sourcing.view')) load()
    else setLoading(false)
  }, [can, load])

  useEffect(() => {
    const t = setTimeout(() => {
      if (searchInput !== q) updateParams({ q: searchInput.trim() })
    }, 280)
    return () => clearTimeout(t)
  }, [searchInput, q, updateParams])

  const activeFilterCount = useMemo(
    () => [category, status, priority, sort].filter(Boolean).length,
    [category, status, priority, sort]
  )

  const resetFilters = () => {
    setSearchInput('')
    updateParams({ category: '', status: '', priority: '', q: '', sort: '' })
  }

  if (!can('sourcing.view')) {
    return (
      <>
        <Topbar crumbs={['选品', '在选列表']} />
        <div className="scroll">
          <main className="content">
            <Empty title="没有查看选品的权限" desc="请联系管理员勾选 sourcing.view 权限。" />
          </main>
        </div>
      </>
    )
  }

  const tabs: { key: PoolTab; label: string; count?: number }[] = [
    { key: 'main', label: '主推', count: summary?.main_count },
    { key: 'backup', label: '替补', count: summary?.backup_count },
    { key: 'active', label: '全部在选', count: summary?.active_count },
    { key: 'eliminated', label: '淘汰复盘', count: summary?.eliminated_count },
  ]

  return (
    <>
      <Topbar crumbs={['选品', '在选列表']}>
        {can('sourcing.edit') && (
          <button type="button" className="btn btn-primary" onClick={() => setCreateOpen(true)}>
            <Plus />新增款式
          </button>
        )}
      </Topbar>

      <div className="scroll">
        <main className="content sourcing-page sc-stack">
          <Tabs<PoolTab>
            value={pool}
            onChange={v => updateParams({ pool: v === 'main' ? '' : v })}
            items={tabs}
          />

          <div className="page-tools">
            <div className="sc-row" style={{ flex: 1, minWidth: 0 }}>
              <div className="input-wrap" style={{ position: 'relative', flex: '1 1 160px', maxWidth: 320 }}>
                <Search style={{ position: 'absolute', left: 8, top: '50%', transform: 'translateY(-50%)', width: 14, height: 14, color: 'var(--text-3)' }} />
                <input
                  className="input"
                  style={{ width: '100%', paddingLeft: 28 }}
                  placeholder="搜编号、款名、档口、备注…"
                  value={searchInput}
                  onChange={e => setSearchInput(e.target.value)}
                />
              </div>

              <div className="sc-desktop-filters">
                <select className="select" value={category} onChange={e => updateParams({ category: e.target.value })}>
                  <option value="">全部品类</option>
                  {CATEGORIES.map(c => <option key={c} value={c}>{c}</option>)}
                </select>
                <select className="select" value={status} onChange={e => updateParams({ status: e.target.value })}>
                  <option value="">全部状态</option>
                  {Object.entries(STATUS_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                </select>
                <FilterMenu active={(priority ? 1 : 0) + (sort ? 1 : 0)}>
                  <div className="filter-menu-group">
                    <span className="label">优先级</span>
                    <div className="segmented">
                      <button type="button" className={!priority ? 'active' : ''} onClick={() => updateParams({ priority: '' })}>全部</button>
                      <button type="button" className={priority === 'P0' ? 'active' : ''} onClick={() => updateParams({ priority: 'P0' })}>仅 P0</button>
                    </div>
                  </div>
                  <div className="filter-menu-group">
                    <span className="label">排序</span>
                    <select className="select" value={sort} onChange={e => updateParams({ sort: e.target.value })}>
                      {SORTS.map(s => <option key={s.value} value={s.value}>{s.label}</option>)}
                    </select>
                  </div>
                  <button type="button" className="btn btn-secondary" onClick={resetFilters}>重置筛选</button>
                </FilterMenu>
              </div>

              <button
                type="button"
                className={'btn btn-secondary sc-mobile-filter-btn' + (activeFilterCount ? ' is-filtered' : '')}
                onClick={() => setSheetOpen(true)}
              >
                <SlidersHorizontal />筛选{activeFilterCount > 0 ? ` (${activeFilterCount})` : ''}
              </button>
            </div>
            <span className="sc-sub mono">{items.length} 款</span>
          </div>

          {error && (
            <div className="sc-error">
              <span>加载失败：{error}</span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={load}>
                <RefreshCw />重试
              </button>
            </div>
          )}

          {loading ? (
            <Loading />
          ) : !items.length ? (
            <Empty title="暂无符合条件的款式" desc="可以清空筛选条件，或点击右上角新增款式。">
              {activeFilterCount > 0 || q ? (
                <button type="button" className="btn btn-secondary" onClick={resetFilters}>清空筛选</button>
              ) : null}
            </Empty>
          ) : (
            <div className="sc-items-grid">
              {items.map(it => {
                const cover = coverMedia(it)
                const supQuoted = hasSupplierQuote(it)
                const effLabel = it.actual_quote_low != null || it.actual_quote_high != null
                  ? '实录区间'
                  : supQuoted ? '商家报价' : '计划区间'
                return (
                  <Link key={it.id} className="sc-item-card" to={`/sourcing/items/${it.id}`}>
                    <div className="sc-item-media">
                      {cover ? (
                        <img src={cover.file_path} alt={it.cn_name} loading="lazy" />
                      ) : (
                        <div className="sc-item-placeholder">暂无图片</div>
                      )}
                      <div className="sc-item-badges-tl">
                        <span className="sc-slot-chip">{it.slot}</span>
                        <Pill kind={priorityKind(it)} dot={false}>
                          {it.pool === 'eliminated' ? '淘汰' : it.priority}
                        </Pill>
                      </div>
                      {it.pool !== 'eliminated' && (
                        <span className="sc-item-status">
                          <Pill kind={STATUS_PILL[it.status] || 'neutral'}>
                            {STATUS_LABEL[it.status] || it.status}
                          </Pill>
                        </span>
                      )}
                      {(it.media || []).length > 1 && (
                        <span className="sc-item-imgcnt">{it.media.length} 图</span>
                      )}
                    </div>
                    <div className="sc-item-body">
                      <div className="sc-row" style={{ gap: 4 }}>
                        <Pill kind="neutral" dot={false}>{it.category}</Pill>
                        {supQuoted && <Pill kind="teal" dot={false}>商家已报 {fmtOptRange(it.supplier_quote_low, it.supplier_quote_high)}</Pill>}
                        {it.is_over_budget && <Pill kind="danger" dot={false}>超预算</Pill>}
                      </div>
                      <div className="sc-item-title">{it.cn_name}</div>
                      {it.pool === 'eliminated' ? (
                        <div className="sc-sub" style={{ lineHeight: 1.45 }}>
                          {it.elim_reason || it.evidence_summary || '无淘汰说明'}
                        </div>
                      ) : (
                        <div className="sc-item-metrics">
                          <div>
                            <div className="lbl">{effLabel}</div>
                            <div className={'val' + (it.is_over_budget ? ' danger' : '')}>
                              {fmtRange(it.effective_low, it.effective_high)}
                            </div>
                          </div>
                          <div>
                            <div className="lbl">售价 / CPA</div>
                            <div className="val">¥{fmtMoney(it.retail_price)} / ¥{fmtMoney(it.ad_cost_est)}</div>
                          </div>
                          <div>
                            <div className="lbl">付费净赚区间</div>
                            <div className={'val' + (it.paid_sample_low >= 20 ? ' success' : it.paid_sample_high < 0 ? ' danger' : '')}>
                              {fmtRange(it.paid_sample_low, it.paid_sample_high)}
                            </div>
                          </div>
                          <div>
                            <div className="lbl">档口 / 图片</div>
                            <div className="val" style={{ fontFamily: 'inherit', fontWeight: 500 }}>
                              {it.stall_name || `${(it.media || []).length} 张图`}
                            </div>
                          </div>
                        </div>
                      )}
                      {it.notes && <div className="sc-item-note">备注：{it.notes}</div>}
                    </div>
                  </Link>
                )
              })}
            </div>
          )}
        </main>
      </div>

      {sheetOpen && (
        <div className="sc-sheet-mask" onClick={e => e.target === e.currentTarget && setSheetOpen(false)}>
          <div className="sc-sheet" role="dialog" aria-modal="true" aria-label="筛选条件">
            <div className="sc-sheet-head">
              <span>筛选与排序</span>
              <button type="button" className="btn btn-ghost btn-icon" onClick={() => setSheetOpen(false)} aria-label="关闭"><X /></button>
            </div>
            <div className="sc-sheet-body">
              <Field label="品类">
                <select className="select" style={{ minHeight: 44 }} value={category} onChange={e => updateParams({ category: e.target.value })}>
                  <option value="">全部品类</option>
                  {CATEGORIES.map(c => <option key={c} value={c}>{c}</option>)}
                </select>
              </Field>
              <Field label="拿样状态">
                <select className="select" style={{ minHeight: 44 }} value={status} onChange={e => updateParams({ status: e.target.value })}>
                  <option value="">全部状态</option>
                  {Object.entries(STATUS_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                </select>
              </Field>
              <Field label="优先级">
                <div className="sc-status-seg" style={{ gridTemplateColumns: 'repeat(2, minmax(0, 1fr))' }}>
                  <button type="button" className={!priority ? 'active' : ''} onClick={() => updateParams({ priority: '' })}>全部</button>
                  <button type="button" className={priority === 'P0' ? 'active' : ''} onClick={() => updateParams({ priority: 'P0' })}>仅看 P0</button>
                </div>
              </Field>
              <Field label="排序">
                <select className="select" style={{ minHeight: 44 }} value={sort} onChange={e => updateParams({ sort: e.target.value })}>
                  {SORTS.map(s => <option key={s.value} value={s.value}>{s.label}</option>)}
                </select>
              </Field>
            </div>
            <div className="sc-sheet-foot">
              <button type="button" className="btn btn-secondary" onClick={() => { resetFilters(); setSheetOpen(false) }}>重置</button>
              <button type="button" className="btn btn-primary" onClick={() => setSheetOpen(false)}>完成</button>
            </div>
          </div>
        </div>
      )}

      {createOpen && (
        <CreateItemDrawer
          defaultPool={pool === 'backup' ? 'backup' : pool === 'eliminated' ? 'eliminated' : 'main'}
          onClose={() => setCreateOpen(false)}
          onCreated={item => {
            toast(`已创建 ${item.slot}`, 'ok')
            setCreateOpen(false)
            nav(`/sourcing/items/${item.id}`)
          }}
        />
      )}
    </>
  )
}

function CreateItemDrawer({
  defaultPool,
  onClose,
  onCreated,
}: {
  defaultPool: SourcingPool
  onClose: () => void
  onCreated: (it: SourcingItem) => void
}) {
  const toast = useToast()
  const [saving, setSaving] = useState(false)
  const [form, setForm] = useState({
    cn_name: '',
    pool: defaultPool,
    category: '耳饰',
    slot: '',
    priority: 'P1 待评',
    sample_cost_low: '',
    sample_cost_high: '',
    retail_price: '',
    zhuji_specs: '',
  })

  const submit = async () => {
    if (!form.cn_name.trim()) {
      toast('请填写款式名称', 'error')
      return
    }
    setSaving(true)
    try {
      const res = await createItem({
        cn_name: form.cn_name.trim(),
        pool: form.pool,
        category: form.category,
        slot: form.slot.trim(),
        priority: form.priority.trim() || 'P1 待定',
        sample_cost_low: Number(form.sample_cost_low || 0),
        sample_cost_high: Number(form.sample_cost_high || form.sample_cost_low || 0),
        retail_price: Number(form.retail_price || 0),
        zhuji_specs: form.zhuji_specs.trim(),
      })
      onCreated(res.item)
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Drawer
      title="新增选品款"
      width={460}
      onClose={onClose}
      foot={
        <>
          <button type="button" className="btn btn-secondary" onClick={onClose}>取消</button>
          <button type="button" className="btn btn-primary" disabled={saving} onClick={submit}>
            {saving ? '创建中…' : '创建款式'}
          </button>
        </>
      }
    >
      <Field label="款式名称" req>
        <input className="input" value={form.cn_name} onChange={e => setForm({ ...form, cn_name: e.target.value })} placeholder="例如：极简双珠冷银耳骨夹" />
      </Field>
      <div className="sc-form-grid-2">
        <Field label="池子">
          <select className="select" value={form.pool} onChange={e => setForm({ ...form, pool: e.target.value as SourcingPool })}>
            <option value="main">主推</option>
            <option value="backup">替补</option>
            <option value="eliminated">淘汰</option>
          </select>
        </Field>
        <Field label="品类">
          <select className="select" value={form.category} onChange={e => setForm({ ...form, category: e.target.value })}>
            {CATEGORIES.map(c => <option key={c} value={c}>{c}</option>)}
          </select>
        </Field>
      </div>
      <div className="sc-form-grid-2">
        <Field label="槽位编号" hint="留空自动顺延分配">
          <input className="input mono" value={form.slot} onChange={e => setForm({ ...form, slot: e.target.value })} placeholder="留空自动分配" />
        </Field>
        <Field label="优先级">
          <input className="input" value={form.priority} onChange={e => setForm({ ...form, priority: e.target.value })} placeholder="P0 必拿 / P1 优选" />
        </Field>
      </div>
      <div className="sc-form-grid-3">
        <Field label="计划低价 (¥)">
          <input className="input" type="number" inputMode="decimal" value={form.sample_cost_low} onChange={e => setForm({ ...form, sample_cost_low: e.target.value })} />
        </Field>
        <Field label="计划高价 (¥)">
          <input className="input" type="number" inputMode="decimal" value={form.sample_cost_high} onChange={e => setForm({ ...form, sample_cost_high: e.target.value })} />
        </Field>
        <Field label="建议售价 (¥)">
          <input className="input" type="number" inputMode="decimal" value={form.retail_price} onChange={e => setForm({ ...form, retail_price: e.target.value })} />
        </Field>
      </div>
      <Field label="诸暨拿货规格">
        <textarea className="input" rows={3} style={{ height: 'auto', paddingBlock: 8 }} value={form.zhuji_specs} onChange={e => setForm({ ...form, zhuji_specs: e.target.value })} placeholder="珠径、金属配件、长度、避坑要点…" />
      </Field>
    </Drawer>
  )
}
