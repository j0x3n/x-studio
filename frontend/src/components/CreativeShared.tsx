import { useEffect, useRef, useState } from 'react'
import { Check, RefreshCw, Ban, Type, AlertTriangle } from 'lucide-react'
import { Pill } from './ui'
import { useLightbox } from './Lightbox'
import { useToast, errText } from '../lib/toast'
import { CHECK_NAME, HERO_COPY_LABELS, MODE, WEAR, PACKAGING_DISPLAY_KEY, creativeApi, criticalFail, itemName, itemState, minScore, type CreativeItem, type Review, type Verdict } from '../lib/creative'

// 一张生成图的缩略卡：位置、版本、结论、分数，点开看详情
export function ItemCard({ it, onOpen, active, idle }: { it: CreativeItem; onOpen: () => void; active?: boolean; idle?: boolean }) {
  const st = itemState(it)
  const score = minScore(it)
  const packagingDisplay = it.template_key === PACKAGING_DISPLAY_KEY
  const mainVisual = it.template_snapshot?.main_visual
  return (
    <button type="button" className={'cr-card' + (active ? ' active' : '') + (it.superseded ? ' old' : '')} onClick={onOpen}>
      <div className="cr-img">
        {it.output_url ? <img src={it.output_url} alt="" loading="lazy" /> : <span className="t4 fs-12">{it.error ? (it.route_reasons.includes('缺少素材，未生成') ? '缺素材，未生成' : '生成失败') : idle ? '未生成' : '生成中…'}</span>}
        {it.variant && <span className="cr-variant">{it.variant}</span>}
        {criticalFail(it) && <span className="cr-flag" title="参数文字比对没过，改字前不能导出"><AlertTriangle />字不对</span>}
      </div>
      <div className="cr-meta">
        <span className="cell-title">{itemName(it)}{it.seq > 1 ? ` · ${it.seq}` : ''}</span>
        <span className="grow" />
        {score !== null && <span className={'mono fs-12 ' + (score >= 90 ? 't2' : score >= 60 ? 'cr-mid' : 'cr-low')}>{score}</span>}
      </div>
      <div className="cr-meta"><Pill kind={st.pill}>{st.label}</Pill>{(mainVisual?.demo || it.template_snapshot?.native_detail?.demo) && <Pill kind="pill-warning" dot={false}>示例</Pill>}{mainVisual?.reuse_item_id ? <span className="t3 fs-12">复用首图</span> : it.template_snapshot?.inferred && !packagingDisplay && <span className="t3 fs-12">AI 示意</span>}{it.attempt > 1 && <span className="t4 fs-12">第 {it.attempt} 次</span>}</div>
    </button>
  )
}

// 原图和生成图左右对比；生成图上框出复核找到的问题
export function CompareView({ it }: { it: CreativeItem }) {
  const lightbox = useLightbox()
  const [show, setShow] = useState(true)
  const [raw, setRaw] = useState(false)
  const composed = !!it.image_url && it.product_mode !== 'none'
  const output = composed && raw ? it.image_url : it.output_url
  const issues = [...(it.review_a?.issues || []), ...(it.review_b?.issues || [])]
  const src = it.source_urls || []
  return (
    <div className="cr-compare">
      <figure>
        <figcaption>原图{src.length > 1 ? ` · ${src.length} 张` : ''}</figcaption>
        {src.length ? <div className="cr-srcs">{src.map((u, i) => <button key={i} type="button" className="zoomable" onClick={() => lightbox(src.map(s => ({ src: s, title: '原图', download: '' })), i)}><img src={u} alt="" /></button>)}</div>
          : <div className="cr-none t4 fs-12">{it.product_mode === 'none' ? '这一屏不放商品' : '没有原图'}</div>}
      </figure>
      <figure>
        <figcaption className="row between">{composed ? <div className="segmented"><button type="button" className={!raw ? 'active' : ''} onClick={() => setRaw(false)}>排版成品</button><button type="button" className={raw ? 'active' : ''} onClick={() => setRaw(true)}>无字图</button></div> : '生成图'}{issues.length > 0 && (!composed || raw) && <label className="row fs-12 t3"><input type="checkbox" className="check" checked={show} onChange={e => setShow(e.target.checked)} />框出问题</label>}</figcaption>
        <div className="cr-out">
          {output ? <img src={output} alt="" onClick={() => lightbox([{ src: output, title: itemName(it), download: '' }], 0)} /> : <div className="cr-none t4 fs-12">{it.error || '还没有生成'}</div>}
          {show && (!composed || raw) && issues.map((x, i) => (
            <span key={i} className="cr-box" style={{ left: `${x.box[0] * 100}%`, top: `${x.box[1] * 100}%`, width: `${x.box[2] * 100}%`, height: `${x.box[3] * 100}%` }}><em>{i + 1}</em></span>
          ))}
        </div>
      </figure>
    </div>
  )
}

