import { useCallback, useEffect, useRef, useState } from 'react'
import { Check, Loader2, Sparkles } from 'lucide-react'
import { api } from '../lib/api'
import { useAuth } from '../lib/auth'
import { useToast, errText } from '../lib/toast'
import { fmtDate } from '../lib/format'
import type { Product } from '../lib/types'
import type { TitleSuggestion } from './TitleSuggest'
import { Pill } from './ui'

// 只由一次真实上传触发，刷新、切换标签和 AI 分槽位完成都不会重复调用。
export function ProductTitles({ product, visible, uploadToken, onChange }: {
  product: Product; visible: boolean; uploadToken: number; onChange: () => void
}) {
  const { me, can } = useAuth()
  const toast = useToast()
  const [selected, setSelected] = useState(0)
  const listingId = product.listings.some(l => l.id === selected) ? selected : product.listings[0]?.id || 0
  const [auto, setAuto] = useState(true)
  const [results, setResults] = useState<Record<number, TitleSuggestion>>({})
  const [busy, setBusy] = useState(false)
  const [applying, setApplying] = useState(false)
  const [pick, setPick] = useState(-1)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const handledUpload = useRef(uploadToken)
  const request = useRef(0)
  const controller = useRef<AbortController | null>(null)
  const data = results[listingId]
  const editable = can('copy.edit')
  const run = useCallback(async () => {
    if (!listingId || !editable) return
    controller.current?.abort()
    const abort = new AbortController()
    controller.current = abort
    const version = ++request.current
    setBusy(true); setPick(-1); setError('')
    try {
      const result = await api<TitleSuggestion>(`/api/listings/${listingId}/titles/suggest`, { body: { note: note.trim() }, signal: abort.signal })
      if (version === request.current) setResults(old => ({ ...old, [listingId]: result }))
    } catch (e) {
      if (!abort.signal.aborted && version === request.current) setError(errText(e))
    } finally { if (version === request.current) setBusy(false) }
  }, [listingId, editable, note])
  useEffect(() => {
    if (handledUpload.current === uploadToken) return
    handledUpload.current = uploadToken
    if (auto) run()
  }, [uploadToken, auto, run])
  useEffect(() => () => { controller.current?.abort() }, [])

  const apply = async () => {
    const idea = data?.titles[pick]
    if (!idea) return
    setApplying(true)
    try {
      await api(`/api/listings/${listingId}/titles/apply`, { body: { title: idea.title, reason: '商品原图标题建议' } })
      setResults(old => { const next = { ...old }; delete next[listingId]; return next })
      setPick(-1); toast('已应用到这个店铺的上架标题', 'ok'); onChange()
    } catch (e) { toast(errText(e), 'error') } finally { setApplying(false) }
  }
  if (!editable) return null
  const current = product.listings.find(l => l.id === listingId)?.meta?.title
  const chosen = data?.titles[pick]
  const blocked = !chosen || chosen.over_limit || chosen.compliance.some(c => c.level === 'error') || !data?.change_allowed
  const shopName = (id: number) => me?.shops.find(s => s.id === id)?.name || `店铺 ${id}`

  return <section className="panel product-titles" hidden={!visible} aria-label="商品标题建议">
    <div className="panel-head">
      <div className="titles"><div className="panel-title">上架标题</div><div className="panel-sub">上传原图后给 3 个候选，选中后再应用</div></div>
      {product.listings.length > 1 && <select className="input" aria-label="标题对应店铺" value={listingId} disabled={busy || applying} onChange={e => { setSelected(Number(e.target.value)); setPick(-1); setError('') }}>{product.listings.map(l => <option key={l.id} value={l.id}>{shopName(l.shop_id)}</option>)}</select>}
      <label className="inline fs-12 t3"><input className="check" type="checkbox" checked={auto} onChange={e => setAuto(e.target.checked)} />上传后自动建议</label>
      <button className="btn btn-secondary btn-sm" disabled={!listingId || busy || applying} onClick={run}>{busy ? <Loader2 className="spin" /> : <Sparkles />}{busy ? '正在写标题…' : data ? '再给 3 个' : '生成 3 个标题'}</button>
    </div>
    <div className="panel-pad stack" style={{ gap: 8 }}>
      {!listingId ? <div className="fs-12 t3">先在「店铺版本」里加入一个店铺，标题会按对应店铺的语言生成。</div> : <>
        <div className="fs-12 t3">{shopName(product.listings.find(l => l.id === listingId)!.shop_id)} · 当前标题：{typeof current === 'string' && current ? current : '尚未设置'}</div>
        <input className="input" aria-label="标题补充要求" maxLength={200} value={note} disabled={busy || applying} onChange={e => setNote(e.target.value)} placeholder="补充要求（可选）；目标款、颜色和已知事实请先保存到下方出图依据" />
        {error && <div className="status-note" role="alert">标题建议未完成：{error}。可点「生成 3 个标题」重试。</div>}
        {busy && <div className="inline fs-12 t3" role="status"><Loader2 className="spin" size={14} />正在结合原图和已保存资料写标题…</div>}
        {data && !busy && <>
          <div className="fs-12 t3">参考 {data.inputs.photos || 0} 张原图{data.inputs.keywords ? `、${data.inputs.keywords} 个关键词` : '；暂无关键词数据，按商品资料建议'}。材质、尺寸以已确认资料为准。</div>
          <div className="product-title-grid">{data.titles.map((idea, i) => <button type="button" key={i} className={'ts-card' + (pick === i ? ' active' : '')} disabled={applying} aria-pressed={pick === i} onClick={() => setPick(i)}>
            <div className="ts-head"><span className="mono t4">{i + 1}</span>{idea.focus && <Pill kind="pill-neutral" dot={false}>{idea.focus}</Pill>}<span className="grow" /><span className={'mono fs-12 ' + (idea.over_limit ? 'ts-bad' : 't3')}>{idea.chars}/60</span></div>
            <div className="ts-title">{idea.title}</div>
            {idea.note && <div className="fs-12 t3">{idea.note}</div>}
            {idea.compliance.map((c, n) => <span key={n} className={c.level === 'error' ? 'ts-bad fs-12' : 'ts-warn fs-12'}>{c.msg}</span>)}
          </button>)}</div>
          {!data.change_allowed && <div className="fs-12 t3">当前标题仍在修改间隔内，可在 {fmtDate(data.next_change_at, true)} 后应用。</div>}
          <div className="row" style={{ justifyContent: 'flex-end' }}><button className="btn btn-primary btn-sm" disabled={blocked || applying} onClick={apply}>{applying ? <Loader2 className="spin" /> : <Check />}使用选中的标题</button></div>
        </>}
      </>}
    </div>
  </section>
}
