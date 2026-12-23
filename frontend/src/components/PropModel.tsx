import { useEffect, useRef, useState, type ReactNode } from 'react'
import { AlertCircle, ArrowLeft, Box, Camera, FileText, ImagePlus, LoaderCircle, RotateCw, Sparkles, X } from 'lucide-react'
import { ApiError } from '../lib/api'
import { useAuth } from '../lib/auth'
import { modelApi, propApi, PROP_VIEWS, sizeText, type MeshPreview, type ModelDraft, type ModelMode, type ModelShape, type ModelSpec, type Prop, type SizeCM } from '../lib/props'
import { errText, useToast } from '../lib/toast'
import { ModelViewer } from './ModelViewer'
import { Drawer, Field, Pill } from './ui'

const modes = {
  description: { title: '描述创建', icon: FileText, label: '道具描述', placeholder: '例如：白色翻盖首饰盒，外宽 9 cm，深 9 cm，盒身高 4 cm，盖子打开 105°' },
  recommend: { title: 'AI 推荐', icon: Sparkles, label: '用途与要求', placeholder: '例如：展示小件首饰的浅色托盘，边缘低一些，适合俯拍' },
  photo: { title: '实拍创建', icon: Camera, label: '补充描述', placeholder: '可填写照片里看不到的结构或已知材质' },
}

const MODEL_SHAPES: Record<ModelShape, string> = { box: '盒体', hinged_box: '翻盖盒', tray: '托盘', cylinder: '圆柱', platform: '展示台', table: '四脚桌' }
const dimensions = { w: '宽', d: '深', h: '高' } as const
const dimensionKeys = Object.keys(dimensions) as (keyof SizeCM)[]
const advanced = [
  { key: 'wall_cm', label: '壁厚（cm）', shapes: ['hinged_box', 'tray'] },
  { key: 'radius_cm', label: '圆角（cm）', shapes: ['box', 'hinged_box', 'tray', 'platform', 'table'] },
  { key: 'lid_angle', label: '开盖角度（°）', shapes: ['hinged_box'] },
  { key: 'top_cm', label: '桌板厚度（cm）', shapes: ['table'] },
  { key: 'leg_cm', label: '桌脚宽度（cm）', shapes: ['table'] },
] as const

const numberValue = (v: HTMLInputElement) => Number.isFinite(v.valueAsNumber) ? v.valueAsNumber : undefined
const complete = (s: SizeCM) => dimensionKeys.every(k => (s[k] ?? 0) > 0)
const MiB = 1024 * 1024
const title = (text: string) => <span className="model-drawer-title"><Box size={16} /><span className="ellipsis">{text}</span></span>

export function ModelMessage({ children, failed = false }: { children: ReactNode; failed?: boolean }) {
  return <div className={'model-message' + (failed ? ' model-message-error' : '')} role={failed ? 'alert' : 'status'}>{failed && <AlertCircle size={14} />}<span>{children}</span></div>
}

function SizeFields({ size, onChange, disabled, markers, known }: { size: SizeCM; onChange: (size: SizeCM) => void; disabled?: boolean; markers?: Partial<Record<keyof SizeCM, string>>; known?: SizeCM }) {
  return <div className="model-size-fields">{dimensionKeys.map(k => <label className="form-field" key={k}>
    <span className="label model-size-label">{dimensions[k]}{markers?.[k] && <span className="t3">{markers[k]}</span>}</span>
    <input className="input mono" aria-label={`${dimensions[k]}（cm）`} type="number" step="any" min="0.001" max="10000" inputMode="decimal" disabled={disabled} readOnly={!!known?.[k]} value={size[k] ?? ''} onChange={e => onChange({ ...size, [k]: numberValue(e.target) })} />
  </label>)}</div>
}

type ModelFields = { name: string; description: string; spec: ModelSpec }

