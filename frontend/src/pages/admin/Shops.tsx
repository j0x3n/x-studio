import { useCallback, useEffect, useRef, useState } from 'react'
import { Plus, Store, Radio, Trash2 } from 'lucide-react'
import { api, type Page } from '../../lib/api'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import type { Shop } from '../../lib/types'
import { Pill, Loading, Drawer, Field } from '../../components/ui'
import { PLATFORMS, SITES, SITE_CURRENCY, CURRENCIES, LANGUAGES, platformOf, shopLabel } from '../../lib/shops'
import { creativeApi, type BrandStyle, type HeroBrand, type ShopCreative } from '../../lib/creative'
import { sceneApi, type Scene } from '../../lib/scenes'
import '../../styles/creative.css'

const emptyBrandStyle: BrandStyle = { name: '', palette: '', light: '', typography: '', mark: '' }
const brandStyleFields = [{ key: 'name', label: '风格名称', limit: 60 }, { key: 'palette', label: '配色', limit: 160 }, { key: 'light', label: '光线', limit: 160 }, { key: 'typography', label: '文字风格', limit: 160 }, { key: 'mark', label: '店标用法', limit: 160 }] as const

// 店铺和渠道：同一平台可以开多个店（淘宝 A 店、淘宝 B 店、虾皮台湾、虾皮马来），直播间也算一个渠道。
// 每个店有自己的文案语言、币种、主图比例、详情图宽度、默认场景和「关于我们」。
export function ShopsTab() {
  const { refresh } = useAuth()
  const toast = useToast()
  const [shops, setShops] = useState<Shop[] | null>(null)
  const [edit, setEdit] = useState<Shop | 'new' | null>(null)
  const [deleting, setDeleting] = useState<number | null>(null)
  const load = useCallback(() => { api<Page<Shop>>('/api/shops?page_size=200').then(r => setShops(r.items)).catch(() => setShops([])) }, [])
  useEffect(load, [load])
  const remove = async (shop: Shop) => {
    if (deleting !== null || !confirm(`永久删除已归档店铺「${shop.name}」？\n店铺设置和账号分配会一并清除，删除后无法恢复。有上架版本、订单等关联数据时无法删除。`)) return
    setDeleting(shop.id)
    try {
      await api(`/api/shops/${shop.id}`, { method: 'DELETE' })
      setEdit(null); load(); await refresh(); toast('店铺已删除', 'ok')
    } catch (e) { toast(errText(e), 'error') } finally { setDeleting(null) }
  }
  if (!shops) return <Loading />
  return (
    <section className="panel">
      <div className="panel-head">
        <div className="titles"><div className="panel-title">店铺和渠道</div><div className="panel-sub">同一平台可以开多个店，直播间也算一个渠道。每个店有自己的语言、币种和出图规格；归档后可删除无关联数据的店铺。</div></div>
        <span className="grow" />
        <button className="btn btn-primary btn-sm" onClick={() => setEdit('new')}><Plus />新建店铺或渠道</button>
      </div>
      <div className="table-wrap"><table className="table">
        <thead><tr><th>名称</th><th>平台 / 站点</th><th>语言</th><th>币种</th><th>状态</th><th>操作</th></tr></thead>
        <tbody>{shops.map(s => (
          <tr key={s.id} className="clickable" onClick={() => setEdit(s)}>
            <td><div className="cell-person"><span className="icon-tile sm">{s.platform === 'live' ? <Radio /> : <Store />}</span><div><div className="cell-title">{s.name}</div><div className="cell-sub mono">#{s.id}</div></div></div></td>
            <td>{shopLabel(s)}</td>
            <td>{LANGUAGES[s.language] || s.language}</td>
            <td className="mono">{s.currency || '—'}</td>
            <td>{s.archived ? <Pill kind="pill-neutral">已归档</Pill> : <Pill kind="pill-success">使用中</Pill>}</td>
            <td>{s.archived && <button className="btn btn-danger btn-sm" disabled={deleting !== null} onClick={e => { e.stopPropagation(); void remove(s) }}><Trash2 />{deleting === s.id ? '删除中…' : '删除'}</button>}</td>
          </tr>
        ))}</tbody>
      </table></div>
      {edit && <ShopDrawer shop={edit === 'new' ? null : edit} deleting={deleting !== null} onDelete={remove} onClose={() => setEdit(null)} onDone={() => { setEdit(null); load(); refresh() }} />}
    </section>
  )
}

