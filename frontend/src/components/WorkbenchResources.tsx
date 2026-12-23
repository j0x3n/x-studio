import { useCallback, useEffect, useRef, useState } from 'react'
import { ArrowUpRight, Loader2, Package } from 'lucide-react'
import { ApiError } from '../lib/api'
import { useAuth } from '../lib/auth'
import { allCopyBlocks, type CopyBlock } from '../lib/copyBlocks'
import { propApi, type Prop } from '../lib/props'
import { errText } from '../lib/toast'
import { planApi, type ProductPlan } from '../lib/views'
import { useLightbox } from './Lightbox'

type Choice = number | null
type Draft = { packaging?: Choice; brand?: Choice }
type Source<T> = { value?: T; error?: string; denied?: boolean }
type ResourceData = { scope: string; plan?: Source<ProductPlan>; packaging?: Source<Prop[]>; brand?: Source<CopyBlock[]> }
const read = <T,>(request: Promise<T>): Promise<Source<T>> =>
  request.then(value => ({ value }), error => error instanceof ApiError && error.status === 403 ? { denied: true } : { error: errText(error) })
const lockedMain = (p: Prop) => !!(p.locked_views.main && p.cover_ref_id && p.cover_url)

export function useWorkbenchResources(productId: number, listingId: number, shopId: number, category: string | undefined, active: boolean) {
  const { can, me } = useAuth()
  const canViewProps = can('product.view') && me?.role.scope !== 'shares'
  const canViewBrand = can('copy.view') && me?.role.scope !== 'shares'
  const canEdit = can('product.edit')
  const scope = `${productId}:${listingId}:${shopId}`
  const currentScope = useRef(scope)
  currentScope.current = scope
  const request = useRef(0)
  const [data, setData] = useState<ResourceData>()
  const [drafts, setDrafts] = useState<Record<string, Draft>>({})
  const [saveError, setSaveError] = useState<{ scope: string; message: string }>()
  const [saving, setSaving] = useState(false)
  const draft = drafts[scope]
  const current = data?.scope === scope ? data : undefined
  const plan = current?.plan?.value
  const packaging = current?.packaging?.value
  const brands = current?.brand?.value
  const shopProps = (packaging || []).filter(p => p.shop_id == null || p.shop_id === shopId)
  const propOptions = shopProps.filter(lockedMain)
  const brandOptions = (brands || []).filter(b => b.shop_id == null || b.shop_id === shopId).filter(b => !b.categories?.length || (category && b.categories.includes(category)))
  const savedPackaging = plan?.overrides.packaging_prop_id ?? null
  const savedBrand = plan?.overrides.copy_blocks?.about ?? null
  const packagingChoice = draft?.packaging === undefined ? savedPackaging : draft.packaging
  const brandChoice = draft?.brand === undefined ? savedBrand : draft.brand
  const packagingChanged = !!plan && packagingChoice !== savedPackaging
  const brandChanged = !!plan && brandChoice !== savedBrand
  const packagingId = packagingChanged ? packagingChoice ?? plan?.plan?.packaging_prop_id : plan?.effective.packaging_prop_id
  const brandId = brandChanged ? brandChoice ?? plan?.plan?.copy_blocks?.about : plan?.effective.copy_blocks?.about
  const prop = propOptions.find(p => p.id === packagingId)
  const brand = brandOptions.find(b => b.id === brandId)
  const propReference = packaging?.find(p => p.id === packagingId)
  const propUnavailable = packaging && !!packagingId && !prop
  const brandUnavailable = brands && !!brandId && !brand
  const dirty = packagingChanged || brandChanged || (!!draft && !plan)
  const valid = (!packagingChanged || packagingChoice === 0 || !packagingId || !!prop) &&
    (!brandChanged || brandChoice === 0 || !brandId || !!brand)

  const reload = useCallback(async () => {
    if (!shopId || currentScope.current !== scope) return false
    const token = ++request.current
    const isCurrent = () => request.current === token && currentScope.current === scope
    const store = <K extends 'plan' | 'packaging' | 'brand'>(key: K) => (result: ResourceData[K]) => {
      if (isCurrent()) setData(old => ({ ...(old?.scope === scope ? old : { scope }), [key]: result }))
      return result
    }
    const [plan] = await Promise.all([
      read(planApi.ofProduct(productId)).then(store('plan')),
      (canViewProps ? read(propApi.list({ kind: 'container' }).then(items => items.filter(p => p.kind === 'container' && !p.archived))) : Promise.resolve({ denied: true })).then(store('packaging')),
      (canViewBrand ? read(allCopyBlocks({ kind: 'about', shop_id: shopId }).then(items => items.filter(b => b.kind === 'about' && !b.archived))) : Promise.resolve({ denied: true })).then(store('brand')),
    ])
    return isCurrent() && !!plan?.value
  }, [productId, shopId, scope, canViewProps, canViewBrand])

  useEffect(() => {
    if (!active || !shopId) return
    void reload()
    return () => { request.current++ }
  }, [active, shopId, reload])

  const change = (field: keyof Draft, value: Choice) => {
    setSaveError(undefined)
    const baseline = field === 'packaging' ? savedPackaging : savedBrand
    setDrafts(old => {
      const next = { ...old[scope] }
      if (value === baseline) delete next[field]
      else next[field] = value
      const updated = { ...old }
      if (Object.keys(next).length) updated[scope] = next
      else delete updated[scope]
      return updated
    })
  }

  const apply = async (onSaved: (refreshSucceeded: boolean) => Promise<void>) => {
    if (!dirty || !valid || !canEdit || !plan || saving) return
    setSaving(true)
    setSaveError(undefined)
    try {
      // Read the latest overrides so changes made in the advanced editor are preserved.
      const latest = await planApi.ofProduct(productId)
      const overrides = { ...latest.overrides }
      if (packagingChanged) {
        if (packagingChoice === null) delete overrides.packaging_prop_id
        else overrides.packaging_prop_id = packagingChoice
      }
      if (brandChanged) {
        const copyBlocks = { ...overrides.copy_blocks }
        if (brandChoice === null) delete copyBlocks.about
        else copyBlocks.about = brandChoice
        if (Object.keys(copyBlocks).length) overrides.copy_blocks = copyBlocks
        else delete overrides.copy_blocks
      }
      await planApi.setProduct(productId, { plan_overrides: overrides })
      const refreshed = await reload()
      setDrafts(old => {
        const next = { ...old }
        delete next[scope]
        return next
      })
      if (currentScope.current !== scope) return
      await onSaved(refreshed)
    } catch (error) {
      setSaveError({ scope, message: error instanceof ApiError && error.status === 403 ? '无资源保存权限' : `资源保存失败：${errText(error)}` })
    } finally {
      setSaving(false)
    }
  }

  return { current, canEdit, canViewProps, canViewBrand, propOptions, brandOptions, shopProps, packagingChoice, brandChoice, prop, brand, propReference, propUnavailable, brandUnavailable, dirty, valid, saving, saveError: saveError?.scope === scope ? saveError.message : '', change, reload, apply }
}

