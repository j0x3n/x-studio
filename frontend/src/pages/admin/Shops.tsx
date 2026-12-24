import { useCallback, useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { ChevronRight, Plus, Radio, Store, Trash2 } from 'lucide-react'
import { api, type Page } from '../../lib/api'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import type { Shop } from '../../lib/types'
import { Drawer, Empty, Field, Loading, Pill } from '../../components/ui'
import { CURRENCIES, LANGUAGES, PLATFORMS, SITES, SITE_CURRENCY, platformOf, shopLabel } from '../../lib/shops'
import { creativeApi, type HeroBrand } from '../../lib/creative'
import '../../styles/creative.css'

export function ShopsTab() {
  const { refresh, can } = useAuth()
  const toast = useToast()
  const nav = useNavigate()
  const canManageShops = can('admin.shops')
  const [shops, setShops] = useState<Shop[] | null>(null)
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState<number | null>(null)

  const load = useCallback(() => {
    api<Page<Shop>>('/api/shops?page_size=200')
      .then(r => setShops(r.items || []))
      .catch(() => setShops([]))
  }, [])
  useEffect(load, [load])

  const remove = async (shop: Shop) => {
    if (deleting !== null || !confirm(`永久删除已归档店铺「${shop.name}」？\n店铺设置和账号分配会一并清除，删除后无法恢复。有上架版本、订单等关联数据时无法删除。`)) return
    setDeleting(shop.id)
    try {
      await api(`/api/shops/${shop.id}`, { method: 'DELETE' })
      load()
      await refresh()
      toast('店铺已删除', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setDeleting(null)
    }
  }

  if (!shops) return <Loading />

  return (
    <section className="panel">
      <div className="panel-head">
        <div className="titles">
          <div className="panel-title">店铺和渠道</div>
          <div className="panel-sub">支持同平台多店铺与直播间渠道；点击进入店铺配置页，统一管理基础信息、品牌视觉、模特模板、文案口吻与日预算。</div>
        </div>
        {canManageShops && (
          <button type="button" className="btn btn-primary btn-sm" onClick={() => setCreating(true)}>
            <Plus />新建店铺或渠道
          </button>
        )}
      </div>
      {shops.length === 0 ? (
        <Empty title="暂无店铺" desc="点击右上角「新建店铺或渠道」开始配置。" />
      ) : (
        <div className="table-wrap"><table className="table">
          <thead>
            <tr>
              <th>名称</th>
              <th>平台 / 站点</th>
              <th>语言</th>
              <th>币种</th>
              <th>状态</th>
              <th className="right">操作</th>
            </tr>
          </thead>
          <tbody>{shops.map(s => (
            <tr key={s.id} className="clickable" onClick={() => nav(`/settings/shops/${s.id}`)}>
              <td>
                <div className="cell-person">
                  <span className="icon-tile sm">{s.platform === 'live' ? <Radio /> : <Store />}</span>
                  <div>
                    <div className="cell-title">{s.name}</div>
                    <div className="cell-sub mono">#{s.id}</div>
                  </div>
                </div>
              </td>
              <td>{shopLabel(s)}</td>
              <td>{LANGUAGES[s.language] || s.language}</td>
              <td className="mono">{s.currency || '—'}</td>
              <td>{s.archived ? <Pill kind="pill-neutral">已归档</Pill> : <Pill kind="pill-success">使用中</Pill>}</td>
              <td className="right">
                <div className="inline" style={{ justifyContent: 'flex-end' }}>
                  {canManageShops && s.archived && (
                    <button
                      type="button"
                      className="btn btn-danger btn-sm"
                      disabled={deleting !== null}
                      onClick={e => { e.stopPropagation(); void remove(s) }}
                    >
                      <Trash2 />{deleting === s.id ? '删除中…' : '删除'}
                    </button>
                  )}
                  <button
                    type="button"
                    className="btn btn-ghost btn-sm"
                    onClick={e => { e.stopPropagation(); nav(`/settings/shops/${s.id}`) }}
                  >
                    配置<ChevronRight />
                  </button>
                </div>
              </td>
            </tr>
          ))}</tbody>
        </table></div>
      )}
      {creating && (
        <NewShopDrawer
          onClose={() => setCreating(false)}
          onCreated={async id => {
            setCreating(false)
            await refresh()
            nav(`/settings/shops/${id}`)
          }}
        />
      )}
    </section>
  )
}

function NewShopDrawer({ onClose, onCreated }: { onClose: () => void; onCreated: (id: number) => void | Promise<void> }) {
  const toast = useToast()
  const [name, setName] = useState('')
  const [platform, setPlatform] = useState('taobao')
  const [site, setSite] = useState('')
  const [currency, setCurrency] = useState('CNY')
  const [language, setLanguage] = useState('zh-CN')
  const [busy, setBusy] = useState(false)

  const p = platformOf(platform)
  const pickPlatform = (k: string) => {
    setPlatform(k)
    if (!platformOf(k)?.sites) setSite('')
    if (k === 'taobao' || k === 'tmall' || k === 'pdd' || k === 'douyin' || k === 'xiaohongshu') {
      setCurrency('CNY')
      setLanguage('zh-CN')
    }
  }
  const pickSite = (k: string) => {
    setSite(k)
    if (SITE_CURRENCY[k]) setCurrency(SITE_CURRENCY[k])
    if (k === 'tw') setLanguage('zh-TW')
  }
  const save = async () => {
    if (p?.sites && !site) return toast(`请选择${p.name}站点`, 'error')
    setBusy(true)
    try {
      const res = await api<{ shop: { id: number } }>('/api/shops', {
        body: { name: name.trim(), platform, site: p?.sites ? site : '', currency, language, archived: false },
      })
      toast('店铺已创建，继续完善品牌与出图设置', 'ok')
      await onCreated(res.shop.id)
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Drawer
      title="新建店铺或渠道"
      width={460}
      onClose={onClose}
      foot={
        <>
          <button type="button" className="btn btn-secondary" onClick={onClose}>取消</button>
          <button type="button" className="btn btn-primary" disabled={busy || !name.trim()} onClick={() => void save()}>
            {busy ? '创建中…' : '创建并进入配置'}
          </button>
        </>
      }
    >
      <Field label="名称" req hint="同平台存在多个店铺时用于区分">
        <input
          className="input"
          autoFocus
          value={name}
          onChange={e => setName(e.target.value)}
          placeholder={platform === 'live' ? '如：抖音直播间（晚场）' : '如：淘宝 · 珠光秘境旗舰、虾皮马来店'}
        />
      </Field>
      <div className="form-row">
        <Field label="平台">
          <select className="input" value={platform} onChange={e => pickPlatform(e.target.value)}>
            {PLATFORMS.map(x => <option key={x.key} value={x.key}>{x.name}</option>)}
          </select>
        </Field>
        {p?.sites ? (
          <Field label="站点" req>
            <select className="input" value={site} onChange={e => pickSite(e.target.value)}>
              <option value="">请选择站点</option>
              {Object.entries(SITES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
            </select>
          </Field>
        ) : <span />}
      </div>
      <div className="form-row">
        <Field label="文案语言">
          <select className="input" value={language} onChange={e => setLanguage(e.target.value)}>
            {Object.entries(LANGUAGES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
          </select>
        </Field>
        <Field label="币种">
          <select className="input mono" value={currency} onChange={e => setCurrency(e.target.value)}>
            <option value="">未指定</option>
            {CURRENCIES.map(c => <option key={c} value={c}>{c}</option>)}
          </select>
        </Field>
      </div>
      <div className="help">创建后会自动进入店铺配置页，可继续上传店标、设置品牌风格、绑定模特与默认模板。</div>
    </Drawer>
  )
}

export function HeroBrandSettings({ shopId, readOnly = false }: { shopId: number; readOnly?: boolean }) {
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
    } catch (e) {
      setLoadError(errText(e))
    }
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
  const canSave = !readOnly && !!trimmedName && !longName && !!file

  const save = async () => {
    if (saving || !canSave || !file) return
    setSaving(true)
    setSaveError('')
    try {
      const saved = (await creativeApi.saveHeroBrand(shopId, trimmedName, file)).brand
      setBrand(saved)
      setName(saved.name)
      setFile(null)
    } catch (e) {
      setSaveError(errText(e))
    } finally {
      setSaving(false)
    }
  }

  return (
    <section className="hero-brand-settings stack">
      <div className="row between wrap">
        <span className="fs-13 t2">独立版本上传 · 保存即生成新版本</span>
        {brand && <Pill kind="pill-neutral" dot={false}>v{brand.version}</Pill>}
      </div>
      {loadError ? (
        <div className="cr-warn" role="alert">
          店标加载失败。{loadError}{' '}
          <button className="btn btn-secondary btn-sm" type="button" onClick={load}>重试</button>
        </div>
      ) : brand === undefined ? (
        <span className="t3 fs-12" role="status">正在加载店标…</span>
      ) : (
        <>
          <Field label="品牌名称" hint="用于识别店标版本，不会自动画到首图上。">
            <input
              className="input"
              value={name}
              disabled={saving || readOnly}
              aria-invalid={longName || undefined}
              onChange={e => { setName(e.target.value); setSaveError('') }}
            />
          </Field>
          {longName && <span className="fs-12 danger-text" role="alert">品牌名称最多 80 字。</span>}
          <div className="hero-brand-file">
            {url && url !== failedUrl && (
              <img className="hero-brand-thumb" src={url} alt="店标原图" onError={() => setFailedUrl(url)} />
            )}
            <div className="hero-brand-info">
              <div>店标原图</div>
              <span className="fs-12 t3">{url && url === failedUrl ? '预览不可用' : file?.name || (brand ? '已保存' : '未选择')}</span>
            </div>
            {!readOnly && (
              <>
                <button className="btn btn-secondary btn-sm" type="button" disabled={saving} onClick={() => input.current?.click()}>
                  {file || brand ? '更换 PNG' : '选择 PNG'}
                </button>
                <input
                  ref={input}
                  type="file"
                  accept="image/png,.png"
                  hidden
                  onChange={e => {
                    const selected = e.currentTarget.files?.[0]
                    if (selected) { setFile(selected); setSaveError('') }
                    e.currentTarget.value = ''
                  }}
                />
              </>
            )}
          </div>
          {saveError && <div className="cr-warn" role="alert">{saveError}</div>}
          <div className="row between wrap">
            <span className="t3 fs-12">{brand ? '' : '未配置店标'}</span>
            {!readOnly && (
              <button className="btn btn-primary btn-sm" type="button" disabled={saving || !canSave} onClick={save}>
                {saving ? '保存中…' : '保存店标版本'}
              </button>
            )}
          </div>
        </>
      )}
    </section>
  )
}
