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

// ---------- P5: 待审池（Candidates）与随手投喂（Feed） ----------
export type CandidateState = 'inbox' | 'queued' | 'inspiration' | 'dismissed' | 'promoted'
export type PailitaoStatus = 'none' | 'queued' | 'done' | 'failed'
export type FeedStatus = 'pending' | 'fetched' | 'failed' | 'ignored'

export const CANDIDATE_STATES: { value: CandidateState; label: string }[] = [
  { value: 'inbox', label: '待审' },
  { value: 'queued', label: '待拍立淘' },
  { value: 'inspiration', label: '灵感' },
  { value: 'dismissed', label: '已跳过' },
  { value: 'promoted', label: '已转正' },
]

export const CANDIDATE_STATE_LABEL: Record<CandidateState, string> = {
  inbox: '待审',
  queued: '待拍立淘',
  inspiration: '灵感',
  dismissed: '已跳过',
  promoted: '已转正',
}

export const CHANNELS: { value: string; label: string }[] = [
  { value: 'xhs', label: '小红书' },
  { value: 'jp', label: '日本' },
  { value: 'kr', label: '韩国' },
  { value: 'cn', label: '国内' },
]

export const CHANNEL_LABEL: Record<string, string> = {
  xhs: '小红书',
  jp: '日本',
  kr: '韩国',
  cn: '国内',
}

export const CHANNEL_PILL: Record<string, string> = {
  xhs: 'pill-danger',
  jp: 'pill-info',
  kr: 'pill-purple',
  cn: 'pill-warning',
}

export const TREND_STAGES: Record<string, { label: string; kind: string }> = {
  EARLY_TREND: { label: '早鸟趋势', kind: 'pill-warning' },
  PROVEN_HOT: { label: '已验证爆款', kind: 'pill-success' },
  NEW_ARRIVAL: { label: '新品初筛', kind: 'pill-info' },
}

export const CRAFT_GRADES: Record<string, { label: string; kind: string }> = {
  A: { label: '工艺 A · 现成易做', kind: 'pill-success' },
  B: { label: '工艺 B · 轻改可做', kind: 'pill-info' },
  C: { label: '工艺 C · 复杂慎选', kind: 'pill-danger' },
}

export const PAILITAO_STATUS_MAP: Record<PailitaoStatus, { label: string; kind: string }> = {
  none: { label: '未排拍立淘', kind: 'pill-neutral' },
  queued: { label: '待跑拍立淘', kind: 'pill-warning' },
  done: { label: '拍立淘已完成', kind: 'pill-success' },
  failed: { label: '拍立淘失败', kind: 'pill-danger' },
}

export const FEED_STATUSES: { value: FeedStatus | 'all'; label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'pending', label: '待抓' },
  { value: 'fetched', label: '已抓' },
  { value: 'failed', label: '失败' },
  { value: 'ignored', label: '忽略' },
]

export const FEED_STATUS_MAP: Record<FeedStatus, { label: string; kind: string }> = {
  pending: { label: '待抓', kind: 'pill-warning' },
  fetched: { label: '已抓', kind: 'pill-success' },
  failed: { label: '失败', kind: 'pill-danger' },
  ignored: { label: '忽略', kind: 'pill-neutral' },
}

export const CJK_DIM_LABELS: { key: string; label: string; max: number }[] = [
  { key: 'asian_tone', label: '显白适配', max: 20 },
  { key: 'daily_wear', label: '日常百搭', max: 20 },
  { key: 'pearl_focus', label: '珍珠表现', max: 20 },
  { key: 'craft_simple', label: '工艺落地', max: 15 },
  { key: 'visual_hook', label: '视觉钩子', max: 15 },
  { key: 'price_fit', label: '价格带', max: 10 },
]

export type CandidateMedia = {
  id: number
  candidate_id: number
  kind: 'source' | 'zh_png' | 'rx_png'
  file_path: string
  download_url?: string
  dhash: string
  ahash: string
  width: number
  height: number
  sort_order: number
  created_at: string
}

