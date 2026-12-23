import { api, qs } from './api'

export const CATEGORIES = ['耳饰', '项链', '手链', '耳骨夹', '戒指', '胸针'] as const

export type SourcingPool = 'main' | 'backup' | 'eliminated'
export type SourcingStatus = 'pending' | 'quoted' | 'taken' | 'skip'

export const POOL_LABEL: Record<string, string> = {
  main: '主推',
  backup: '替补',
  active: '全部在选',
  eliminated: '淘汰复盘',
}

export const STATUS_LABEL: Record<string, string> = {
  pending: '待拿样',
  quoted: '已询价',
  taken: '已拿样',
  skip: '放弃',
}

export const STATUS_PILL: Record<string, string> = {
  pending: 'pill-neutral',
  quoted: 'pill-info',
  taken: 'pill-success',
  skip: 'pill-danger',
}

export const LINK_KIND_LABEL: Record<string, string> = {
  source: '原型来源',
  xhs_crosscheck: '小红书验证',
  supplier_1688: '1688 货源',
  competitor: '竞品链接',
  reference: '参考链接',
  custom: '自定义',
}

export const MEDIA_KIND_LABEL: Record<string, string> = {
  prototype: '原型图',
  extra: '细节图',
  stall_photo: '档口实拍',
  rx_png: '拍立淘·热销',
  zh_png: '拍立淘·综合',
}

export type SourcingSettings = {
  id: number
  title: string
  launch_date: string
  last_launch_date: string
  budget_cap_cny: number
  pkg_budget_cny: number
  reserve_note: string
  category_targets: Record<string, number>
  leak_blacklist: string[]
  updated_at: string
}

export type SourcingSettingsResp = {
  settings: SourcingSettings
  quote_host: string
  quote_url: string
}

export type ItemLink = {
  id: number
  item_id: number
  legacy_id?: number
  label: string
  url: string
  kind: string
  created_at: string
}

export type ItemMedia = {
  id: number
  item_id: number
  legacy_id?: number
  kind: string
  label: string
  file_path: string
  width: number
  height: number
  sort_order: number
  created_by?: number
  created_at: string
}

export type NoteLog = {
  id: number
  item_id: number
  legacy_id?: number
  user_id?: number
  author: string
  content: string
  created_at: string
}

export type QuoteLog = {
  id: number
  item_id: number
  slot: string
  quote_low: number | null
  quote_high: number | null
  note: string
  ip: string
  user_agent: string
  created_at: string
}

export type Competitor = {
  tab: string
  rank: number
  shop_name: string
  price_cny: number
  sales_text: string
  sales_est: number
  title_seen: string
  material_label: string
  is_match: string
}

export type XHSMetrics = {
  url?: string
  likes?: number
  collects?: number
  comments?: number
  buy_intent_comments?: number
  comments_inspected?: number
  publish_date?: string
  is_merchant?: boolean
  checked_on?: string
  comment_samples?: string[]
}

export type XHSCrosscheck = {
  found?: boolean
  url?: string
  title?: string
  match?: string
  likes?: number
  collects?: number
  comments?: number
  buy_intent_comments?: number
  publish_date?: string
  is_merchant?: boolean
  checked_on?: string
  comment_samples?: string[]
  queries?: string[]
}

export type CategoryGap = {
  category: string
  count: number
  target_share: number
  target_count: number
  gap: number
}

export type RecentSupplierQuote = {
  id: number
  slot: string
  cn_name: string
  category: string
  quote_low: number | null
  quote_high: number | null
  note: string
  updated_at: string
}