const CHECK_PILL: Record<string, [string, string]> = { pass: ['pill-success', '通过'], fail: ['pill-danger', '不通过'], unsure: ['pill-warning', '不确定'], na: ['pill-neutral', '不适用'] }
const cell = (v?: string) => { const [k, l] = CHECK_PILL[v || ''] || ['pill-neutral', '—']; return <Pill kind={k} dot={false}>{l}</Pill> }

// 两次 AI 复核、硬检查和分流原因
export function ReviewDetail({ it }: { it: CreativeItem }) {
  const a = it.review_a, b = it.review_b
  const issues = [...(a?.issues || []), ...(b?.issues || [])]
  const h = it.hard
  const hero = it.template_snapshot?.hero_design
  const demo = it.template_snapshot?.main_visual?.demo || it.template_snapshot?.native_detail?.demo
  const brandPlan = it.template_snapshot?.brand_plan
  const visibleColors = hero?.visible_colors?.join('、')
  return (
    <div className="stack" style={{ gap: 12 }}>
      <div className="fs-12 t3 inline">
        <span>{it.template_key === 'detail_variants' ? '逐规格实拍对照' : MODE[it.product_mode]}</span>{it.wear_type && <><span className="sep" />{WEAR[it.wear_type]}</>}{it.model && <><span className="sep" /><span className="mono" title={it.model_returned ? `AI 返回 ${it.model_returned}` : undefined}>{it.model.replace(/^gpt-image-[\d.]+-/, '')}</span></>}
        <span className="sep" /><span className="mono">{it.template_key} v{it.template_version}</span><span className="sep" />第 {it.attempt} 次生成
      </div>
      {it.route_reasons.length > 0 && <div className="inline">{it.route_reasons.map(r => <span key={r} className="tag tag-blue">{r}</span>)}</div>}
      {demo && <div className="inline"><Pill kind="pill-warning" dot={false}>示例资料待确认</Pill></div>}
      {it.error && <div className="cr-warn">{it.error}</div>}
      {!!it.template_snapshot?.detail_layout?.copy_blocks?.length && <div className="fs-12 t3">公共文案快照：{it.template_snapshot.detail_layout.copy_blocks.map(b => `${b.name} v${b.version}`).join('；')}</div>}
      {hero && <div className="fs-12 t3" style={{ overflowWrap: 'anywhere' }}>
        {hero.display === 'single' ? <>首图要求 · 仅展示主推色{visibleColors ? `（${visibleColors}）` : ''}。</>
          : hero.display === 'all' ? <>首图要求 · {visibleColors ? `${visibleColors}按原图相对尺寸展示。` : '按原图展示商品尺寸和款式。'}</>
            : <>历史构图 · {hero.primary_color || '已确认颜色'}一对为主体{hero.colors.length > 1 ? '，其余颜色为辅助小图。' : '。'}</>}
      </div>}
      {brandPlan?.direction && <div className="stack fs-12 t3" style={{ gap: 4, overflowWrap: 'anywhere' }}>
        {brandPlan.style?.name && <strong>品牌风格 · {brandPlan.style.name}</strong>}
        <span>{brandPlan.direction.composition}</span>
        <span>{[brandPlan.direction.scene, brandPlan.direction.surface, brandPlan.direction.prop].filter(Boolean).join(' · ')}</span>
      </div>}
      {h?.layout && it.product_mode === 'none' ? <div className="fs-12 t3">{it.template_key === 'detail_variants' ? '使用已锁定的各规格实拍与名称排版；同画框不代表实物等大，请人工核对颜色和款式。' : '纯文字屏由程序排版，检查文字完整性与画布范围，未调用 AI 复核。'}</div> : !a && !b ? <div className="fs-12 t3">还没有 AI 复核结果</div> : <table className="table cr-checks">
        <thead><tr><th>检查</th><th>第 1 次</th><th>第 2 次（换顺序）</th></tr></thead>
        <tbody>
          {Object.keys(CHECK_NAME).map(k => <tr key={k}><td>{CHECK_NAME[k]}</td><td>{cell(a?.checks[k as keyof Review['checks']])}</td><td>{cell(b?.checks[k as keyof Review['checks']])}</td></tr>)}
          <tr><td>总分</td><td className="mono">{a?.score ?? '—'}</td><td className="mono">{b?.score ?? '—'}</td></tr>
          {(a?.size_mm.length || b?.size_mm.length) ? <tr><td>估算尺寸</td><td className="mono">{a?.size_mm.join(' / ') || '—'} mm</td><td className="mono">{b?.size_mm.join(' / ') || '—'} mm</td></tr> : null}
        </tbody>
      </table>}
      {issues.length > 0 && <ol className="cr-issues">{issues.map((x, i) => <li key={i}><span className="tag tag-gray">{CHECK_NAME[x.check] || x.check}</span>{x.reason}</li>)}</ol>}
      {!!h?.warnings?.length && <div className="inline fs-12">
        <Pill kind="pill-warning" dot={false}>词语警告</Pill>
        <span className="t3" style={{ overflowWrap: 'anywhere' }}>{h.warnings.join('、')} · {it.human === 'pass' ? '已人工确认' : '待人工核对'}</span>
      </div>}
      {h && (
        <div className="stack" style={{ gap: 6 }}>
          <div className="sub-title">程序硬检查</div>
          <div className="inline fs-12">
            {h.layout?.mobile_min_font && <span>手机文字 <Pill kind="pill-success" dot={false}>180px 缩略图 · {h.layout.mobile_min_font.toFixed(1)}px</Pill></span>}
            {h.layout && <span>文字排版 <Pill kind={h.layout.pass ? 'pill-success' : 'pill-danger'} dot={false}>{h.layout.name} · {h.layout.pass ? '完整' : '待处理'}</Pill></span>}
            {h.cutout && <span title="抠图识别出的商品区域占实拍画面的比例">抠图 <Pill kind={h.cutout.mode === 'rembg' ? 'pill-neutral' : 'pill-warning'} dot={false}>{h.cutout.code} · {h.cutout.mode === 'rembg' ? 'rembg' : '兜底算法'} · {Math.round(h.cutout.coverage * 100)}%</Pill></span>}
            {h.scene_plate && <span>定场图 <Pill kind={h.scene_plate.applied ? 'pill-success' : 'pill-neutral'} dot={false}>{h.scene_plate.applied ? '已复用' : '未复用'}</Pill></span>}
            {h.pixel && <span>{h.scene_plate?.applied ? '场景背景' : '像素锁定'}{h.pixel.pass ? <Pill kind="pill-success" dot={false}>差异 {h.pixel.max_diff}</Pill> : <Pill kind="pill-danger" dot={false}>差异 {h.pixel.max_diff}</Pill>}</span>}
            {h.format && <span>尺寸格式 {h.format.pass ? <Pill kind="pill-success" dot={false}>通过</Pill> : <Pill kind="pill-danger" dot={false}>不对</Pill>}</span>}
            {(h.banned || []).length > 0 && <span>违禁词 <Pill kind="pill-danger" dot={false}>{h.banned!.join('、')}</Pill></span>}
          </div>
          {h.scene_plate?.reason && <div className="fs-12 t3">{h.scene_plate.reason}</div>}
          {h.error && <div className="cr-warn">硬检查出错：{h.error}</div>}
        </div>
      )}
    </div>
  )
}

