import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { ExternalLink, Plus } from 'lucide-react'
import { api } from '../../lib/api'
import { aiEndpointsApi, type AIEndpoint } from '../../lib/ai'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import { UsageTab } from '../admin/Usage'
import { Field, Loading } from '../../components/ui'
import { DirtyBar } from './DirtyBar'

type CostSettings = {
  ai_models?: Record<string, string>
  ai_prices?: Record<string, number>
  quota_default?: { month_images: number | null; month_text: number | null }
}

export function AIUsageSection() {
  const { can } = useAuth()
  const toast = useToast()
  const canUsage = can('admin.users')
  const canSettings = can('admin.settings')

  const [loaded, setLoaded] = useState(!canSettings)
  const [models, setModels] = useState<string[]>([])
  const [basePrices, setBasePrices] = useState<Record<string, string>>({})
  const [prices, setPrices] = useState<Record<string, string>>({})
  const [baseQuota, setBaseQuota] = useState({ month_images: '', month_text: '' })
  const [quota, setQuota] = useState({ month_images: '', month_text: '' })
  const [customModel, setCustomModel] = useState('')
  const [busy, setBusy] = useState(false)

  const loadCost = useCallback(async () => {
    if (!canSettings) return
    try {
      const [s, epRes] = await Promise.all([
        api<CostSettings>('/api/settings'),
        aiEndpointsApi.list().catch(() => ({ items: [] as AIEndpoint[] })),
      ])
      const epModels = (epRes.items || []).flatMap(ep => [ep.text_model, ep.vision_model, ep.image_model, ep.image_alt_model])
      const pMap = Object.fromEntries(Object.entries(s.ai_prices || {}).map(([k, v]) => [k, String(v)]))
      const allModels = [...new Set([...Object.values(s.ai_models || {}), ...epModels, ...Object.keys(pMap)].filter(Boolean))]
      setModels(allModels)
      setBasePrices(pMap)
      setPrices({ ...pMap })
      const q = {
        month_images: s.quota_default?.month_images?.toString() ?? '',
        month_text: s.quota_default?.month_text?.toString() ?? '',
      }
      setBaseQuota(q)
      setQuota({ ...q })
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setLoaded(true)
    }
  }, [canSettings, toast])

  useEffect(() => { void loadCost() }, [loadCost])

  const normPrices = (m: Record<string, string>) =>
    Object.fromEntries(Object.entries(m).filter(([, v]) => (v || '').trim() !== '').sort(([a], [b]) => a.localeCompare(b)))

  const dirty =
    canSettings &&
    (JSON.stringify(normPrices(prices)) !== JSON.stringify(normPrices(basePrices)) ||
      quota.month_images !== baseQuota.month_images ||
      quota.month_text !== baseQuota.month_text)

  const addCustomModel = () => {
    const m = customModel.trim()
    if (!m) return
    if (!models.includes(m)) setModels(prev => [...prev, m])
    setCustomModel('')
  }

  const numOrNull = (v: string) => (v.trim() === '' ? null : Math.max(0, Math.floor(Number(v))))

  const save = async () => {
    if (!canSettings || busy) return
    const nextPrices: Record<string, number> = {}
    for (const [k, v] of Object.entries(prices)) {
      if ((v || '').trim() === '') continue
      const n = Number(v)
      if (!Number.isFinite(n) || n < 0) {
        toast(`模型「${k}」的单价必须是非负数字`, 'error')
        return
      }
      nextPrices[k] = n
    }
    setBusy(true)
    try {
      await api('/api/settings', {
        method: 'PATCH',
        body: {
          ai_prices: nextPrices,
          quota_default: {
            month_images: numOrNull(quota.month_images),
            month_text: numOrNull(quota.month_text),
          },
        },
      })
      setBasePrices({ ...prices })
      setBaseQuota({ ...quota })
      toast('单价与默认额度已保存', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="stack">
      {canUsage && <UsageTab />}

      {canSettings && (!loaded ? <Loading /> : (
        <>
          <section className="panel">
            <div className="panel-head">
              <div className="titles">
                <div className="panel-title">模型估算单价</div>
                <div className="panel-sub">仅用于用量报表估算费用（文本元 / 次，生图元 / 张），不影响实际 API 调用</div>
              </div>
            </div>
            <div className="panel-pad stack">
              {models.length === 0 ? (
                <div className="t3 fs-12">暂未检测到已配置的模型，请先在「渠道与路由」添加渠道，或在下方手动添加模型名。</div>
              ) : (
                <div className="model-override-grid">
                  {models.map(m => (
                    <div key={m} className="setting">
                      <div className="cell-title mono ellipsis" title={m}>{m}</div>
                      <input
                        className="input mono"
                        style={{ width: 120 }}
                        inputMode="decimal"
                        placeholder="0.00"
                        value={prices[m] ?? ''}
                        onChange={e => setPrices(prev => ({ ...prev, [m]: e.target.value }))}
                      />
                    </div>
                  ))}
                </div>
              )}
              <div className="row" style={{ gap: 8, paddingTop: 4 }}>
                <input
                  className="input mono"
                  style={{ maxWidth: 260 }}
                  placeholder="手动添加模型名，如 gpt-5.4"
                  value={customModel}
                  onChange={e => setCustomModel(e.target.value)}
                  onKeyDown={e => e.key === 'Enter' && addCustomModel()}
                />
                <button type="button" className="btn btn-secondary btn-sm" onClick={addCustomModel}>
                  <Plus />添加模型
                </button>
              </div>
            </div>
          </section>

          <section className="panel">
            <div className="panel-head">
              <div className="titles">
                <div className="panel-title">新账号默认额度</div>
                <div className="panel-sub">每月上限，留空表示不限。已有账号的额度请前往成员列表单独调整</div>
              </div>
              {canUsage && (
                <Link className="btn btn-ghost btn-sm" to="/settings/users">
                  管理成员额度<ExternalLink />
                </Link>
              )}
            </div>
            <div className="panel-pad form-row">
              <Field label="AI 生图（张 / 月）">
                <input
                  className="input mono"
                  inputMode="numeric"
                  placeholder="不限"
                  value={quota.month_images}
                  onChange={e => setQuota(prev => ({ ...prev, month_images: e.target.value }))}
                />
              </Field>
              <Field label="文本 AI（次 / 月）">
                <input
                  className="input mono"
                  inputMode="numeric"
                  placeholder="不限"
                  value={quota.month_text}
                  onChange={e => setQuota(prev => ({ ...prev, month_text: e.target.value }))}
                />
              </Field>
            </div>
          </section>

          <DirtyBar
            dirty={dirty}
            saving={busy}
            onSave={save}
            onReset={() => { setPrices({ ...basePrices }); setQuota({ ...baseQuota }) }}
          />
        </>
      ))}
    </div>
  )
}
