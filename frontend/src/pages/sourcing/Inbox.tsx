import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import {
  ArrowRight,
  Bookmark,
  Check,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  RefreshCw,
  RotateCcw,
  Sparkles,
  Undo2,
  X,
} from 'lucide-react'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import {
  CANDIDATE_STATES,
  CANDIDATE_STATE_LABEL,
  CATEGORIES,
  CHANNELS,
  CHANNEL_LABEL,
  CHANNEL_PILL,
  CJK_DIM_LABELS,
  CRAFT_GRADES,
  PAILITAO_STATUS_MAP,
  TREND_STAGES,
  listCandidates,
  promoteCandidate,
  promotePreview,
  triageCandidate,
  type Candidate,
  type CandidateState,
} from '../../lib/sourcing'
import { SwipeCard, type SwipeDir } from '../../components/SwipeCard'
import { useLightbox } from '../../components/Lightbox'
import { Empty, Field, Loading, Pill, Tabs, Topbar } from '../../components/ui'

type UndoEntry = {
  id: number
  title: string
  toLabel: string
  candidate: Candidate
  index: number
}

function scoreKind(score: number): string {
  if (score >= 80) return 'pill-success'
  if (score >= 65) return 'pill-info'
  return 'pill-neutral'
}

export function SourcingInbox() {
  const { can } = useAuth()
  const toast = useToast()
  const openLightbox = useLightbox()
  const [sp, setSp] = useSearchParams()

  const state = (sp.get('state') || 'inbox') as CandidateState
  const category = sp.get('category') || ''
  const channel = sp.get('channel') || ''
  const batch = sp.get('batch') || ''
  const trendStage = sp.get('trend_stage') || ''

  const canEdit = can('sourcing.edit')
  const [items, setItems] = useState<Candidate[]>([])
  const [total, setTotal] = useState(0)
  const [counts, setCounts] = useState<Record<CandidateState, number>>({
    inbox: 0,
    queued: 0,
    inspiration: 0,
    dismissed: 0,
    promoted: 0,
  })
  const [batches, setBatches] = useState<string[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [imgIdx, setImgIdx] = useState(0)
  const [leaving, setLeaving] = useState<SwipeDir | null>(null)
  const [busy, setBusy] = useState(false)
  const [undoEntry, setUndoEntry] = useState<UndoEntry | null>(null)
  const undoTimerRef = useRef<number | null>(null)

  // 转正弹窗状态
  const [promCand, setPromCand] = useState<Candidate | null>(null)
  const [promPool, setPromPool] = useState<'main' | 'backup'>('main')
  const [promCat, setPromCat] = useState('')
  const [promName, setPromName] = useState('')
  const [promPrio, setPromPrio] = useState('P1 待验证')
  const [promSlot, setPromSlot] = useState('')
  const [promLoading, setPromLoading] = useState(false)

  const setFilter = (k: string, v: string) => {
    const next = new URLSearchParams(sp)
    if (v) next.set(k, v)
    else next.delete(k)
    setSp(next, { replace: true })
  }

  const load = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const resp = await listCandidates({
        state,
        category,
        channel,
        batch,
        trend_stage: trendStage,
        page: 1,
        page_size: 100,
      })
      setItems(resp.items || [])
      setTotal(resp.total || 0)
      if (resp.state_counts) setCounts(resp.state_counts)
      setBatches(resp.batches || [])
      setImgIdx(0)
    } catch (e) {
      setError(errText(e))
    } finally {
      setLoading(false)
    }
  }, [state, category, channel, batch, trendStage])

  useEffect(() => {
    if (can('sourcing.view')) load()
    else setLoading(false)
  }, [can, load])

  // 清理撤销定时器
  useEffect(() => {
    return () => {
      if (undoTimerRef.current !== null) window.clearTimeout(undoTimerRef.current)
    }
  }, [])

  // 预加载后续 2 张候选首图
  useEffect(() => {
    if (state !== 'inbox' || items.length <= 1) return
    items.slice(1, 3).forEach(c => {
      const first = c.media?.find(m => m.kind === 'source') || c.media?.[0]
      if (first?.file_path) {
        const img = new Image()
        img.src = first.file_path
      }
    })
  }, [state, items])

  const currentCand = state === 'inbox' ? items[0] || null : null
  const currentSourceMedia = useMemo(() => {
    if (!currentCand?.media?.length) return []
    const src = currentCand.media.filter(m => m.kind === 'source')
    return src.length ? src : currentCand.media
  }, [currentCand])

  const doTriage = useCallback(
    async (cand: Candidate, target: 'queued' | 'dismissed' | 'inspiration', dir?: SwipeDir) => {
      if (!canEdit || busy || leaving) return
      setBusy(true)
      if (dir) setLeaving(dir)
      const label = CANDIDATE_STATE_LABEL[target]
      if (dir) {
        await new Promise(r => window.setTimeout(r, 170))
      }
      // 乐观更新
      setItems(prev => prev.filter(x => x.id !== cand.id))
      setTotal(t => Math.max(0, t - 1))
      setCounts(prev => ({
        ...prev,
        [cand.state]: Math.max(0, (prev[cand.state] || 0) - 1),
        [target]: (prev[target] || 0) + 1,
      }))
      setImgIdx(0)
      setLeaving(null)
      setUndoEntry({ id: cand.id, title: cand.title || `#${cand.id}`, toLabel: label, candidate: cand, index: 0 })
      if (undoTimerRef.current !== null) window.clearTimeout(undoTimerRef.current)
      undoTimerRef.current = window.setTimeout(() => setUndoEntry(null), 5000)

      try {
        await triageCandidate(cand.id, { state: target })
      } catch (e) {
        toast(errText(e), 'error')
        load()
      } finally {
        setBusy(false)
      }
    },
    [canEdit, busy, leaving, toast, load],
  )

  const handleUndo = useCallback(async () => {
    if (!undoEntry || !canEdit) return
    const entry = undoEntry
    setUndoEntry(null)
    if (undoTimerRef.current !== null) {
      window.clearTimeout(undoTimerRef.current)
      undoTimerRef.current = null
    }
    try {
      await triageCandidate(entry.id, { undo: true })
      toast(`已撤销「${entry.title}」`, 'ok')
      load()
    } catch (e) {
      toast(errText(e), 'error')
      load()
    }
  }, [undoEntry, canEdit, toast, load])

  const handleMoveState = async (cand: Candidate, target: 'queued' | 'inbox' | 'dismissed' | 'inspiration') => {
    if (!canEdit) return
    try {
      await triageCandidate(cand.id, { state: target })
      toast(`已移至「${CANDIDATE_STATE_LABEL[target]}」`, 'ok')
      load()
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  // 桌面快捷键：→ 待拍立淘、← 跳过、↑ 存灵感、Z 撤销
  useEffect(() => {
    if (state !== 'inbox' || !canEdit) return
    const onKey = (e: KeyboardEvent) => {
      const el = document.activeElement
      if (el && ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName)) return
      if (promCand) return
      if ((e.key === 'z' || e.key === 'Z') && undoEntry) {
        e.preventDefault()
        handleUndo()
        return
      }
      if (!currentCand) return
      if (e.key === 'ArrowRight') {
        e.preventDefault()
        doTriage(currentCand, 'queued', 'right')
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault()
        doTriage(currentCand, 'dismissed', 'left')
      } else if (e.key === 'ArrowUp') {
        e.preventDefault()
        doTriage(currentCand, 'inspiration', 'up')
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [state, canEdit, promCand, undoEntry, currentCand, doTriage, handleUndo])

  // 转正槽位实时预览
  useEffect(() => {
    if (!promCand) return
    let alive = true
    setPromSlot('')
    promotePreview(promCand.id, promPool, promCat || promCand.category)
      .then(r => { if (alive) setPromSlot(r.next_slot) })
      .catch(() => { if (alive) setPromSlot('') })
    return () => { alive = false }
  }, [promCand, promPool, promCat])

  const openPromote = (cand: Candidate) => {
    setPromCand(cand)
    setPromPool('main')
    setPromCat(cand.category || '项链')
    setPromName(cand.title || '')
    setPromPrio('P1 待验证')
  }

  const submitPromote = async () => {
    if (!promCand) return
    setPromLoading(true)
    try {
      const res = await promoteCandidate(promCand.id, {
        pool: promPool,
        category: promCat,
        cn_name: promName.trim(),
        priority: promPrio.trim(),
      })
      toast(`已转正为 ${res.slot}`, 'ok')
      setPromCand(null)
      load()
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setPromLoading(false)
    }
  }

  if (!can('sourcing.view')) {
    return (
      <>
        <Topbar crumbs={['选品', '待审池']} />
        <div className="scroll">
          <main className="content">
            <Empty title="没有查看选品的权限" desc="请联系管理员在「账号与权限」中为你的角色勾选 sourcing.view。" />
          </main>
        </div>
      </>
    )
  }

  const tabItems = CANDIDATE_STATES.map(s => ({
    key: s.value,
    label: s.label,
    count: counts[s.value] || 0,
  }))

  const activeMedia = currentSourceMedia[Math.min(imgIdx, Math.max(0, currentSourceMedia.length - 1))]

  return (
    <>
      <Topbar crumbs={['选品', '待审池']} sub="右划待拍立淘，左划跳过，上划存灵感；快捷键 ← ↑ → / Z 撤销。">
        <Link className="btn btn-secondary" to="/sourcing/feed">
          <Sparkles />随手投喂
        </Link>
        <button type="button" className="btn btn-secondary" onClick={load}>
          <RefreshCw />刷新
        </button>
      </Topbar>

      <div className="scroll">
        <main className="content sourcing-page sc-stack">
          <div className="sc-toolbar">
            <Tabs value={state} items={tabItems} onChange={k => setFilter('state', k)} />
            <div className="sc-filter-row">
              <select className="select" value={category} onChange={e => setFilter('category', e.target.value)}>
                <option value="">全部品类</option>
                {CATEGORIES.map(c => <option key={c} value={c}>{c}</option>)}
              </select>
              <select className="select" value={channel} onChange={e => setFilter('channel', e.target.value)}>
                <option value="">全部渠道</option>
                {CHANNELS.map(c => <option key={c.value} value={c.value}>{c.label}</option>)}
              </select>
              <select className="select" value={batch} onChange={e => setFilter('batch', e.target.value)}>
                <option value="">全部批次</option>
                {batches.map(b => <option key={b} value={b}>{b}</option>)}
              </select>
              <select className="select" value={trendStage} onChange={e => setFilter('trend_stage', e.target.value)}>
                <option value="">全部阶段</option>
                <option value="EARLY_TREND">早鸟趋势</option>
                <option value="PROVEN_HOT">已验证爆款</option>
                <option value="NEW_ARRIVAL">新品初筛</option>
              </select>
            </div>
          </div>

          {error && (
            <div className="sc-error">
              <span>加载失败：{error}</span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={load}>重试</button>
            </div>
          )}

          {loading ? (
            <Loading />
          ) : state === 'inbox' ? (
            !currentCand ? (
              <div className="sc-card">
                <Empty
                  title="当前筛选没有待审款式"
                  desc="可以通过「随手投喂」补充链接，或等待本机选品脚本推送新一批候选。"
                >
                  <Link className="btn btn-primary" to="/sourcing/feed">去随手投喂</Link>
                </Empty>
              </div>
            ) : (
              <div className="sc-swipe-stage">
                <div className="sc-swipe-progress">
                  <span>剩余 {total} 款</span>
                  {currentCand.batch_date && <span>批次 {currentCand.batch_date}</span>}
                </div>

                <div className="sc-swipe-deck">
                  {items[1] && (
                    <div className="sc-swipe-underlay" aria-hidden="true">
                      {items[1].media?.[0]?.file_path && (
                        <img src={items[1].media[0].file_path} alt="" />
                      )}
                    </div>
                  )}

                  <SwipeCard
                    key={currentCand.id}
                    leaving={leaving}
                    disabled={!canEdit || busy}
                    onSwipe={dir => {
                      const map: Record<SwipeDir, 'queued' | 'dismissed' | 'inspiration'> = {
                        right: 'queued',
                        left: 'dismissed',
                        up: 'inspiration',
                      }
                      doTriage(currentCand, map[dir], dir)
                    }}
                  >
                    <div className="sc-cand-media">
                      {activeMedia ? (
                        <img
                          src={activeMedia.file_path}
                          alt={currentCand.title || '候选款'}
                          draggable={false}
                          onClick={() => openLightbox(currentSourceMedia.map(m => ({ src: m.file_path, title: currentCand.title || `候选 #${currentCand.id}` })), Math.min(imgIdx, currentSourceMedia.length - 1))}
                        />
                      ) : (
                        <div className="sc-cand-noimg">暂无图片</div>
                      )}
                      {currentSourceMedia.length > 1 && (
                        <>
                          <button
                            type="button"
                            className="sc-img-nav prev"
                            aria-label="上一张"
                            onClick={e => {
                              e.stopPropagation()
                              setImgIdx(i => (i - 1 + currentSourceMedia.length) % currentSourceMedia.length)
                            }}
                          >
                            <ChevronLeft />
                          </button>
                          <button
                            type="button"
                            className="sc-img-nav next"
                            aria-label="下一张"
                            onClick={e => {
                              e.stopPropagation()
                              setImgIdx(i => (i + 1) % currentSourceMedia.length)
                            }}
                          >
                            <ChevronRight />
                          </button>
                          <div className="sc-img-dots">
                            {currentSourceMedia.map((m, i) => (
                              <span key={m.id} className={i === imgIdx ? 'active' : ''} />
                            ))}
                          </div>
                        </>
                      )}
                      <div className="sc-item-badges-tl">
                        <Pill kind={CHANNEL_PILL[currentCand.channel] || 'pill-neutral'} dot={false}>
                          {CHANNEL_LABEL[currentCand.channel] || currentCand.platform || '未知'}
                        </Pill>
                        {currentCand.category && <Pill kind="pill-neutral" dot={false}>{currentCand.category}</Pill>}
                      </div>
                      <div className="sc-cand-score-badge">
                        <Pill kind={scoreKind(currentCand.cjk_fit_score)} dot={false}>
                          CJK {Math.round(currentCand.cjk_fit_score)}
                        </Pill>
                      </div>
                    </div>

                    <div className="sc-cand-body">
                      <div className="sc-cand-title-row">
                        <h3 className="sc-cand-title">{currentCand.title || `候选 #${currentCand.id}`}</h3>
                        {currentCand.price_hint != null && (
                          <span className="sc-cand-price mono">¥{currentCand.price_hint}</span>
                        )}
                      </div>

                      <div className="sc-row">
                        {currentCand.cjk_style_tag && (
                          <Pill kind="pill-purple" dot={false}>{currentCand.cjk_style_tag}</Pill>
                        )}
                        {currentCand.craft_grade && CRAFT_GRADES[currentCand.craft_grade] && (
                          <Pill kind={CRAFT_GRADES[currentCand.craft_grade].kind} dot={false}>
                            {CRAFT_GRADES[currentCand.craft_grade].label}
                          </Pill>
                        )}
                        {currentCand.trend_stage && TREND_STAGES[currentCand.trend_stage] && (
                          <Pill kind={TREND_STAGES[currentCand.trend_stage].kind} dot={false}>
                            {TREND_STAGES[currentCand.trend_stage].label}
                            {currentCand.recheck_due_on ? ` · 复查 ${currentCand.recheck_due_on}` : ''}
                          </Pill>
                        )}
                      </div>

                      {currentCand.adapt_note && (
                        <div className="sc-adapt-box">
                          <strong>平替/改款建议：</strong>{currentCand.adapt_note}
                        </div>
                      )}

                      {currentCand.cjk_fit_detail && (
                        <>
                          {'photo_cleanliness' in currentCand.cjk_fit_detail && (
                            <div className="sc-row">
                              <Pill
                                kind={
                                  currentCand.cjk_fit_detail.photo_cleanliness === true ||
                                  String(currentCand.cjk_fit_detail.photo_cleanliness).toLowerCase() === 'pass'
                                    ? 'pill-success'
                                    : 'pill-warning'
                                }
                                dot={false}
                              >
                                图片净度：{
                                  currentCand.cjk_fit_detail.photo_cleanliness === true ||
                                  String(currentCand.cjk_fit_detail.photo_cleanliness).toLowerCase() === 'pass'
                                    ? '通过'
                                    : '待核'
                                }
                              </Pill>
                            </div>
                          )}
                          <div className="sc-dim-grid">
                            {(() => {
                              const detail = currentCand.cjk_fit_detail || {}
                              const stdRows = CJK_DIM_LABELS.filter(d => d.key in detail && typeof detail[d.key] === 'number')
                              if (stdRows.length > 0) {
                                return stdRows.map(dim => {
                                  const raw = Number(detail[dim.key] ?? 0)
                                  const pct = Math.max(0, Math.min(100, (raw / dim.max) * 100))
                                  return (
                                    <div key={dim.key} className="sc-dim-row">
                                      <span className="sc-dim-lbl">{dim.label}</span>
                                      <div className="sc-dim-track">
                                        <div className="sc-dim-fill" style={{ width: `${pct}%` }} />
                                      </div>
                                      <span className="sc-dim-val mono">{raw}/{dim.max}</span>
                                    </div>
                                  )
                                })
                              }
                              return Object.entries(detail)
                                .filter(([, v]) => typeof v === 'number')
                                .map(([k, v]) => {
                                  const raw = Number(v)
                                  const pct = Math.max(0, Math.min(100, (raw / 25) * 100))
                                  return (
                                    <div key={k} className="sc-dim-row">
                                      <span className="sc-dim-lbl">{k}</span>
                                      <div className="sc-dim-track">
                                        <div className="sc-dim-fill" style={{ width: `${pct}%` }} />
                                      </div>
                                      <span className="sc-dim-val mono">{raw}</span>
                                    </div>
                                  )
                                })
                            })()}
                          </div>
                        </>
                      )}

                      <div className="sc-cand-foot">
                        {currentCand.source_url ? (
                          <a href={currentCand.source_url} target="_blank" rel="noreferrer" className="sc-ext-link">
                            <ExternalLink />打开来源链接
                          </a>
                        ) : <span className="sc-sub">无原链</span>}
                        {currentCand.xhs_metrics && (
                          <span className="sc-sub">
                            赞 {currentCand.xhs_metrics.likes ?? '-'} · 藏 {currentCand.xhs_metrics.collects ?? '-'} · 评 {currentCand.xhs_metrics.comments ?? '-'}
                          </span>
                        )}
                      </div>
                    </div>
                  </SwipeCard>
                </div>

                {canEdit && (
                  <div className="sc-swipe-actions">
                    <button
                      type="button"
                      className="sc-act-btn skip"
                      disabled={busy || !!leaving}
                      onClick={() => doTriage(currentCand, 'dismissed', 'left')}
                    >
                      <X />
                      <span>跳过</span>
                    </button>
                    <button
                      type="button"
                      className="sc-act-btn insp"
                      disabled={busy || !!leaving}
                      onClick={() => doTriage(currentCand, 'inspiration', 'up')}
                    >
                      <Bookmark />
                      <span>灵感</span>
                    </button>
                    <button
                      type="button"
                      className="sc-act-btn queue"
                      disabled={busy || !!leaving}
                      onClick={() => doTriage(currentCand, 'queued', 'right')}
                    >
                      <Check />
                      <span>待拍立淘</span>
                    </button>
                  </div>
                )}
              </div>
            )
          ) : items.length === 0 ? (
            <div className="sc-card">
              <Empty title={`「${CANDIDATE_STATE_LABEL[state]}」暂无候选`} desc="可切换筛选条件或回到待审池划卡。" />
            </div>
          ) : (
            <div className="sc-cand-list-grid">
              {items.map(c => {
                const cover = c.media?.find(m => m.kind === 'source') || c.media?.[0]
                const shots = c.media?.filter(m => m.kind === 'rx_png' || m.kind === 'zh_png') || []
                const pao = PAILITAO_STATUS_MAP[c.pailitao_status] || PAILITAO_STATUS_MAP.none
                return (
                  <article key={c.id} className="sc-cand-list-card">
                    <div
                      className="sc-cand-list-thumb"
                      onClick={() => cover && openLightbox(c.media.map(m => ({ src: m.file_path, title: c.title || `候选 #${c.id}` })), 0)}
                    >
                      {cover ? <img src={cover.file_path} alt={c.title} /> : <span className="sc-sub">无图</span>}
                    </div>
                    <div className="sc-cand-list-main">
                      <div className="sc-row">
                        <Pill kind={CHANNEL_PILL[c.channel] || 'pill-neutral'} dot={false}>
                          {CHANNEL_LABEL[c.channel] || c.platform || '未知'}
                        </Pill>
                        {c.category && <Pill kind="pill-neutral" dot={false}>{c.category}</Pill>}
                        <Pill kind={scoreKind(c.cjk_fit_score)} dot={false}>CJK {Math.round(c.cjk_fit_score)}</Pill>
                        {state === 'queued' && <Pill kind={pao.kind} dot={false}>{pao.label}</Pill>}
                        {c.promoted_slot && <Pill kind="pill-success" dot={false}>槽位 {c.promoted_slot}</Pill>}
                        {c.trend_stage === 'EARLY_TREND' && (
                          <Pill kind="pill-warning" dot={false}>
                            早鸟{c.recheck_due_on ? ` · ${c.recheck_due_on}` : ''}
                          </Pill>
                        )}
                      </div>

                      <div className="sc-cand-list-title">{c.title || `候选 #${c.id}`}</div>
                      {c.adapt_note && <div className="sc-sub">{c.adapt_note}</div>}

                      {c.pailitao_result && (
                        <div className="sc-pao-summary">
                          {c.pailitao_result.opportunity_code ? `机会 ${String(c.pailitao_result.opportunity_code)} · ` : ''}
                          {c.pailitao_result.match_level ? `${String(c.pailitao_result.match_level)} · ` : ''}
                          {c.pailitao_result.rexiao_min_price ? `热销最低 ¥${String(c.pailitao_result.rexiao_min_price)} · ` : ''}
                          {c.pailitao_result.evidence_summary ? String(c.pailitao_result.evidence_summary) : ''}
                          {shots.length > 0 && (
                            <button
                              type="button"
                              className="sc-inline-link"
                              onClick={() => openLightbox(shots.map(s => ({ src: s.file_path, title: s.kind === 'rx_png' ? '拍立淘热销截图' : '拍立淘综合截图' })), 0)}
                            >
                              看截图（{shots.length}）
                            </button>
                          )}
                        </div>
                      )}

                      <div className="sc-row" style={{ marginTop: 'auto', paddingTop: 6 }}>
                        {c.source_url && (
                          <a href={c.source_url} target="_blank" rel="noreferrer" className="btn btn-ghost btn-sm">
                            <ExternalLink />原链
                          </a>
                        )}
                        {state === 'promoted' && c.promoted_item_id && (
                          <Link className="btn btn-secondary btn-sm" to={`/sourcing/items/${c.promoted_item_id}`}>
                            查看在选款 <ArrowRight />
                          </Link>
                        )}
                        {canEdit && state !== 'promoted' && (
                          <>
                            <button type="button" className="btn btn-primary btn-sm" onClick={() => openPromote(c)}>
                              转正入库
                            </button>
                            {state !== 'queued' && (
                              <button type="button" className="btn btn-secondary btn-sm" onClick={() => handleMoveState(c, 'queued')}>
                                待拍立淘
                              </button>
                            )}
                            <button type="button" className="btn btn-ghost btn-sm" onClick={() => handleMoveState(c, 'inbox')}>
                              <RotateCcw />退回待审
                            </button>
                          </>
                        )}
                      </div>
                    </div>
                  </article>
                )
              })}
            </div>
          )}
        </main>
      </div>

      {undoEntry && (
        <div className="sc-undo-toast" role="status">
          <span>「{undoEntry.title}」已标记为{undoEntry.toLabel}</span>
          <button type="button" className="btn btn-secondary btn-sm" onClick={handleUndo}>
            <Undo2 />撤销
          </button>
        </div>
      )}

      {promCand && (
        <div className="sc-sheet-mask" onClick={() => setPromCand(null)}>
          <div className="sc-sheet" onClick={e => e.stopPropagation()}>
            <div className="sc-sheet-head">
              <strong>转正入库</strong>
              <button type="button" className="btn btn-ghost btn-icon btn-sm" onClick={() => setPromCand(null)}>
                <X />
              </button>
            </div>
            <div className="sc-sheet-body">
              <div className="sc-slot-preview">
                <span>将分配槽位：</span>
                <span className="sc-slot-chip">{promSlot || '计算中…'}</span>
              </div>
              <Field label="入池">
                <div className="sc-status-seg">
                  <button type="button" className={promPool === 'main' ? 'active' : ''} onClick={() => setPromPool('main')}>
                    主推款
                  </button>
                  <button type="button" className={promPool === 'backup' ? 'active' : ''} onClick={() => setPromPool('backup')}>
                    替补款
                  </button>
                </div>
              </Field>
              <Field label="品类">
                <select className="select" value={promCat} onChange={e => setPromCat(e.target.value)}>
                  {CATEGORIES.map(cat => <option key={cat} value={cat}>{cat}</option>)}
                </select>
              </Field>
              <Field label="款名">
                <input className="input" value={promName} onChange={e => setPromName(e.target.value)} />
              </Field>
              <Field label="优先级">
                <input className="input" value={promPrio} onChange={e => setPromPrio(e.target.value)} placeholder="如 P0 必拿 / P1 待验证" />
              </Field>
              <span className="sc-sub">
                转正后将把来源图复制为 <code>prototype</code>、拍立淘截图复制为 <code>rx_png / zh_png</code>；仅主图会按白名单对商家端可见。
              </span>
            </div>
            <div className="sc-sheet-foot">
              <button type="button" className="btn btn-secondary" onClick={() => setPromCand(null)}>取消</button>
              <button
                type="button"
                className="btn btn-primary"
                disabled={promLoading || !promSlot}
                onClick={() => {
                  submitPromote().then(() => {
                    // 保留列表；若想跳转可从已转正页进入
                  })
                }}
              >
                {promLoading ? '转正中…' : `确认转正（${promSlot || '…'}）`}
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  )
}
