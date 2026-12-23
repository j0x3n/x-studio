import { api } from './api'
import type { Job } from './types'

// 道具库：道具设定卡（名称、种类、外观、真实尺寸）+ 锁定的参考图（正面 + 补的角度）
export type PropView = 'main' | 'left' | 'right' | 'top' | 'back' | 'bottom' | 'other'
export type PropRef = { id: number; view: PropView; source: 'upload' | 'ai' | 'model'; status: 'candidate' | 'locked' | 'discarded'; url: string; width: number; height: number; prompt?: string; model?: string; created_at: string }
export type SizeCM = { w?: number; d?: number; h?: number }
export type ModelMode = 'description' | 'recommend' | 'photo'
export type ModelShape = 'box' | 'hinged_box' | 'tray' | 'cylinder' | 'platform' | 'table'
export type Point3 = [number, number, number]
export type ModelSpec = { shape: ModelShape; size_cm: SizeCM; wall_cm?: number; radius_cm?: number; lid_angle?: number; top_cm?: number; leg_cm?: number; color?: string }
export type ModelCamera = { yaw: number; pitch: number; span_cm: number; target: Point3 }
export type ModelMesh = { vertices: Point3[]; triangles: Point3[] }
export type MeshPreview = { mesh: ModelMesh; camera: ModelCamera }
export type ModelRecord = { version: number; spec: ModelSpec; source: ModelMode | 'manual'; size_basis: 'suggested' | 'provided'; confirmed_at: string }
export type ModelDraft = {
  id: number; job_id: number; status: 'queued' | 'running' | 'done' | 'failed' | 'confirmed'; mode: ModelMode
  prompt: string; shop_id: number | null; prop_id?: number; revision?: number; known_size_cm?: SizeCM | null
  name: string; description: string; spec: ModelSpec | null; size_basis: ModelRecord['size_basis']; warnings: string[]
  error: string; created_at: string; confirmed_prop_id?: number
}
export type AppearanceAngle = Exclude<PropView, 'other'>
export type AppearanceCount = 1 | 2 | 3
export type AppearanceView = { view: AppearanceAngle; ref_id: number; url: string; width: number; height: number; camera: ModelCamera; sha256: string }
export type AppearanceSet = {
  id: number; prop_id: number; model_version: number; description: string; reference_ref_id?: number | null
  batch_id?: number; variant_index?: number; variant_count?: AppearanceCount
  status: 'preview_pending' | 'preview_ready' | 'views_pending' | 'ready' | 'confirmed' | 'failed'
  job_id?: number; error?: string; needs_view_regeneration?: boolean; needs_bottom_view?: boolean; active: boolean; views: AppearanceView[]; created_at: string
}
export type Prop = {
  id: number; shop_id: number | null; name: string; kind: string; description: string; size_cm: SizeCM
  cover_ref_id: number | null; cover_url: string; locked_views: Partial<Record<PropView, number>>; archived: boolean
  refs?: PropRef[]; model?: ModelRecord | null; appearance_id?: number | null; created_at: string; updated_at: string
}
export type PropInput = Pick<Prop, 'name' | 'kind' | 'description' | 'size_cm' | 'shop_id'>

export const PROP_KINDS: Record<string, string> = { table: '桌面台面', container: '包装盒 / 托盘', fabric: '布料', plant: '花植', backdrop: '背景板', ornament: '小摆件', other: '其他' }
export const PROP_VIEWS: Record<PropView, string> = { main: '正面', left: '左侧', right: '右侧', top: '正上方', back: '后侧', bottom: '底面', other: '另一角度' }
export const ANGLES: PropView[] = ['left', 'right', 'top', 'back', 'other']

export const sizeText = (s: SizeCM) => [s.w && `宽 ${s.w}`, s.d && `深 ${s.d}`, s.h && `高 ${s.h}`].filter(Boolean).join(' × ') + (s.w || s.d || s.h ? ' cm' : '')

const norm = (p: Prop): Prop => ({ ...p, size_cm: p.size_cm || {}, locked_views: p.locked_views || {}, refs: p.refs || [] })

