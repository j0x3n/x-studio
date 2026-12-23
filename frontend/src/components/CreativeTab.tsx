import { useCallback, useEffect, useState } from 'react'
import { Sparkles, Download, Eye, Play, Plus, Trash2, RefreshCw, Star, History, Smartphone, Square } from 'lucide-react'
import { useAuth } from '../lib/auth'
import { useToast, errText } from '../lib/toast'
import { ApiError } from '../lib/api'
import type { Asset, Product } from '../lib/types'
import { CreativeScenePicker } from './CreativeScenePicker'
import { ListingPreview } from './ListingPreview'
import { HeroLayoutPanel } from './HeroLayoutPanel'
import { Pill, Loading, Empty, Drawer, Field } from './ui'
import { ItemCard, CompareView, ReviewDetail, TextRows, JudgeBar } from './CreativeShared'
import '../styles/creative.css'
import { DETAIL_SLOTS, HERO_CONCEPTS, HERO_LAYOUT, HERO_STYLE, MAIN_SLOTS, SET_STATUS, creativeApi, itemName, itemOk, mockOn, preflightMissing, compareDetailItems, type CreativeItem, type CreativeSet, type HeroConcept, type HeroLayout, type PreflightMissing, type SetParams } from '../lib/creative'

// 商品详情「AI 出图」：每个店铺版本一套或多套 AI 主图和详情页，逐张复核后导出
export function CreativeTab({ product, videos = [], listingId, reviewMode = false, onPlan }: { product: Product; videos?: Asset[]; listingId?: number; reviewMode?: boolean; onPlan?: () => void }) {
  const { me } = useAuth()
  const listings = product.listings
  const [localLid, setLid] = useState(listings[0]?.id || 0)
  const lid = listingId ?? localLid
  const shopName = (id: number) => me?.shops.find(s => s.id === id)?.name || `店铺 ${id}`
  if (!listings.length) return <section className="panel"><Empty title="还没有店铺版本" desc="先在「店铺版本」里加一个店，再来出 AI 图。" /></section>
  return (
    <div className="stack">
      {listingId === undefined && listings.length > 1 && <div className="segmented">{listings.map(l => <button key={l.id} className={l.id === lid ? 'active' : ''} onClick={() => setLid(l.id)}>{shopName(l.shop_id)}</button>)}</div>}
      <ListingCreative key={lid} listingId={lid} product={product} videos={videos} reviewMode={reviewMode} onPlan={onPlan} />
    </div>
  )
}

