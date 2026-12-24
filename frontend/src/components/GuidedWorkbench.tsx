import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Upload, Sparkles, Loader2 } from 'lucide-react'
import { api, ApiError, qs } from '../lib/api'
import { useAuth } from '../lib/auth'
import { useCategories } from '../lib/categories'
import { errText } from '../lib/toast'
import type { Asset, Product } from '../lib/types'
import { viewsApi } from '../lib/views'
import { creativeApi, HERO_CONCEPTS, HERO_LAYOUT, PACKAGING_DISPLAY_KEY, PACKAGING_DISPLAY_NAME, type BrandDirection, type BrandStyle, type CreativeItem, type HeroBrand, type HeroConcept, type HeroLayout, type MainGroupDemo, type MainVisual, type SetParams } from '../lib/creative'
import { CreativeTab } from './CreativeTab'
import { CreativeScenePicker } from './CreativeScenePicker'
import { HeroBrandPreview } from './HeroLayoutPanel'
import { ProductPlan } from './ProductPlan'
import { useWorkbenchResources, WorkbenchResources } from './WorkbenchResources'
import { AttrFields } from './AttrFields'
import { useLightbox } from './Lightbox'
import { Drawer, Field } from './ui'
import '../styles/workbench.css'

type Recognition = { id: number; status: 'queued' | 'running' | 'done' | 'failed'; error: string; confirmed_at?: string | null; suggestions: { category_id: number | null; name: string; names: string[]; image_brief: string; info: Record<string, unknown>; photos: { asset_id: number; role: string; description: string }[]; recommended_purposes: string[]; missing: string[] } }
const PHOTO_ROLE: Record<string, string> = { overview: '商品全貌', usage: '使用场景', measurement: '尺寸测量', detail: '结构细节', back: '背面', side: '侧面', packaging: '包装', scale: '尺寸', model: '模特参考', other: '商品原图' }
const PURPOSE: Record<string, string> = { hero: '首图', scene: '场景展示', wear: '上身展示', main: '主图', detail: '详情展示', use: '使用场景', spec: '规格参数', model: '模特展示', packaging: '包装展示' }
type RecResponse = { recognition: Recognition | null; revision: string; previous_success?: Recognition }
type ColorVariant = { name: string; asset_id: number }
type DirectionFields = Omit<BrandDirection, 'purpose'>
type PlannedImage = { seq: number; available: boolean; editable?: boolean; missing?: string; direction?: BrandDirection; texts?: CreativeItem['texts']; source_asset_ids: number[] }
type PlanItem = { template_key: string; slot: string; group: 'main' | 'sku' | 'detail'; name: string; purpose: string; product_mode: string; count: number; total_count: number; variants: { name: string; available: boolean; missing: string; source_asset_ids: number[] }[]; template_source: 'product' | 'shop' | 'default'; source_asset_ids: number[]; available: boolean; missing: string; recommended: boolean; reason: string; packaging_source?: 'prop' | 'photo'; texts?: CreativeItem['texts']; demo?: boolean; reuse_item_id?: number; images?: PlannedImage[] }
type Theme = { name: string; source: string; scene_name: string; detail_layout: string; main_ratios: string[] }
const groupOf = (item: PlanItem): 'main' | 'sku' | 'detail' => item.group || (item.slot === 'sku' ? 'sku' : item.slot.startsWith('d') ? 'detail' : 'main')
const supportsHeroConcept = (item: PlanItem) => item.template_key === 'main_hero_stone' && item.slot === 'main1' && item.product_mode === 'redraw'
const sourceName: Record<string, string> = { product: '商品方案', shop: '店铺设置', default: '默认模板' }
const groups = [{ key: 'main', label: '商品主图' }, { key: 'sku', label: '颜色规格图' }, { key: 'detail', label: '商品详情' }] as const
type Recommendation = { id: number; status: 'queued' | 'running' | 'done' | 'failed'; items: PlanItem[]; error: string; brand_context?: { version: number } }
type SavedGroup = { style: MainVisual['style']; items: PlanItem[]; demo?: MainGroupDemo }
type PlanMode = 'main' | 'detail' | 'full'
type PlanResponse = { recommendation: Recommendation | null; revision: string; stale: boolean; previous_success?: Recommendation; theme?: Theme; hero_brand?: HeroBrand | null; brand_style?: BrandStyle | null; adaptive?: boolean; main_group?: SavedGroup & { hero?: { id: number; output_url: string } }; detail_group?: SavedGroup }
type DirectionDraft = { recommendationId: number; templateKey: string; seq: number; label: string; purpose: string; direction: DirectionFields }
const heroDesignOptions = Object.entries(HERO_CONCEPTS)
const directionFields = [{ key: 'composition', label: '构图', limit: 160 }, { key: 'scene', label: '场景', limit: 120 }, { key: 'surface', label: '表面材质', limit: 100 }, { key: 'prop', label: '衬物', limit: 80 }] as const
const usesAdaptivePlanning = (plan?: PlanResponse) => plan?.adaptive ?? !!plan?.brand_style
const defaultPlanMode = (plan?: PlanResponse): PlanMode => usesAdaptivePlanning(plan) ? 'full' : plan?.main_group ? 'main' : plan?.detail_group ? 'detail' : 'full'

function FieldProgress({ text }: { text: string }) {
  return <span className="gw-field-progress" role="status"><Loader2 className="spin" aria-hidden="true" />{text}</span>
}

function PlannedImageDetails({ image, multiple, shown, disabled, onEdit }: { image: PlannedImage; multiple: boolean; shown: string[]; disabled: boolean; onEdit: () => void }) {
  const direction = image.direction
  const purpose = direction?.purpose && !shown.includes(direction.purpose) ? direction.purpose : ''
  const composition = direction?.composition && direction.composition !== purpose && !shown.includes(direction.composition) ? direction.composition : ''
  const context = direction ? [direction.scene, direction.surface, direction.prop].filter(Boolean).join(' · ') : ''
  return <div className="gw-image-direction">
    {multiple ? <strong>第 {image.seq} 张{purpose && ` · ${purpose}`}</strong> : purpose && <p>{purpose}</p>}
    {!image.available && <span className="t3">已略过 · {image.missing || '缺少素材'}</span>}
    {direction && <>
      {composition && <p>{composition}</p>}
      {context && <p className="t3">{context}</p>}
      {image.available && image.editable && <button className="link gw-resource-link" type="button" disabled={disabled} onClick={onEdit}>调整画面</button>}
    </>}
    {!!image.texts?.length && <span className="t3">{image.texts.map(t => t.text).join(' · ')}</span>}
  </div>
}

