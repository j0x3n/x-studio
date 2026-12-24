import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { ArrowLeft, ExternalLink, Trash2 } from 'lucide-react'
import { api, qs, type Page } from '../../lib/api'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import type { Shop } from '../../lib/types'
import type { ShopModel } from '../../lib/tryon'
import { CURRENCIES, LANGUAGES, PLATFORMS, SITES, SITE_CURRENCY, platformOf, shopLabel } from '../../lib/shops'
import {
  DETAIL_SLOTS,
  MAIN_SLOTS,
  MODEL_SLOT,
  creativeApi,
  mockOn,
  slotName,
  type BrandStyle,
  type CreativeTemplate,
  type ShopCreative,
} from '../../lib/creative'
import { sceneApi, type Scene } from '../../lib/scenes'
import { marketApi } from '../../lib/market'
import { Empty, Field, Loading, Pill, Tabs } from '../../components/ui'
import { HeroBrandSettings } from '../admin/Shops'
import { DirtyBar, useDirtyGuard } from './DirtyBar'

type ShopSectionKey = 'basic' | 'brand' | 'creative' | 'ops'

const RATIOS = [
  ['3x4', '3:4 竖图'],
  ['1x1', '1:1 方图'],
] as const

const emptyBrandStyle: BrandStyle = { name: '', palette: '', light: '', typography: '', mark: '' }
const brandStyleFields = [
  { key: 'name', label: '风格名称', limit: 60, placeholder: '如：浅色画册 · 暖白自然光' },
  { key: 'palette', label: '配色', limit: 160, placeholder: '主色、辅色及禁用色' },
  { key: 'light', label: '光线', limit: 160, placeholder: '如：柔和自然窗光，轻阴影' },
  { key: 'typography', label: '文字风格', limit: 160, placeholder: '如：衬线主标 + 简洁无衬线参数' },
  { key: 'mark', label: '店标用法', limit: 160, placeholder: '如：小角标留安全边距，占可用宽 6–10%' },
] as const

