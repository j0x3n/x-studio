import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import {
  ArrowDown,
  ArrowLeft,
  ArrowUp,
  BadgeDollarSign,
  Camera,
  Check,
  Copy,
  Edit3,
  ExternalLink,
  MessageSquarePlus,
  Plus,
  RefreshCw,
  Save,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import {
  CATEGORIES,
  LINK_KIND_LABEL,
  MEDIA_KIND_LABEL,
  POOL_LABEL,
  STATUS_LABEL,
  STATUS_PILL,
  addLink,
  addNote,
  compressPhotoClient,
  deleteItem,
  deleteLink,
  deleteMedia,
  deleteNote,
  fmtDateTime,
  fmtMoney,
  fmtOptRange,
  fmtRange,
  getItem,
  listNotes,
  listQuotes,
  patchItem,
  patchMedia,
  priorityKind,
  updateLink,
  uploadMedia,
  type ItemLink,
  type ItemMedia,
  type NoteLog,
  type QuoteLog,
  type SourcingItem,
  type SourcingStatus,
} from '../../lib/sourcing'
import { useLightbox } from '../../components/Lightbox'
import { Empty, Field, Loading, Pill, Tabs, Topbar } from '../../components/ui'

type DetailTab = 'sourcing' | 'specs' | 'evidence' | 'audit'

type FormState = {
  pool: string
  category: string
  priority: string
  stall_name: string
  stall_contact: string
  sample_cost_low: string
  sample_cost_high: string
  bulk_cost_low: string
  bulk_cost_high: string
  actual_quote_low: string
  actual_quote_high: string
  qty: string
  freight_cny: string
  retail_price: string
  fixed_cost: string
  bid_keyword: string
  ad_cost_est: string
  quality_tier_notes: string
  notes: string
  zhuji_specs: string
  supplier_specs: string
  asian_fit_note: string
  title_template: string
  shoot_note: string
  adapt_note: string
  cjk_style_tag: string
  craft_grade: string
}

function itemToForm(it: SourcingItem): FormState {
  return {
    pool: it.pool,
    category: it.category,
    priority: it.priority,
    stall_name: it.stall_name,
    stall_contact: it.stall_contact,
    sample_cost_low: String(it.sample_cost_low ?? 0),
    sample_cost_high: String(it.sample_cost_high ?? 0),
    bulk_cost_low: String(it.bulk_cost_low ?? 0),
    bulk_cost_high: String(it.bulk_cost_high ?? 0),
    actual_quote_low: it.actual_quote_low == null ? '' : String(it.actual_quote_low),
    actual_quote_high: it.actual_quote_high == null ? '' : String(it.actual_quote_high),
    qty: String(it.qty || 1),
    freight_cny: String(it.freight_cny ?? 0),
    retail_price: String(it.retail_price ?? 0),
    fixed_cost: String(it.fixed_cost ?? 9),
    bid_keyword: it.bid_keyword,
    ad_cost_est: String(it.ad_cost_est ?? 0),
    quality_tier_notes: it.quality_tier_notes,
    notes: it.notes,
    zhuji_specs: it.zhuji_specs,
    supplier_specs: it.supplier_specs,
    asian_fit_note: it.asian_fit_note,
    title_template: it.title_template,
    shoot_note: it.shoot_note,
    adapt_note: it.adapt_note,
    cjk_style_tag: it.cjk_style_tag,
    craft_grade: it.craft_grade,
  }
}

export function SourcingItemDetail() {
  const { id: rawId } = useParams()
  const itemId = Number(rawId)
  const nav = useNavigate()
  const { me, can } = useAuth()
  const toast = useToast()
  const openLightbox = useLightbox()
  const canEdit = can('sourcing.edit')
  const canAdmin = can('sourcing.admin')

  const [item, setItem] = useState<SourcingItem | null>(null)
  const [form, setForm] = useState<FormState | null>(null)
  const [notes, setNotes] = useState<NoteLog[]>([])
  const [quotes, setQuotes] = useState<QuoteLog[]>([])
  const [tab, setTab] = useState<DetailTab>('sourcing')
  const [activeImgIdx, setActiveImgIdx] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [showMediaMgr, setShowMediaMgr] = useState(false)
  const [showQuotes, setShowQuotes] = useState(false)
  const [noteInput, setNoteInput] = useState('')
  const [newLink, setNewLink] = useState({ label: '', url: '', kind: 'custom' })
  const [editLinkId, setEditLinkId] = useState<number | null>(null)
  const [editLinkForm, setEditLinkForm] = useState({ label: '', url: '', kind: 'custom' })
  const [editingMediaLabel, setEditingMediaLabel] = useState<Record<number, string>>({})

  // 手机底部操作弹窗
  const [mobileModal, setMobileModal] = useState<'none' | 'quote' | 'note'>('none')
  const [quickQuote, setQuickQuote] = useState({ low: '', high: '', status: 'quoted' as SourcingStatus })
  const [quickNote, setQuickNote] = useState('')

  const uploadInputRef = useRef<HTMLInputElement>(null)
  const cameraInputRef = useRef<HTMLInputElement>(null)

  const load = useCallback(async () => {
    if (!Number.isFinite(itemId) || itemId < 1) {
      setError('无效的款式 ID')
      setLoading(false)
      return
    }
    setLoading(true)
    setError('')
    try {
      const [it, nl, ql] = await Promise.all([getItem(itemId), listNotes(itemId), listQuotes(itemId)])
      setItem(it)
      setForm(itemToForm(it))
      setNotes(nl || [])
      setQuotes(ql || [])
    } catch (e) {
      setError(errText(e))
    } finally {
      setLoading(false)
    }
  }, [itemId])

  useEffect(() => {
    if (can('sourcing.view')) load()
    else setLoading(false)
  }, [can, load])

  const liveCalc = useMemo(() => {
    if (!item || !form) return null
    const sLow = Number(form.sample_cost_low || 0)
    const sHigh = Number(form.sample_cost_high || 0)
    const aLow = form.actual_quote_low.trim() === '' ? null : Number(form.actual_quote_low)
    const aHigh = form.actual_quote_high.trim() === '' ? null : Number(form.actual_quote_high)
    const retail = Number(form.retail_price || 0)
    const fixed = Number(form.fixed_cost || 0)
    const cpa = Number(form.ad_cost_est || 0)
    const resolveRange = (lo: number | null, hi: number | null): [number, number] | null => {
      if (lo != null && lo > 0) return [lo, hi != null && hi >= lo ? hi : lo]
      if (hi != null && hi > 0) return [hi, hi]
      return null
    }
    const eff = resolveRange(aLow, aHigh) || resolveRange(item.supplier_quote_low, item.supplier_quote_high) || [sLow, sHigh]
    const over = sHigh > 0 && eff[1] > sHigh
    return {
      effLow: eff[0],
      effHigh: eff[1],
      orgLow: retail - eff[1] - fixed,
      orgHigh: retail - eff[0] - fixed,
      paidLow: retail - eff[1] - fixed - cpa,
      paidHigh: retail - eff[0] - fixed - cpa,
      over,
    }
  }, [item, form])

  if (!can('sourcing.view')) {
    return (
      <>
        <Topbar crumbs={['选品', '款式详情']} />
        <div className="scroll"><main className="content"><Empty title="没有查看选品的权限" /></main></div>
      </>
    )
  }

  const saveForm = async () => {
    if (!item || !form || !canEdit) return
    setSaving(true)
    try {
      const toOptNum = (s: string) => (s.trim() === '' ? null : Number(s))
      const res = await patchItem(item.id, {
        pool: form.pool,
        category: form.category,
        priority: form.priority,
        stall_name: form.stall_name.trim(),
        stall_contact: form.stall_contact.trim(),
        sample_cost_low: Number(form.sample_cost_low || 0),
        sample_cost_high: Number(form.sample_cost_high || 0),
        bulk_cost_low: Number(form.bulk_cost_low || 0),
        bulk_cost_high: Number(form.bulk_cost_high || 0),
        actual_quote_low: toOptNum(form.actual_quote_low),
        actual_quote_high: toOptNum(form.actual_quote_high),
        qty: Math.max(1, parseInt(form.qty || '1', 10)),
        freight_cny: Number(form.freight_cny || 0),
        retail_price: Number(form.retail_price || 0),
        fixed_cost: Number(form.fixed_cost || 0),
        bid_keyword: form.bid_keyword.trim(),
        ad_cost_est: Number(form.ad_cost_est || 0),
        quality_tier_notes: form.quality_tier_notes.trim(),
        notes: form.notes,
        zhuji_specs: form.zhuji_specs,
        supplier_specs: form.supplier_specs,
        asian_fit_note: form.asian_fit_note,
        title_template: form.title_template,
        shoot_note: form.shoot_note,
        adapt_note: form.adapt_note,
        cjk_style_tag: form.cjk_style_tag,
        craft_grade: form.craft_grade,
      })
      setItem(res.item)
      setForm(itemToForm(res.item))
      toast('已保存修改', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setSaving(false)
    }
  }

  const changeStatus = async (status: SourcingStatus) => {
    if (!item || !canEdit || item.status === status) return
    try {
      const res = await patchItem(item.id, { status })
      setItem(res.item)
      setForm(itemToForm(res.item))
      toast(`状态已更新为「${STATUS_LABEL[status]}」`, 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const removeItem = async () => {
    if (!item || !canAdmin) return
    if (!confirm(`确定删除「${item.slot} ${item.cn_name}」？关联图片、链接、备注将一并清除。`)) return
    try {
      await deleteItem(item.id)
      toast('已删除款式', 'ok')
      nav('/sourcing/items')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const copySupplierToActual = () => {
    if (!item || !form) return
    setForm({
      ...form,
      actual_quote_low: item.supplier_quote_low == null ? '' : String(item.supplier_quote_low),
      actual_quote_high: item.supplier_quote_high == null ? '' : String(item.supplier_quote_high),
    })
    toast('已填入实录报价，点击保存生效')
  }

  const handleUploadFile = async (file: File | undefined) => {
    if (!item || !file || !canEdit) return
    setUploading(true)
    try {
      const prepared = await compressPhotoClient(file)
      const md = await uploadMedia(item.id, prepared, { kind: 'stall_photo' })
      const updated = await getItem(item.id)
      setItem(updated)
      const idx = updated.media.findIndex(m => m.id === md.id)
      if (idx >= 0) setActiveImgIdx(idx)
      toast(`已上传（WebP ${md.width}×${md.height}）`, 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setUploading(false)
    }
  }

  const handleMoveMedia = async (mediaList: ItemMedia[], index: number, dir: -1 | 1) => {
    const target = index + dir
    if (!item || target < 0 || target >= mediaList.length) return
    const next = [...mediaList]
    const tmp = next[index]
    next[index] = next[target]
    next[target] = tmp
    try {
      await Promise.all(next.map((m, i) => patchMedia(m.id, { sort_order: (i + 1) * 10 })))
      const updated = await getItem(item.id)
      setItem(updated)
      setActiveImgIdx(target)
      toast('已调整顺序', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const handleSaveMediaLabel = async (md: ItemMedia) => {
    if (!item) return
    const label = (editingMediaLabel[md.id] ?? md.label).trim()
    try {
      await patchMedia(md.id, { label })
      const updated = await getItem(item.id)
      setItem(updated)
      toast('标签已更新', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const handleDeleteMedia = async (md: ItemMedia) => {
    if (!item || !confirm(`确定删除图片「${md.label}」？`)) return
    try {
      await deleteMedia(md.id)
      const updated = await getItem(item.id)
      setItem(updated)
      setActiveImgIdx(0)
      toast('已删除图片', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const handleAddLink = async () => {
    if (!item || !newLink.url.trim()) {
      toast('请填写链接 URL', 'error')
      return
    }
    try {
      await addLink(item.id, newLink)
      setNewLink({ label: '', url: '', kind: 'custom' })
      setItem(await getItem(item.id))
      toast('已添加链接', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const handleUpdateLink = async (ln: ItemLink) => {
    if (!item) return
    try {
      await updateLink(ln.id, editLinkForm)
      setEditLinkId(null)
      setItem(await getItem(item.id))
      toast('已更新链接', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const handleDeleteLink = async (ln: ItemLink) => {
    if (!item) return
    try {
      await deleteLink(ln.id)
      setItem(await getItem(item.id))
      toast('已删除链接', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const handleAddNote = async (content: string) => {
    if (!item || !content.trim()) {
      toast('请输入备注内容', 'error')
      return false
    }
    try {
      const nl = await addNote(item.id, { content: content.trim() })
      setNotes(prev => [nl, ...prev])
      toast('已追记笔记', 'ok')
      return true
    } catch (e) {
      toast(errText(e), 'error')
      return false
    }
  }

  const handleDeleteNote = async (noteId: number) => {
    try {
      await deleteNote(noteId)
      setNotes(prev => prev.filter(n => n.id !== noteId))
      toast('已删除追记', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const openQuickQuote = () => {
    if (!item) return
    setQuickQuote({
      low: item.actual_quote_low == null ? '' : String(item.actual_quote_low),
      high: item.actual_quote_high == null ? '' : String(item.actual_quote_high),
      status: item.status === 'pending' ? 'quoted' : item.status,
    })
    setMobileModal('quote')
  }

  const submitQuickQuote = async () => {
    if (!item) return
    setSaving(true)
    try {
      const res = await patchItem(item.id, {
        actual_quote_low: quickQuote.low.trim() === '' ? null : Number(quickQuote.low),
        actual_quote_high: quickQuote.high.trim() === '' ? null : Number(quickQuote.high),
        status: quickQuote.status,
      })
      setItem(res.item)
      setForm(itemToForm(res.item))
      setMobileModal('none')
      toast('已记录报价', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setSaving(false)
    }
  }

  const allMedia = item?.media || []
  const currentImg = allMedia[Math.min(activeImgIdx, Math.max(0, allMedia.length - 1))]
  const auditShots = allMedia.filter(m => m.kind === 'rx_png' || m.kind === 'zh_png')
  const lbAll = allMedia.map(m => ({
    src: m.file_path,
    title: `${item?.slot || ''} · ${m.label}`,
    meta: `${MEDIA_KIND_LABEL[m.kind] || m.kind}${m.width ? ` · ${m.width}×${m.height}` : ''}`,
    download: m.file_path,
  }))

  return (
    <>
      <Topbar
        crumbs={[
          <Link key="back" to="/sourcing/items" className="inline" style={{ color: 'var(--text-2)', textDecoration: 'none', gap: 4 }}>
            <ArrowLeft style={{ width: 14, height: 14 }} />选品
          </Link>,
          item ? item.slot : '详情',
        ]}
        title={item ? `${item.slot} ${item.cn_name}` : '款式详情'}
      >
        {item && (
          <Pill kind={STATUS_PILL[item.status] || 'pill-neutral'}>
            {STATUS_LABEL[item.status] || item.status}
          </Pill>
        )}
        <div className="sc-row sc-detail-desktop-actions">
          {canEdit && item && (
            <button type="button" className="btn btn-primary" disabled={saving} onClick={saveForm}>
              <Save />{saving ? '保存中…' : '保存'}
            </button>
          )}
          {canAdmin && item && (
            <button type="button" className="btn btn-secondary" onClick={removeItem} aria-label="删除款式">
              <Trash2 />
            </button>
          )}
        </div>
      </Topbar>

      <div className="scroll">
        <main className="content sourcing-detail-page sc-stack">
          {error && (
            <div className="sc-error">
              <span>加载失败：{error}</span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={load}><RefreshCw />重试</button>
            </div>
          )}

          {loading ? (
            <Loading />
          ) : !item || !form ? (
            <Empty title="款式不存在或已被删除">
              <Link className="btn btn-secondary" to="/sourcing/items">返回列表</Link>
            </Empty>
          ) : (
            <div className="sc-detail-grid">
              {/* 左侧 / 上方图集 */}
              <section className="sc-card">
                <div
                  className="sc-gallery-main"
                  onClick={() => currentImg && openLightbox(lbAll, Math.min(activeImgIdx, allMedia.length - 1))}
                >
                  {currentImg ? (
                    <img src={currentImg.file_path} alt={currentImg.label} />
                  ) : (
                    <div className="sc-item-placeholder">暂无图片</div>
                  )}
                </div>

                {allMedia.length > 1 && (
                  <div className="sc-thumb-strip">
                    {allMedia.map((m, i) => (
                      <button
                        key={m.id}
                        type="button"
                        className={'sc-thumb' + (i === activeImgIdx ? ' active' : '')}
                        onClick={() => setActiveImgIdx(i)}
                        title={m.label}
                      >
                        <img src={m.file_path} alt={m.label} loading="lazy" />
                      </button>
                    ))}
                  </div>
                )}

                <div className="sc-row">
                  <span className="sc-slot-chip">{item.slot}</span>
                  <Pill kind={priorityKind(item)} dot={false}>{item.priority}</Pill>
                  <Pill kind="pill-neutral" dot={false}>{POOL_LABEL[item.pool] || item.pool}</Pill>
                  <Pill kind="pill-neutral" dot={false}>{item.category}</Pill>
                </div>

                {canEdit && (
                  <div className="sc-row">
                    <input
                      ref={uploadInputRef}
                      type="file"
                      accept="image/*"
                      hidden
                      onChange={e => { handleUploadFile(e.target.files?.[0]); e.target.value = '' }}
                    />
                    <button type="button" className="btn btn-secondary" disabled={uploading} onClick={() => uploadInputRef.current?.click()}>
                      <Upload />{uploading ? '上传中…' : '上传图片'}
                    </button>
                    <button type="button" className="btn btn-ghost" onClick={() => setShowMediaMgr(v => !v)}>
                      {showMediaMgr ? '收起管理' : `管理图集 (${allMedia.length})`}
                    </button>
                  </div>
                )}

                {showMediaMgr && canEdit && (
                  <div className="sc-media-list">
                    {allMedia.map((m, i) => (
                      <div key={m.id} className="sc-media-row">
                        <img src={m.file_path} alt={m.label} onClick={() => openLightbox(lbAll, i)} style={{ cursor: 'zoom-in' }} />
                        <div className="sc-media-meta">
                          <input
                            className="input"
                            style={{ height: 26, fontSize: 12 }}
                            value={editingMediaLabel[m.id] ?? m.label}
                            onChange={e => setEditingMediaLabel(prev => ({ ...prev, [m.id]: e.target.value }))}
                          />
                          <span className="sc-sub">
                            {MEDIA_KIND_LABEL[m.kind] || m.kind}
                            {m.width > 0 ? ` · ${m.width}×${m.height}` : ''}
                          </span>
                        </div>
                        <div className="sc-media-actions">
                          <button type="button" className="btn btn-ghost btn-icon btn-sm" disabled={i === 0} onClick={() => handleMoveMedia(allMedia, i, -1)} aria-label="上移"><ArrowUp /></button>
                          <button type="button" className="btn btn-ghost btn-icon btn-sm" disabled={i === allMedia.length - 1} onClick={() => handleMoveMedia(allMedia, i, 1)} aria-label="下移"><ArrowDown /></button>
                          <button type="button" className="btn btn-ghost btn-icon btn-sm" onClick={() => handleSaveMediaLabel(m)} aria-label="保存标签"><Check /></button>
                          <button type="button" className="btn btn-ghost btn-icon btn-sm" onClick={() => handleDeleteMedia(m)} aria-label="删除图片"><Trash2 /></button>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </section>

              {/* 右侧 / 下方 4 标签 */}
              <section className="sc-card">
                <Tabs<DetailTab>
                  value={tab}
                  onChange={setTab}
                  items={[
                    { key: 'sourcing', label: '拿样', count: notes.length || undefined },
                    { key: 'specs', label: '规格' },
                    { key: 'evidence', label: '证据' },
                    { key: 'audit', label: '审计', count: (item.competitors || []).length || undefined },
                  ]}
                />

                {tab === 'sourcing' && (
                  <div className="sc-stack">
                    <div className="sc-status-seg">
                      {(['pending', 'quoted', 'taken', 'skip'] as SourcingStatus[]).map(st => (
                        <button
                          key={st}
                          type="button"
                          className={item.status === st ? 'active' : ''}
                          disabled={!canEdit}
                          onClick={() => changeStatus(st)}
                        >
                          {STATUS_LABEL[st]}
                        </button>
                      ))}
                    </div>

                    {liveCalc && (
                      <div className="sc-calc-bar">
                        <div>
                          <div className="lbl">有效成本区间{liveCalc.over ? '（超预算）' : ''}</div>
                          <div className={'val' + (liveCalc.over ? ' danger' : '')}>{fmtRange(liveCalc.effLow, liveCalc.effHigh)}</div>
                        </div>
                        <div>
                          <div className="lbl">自然净赚区间</div>
                          <div className="val">{fmtRange(liveCalc.orgLow, liveCalc.orgHigh)}</div>
                        </div>
                        <div>
                          <div className="lbl">付费净赚（扣 CPA ¥{fmtMoney(Number(form.ad_cost_est || 0))}）</div>
                          <div className={'val' + (liveCalc.paidLow >= 20 ? ' success' : liveCalc.paidHigh < 0 ? ' danger' : '')}>
                            {fmtRange(liveCalc.paidLow, liveCalc.paidHigh)}
                          </div>
                        </div>
                      </div>
                    )}

                    <div className="sc-sup-box">
                      <div className="sc-card-head">
                        <strong style={{ color: 'var(--teal-text)', fontSize: 13 }}>商家报价（只读）</strong>
                        {item.supplier_updated_at && <span className="sc-sub">{fmtDateTime(item.supplier_updated_at)}</span>}
                      </div>
                      {item.supplier_quote_low != null || item.supplier_quote_high != null || item.supplier_note ? (
                        <div className="sc-card-head">
                          <div>
                            <div className="sc-sup-price">
                              {item.supplier_quote_low != null || item.supplier_quote_high != null
                                ? fmtOptRange(item.supplier_quote_low, item.supplier_quote_high)
                                : '暂未填价'}
                            </div>
                            {item.supplier_note && <div style={{ fontSize: 13, marginTop: 2, whiteSpace: 'pre-wrap' }}>{item.supplier_note}</div>}
                          </div>
                          {canEdit && (item.supplier_quote_low != null || item.supplier_quote_high != null) && (
                            <button type="button" className="btn btn-secondary btn-sm" onClick={copySupplierToActual}>
                              填入实录报价
                            </button>
                          )}
                        </div>
                      ) : (
                        <span className="sc-sub">商家尚未在报价页提交价格或备注</span>
                      )}
                      {quotes.length > 0 && (
                        <div>
                          <button type="button" className="btn btn-ghost btn-sm" onClick={() => setShowQuotes(v => !v)}>
                            {showQuotes ? '收起历史报价流水' : `查看报价流水 (${quotes.length})`}
                          </button>
                          {showQuotes && (
                            <div className="sc-stack" style={{ marginTop: 6, gap: 4 }}>
                              {quotes.map(ql => (
                                <div key={ql.id} className="sc-note-item" style={{ background: 'var(--surface)' }}>
                                  <div className="sc-note-meta">
                                    <span className="mono">{fmtOptRange(ql.quote_low, ql.quote_high) || '清空'}</span>
                                    <span>{fmtDateTime(ql.created_at)}</span>
                                  </div>
                                  {ql.note && <div className="sc-note-content">{ql.note}</div>}
                                </div>
                              ))}
                            </div>
                          )}
                        </div>
                      )}
                    </div>

                    <div className="sc-form-grid-3">
                      <Field label="选品池">
                        <select className="select" disabled={!canEdit} value={form.pool} onChange={e => setForm({ ...form, pool: e.target.value })}>
                          <option value="main">主推</option>
                          <option value="backup">替补</option>
                          <option value="eliminated">淘汰</option>
                        </select>
                      </Field>
                      <Field label="品类">
                        <select className="select" disabled={!canEdit} value={form.category} onChange={e => setForm({ ...form, category: e.target.value })}>
                          {CATEGORIES.map(c => <option key={c} value={c}>{c}</option>)}
                        </select>
                      </Field>
                      <Field label="优先级">
                        <input className="input" disabled={!canEdit} value={form.priority} onChange={e => setForm({ ...form, priority: e.target.value })} />
                      </Field>
                    </div>

                    <div className="sc-form-grid-2">
                      <Field label="档口 / 供应商">
                        <input className="input" disabled={!canEdit} value={form.stall_name} onChange={e => setForm({ ...form, stall_name: e.target.value })} placeholder="如 华东珠宝城 A 区" />
                      </Field>
                      <Field label="微信 / 电话">
                        <input className="input" disabled={!canEdit} value={form.stall_contact} onChange={e => setForm({ ...form, stall_contact: e.target.value })} />
                      </Field>
                    </div>

                    <div className="sc-form-grid-2">
                      <Field label="计划拿样低价 (¥)">
                        <input className="input" type="number" inputMode="decimal" disabled={!canEdit} value={form.sample_cost_low} onChange={e => setForm({ ...form, sample_cost_low: e.target.value })} />
                      </Field>
                      <Field label="计划拿样高价 (¥)">
                        <input className="input" type="number" inputMode="decimal" disabled={!canEdit} value={form.sample_cost_high} onChange={e => setForm({ ...form, sample_cost_high: e.target.value })} />
                      </Field>
                    </div>

                    <div className="sc-form-grid-2">
                      <Field label="实录报价低价 (¥)" hint="留空自动使用商家报价或计划预算">
                        <input className="input" type="number" inputMode="decimal" disabled={!canEdit} value={form.actual_quote_low} onChange={e => setForm({ ...form, actual_quote_low: e.target.value })} />
                      </Field>
                      <Field label="实录报价高价 (¥)">
                        <input className="input" type="number" inputMode="decimal" disabled={!canEdit} value={form.actual_quote_high} onChange={e => setForm({ ...form, actual_quote_high: e.target.value })} />
                      </Field>
                    </div>

                    <div className="sc-form-grid-3">
                      <Field label="数量">
                        <input className="input" type="number" min={1} inputMode="numeric" disabled={!canEdit} value={form.qty} onChange={e => setForm({ ...form, qty: e.target.value })} />
                      </Field>
                      <Field label="运费 (¥)">
                        <input className="input" type="number" inputMode="decimal" disabled={!canEdit} value={form.freight_cny} onChange={e => setForm({ ...form, freight_cny: e.target.value })} />
                      </Field>
                      <Field label="建议售价 (¥)">
                        <input className="input" type="number" inputMode="decimal" disabled={!canEdit} value={form.retail_price} onChange={e => setForm({ ...form, retail_price: e.target.value })} />
                      </Field>
                    </div>

                    <div className="sc-form-grid-3">
                      <Field label="固定成本 (¥)">
                        <input className="input" type="number" inputMode="decimal" disabled={!canEdit} value={form.fixed_cost} onChange={e => setForm({ ...form, fixed_cost: e.target.value })} />
                      </Field>
                      <Field label="投放词">
                        <input className="input" disabled={!canEdit} value={form.bid_keyword} onChange={e => setForm({ ...form, bid_keyword: e.target.value })} />
                      </Field>
                      <Field label="真实 CPA (¥)">
                        <input className="input" type="number" inputMode="decimal" disabled={!canEdit} value={form.ad_cost_est} onChange={e => setForm({ ...form, ad_cost_est: e.target.value })} />
                      </Field>
                    </div>

                    <Field label="品质 / 珠径档位说明">
                      <input className="input" disabled={!canEdit} value={form.quality_tier_notes} onChange={e => setForm({ ...form, quality_tier_notes: e.target.value })} />
                    </Field>
                    <Field label="主备注">
                      <textarea className="input" rows={3} style={{ height: 'auto', paddingBlock: 8 }} disabled={!canEdit} value={form.notes} onChange={e => setForm({ ...form, notes: e.target.value })} />
                    </Field>
                    {canEdit && (
                      <div className="sc-row">
                        <button type="button" className="btn btn-primary" disabled={saving} onClick={saveForm}>
                          <Save />{saving ? '保存中…' : '保存修改'}
                        </button>
                      </div>
                    )}

                    {/* 相关链接 */}
                    <div className="sc-stack" style={{ gap: 8, paddingTop: 8, borderTop: '1px solid var(--divider)' }}>
                      <h3 className="sc-card-title">相关链接</h3>
                      <div className="sc-link-list">
                        {(item.links || []).map(ln => (
                          <div key={ln.id} className="sc-link-row">
                            {editLinkId === ln.id ? (
                              <div className="sc-stack" style={{ flex: 1, gap: 6 }}>
                                <div className="sc-form-grid-2">
                                  <input className="input" value={editLinkForm.label} onChange={e => setEditLinkForm({ ...editLinkForm, label: e.target.value })} placeholder="名称" />
                                  <select className="select" value={editLinkForm.kind} onChange={e => setEditLinkForm({ ...editLinkForm, kind: e.target.value })}>
                                    {Object.entries(LINK_KIND_LABEL).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                                  </select>
                                </div>
                                <input className="input" value={editLinkForm.url} onChange={e => setEditLinkForm({ ...editLinkForm, url: e.target.value })} placeholder="https://..." />
                                <div className="sc-row">
                                  <button type="button" className="btn btn-primary btn-sm" onClick={() => handleUpdateLink(ln)}>保存</button>
                                  <button type="button" className="btn btn-ghost btn-sm" onClick={() => setEditLinkId(null)}>取消</button>
                                </div>
                              </div>
                            ) : (
                              <>
                                <div className="sc-link-info">
                                  <a href={ln.url} target="_blank" rel="noopener noreferrer">
                                    {ln.label} <ExternalLink style={{ width: 12, height: 12, verticalAlign: -2 }} />
                                  </a>
                                  <span className="sc-link-url">{LINK_KIND_LABEL[ln.kind] || ln.kind} · {ln.url}</span>
                                </div>
                                {canEdit && (
                                  <div className="sc-row" style={{ gap: 2 }}>
                                    <button
                                      type="button"
                                      className="btn btn-ghost btn-icon btn-sm"
                                      onClick={() => { setEditLinkId(ln.id); setEditLinkForm({ label: ln.label, url: ln.url, kind: ln.kind }) }}
                                      aria-label="编辑链接"
                                    ><Edit3 /></button>
                                    <button type="button" className="btn btn-ghost btn-icon btn-sm" onClick={() => handleDeleteLink(ln)} aria-label="删除链接"><Trash2 /></button>
                                  </div>
                                )}
                              </>
                            )}
                          </div>
                        ))}
                        {!(item.links || []).length && <span className="sc-sub">暂无外链</span>}
                      </div>
                      {canEdit && (
                        <div className="sc-form-grid-3">
                          <input className="input" placeholder="名称（如 1688 同款）" value={newLink.label} onChange={e => setNewLink({ ...newLink, label: e.target.value })} />
                          <input className="input" placeholder="https://..." value={newLink.url} onChange={e => setNewLink({ ...newLink, url: e.target.value })} />
                          <button type="button" className="btn btn-secondary" onClick={handleAddLink}><Plus />添加链接</button>
                        </div>
                      )}
                    </div>

                    {/* 现场追记流水 */}
                    <div className="sc-stack" style={{ gap: 8, paddingTop: 8, borderTop: '1px solid var(--divider)' }}>
                      <h3 className="sc-card-title">现场追记流水</h3>
                      {canEdit && (
                        <div className="sc-row" style={{ flexWrap: 'nowrap' }}>
                          <input
                            className="input"
                            style={{ flex: 1 }}
                            placeholder="快速追记一条带时间戳的笔记…"
                            value={noteInput}
                            onChange={e => setNoteInput(e.target.value)}
                            onKeyDown={async e => {
                              if (e.key === 'Enter' && await handleAddNote(noteInput)) setNoteInput('')
                            }}
                          />
                          <button
                            type="button"
                            className="btn btn-secondary"
                            style={{ flexShrink: 0 }}
                            onClick={async () => { if (await handleAddNote(noteInput)) setNoteInput('') }}
                          >
                            追记
                          </button>
                        </div>
                      )}
                      {notes.length === 0 ? (
                        <span className="sc-sub">暂无现场追记流水</span>
                      ) : (
                        notes.map(nl => {
                          const canDel = canAdmin || (nl.user_id != null && nl.user_id === me?.user.id)
                          return (
                            <div key={nl.id} className="sc-note-item">
                              <div className="sc-note-meta">
                                <span>{nl.author} · {fmtDateTime(nl.created_at)}</span>
                                {canDel && (
                                  <button type="button" className="btn btn-ghost btn-sm" style={{ color: 'var(--danger-text)', height: 22 }} onClick={() => handleDeleteNote(nl.id)}>
                                    删除
                                  </button>
                                )}
                              </div>
                              <div className="sc-note-content">{nl.content}</div>
                            </div>
                          )
                        })
                      )}
                    </div>
                  </div>
                )}

                {tab === 'specs' && (
                  <div className="sc-stack">
                    <Field label="诸暨拿货规格（内部）">
                      <textarea className="input" rows={3} style={{ height: 'auto', paddingBlock: 8 }} disabled={!canEdit} value={form.zhuji_specs} onChange={e => setForm({ ...form, zhuji_specs: e.target.value })} />
                    </Field>
                    <Field label="供应商脱敏版规格" hint="商家端还会再过一遍脱敏词与黑名单">
                      <textarea className="input" rows={3} style={{ height: 'auto', paddingBlock: 8 }} disabled={!canEdit} value={form.supplier_specs} onChange={e => setForm({ ...form, supplier_specs: e.target.value })} />
                    </Field>
                    <Field label="东亚适配要点">
                      <textarea className="input" rows={2} style={{ height: 'auto', paddingBlock: 8 }} disabled={!canEdit} value={form.asian_fit_note} onChange={e => setForm({ ...form, asian_fit_note: e.target.value })} />
                    </Field>
                    <Field label="合规标题模板">
                      <div className="sc-row" style={{ flexWrap: 'nowrap' }}>
                        <input className="input" style={{ flex: 1 }} disabled={!canEdit} value={form.title_template} onChange={e => setForm({ ...form, title_template: e.target.value })} />
                        <button
                          type="button"
                          className="btn btn-secondary"
                          style={{ flexShrink: 0 }}
                          onClick={async () => {
                            try { await navigator.clipboard.writeText(form.title_template); toast('已复制标题模板', 'ok') } catch { toast('复制失败', 'error') }
                          }}
                        >
                          <Copy />复制
                        </button>
                      </div>
                    </Field>
                    <Field label="拍摄建议">
                      <textarea className="input" rows={2} style={{ height: 'auto', paddingBlock: 8 }} disabled={!canEdit} value={form.shoot_note} onChange={e => setForm({ ...form, shoot_note: e.target.value })} />
                    </Field>
                    <div className="sc-form-grid-3">
                      <Field label="风格桶">
                        <input className="input" disabled={!canEdit} value={form.cjk_style_tag} onChange={e => setForm({ ...form, cjk_style_tag: e.target.value })} placeholder="JP-极简通勤" />
                      </Field>
                      <Field label="工艺等级">
                        <input className="input" disabled={!canEdit} value={form.craft_grade} onChange={e => setForm({ ...form, craft_grade: e.target.value })} placeholder="A / B / C" />
                      </Field>
                      <Field label="平替建议">
                        <input className="input" disabled={!canEdit} value={form.adapt_note} onChange={e => setForm({ ...form, adapt_note: e.target.value })} />
                      </Field>
                    </div>
                    {canEdit && (
                      <div>
                        <button type="button" className="btn btn-primary" disabled={saving} onClick={saveForm}>
                          <Save />{saving ? '保存中…' : '保存规格'}
                        </button>
                      </div>
                    )}
                  </div>
                )}

                {tab === 'evidence' && (
                  <div className="sc-stack">
                    <div className="sc-kv-box">
                      <div className="sc-kv-row"><span className="k">万相台投放指标</span><span>{item.wxt_metric || '-'}</span></div>
                      <div className="sc-kv-row"><span className="k">匹配度 / 机会代码</span><span>{item.match_level || '-'} · {item.opportunity_code || '-'}</span></div>
                      <div className="sc-kv-row"><span className="k">依据摘要</span><span>{item.evidence_summary || '-'}</span></div>
                    </div>

                    {item.xhs_metrics && (
                      <div className="sc-kv-box">
                        <strong>小红书原型互动数据</strong>
                        <span>
                          赞 {item.xhs_metrics.likes ?? '-'} · 藏 {item.xhs_metrics.collects ?? '-'} · 评 {item.xhs_metrics.comments ?? '-'} · 求链接 {item.xhs_metrics.buy_intent_comments ?? '-'}
                        </span>
                        <span className="sc-sub">
                          发布：{item.xhs_metrics.publish_date || '未知'} · 是否商家号：
                          {item.xhs_metrics.is_merchant === true ? '是' : item.xhs_metrics.is_merchant === false ? '否（真人）' : '待核'}
                        </span>
                        {item.xhs_metrics.comment_samples?.length ? (
                          <span className="sc-sub">评论样本：{item.xhs_metrics.comment_samples.join(' / ')}</span>
                        ) : null}
                        {item.xhs_metrics.url && (
                          <a href={item.xhs_metrics.url} target="_blank" rel="noopener noreferrer" style={{ color: 'var(--primary-text)' }}>
                            打开小红书原笔记 <ExternalLink style={{ width: 12, height: 12, verticalAlign: -2 }} />
                          </a>
                        )}
                      </div>
                    )}

                    {item.xhs_crosscheck && (
                      <div className="sc-kv-box">
                        <strong>小红书交叉验证</strong>
                        {item.xhs_crosscheck.found === false ? (
                          <span style={{ color: 'var(--warning-text)' }}>
                            未找到合格同款真人笔记（搜索词：{(item.xhs_crosscheck.queries || []).join('、') || '-'}）
                          </span>
                        ) : (
                          <>
                            <span>{item.xhs_crosscheck.title || ''}（{item.xhs_crosscheck.match || ''}）</span>
                            <span>
                              赞 {item.xhs_crosscheck.likes ?? '-'} · 藏 {item.xhs_crosscheck.collects ?? '-'} · 评 {item.xhs_crosscheck.comments ?? '-'} · 求链接 {item.xhs_crosscheck.buy_intent_comments ?? '-'}
                            </span>
                            {item.xhs_crosscheck.url && (
                              <a href={item.xhs_crosscheck.url} target="_blank" rel="noopener noreferrer" style={{ color: 'var(--primary-text)' }}>
                                打开交叉验证笔记 <ExternalLink style={{ width: 12, height: 12, verticalAlign: -2 }} />
                              </a>
                            )}
                          </>
                        )}
                      </div>
                    )}

                    <div className="sc-table-wrap">
                      <table>
                        <thead>
                          <tr><th>核算口径</th><th>成本区间</th><th>自然净赚区间</th><th>付费净赚区间</th></tr>
                        </thead>
                        <tbody className="mono">
                          <tr>
                            <td>当前拿样（有效成本）</td>
                            <td>{fmtRange(item.effective_low, item.effective_high)}</td>
                            <td>{fmtRange(item.organic_sample_low, item.organic_sample_high)}</td>
                            <td>{fmtRange(item.paid_sample_low, item.paid_sample_high)}</td>
                          </tr>
                          <tr>
                            <td>起量批拿</td>
                            <td>{fmtRange(item.bulk_cost_low, item.bulk_cost_high)}</td>
                            <td>{fmtRange(item.organic_bulk_low, item.organic_bulk_high)}</td>
                            <td>{fmtRange(item.paid_bulk_low, item.paid_bulk_high)}</td>
                          </tr>
                        </tbody>
                      </table>
                    </div>
                  </div>
                )}

                {tab === 'audit' && (
                  <div className="sc-stack">
                    {auditShots.length > 0 && (
                      <div className="sc-stack" style={{ gap: 8 }}>
                        <h3 className="sc-card-title">拍立淘原始截图（点击放大）</h3>
                        <div className="sc-audit-shots">
                          {auditShots.map(m => {
                            const lbIdx = allMedia.findIndex(x => x.id === m.id)
                            return (
                              <button key={m.id} type="button" className="sc-shot-card" onClick={() => openLightbox(lbAll, lbIdx >= 0 ? lbIdx : 0)}>
                                <img src={m.file_path} alt={m.label} loading="lazy" />
                                <div className="cap">{m.label}{m.width ? ` · ${m.width}×${m.height}` : ''}</div>
                              </button>
                            )
                          })}
                        </div>
                      </div>
                    )}

                    <div className="sc-stack" style={{ gap: 8 }}>
                      <h3 className="sc-card-title">拍立淘竞品逐家表</h3>
                      {(item.competitors || []).length ? (
                        <div className="sc-table-wrap">
                          <table>
                            <thead>
                              <tr><th>榜单</th><th>店名</th><th>价格</th><th>销量</th><th>材质判定</th><th>匹配度</th></tr>
                            </thead>
                            <tbody>
                              {item.competitors.map((c, i) => (
                                <tr key={i}>
                                  <td>{c.tab}{c.rank}</td>
                                  <td>{c.shop_name}</td>
                                  <td className="mono">¥{fmtMoney(c.price_cny)}</td>
                                  <td>{c.sales_text}</td>
                                  <td><Pill kind={c.material_label.includes('真') ? 'pill-success' : c.material_label.includes('仿') ? 'pill-danger' : 'pill-neutral'} dot={false}>{c.material_label}</Pill></td>
                                  <td>{c.is_match}</td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </div>
                      ) : (
                        <span className="sc-sub">暂无结构化竞品数据</span>
                      )}
                    </div>

                    <div className="sc-kv-box">
                      <div className="sc-row">
                        <strong>规则化定级</strong>
                        <Pill kind={priorityKind(item)} dot={false}>{item.priority}</Pill>
                        {item.priority_audit?.composite !== undefined && (
                          <span className="sc-sub mono">综合分 {String(item.priority_audit.composite)}</span>
                        )}
                      </div>
                      <span className="sc-sub">{item.priority_note || '-'}</span>
                      {item.priority_old && <span className="sc-sub">原定级：{item.priority_old}</span>}
                      {item.v3_reeval_note && <span className="sc-sub">v3 重评：{item.v3_reeval_note}</span>}
                      {item.elim_reason && <span style={{ color: 'var(--danger-text)' }}>淘汰原因：{item.elim_reason}</span>}
                    </div>

                    {item.priority_audit && (
                      <div className="sc-stack" style={{ gap: 6 }}>
                        {['G1_款式需求', 'G2_小红书', 'G3_算账'].map(key => {
                          const gate = item.priority_audit?.[key] as { status?: string; notes?: string[] } | undefined
                          if (!gate) return null
                          return (
                            <div key={key} className="sc-audit-gate">
                              <Pill kind={gate.status === 'PASS' ? 'pill-success' : gate.status === 'FAIL' ? 'pill-danger' : 'pill-warning'} dot={false}>
                                {gate.status || '-'}
                              </Pill>
                              <div>
                                <strong>{key}</strong>
                                <div className="sc-sub">{(gate.notes || []).join('；')}</div>
                              </div>
                            </div>
                          )
                        })}
                      </div>
                    )}
                  </div>
                )}
              </section>
            </div>
          )}
        </main>
      </div>

      {/* 手机底部固定三键操作条 */}
      {item && canEdit && (
        <div className="sc-mobile-bar">
          <input
            ref={cameraInputRef}
            type="file"
            accept="image/*"
            capture="environment"
            hidden
            onChange={e => { handleUploadFile(e.target.files?.[0]); e.target.value = '' }}
          />
          <button type="button" className="btn btn-primary" onClick={openQuickQuote}>
            <BadgeDollarSign />记报价
          </button>
          <button type="button" className="btn btn-secondary" onClick={() => { setQuickNote(''); setMobileModal('note') }}>
            <MessageSquarePlus />记一笔
          </button>
          <button type="button" className="btn btn-secondary" disabled={uploading} onClick={() => cameraInputRef.current?.click()}>
            <Camera />{uploading ? '上传中…' : '拍照'}
          </button>
        </div>
      )}

      {mobileModal === 'quote' && item && (
        <div className="sc-sheet-mask" onClick={e => e.target === e.currentTarget && setMobileModal('none')}>
          <div className="sc-sheet" role="dialog" aria-modal="true" aria-label="记报价">
            <div className="sc-sheet-head">
              <span>{item.slot} · 记报价</span>
              <button type="button" className="btn btn-ghost btn-icon" onClick={() => setMobileModal('none')} aria-label="关闭"><X /></button>
            </div>
            <div className="sc-sheet-body">
              <div className="sc-form-grid-2">
                <Field label="实录低价 (¥)">
                  <input className="input" style={{ minHeight: 44 }} type="number" inputMode="decimal" placeholder="例如 38" value={quickQuote.low} onChange={e => setQuickQuote({ ...quickQuote, low: e.target.value })} />
                </Field>
                <Field label="实录高价 (¥)">
                  <input className="input" style={{ minHeight: 44 }} type="number" inputMode="decimal" placeholder="选填" value={quickQuote.high} onChange={e => setQuickQuote({ ...quickQuote, high: e.target.value })} />
                </Field>
              </div>
              <Field label="状态">
                <div className="sc-status-seg">
                  {(['pending', 'quoted', 'taken', 'skip'] as SourcingStatus[]).map(st => (
                    <button
                      key={st}
                      type="button"
                      className={quickQuote.status === st ? 'active' : ''}
                      onClick={() => setQuickQuote({ ...quickQuote, status: st })}
                    >
                      {STATUS_LABEL[st]}
                    </button>
                  ))}
                </div>
              </Field>
            </div>
            <div className="sc-sheet-foot">
              <button type="button" className="btn btn-secondary" onClick={() => setMobileModal('none')}>取消</button>
              <button type="button" className="btn btn-primary" disabled={saving} onClick={submitQuickQuote}>
                {saving ? '保存中…' : '保存报价'}
              </button>
            </div>
          </div>
        </div>
      )}

      {mobileModal === 'note' && item && (
        <div className="sc-sheet-mask" onClick={e => e.target === e.currentTarget && setMobileModal('none')}>
          <div className="sc-sheet" role="dialog" aria-modal="true" aria-label="记一笔">
            <div className="sc-sheet-head">
              <span>{item.slot} · 记一笔</span>
              <button type="button" className="btn btn-ghost btn-icon" onClick={() => setMobileModal('none')} aria-label="关闭"><X /></button>
            </div>
            <div className="sc-sheet-body">
              <Field label="现场追记">
                <textarea
                  className="input"
                  rows={4}
                  style={{ height: 'auto', paddingBlock: 10, fontSize: 15 }}
                  placeholder="珠光、瑕疵、起订量、工期或议价备注…"
                  value={quickNote}
                  onChange={e => setQuickNote(e.target.value)}
                />
              </Field>
            </div>
            <div className="sc-sheet-foot">
              <button type="button" className="btn btn-secondary" onClick={() => setMobileModal('none')}>取消</button>
              <button
                type="button"
                className="btn btn-primary"
                onClick={async () => {
                  if (await handleAddNote(quickNote)) {
                    setQuickNote('')
                    setMobileModal('none')
                  }
                }}
              >
                提交追记
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  )
}
