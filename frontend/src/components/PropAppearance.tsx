import { useEffect, useRef, useState } from 'react'
import { Check, ImageIcon, LoaderCircle, Sparkles } from 'lucide-react'
import { ApiError } from '../lib/api'
import { appearanceApi, PROP_VIEWS, type AppearanceAngle, type AppearanceCount, type AppearanceSet, type AppearanceView, type Prop } from '../lib/props'
import { errText, useToast } from '../lib/toast'
import { useLightbox } from './Lightbox'
import { ModelMessage } from './PropModel'
import { Field, Pill } from './ui'

const allAngles: AppearanceAngle[] = ['main', 'left', 'right', 'top', 'back', 'bottom']
const steps = ['材质预览', '多角度效果图', '确认使用']
const angleName = (angle: AppearanceAngle, view?: AppearanceView) => {
  if (view && view.camera.pitch > 0 && ['left', 'right', 'back'].includes(angle)) return angle === 'back' ? '后侧俯视' : `${PROP_VIEWS[angle]}俯视`
  return angle === 'main' ? '主视角' : PROP_VIEWS[angle]
}
const pending = (a: AppearanceSet) => a.status === 'preview_pending' || a.status === 'views_pending'
const mainView = (a?: AppearanceSet) => a?.views.find(v => v.view === 'main' && v.url)
const variantName = (a: AppearanceSet) => `方案 ${a.variant_index || 1}`

function appearanceBatches(sets: AppearanceSet[]) {
  const groups = new Map<string, AppearanceSet[]>()
  for (const set of [...sets].sort((a, b) => b.id - a.id)) {
    const key = set.batch_id ? `batch:${set.batch_id}` : `set:${set.id}`
    const group = groups.get(key)
    if (group) group.push(set)
    else groups.set(key, [set])
  }
  return [...groups.values()].map(group => group.sort((a, b) => (a.variant_index || 1) - (b.variant_index || 1)))
}

function statusText(a: AppearanceSet, version: number) {
  if (a.model_version !== version) return '白模已更新'
  if (a.active) return '出图使用中'
  if (a.needs_view_regeneration) return '视角待更新'
  if (a.status === 'ready' && a.needs_bottom_view) return '底面待补充'
  return { preview_pending: '主视角生成中', preview_ready: '主视角待确认', views_pending: '多角度生成中', ready: '整组待确认', confirmed: '历史已确认', failed: '生成失败' }[a.status]
}

function batchStatus(batch: AppearanceSet[], version: number) {
  const first = batch[0]
  if (batch.length === 1 || first.model_version !== version) return statusText(first, version)
  if (batch.some(pending)) return '生成中'
  if (batch.some(a => a.active)) return '出图使用中'
  if (batch.some(a => a.needs_view_regeneration)) return '视角待更新'
  if (batch.some(a => a.status === 'ready' && a.needs_bottom_view)) return '底面待补充'
  if (batch.some(a => a.status === 'ready')) return '整组待确认'
  if (batch.some(a => a.status === 'confirmed')) return '历史已确认'
  return batch.some(mainView) ? '待选择' : '生成失败'
}

type Action = 'preview' | 'views' | 'confirm'