export function ShopDetailSection() {
  const { shopId: shopIdParam } = useParams()
  const shopId = Number(shopIdParam)
  const nav = useNavigate()
  const { can, refresh } = useAuth()
  const toast = useToast()
  const { confirmLeave } = useDirtyGuard()
  const [sp, setSp] = useSearchParams()

  const defaultTab: ShopSectionKey = can('admin.shops') ? 'basic' : can('creative.template') ? 'brand' : 'basic'
  const rawTab = sp.get('section') as ShopSectionKey | null
  const activeTab: ShopSectionKey = rawTab && ['basic', 'brand', 'creative', 'ops'].includes(rawTab) ? rawTab : defaultTab

  const [shops, setShops] = useState<Shop[] | null>(null)
  const [deleting, setDeleting] = useState(false)

  const loadShops = useCallback(() => {
    api<Page<Shop>>('/api/shops?page_size=200')
      .then(r => setShops(r.items || []))
      .catch(() => setShops([]))
  }, [])
  useEffect(loadShops, [loadShops])

  const shop = useMemo(() => shops?.find(s => s.id === shopId) || null, [shops, shopId])

  const switchTab = (next: ShopSectionKey) => {
    if (next === activeTab) return
    if (!confirmLeave()) return
    setSp(prev => {
      const n = new URLSearchParams(prev)
      n.set('section', next)
      return n
    }, { replace: true })
  }

  const goShop = (nextId: number) => {
    if (nextId === shopId || !confirmLeave()) return
    nav(`/settings/shops/${nextId}?section=${activeTab}`)
  }

  const removeShop = async () => {
    if (!shop || deleting) return
    if (!confirm(`永久删除已归档店铺「${shop.name}」？\n店铺设置和账号分配会一并清除，删除后无法恢复。有上架版本、订单等关联数据时无法删除。`)) return
    setDeleting(true)
    try {
      await api(`/api/shops/${shop.id}`, { method: 'DELETE' })
      await refresh()
      toast('店铺已删除', 'ok')
      nav('/settings/shops')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setDeleting(false)
    }
  }

  if (!shops) return <Loading />
  if (!shop) {
    return (
      <section className="panel">
        <Empty title="店铺不存在或无访问权限" desc="该店铺可能已被删除，或当前账号无权访问。">
          <button type="button" className="btn btn-secondary" onClick={() => nav('/settings/shops')}>
            <ArrowLeft />返回店铺列表
          </button>
        </Empty>
      </section>
    )
  }

  return (
    <div className="stack">
      <div className="shop-hero-bar">
        <button
          type="button"
          className="btn btn-ghost btn-sm"
          onClick={() => { if (confirmLeave()) nav('/settings/shops') }}
        >
          <ArrowLeft />店铺列表
        </button>
        <div className="shop-hero-meta">
          <h2>{shop.name}</h2>
          <span className="t3 fs-12">{shopLabel(shop)}</span>
          {shop.archived ? <Pill kind="pill-neutral">已归档</Pill> : <Pill kind="pill-success">使用中</Pill>}
        </div>
        {shops.length > 1 && (
          <select
            className="input"
            style={{ width: 200 }}
            aria-label="切换店铺"
            value={shop.id}
            onChange={e => goShop(Number(e.target.value))}
          >
            {shops.map(s => <option key={s.id} value={s.id}>{s.name}{s.archived ? '（已归档）' : ''}</option>)}
          </select>
        )}
      </div>

      <Tabs
        value={activeTab}
        onChange={switchTab}
        items={[
          { key: 'basic', label: '基础信息' },
          { key: 'brand', label: '品牌与视觉' },
          { key: 'creative', label: '模特与出图默认' },
          { key: 'ops', label: '文案口吻与推广预算' },
        ]}
      />

      {activeTab === 'basic' && (
        <BasicShopTab
          key={shop.id}
          shop={shop}
          editable={can('admin.shops')}
          deleting={deleting}
          onDelete={removeShop}
          onSaved={async () => {
            loadShops()
            await refresh()
          }}
        />
      )}
      {activeTab === 'brand' && (
        <BrandVisualTab
          key={shop.id}
          shopId={shop.id}
          canReadCreative={can('creative.run') || can('creative.template')}
          editable={can('creative.template')}
        />
      )}
      {activeTab === 'creative' && (
        <CreativeDefaultsTab
          key={shop.id}
          shopId={shop.id}
          canReadCreative={can('creative.run') || can('creative.template')}
          canViewModels={can('model.view')}
          editable={can('creative.template')}
        />
      )}
      {activeTab === 'ops' && (
        <OpsShopTab
          key={shop.id}
          shopId={shop.id}
          canViewVoice={can('copy.view')}
          canEditVoice={can('copy.edit')}
          canViewBudget={can('market.view')}
          canEditBudget={can('market.import')}
        />
      )}
    </div>
  )
}