const RATIOS = [['3x4', '3:4 竖图'], ['1x1', '1:1 方图']] as const

function HeroBrandSettings({ shopId }: { shopId: number }) {
  const input = useRef<HTMLInputElement>(null)
  const [brand, setBrand] = useState<HeroBrand | null>()
  const [name, setName] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [draftUrl, setDraftUrl] = useState('')
  const [failedUrl, setFailedUrl] = useState('')
  const [saving, setSaving] = useState(false)
  const [loadError, setLoadError] = useState('')
  const [saveError, setSaveError] = useState('')
  const load = useCallback(async () => {
    setLoadError('')
    try {
      const current = (await creativeApi.heroBrand(shopId)).brand
      setBrand(current)
      setName(current?.name || '')
    } catch (e) { setLoadError(errText(e)) }
  }, [shopId])
  useEffect(() => { void load() }, [load])
  useEffect(() => {
    if (!file) { setDraftUrl(''); return }
    const url = URL.createObjectURL(file)
    setDraftUrl(url)
    return () => URL.revokeObjectURL(url)
  }, [file])
  const url = file ? draftUrl : brand?.full_url
  const trimmedName = name.trim()
  const longName = Array.from(trimmedName).length > 80
  const canSave = !!trimmedName && !longName && !!file
  const save = async () => {
    if (saving || !canSave || !file) return
    setSaving(true); setSaveError('')
    try {
      const saved = (await creativeApi.saveHeroBrand(shopId, trimmedName, file)).brand
      setBrand(saved); setName(saved.name); setFile(null)
    } catch (e) { setSaveError(errText(e)) }
    finally { setSaving(false) }
  }
  return <section className="hero-brand-settings stack">
    <div className="row between wrap"><strong>店标</strong>{brand && <span className="mono fs-12 t3">v{brand.version}</span>}</div>
    {loadError ? <div className="cr-warn" role="alert">店标加载失败。{loadError} <button className="btn btn-secondary btn-sm" type="button" onClick={load}>重试</button></div>
      : brand === undefined ? <span className="t3 fs-12" role="status">正在加载店标…</span>
        : <>
          <Field label="品牌名称" hint="用于识别店标版本。"><input className="input" value={name} disabled={saving} aria-invalid={longName || undefined} onChange={e => { setName(e.target.value); setSaveError('') }} /></Field>
          {longName && <span className="fs-12 danger-text" role="alert">品牌名称最多 80 字。</span>}
          <div className="hero-brand-file">
            {url && url !== failedUrl && <img className="hero-brand-thumb" src={url} alt="店标原图" onError={() => setFailedUrl(url)} />}
            <div className="hero-brand-info"><div>店标原图</div><span className="fs-12 t3">{url && url === failedUrl ? '预览不可用' : file?.name || (brand ? '已保存' : '未选择')}</span></div>
            <button className="btn btn-secondary btn-sm" type="button" disabled={saving} onClick={() => input.current?.click()}>{file || brand ? '更换 PNG' : '选择 PNG'}</button>
            <input ref={input} type="file" accept="image/png,.png" hidden onChange={e => { const selected = e.currentTarget.files?.[0]; if (selected) { setFile(selected); setSaveError('') } e.currentTarget.value = '' }} />
          </div>
          {saveError && <div className="cr-warn" role="alert">{saveError}</div>}
          <div className="row between wrap"><span className="t3 fs-12">{brand ? '' : '未配置店标'}</span><button className="btn btn-secondary btn-sm" type="button" disabled={saving || !canSave} onClick={save}>{saving ? '保存中…' : '保存店标版本'}</button></div>
        </>}
  </section>
}