export type BudgetSummary = {
  main_count: number
  backup_count: number
  eliminated_count: number
  active_count: number
  p0_count: number
  p0_pending_count: number
  taken_count: number
  quoted_count: number
  pending_quote_count: number
  quoted_not_taken_count: number
  supplier_quoted_count: number
  skip_count: number
  earrings_main: number
  bracelets_main: number
  necklaces_main: number
  category_counts: Record<string, number>
  gaps: CategoryGap[]
  inbox_count: number
  queued_count: number
  feed_pending_count: number
  early_trend_due: number
  week_start: string
  week_items_added: number
  month_items_added: number
  week_candidates_added: number
  week_taken: number
  week_supplier_quoted: number
  week_products_created: number
  last_sourcing_at: string
  days_since_sourcing: number | null
  last_listing_at: string
  days_since_listing: number | null
  last_listing_source: '' | 'published' | 'manual' | 'product'
  last_supplier_quote_at: string
  days_since_supplier_quote: number | null
  recent_supplier_quotes: RecentSupplierQuote[]
  planned_low: number
  planned_mid: number
  planned_high: number
  effective_low: number
  effective_mid: number
  effective_high: number
  freight_total: number
  pkg_budget: number
  grand_total_low: number
  grand_total_mid: number
  grand_total_high: number
  budget_cap: number
  bulk_main_low: number
  bulk_main_mid: number
  bulk_main_high: number
  backup_planned_low: number
  backup_planned_high: number
  over_cap_high: boolean
  over_cap_mid: boolean
}

export type SourcingItem = {
  id: number
  slot: string
  pool: SourcingPool
  category: string
  sort_ord: number
  cn_name: string
  orig_title: string
  platform: string
  source_id: string
  merged_id: string
  craft_mode: string
  role: string
  metal_tone: string
  priority: string
  priority_old: string
  priority_note: string
  score_10: number
  status: SourcingStatus
  stall_name: string
  stall_contact: string
  sample_cost_low: number
  sample_cost_high: number
  sample_cost_mid: number
  bulk_cost_low: number
  bulk_cost_high: number
  bulk_cost_mid: number
  quality_tier_notes: string
  actual_quote_low: number | null
  actual_quote_high: number | null
  freight_cny: number
  qty: number
  supplier_quote_low: number | null
  supplier_quote_high: number | null
  supplier_note: string
  supplier_updated_at: string
  retail_price: number
  fixed_cost: number
  bid_keyword: string
  ad_cost_est: number
  wxt_metric: string
  asian_fit_note: string
  zhuji_specs: string
  supplier_specs: string
  title_template: string
  shoot_note: string
  match_level: string
  opportunity_code: string
  rexiao_min_price: number
  rexiao_max_sales: string
  evidence_summary: string
  elim_reason: string
  v3_reeval_note: string
  notes: string
  competitors: Competitor[]
  xhs_metrics?: XHSMetrics
  xhs_crosscheck?: XHSCrosscheck
  priority_audit?: Record<string, unknown>
  candidate_id?: number
  batch_date: string
  cjk_style_tag: string
  cjk_fit_score: number
  cjk_fit_detail?: Record<string, unknown>
  craft_grade: string
  adapt_note: string
  trend_stage: string
  recheck_due_on: string
  product_id?: number
  created_by?: number
  created_at: string
  links: ItemLink[]
  media: ItemMedia[]
  note_count: number
  organic_sample_low: number
  organic_sample_high: number
  paid_sample_low: number
  paid_sample_high: number
  organic_bulk_low: number
  organic_bulk_high: number
  paid_bulk_low: number
  paid_bulk_high: number
  effective_low: number
  effective_high: number
  is_over_budget: boolean
  updated_at: string
}

export type BundleImportReport = {
  items_inserted: number
  items_updated: number
  items_skipped: number
  links_inserted: number
  media_inserted: number
  notes_inserted: number
  quote_logs_added: number
  main_count: number
  backup_count: number
  eliminated_count: number
  p0_active_count: number
  supplier_quoted: number
  links_count: number
  media_count: number
  notes_count: number
  reconciled: boolean
  diffs?: string[]
}

export type SelectionImportResult = {
  main_imported: number
  backup_imported: number
  eliminated_imported: number
  updated_existing: number
}

// 格式化与显示辅助
export function fmtMoney(n: number | null | undefined): string {
  const v = Number(n ?? 0)
  if (!Number.isFinite(v)) return '0'
  return Number.isInteger(v) ? String(v) : v.toFixed(1)
}