function ModelForm({ initial, prop, draft, editable, onBack, onClose, onSaved }: { initial: ModelFields; prop?: Prop; draft?: ModelDraft; editable: boolean; onBack?: () => void; onClose: () => void; onSaved: (p: Prop) => void }) {
  const toast = useToast()
  const [fields, setFields] = useState(initial)
  const [render, setRender] = useState<{ spec: ModelSpec; preview?: MeshPreview; error?: string } | null>(null)
  const [retry, setRetry] = useState(0)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const alive = useRef(true)
  const saveLock = useRef(false)
  const { spec } = fields
  const hasDimensions = complete(spec.size_cm)
  const preview = render?.spec === spec ? render.preview : undefined
  const previewError = render?.spec === spec ? render.error : undefined
  const changed = JSON.stringify(fields) !== JSON.stringify(initial)
  const sizeBasis = draft?.size_basis || prop?.model?.size_basis
  const labels = Object.fromEntries(dimensionKeys.map(k => {
    const known = draft?.known_size_cm?.[k]
    const marker = spec.size_cm[k] !== initial.spec.size_cm[k] ? '已调整' : known || sizeBasis === 'provided' ? '已提供' : '建议值'
    return [k, marker]
  }))

  useEffect(() => { alive.current = true; return () => { alive.current = false } }, [])
  useEffect(() => {
    if (!hasDimensions) return
    const controller = new AbortController()
    const saved = prop && spec === initial.spec
    const timer = window.setTimeout(async () => {
      try {
        let result: MeshPreview
        if (saved) {
          const loaded = await modelApi.mesh(prop.id, controller.signal)
          if (loaded.model.version !== prop.model?.version) throw new Error('模型版本已更新。请关闭并重新打开道具。')
          result = loaded
        } else result = await modelApi.preview(spec, controller.signal)
        if (!controller.signal.aborted) setRender({ spec, preview: result })
      } catch (e) {
        if (!controller.signal.aborted) setRender({ spec, error: errText(e) })
      }
    }, saved ? 0 : 250)
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [spec, hasDimensions, initial.spec, prop, retry])

  const setSpec = (next: ModelSpec) => setFields(old => ({ ...old, spec: next }))
  const setShape = (shape: ModelShape) => {
    const next = { ...spec, shape }
    advanced.forEach(({ key, shapes }) => { if (!(shapes as readonly ModelShape[]).includes(shape)) delete next[key] })
    setSpec(next)
  }
  const save = async () => {
    if (!editable || !preview || saveLock.current) return
    saveLock.current = true
    setSaving(true)
    setError('')
    try {
      const payload = { name: fields.name.trim(), description: fields.description.trim(), spec }
      const saved = draft ? await modelApi.confirm(draft.id, { ...payload, revision: draft.revision })
        : await modelApi.revise(prop!.id, { ...payload, expected_version: prop!.model!.version })
      if (alive.current) { toast(draft ? '三维道具已保存' : '模型版本已更新', 'ok'); onSaved(saved) }
    } catch (e) { if (alive.current) setError(errText(e)) }
    finally { saveLock.current = false; if (alive.current) setSaving(false) }
  }
  const ro = !editable || saving
  return <Drawer title={title(draft ? '确认道具模型' : prop!.name)} width={760} onClose={() => { if (!saveLock.current) onClose() }} foot={<>
    {onBack && <button type="button" className="btn btn-ghost" disabled={saving} onClick={onBack}><ArrowLeft />返回创建</button>}
    <span className="grow" />
    <button type="button" className="btn btn-secondary" disabled={saving} onClick={onClose}>关闭</button>
    {editable && <button type="button" className="btn btn-primary" disabled={saving || !preview || !fields.name.trim() || !fields.description.trim() || (!!prop && !changed)} onClick={save}>{saving ? '保存中…' : draft ? draft.prop_id ? '确认并更新道具' : '确认并保存道具' : '保存新版本'}</button>}
  </>}>
    <div className="model-form">
      <div className="model-section-head">
        <b>模型预览</b><Pill kind={draft ? 'pill-warning' : 'pill-info'} dot={false}>{draft ? '待确认' : `版本 ${prop!.model!.version}`}</Pill>
      </div>
      <div className="model-form-body">
        <div className="model-preview-column" aria-busy={hasDimensions && !preview && !previewError}>
          {render?.preview && <ModelViewer preview={render.preview} color={render.spec.color} />}
          {!preview && <div className={render?.preview ? '' : 'model-view-empty'}>
            {!hasDimensions ? <span className="help">填写宽、深、高后预览模型。</span> : previewError
              ? <ModelMessage failed>{previewError} <button type="button" className="btn btn-ghost btn-sm" onClick={() => { setRender(null); setRetry(n => n + 1) }}>重试预览</button></ModelMessage>
              : <span className="model-busy help" role="status"><LoaderCircle size={14} />渲染预览中…</span>}
          </div>}
        </div>
        <div className="model-fields">
          <Field label="形状"><select className="input" disabled={ro} value={spec.shape} onChange={e => setShape(e.target.value as ModelShape)}>{Object.entries(MODEL_SHAPES).map(([key, label]) => <option key={key} value={key}>{label}</option>)}</select></Field>
          <div className="form-field"><span className="label req">模型尺寸（cm）</span><SizeFields size={spec.size_cm} disabled={ro} markers={labels} known={draft?.known_size_cm || undefined} onChange={size_cm => setSpec({ ...spec, size_cm })} /></div>
          <div className="model-param-fields">{advanced.filter(p => (p.shapes as readonly ModelShape[]).includes(spec.shape)).map(({ key, label }) => <Field label={label} key={key}>
            <input className="input mono" type="number" step="any" min="0" max={key === 'lid_angle' ? 180 : undefined} inputMode="decimal" placeholder={key === 'lid_angle' ? '0（闭合）' : '默认'} disabled={ro} value={spec[key] ?? ''} onChange={e => setSpec({ ...spec, [key]: numberValue(e.target) })} />
          </Field>)}</div>
          <Field label="模型颜色"><input className="input model-color" type="color" disabled={ro} value={spec.color || '#ffffff'} onChange={e => setSpec({ ...spec, color: e.target.value })} /></Field>
        </div>
      </div>
      {draft && <div className="model-notes">
        {sizeBasis === 'suggested' && <ModelMessage>建议尺寸需核对。保存后，场景按确认的厘米尺寸摆放。</ModelMessage>}
        {!!draft.warnings?.length && <ul className="model-warnings">{draft.warnings.map((warning, i) => <li key={i}>{warning}</li>)}</ul>}
      </div>}
      {prop && editable && <span className="help">保存新版本后，新生成的定场图将使用更新后的模型。</span>}
      <Field label="道具名称" req><input className="input" maxLength={40} disabled={ro} value={fields.name} onChange={e => setFields({ ...fields, name: e.target.value })} /></Field>
      <Field label="外观描述" req><textarea className="textarea" rows={2} maxLength={1000} disabled={ro} value={fields.description} onChange={e => setFields({ ...fields, description: e.target.value })} /></Field>
      {error && <ModelMessage failed>{error}</ModelMessage>}
    </div>
  </Drawer>
}

export function SavedModelDrawer({ prop, editable, onClose, onSaved }: { prop: Prop; editable: boolean; onClose: () => void; onSaved: (p: Prop) => void }) {
  const [initial] = useState<ModelFields>(() => ({ name: prop.name, description: prop.description, spec: prop.model!.spec }))
  return <ModelForm prop={prop} initial={initial} editable={editable} onClose={onClose} onSaved={onSaved} />
}

export function ModelCreationDrawer({ initialKind, initialShop, initialDraftId, existingProp, onClose, onSaved, onReference }: { initialKind?: string; initialShop: number | null; initialDraftId?: number; existingProp?: Prop; onClose: () => void; onSaved: (p: Prop) => void; onReference?: () => void }) {
  const { me, can } = useAuth()
  const editable = can('creative.template')
  const packaging = !existingProp && initialKind === 'container'
  const shops = me?.shops.filter(s => !s.archived) || []
  const [target, setTarget] = useState(existingProp)
  const [targetError, setTargetError] = useState('')
  const initialPrompt = existingProp ? `道具名称：${existingProp.name}\n外观描述：${existingProp.description}${existingProp.model?.size_basis === 'suggested' ? `\n当前模型尺寸（建议值）：${sizeText(existingProp.model.spec.size_cm)}` : ''}\n创建白模，使用白色表面。` : ''
  const [mode, setMode] = useState<ModelMode>('description')
  const [prompts, setPrompts] = useState<Record<ModelMode, string>>({ description: initialPrompt, recommend: initialPrompt, photo: initialPrompt })
  const [shop, setShop] = useState(initialShop)
  const [size, setSize] = useState<SizeCM>(existingProp && existingProp.model?.size_basis !== 'suggested' ? { ...existingProp.size_cm } : {})
  const [photos, setPhotos] = useState<File[]>([])
  const [selectedRefs, setSelectedRefs] = useState<number[]>([])
  const [photoError, setPhotoError] = useState('')
  const [drafts, setDrafts] = useState<ModelDraft[] | null>(null)
  const [draftsError, setDraftsError] = useState('')
  const [draft, setDraft] = useState<ModelDraft | null>(null)
  const [activeId, setActiveId] = useState(initialDraftId || 0)
  const [retry, setRetry] = useState(0)
  const [submitting, setSubmitting] = useState(false)
  const [requestError, setRequestError] = useState('')
  const [pollError, setPollError] = useState('')
  const file = useRef<HTMLInputElement>(null)
  const alive = useRef(true)
  const submitLock = useRef(false)
  const active = modes[mode]
  const sizeValid = Object.values(size).every(n => n === undefined || (n >= 0.001 && n <= 10000))
  const sourcePhotos = (target?.refs || []).filter(r => r.source === 'upload' && r.status !== 'discarded')
  const photoCount = photos.length + selectedRefs.length
  const targetPending = !!draft?.prop_id && target?.id !== draft.prop_id

  useEffect(() => { alive.current = true; return () => { alive.current = false } }, [])
  useEffect(() => {
    if (!targetPending || !draft?.prop_id) return
    let current = true
    setTargetError('')
    propApi.get(draft.prop_id).then(p => { if (current) setTarget(p) }).catch(e => { if (current) setTargetError(errText(e)) })
    return () => { current = false }
  }, [targetPending, draft?.prop_id, retry])
  useEffect(() => {
    if (!editable || activeId) return
    const controller = new AbortController()
    setDrafts(null); setDraftsError('')
    modelApi.drafts(controller.signal, target?.id).then(items => { if (!controller.signal.aborted) setDrafts(items) })
      .catch(e => { if (!controller.signal.aborted) setDraftsError(errText(e)) })
    return () => controller.abort()
  }, [editable, activeId, retry, target?.id])
  useEffect(() => {
    if (!editable || !activeId) return
    const controller = new AbortController()
    let timer = 0
    const poll = async () => {
      try {
        const current = await modelApi.draft(activeId, controller.signal)
        if (controller.signal.aborted) return
        setDraft(current)
        if (current.status === 'queued' || current.status === 'running') timer = window.setTimeout(poll, 1800)
      } catch (e) { if (!controller.signal.aborted) setPollError(errText(e)) }
    }
    setPollError('')
    void poll()
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [editable, activeId, retry])

  const addPhotos = (files: FileList) => {
    const list = Array.from(files)
    if (list.some(f => !/^image\/(jpeg|png|webp)$/.test(f.type))) { setPhotoError('请选择 JPG、PNG 或 WebP 图片。'); return }
    if (photoCount + list.length > 4) { setPhotoError('最多添加 4 张实拍。'); return }
    if (list.some(f => f.size > 20 * MiB) || [...photos, ...list].reduce((total, f) => total + f.size, 0) >= 32 * MiB) {
      setPhotoError('单张实拍须小于等于 20 MB，合计须小于 32 MB。'); return
    }
    setPhotoError('')
    setPhotos(old => [...old, ...list])
  }
  const start = async () => {
    if (!editable || submitLock.current) return
    submitLock.current = true
    setSubmitting(true); setRequestError('')
    try {
      const reused = mode === 'photo' ? await Promise.all(selectedRefs.map(async id => {
        const ref = sourcePhotos.find(r => r.id === id)
        if (!ref) throw new Error('所选实拍已不可用，请重新选择。')
        const response = await fetch(ref.url, { credentials: 'same-origin' })
        if (!response.ok) throw new Error(`读取${PROP_VIEWS[ref.view]}实拍失败，请重试或重新上传。`)
        const blob = await response.blob()
        if (!/^image\/(jpeg|png|webp)$/.test(blob.type)) throw new Error('实拍文件格式不可用，请重新上传。')
        return new File([blob], `${PROP_VIEWS[ref.view]}-${id}.${blob.type === 'image/jpeg' ? 'jpg' : blob.type.split('/')[1]}`, { type: blob.type })
      })) : []
      const images = mode === 'photo' ? [...reused, ...photos] : []
      if (images.some(f => f.size > 20 * MiB) || images.reduce((sum, f) => sum + f.size, 0) >= 32 * MiB) throw new Error('单张实拍须小于等于 20 MB，合计须小于 32 MB。')
      const d = await modelApi.suggest({ mode, prompt: prompts[mode].trim(), shop_id: target ? target.shop_id : shop, known_size_cm: size, ...(target ? { prop_id: target.id } : {}) }, images)
      if (alive.current) { setDraft(d); setActiveId(d.id) }
    } catch (e) { if (alive.current) setRequestError(errText(e)) }
    finally { submitLock.current = false; if (alive.current) setSubmitting(false) }
  }
  const openDraft = (d: ModelDraft) => {
    setMode(d.mode); setPrompts(old => ({ ...old, [d.mode]: d.prompt })); setShop(d.shop_id)
    setSize(d.known_size_cm || {}); setPhotos([]); setSelectedRefs([]); setPhotoError(''); setRequestError('')
    setDraft(null); setActiveId(d.id)
  }
  const back = () => {
    if (draft) {
      setMode(draft.mode); setPrompts(old => ({ ...old, [draft.mode]: draft.prompt })); setShop(draft.shop_id)
      setSize(draft.known_size_cm || {})
    }
    setActiveId(0); setDraft(null); setPollError(''); setRequestError('')
  }
  const retryGeneration = async () => {
    if (!editable || draft?.status !== 'failed' || submitLock.current) return
    submitLock.current = true
    setSubmitting(true); setRequestError('')
    try {
      const current = await modelApi.retry(draft.id, draft.job_id)
      if (alive.current) { setDraft(current); setRetry(n => n + 1) }
    } catch (e) {
      if (alive.current) {
        setRequestError(errText(e))
        if (e instanceof ApiError && e.status === 409) setRetry(n => n + 1)
      }
    } finally { submitLock.current = false; if (alive.current) setSubmitting(false) }
  }
  const showConfirmed = async () => {
    if (!draft?.confirmed_prop_id || submitLock.current) return
    submitLock.current = true
    setSubmitting(true); setRequestError('')
    try {
      const prop = await propApi.get(draft.confirmed_prop_id)
      if (alive.current) onSaved(prop)
    } catch (e) { if (alive.current) setRequestError(errText(e)) }
    finally { submitLock.current = false; if (alive.current) setSubmitting(false) }
  }

  if (editable && draft?.status === 'done' && draft.spec && !targetPending) return <ModelForm key={draft.id} initial={{ name: target?.name || draft.name, description: target?.description || draft.description, spec: draft.spec }} draft={draft} editable onBack={back} onClose={onClose} onSaved={onSaved} />
  const live = draft?.status === 'queued' || draft?.status === 'running'
  return <Drawer title={title(target ? `${target.model ? '重新创建白模' : '创建白模'} · ${target.name}` : packaging ? '新建包装盒 / 托盘' : '新建道具')} width={600} onClose={() => { if (!submitLock.current) onClose() }} foot={<>
    {editable && activeId > 0 && <button type="button" className="btn btn-ghost" disabled={submitting || targetPending} onClick={back}><ArrowLeft />{draft?.status === 'failed' ? '修改创建条件' : '返回创建'}</button>}
    <span className="grow" />
    <button type="button" className="btn btn-secondary" disabled={submitting} onClick={onClose}>{live ? '稍后查看' : '关闭'}</button>
    {editable && (draft?.status === 'confirmed' && draft.confirmed_prop_id ? <button type="button" className="btn btn-primary" disabled={submitting} onClick={showConfirmed}>查看道具</button>
      : draft?.status === 'failed' && !targetPending && !pollError ? <button type="button" className="btn btn-primary" disabled={submitting} onClick={retryGeneration}>
        {submitting ? <LoaderCircle className="model-spinner" /> : <RotateCw />}{submitting ? '检查连接中…' : '重试生成'}
      </button>
      : !activeId && <button type="button" className="btn btn-primary" disabled={submitting || !sizeValid || (mode === 'photo' ? !photoCount : !prompts[mode].trim())} onClick={start}>
        {submitting ? <LoaderCircle className="model-spinner" /> : <Sparkles />}{submitting ? '提交中…' : '生成模型草稿'}
      </button>)}
  </>}>
    {!editable ? <ModelMessage failed>当前账号没有新建道具权限。</ModelMessage> : <div className="model-form">
      {activeId ? <>
        <div className="model-section-head"><b>{draft ? modes[draft.mode].title : '模型草稿'}</b>{draft && <span className="help model-scope">{shops.find(s => s.id === draft.shop_id)?.name || (draft.shop_id ? `店铺 ${draft.shop_id}` : '所有店铺通用')}</span>}</div>
        {targetPending ? targetError ? <ModelMessage failed>{targetError} <button type="button" className="btn btn-ghost btn-sm" onClick={() => setRetry(n => n + 1)}>重试读取道具</button></ModelMessage> : <span className="help" role="status">读取原道具资料…</span>
          : pollError ? <ModelMessage failed>{pollError} <button type="button" className="btn btn-ghost btn-sm" onClick={() => setRetry(n => n + 1)}>重试读取</button></ModelMessage>
          : draft?.status === 'failed' ? <ModelMessage failed>模型生成失败。{requestError || draft.error}</ModelMessage>
          : draft?.status === 'confirmed' ? <ModelMessage>此草稿已保存为道具。</ModelMessage>
          : draft?.status === 'done' ? <ModelMessage failed>草稿缺少模型参数，请重新创建。</ModelMessage>
          : <div className="model-job" role="status"><LoaderCircle size={18} className="model-spinner" /><div><b>{draft?.status === 'running' ? '模型草稿生成中' : draft ? '等待生成模型草稿' : '读取模型草稿中'}</b><span className="help">可关闭抽屉，稍后从未确认草稿继续。</span></div></div>}
        {draft?.prompt && <span className="model-prompt-copy">{draft.prompt}</span>}
      </> : <>
        <div className="model-section-head"><b>创建方式</b>{!target && onReference && <button type="button" className="btn btn-ghost btn-sm" disabled={submitting} onClick={onReference}>仅使用参考图</button>}</div>
        {target && <span className="help">确认后更新「{target.name}」的模型与参考视角。</span>}
        <div className="model-modes" role="group" aria-label="创建方式">{(Object.entries(modes) as [ModelMode, typeof active][]).map(([key, m]) => <button type="button" className={'btn btn-secondary' + (mode === key ? ' model-mode-active' : '')} aria-pressed={mode === key} disabled={submitting} key={key} onClick={() => { setMode(key); setRequestError('') }}><m.icon />{m.title}</button>)}</div>
        {mode === 'photo' && <div className="form-field">
          <span className="label req">实拍照片 <span className="t3 mono">{photoCount}/4</span></span>
          {sourcePhotos.length > 0 && <div className="model-photos">{sourcePhotos.map(r => <label className="filter-opt" key={r.id}><input type="checkbox" className="check" checked={selectedRefs.includes(r.id)} disabled={submitting || (!selectedRefs.includes(r.id) && photoCount >= 4)} onChange={e => { setSelectedRefs(ids => e.target.checked ? [...ids, r.id] : ids.filter(id => id !== r.id)); setPhotoError('') }} />已上传 · {PROP_VIEWS[r.view]} <span className="mono t3">#{r.id}</span></label>)}</div>}
          <div className="model-photos">{photos.map((photo, i) => <div className="model-photo" key={`${i}-${photo.name}`}><span className="ellipsis" title={photo.name}>{photo.name}</span><button type="button" className="btn btn-ghost btn-icon btn-sm" disabled={submitting} aria-label={`移除第 ${i + 1} 张照片`} onClick={() => { setPhotos(old => old.filter((_, j) => i !== j)); setPhotoError('') }}><X /></button></div>)}</div>
          <button type="button" className="btn btn-secondary btn-sm" disabled={submitting || photoCount >= 4} onClick={() => file.current?.click()}><ImagePlus />添加实拍</button>
          <input ref={file} type="file" hidden multiple accept="image/jpeg,image/png,image/webp" onChange={e => { if (e.target.files?.length) addPhotos(e.target.files); e.target.value = '' }} />
          {photoError ? <ModelMessage failed>{photoError}</ModelMessage> : <span className="help">正面和侧面照片有助于还原结构。尺寸请按实测值填写。</span>}
        </div>}
        <Field label={active.label} req={mode !== 'photo'}><textarea className="textarea" rows={3} maxLength={1000} disabled={submitting} value={prompts[mode]} placeholder={active.placeholder} onChange={e => setPrompts({ ...prompts, [mode]: e.target.value })} /></Field>
        <div className="form-field"><span className="label">已知尺寸（cm，可选）</span><SizeFields size={size} disabled={submitting} onChange={setSize} />
          {!sizeValid ? <span className="danger-text fs-12">尺寸须在 0.001–10000 cm 内。</span> : <span className="help">空白项会生成建议值，保存前可调整。</span>}
        </div>
        <Field label="适用店铺"><select className="input" disabled={submitting || !!target} value={(target ? target.shop_id : shop) || 0} onChange={e => setShop(Number(e.target.value) || null)}><option value={0}>所有店铺通用</option>{shops.map(s => <option key={s.id} value={s.id}>{s.name}</option>)}</select></Field>
        {draftsError ? <ModelMessage failed>草稿读取失败。{draftsError} <button type="button" className="btn btn-ghost btn-sm" disabled={submitting} onClick={() => setRetry(n => n + 1)}>重试</button></ModelMessage>
          : !drafts ? <span className="help" role="status">读取未确认草稿…</span> : drafts.length > 0 && <div className="model-drafts">
            <Field label="继续未确认草稿"><select className="input" value="" disabled={submitting} onChange={e => { const next = drafts.find(d => d.id === Number(e.target.value)); if (next) openDraft(next) }}>
              <option value="">选择草稿（{drafts.length}）</option>{drafts.map(d => <option value={d.id} key={d.id}>{d.status === 'done' ? '待确认' : d.status === 'failed' ? '生成失败' : d.status === 'running' ? '生成中' : '等待生成'} · {(d.name || d.prompt || modes[d.mode].title).slice(0, 44)} · #{d.id}</option>)}
            </select></Field>
          </div>}
      </>}
      {requestError && (!activeId || draft?.status === 'confirmed') && <ModelMessage failed>{requestError}</ModelMessage>}
    </div>}
  </Drawer>
}