export const modelApi = {
  drafts: (signal: AbortSignal, propId?: number) => api<{ items: ModelDraft[] }>('/api/prop-models' + (propId ? `?prop_id=${propId}` : ''), { signal }).then(r => (r.items || []).filter(d => (propId ? d.prop_id === propId : !d.prop_id) && d.status !== 'confirmed')),
  draft: (id: number, signal: AbortSignal) => api<{ draft: ModelDraft }>(`/api/prop-models/${id}`, { signal }).then(r => r.draft),
  retry: (id: number, jobId: number) => api<{ draft: ModelDraft }>(`/api/prop-models/${id}/retry`, { body: { job_id: jobId } }).then(r => r.draft),
  suggest: (body: { mode: ModelMode; prompt: string; shop_id: number | null; known_size_cm: SizeCM; prop_id?: number }, photos: File[]) => {
    const form = new FormData()
    form.append('input', JSON.stringify(body))
    photos.forEach(file => form.append('photos', file))
    return api<{ draft: ModelDraft; job_id: number }>('/api/prop-models', { form }).then(r => r.draft)
  },
  preview: (spec: ModelSpec, signal: AbortSignal) => api<MeshPreview>('/api/prop-models/preview', { body: { spec }, signal }),
  confirm: (id: number, body: { name: string; description: string; spec: ModelSpec; revision?: number }) => api<{ prop: Prop }>(`/api/prop-models/${id}/confirm`, { body }).then(r => norm(r.prop)),
  mesh: (id: number, signal: AbortSignal) => api<MeshPreview & { model: ModelRecord }>(`/api/props/${id}/model/mesh`, { signal }),
  revise: (id: number, body: { name: string; description: string; spec: ModelSpec; expected_version: number }) => api<{ prop: Prop }>(`/api/props/${id}/model`, { body }).then(r => norm(r.prop)),
}

const appearancePath = (prop: number) => `/api/props/${prop}/appearances`
const appearanceItems = (items: AppearanceSet[]) => items.map(a => ({ ...a, views: a.views || [] }))
type AppearanceJob = { appearance: AppearanceSet; items?: AppearanceSet[]; job_id: number }
export const appearanceApi = {
  list: (prop: number, signal: AbortSignal) => api<{ items: AppearanceSet[] }>(appearancePath(prop), { signal }).then(r => appearanceItems(r.items || [])),
  preview: (prop: number, body: { description: string; count: AppearanceCount; reference_ref_id?: number }) => api<AppearanceJob>(appearancePath(prop), { body }).then(r => appearanceItems(r.items?.length ? r.items : [r.appearance])),
  views: (prop: number, appearance: number, regenerate = false) => api<AppearanceJob>(`${appearancePath(prop)}/${appearance}/views`, { body: regenerate ? { regenerate: true } : {} }).then(r => appearanceItems([r.appearance])[0]),
  confirm: (prop: number, appearance: number) => api<{ prop: Prop }>(`${appearancePath(prop)}/${appearance}/confirm`, { body: {} }).then(r => norm(r.prop)),
}

export const propApi = {
  list: (p: { archived?: boolean; kind?: string; q?: string } = {}) => {
    const qs = new URLSearchParams({ archived: p.archived ? '1' : '0' })
    if (p.kind) qs.set('kind', p.kind)
    if (p.q) qs.set('q', p.q)
    return api<{ items: Prop[] }>('/api/props?' + qs).then(r => (r.items || []).map(norm))
  },
  get: (id: number) => api<{ prop: Prop }>(`/api/props/${id}`).then(r => norm(r.prop)),
  create: (body: PropInput) => api<{ prop: Prop }>('/api/props', { body }).then(r => norm(r.prop)),
  patch: (id: number, body: Partial<PropInput> & { archived?: boolean }) => api<{ prop: Prop }>(`/api/props/${id}`, { method: 'PATCH', body }).then(r => norm(r.prop)),
  // 被场景用着时只归档（archived=true），否则真删
  remove: (id: number) => api<{ archived?: boolean; deleted?: boolean }>(`/api/props/${id}`, { method: 'DELETE' }),
  upload: (id: number, file: File, view: PropView, lock: boolean) => { const form = new FormData(); form.append('file', file); form.append('view', view); if (lock) form.append('lock', 'true'); return api(`/api/props/${id}/refs`, { form }) },
  lock: (id: number, ref: number) => api<{ prop: Prop }>(`/api/props/${id}/refs/${ref}/lock`, { method: 'POST' }).then(r => norm(r.prop)),
  discard: (id: number, ref: number) => api<{ prop: Prop }>(`/api/props/${id}/refs/${ref}/discard`, { method: 'POST' }).then(r => norm(r.prop)),
  generate: (id: number, count: number, extra: string) => api<{ job_id: number; job: Job }>(`/api/props/${id}/generate`, { body: { count, extra } }),
  views: (id: number, views: PropView[]) => api<{ job_id: number; job: Job }>(`/api/props/${id}/views`, { body: { views } })
}