// 图上的字：应写 / 读出 / 结果，可以直接改字
export function TextRows({ it, canEdit, onDone }: { it: CreativeItem; canEdit: boolean; onDone: () => void }) {
  const toast = useToast()
  const [edit, setEdit] = useState<string | null>(null)
  const [val, setVal] = useState('')
  const [busy, setBusy] = useState(false)
  const rows = it.texts.map(t => ({ ...t, r: it.hard?.text?.find(x => x.key === t.key) }))
  const hero = it.template_snapshot?.hero_design
  const nativeGroup = it.template_snapshot?.main_visual || it.template_snapshot?.native_detail || it.template_snapshot?.brand_plan
  const marketingHero = hero?.version === 4
  const editable = canEdit && !it.superseded && it.template_key !== PACKAGING_DISPLAY_KEY && !marketingHero && hero?.version !== 5 && !hero?.brand && !nativeGroup
  if (!rows.length) return null
  const save = async (key: string) => {
    setBusy(true)
    try { await creativeApi.retext(it.id, key, val.trim()); toast(it.hard?.layout ? '已开始重新排字，不调用 AI；完成后请核对成品' : '已开始改字，改完会重新核对', 'ok'); setEdit(null); onDone() } catch (e) { toast(errText(e), 'error') } finally { setBusy(false) }
  }
  return (
    <div className="stack" style={{ gap: 6 }}>
      <div className="sub-title">{marketingHero || nativeGroup ? '文字核对' : it.hard?.layout ? editable ? '文字排版（可直接修改）' : '文字排版' : '图上的字'}</div>
      {rows.map(t => (
        <div key={t.key} className="cr-text">
          <div className="grow stack" style={{ gap: 2, minWidth: 0 }}>
            <div className="inline">{!nativeGroup && <span className={marketingHero ? 'fs-12 t3' : 'mono fs-12 t3'}>{marketingHero ? HERO_COPY_LABELS[t.key] || t.key : t.key}</span>}{!marketingHero && !nativeGroup && (t.critical || t.r?.critical) && <span className="tag tag-red">参数</span>}
              {t.r ? (t.r.pass ? <Pill kind="pill-success" dot={false}>一致</Pill> : t.r.warn ? <Pill kind="pill-warning" dot={false}>不一致（装饰字）</Pill> : <Pill kind="pill-danger" dot={false}>不一致，不能导出</Pill>) : <Pill kind="pill-neutral" dot={false}>未核对</Pill>}
            </div>
            <div className="fs-13">应写：{t.text}</div>
            {t.r && !t.r.pass && <div className="fs-12 t3">图上：{t.r.found || '（没读到）'}</div>}
            {edit === t.key && (
              <div className="row" style={{ gap: 6 }}>
                {it.hard?.layout ? <textarea className="input grow" rows={4} autoFocus value={val} onChange={e => setVal(e.target.value)} onKeyDown={e => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && val.trim()) save(t.key); if (e.key === 'Escape') setEdit(null) }} /> : <input className="input" autoFocus value={val} onChange={e => setVal(e.target.value)} onKeyDown={e => { if (e.key === 'Enter' && val.trim()) save(t.key); if (e.key === 'Escape') setEdit(null) }} />}
                <button className="btn btn-primary btn-sm" disabled={busy || !val.trim()} onClick={() => save(t.key)}>改</button>
                <button className="btn btn-ghost btn-sm" onClick={() => setEdit(null)}>取消</button>
              </div>
            )}
          </div>
          {editable && edit !== t.key && <button className="btn btn-ghost btn-sm" onClick={() => { setEdit(t.key); setVal(t.text) }}><Type />改字</button>}
        </div>
      ))}
    </div>
  )
}