function ListingCreative({ listingId, product, videos, reviewMode, onPlan }: { listingId: number; product: Product; videos: Asset[]; reviewMode: boolean; onPlan?: () => void }) {
  const { can, me } = useAuth()
  const [preview, setPreview] = useState(false)
  const toast = useToast()
  const [sets, setSets] = useState<CreativeSet[] | null>(null)
  const [loadError, setLoadError] = useState('')
  const [setId, setSetId] = useState(0)
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [canceling, setCanceling] = useState(false)
  const [open, setOpen] = useState<number | null>(null)
  const [missing, setMissing] = useState<string[]>([])
  const load = useCallback(() => creativeApi.sets(listingId).then(r => {
    setLoadError(''); setSets(r.items || [])
    setSetId(id => (r.items || []).some(s => s.id === id) ? id : r.items?.[0]?.id || 0)
  }).catch(e => { setLoadError(errText(e)); setSets(null) }), [listingId])
  useEffect(() => { load() }, [load])
  const set = sets?.find(s => s.id === setId)
  useEffect(() => { setMissing([]) }, [setId])
  // 生成中每 3 秒刷新
  const activeJobs = (set?.jobs || []).some(j => j.status === 'queued' || j.status === 'running')
  const busy = set && (set.status === 'generating' || activeJobs)
  useEffect(() => {
    if (!busy || mockOn()) return
    const t = setInterval(load, 3000)
    return () => clearInterval(t)
  }, [busy, load])

  if (loadError) return <div className="status-note">成品加载失败：{loadError} <button className="btn btn-secondary btn-sm" onClick={load}>重试</button></div>
  if (!sets) return <Loading />
  const run = can('creative.run'), review = can('creative.review')
  if (!set) return (
    <section className="panel">
      <Empty title="暂无生成结果" desc="确认内容方案后生成成品。">
        {reviewMode && onPlan && <button className="btn btn-primary" onClick={onPlan}>返回内容方案</button>}
        {run && !reviewMode && <button className="btn btn-primary" onClick={() => setCreating(true)}><Sparkles />开始 AI 出图</button>}
      </Empty>
      {creating && <CreateDrawer listingId={listingId} product={product} onClose={() => setCreating(false)} onCreated={s => { setCreating(false); setSetId(s.id); load() }} />}
    </section>
  )

  const cur = set.items.filter(i => !i.superseded)
  const skipped = [...new Map((set.params.skipped || []).map(m => [m.slot, m])).values()]
  const ok = cur.filter(itemOk).length
  const pending = cur.filter(i => !i.human && i.route === 'manual' && !i.error).length
  const failed = cur.filter(i => !i.human && i.error).length
  const st = SET_STATUS[set.status] || SET_STATUS.draft
  // 最近结束的任务失败了（不是到上限暂停），还有图没生成：说明原因（后端按新的在前排）
  const lastJob = (set.jobs || []).find(j => j.status !== 'queued' && j.status !== 'running')
  const failedJobShown = lastJob?.status === 'failed' && set.status !== 'paused_limit' && cur.some(i => !i.output_url && !i.error) ? lastJob : null
  const act = async (f: () => Promise<unknown>, msg: string) => {
    try { await f(); toast(msg, 'ok'); load() } catch (e) { toast(errText(e), 'error') }
  }
  const cancel = async () => {
    if (!activeJobs || canceling || !confirm(`终止第 ${set.version} 套 AI 出图？已生成的图片会保留，未生成的图片不再继续。`)) return
    setCanceling(true)
    try {
      await creativeApi.cancelSet(set.id)
      toast('已终止出图，已生成的图片保留', 'ok')
      await load()
    } catch (e) { toast(errText(e), 'error') }
    finally { setCanceling(false) }
  }
  const remove = async () => {
    if (activeJobs || deleting || !confirm(`删除第 ${set.version} 套 AI 出图？整套记录（含重画历史）将被删除，生成图片会标为旧版本。此操作不可撤销。`)) return
    setDeleting(true)
    try {
      await creativeApi.deleteSet(set.id)
      setOpen(null); setPreview(false); setMissing([])
      setSets(current => current?.filter(s => s.id !== set.id) || [])
      setSetId(current => current === set.id ? sets.find(s => s.id !== set.id)?.id || 0 : current)
      toast(`已删除第 ${set.version} 套 AI 出图`, 'ok')
      await load()
    } catch (e) { toast(errText(e), 'error') }
    finally { setDeleting(false) }
  }
  const doExport = async () => {
    try {
      await creativeApi.exportSet(set.id)
      setMissing([]); toast('已打包', 'ok'); load()
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) { setMissing(e.message.split('；').filter(Boolean)); return }
      toast(errText(e), 'error')
    }
  }
  const heroConcept = set.params.hero_concept && set.params.hero_concept !== 'scene' ? HERO_CONCEPTS[set.params.hero_concept] : undefined
  const item = set.items.find(i => i.id === open)
  const grid = (slots: string[]) => {
    const list = cur.filter(i => slots.includes(i.slot)).sort((a, b) => a.slot.startsWith('d') && b.slot.startsWith('d') ? compareDetailItems(a, b) : slots.indexOf(a.slot) - slots.indexOf(b.slot) || a.variant.localeCompare(b.variant) || a.seq - b.seq)
    return list.length ? <div className="cr-grid">{list.map(i => <ItemCard key={i.id} it={i} onOpen={() => setOpen(i.id)} active={open === i.id} idle={!busy} />)}</div> : <div className="t3 fs-12">{busy ? '排队中…' : '这一部分没生成'}</div>
  }
  return (
    <>
      {preview && <ListingPreview set={set} product={product} shop={me?.shops.find(sh => sh.id === product.listings.find(l => l.id === listingId)?.shop_id)} videos={videos} onClose={() => setPreview(false)} />}
      <section className="panel">
        <div className="panel-head cr-set-head">
          <div className="titles">
            <div className="panel-title inline">AI 出图
              {sets.length > 1 ? <select className="input input-sm" style={{ width: 90 }} value={set.id} disabled={deleting} onChange={e => { setOpen(null); setPreview(false); setSetId(Number(e.target.value)) }}>{sets.map(s => <option key={s.id} value={s.id}>第 {s.version} 套</option>)}</select> : <span className="t3 fs-12">第 {set.version} 套</span>}
              <Pill kind={st.pill}>{st.label}</Pill>
              {cur.some(i => i.template_snapshot?.main_visual?.demo || i.template_snapshot?.native_detail?.demo) && <Pill kind="pill-warning" dot={false}>含示例</Pill>}
            </div>
            <div className="panel-sub">可用 {ok} / {cur.length} 张 · 待审核 {pending} 张{failed ? ` · 生成失败 ${failed} 张` : ''} · 已生成 {set.images_used} / {set.images_allowance} 次{heroConcept?.name ? ` · 首图 ${heroConcept.name}` : ''}{set.params.hero_color && !heroConcept?.multiColor ? ` · 首图主推${set.params.hero_color}` : ''}{set.params.hero_style ? ` · 首屏${HERO_STYLE[set.params.hero_style]}` : ''}</div>
          </div>
          {run && !reviewMode && <button className="btn btn-ghost btn-sm" disabled={deleting} onClick={() => setCreating(true)}><Plus />再出一套</button>}
          <button className="btn btn-secondary btn-sm" disabled={deleting} onClick={() => setPreview(true)} title="按店铺平台排出手机商品页，看整体效果"><Smartphone />预览商品页</button>
          {review && !set.glanced_at && <button className="btn btn-secondary btn-sm" disabled={deleting} onClick={() => act(() => creativeApi.glance(set.id), '已确认整套审核')}><Eye />确认整套审核</button>}
          {run && set.status === 'paused_limit' && <button className="btn btn-secondary btn-sm" disabled={deleting} onClick={() => { if (confirm(`这一套已经生成 ${set.images_used} 次，继续会再给一轮额度。确定继续？`)) act(() => creativeApi.cont(set.id), '已继续生成') }}><Play />确认继续</button>}
          {run && activeJobs && <button className="btn btn-secondary btn-sm danger-text" disabled={canceling || deleting} onClick={cancel}><Square />{canceling ? '终止中…' : '终止出图'}</button>}
          {run && <button className="btn btn-ghost btn-sm danger-text" disabled={activeJobs || deleting || canceling} onClick={remove} title={activeJobs ? '套图正在处理中，可终止后删除' : `删除第 ${set.version} 套 AI 出图`}><Trash2 />{deleting ? '删除中…' : '删除这套'}</button>}
          {run && can('export.run') && <button className="btn btn-primary btn-sm" disabled={!!busy || deleting} onClick={doExport}><Download />{set.exported_at ? '重新导出' : '导出'}</button>}
          {set.export_file && <a className="btn btn-secondary btn-sm" href={`/api/creative/sets/${set.id}/export`}><Download />下载 zip</a>}
        </div>
        <div className="panel-pad stack" style={{ gap: 12 }}>
          {(set.jobs || []).filter(j => j.status === 'queued' || j.status === 'running').map(j => (
            <div key={j.id} className="stack" style={{ gap: 6 }}>
              <div className="row between fs-12"><span>{j.kind === 'creative.detail' ? '详情页' : j.kind === 'creative.main' ? '主图' : '单张'} · {j.message || '排队中'}</span><span className="mono">{j.progress}%</span></div>
              <div className="progress"><span style={{ width: `${j.progress}%` }} /></div>
            </div>
          ))}
          {!busy && failedJobShown && <div className="cr-warn">上次生成中断：{failedJobShown.message || '任务失败'}。没生成的图可以点开单张重画。</div>}
          {set.status === 'paused_limit' && <div className="cr-warn">已达每套 {set.images_allowance} 次生成上限，暂停了。看过已有的图再决定要不要继续。</div>}
          {missing.length > 0 && <div className="cr-warn">还不能导出：<ul>{missing.map((m, i) => <li key={i}>{m}</li>)}</ul></div>}
          {skipped.length > 0 && <details className="fs-12 t3"><summary>按现有素材生成，已略过 {skipped.length} 个位置</summary><ul>{skipped.map(m => <li key={m.slot}>{m.label}：{m.reason}</li>)}</ul><span>略过的位置不影响其余图片的复核、预览和导出；补齐素材后可以再出一套。</span></details>}
          {set.glanced_at && <div className="fs-12 t3">整套审核已确认 · {new Date(set.glanced_at).toLocaleString('zh-CN')}</div>}
          <div className="stack" style={{ gap: 8 }}><div className="sub-title">主图</div>{grid(MAIN_SLOTS)}</div>
          <div className="stack" style={{ gap: 8 }}><div className="sub-title">详情页</div>{grid(DETAIL_SLOTS)}</div>
        </div>
      </section>
      {item && <ItemDrawer it={item} history={set.items.filter(i => i.slot === item.slot && i.seq === item.seq && i.variant === item.variant && i.id !== item.id)} onClose={() => setOpen(null)} onChanged={load} />}
      {creating && <CreateDrawer listingId={listingId} product={product} onClose={() => setCreating(false)} onCreated={s => { setCreating(false); setSetId(s.id); load() }} />}
    </>
  )
}