function BasicShopTab({
  shop,
  editable,
  deleting,
  onDelete,
  onSaved,
}: {
  shop: Shop
  editable: boolean
  deleting: boolean
  onDelete: () => void | Promise<void>
  onSaved: () => void | Promise<void>
}) {
  const toast = useToast()
  const initForm = (s: Shop) => {
    const legacy = s.platform === 'shopee_tw'
    return {
      name: s.name || '',
      platform: legacy ? 'shopee' : s.platform || 'taobao',
      site: legacy ? 'tw' : s.site || '',
      currency: s.currency || (legacy ? 'TWD' : ''),
      language: s.language || 'zh-CN',
      archived: !!s.archived,
    }
  }
  const [base, setBase] = useState(() => initForm(shop))
  const [form, setForm] = useState(() => initForm(shop))
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    const next = initForm(shop)
    setBase(next)
    setForm(next)
  }, [shop])

  const p = platformOf(form.platform)
  const dirty = JSON.stringify(form) !== JSON.stringify(base)
  const valid = !!form.name.trim() && (!p?.sites || !!form.site)

  const pickPlatform = (k: string) => {
    const next: typeof form = { ...form, platform: k }
    if (!platformOf(k)?.sites) next.site = ''
    if (k === 'taobao' || k === 'tmall' || k === 'pdd' || k === 'douyin' || k === 'xiaohongshu') {
      next.currency = 'CNY'
      next.language = 'zh-CN'
    }
    setForm(next)
  }
  const pickSite = (k: string) => {
    setForm(prev => ({
      ...prev,
      site: k,
      currency: SITE_CURRENCY[k] || prev.currency,
      language: k === 'tw' ? 'zh-TW' : prev.language,
    }))
  }

  const save = async () => {
    if (!editable || !valid || busy) return
    setBusy(true)
    try {
      await api(`/api/shops/${shop.id}`, {
        method: 'PATCH',
        body: {
          name: form.name.trim(),
          platform: form.platform,
          site: p?.sites ? form.site : '',
          currency: form.currency,
          language: form.language,
          archived: form.archived,
        },
      })
      toast('店铺基本信息已保存', 'ok')
      setBase(form)
      await onSaved()
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">基础信息</div>
            <div className="panel-sub">店铺名称、所属平台与站点、默认文案语言及结算币种</div>
          </div>
          {!editable && <Pill kind="pill-neutral" dot={false}>只读</Pill>}
        </div>
        <div className="panel-pad stack">
          <Field label="名称" req hint="同平台开了几个店，用名字区分">
            <input
              className="input"
              disabled={!editable}
              value={form.name}
              onChange={e => setForm({ ...form, name: e.target.value })}
            />
          </Field>
          <div className="form-row">
            <Field label="平台">
              <select className="input" disabled={!editable} value={form.platform} onChange={e => pickPlatform(e.target.value)}>
                {PLATFORMS.map(x => <option key={x.key} value={x.key}>{x.name}</option>)}
              </select>
            </Field>
            {p?.sites ? (
              <Field label="站点" req>
                <select className="input" disabled={!editable} value={form.site} onChange={e => pickSite(e.target.value)}>
                  <option value="">请选择站点</option>
                  {Object.entries(SITES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                </select>
              </Field>
            ) : <span />}
          </div>
          <div className="form-row">
            <Field label="文案语言">
              <select className="input" disabled={!editable} value={form.language} onChange={e => setForm({ ...form, language: e.target.value })}>
                {Object.entries(LANGUAGES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
              </select>
            </Field>
            <Field label="币种">
              <select className="input mono" disabled={!editable} value={form.currency} onChange={e => setForm({ ...form, currency: e.target.value })}>
                <option value="">未指定</option>
                {CURRENCIES.map(c => <option key={c} value={c}>{c}</option>)}
              </select>
            </Field>
          </div>
          {form.platform === 'live' && <div className="help">直播间先支持挂商品；直播背景、讲解卡、口播稿后续可扩展。</div>}
        </div>
      </section>

      {editable && (
        <section className="panel">
          <div className="panel-head">
            <div className="titles">
              <div className="panel-title">生命周期</div>
              <div className="panel-sub">归档后保留全部历史数据，仅无关联数据时允许永久删除</div>
            </div>
          </div>
          <div className="panel-pad stack">
            <label className="setting" style={{ cursor: 'pointer' }}>
              <div>
                <div className="cell-title">归档此店铺</div>
                <div className="fs-12 t3">归档后不能再新建上架版本，已有商品、订单和财务记录保留。</div>
              </div>
              <input
                type="checkbox"
                className="switch"
                checked={form.archived}
                onChange={e => setForm({ ...form, archived: e.target.checked })}
              />
            </label>
            {shop.archived && (
              <div className="settings-shortcut-row">
                <span className="fs-12 t3">当前店铺已归档。确认没有上架版本、订单等关联数据后，可永久删除。</span>
                <button type="button" className="btn btn-danger btn-sm" disabled={deleting} onClick={() => void onDelete()}>
                  <Trash2 />{deleting ? '删除中…' : '删除店铺'}
                </button>
              </div>
            )}
          </div>
        </section>
      )}

      {editable && (
        <DirtyBar
          dirty={dirty}
          saving={busy}
          disabled={!valid}
          onSave={save}
          onReset={() => setForm(base)}
        />
      )}
    </div>
  )
}

function BrandVisualTab({
  shopId,
  canReadCreative,
  editable,
}: {
  shopId: number
  canReadCreative: boolean
  editable: boolean
}) {
  const toast = useToast()
  const [loaded, setLoaded] = useState(false)
  const [error, setError] = useState('')
  const [cfg, setCfg] = useState<ShopCreative | null>(null)
  const [scenes, setScenes] = useState<Scene[]>([])
  const [baseStyle, setBaseStyle] = useState<BrandStyle | null>(null)
  const [styleDraft, setStyleDraft] = useState<BrandStyle | null | undefined>(undefined)
  const [baseRatios, setBaseRatios] = useState<string[]>([])
  const [ratios, setRatios] = useState<string[]>([])
  const [baseWidth, setBaseWidth] = useState(0)
  const [width, setWidth] = useState(0)
  const [baseAbout, setBaseAbout] = useState('')
  const [about, setAbout] = useState('')
  const [baseScene, setBaseScene] = useState(0)
  const [scene, setScene] = useState(0)
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    if (!canReadCreative) { setLoaded(true); return }
    setError('')
    try {
      const [c, sc, bound] = await Promise.all([
        creativeApi.shop(shopId),
        sceneApi.list({ shop_id: shopId }).catch(() => [] as Scene[]),
        sceneApi.shopBinding(shopId).catch(() => null),
      ])
      setCfg(c)
      setScenes(sc)
      setBaseStyle(c.brand_style || null)
      setStyleDraft(undefined)
      const mr = c.main_ratios || []
      setBaseRatios(mr)
      setRatios(mr)
      setBaseWidth(c.detail_width || 0)
      setWidth(c.detail_width || 0)
      setBaseAbout(c.about_text || '')
      setAbout(c.about_text || '')
      setBaseScene(bound || 0)
      setScene(bound || 0)
      setLoaded(true)
    } catch (e) {
      setError(errText(e))
      setLoaded(true)
    }
  }, [shopId, canReadCreative])
  useEffect(() => { void load() }, [load])

  const effectiveStyle = (styleDraft === undefined ? baseStyle : styleDraft) ?? emptyBrandStyle
  const styleDirty = styleDraft !== undefined
  const styleInvalid = !!styleDraft && !styleDraft.name.trim()
  const dirty =
    styleDirty ||
    JSON.stringify([...ratios].sort()) !== JSON.stringify([...baseRatios].sort()) ||
    width !== baseWidth ||
    about !== baseAbout ||
    scene !== baseScene

  const toggleRatio = (k: string) => {
    setRatios(prev => (prev.includes(k) ? prev.filter(x => x !== k) : [...prev, k]))
  }

  const reset = () => {
    setStyleDraft(undefined)
    setRatios(baseRatios)
    setWidth(baseWidth)
    setAbout(baseAbout)
    setScene(baseScene)
  }

  const save = async () => {
    if (!editable || !cfg || styleInvalid || busy) return
    setBusy(true)
    try {
      const patch: Partial<ShopCreative> = {
        main_ratios: ratios,
        detail_width: width,
        about_text: about,
      }
      if (styleDraft !== undefined) patch.brand_style = styleDraft
      await creativeApi.patchShop(shopId, patch)
      if (scene !== baseScene) {
        await sceneApi.bind({ shop_id: shopId, scene_id: scene || null })
      }
      toast('品牌与视觉设置已保存', 'ok')
      if (styleDraft !== undefined) setBaseStyle(styleDraft)
      setStyleDraft(undefined)
      setBaseRatios(ratios)
      setBaseWidth(width)
      setBaseAbout(about)
      setBaseScene(scene)
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">店标原图</div>
            <div className="panel-sub">品牌首图使用此原始 PNG 图形简标作为小角标；上传新文件后需点击「保存店标版本」立即生成新版本</div>
          </div>
          {!editable && <Pill kind="pill-neutral" dot={false}>只读</Pill>}
        </div>
        <div className="panel-pad">
          <HeroBrandSettings shopId={shopId} readOnly={!editable} />
        </div>
      </section>

      {!canReadCreative ? (
        <section className="panel"><Empty title="需要出图权限" desc="请联系管理员开通 creative.run 或 creative.template 权限以查看品牌风格和出图规格。" /></section>
      ) : error ? (
        <section className="panel panel-pad stack">
          <span className="danger-text fs-13">出图设置加载失败：{error}</span>
          <div><button type="button" className="btn btn-secondary btn-sm" onClick={load}>重试</button></div>
        </section>
      ) : !loaded ? (
        <Loading />
      ) : (
        <>
          <section className="panel">
            <div className="panel-head">
              <div className="titles">
                <div className="panel-title">品牌风格</div>
                <div className="panel-sub">全店共用的配色、光线、文字和标识规则，不要把单一商品的道具或规格写进这里</div>
              </div>
              {editable && (baseStyle || styleDraft) && (
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  disabled={styleDraft === null}
                  onClick={() => setStyleDraft(baseStyle ? null : undefined)}
                >
                  {baseStyle ? '清除品牌风格' : '清空输入'}
                </button>
              )}
            </div>
            <div className="panel-pad stack">
              {styleDraft === null ? (
                <div className="settings-note">
                  <span>已标记为清除品牌风格，点击底部「保存更改」后生效。</span>
                  <button type="button" className="btn btn-ghost btn-sm" onClick={() => setStyleDraft(undefined)}>撤销</button>
                </div>
              ) : (
                <>
                  {brandStyleFields.map(({ key, label, limit, placeholder }) => (
                    <Field key={key} label={label} req={key === 'name'}>
                      <input
                        className="input"
                        maxLength={limit}
                        disabled={!editable}
                        placeholder={placeholder}
                        value={effectiveStyle[key]}
                        onChange={e => setStyleDraft({ ...effectiveStyle, [key]: e.target.value })}
                      />
                    </Field>
                  ))}
                  {styleInvalid && <span className="danger-text fs-12">请填写风格名称。</span>}
                </>
              )}
            </div>
          </section>

          <section className="panel">
            <div className="panel-head">
              <div className="titles">
                <div className="panel-title">出图规格与默认场景</div>
                <div className="panel-sub">决定本店默认导出的画幅比例、详情图宽度、默认拍摄场景及最后一屏「关于我们」</div>
              </div>
            </div>
            <div className="panel-pad stack">
              <div className="form-row">
                <div className="form-field">
                  <span className="label">主图导出比例</span>
                  <div className="inline" style={{ minHeight: 32 }}>
                    {RATIOS.map(([k, l]) => (
                      <label key={k} className="filter-opt">
                        <input
                          type="checkbox"
                          className="check"
                          disabled={!editable}
                          checked={ratios.includes(k)}
                          onChange={() => toggleRatio(k)}
                        />
                        {l}
                      </label>
                    ))}
                  </div>
                  <span className="help">都不勾 = 按模板（3:4 和 1:1 都出）</span>
                </div>
                <Field label="详情图宽度（像素）" hint="0 = 按模板；淘宝常用 750，天猫 790">
                  <input
                    className="input mono"
                    type="number"
                    min={0}
                    max={1500}
                    step={10}
                    disabled={!editable}
                    value={width}
                    onChange={e => setWidth(Math.max(0, Math.min(1500, Number(e.target.value) || 0)))}
                  />
                </Field>
              </div>
              <Field label="默认场景" hint="未单独指定场景的商品默认使用此场景">
                <select className="input" disabled={!editable} value={scene} onChange={e => setScene(Number(e.target.value))}>
                  <option value={0}>使用全局默认</option>
                  {scenes.map(s => <option key={s.id} value={s.id}>{s.name}{s.shop_id ? '' : '（通用）'}</option>)}
                </select>
              </Field>
              <Field label="「关于我们」文案" hint="详情页尾屏品牌简介；留空则沿用品类默认规范">
                <textarea
                  className="textarea"
                  rows={3}
                  maxLength={300}
                  disabled={!editable}
                  value={about}
                  onChange={e => setAbout(e.target.value)}
                  placeholder={'珠光秘境，做珍珠和水晶的小饰品。\n每一款都是我们自己挑、自己拍、自己打包。'}
                />
              </Field>
            </div>
          </section>

          {editable && (
            <DirtyBar
              dirty={dirty}
              saving={busy}
              disabled={styleInvalid}
              onSave={save}
              onReset={reset}
            />
          )}
        </>
      )}
    </div>
  )
}

function CreativeDefaultsTab({
  shopId,
  canReadCreative,
  canViewModels,
  editable,
}: {
  shopId: number
  canReadCreative: boolean
  canViewModels: boolean
  editable: boolean
}) {
  const toast = useToast()
  const [loaded, setLoaded] = useState(false)
  const [error, setError] = useState('')
  const [baseModels, setBaseModels] = useState<ShopCreative['models']>({})
  const [modelsCfg, setModelsCfg] = useState<ShopCreative['models']>({})
  const [baseTplSet, setBaseTplSet] = useState<Record<string, string>>({})
  const [tplSet, setTplSet] = useState<Record<string, string>>({})
  const [shopModels, setShopModels] = useState<ShopModel[]>([])
  const [tpls, setTpls] = useState<CreativeTemplate[]>([])
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    if (!canReadCreative) { setLoaded(true); return }
    setError('')
    try {
      const [c, t, m] = await Promise.all([
        creativeApi.shop(shopId),
        creativeApi.templates({}).then(r => r.items || []).catch(() => [] as CreativeTemplate[]),
        canViewModels && !mockOn()
          ? api<Page<ShopModel>>('/api/models' + qs({ shop_id: shopId, page_size: 100 })).then(r => r.items || []).catch(() => [] as ShopModel[])
          : Promise.resolve([] as ShopModel[]),
      ])
      const bm = c.models || {}
      const bt = { ...(c.template_set || {}) }
      setBaseModels(bm)
      setModelsCfg({ ...bm })
      setBaseTplSet(bt)
      setTplSet({ ...bt })
      setTpls(t)
      setShopModels(m)
      setLoaded(true)
    } catch (e) {
      setError(errText(e))
      setLoaded(true)
    }
  }, [shopId, canReadCreative, canViewModels])
  useEffect(() => { void load() }, [load])

  const cleanTemplateSet = (raw: Record<string, string>) => {
    const out: Record<string, string> = {}
    for (const [k, v] of Object.entries(raw)) {
      if (v) out[k] = v
    }
    return out
  }

  const slotTpls = (slot: string) => tpls.filter(t => t.slot === slot && t.enabled)
  const multiSlots = [...MAIN_SLOTS, ...DETAIL_SLOTS].filter(sl => slotTpls(sl).length > 1)
  const dirty =
    JSON.stringify(modelsCfg) !== JSON.stringify(baseModels) ||
    JSON.stringify(cleanTemplateSet(tplSet)) !== JSON.stringify(cleanTemplateSet(baseTplSet))

  const save = async () => {
    if (!editable || busy) return
    setBusy(true)
    try {
      const cleaned = cleanTemplateSet(tplSet)
      await creativeApi.patchShop(shopId, { models: modelsCfg, template_set: cleaned })
      setBaseModels({ ...modelsCfg })
      setBaseTplSet(cleaned)
      setTplSet(cleaned)
      toast('模特与默认模板设置已保存', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  if (!canReadCreative) {
    return <section className="panel"><Empty title="需要出图权限" desc="请联系管理员开通 creative.run 或 creative.template 权限。" /></section>
  }
  if (error) {
    return (
      <section className="panel panel-pad stack">
        <span className="danger-text fs-13">加载失败：{error}</span>
        <div><button type="button" className="btn btn-secondary btn-sm" onClick={load}>重试</button></div>
      </section>
    )
  }
  if (!loaded) return <Loading />

  return (
    <div className="stack">
      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">店铺固定模特</div>
            <div className="panel-sub">模特类出图位使用这里绑定的固定模特；未选时对应位置会提示先来这里配置</div>
          </div>
          <Link className="btn btn-ghost btn-sm" to="/models">管理模特库<ExternalLink /></Link>
        </div>
        <div className="panel-pad stack">
          {!canViewModels ? (
            <div className="t3 fs-12">当前账号无 `model.view` 权限，无法加载模特列表。</div>
          ) : (
            <>
              <div className="settings-grid-3">
                {(Object.keys(MODEL_SLOT) as (keyof typeof MODEL_SLOT)[]).map(k => (
                  <Field key={k} label={MODEL_SLOT[k]}>
                    <select
                      className="input"
                      disabled={!editable}
                      value={modelsCfg[k] || 0}
                      onChange={e => setModelsCfg({ ...modelsCfg, [k]: Number(e.target.value) || null })}
                    >
                      <option value={0}>不启用</option>
                      {shopModels.filter(m => !m.archived).map(m => <option key={m.id} value={m.id}>{m.name}</option>)}
                    </select>
                  </Field>
                ))}
              </div>
              {shopModels.length === 0 && (
                <div className="fs-12 t3">
                  当前店铺尚未配置模特，请先前往 <Link className="link" to="/models">模特库</Link> 添加。
                </div>
              )}
            </>
          )}
        </div>
      </section>

      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">各位置默认模板</div>
            <div className="panel-sub">只列出有多个启用模板的位置；只有一个模板的位置自动使用该模板</div>
          </div>
          <Link className="btn btn-ghost btn-sm" to="/templates">去模板库管理<ExternalLink /></Link>
        </div>
        <div className="panel-pad stack">
          {multiSlots.length === 0 ? (
            <div className="t3 fs-12">目前没有需要二选一的位置。</div>
          ) : (
            <div className="form-row">
              {multiSlots.map(sl => (
                <Field key={sl} label={`${sl.startsWith('d') ? '详情' : '主图'} · ${slotName(sl)}`}>
                  <select
                    className="input"
                    disabled={!editable}
                    value={tplSet[sl] || ''}
                    onChange={e => {
                      const val = e.target.value
                      setTplSet(prev => {
                        const next = { ...prev }
                        if (!val) delete next[sl]
                        else next[sl] = val
                        return next
                      })
                    }}
                  >
                    <option value="">按规则自动匹配</option>
                    {slotTpls(sl).map(t => <option key={t.key} value={t.key}>{t.name}</option>)}
                  </select>
                </Field>
              ))}
            </div>
          )}
          <div className="fs-12 t4">首屏风格在每次出图时选择；尺寸位按尺寸个数自动选模特对比或刻度尺。</div>
        </div>
      </section>

      {editable && (
        <DirtyBar
          dirty={dirty}
          saving={busy}
          onSave={save}
          onReset={() => { setModelsCfg({ ...baseModels }); setTplSet({ ...baseTplSet }) }}
        />
      )}
    </div>
  )
}

function OpsShopTab({
  shopId,
  canViewVoice,
  canEditVoice,
  canViewBudget,
  canEditBudget,
}: {
  shopId: number
  canViewVoice: boolean
  canEditVoice: boolean
  canViewBudget: boolean
  canEditBudget: boolean
}) {
  const toast = useToast()
  const [loadedVoice, setLoadedVoice] = useState(false)
  const [baseVoice, setBaseVoice] = useState({ text: '', examples: '' })
  const [voice, setVoice] = useState({ text: '', examples: '' })
  const [voiceAt, setVoiceAt] = useState('')

  const [loadedBudget, setLoadedBudget] = useState(false)
  const [baseBudget, setBaseBudget] = useState('')
  const [budget, setBudget] = useState('')

  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (canViewVoice) {
      api<{ text: string; examples: string[]; updated_at: string }>(`/api/shops/${shopId}/voice`)
        .then(r => {
          const next = { text: r.text || '', examples: (r.examples || []).join('\n') }
          setBaseVoice(next)
          setVoice(next)
          setVoiceAt(r.updated_at || '')
        })
        .catch(() => {})
        .finally(() => setLoadedVoice(true))
    } else setLoadedVoice(true)

    if (canViewBudget) {
      marketApi.shop(shopId)
        .then(r => {
          const val = r.daily_budget_cents === null ? '' : String(r.daily_budget_cents / 100)
          setBaseBudget(val)
          setBudget(val)
        })
        .catch(() => {})
        .finally(() => setLoadedBudget(true))
    } else setLoadedBudget(true)
  }, [shopId, canViewVoice, canViewBudget])

  const voiceDirty = canEditVoice && (voice.text !== baseVoice.text || voice.examples !== baseVoice.examples)
  const budgetDirty = canEditBudget && budget !== baseBudget
  const dirty = voiceDirty || budgetDirty

  const save = async () => {
    if (busy || !dirty) return
    const bv = budget.trim()
    if (budgetDirty && bv && !/^\d+(\.\d{1,2})?$/.test(bv)) {
      toast('请输入有效日预算（最多两位小数）', 'error')
      return
    }
    setBusy(true)
    try {
      if (voiceDirty) {
        const r = await api<{ updated_at: string }>(`/api/shops/${shopId}/voice`, {
          method: 'PUT',
          body: {
            text: voice.text.trim(),
            examples: voice.examples.split('\n').map(s => s.trim()).filter(Boolean),
          },
        })
        setBaseVoice(voice)
        setVoiceAt(r.updated_at || '')
      }
      if (budgetDirty) {
        await marketApi.saveShop(shopId, bv ? Math.round(Number(bv) * 100) : null)
        setBaseBudget(budget)
      }
      toast('已保存店铺口吻与预算', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  if (!loadedVoice || !loadedBudget) return <Loading />

  if (!canViewVoice && !canViewBudget) {
    return <section className="panel"><Empty title="暂无可查看的运营配置" desc="需要文案查看权限（copy.view）或数据查看权限（market.view）。" /></section>
  }

  return (
    <div className="stack">
      {canViewVoice && (
        <section className="panel">
          <div className="panel-head">
            <div className="titles">
              <div className="panel-title">品牌口吻与例句</div>
              <div className="panel-sub">AI 生成和改写当前店铺文案时自动引用{voiceAt ? ` · 更新于 ${voiceAt.slice(0, 10)}` : ''}</div>
            </div>
            <Link className="btn btn-ghost btn-sm" to="/copy?mode=voice">在文案中心查看<ExternalLink /></Link>
          </div>
          <div className="panel-pad stack">
            <Field label="口吻说明" hint="描述目标受众、表达语气及禁用表述">
              <textarea
                className="textarea"
                rows={6}
                readOnly={!canEditVoice}
                value={voice.text}
                onChange={e => setVoice({ ...voice, text: e.target.value })}
                placeholder={'例：\n像懂珍珠的朋友在推荐，平实、具体，不夸张。\n多讲看得见的细节（光泽、尺寸、做工），少用「高级感」「氛围感」这类空词。'}
              />
            </Field>
            <Field label="参考例句" hint="每行一句，提供符合品牌调性的示范文案供 AI 参考">
              <textarea
                className="textarea"
                rows={4}
                readOnly={!canEditVoice}
                value={voice.examples}
                onChange={e => setVoice({ ...voice, examples: e.target.value })}
                placeholder={'一颗真淡水珍珠，配一枚小小的银蝴蝶结。\n通勤日常都能戴，不抢衣服的风头。'}
              />
            </Field>
          </div>
        </section>
      )}

      {canViewBudget && (
        <section className="panel">
          <div className="panel-head">
            <div className="titles">
              <div className="panel-title">推广日预算</div>
              <div className="panel-sub">新品期建议的预算上限按此金额与 2 个毛利取小</div>
            </div>
            <Link className="btn btn-ghost btn-sm" to="/market">去数据页查看<ExternalLink /></Link>
          </div>
          <div className="panel-pad row" style={{ gap: 8 }}>
            <input
              className="input mono"
              style={{ width: 160 }}
              inputMode="decimal"
              disabled={!canEditBudget}
              placeholder="未设置"
              value={budget}
              onChange={e => setBudget(e.target.value)}
            />
            <span className="t3">元 / 天</span>
            {!canEditBudget && <Pill kind="pill-neutral" dot={false}>只读</Pill>}
          </div>
        </section>
      )}

      <DirtyBar
        dirty={dirty}
        saving={busy}
        onSave={save}
        onReset={() => { setVoice(baseVoice); setBudget(baseBudget) }}
      />
    </div>
  )
}