export function GuidedWorkbench({ product, assets, onChange, more }: { product: Product; assets: Asset[]; onChange: () => Promise<void>; more: React.ReactNode }) {
  const { me, can } = useAuth()
  const { items: cats } = useCategories(true)
  const lightbox = useLightbox()
  const storageKey = `workbench:${me?.user.id || 'anonymous'}:${product.id}`
  const restored = (() => { try { return JSON.parse(localStorage.getItem(storageKey) || '{}') as { step?: number; lid?: number } } catch { return {} } })()
  const [step, setStep] = useState(() => Math.max(0, Math.min(2, restored.step || 0)))
  const [lid, setLid] = useState(() => product.listings.some(l => l.id === restored.lid) ? restored.lid! : product.listings.length === 1 ? product.listings[0].id : 0)
  const planRequest = useRef(0)
  const currentLid = useRef(lid)
  currentLid.current = lid
  const recommendAfterSelection = useRef('')
  const shouldAutoRecommend = (listingId: number, revision: string) => {
    const key = `${storageKey}:recommend:${listingId}:${revision}`
    try { if (sessionStorage.getItem(key)) return false; sessionStorage.setItem(key, '1') } catch { /* storage may be unavailable */ }
    return true
  }
  const [conflict, setConflict] = useState<Product | null>(null)
  const [conflictReviewed, setConflictReviewed] = useState(false)
  useEffect(() => { try { localStorage.setItem(storageKey, JSON.stringify({ step, lid })) } catch { /* storage may be unavailable */ } }, [storageKey, step, lid])
  const [rec, setRec] = useState<RecResponse | null>(null)
  const [recError, setRecError] = useState('')
  const [recognitionSubmitError, setRecognitionSubmitError] = useState('')
  const [recognitionPending, setRecognitionPending] = useState(false)
  const [planState, setPlanState] = useState<{ listingId: number; value?: PlanResponse; error?: string }>()
  const plan = planState?.listingId === lid ? planState.value : undefined
  const planError = planState?.listingId === lid ? planState.error : undefined
  const availableMainGroup = plan?.main_group
  const availableDetailGroup = plan?.detail_group
  const brandStyle = plan?.brand_style
  const adaptivePlanning = usesAdaptivePlanning(plan)
  const [planModeChoice, setPlanModeChoice] = useState<PlanMode | null>(null)
  const planMode = planModeChoice ?? defaultPlanMode(plan)
  const mainGroup = planMode === 'main' ? availableMainGroup : undefined
  const detailGroup = planMode === 'detail' ? availableDetailGroup : undefined
  const savedGroup = mainGroup ?? detailGroup
  const brandPlan = adaptivePlanning && !savedGroup
  const demoChoice = useRef<'main' | 'detail' | null>(null)
  const [demoPending, setDemoPending] = useState(false)
  const [planPending, setPlanPending] = useState<{ listingId: number; token: number } | null>(null)
  const [recommendError, setRecommendError] = useState('')
  const [directionDraft, setDirectionDraft] = useState<DirectionDraft | null>(null)
  const [directionError, setDirectionError] = useState('')
  const revisedSelection = useRef<{ recommendationId: number; keys: string[] } | null>(null)
  const [mainSelected, setMainSelected] = useState<string[]>([])
  const [detailSelected, setDetailSelected] = useState<string[]>([])
  const [fullSelected, setFullSelected] = useState<string[]>([])
  const selected = mainGroup ? mainSelected : detailGroup ? detailSelected : fullSelected
  const setSelected = mainGroup ? setMainSelected : detailGroup ? setDetailSelected : setFullSelected
  const draftKey = `${storageKey}:draft`
  const savedDraft = (() => { try { return JSON.parse(sessionStorage.getItem(draftKey) || 'null') as { name: string; catId: number; info: Record<string, unknown>; revision: string } | null } catch { return null } })()
  const [name, setName] = useState(savedDraft?.name ?? product.name)
  const [catId, setCatId] = useState(savedDraft?.catId ?? product.category_id ?? 0)
  const [info, setInfo] = useState<Record<string, unknown>>(savedDraft?.info ?? { ...product.info })
  const [dirty, setDirty] = useState(!!savedDraft)
  const baseRevision = useRef(savedDraft?.revision || '')
  const touched = useRef(new Set<string>(savedDraft ? ['name', 'category', 'info'] : []))
  useEffect(() => { try { if (dirty) sessionStorage.setItem(draftKey, JSON.stringify({ name, catId, info, revision: baseRevision.current })); else sessionStorage.removeItem(draftKey) } catch { /* storage may be unavailable */ } }, [draftKey, dirty, name, catId, info])
  const applied = useRef(0)
  const [busy, setBusy] = useState('')
  const [message, setMessage] = useState('')
  const [sceneId, setSceneId] = useState(0)
  const [showProductPlan, setShowProductPlan] = useState(false)
  const [heroStyle, setHeroStyle] = useState<SetParams['hero_style'] | ''>('')
  const [heroLayout, setHeroLayout] = useState<HeroLayout>('editorial')
  const [heroConceptChoice, setHeroConceptChoice] = useState<HeroConcept | null>(null)
  const heroConcept = heroConceptChoice ?? availableMainGroup?.style ?? (plan?.hero_brand ? 'navy_showcase' : 'scene')
  const [heroColor, setHeroColor] = useState('')
  const heroConceptDetails = HERO_CONCEPTS[heroConcept]
  const branded = heroConceptDetails.branded
  const [shootingNote, setShootingNote] = useState('')
  const fileRef = useRef<HTMLInputElement>(null)
  const photos = assets.filter(a => a.kind === 'photo' && a.media !== 'video' && !a.stale && (a.effective_source || a.source || 'original') === 'original')
  const currentListing = product.listings.find(l => l.id === lid)
  const legacyColors = Array.isArray(currentListing?.meta?.sku) ? currentListing.meta.sku as { name?: string; asset_id?: number; photo_code?: string }[] : []
  const colorVariants: ColorVariant[] = Array.isArray(info.color_variants)
    ? info.color_variants.filter((v): v is ColorVariant => !!v && typeof v === 'object' && typeof (v as ColorVariant).name === 'string').map(v => ({ name: v.name, asset_id: Number(v.asset_id) || 0 }))
    : [...new Set([...(Array.isArray(info.colors) ? info.colors.filter((v): v is string => typeof v === 'string') : []), ...legacyColors.map(v => v.name || '')].map(v => v.trim()).filter(Boolean))].map(name => {
      const legacy = legacyColors.find(v => v.name?.trim() === name)
      const source = legacy && photos.find(a => legacy.asset_id ? a.id === legacy.asset_id : !!legacy.photo_code && a.code === legacy.photo_code)
      return { name, asset_id: source?.id || 0 }
    })
  const validColors = colorVariants.filter(v => v.name.trim())
  const duplicateColors = new Set(validColors.map(v => v.name.trim().toLocaleLowerCase())).size !== validColors.length
  const incompleteColor = colorVariants.some(v => !v.name.trim())
  const updateColors = (rows: ColorVariant[]) => { edit('info'); setInfo(v => ({ ...v, color_variants: rows, colors: rows.map(row => row.name.trim()).filter(Boolean) })) }
  const current = rec?.recognition
  const suggestion = current?.status === 'done' ? current : rec?.previous_success
  const recognitionMissing = current?.status === 'done' && !current.confirmed_at && !recognitionSubmitError ? current.suggestions?.missing ?? [] : []
  const historicalSuggestion = !!suggestion && (suggestion !== current || !!recognitionSubmitError)
  const photoRole = (asset: Asset) => PHOTO_ROLE[suggestion?.suggestions?.photos?.find(p => p.asset_id === asset.id)?.role || ''] || ''
  const photoOptionLabel = (asset: Asset) => [photoRole(asset), asset.orig_name || '商品原图'].filter(Boolean).join(' · ')
  const latestPlan = plan?.recommendation
  const recognitionWorking = recognitionPending || current?.status === 'queued' || current?.status === 'running'
  const planWorking = !savedGroup && (planPending?.listingId === lid || latestPlan?.status === 'queued' || latestPlan?.status === 'running')
  const shownPlan = latestPlan?.status === 'done' ? latestPlan : plan?.previous_success
  const legacyOptions = !savedGroup && (!brandPlan || (!!shownPlan && !shownPlan.brand_context && !shownPlan.items?.some(i => i.images)))
  const planItems = savedGroup?.items ?? shownPlan?.items ?? []
  const canGeneratePlan = !!savedGroup || (latestPlan?.status === 'done' && !plan?.stale)
  const mainSelectionSource = availableMainGroup
    ? `${lid}:${!!availableMainGroup.demo}:${availableMainGroup.items.filter(i => i.available).map(i => i.template_key).join(',')}`
    : ''
  const detailSelectionSource = availableDetailGroup
    ? `${lid}:${!!availableDetailGroup.demo}:${availableDetailGroup.items.filter(i => i.available).map(i => i.template_key).join(',')}`
    : ''
  const selectedItems = planItems.filter(i => selected.includes(i.template_key) && i.available)
  const heroPlanItem = legacyOptions ? selectedItems.find(supportsHeroConcept) : undefined
  const heroBrand = plan?.hero_brand
  const heroBrandMissing = !!heroPlanItem && !!branded && !heroBrand
  const canConfigureBrand = can('creative.template') && can('admin.shops')
  const shopName = (id: number) => me?.shops.find(s => s.id === id)?.name || `店铺 ${id}`
  const resources = useWorkbenchResources(product.id, lid, currentListing?.shop_id || 0, product.category?.key, step === 1)
  const planActionsBlocked = !!busy || planWorking || demoPending || dirty || resources.dirty || resources.saving
  const canUpdateWithResources = can('creative.run') && !dirty
  const readRec = useCallback(async () => { try { const r = await api<RecResponse>(`/api/products/${product.id}/recognition`); if (!baseRevision.current) baseRevision.current = r.revision; setRec(r); setRecError('') } catch (e) { setRecError(errText(e)) } }, [product.id])
  const readPlan = useCallback(async () => {
    if (!lid) return
    const token = ++planRequest.current
    try {
      const demo = demoChoice.current
      const value = await api<PlanResponse>(`/api/listings/${lid}/content-plan${qs({ demo: demo === 'main' ? 1 : undefined, detail_demo: demo === 'detail' ? 1 : undefined })}`)
      if (token !== planRequest.current || currentLid.current !== lid) return
      setPlanState({ listingId: lid, value })
      return value
    } catch (e) {
      if (token === planRequest.current && currentLid.current === lid) setPlanState({ listingId: lid, error: errText(e) })
    }
  }, [lid])
  useEffect(() => { readRec(); window.addEventListener('xs:recognition-changed', readRec); return () => window.removeEventListener('xs:recognition-changed', readRec) }, [readRec])
  useEffect(() => {
    setPlanState(undefined); setMainSelected([]); setDetailSelected([]); setFullSelected([]); setPlanModeChoice(null); setSceneId(0); setHeroStyle(''); setHeroLayout('editorial'); setHeroConceptChoice(null); setHeroColor(''); setShootingNote(''); setShowProductPlan(false)
    setDirectionDraft(null); setDirectionError(''); setRecommendError(''); revisedSelection.current = null
    demoChoice.current = null
    setDemoPending(false)
    if (!lid) return
    const pendingRevision = recommendAfterSelection.current
    recommendAfterSelection.current = ''
    void readPlan().then(value => {
      if (value && defaultPlanMode(value) === 'full' && pendingRevision && can('creative.run') && !resources.dirty && shouldAutoRecommend(lid, pendingRevision)) void recommend(lid)
    })
  }, [lid, readPlan])
  useEffect(() => { if (!current || !['queued', 'running'].includes(current.status)) return; const t = setInterval(readRec, 2000); return () => clearInterval(t) }, [current, readRec])
  useEffect(() => { if (!planWorking || !latestPlan || !['queued', 'running'].includes(latestPlan.status)) return; const t = setInterval(readPlan, 2000); return () => clearInterval(t) }, [planWorking, latestPlan, readPlan])
  useEffect(() => {
    if (step !== 1 || !lid || planWorking || demoPending || resources.saving || busy === 'direction') return
    const refresh = () => { void resources.reload(); void readPlan() }
    window.addEventListener('focus', refresh)
    return () => window.removeEventListener('focus', refresh)
  }, [step, lid, planWorking, demoPending, resources.saving, resources.reload, readPlan, busy])
  useEffect(() => {
    if (current?.status !== 'done' || !current.suggestions || current.confirmed_at || recognitionPending || recognitionSubmitError || applied.current === current.id) return
    applied.current = current.id
    const s = current.suggestions
    let changed = false
    if (!touched.current.has('name') && (!name || name === '未命名商品') && s.name && s.name !== name) { setName(s.name); changed = true }
    if (!touched.current.has('category') && (!product.name || product.name === '未命名商品') && (!product.category_id || product.category?.key === 'general') && s.category_id && s.category_id !== catId) { setCatId(s.category_id); changed = true }
    if (!touched.current.has('info')) {
      const next = { ...info }
      for (const [k, value] of Object.entries({ ...(s.info || {}), image_brief: s.image_brief })) {
        if ((k === 'colors' || k === 'color_variants') && ((Array.isArray(info.colors) && info.colors.length > 0) || (Array.isArray(info.color_variants) && info.color_variants.length > 0))) continue
        if ((next[k] == null || next[k] === '' || ((k === 'colors' || k === 'color_variants') && Array.isArray(next[k]) && next[k].length === 0)) && value != null && value !== '') { next[k] = value; changed = true }
      }
      if (changed) setInfo(next)
    }
    if (changed) setDirty(true)
  }, [current, recognitionPending, recognitionSubmitError, product.category_id, product.category?.key, product.name]) // Only an unconfirmed current result can fill blanks.
  useEffect(() => { if (availableMainGroup) setMainSelected(availableMainGroup.items.filter(i => i.available).map(i => i.template_key)) }, [mainSelectionSource])
  useEffect(() => { if (availableDetailGroup) setDetailSelected(availableDetailGroup.items.filter(i => i.available).map(i => i.template_key)) }, [detailSelectionSource])
  useEffect(() => {
    if (latestPlan?.status !== 'done') return
    const available = (latestPlan.items || []).filter(i => i.available).map(i => i.template_key)
    const revised = revisedSelection.current
    revisedSelection.current = null
    setFullSelected(revised?.recommendationId === latestPlan.id ? revised.keys.filter(key => available.includes(key)) : available)
  }, [lid, latestPlan?.id, latestPlan?.status])
  const toggleDemo = async (enabled: boolean) => {
    demoChoice.current = enabled ? (detailGroup ? 'detail' : 'main') : null
    setDemoPending(true)
    await readPlan()
    if (currentLid.current === lid) setDemoPending(false)
  }
  const changePlanMode = (mode: PlanMode) => {
    setPlanModeChoice(mode)
    if (demoChoice.current && mode !== demoChoice.current) void toggleDemo(false)
  }
  const recognize = async () => { setRecError(''); setRecognitionSubmitError(''); setRecognitionPending(true); try { const r = await api<RecResponse>(`/api/products/${product.id}/recognition`, { body: {} }); if (!baseRevision.current) baseRevision.current = r.revision; setRec(r) } catch (e) { setRecognitionSubmitError(errText(e)) } finally { setRecognitionPending(false) } }
  const upload = async (files: File[]) => {
    if (!files.length) return
    setBusy('upload'); setMessage('')
    try { await viewsApi.upload(product.id, files); await onChange(); if (!dirty) baseRevision.current = ''; await recognize() } catch (e) { setMessage(`上传失败：${errText(e)}`) } finally { setBusy('') }
  }
  const recommend = async (listingId = lid) => {
    if (!listingId) return
    const token = ++planRequest.current
    setRecommendError('')
    setPlanPending({ listingId, token })
    try {
      const value = await api<PlanResponse>(`/api/listings/${listingId}/content-plan`, { body: {} })
      if (token === planRequest.current && currentLid.current === listingId) setPlanState({ listingId, value })
    } catch (e) {
      if (token === planRequest.current && currentLid.current === listingId) setRecommendError(errText(e))
    } finally {
      setPlanPending(v => v?.token === token ? null : v)
    }
  }
  const openDirection = (item: PlanItem, image: PlannedImage) => {
    if (latestPlan?.status !== 'done' || !image.direction) return
    const { purpose, ...direction } = image.direction
    setDirectionError('')
    setDirectionDraft({ recommendationId: latestPlan.id, templateKey: item.template_key, seq: image.seq, label: (item.images?.length || 0) > 1 ? `${item.name} · 第 ${image.seq} 张` : item.name, purpose, direction })
  }
  const directionIsCurrent = !!directionDraft && latestPlan?.id === directionDraft.recommendationId && canGeneratePlan
  const saveDirection = async () => {
    if (!directionDraft || !directionIsCurrent || planActionsBlocked || !can('creative.run')) return
    const { recommendationId, templateKey, seq, direction } = directionDraft
    const { composition, scene, surface, prop } = direction
    setDirectionError('')
    setBusy('direction')
    ++planRequest.current
    try {
      const value = await api<PlanResponse>(`/api/listings/${lid}/content-plan`, { method: 'PATCH', body: {
        recommendation_id: recommendationId,
        items: [{ template_key: templateKey, seq, direction: { composition: composition.trim(), scene: scene.trim(), surface: surface.trim(), prop: prop?.trim() || '' } }],
      } })
      if (currentLid.current !== lid) return
      ++planRequest.current
      if (value.recommendation) revisedSelection.current = { recommendationId: value.recommendation.id, keys: fullSelected }
      setPlanState({ listingId: lid, value })
      setDirectionDraft(null)
    } catch (e) {
      if (currentLid.current !== lid) return
      if (e instanceof ApiError && e.status === 409) {
        setDirectionError('内容方案已更新，请关闭抽屉后从最新方案重新打开。')
        await readPlan()
      } else setDirectionError(errText(e))
    } finally { setBusy('') }
  }
  const applyResources = () => {
    setMessage('')
    return resources.apply(async refreshed => {
      if (currentLid.current !== lid) return
      const currentPlan = await readPlan()
      if (!refreshed) setMessage('资源已保存，资源设置加载失败，请重试。')
      else if (currentPlan && (planModeChoice ?? defaultPlanMode(currentPlan)) === 'full' && canUpdateWithResources) await recommend()
      else if (currentPlan) setMessage(dirty ? '资源已保存。确认商品资料后可更新内容方案。' : '资源已保存。')
    })
  }
  const productPlanChanged = async () => {
    await onChange()
    if (currentLid.current !== lid) return
    await Promise.all([readPlan(), resources.reload()])
  }
  const focusResource = (slot: string) => {
    const fold = document.querySelector<HTMLDetailsElement>('#gw-resources-settings')
    if (fold) fold.open = true
    const field = document.getElementById(slot === 'd7' ? 'gw-packaging' : 'gw-brand') as HTMLSelectElement | null
    const title = document.getElementById('gw-resources-title')
    title?.scrollIntoView({ block: 'nearest' })
    ;(field && !field.disabled ? field : title)?.focus({ preventScroll: true })
  }
  const confirm = async () => {
    if (!rec || !name.trim() || !catId || duplicateColors || incompleteColor) return
    setBusy('confirm'); setMessage('')
    try {
      const confirmed = await api<{ revision: string }>(`/api/products/${product.id}/recognition/confirm`, { body: { recognition_id: current?.status === 'done' && !current.confirmed_at && !recognitionSubmitError ? current.id : undefined, revision: conflictReviewed ? rec.revision : (baseRevision.current || rec.revision), name: name.trim(), category_id: catId, info: { ...info, color_variants: validColors.map(v => ({ ...v, name: v.name.trim() })), colors: validColors.map(v => v.name.trim()) } } })
      setDirty(false); setConflict(null); baseRevision.current = confirmed.revision; touched.current = new Set(['name', 'category', 'info']); await onChange(); await readRec(); setStep(1)
      if (lid) {
        const currentPlan = await readPlan()
        if (currentPlan && (planModeChoice ?? defaultPlanMode(currentPlan)) === 'full' && can('creative.run') && !resources.dirty && shouldAutoRecommend(lid, confirmed.revision)) await recommend(lid)
      } else recommendAfterSelection.current = confirmed.revision
    } catch (e) { if (e instanceof ApiError && e.status === 409) { setMessage('商品资料已更新，请对照服务器资料核对草稿。'); setConflictReviewed(false); try { const fresh = await api<{ product: Product }>(`/api/products/${product.id}`); setConflict(fresh.product); await readRec() } catch (refreshError) { setMessage(`更新资料加载失败：${errText(refreshError)}`) } } else setMessage(`确认失败：${errText(e)}`) } finally { setBusy('') }
  }
  const generate = async () => {
    if (planActionsBlocked || !lid || !canGeneratePlan || !selectedItems.length || heroBrandMissing) return
    const hasStoneHero = !!heroPlanItem
    const params: SetParams = {
      selected_templates: selected.filter(key => selectedItems.some(i => i.template_key === key)), recommendation_id: savedGroup ? undefined : latestPlan?.id, skip_missing: true, hero_b: false,
      note: legacyOptions ? shootingNote.trim() : undefined, hero_style: legacyOptions && heroStyle ? heroStyle : undefined, scene_id: legacyOptions && sceneId ? sceneId : undefined,
      main_group: mainGroup ? { demo: mainGroup.demo } : undefined,
      detail_group: detailGroup ? { demo: selectedItems.some(i => i.slot === 'd8') ? detailGroup.demo : undefined } : undefined,
      hero_layout: hasStoneHero && !branded ? heroLayout : undefined,
      hero_concept: hasStoneHero && (heroConcept !== 'scene' || !!availableMainGroup) ? heroConcept : undefined,
      hero_color: hasStoneHero && !heroConceptDetails.multiColor ? heroColor : undefined,
    }
    setBusy('generate'); setMessage('')
    try { await creativeApi.create(lid, { parts: [...new Set(selectedItems.map(i => i.slot.startsWith('d') ? 'detail' : 'main'))], params }); setStep(2) } catch (e) { setMessage(`生成失败：${errText(e)}`) } finally { setBusy('') }
  }
  const edit = (key: string) => { if (!baseRevision.current && rec) baseRevision.current = rec.revision; touched.current.add(key); setDirty(true) }
  const selectionGroup = (key: string, keys = selected) => {
    const item = planItems.find(i => i.template_key === key)
    return item ? keys.filter(k => planItems.some(i => i.template_key === k && groupOf(i) === groupOf(item))) : []
  }
  const canReorder = (key: string, delta: number) => { const group = selectionGroup(key), at = group.indexOf(key); return at >= 0 && at + delta >= 0 && at + delta < group.length }
  const reorder = (key: string, delta: number) => setSelected(old => {
    const group = selectionGroup(key, old), at = group.indexOf(key), target = group[at + delta]
    if (at < 0 || !target) return old
    const next = [...old], from = next.indexOf(key), to = next.indexOf(target)
    ;[next[from], next[to]] = [next[to], next[from]]
    return next
  })
  const cat = cats?.find(c => c.id === catId)
  const selectedCount = selectedItems.reduce((sum, i) => sum + (i.count || 0), 0)
  const reuseCount = selectedItems.reduce((sum, i) => sum + (i.reuse_item_id ? i.count || 0 : 0), 0)
  const heroOptionsDisabled = planActionsBlocked || !can('creative.run')
  const adaptiveSelectionDisabled = brandPlan && (heroOptionsDisabled || !canGeneratePlan)
  const theme = plan?.theme
  const compatibilityModes = <div className="segmented" role="group" aria-label="内容范围">
    {availableMainGroup && <button type="button" className={mainGroup ? 'active' : ''} aria-pressed={!!mainGroup} disabled={!!busy || demoPending || (adaptivePlanning && planWorking)} onClick={() => changePlanMode('main')}>主图组</button>}
    {availableDetailGroup && <button type="button" className={detailGroup ? 'active' : ''} aria-pressed={!!detailGroup} disabled={!!busy || demoPending || (adaptivePlanning && planWorking)} onClick={() => changePlanMode('detail')}>详情组</button>}
    <button type="button" className={!savedGroup ? 'active' : ''} aria-pressed={!savedGroup} disabled={!!busy || demoPending} onClick={() => changePlanMode('full')}>{adaptivePlanning ? '品牌方案' : '完整方案'}</button>
  </div>
  const recognitionStatus = recognitionWorking ? '正在识别商品资料…'
    : recognitionSubmitError ? `识别提交失败：${recognitionSubmitError}`
      : current?.status === 'failed' ? `识别失败：${current.error || '请重试'}`
        : current?.status === 'done' ? current.confirmed_at ? '商品资料已确认' : '识别完成 · 请核对商品资料'
          : '上传原图后自动识别商品资料'
  const recognitionFailed = !!recError || (!recognitionWorking && (!!recognitionSubmitError || current?.status === 'failed'))
  return <div className="guided-workbench">
    <div className="gw-head"><div className="gw-steps" role="tablist">{['商品资料', '内容方案', '成品审核'].map((label, i) => <button key={label} role="tab" aria-selected={step === i} className={step === i ? 'active' : ''} disabled={resources.saving || busy === 'direction'} onClick={() => setStep(i)}><span>{i + 1}</span>{label}</button>)}</div><label className="gw-shop">当前店铺<select className="input" value={lid} disabled={resources.saving || busy === 'direction'} onChange={e => setLid(Number(e.target.value))}><option value={0}>选择店铺</option>{product.listings.map(l => <option key={l.id} value={l.id}>{shopName(l.shop_id)}</option>)}</select></label></div>
    {message && <div className="status-note" role="alert">{message}</div>}
    {conflict && <div className="status-note gw-conflict-panel"><strong>服务器当前资料</strong><div>商品名称：{conflict.name} · 商品类型：{conflict.category?.name || cats?.find(c => c.id === conflict.category_id)?.name || '未填写'}</div><div>款式说明：{String(conflict.info?.image_brief || '未填写')}</div>{cats?.find(c => c.id === conflict.category_id)?.attrs.filter(a => a.key !== 'image_brief' && conflict.info?.[a.key] != null && conflict.info[a.key] !== '').map(a => <div key={a.key}>{a.label}：{Array.isArray(conflict.info[a.key]) ? (conflict.info[a.key] as unknown[]).join('、') : String(conflict.info[a.key])}</div>)}<label><input type="checkbox" className="check" checked={conflictReviewed} onChange={e => setConflictReviewed(e.target.checked)} /> 已核对服务器资料，使用当前草稿确认</label></div>}
    {step === 0 && <section className="panel gw-panel">
      <div className={`gw-ai${recognitionFailed ? ' gw-ai-failed' : ''}`}><span role={recognitionFailed ? 'alert' : 'status'}>{recError ? `识别状态加载失败：${recError}` : rec || recognitionPending || recognitionSubmitError ? recognitionStatus : '正在加载识别状态…'}{historicalSuggestion && ' · 以下为上次成功的建议'}</span>{recError ? <button className="link" onClick={readRec}>重试</button> : can('product.edit') && photos.length > 0 && <button className="link" disabled={!!busy || recognitionWorking} onClick={recognize}>重新识别</button>}</div>
      {!!recognitionMissing.length && <ul className="status-note gw-recognition-missing">{recognitionMissing.map(text => <li key={text}>{text}</li>)}</ul>}
      <div className="gw-columns"><div className="gw-stack"><div className="gw-title"><strong>商品原图</strong>{can('asset.upload') && <button className="btn btn-secondary btn-sm" disabled={!!busy} onClick={() => fileRef.current?.click()}><Upload />上传原图</button>}<input ref={fileRef} hidden type="file" accept="image/*" multiple onChange={e => { upload(Array.from(e.target.files || [])); e.currentTarget.value = '' }} /></div>
        {photos.length ? <div className="gw-photos">{photos.map((a, i) => <button key={a.id} className="gw-photo" onClick={() => lightbox(photos.map(x => ({ src: x.url, title: x.orig_name })), i)}><img src={a.url} alt={a.orig_name} /><span>{photoRole(a) || a.orig_name}</span></button>)}</div> : can('asset.upload') ? <button className="gw-empty gw-upload-empty" disabled={!!busy} onClick={() => fileRef.current?.click()}><Upload />上传商品原图</button> : <div className="gw-empty">暂无商品原图 · 无上传权限</div>}
        <label className="form-field"><span className="label gw-field-label">款式说明{recognitionWorking && <FieldProgress text="生成中" />}</span><textarea className="input" aria-label="款式说明" aria-busy={recognitionWorking} rows={4} value={String(info.image_brief || '')} disabled={!can('product.edit')} onChange={e => { edit('info'); setInfo({ ...info, image_brief: e.target.value }) }} placeholder="颜色、外观特征及目标款式" /></label>
        <div className="gw-available"><strong>建议内容</strong><div>{suggestion?.suggestions.recommended_purposes?.length ? suggestion.suggestions.recommended_purposes.map(s => <span className="pill pill-neutral" key={s}>{PURPOSE[s] || (/^[a-z_]+$/i.test(s) ? '其他建议' : s)}</span>) : <span className="t3">识别完成后显示建议</span>}</div></div></div>
        <div className="gw-stack"><strong>商品信息</strong><label className="form-field"><span className="label gw-field-label">商品类型{recognitionWorking && <FieldProgress text="识别中" />}</span><select className="input" aria-label="商品类型" aria-busy={recognitionWorking} value={catId} disabled={!can('product.edit')} onChange={e => { edit('category'); setCatId(Number(e.target.value)) }}><option value={0}>请选择</option>{cats?.filter(c => !c.disabled || c.id === catId).map(c => <option key={c.id} value={c.id}>{c.name}</option>)}</select></label><label className="form-field"><span className="label gw-field-label">商品名称{recognitionWorking && <FieldProgress text="生成中" />}</span><input className="input" aria-label="商品名称" aria-busy={recognitionWorking} value={name} disabled={!can('product.edit')} onChange={e => { edit('name'); setName(e.target.value) }} /></label>
        {!!suggestion?.suggestions.names?.length && <details><summary>名称建议</summary>{suggestion.suggestions.names.map(n => historicalSuggestion || !can('product.edit')
          ? <span key={n} className="t3 gw-name">{n}</span>
          : <button key={n} className="link gw-name" onClick={() => { edit('name'); setName(n) }}>{n}</button>)}</details>}
        <div className="gw-color-spec"><div className="gw-title"><strong>颜色规格</strong>{can('product.edit') && <button className="btn btn-secondary btn-sm" disabled={colorVariants.length >= 24} onClick={() => updateColors([...colorVariants, { name: '', asset_id: 0 }])}>添加颜色</button>}</div><span className="t3 fs-12">每种颜色关联对应的商品原图；缺图的颜色将略过。</span>{colorVariants.length === 0 ? <span className="t3">暂无颜色规格</span> : colorVariants.map((v, index) => <div className="gw-color-row" key={index}><input className="input" aria-label={`颜色 ${index + 1}`} placeholder="颜色名称" maxLength={80} value={v.name} disabled={!can('product.edit')} onChange={e => updateColors(colorVariants.map((row, i) => i === index ? { ...row, name: e.target.value } : row))} /><select className="input" aria-label={`${v.name || '颜色'}原图`} value={v.asset_id} disabled={!can('product.edit')} onChange={e => updateColors(colorVariants.map((row, i) => i === index ? { ...row, asset_id: Number(e.target.value) } : row))}><option value={0}>待关联原图</option>{v.asset_id > 0 && !photos.some(a => a.id === v.asset_id) && <option value={v.asset_id}>原图不可用</option>}{photos.map(a => <option key={a.id} value={a.id}>{photoOptionLabel(a)}</option>)}</select>{can('product.edit') && <button className="btn btn-ghost btn-sm" onClick={() => updateColors(colorVariants.filter((_, i) => i !== index))}>移除</button>}</div>)}{duplicateColors && <span className="danger-text fs-12">颜色名称不能重复</span>}{incompleteColor && <span className="t3 fs-12">请填写颜色名称，或移除空行。</span>}</div>
        {cat && <details><summary>商品参数</summary><fieldset className="gw-attrs" disabled={!can('product.edit')}><AttrFields attrs={cat.attrs.filter(a => a.key !== 'image_brief' && a.key !== 'colors')} value={info} onChange={v => { edit('info'); setInfo(v) }} /></fieldset></details>}</div></div>
      <div className="gw-footer"><span className="t3">{dirty ? '资料有未保存的修改' : photos.length ? '请核对资料后确认' : '请上传商品原图'}</span>{can('product.edit') ? <button className="btn btn-primary" disabled={!!busy || !rec || !photos.length || !name.trim() || !catId || duplicateColors || incompleteColor || (!!conflict && !conflictReviewed) || recognitionWorking} onClick={confirm}>确认资料并继续</button> : <span className="t3">无商品编辑权限</span>}</div>
    </section>}
    {step === 1 && <section className="panel gw-panel"><div className="gw-title"><div className="gw-field-label"><strong>内容方案</strong>{planWorking && <FieldProgress text={brandPlan ? '规划中' : '推荐中'} />}</div>{!savedGroup && lid > 0 && can('creative.run') && <button className="btn btn-secondary btn-sm" disabled={planActionsBlocked || !plan} onClick={() => recommend()}>{brandPlan ? latestPlan ? '重新规划' : '规划出图' : latestPlan ? '重新推荐' : '推荐内容方案'}</button>}</div>
      {brandPlan && currentListing && <div className="gw-theme"><div><strong>品牌风格</strong><span>{brandStyle?.name || '通用默认'}</span><span className="t3">{shopName(currentListing.shop_id)}</span>{!brandStyle && canConfigureBrand && <Link className="link" to={`/settings/shops/${currentListing.shop_id}?section=brand`}>配置品牌风格</Link>}</div>{heroBrand && <HeroBrandPreview brand={heroBrand} />}</div>}
      {(availableMainGroup || availableDetailGroup) && (adaptivePlanning
        ? <details className="gw-compatibility"><summary>兼容方案{mainGroup ? ' · 主图组' : detailGroup ? ' · 详情组' : ''}</summary>{compatibilityModes}</details>
        : <div className="gw-plan-tools">{compatibilityModes}</div>)}
      {currentListing && <WorkbenchResources key={lid} resources={resources} shopId={currentListing.shop_id} shopName={shopName(currentListing.shop_id)} disabled={!!busy || planWorking} editingAdvancedPlan={showProductPlan} updateRecommendation={canUpdateWithResources && !savedGroup} collapsible={brandPlan} onApply={() => void applyResources()} />}
      {!lid ? <div className="gw-empty">{product.listings.length ? '请选择当前店铺' : <>暂无店铺版本 {can('product.edit') && <select className="input" defaultValue="" onChange={async e => { const shopId = Number(e.target.value); if (!shopId) return; try { const added = await api<{ listing: { id: number } }>(`/api/products/${product.id}/listings`, { body: { shop_id: shopId } }); await onChange(); setLid(added.listing.id) } catch (error) { setMessage(`添加店铺失败：${errText(error)}`) } }}><option value="">添加店铺</option>{me?.shops.filter(s => !s.archived).map(s => <option key={s.id} value={s.id}>{s.name}</option>)}</select>}</>}</div> : planError ? <div className="status-note">方案加载失败：{planError} <button className="link" onClick={readPlan}>重试</button></div> : !plan ? <div className="gw-empty">正在加载内容方案…</div> : <>
      {!savedGroup && (recommendError ? <div className="status-note" role="alert">{brandPlan ? '规划提交失败' : '推荐提交失败'}：{recommendError}</div> : !planWorking && latestPlan?.status === 'failed' ? <div className="status-note" role="alert">{brandPlan ? '规划失败' : '推荐失败'}：{latestPlan.error || '请重试'}{shownPlan && ' · 以下为上次成功的方案'}</div> : !planWorking && !latestPlan ? <div className="gw-empty">暂无内容方案</div> : null)}
      {!savedGroup && plan.stale && !planWorking && <div className="status-note">{brandPlan ? '商品资料或方案依据已变化，请重新规划。' : '商品资料或方案依据已变化，请重新推荐内容方案。'}</div>}{(savedGroup || shownPlan) && <>
      {savedGroup ? <div className="gw-theme"><div><strong>{detailGroup ? '详情组风格' : '主图组风格'}</strong><span>浅色画册</span>{theme?.name && <span className="t3">{theme.name}</span>}</div></div>
        : legacyOptions && <div className="gw-theme"><div><strong>店铺主题</strong><span>{theme?.name || '通用默认'}</span>{theme?.name && <span className="t3">{sourceName[theme.source] || '已设置'}</span>}</div><div className="t3 fs-12">{[theme?.scene_name && `场景：${theme.scene_name}`, theme?.detail_layout && '详情排版：已设置', theme?.main_ratios?.length && `主图比例：${theme.main_ratios.join('、')}`].filter(Boolean).join(' · ')}</div></div>}
      {heroPlanItem && <div className="gw-hero-options">
        <label className="form-field"><span className="label">首图设计</span>
          <select className="input" value={heroConcept} disabled={heroOptionsDisabled} aria-describedby={heroConceptDetails.description ? 'gw-hero-concept-help' : undefined} onChange={e => setHeroConceptChoice(e.target.value as HeroConcept)}>
            <option value="scene">{HERO_CONCEPTS.scene.name}</option>
            <optgroup label="品牌设计">{heroDesignOptions.filter(([, design]) => design.branded).map(([key, { name }]) => <option key={key} value={key}>{name}</option>)}</optgroup>
            <optgroup label="摄影风格">{heroDesignOptions.filter(([key, design]) => key !== 'scene' && !design.branded).map(([key, { name }]) => <option key={key} value={key}>{name}</option>)}</optgroup>
          </select>
        </label>
        <label className="form-field"><span className="label">首图主推颜色</span>
          <select className="input" value={heroConceptDetails.multiColor ? '' : heroColor} disabled={heroOptionsDisabled || heroConceptDetails.multiColor} onChange={e => setHeroColor(e.target.value)}>
            <option value="">{heroConceptDetails.multiColor ? '并列展示有原图的颜色' : '自动选择'}</option>
            {!heroConceptDetails.multiColor && validColors.map(v => <option key={v.name} value={v.name}>{v.name}</option>)}
          </select>
        </label>
        {branded ? <div className="form-field"><span className="label">店标</span>
          {heroBrand ? <HeroBrandPreview brand={heroBrand} /> : <div className="gw-brand-missing">
            <span className="t3">未配置店标</span>
            {canConfigureBrand ? <Link className="link" to={currentListing ? `/settings/shops/${currentListing.shop_id}?section=brand` : '/settings/shops'}>店铺设置</Link> : <span className="t3 fs-12">请联系店铺管理员。</span>}
          </div>}
        </div> : <label className="form-field"><span className="label">首图文字排版</span>
          <select className="input" value={heroLayout} disabled={heroOptionsDisabled} onChange={e => setHeroLayout(e.target.value as HeroLayout)}>
            {Object.entries(HERO_LAYOUT).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
          </select>
        </label>}
        {heroConceptDetails.description && <span className="help gw-hero-concept-help" id="gw-hero-concept-help">{heroConceptDetails.description}其他图片沿用所选场景。</span>}
      </div>}
      {legacyOptions && <label className="form-field"><span className="label">拍摄要求</span><textarea className="input" rows={2} maxLength={4000} value={shootingNote} onChange={e => setShootingNote(e.target.value)} placeholder="构图、光线、背景及需要保留的细节" /></label>}
      {savedGroup ? <div className="gw-plan-tools"><label><input className="check" type="checkbox" checked={!!savedGroup.demo} disabled={heroOptionsDisabled} onChange={e => void toggleDemo(e.target.checked)} />使用示例资料</label>{demoPending ? <FieldProgress text="加载方案中" /> : savedGroup.demo && <span className="pill pill-warning">示例资料待确认</span>}</div>
        : <div className="gw-plan-tools"><div className="segmented"><button disabled={adaptiveSelectionDisabled} onClick={() => setSelected(planItems.filter(i => i.available).map(i => i.template_key))}>{brandPlan || availableMainGroup || availableDetailGroup ? '全选可用项' : '完整方案'}</button><button disabled={adaptiveSelectionDisabled} onClick={() => setSelected(planItems.filter(i => i.available && groupOf(i) === 'main').map(i => i.template_key))}>{brandPlan || availableMainGroup || availableDetailGroup ? '仅选主图' : '仅主图组'}</button></div>{legacyOptions && <label>详情首屏排版 <select className="input" value={heroStyle} onChange={e => setHeroStyle(e.target.value as typeof heroStyle)}><option value="">沿用店铺主题</option><option value="vertical">竖排标题</option><option value="album">画册构图</option><option value="window">留白构图</option></select></label>}</div>}
      <details onToggle={e => { if (!e.currentTarget.open) setShowProductPlan(false) }}><summary>{legacyOptions ? '场景与方案设置' : '方案设置'}</summary><div className="gw-settings">{legacyOptions && <CreativeScenePicker listingId={lid} product={product} value={sceneId} onChange={setSceneId} />}<button className="link gw-settings-link" disabled={resources.saving} onClick={() => setShowProductPlan(v => !v)}>{showProductPlan ? '收起商品方案' : '配置商品方案'}</button>{showProductPlan && <ProductPlan product={product} inWorkbench onChange={productPlanChanged} />}{canConfigureBrand ? <Link className="link" to={currentListing ? `/settings/shops/${currentListing.shop_id}?section=brand` : '/settings/shops'}>店铺设置</Link> : <span className="t3 fs-12">无店铺设置权限</span>}</div></details>
      {groups.map(group => {
        const items = planItems.filter(i => groupOf(i) === group.key)
        if (savedGroup && !items.length) return null
        const count = items.filter(i => selected.includes(i.template_key) && i.available).reduce((sum, i) => sum + (i.count || 0), 0)
        const ordered = [...items].sort((a, b) => {
          const x = selected.indexOf(a.template_key), y = selected.indexOf(b.template_key)
          return (x < 0 ? 999 : x) - (y < 0 ? 999 : y)
        })
        return <section className="gw-plan-group" key={group.key}>
          <div className="gw-title"><strong>{group.label}</strong><span className="t3 fs-12">已选 {count} 张</span></div>
          {items.length ? <div className="gw-plan-grid">{ordered.map(i => {
            const isPackagingDisplay = i.packaging_source === 'prop' || i.template_key === PACKAGING_DISPLAY_KEY
            const resourceLabel = i.slot === 'd7' ? '选择包装道具' : i.slot === 'd9' ? '选择品牌文案' : ''
            const reused = i.reuse_item_id && mainGroup?.hero?.id === i.reuse_item_id ? mainGroup.hero : undefined
            const availableCount = i.available ? i.count || 0 : 0
            const title = isPackagingDisplay ? PACKAGING_DISPLAY_NAME : i.name
            const purpose = i.purpose?.trim()
            const reason = i.reason?.trim()
            const shown = [title, purpose, reason].filter(Boolean)
            const images = i.images ?? []
            const imageDetails = (image: PlannedImage) => <PlannedImageDetails key={image.seq} image={image} multiple={images.length > 1} shown={shown} disabled={heroOptionsDisabled || !canGeneratePlan} onEdit={() => openDirection(i, image)} />
            return <article className="gw-plan-item" key={i.template_key}>
              <label><input type="checkbox" className="check" disabled={!i.available || adaptiveSelectionDisabled || (savedGroup ? heroOptionsDisabled : shownPlan !== latestPlan)} checked={selected.includes(i.template_key) && i.available} onChange={e => setSelected(v => e.target.checked ? [...v, i.template_key] : v.filter(k => k !== i.template_key))} /><strong>{title}</strong></label>
              {purpose && purpose !== title && <p>{purpose}</p>}
              {reused && <button type="button" className="gw-resource-thumb" title="查看复用首图" onClick={() => lightbox([{ src: reused.output_url, title: '复用首图' }], 0)}><img src={reused.output_url} alt="复用首图" /></button>}
              <span className="t3">{i.reuse_item_id && i.available ? `复用 ${availableCount} 张` : `可生成 ${availableCount} 张`}{(i.total_count || 0) > availableCount ? ` · 共 ${i.total_count} 张` : ''} · {sourceName[i.template_source] || '默认模板'}</span>
              {i.demo && <div><span className="pill pill-warning">示例 · 待确认</span></div>}
              {!!i.texts?.length && <span className="t3">{i.texts.map(text => text.text).join(' · ')}</span>}
              {!i.available ? <span className="t3">已略过 · {i.missing || '缺少资料'}</span> : reason && reason !== title && reason !== purpose && <span className="t3">{reason}</span>}
              {images[0] && imageDetails(images[0])}
              {images.length > 1 && <details className="gw-image-list"><summary>其余 {images.length - 1} 张画面要求</summary>{images.slice(1).map(imageDetails)}</details>}
              {!i.available && resourceLabel && <button className="link gw-resource-link" type="button" onClick={() => focusResource(i.slot)}>{resourceLabel}</button>}
              {!!i.variants?.length && <ul className="gw-variants">{i.variants.map((v, index) => <li key={`${v.name}-${index}`}><span>{v.name}</span><span className={v.available ? 't3' : 'danger-text'}>{v.available ? '可生成' : `已略过 · ${v.missing || '缺少原图'}`}</span></li>)}</ul>}
              {selected.includes(i.template_key) && selectionGroup(i.template_key).length > 1 && <div><button className="link" disabled={adaptiveSelectionDisabled || (!!savedGroup && heroOptionsDisabled) || !canReorder(i.template_key, -1)} onClick={() => reorder(i.template_key, -1)}>上移</button> <button className="link" disabled={adaptiveSelectionDisabled || (!!savedGroup && heroOptionsDisabled) || !canReorder(i.template_key, 1)} onClick={() => reorder(i.template_key, 1)}>下移</button></div>}
            </article>
          })}</div> : <span className="t3 fs-12">暂无推荐内容</span>}
        </section>
      })}</>}</>}
      <div className="gw-footer"><span className="t3">已选 {selectedCount} 张{reuseCount ? ` · 复用 ${reuseCount} 张` : ''}{dirty ? ' · 商品资料有未保存的修改' : ''}{resources.dirty ? ' · 资源有未保存的修改' : ''}</span>{can('creative.run') ? <button className="btn btn-primary" disabled={planActionsBlocked || !lid || !selectedCount || !canGeneratePlan || heroBrandMissing} onClick={generate}><Sparkles />生成 {selectedCount} 张{mainGroup ? '主图' : detailGroup ? '详情图' : '图片'}</button> : <span className="t3">无生成权限</span>}</div></section>}
    {step === 2 && (lid ? <CreativeTab key={lid} product={product} listingId={lid} reviewMode onPlan={() => setStep(1)} videos={assets.filter(a => a.media === 'video')} /> : <section className="panel gw-empty">请选择当前店铺</section>)}
    <details className="gw-more"><summary>更多功能</summary>{more}</details>
    {directionDraft && <Drawer title="调整画面" onClose={() => { if (busy !== 'direction') setDirectionDraft(null) }} foot={<>
      <button className="btn btn-secondary" disabled={busy === 'direction'} onClick={() => setDirectionDraft(null)}>取消</button>
      <button className="btn btn-primary" disabled={!directionIsCurrent || planActionsBlocked || directionFields.some(({ key }) => key !== 'prop' && !directionDraft.direction[key].trim())} onClick={saveDirection}>{busy === 'direction' ? '保存中…' : '保存画面要求'}</button>
    </>}>
      <div className="gw-direction-title"><strong>{directionDraft.label}</strong><span className="t3">{directionDraft.purpose}</span></div>
      {(directionError || !directionIsCurrent) && <div className="status-note" role="alert">{directionError || '内容方案已更新，请关闭抽屉后从最新方案重新打开。'}</div>}
      {directionFields.map(({ key, label, limit }) => <Field key={key} label={label} req={key !== 'prop'}>
        <textarea className="input" rows={key === 'composition' ? 3 : 2} maxLength={limit} value={directionDraft.direction[key] || ''} disabled={busy === 'direction' || !directionIsCurrent} onChange={e => {
          const value = e.target.value
          setDirectionDraft(draft => draft && { ...draft, direction: { ...draft.direction, [key]: value } })
        }} />
      </Field>)}
    </Drawer>}
  </div>
}