function ShopDrawer({ shop, deleting, onDelete, onClose, onDone }: { shop: Shop | null; deleting: boolean; onDelete: (shop: Shop) => Promise<void>; onClose: () => void; onDone: () => void }) {
  const toast = useToast()
  const { can } = useAuth()
  const legacy = shop?.platform === 'shopee_tw'
  const [name, setName] = useState(shop?.name || '')
  const [platform, setPlatform] = useState<string>(legacy ? 'shopee' : shop?.platform || 'taobao')
  const [site, setSite] = useState(legacy ? 'tw' : shop?.site || '')
  const [currency, setCurrency] = useState(shop?.currency || (legacy ? 'TWD' : shop ? '' : 'CNY'))
  const [language, setLanguage] = useState(shop?.language || 'zh-CN')
  const [archived, setArchived] = useState(!!shop?.archived)
  const [busy, setBusy] = useState(false)
  // 出图设置（creative 店铺设置 + 场景库的店铺默认），只有建好的店能改
  const creativeEdit = !!shop && can('creative.template')
  const [cfg, setCfg] = useState<ShopCreative | null>(null)
  const [cfgError, setCfgError] = useState('')
  const [brandDraft, setBrandDraft] = useState<BrandStyle | null>()
  const [scenes, setScenes] = useState<Scene[]>([])
  const [scene, setScene] = useState(0)
  const [scene0, setScene0] = useState(0)
  const loadSettings = useCallback(async () => {
    if (!creativeEdit || !shop) return
    setCfgError('')
    try { setCfg(await creativeApi.shop(shop.id)) } catch (e) { setCfgError(errText(e)) }
  }, [creativeEdit, shop])
  useEffect(() => {
    if (!creativeEdit || !shop) return
    void loadSettings()
    sceneApi.list({ shop_id: shop.id }).then(setScenes).catch(() => setScenes([]))
  }, [creativeEdit, shop, loadSettings])
  useEffect(() => {
    if (!creativeEdit || !shop) return
    sceneApi.shopBinding(shop.id).then(id => { setScene(id || 0); setScene0(id || 0) }).catch(() => {})
  }, [creativeEdit, shop])

  const p = platformOf(platform)
  const pickPlatform = (k: string) => {
    setPlatform(k)
    if (!platformOf(k)?.sites) setSite('')
    if (k === 'taobao' || k === 'tmall' || k === 'pdd' || k === 'douyin' || k === 'xiaohongshu') { setCurrency('CNY'); setLanguage('zh-CN') }
  }
  const pickSite = (k: string) => { setSite(k); if (SITE_CURRENCY[k]) setCurrency(SITE_CURRENCY[k]); if (k === 'tw') setLanguage('zh-TW') }
  const save = async () => {
    if (p?.sites && !site) return toast(`${p.name}要选站点`, 'error')
    if (brandDraft && !brandDraft.name.trim()) return
    setBusy(true)
    try {
      const body = { name: name.trim(), platform, site: p?.sites ? site : '', currency, language, archived }
      if (shop) await api(`/api/shops/${shop.id}`, { method: 'PATCH', body })
      else await api('/api/shops', { body })
      if (shop && creativeEdit && cfg) {
        await creativeApi.saveShop(shop.id, cfg, brandDraft)
        if (scene !== scene0) await sceneApi.bind({ shop_id: shop.id, scene_id: scene || null })
      }
      toast('已保存', 'ok'); onDone()
    } catch (e) { toast(errText(e), 'error') } finally { setBusy(false) }
  }
  const ratios = cfg?.main_ratios || []
  const brandStyle = (brandDraft === undefined ? cfg?.brand_style : brandDraft) ?? emptyBrandStyle
  const toggleRatio = (k: string) => cfg && setCfg({ ...cfg, main_ratios: ratios.includes(k) ? ratios.filter(x => x !== k) : [...ratios, k] })
  return (
    <Drawer title={shop ? `编辑 · ${shop.name}` : '新建店铺或渠道'} width={480} onClose={onClose} foot={<>
      {shop?.archived && <><button className="btn btn-danger" disabled={busy || deleting} onClick={() => void onDelete(shop)}><Trash2 />{deleting ? '删除中…' : '删除店铺'}</button><span className="grow" /></>}
      <button className="btn btn-secondary" onClick={onClose}>取消</button>
      <button className="btn btn-primary" disabled={busy || deleting || !name.trim() || (!!brandDraft && !brandDraft.name.trim())} onClick={save}>保存</button>
    </>}>
      <Field label="名称" req hint="同平台开了几个店，用名字区分"><input className="input" value={name} onChange={e => setName(e.target.value)} placeholder={platform === 'live' ? '如：抖音直播间（晚场）' : '如：淘宝 · 珠光秘境旗舰、虾皮马来店'} /></Field>
      <div className="form-row">
        <Field label="平台"><select className="input" value={platform} onChange={e => pickPlatform(e.target.value)}>
          {PLATFORMS.map(x => <option key={x.key} value={x.key}>{x.name}</option>)}</select></Field>
        {p?.sites ? <Field label="站点" req><select className="input" value={site} onChange={e => pickSite(e.target.value)}>
          <option value="">选站点</option>{Object.entries(SITES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></Field> : <span />}
      </div>
      <div className="form-row">
        <Field label="文案语言"><select className="input" value={language} onChange={e => setLanguage(e.target.value)}>
          {Object.entries(LANGUAGES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></Field>
        <Field label="币种"><select className="input mono" value={currency} onChange={e => setCurrency(e.target.value)}>
          <option value="">不填</option>{CURRENCIES.map(c => <option key={c} value={c}>{c}</option>)}</select></Field>
      </div>
      {platform === 'live' && <div className="help">直播间这次先能挂商品；直播背景、讲解卡、口播稿下一轮和 AI 主视频一起做。</div>}

      {creativeEdit && <>
        <div className="form-section-title">出图</div>
        {shop && <HeroBrandSettings key={shop.id} shopId={shop.id} />}
        {cfgError ? <div className="status-note" role="alert">出图设置加载失败：{cfgError} <button type="button" className="btn btn-secondary btn-sm" onClick={loadSettings}>重试</button></div> : !cfg ? <Loading /> : <>
          <details><summary>品牌风格{cfg.brand_style ? '' : ' · 未设置'}</summary>
            <div className="stack" style={{ marginTop: 10 }}>
              {brandStyleFields.map(({ key, label, limit }) => <Field key={key} label={label} req={key === 'name'}>
                <input className="input" maxLength={limit} value={brandStyle[key]} onChange={e => setBrandDraft({ ...brandStyle, [key]: e.target.value })} />
              </Field>)}
              {brandDraft && !brandDraft.name.trim() && <span className="danger-text fs-12">请填写风格名称。</span>}
              {(cfg.brand_style || brandDraft) && <div className="inline"><button type="button" className="btn btn-secondary btn-sm" disabled={brandDraft === null} onClick={() => setBrandDraft(cfg.brand_style ? null : undefined)}>{cfg.brand_style ? '清除品牌风格' : '清空输入'}</button>{brandDraft === null && <span className="t3 fs-12">保存后清除</span>}</div>}
            </div>
          </details>
          <div className="form-field"><span className="label">主图导出比例<span className="help">都不勾 = 按模板（3:4 和 1:1 都出）</span></span>
            <div className="inline">{RATIOS.map(([k, l]) => <label key={k} className="filter-opt"><input type="checkbox" className="check" checked={ratios.includes(k)} onChange={() => toggleRatio(k)} />{l}</label>)}</div>
          </div>
          <Field label="详情图宽度（像素）" hint="0 = 按模板；淘宝常用 750，天猫 790">
            <input className="input mono" type="number" min={0} max={1500} step={10} value={cfg.detail_width || 0} onChange={e => setCfg({ ...cfg, detail_width: Math.max(0, Math.min(1500, Number(e.target.value) || 0)) })} />
          </Field>
          <Field label="默认场景" hint="这个店没单独指定场景的款都用它">
            <select className="input" value={scene} onChange={e => setScene(Number(e.target.value))}>
              <option value={0}>不设（用全局默认）</option>
              {scenes.map(s => <option key={s.id} value={s.id}>{s.name}{s.shop_id ? '' : '（通用）'}</option>)}
            </select>
          </Field>
          <Field label="「关于我们」写什么" hint="详情页最后一屏的三行字；空着就按品类里的写法">
            <textarea className="textarea" rows={3} maxLength={300} value={cfg.about_text || ''} onChange={e => setCfg({ ...cfg, about_text: e.target.value })} placeholder={'珠光秘境，做珍珠和水晶的小饰品。\n每一款都是我们自己挑、自己拍、自己打包。'} />
          </Field>
        </>}
      </>}

      {shop && (
        <label className="setting" style={{ cursor: 'pointer' }}>
          <div><div className="cell-title">归档</div><div className="fs-12 t3">归档后不能再新建上架版本，已有数据保留。</div></div>
          <input type="checkbox" className="switch" checked={archived} onChange={e => setArchived(e.target.checked)} />
        </label>
      )}
    </Drawer>
  )
}