export function PropAppearance({ prop, editable, blocked, onBusy, onSaved }: { prop: Prop; editable: boolean; blocked: boolean; onBusy: (busy: boolean) => void; onSaved: (p: Prop) => void }) {
  const id = prop.id
  const version = prop.model!.version
  const lightbox = useLightbox()
  const toast = useToast()
  const [sets, setSets] = useState<AppearanceSet[] | null>(null)
  const [batchId, setBatchId] = useState(0)
  const [selectedId, setSelectedId] = useState(0)
  const [newPreview, setNewPreview] = useState(false)
  const [count, setCount] = useState<AppearanceCount>(1)
  const [descriptionEdit, setDescription] = useState<string | null>(null)
  const description = descriptionEdit ?? prop.description
  const [referenceId, setReferenceId] = useState(0)
  const [readError, setReadError] = useState('')
  const [actionError, setActionError] = useState('')
  const [retry, setRetry] = useState(0)
  const [action, setAction] = useState<Action | null>(null)
  const [brokenImages, setBrokenImages] = useState<Set<string>>(() => new Set())
  const [imageRetry, setImageRetry] = useState(0)
  const alive = useRef(true)
  const actionLock = useRef(false)

  useEffect(() => {
    alive.current = true
    return () => { alive.current = false; if (actionLock.current) onBusy(false) }
  }, [onBusy])
  useEffect(() => {
    if (action) return
    const controller = new AbortController()
    let timer = 0
    const refresh = async () => {
      try {
        const items = await appearanceApi.list(id, controller.signal)
        if (controller.signal.aborted || actionLock.current) return
        setSets(items)
        setReadError('')
        if (items.some(a => a.model_version === version && pending(a))) timer = window.setTimeout(refresh, 1700)
      } catch (e) {
        if (!controller.signal.aborted && !actionLock.current) setReadError(e instanceof ApiError && e.status === 403 ? '当前账号没有查看材质效果图的权限。' : errText(e))
      }
    }
    void refresh()
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [id, version, prop.appearance_id, action, retry])

  const active = sets?.find(a => a.active && a.model_version === version)
  const batches = appearanceBatches(sets || [])
  const currentBatches = batches.filter(batch => batch[0].model_version === version)
  const runningBatch = currentBatches.find(batch => batch.some(pending))
  const batch = batches.find(group => group.some(a => a.id === batchId)) ?? runningBatch ?? currentBatches[0] ?? batches[0]
  const first = batch?.[0]
  const batchCount = first?.variant_count || batch?.length || 0
  const multi = batchCount > 1
  const selected = batch?.find(a => a.id === selectedId) ?? (multi ? batch?.find(a => a.status === 'views_pending')
    ?? batch?.find(a => a.status === 'ready') ?? batch?.find(a => a.active) ?? batch?.find(a => a.status === 'confirmed')
    ?? batch?.find(a => a.status === 'failed' && mainView(a)) : first)
  const viewed = selected ?? first
  const outdated = !!viewed && viewed.model_version !== version
  const creating = sets !== null && (newPreview || !batch) && editable
  const main = mainView(selected)
  const needsViewRegeneration = !!selected?.needs_view_regeneration
  const needsBottomView = !needsViewRegeneration && !!selected?.needs_bottom_view
  const angles = selected?.status === 'confirmed' && !selected.views.some(v => v.view === 'bottom') ? allAngles.slice(0, -1) : allAngles
  const views = angles.flatMap(angle => selected?.views.find(v => v.view === angle && v.url) || [])
  const onlyBottomMissing = views.length === allAngles.length - 1 && !views.some(v => v.view === 'bottom')
  const batchImages = (batch || []).flatMap(a => { const v = mainView(a); return v ? [{ ...v, label: `${variantName(a)} · 主视角` }] : [] })
  const batchPending = !!batch?.some(a => a.status === 'preview_pending')
  const failedCount = batch?.filter(a => a.status === 'failed' && !mainView(a)).length || 0
  const currentStep = creating || !main || selected?.status === 'preview_pending' || selected?.status === 'preview_ready' ? 0 : needsViewRegeneration || needsBottomView || selected?.status === 'views_pending' || selected?.status === 'failed' ? 1 : 2
  const canAct = editable && !blocked && !action && !readError && !runningBatch
  const refs = (prop.refs || []).filter(r => r.source === 'upload' && r.url)
  const reference = refs.find(r => r.id === referenceId)
  const broken = views.some(v => brokenImages.has(v.url))
  const anyBroken = broken || batchImages.some(v => brokenImages.has(v.url))
  const incomplete = !outdated && ((selected?.status === 'preview_ready' && !main) || (selected?.status === 'ready' && !needsBottomView && views.length !== angles.length))
  const panelStatus = batch && (!outdated && multi && batchPending ? '材质预览生成中' : selected ? statusText(selected, version) : batchStatus(batch, version))

  const perform = async (kind: Action, request: () => Promise<void>) => {
    if (!canAct || actionLock.current) return
    actionLock.current = true
    onBusy(true)
    setAction(kind)
    setActionError('')
    try { await request() }
    catch (e) { if (alive.current) setActionError(errText(e)) }
    finally {
      actionLock.current = false
      if (alive.current) { setAction(null); onBusy(false) }
    }
  }
  const accept = (results: AppearanceSet[], chosen = 0) => {
    if (!alive.current) return
    setSets(old => [...results, ...(old || []).filter(a => !results.some(result => result.id === a.id))])
    setBatchId(results[0].id)
    setSelectedId(chosen)
    setNewPreview(false)
  }
  const preview = () => perform('preview', async () => accept(await appearanceApi.preview(id, { description: description.trim(), count, ...(referenceId ? { reference_ref_id: referenceId } : {}) })))
  const generateViews = (regenerate = false) => selected && perform('views', async () => accept([await appearanceApi.views(id, selected.id, regenerate)], selected.id))
  const confirmSet = () => selected && perform('confirm', async () => {
    const saved = await appearanceApi.confirm(id, selected.id)
    if (!alive.current) return
    setSets(old => old?.map(a => ({ ...a, active: a.id === selected.id, ...(a.id === selected.id ? { status: 'confirmed' } : {}) })) || [])
    toast('材质效果图已确认', 'ok')
    onSaved(saved)
  })

  const openForm = () => {
    setActionError('')
    setDescription(viewed?.description || prop.description)
    setReferenceId(viewed?.reference_ref_id || 0)
    setCount(1)
    setNewPreview(true)
  }
  const select = (nextBatch: number, nextSet = 0) => { setBatchId(nextBatch); setSelectedId(nextSet); setNewPreview(false); setActionError('') }
  const image = (view: AppearanceView, options = views as (AppearanceView & { label?: string })[], label = angleName(view.view, view)) => <button type="button" className="appearance-image" aria-label={`查看${label}效果图`} disabled={brokenImages.has(view.url)} onClick={() => lightbox(options.map(v => ({ src: v.url, title: `${prop.name} · ${v.label || angleName(v.view, v)}`, meta: `AI 效果图 · ${v.width}×${v.height}`, download: v.url })), options.findIndex(v => v.ref_id === view.ref_id))}>
    {brokenImages.has(view.url) ? <span className="help">图片读取失败</span> : <img key={imageRetry} src={view.url} alt="" onError={() => setBrokenImages(old => new Set(old).add(view.url))} />}
  </button>

  return <section className="appearance-workflow" aria-label="材质效果图">
    <div className="appearance-heading">
      <b className="fs-14">材质效果图</b><Pill kind="pill-neutral" dot={false}>AI 效果图</Pill>
      {active && (creating || selected?.id !== active.id) && <button type="button" className="btn btn-ghost btn-sm appearance-active-link" disabled={!!action} onClick={() => select(active.id, active.id)}>查看使用中的效果图</button>}
    </div>
    {readError && <ModelMessage failed>{readError} <button type="button" className="btn btn-ghost btn-sm" onClick={() => setRetry(n => n + 1)}>重试读取</button></ModelMessage>}
    {!sets && !readError && <span className="model-busy help" role="status"><LoaderCircle size={14} />读取材质效果图…</span>}
    {sets && !batch && !editable && <span className="help">暂无材质效果图。</span>}
    {sets && (batch || creating) && <>
      {batches.length > 1 && <Field label="效果图版本"><select className="input input-sm" disabled={!!action} value={creating ? '' : first?.id ?? ''} onChange={e => { if (e.target.value) select(Number(e.target.value)) }}>
        {creating && <option value="">新建预览</option>}
        {batches.map(group => { const a = group[0]; return <option value={a.id} key={a.id}>{batchStatus(group, version)}{group.length > 1 ? ` · ${group.length} 种材质` : ''} · 白模 v{a.model_version} · {a.created_at ? a.created_at.slice(0, 16).replace('T', ' ') : `#${a.id}`}</option> })}
      </select></Field>}
      {runningBatch && (creating || batch !== runningBatch) && <div className="appearance-state"><span className="model-busy help" role="status"><LoaderCircle size={14} />材质效果图生成中…</span><button type="button" className="btn btn-ghost btn-sm" onClick={() => select(runningBatch[0].id)}>查看进度</button></div>}
      {!outdated || creating ? <ol className="appearance-steps" aria-label="制作进度">{steps.map((step, i) => {
        const complete = i < currentStep || (!creating && i === 2 && selected?.status === 'confirmed')
        return <li key={step} className={!complete && i === currentStep ? 'current' : ''} aria-current={!complete && i === currentStep ? 'step' : undefined}><span>{complete ? <Check size={12} /> : i + 1}</span>{step}</li>
      })}</ol> : null}

      {creating ? <>
        <Field label="材质描述" req><textarea className="textarea" rows={2} maxLength={1000} disabled={!!action || blocked} value={description} onChange={e => setDescription(e.target.value)} placeholder="例如：外层哑光米白皮革，内衬浅灰短绒" /></Field>
        <div className="appearance-preview-inputs">
          <Field label="生成数量"><select className="input input-sm" disabled={!!action || blocked} value={count} onChange={e => setCount(Number(e.target.value) as AppearanceCount)}>
            <option value={1}>1 种</option><option value={2}>2 种</option><option value={3}>3 种</option>
          </select></Field>
          {!!refs.length && <div className="appearance-original">
            <Field label="参考实拍（可选）"><select className="input input-sm" disabled={!!action || blocked} value={referenceId} onChange={e => setReferenceId(Number(e.target.value))}>
              <option value={0}>仅用白模与描述</option>{refs.map((r, i) => <option value={r.id} key={r.id}>{r.status === 'discarded' ? '历史实拍' : '实拍'} · {PROP_VIEWS[r.view]} {i + 1}{r.created_at ? ` · ${r.created_at.slice(0, 10)}` : ''}</option>)}
            </select></Field>
            {reference && <button type="button" className="appearance-original-thumb" aria-label="查看参考实拍" onClick={() => lightbox([{ src: reference.url, title: `${prop.name} · ${PROP_VIEWS[reference.view]}实拍`, meta: `${reference.width}×${reference.height}`, download: '' }])}><img src={reference.url} alt="" /></button>}
          </div>}
        </div>
        {!!referenceId && !reference && <ModelMessage failed>所选实拍已不可用，请重新选择。</ModelMessage>}
        <div className="appearance-actions">
          {batch && <button type="button" className="btn btn-ghost btn-sm" disabled={!!action} onClick={() => { setNewPreview(false); setActionError('') }}>返回效果图</button>}
          <button type="button" className="btn btn-primary" disabled={!canAct || !description.trim() || (!!referenceId && !reference)} onClick={preview}>{action === 'preview' ? <LoaderCircle className="model-spinner" /> : <Sparkles />}{action === 'preview' ? '提交中…' : count === 1 ? '生成材质预览' : `生成${count}种预览`}</button>
        </div>
      </> : batch && viewed && <>
        <div className="appearance-state">
          <Pill kind={outdated || needsViewRegeneration || needsBottomView || panelStatus === '生成失败' ? 'pill-warning' : batchPending || selected?.status === 'views_pending' ? 'pill-info' : selected?.active ? 'pill-success' : 'pill-neutral'} dot={false}>{panelStatus}</Pill>
          <span className="help">白模版本 {viewed.model_version}</span>
          {!!views.length && (!multi || currentStep > 0) && <span className="help mono">{views.length}/{angles.length} 张</span>}
        </div>
        {outdated && <span className="help">请生成当前白模版本的材质效果图。</span>}
        {!outdated && multi && batchPending && <span className="model-busy help" role="status"><LoaderCircle size={14} />正在生成材质预览，已生成 {batchImages.length}/{batchCount} 种…</span>}
        {!outdated && selected && pending(selected) && (!multi || selected.status === 'views_pending') && <span className="model-busy help" role="status"><LoaderCircle size={14} />{selected.status === 'preview_pending' ? '正在生成主视角效果图…' : onlyBottomMissing ? '正在生成底面效果图…' : `正在生成其他视角，已完成 ${Math.max(0, views.length - 1)}/${angles.length - 1} 张…`}</span>}
        {multi && <div className="appearance-variants" data-count={batch.length} role="group" aria-label="同批材质候选">{batch.map(a => {
          const candidate = mainView(a)
          const chosen = selected?.id === a.id
          const choose = editable && !outdated && a.status === 'preview_ready' && candidate
          return <div key={a.id} className={'appearance-angle appearance-variant' + (chosen ? ' selected' : '')}>
            {candidate ? image(candidate, batchImages, `${variantName(a)}主视角`) : <span className="appearance-image appearance-image-empty"><ImageIcon size={16} /><span>{a.status === 'failed' ? '生成失败' : '待生成'}</span></span>}
            <button type="button" className="appearance-variant-button" aria-label={`${choose ? '选择' : '查看'}${variantName(a)}`} aria-pressed={chosen} title={a.status === 'failed' ? a.error : undefined} disabled={!!action} onClick={() => select(first!.id, a.id)}>
              {variantName(a)}{a.active ? <span className="help">使用中</span> : chosen && <Check size={13} />}
            </button>
          </div>
        })}</div>}
        {multi && failedCount > 0 && <span className="help" role="status">{failedCount === batch.length ? '本批预览均生成失败。' : `${failedCount} 种预览生成失败。`}</span>}
        {multi && !selected && failedCount === batch.length && <ModelMessage failed>{[...new Set(batch.map(a => a.error).filter(Boolean))].join('；') || '效果图生成失败，请重新生成预览。'}</ModelMessage>}
        {!outdated && multi && !selected && !batchPending && editable && !!batchImages.length && <span className="help">选择一种材质后生成其余视角。</span>}
        {selected?.status === 'failed' && <ModelMessage failed>{selected.error || '效果图生成失败。'}</ModelMessage>}
        {!multi && main && currentStep === 0 ? <div className="appearance-main-review">
          {image(main)}
          <div className="appearance-review-copy"><b>主视角材质预览</b><p className="help">{viewed.description}</p></div>
        </div> : currentStep > 0 && <div className="appearance-gallery" data-count={angles.length}>{angles.map(angle => {
          const view = views.find(v => v.view === angle)
          return <div className="appearance-angle" key={angle}>{view ? image(view) : <span className="appearance-image appearance-image-empty"><ImageIcon size={16} /><span>待生成</span></span>}<span className="appearance-angle-label">{angleName(angle, view)}</span></div>
        })}</div>}
        {anyBroken && <ModelMessage failed>部分效果图读取失败。 <button type="button" className="btn btn-ghost btn-sm" onClick={() => { setBrokenImages(new Set()); setImageRetry(n => n + 1) }}>重试图片</button></ModelMessage>}
        {incomplete && <ModelMessage failed>效果图尚未齐全。 <button type="button" className="btn btn-ghost btn-sm" onClick={() => setRetry(n => n + 1)}>重试读取</button></ModelMessage>}
        {!outdated && needsViewRegeneration && <ModelMessage>侧面和后侧视角需更新。请重新生成多角度效果图，已选主视角保持不变。</ModelMessage>}
        {!outdated && needsBottomView && <span className="help">补充底面后可确认整组效果图，已有图片保留。</span>}
        {!outdated && !needsViewRegeneration && selected?.status === 'ready' && views.length === angles.length && <span className="help">请核对各视角的材质、颜色和结构。确认后用于{prop.kind === 'container' ? '场景和包装出图' : '场景出图'}。</span>}
        {active && selected?.id !== active.id && !outdated && <span className="help">新版本确认前继续使用已确认的效果图。</span>}
        {editable && (outdated || (!batchPending && selected?.status !== 'views_pending')) && <div className="appearance-actions">
          <button type="button" className={`btn ${!selected || outdated || selected.status === 'confirmed' || (selected.status === 'failed' && !main) ? 'btn-secondary' : 'btn-ghost'} btn-sm`} disabled={!canAct} onClick={openForm}>{selected?.status === 'preview_ready' && !outdated ? '修改材质' : (!outdated && (selected?.status === 'failed' && !main || failedCount === batch.length)) ? '重新生成预览' : '生成新预览'}</button>
          {!outdated && main && ((!needsBottomView && selected?.status === 'ready') || (selected?.status === 'failed' && needsViewRegeneration)) && <button type="button" className={`btn ${needsViewRegeneration ? 'btn-primary' : 'btn-secondary'} btn-sm`} disabled={!canAct || brokenImages.has(main.url)} onClick={() => generateViews(true)}>{action === 'views' && <LoaderCircle className="model-spinner" />}{action === 'views' ? '提交中…' : '重新生成多角度'}</button>}
          {!outdated && needsBottomView && main && <button type="button" className="btn btn-primary" disabled={!canAct || broken} onClick={() => generateViews()}>{action === 'views' ? <LoaderCircle className="model-spinner" /> : <Sparkles />}{action === 'views' ? '提交中…' : selected?.status === 'failed' ? '重试生成底面' : '补充底面'}</button>}
          {!outdated && !needsViewRegeneration && !needsBottomView && main && (selected?.status === 'preview_ready' || selected?.status === 'failed') && <button type="button" className="btn btn-primary" disabled={!canAct || broken} onClick={() => generateViews()}>{action === 'views' ? <LoaderCircle className="model-spinner" /> : <Check />}{action === 'views' ? '提交中…' : selected.status === 'failed' ? '重试生成多角度' : '确认外观并生成多角度'}</button>}
          {!outdated && !needsViewRegeneration && selected?.status === 'ready' && views.length === angles.length && <button type="button" className="btn btn-primary" disabled={!canAct || broken} onClick={confirmSet}>{action === 'confirm' ? <LoaderCircle className="model-spinner" /> : <Check />}{action === 'confirm' ? '确认中…' : '确认并用于出图'}</button>}
        </div>}
      </>}
      {actionError && <ModelMessage failed>{actionError}</ModelMessage>}
    </>}
  </section>
}