export type Candidate = {
  id: number
  batch_date: string
  state: CandidateState
  channel: string
  platform: string
  source_url: string
  url_norm: string
  note_id: string
  title: string
  category: string
  price_hint: number | null
  cjk_style_tag: string
  cjk_fit_score: number
  cjk_fit_detail?: Record<string, unknown>
  craft_grade: string
  adapt_note: string
  trend_stage: string
  recheck_due_on: string
  xhs_metrics?: XHSMetrics
  dedup_info?: Record<string, unknown>
  pailitao_status: PailitaoStatus
  pailitao_result?: Record<string, unknown>
  competitors?: Competitor[]
  promoted_item_id?: number
  promoted_slot?: string
  triaged_by?: number
  triaged_at: string
  prev_state: string
  media: CandidateMedia[]
  created_at: string
  updated_at: string
}

export type CandidateListResp = {
  items: Candidate[]
  total: number
  page: number
  page_size: number
  state_counts: Record<CandidateState, number>
  batches: string[]
}

export type FeedLink = {
  id: number
  url: string
  url_norm: string
  channel: string
  note: string
  status: FeedStatus
  candidate_id?: number
  error: string
  created_by?: number
  author_name?: string
  created_at: string
  fetched_at: string
}

export type FeedListResp = {
  items: FeedLink[]
  total: number
  counts: Record<FeedStatus, number>
}

export type FeedInsertOutcome = {
  url: string
  url_norm?: string
  duplicate: boolean
  reason?: string
  candidate_id?: number
  item_id?: number
  slot?: string
  item?: FeedLink
  error?: string
}

export type FeedSubmitResp = {
  results: FeedInsertOutcome[]
  created: number
  duplicates: number
}

export function extractUrlsFromText(text: string): string[] {
  const re = /https?:\/\/[^\s"'<>，。；、！？”’（）【】《》\]）]+/gi
  const seen = new Set<string>()
  const out: string[] = []
  let m: RegExpExecArray | null
  while ((m = re.exec(text)) !== null) {
    const cleaned = m[0].replace(/[.,;:!?)\]]+$/, '')
    if (cleaned && !seen.has(cleaned)) {
      seen.add(cleaned)
      out.push(cleaned)
    }
  }
  return out
}

export const listCandidates = (params: {
  state?: string
  category?: string
  channel?: string
  batch?: string
  trend_stage?: string
  page?: number
  page_size?: number
}) => {
  const sp = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== null && String(v) !== '') sp.set(k, String(v))
  }
  const q = sp.toString()
  return api<CandidateListResp>('/api/sourcing/candidates' + (q ? '?' + q : ''))
}

export const getCandidate = (id: number) => api<Candidate>(`/api/sourcing/candidates/${id}`)

export const triageCandidate = (id: number, body: { state?: string; undo?: boolean }) =>
  api<{ candidate: Candidate; summary: BudgetSummary }>(`/api/sourcing/candidates/${id}/triage`, {
    method: 'POST',
    body,
  })

export const batchTriageCandidates = (body: { ids: number[]; state: string; undo?: boolean }) =>
  api<{ updated: number; skipped: number; summary: BudgetSummary }>('/api/sourcing/candidates/triage', {
    method: 'POST',
    body,
  })

export const promotePreview = (id: number, pool: 'main' | 'backup', category?: string) => {
  const sp = new URLSearchParams({ pool })
  if (category) sp.set('category', category)
  return api<{ next_slot: string; pool: string; category: string }>(`/api/sourcing/candidates/${id}/promote-preview?${sp.toString()}`)
}

export const promoteCandidate = (id: number, body: { pool: 'main' | 'backup'; category?: string; cn_name?: string; priority?: string }) =>
  api<{ slot: string; item: SourcingItem; candidate: Candidate; summary: BudgetSummary }>(`/api/sourcing/candidates/${id}/promote`, {
    method: 'POST',
    body,
  })

export const listFeed = (status?: string) => {
  const sp = status && status !== 'all' ? `?status=${encodeURIComponent(status)}` : ''
  return api<FeedListResp>('/api/sourcing/feed' + sp)
}

export const submitFeed = (urls: string[], note?: string) =>
  api<FeedSubmitResp>('/api/sourcing/feed', {
    method: 'POST',
    body: { urls, note: note || '' },
  })

export const deleteFeed = (id: number) =>
  api<{ ok: boolean }>(`/api/sourcing/feed/${id}`, { method: 'DELETE' })