function ItemDrawer({ it, history, onClose, onChanged }: { it: CreativeItem; history: CreativeItem[]; onClose: () => void; onChanged: () => void }) {
  const { can } = useAuth()
  const toast = useToast()
  const [note, setNote] = useState('')
  const [old, setOld] = useState<CreativeItem | null>(null)
  const show = old || it
  const mainVisual = it.template_snapshot?.main_visual
  const fixedDirection = mainVisual || it.template_snapshot?.brand_plan
  const redraw = async () => {
    try { await creativeApi.redraw(it.id, fixedDirection ? '' : note.trim()); toast('已开始重画', 'ok'); setNote(''); onChanged() } catch (e) { toast(errText(e), 'error') }
  }
  const chooseA = async () => {
    try { await creativeApi.choose(it.id); toast('已设为 A 版（首图）', 'ok'); onChanged() } catch (e) { toast(errText(e), 'error') }
  }
  return (
    <Drawer title={<span className="inline">{itemName(it)}{it.variant ? ` ${it.variant} 版` : ''}{it.seq > 1 ? ` · 第 ${it.seq} 张` : ''}{old && <span className="tag tag-gray">看的是第 {old.attempt} 次</span>}</span>} width={760} onClose={onClose}
      foot={!old && can('creative.review') && !it.human && !it.superseded ? <div className="grow"><JudgeBar it={it} onDone={() => { onChanged(); onClose() }} hotkeys /></div> : undefined}>
      <div className="stack" style={{ gap: 16 }}>
        <CompareView it={show} />
        {!show.template_snapshot?.brand_plan && <HeroLayoutPanel key={show.id} item={show} canEdit={!old && can('creative.run') && !it.superseded} onApplied={() => { onChanged(); onClose() }} />}
        <ReviewDetail it={show} />
        <TextRows it={show} canEdit={!old && can('creative.run')} onDone={onChanged} />
        {show.human && <div className="fs-12 t3">人工判断：{show.human === 'pass' ? '通过' : show.human === 'redraw' ? '要求重画' : '弃用'}{show.human_note ? ` · ${show.human_note}` : ''}</div>}
        {!old && can('creative.run') && !mainVisual?.reuse_item_id && (
          <div className="stack" style={{ gap: 6 }}>
            <div className="sub-title">单张重画</div>
            <div className="row" style={{ gap: 6 }}>
              {!fixedDirection && <input className="input grow" placeholder="补一句要求，比如：商品再小一点、光从左边来" value={note} onChange={e => setNote(e.target.value)} />}
              <button className="btn btn-secondary" onClick={redraw}><RefreshCw />重画这张</button>
            </div>
            <span className="fs-12 t4">重画占这套的生成次数，不占自动重画次数。</span>
          </div>
        )}
        {!old && it.slot === 'main1' && it.variant === 'B' && can('creative.review') && <button className="btn btn-ghost btn-sm" style={{ alignSelf: 'flex-start' }} onClick={chooseA}><Star />把这张设为首图 A 版</button>}
        {history.length > 0 && (
          <div className="stack" style={{ gap: 6 }}>
            <div className="sub-title inline"><History size={14} />之前的版本</div>
            <div className="cr-grid sm">
              {old && <ItemCard it={it} onOpen={() => setOld(null)} />}
              {history.sort((a, b) => b.attempt - a.attempt).map(h => <ItemCard key={h.id} it={h} active={old?.id === h.id} onOpen={() => setOld(h)} />)}
            </div>
          </div>
        )}
      </div>
    </Drawer>
  )
}