export function fmtRange(lo: number, hi: number): string {
  const a = Number(lo ?? 0)
  const b = Number(hi ?? 0)
  return a === b ? `¥${fmtMoney(a)}` : `¥${fmtMoney(a)}–¥${fmtMoney(b)}`
}

export function fmtOptRange(lo: number | null | undefined, hi: number | null | undefined): string {
  if (lo == null && hi == null) return ''
  const a = lo ?? hi ?? 0
  const b = hi ?? a
  return a === b ? `¥${fmtMoney(a)}` : `¥${fmtMoney(a)}–¥${fmtMoney(b)}`
}

export function fmtDateTime(iso: string | undefined): string {
  if (!iso) return ''
  return iso.slice(0, 16).replace('T', ' ')
}

export function priorityKind(it: Pick<SourcingItem, 'pool' | 'priority'>): string {
  if (it.pool === 'eliminated') return 'pill-danger'
  if (it.priority.startsWith('P0')) return 'pill-warning'
  if (it.pool === 'backup') return 'pill-purple'
  return 'pill-info'
}

export function coverMedia(it: Pick<SourcingItem, 'media'>): ItemMedia | null {
  const list = it.media || []
  if (!list.length) return null
  return (
    list.find(m => m.kind === 'prototype') ||
    list.find(m => m.kind !== 'rx_png' && m.kind !== 'zh_png') ||
    list[0]
  )
}

export function hasSupplierQuote(it: Pick<SourcingItem, 'supplier_quote_low' | 'supplier_quote_high'>): boolean {
  return it.supplier_quote_low != null || it.supplier_quote_high != null
}

// 前端拍照预压缩：长边封顶 2048px（不放大），优先 WebP q85，失败回退原文件（服务端仍兜底 EXIF + 2K WebP）
export async function compressPhotoClient(file: File): Promise<File> {
  if (!file.type.startsWith('image/') || file.type === 'image/gif') return file
  const maxSide = 2048
  let bitmap: ImageBitmap | null = null
  let imgEl: HTMLImageElement | null = null
  let width = 0
  let height = 0
  let objectUrl = ''
  try {
    if (typeof createImageBitmap === 'function') {
      bitmap = await createImageBitmap(file)
      width = bitmap.width
      height = bitmap.height
    } else {
      objectUrl = URL.createObjectURL(file)
      imgEl = await new Promise<HTMLImageElement>((resolve, reject) => {
        const el = new Image()
        el.onload = () => resolve(el)
        el.onerror = reject
        el.src = objectUrl
      })
      width = imgEl.naturalWidth
      height = imgEl.naturalHeight
    }
    if (!width || !height) return file
    const longest = Math.max(width, height)
    const scale = longest > maxSide ? maxSide / longest : 1
    const tw = Math.max(1, Math.round(width * scale))
    const th = Math.max(1, Math.round(height * scale))
    // 小于 2K 且已经是小于 1.5MB 的 WebP/JPEG 则直接上传，减少二次有损压缩
    if (scale === 1 && file.size <= 1.5 * 1024 * 1024 && (file.type === 'image/webp' || file.type === 'image/jpeg')) {
      return file
    }
    const canvas = document.createElement('canvas')
    canvas.width = tw
    canvas.height = th
    const ctx = canvas.getContext('2d')
    if (!ctx) return file
    if (bitmap) ctx.drawImage(bitmap, 0, 0, tw, th)
    else if (imgEl) ctx.drawImage(imgEl, 0, 0, tw, th)

    const toBlob = (type: string) => new Promise<Blob | null>(res => canvas.toBlob(res, type, 0.85))
    let blob = await toBlob('image/webp')
    let ext = '.webp'
    if (!blob || blob.type !== 'image/webp') {
      blob = await toBlob('image/jpeg')
      ext = '.jpg'
    }
    if (!blob || blob.size === 0) return file
    const base = file.name.replace(/\.[^.]+$/, '') || 'photo'
    return new File([blob], base + ext, { type: blob.type, lastModified: Date.now() })
  } catch {
    return file
  } finally {
    bitmap?.close()
    if (objectUrl) URL.revokeObjectURL(objectUrl)
  }
}