function ResourceState({ status, name, retry, children }: { status: Source<unknown> | undefined; name: string; retry: () => void; children: React.ReactNode }) {
  if (!status) return <span className="t3 fs-12" role="status">正在加载{name}…</span>
  if (status.denied) return <span className="t3 fs-12">无{name}查看权限</span>
  if (status.error) return <div className="gw-resource-state" role="alert">{name}加载失败 <button className="link" type="button" onClick={retry}>重试</button></div>
  return children
}

function PropPreview({ prop }: { prop: Prop }) {
  const lightbox = useLightbox()
  const [failed, setFailed] = useState(false)
  return <div className="gw-resource-preview">
    {failed ? <span className="gw-resource-thumb"><Package aria-hidden="true" /></span> : <button className="gw-resource-thumb" type="button" aria-label="查看包装参考图" onClick={() => lightbox([{ src: prop.cover_url, title: prop.name }])}><img alt="" src={prop.cover_url} onError={() => setFailed(true)} /></button>}
    <div className="gw-resource-text"><strong title={prop.name}>{prop.name}</strong><span className="t3 fs-12">{failed ? '参考图无法读取' : '已锁定 · 用于 AI 包装示意'}</span></div>
  </div>
}

export function WorkbenchResources({ resources, shopId, shopName, disabled, editingAdvancedPlan, updateRecommendation, collapsible, onApply }: { resources: ReturnType<typeof useWorkbenchResources>; shopId: number; shopName: string; disabled: boolean; editingAdvancedPlan: boolean; updateRecommendation: boolean; collapsible?: boolean; onApply: () => void }) {
  const { current, canEdit, canViewProps, canViewBrand, propOptions, brandOptions, shopProps, packagingChoice, brandChoice, prop, brand, propReference, propUnavailable, brandUnavailable, dirty, valid, saving, saveError, change, reload } = resources
  const plan = current?.plan?.value
  const retry = () => { void reload() }
  const inherit = plan?.plan ? '沿用出图方案' : '沿用默认设置'
  const choice = (value: string) => value === 'inherit' ? null : Number(value)
  const disabledFields = disabled || saving || !canEdit || editingAdvancedPlan
  const panel = <section className="gw-resources" aria-labelledby="gw-resources-title">
    <div className="gw-title"><strong id="gw-resources-title" tabIndex={-1}>包装与品牌</strong>{canEdit && (dirty || saving) && <button type="button" className="btn btn-secondary btn-sm" disabled={disabledFields || !valid || !plan} onClick={onApply}>{saving && <Loader2 className="spin" aria-hidden="true" />}{saving ? '应用中…' : updateRecommendation ? '应用并更新方案' : '保存资源'}</button>}</div>
    <ResourceState status={current?.plan} name="资源设置" retry={retry}>
      <div className="gw-resource-grid">
        <div className="gw-resource-field">
          <div className="gw-resource-heading"><label className="label" htmlFor="gw-packaging">包装道具</label>{canViewProps && <a className="link" href={`/props?kind=container&shop_id=${shopId}&create=container`} target="_blank" rel="noopener noreferrer">新建包装<ArrowUpRight aria-hidden="true" /></a>}</div>
          <ResourceState status={current?.packaging} name="道具库" retry={retry}>
            <select className="input" id="gw-packaging" value={packagingChoice ?? 'inherit'} disabled={disabledFields} onChange={e => change('packaging', choice(e.target.value))}>
              <option value="inherit">{inherit}</option>
              <option value={0}>使用商品实拍</option>
              {propOptions.map(p => <option key={p.id} value={p.id}>{p.name} · {p.shop_id == null ? '全局' : shopName}</option>)}
              {!!packagingChoice && !propOptions.some(p => p.id === packagingChoice) && <option value={packagingChoice}>已选道具不可用</option>}
            </select>
            {prop ? <PropPreview key={prop.cover_url} prop={prop} /> : propUnavailable ? <span className="danger-text fs-12">{propReference && propReference.shop_id != null && propReference.shop_id !== shopId ? '已选道具不属于当前店铺' : propReference ? '已选道具缺少锁定的正面参考图' : '已选道具不可用，请重新选择'}</span> : !propOptions.length ? <span className="t3 fs-12">{shopProps.length ? '暂无已锁定的包装道具。请在道具库锁定正面参考图。' : '暂无适用于当前店铺的包装道具。'}</span> : <span className="t3 fs-12">未使用包装道具，包装展示沿用商品实拍。</span>}
          </ResourceState>
        </div>
        <div className="gw-resource-field">
          <div className="gw-resource-heading"><label className="label" htmlFor="gw-brand">品牌介绍</label>{canViewBrand && <a className="link" href={`/copy?mode=blocks&kind=about&shop_id=${shopId}`} target="_blank" rel="noopener noreferrer">文案库<ArrowUpRight aria-hidden="true" /></a>}</div>
          <ResourceState status={current?.brand} name="文案库" retry={retry}>
            <select className="input" id="gw-brand" value={brandChoice ?? 'inherit'} disabled={disabledFields} onChange={e => change('brand', choice(e.target.value))}>
              <option value="inherit">{inherit}</option>
              <option value={0}>使用商品或店铺原文</option>
              {brandOptions.map(b => <option key={b.id} value={b.id}>{b.name} · {b.shop_id == null ? '全局' : shopName}</option>)}
              {!!brandChoice && !brandOptions.some(b => b.id === brandChoice) && <option value={brandChoice}>已选品牌文案不可用</option>}
            </select>
            {brand ? <div className="gw-resource-text"><strong title={brand.title || brand.name}>{brand.title || brand.name}</strong><span className="gw-resource-excerpt t3 fs-12" title={brand.body}>{brand.body}</span></div> : brandUnavailable ? <span className="danger-text fs-12">已选品牌文案不可用或超出店铺、品类范围，请重新选择。</span> : !brandOptions.length ? <span className="t3 fs-12">暂无适用于当前店铺和品类的品牌文案。</span> : <span className="t3 fs-12">未指定品牌文案，沿用商品或店铺原文。</span>}
          </ResourceState>
        </div>
      </div>
      {!canEdit && <span className="t3 fs-12">无资源设置编辑权限</span>}
      {canEdit && editingAdvancedPlan && <span className="t3 fs-12">收起商品方案后可编辑包装与品牌。</span>}
      {dirty && !saving && <span className="t3 fs-12">资源有未保存的修改</span>}
      {saveError && <div className="gw-resource-state" role="alert">{saveError}</div>}
    </ResourceState>
  </section>
  if (!collapsible) return panel
  const selectedResources = [prop && `包装 · ${prop.name}`, brand && `品牌介绍 · ${brand.title || brand.name}`].filter(Boolean)
  const loadErrors = [current?.plan?.error && '资源设置加载失败', current?.packaging?.error && '道具库加载失败', current?.brand?.error && '文案库加载失败', propUnavailable && '包装道具不可用', brandUnavailable && '品牌文案不可用'].filter(Boolean)
  return <div className="gw-resources-compact">
    <details className="gw-resources-fold" id="gw-resources-settings">
      <summary><strong>资源设置</strong>{selectedResources.length > 0 && <span className="t3">{selectedResources.join(' · ')}</span>}{(dirty || saving) && <span className="t3" role="status">{saving ? '保存中…' : '有未保存的修改'}</span>}</summary>
      {panel}
    </details>
    {(saveError || loadErrors.length > 0) && <div className="gw-resource-state danger-text" role="alert">{[saveError, ...loadErrors].filter(Boolean).join(' · ')}</div>}
  </div>
}