// 人工判断：通过 / 重画（必须写原因）/ 弃用。hotkeys 开着时键盘 1、2、3（焦点在输入框里不算）
export function JudgeBar({ it, onDone, hotkeys }: { it: CreativeItem; onDone: () => void; hotkeys?: boolean }) {
  const toast = useToast()
  const noteRef = useRef<HTMLInputElement>(null)
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)
  const keyRef = useRef<(e: KeyboardEvent) => void>(() => {})
  keyRef.current = e => {
    const el = e.target as HTMLElement
    if (busy || e.ctrlKey || e.metaKey || e.altKey || /INPUT|TEXTAREA|SELECT/.test(el.tagName) || el.isContentEditable) return
    const v = ({ '1': 'pass', '2': 'redraw', '3': 'discard' } as Record<string, Verdict>)[e.key]
    if (v) { e.preventDefault(); judge(v) }
  }
  useEffect(() => {
    if (!hotkeys) return
    const h = (e: KeyboardEvent) => keyRef.current(e)
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [hotkeys])
  const judge = async (v: Verdict) => {
    if (v === 'redraw' && !note.trim()) { toast('写一句为什么要重画', 'error'); noteRef?.current?.focus(); return }
    if (v === 'pass' && criticalFail(it)) { toast('参数文字没核对通过，先改字再通过', 'error'); return }
    setBusy(true)
    try { await creativeApi.judge(it.id, v, note.trim()); setNote(''); onDone() } catch (e) { toast(errText(e), 'error') } finally { setBusy(false) }
  }
  return (
    <div className="stack" style={{ gap: 8 }}>
      <input ref={noteRef} className="input" placeholder="备注；要求重画时写清楚哪里不对" value={note} onChange={e => setNote(e.target.value)} />
      <div className="row" style={{ gap: 8 }}>
        <button className="btn btn-primary grow" disabled={busy} onClick={() => judge('pass')}><Check />通过<span className="kbd">1</span></button>
        <button className="btn btn-secondary grow" disabled={busy} onClick={() => judge('redraw')}><RefreshCw />重画<span className="kbd">2</span></button>
        <button className="btn btn-secondary grow" disabled={busy} onClick={() => judge('discard')}><Ban />弃用<span className="kbd">3</span></button>
      </div>
    </div>
  )
}