// API 函数
export const getSummary = () => api<BudgetSummary>('/api/sourcing/summary')

export const listItems = (params: {
  pool?: string
  category?: string
  status?: string
  priority?: string
  q?: string
  sort?: string
} = {}) => api<{ items: SourcingItem[]; total: number }>('/api/sourcing/items' + qs(params))

export const getItem = (id: number) => api<SourcingItem>(`/api/sourcing/items/${id}`)

export const createItem = (body: Partial<SourcingItem>) =>
  api<{ item: SourcingItem; summary: BudgetSummary }>('/api/sourcing/items', { method: 'POST', body })

export const patchItem = (id: number, patch: Record<string, unknown>) =>
  api<{ item: SourcingItem; summary: BudgetSummary }>(`/api/sourcing/items/${id}`, { method: 'PATCH', body: patch })

export const deleteItem = (id: number) =>
  api<{ ok: boolean; summary: BudgetSummary }>(`/api/sourcing/items/${id}`, { method: 'DELETE' })

export const addLink = (itemId: number, body: { label: string; url: string; kind: string }) =>
  api<ItemLink>(`/api/sourcing/items/${itemId}/links`, { method: 'POST', body })

export const updateLink = (id: number, body: { label?: string; url?: string; kind?: string }) =>
  api<ItemLink>(`/api/sourcing/links/${id}`, { method: 'PATCH', body })

export const deleteLink = (id: number) =>
  api<{ ok: boolean }>(`/api/sourcing/links/${id}`, { method: 'DELETE' })

export const listNotes = (itemId: number) => api<NoteLog[]>(`/api/sourcing/items/${itemId}/notes`)

export const addNote = (itemId: number, body: { content: string; author?: string }) =>
  api<NoteLog>(`/api/sourcing/items/${itemId}/notes`, { method: 'POST', body })

export const deleteNote = (id: number) =>
  api<{ ok: boolean }>(`/api/sourcing/notes/${id}`, { method: 'DELETE' })

export const uploadMedia = (itemId: number, file: File, opts?: { kind?: string; label?: string }) => {
  const form = new FormData()
  form.append('file', file)
  if (opts?.kind) form.append('kind', opts.kind)
  if (opts?.label) form.append('label', opts.label)
  return api<ItemMedia>(`/api/sourcing/items/${itemId}/media`, { method: 'POST', form })
}

export const patchMedia = (id: number, body: { label?: string; sort_order?: number }) =>
  api<ItemMedia>(`/api/sourcing/media/${id}`, { method: 'PATCH', body })

export const deleteMedia = (id: number) =>
  api<{ ok: boolean }>(`/api/sourcing/media/${id}`, { method: 'DELETE' })

export const listQuotes = (itemId: number) => api<QuoteLog[]>(`/api/sourcing/items/${itemId}/quotes`)

export function localTodayISO(): string {
  const d = new Date()
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

export const getSettings = () => api<SourcingSettingsResp>('/api/sourcing/settings')

export const patchSettings = (body: Partial<SourcingSettings>) =>
  api<{ settings: SourcingSettings; summary: BudgetSummary }>('/api/sourcing/settings', { method: 'PATCH', body })

export const checkinLaunch = (date?: string) =>
  api<{ last_launch_date: string; settings: SourcingSettings; summary: BudgetSummary }>('/api/sourcing/launch-checkin', {
    method: 'POST',
    body: date ? { date } : {},
  })

export const importBundle = (file: File) => {
  const form = new FormData()
  form.append('file', file)
  return api<BundleImportReport>('/api/sourcing/import/bundle', { method: 'POST', form })
}

export const importSelection = (jsonBody: unknown) =>
  api<SelectionImportResult>('/api/sourcing/import/selection', { method: 'POST', body: jsonBody })