function CreateDrawer({ listingId, product, onClose, onCreated }: { listingId: number; product: Product; onClose: () => void; onCreated: (s: CreativeSet) => void }) {
  const toast = useToast()
  const [parts, setParts] = useState({ main: true, detail: true })
  const [p, setP] = useState<SetParams>({ hero_style: 'vertical', hero_b: true, sizes: [], note: '', use_scene_plate: true, skip_missing: true, scene_id: 0 })
  const [busy, setBusy] = useState(false)
  const [missing, setMissing] = useState<PreflightMissing[]>([]) // 预检缺的位置；改了选项就清掉重新检查
  const colors = Array.isArray(product.info.colors) ? [...new Set(product.info.colors.filter((c): c is string => typeof c === 'string').map(c => c.trim()).filter(Boolean))] : []
  const autoColor = colors.find(c => c === '白' || c === '白色') || colors[0] || ''
  const heroConcept = p.hero_concept || 'scene'
  const heroConceptDetails = HERO_CONCEPTS[heroConcept]
  const customHero = parts.main && heroConcept !== 'scene'
  useEffect(() => setMissing([]), [parts, p.hero_b, p.sizes, p.skip_missing, p.scene_id, p.hero_style, p.hero_color, p.hero_concept, p.hero_layout])
  // 预填尺寸：info.size（如「8–9」「8-9mm」）
  useEffect(() => {
    const s = String(product.info?.size || '').trim()
    if (!s) return
    const m = s.match(/^(\d+(?:\.\d+)?)(?:\s*[–\-~]\s*(\d+(?:\.\d+)?))?\s*(mm|毫米)?$/i)
    if (m && (m[3] || ['pearl', 'crystal'].includes(product.category?.key || ''))) setP(v => ({ ...v, sizes: [{ label: s.replace(/\s*(mm|毫米)$/i, '') + ' mm', mm: m[2] ? (Number(m[1]) + Number(m[2])) / 2 : Number(m[1]) }] }))
  }, [product.info, product.category?.key])
  const sizes = p.sizes || []
  const setSize = (i: number, k: 'label' | 'mm', v: string) => setP({ ...p, sizes: sizes.map((s, j) => j === i ? { ...s, [k]: k === 'mm' ? Number(v) || 0 : v } : s) })
  const submit = async (skip = false) => {
    const list = Object.entries(parts).filter(([, v]) => v).map(([k]) => k)
    if (!list.length) return toast('至少选主图或详情页', 'error')
    if (sizes.some(s => !s.label.trim() || !(s.mm > 0))) return toast('尺寸要写名称和毫米数', 'error')
    setBusy(true)
    try {
      const r = await creativeApi.create(listingId, { parts: list, params: {
        ...p, note: p.note?.trim(), skip_missing: skip || !!p.skip_missing,
        hero_concept: customHero ? heroConcept : undefined,
        hero_b: customHero ? false : p.hero_b,
        hero_color: parts.main && !heroConceptDetails.multiColor ? p.hero_color : undefined,
        hero_layout: parts.main ? p.hero_layout : undefined,
      } })
      const skippedCount = new Set((r.set.params.skipped || []).map(m => m.slot)).size
      toast(skippedCount ? `已开始生成，${skippedCount} 个缺少依据的位置已略过` : '已开始生成，一套大约 10–20 分钟', 'ok')
      onCreated(r.set)
    }
    catch (e) {
      const m = e instanceof ApiError && e.status === 409 ? preflightMissing(e.data) : []
      if (m.length) setMissing(m)
      else toast(errText(e), 'error')
    } finally { setBusy(false) }
  }
  const foot = missing.length
    ? <><button className="btn btn-secondary" onClick={onClose}>取消</button><button className="btn btn-primary" disabled={busy} onClick={() => submit(true)}><Sparkles />跳过这 {missing.length} 个位置，先出其余的</button></>
    : <><button className="btn btn-secondary" onClick={onClose}>取消</button><button className="btn btn-primary" disabled={busy} onClick={() => submit()}><Sparkles />开始生成</button></>
  return (
    <Drawer title="AI 出图" width={460} onClose={onClose} foot={foot}>
      <div className="stack">
        {missing.length > 0 && (
          <div className="cr-warn">
            这些位置缺素材，还没开始生成，也没占额度：
            <ul>{missing.map(m => <li key={m.slot + m.template_key}>{m.label}：{m.reason}</li>)}</ul>
            可以开启下面的自动略过，先生成现有素材能支持的内容。
          </div>
        )}
        <Field label="出哪些">
          <div className="checks">
            <label><input type="checkbox" className="check" checked={parts.main} onChange={e => setParts({ ...parts, main: e.target.checked })} />主图（最多 5 张）+ SKU 图</label>
            <label><input type="checkbox" className="check" checked={parts.detail} onChange={e => setParts({ ...parts, detail: e.target.checked })} />详情页（按素材生成）</label>
          </div>
        </Field>
        {parts.main && <>
          <Field label="首图风格" hint={heroConceptDetails.description ? `${heroConceptDetails.description}其他图片沿用所选场景。` : '适用于「首图·静物」模板。'}>
            <select className="input" aria-label="首图风格" value={heroConcept} disabled={busy} onChange={e => setP({ ...p, hero_concept: e.target.value as HeroConcept })}>
              {Object.entries(HERO_CONCEPTS).filter(([, design]) => !design.branded).map(([key, { name }]) => <option key={key} value={key}>{name}</option>)}
            </select>
          </Field>
          <Field label="首图主推颜色">
            <select className="input" value={heroConceptDetails.multiColor ? '' : p.hero_color || ''} disabled={busy || heroConceptDetails.multiColor} onChange={e => setP({ ...p, hero_color: e.target.value })}>
              <option value="">{heroConceptDetails.multiColor ? '并列展示有原图的颜色' : !customHero && autoColor ? `自动（${autoColor}）` : '自动选择'}</option>
              {!heroConceptDetails.multiColor && colors.map(color => <option key={color} value={color}>{color}</option>)}
            </select>
          </Field>
          <Field label="首图文字排版">
            <select className="input" value={p.hero_layout || 'editorial'} disabled={busy} onChange={e => setP({ ...p, hero_layout: e.target.value as HeroLayout })}>
              {Object.entries(HERO_LAYOUT).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
            </select>
          </Field>
          {!customHero && <label className="row fs-13"><input type="checkbox" className="check" checked={!!p.hero_b} onChange={e => setP({ ...p, hero_b: e.target.checked })} />首图多出一张 B 版（换角度，留着做点击率对比）</label>}
        </>}
        <CreativeScenePicker listingId={listingId} product={product} value={p.scene_id || 0} onChange={scene_id => setP({ ...p, scene_id })} />
        {parts.detail && (
          <Field label="详情首屏排版">
            <div className="segmented">{Object.entries(HERO_STYLE).map(([k, v]) => <button key={k} type="button" className={p.hero_style === k ? 'active' : ''} onClick={() => setP({ ...p, hero_style: k as SetParams['hero_style'] })}>{v}</button>)}</div>
          </Field>
        )}
        {parts.detail && <div className="fs-12 t3">这里选择首屏的图文构图；背景、光线和穿搭使用上方拍摄场景。文字按商品出图方案的详情版式排版。</div>}
        <Field label="尺寸" hint="没有尺子实拍也可填写规格做参数展示；多个尺寸可按模板出对比图。未填写且无实拍时，尺寸位置自动略过。">
          <div className="stack" style={{ gap: 6 }}>
            {sizes.map((s, i) => (
              <div key={i} className="row" style={{ gap: 6 }}>
                <input className="input grow" placeholder="名称，如 8–9 mm" value={s.label} onChange={e => setSize(i, 'label', e.target.value)} />
                <input className="input mono" style={{ width: 90 }} inputMode="decimal" placeholder="毫米" value={s.mm || ''} onChange={e => setSize(i, 'mm', e.target.value)} />
                <button className="btn btn-ghost btn-icon btn-sm" aria-label="删除" onClick={() => setP({ ...p, sizes: sizes.filter((_, j) => j !== i) })}><Trash2 /></button>
              </div>
            ))}
            <button className="btn btn-ghost btn-sm" style={{ alignSelf: 'flex-start' }} onClick={() => setP({ ...p, sizes: [...sizes, { label: '', mm: 0 }] })}><Plus />加一个尺寸</button>
          </div>
        </Field>
        <div className="stack" style={{ gap: 6 }}>
          <label className="row fs-13"><input type="checkbox" className="check" checked={p.use_scene_plate !== false} onChange={e => setP({ ...p, use_scene_plate: e.target.checked })} />静物图复用场景里已锁定的定场图</label>
          <div className="fs-12 t3">用于尺寸一致的无字静物图，在商品框内放入商品，保留框外背景和道具。没有定场图时照常生成。{!customHero && '需要改变背景、光线或机位时关闭此项。'}</div>
        </div>
        <Field label="补充要求" hint="会拼进每张图的提示词；复用定场图时保留原背景和光线"><textarea className="input" rows={3} value={p.note} onChange={e => setP({ ...p, note: e.target.value })} placeholder="比如：这款偏冷白，别拍暖了" /></Field>
        <label className="row fs-13"><input type="checkbox" className="check" checked={!!p.skip_missing} onChange={e => setP({ ...p, skip_missing: e.target.checked })} />缺少依据的位置自动略过，先出可用的图</label>
        <div className="fs-12 t3">一张原图也能开始。细节缺实拍时生成 AI 示意；尺寸有文字资料时做参数展示。真假证明和真实包装缺素材时略过，清单会保留在套装里。</div>
        <div className="fs-12 t3">每套最多生成 40 次（含重画），到了会暂停等你确认。首图、多尺寸对比图、校准期的模特图都要人工审。</div>
      </div>
    </Drawer>
  )
}
