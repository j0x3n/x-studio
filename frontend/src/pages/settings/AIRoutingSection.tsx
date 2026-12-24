import { useCallback, useEffect, useState } from 'react'
import { ChevronRight, Image as ImageIcon, MessageSquareText, RefreshCw } from 'lucide-react'
import { api } from '../../lib/api'
import { aiEndpointsApi, type AIEndpoint, type EnvAISummary } from '../../lib/ai'
import { useToast, errText } from '../../lib/toast'
import { AIEndpointsPanel } from '../../components/AIEndpointsPanel'
import { Loading, Pill } from '../../components/ui'
import { DirtyBar } from './DirtyBar'

type SettingsPayload = {
  ai_providers?: { text?: string; image?: string; apply_to_workbench?: boolean }
  ai_models?: Record<string, string>
}

const TEXT_FEATURES: [string, string][] = [
  ['classify', '照片分拣（看图）'],
  ['tag', '图片打标签（看图）'],
  ['copy', '写文案'],
  ['copy_rewrite', '改写文案'],
  ['copy_check', '文案合规审查'],
  ['tryon_analyze', '试穿·商品识别（看图）'],
  ['assistant', 'AI 助手'],
  ['document_analyze', '采购单据识别（看图）'],
  ['finance_explain', '财务·解释对账差异'],
  ['creative_verify', 'AI 出图·复核（看图）'],
  ['creative_text', 'AI 出图·图上文字核对（看图）'],
  ['title_suggest', '标题优化'],
  ['ops_advice', '运营诊断'],
]

const IMAGE_FEATURES: [string, string][] = [
  ['enhance', '一键出图·高清化'],
  ['fill', 'AI 补图'],
  ['upscale', '图片处理·高清化'],
  ['process', '图片处理·AI 改图'],
  ['model_create', '模特库·创建与参考图'],
  ['tryon', '试穿·生成穿戴照'],
  ['creative', 'AI 出图·生成和改图'],
  ['prop_generate', '道具库·生成参考图'],
  ['prop_views', '道具库·补其他角度'],
  ['scene_plate', '场景库·生成定场图'],
  ['image_alt', '生图备用模型'],
]

const FEATURE_HINT: Record<string, string> = {
  image_alt: '留空自动：sunburst ↔ flare 互为备用',
}

type ProviderDraft = { text: string; image: string; apply_to_workbench: boolean }

export function AIRoutingSection() {
  const toast = useToast()
  const [loaded, setLoaded] = useState(false)
  const [baseProvider, setBaseProvider] = useState<ProviderDraft>({ text: 'api', image: 'api', apply_to_workbench: false })
  const [provider, setProvider] = useState<ProviderDraft>({ text: 'api', image: 'api', apply_to_workbench: false })
  const [manualApplyTouched, setManualApplyTouched] = useState(false)
  const [baseModels, setBaseModels] = useState<Record<string, string>>({})
  const [models, setModels] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)

  const [endpoints, setEndpoints] = useState<AIEndpoint[]>([])
  const [envSummary, setEnvSummary] = useState<EnvAISummary | null>(null)
  const [codexStatus, setCodexStatus] = useState<{ configured: boolean; available: boolean; message: string } | null>(null)
  const [codexError, setCodexError] = useState('')

  const loadCodexStatus = useCallback(() => {
    setCodexError('')
    api<{ configured: boolean; available: boolean; message: string }>('/api/local-codex/status')
      .then(setCodexStatus)
      .catch(e => setCodexError(errText(e)))
  }, [])

  const loadEndpoints = useCallback(async () => {
    try {
      const res = await aiEndpointsApi.list()
      setEndpoints(res.items || [])
      setEnvSummary(res.env || null)
    } catch (e) {
      toast(errText(e), 'error')
    }
  }, [toast])

  useEffect(() => {
    loadCodexStatus()
    void loadEndpoints()
    api<SettingsPayload>('/api/settings')
      .then(r => {
        const p: ProviderDraft = {
          text: r.ai_providers?.text || 'api',
          image: r.ai_providers?.image || 'api',
          apply_to_workbench: Boolean(r.ai_providers?.apply_to_workbench),
        }
        setBaseProvider(p)
        setProvider(p)
        setManualApplyTouched(r.ai_providers?.apply_to_workbench !== undefined)
        const m = r.ai_models || {}
        setBaseModels(m)
        setModels({ ...m })
        setLoaded(true)
      })
      .catch(e => {
        toast(errText(e), 'error')
        setLoaded(true)
      })
  }, [toast, loadEndpoints, loadCodexStatus])

  if (!loaded) return <Loading />

  const enabledEndpoints = endpoints.filter(ep => ep.enabled)
  const providerName = (ref: string) => {
    if (ref === 'codex') return '本机 Codex'
    if (ref === 'api' || !ref) return '环境变量默认 API'
    const found = endpoints.find(ep => `custom:${ep.id}` === ref)
    return found ? found.name : ref
  }

  const cleanModels = (raw: Record<string, string>) => {
    const entries = Object.entries(raw).filter(([, v]) => (v || '').trim() !== '').sort(([a], [b]) => a.localeCompare(b))
    return Object.fromEntries(entries)
  }
  const customizedCount = Object.keys(cleanModels(models)).length
  const dirty =
    JSON.stringify(provider) !== JSON.stringify(baseProvider) ||
    JSON.stringify(cleanModels(models)) !== JSON.stringify(cleanModels(baseModels))

  const onSelectChannel = (kind: 'text' | 'image', next: string) => {
    setProvider(prev => ({
      ...prev,
      [kind]: next,
      apply_to_workbench: next.startsWith('custom:') && !manualApplyTouched ? true : prev.apply_to_workbench,
    }))
  }

  const handleQuickAssign = async (kind: 'text' | 'image', ref: string) => {
    const next: ProviderDraft = {
      ...baseProvider,
      [kind]: ref,
      apply_to_workbench: ref.startsWith('custom:') && !manualApplyTouched ? true : baseProvider.apply_to_workbench,
    }
    try {
      await api('/api/settings', { method: 'PATCH', body: { ai_providers: next } })
      setBaseProvider(next)
      setProvider(prev => ({ ...prev, [kind]: ref, apply_to_workbench: next.apply_to_workbench }))
      toast(`已将「${providerName(ref)}」设为${kind === 'text' ? '文本/看图' : '生图'}通道`, 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  const save = async () => {
    if (busy) return
    setBusy(true)
    try {
      await api('/api/settings', {
        method: 'PATCH',
        body: {
          ai_providers: provider,
          ai_models: models,
        },
      })
      setBaseProvider(provider)
      setBaseModels({ ...models })
      toast('AI 路由与模型设置已保存，新任务将使用新配置', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  const codexDot = codexError ? 'bad' : !codexStatus ? 'warn' : codexStatus.available ? 'ok' : codexStatus.configured ? 'bad' : ''
  const bothManaged = provider.text !== 'api' && provider.image !== 'api'

  return (
    <div className="stack">
      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">当前通道分配</div>
            <div className="panel-sub">分别选择文本/看图和生图使用的接口通道，保存后对新任务生效</div>
          </div>
        </div>
        <div className="panel-pad stack">
          <div className="route-grid">
            <div className="route-card">
              <div className="route-card-head">
                <MessageSquareText size={16} className="t2" />
                <div className="route-card-title">文本 / 看图通道</div>
              </div>
              <select
                className="input"
                value={provider.text}
                onChange={e => onSelectChannel('text', e.target.value)}
              >
                <option value="api">环境变量默认 API</option>
                <option value="codex">本机 Codex</option>
                {enabledEndpoints.map(ep => (
                  <option key={ep.id} value={`custom:${ep.id}`}>
                    {ep.name}（{ep.protocol === 'gemini' ? 'Gemini' : 'OpenAI'}{ep.text_model ? ` · ${ep.text_model}` : ''}）
                  </option>
                ))}
              </select>
              <div className="route-card-sub">用于分拣、文案、对话、标题优化、审核复核等</div>
            </div>

            <div className="route-card">
              <div className="route-card-head">
                <ImageIcon size={16} className="t2" />
                <div className="route-card-title">生图通道</div>
              </div>
              <select
                className="input"
                value={provider.image}
                onChange={e => onSelectChannel('image', e.target.value)}
              >
                <option value="api">环境变量默认 API</option>
                <option value="codex">本机 Codex</option>
                {enabledEndpoints.map(ep => (
                  <option key={ep.id} value={`custom:${ep.id}`}>
                    {ep.name}（{ep.protocol === 'gemini' ? 'Gemini' : 'OpenAI'}{ep.image_model ? ` · ${ep.image_model}` : ''}）
                  </option>
                ))}
              </select>
              <div className="route-card-sub">用于 AI 补图、图片处理、试穿、出图、道具与场景</div>
            </div>
          </div>

          <label className="option">
            <input
              type="checkbox"
              className="check"
              checked={provider.apply_to_workbench}
              onChange={e => {
                setManualApplyTouched(true)
                setProvider(prev => ({ ...prev, apply_to_workbench: e.target.checked }))
              }}
            />
            <div>
              <div className="title">工作台 / 道具 / 场景 / 运营诊断同步使用以上通道</div>
              <div className="desc">关闭时，商品工作台规划与原生出图、道具材质/3D建模、定场图、运营诊断继续优先走本机 Codex</div>
            </div>
          </label>

          <div className="health-strip">
            <div className="health-item">
              <div className="inline" style={{ gap: 8, minWidth: 0 }}>
                <span className={`health-dot ${!envSummary ? 'warn' : envSummary.configured ? 'ok' : ''}`} />
                <div style={{ minWidth: 0 }}>
                  <div className="fs-12 t1" style={{ fontWeight: 500 }}>环境变量默认 API</div>
                  <div className="fs-12 t3 mono ellipsis">
                    {!envSummary
                      ? '正在查询…'
                      : envSummary.configured
                        ? `${envSummary.base_url}（${envSummary.text_model || '-'} / ${envSummary.image_model || '-'}）`
                        : '未配置 AI_API_KEY'}
                  </div>
                </div>
              </div>
            </div>
            <div className="health-item">
              <div className="inline" style={{ gap: 8, minWidth: 0 }}>
                <span className={`health-dot ${codexDot}`} />
                <div style={{ minWidth: 0 }}>
                  <div className="fs-12 t1" style={{ fontWeight: 500 }}>本机 Codex</div>
                  <div className="fs-12 t3 ellipsis">
                    {codexError
                      ? `查询失败：${codexError}`
                      : !codexStatus
                        ? '正在查询…'
                        : codexStatus.message || (codexStatus.available ? '可用' : codexStatus.configured ? '不可用' : '未配置')}
                  </div>
                </div>
              </div>
              <button type="button" className="btn btn-ghost btn-sm" onClick={loadCodexStatus}>
                <RefreshCw />刷新
              </button>
            </div>
          </div>
        </div>
      </section>

      <AIEndpointsPanel
        endpoints={endpoints}
        activeTextProvider={baseProvider.text}
        activeImageProvider={baseProvider.image}
        onChanged={loadEndpoints}
        onQuickAssign={handleQuickAssign}
      />

      <details className="panel settings-collapse">
        <summary>
          <ChevronRight className="collapse-chevron" />
          <div className="collapse-titles">
            <div className="panel-title">高级：按功能单独指定模型</div>
            <div className="panel-sub">仅在使用「环境变量默认 API」通道时生效；留空则使用服务器默认模型</div>
          </div>
          {bothManaged && <Pill kind="pill-neutral" dot={false}>当前由渠道接管</Pill>}
          <Pill kind={customizedCount > 0 ? 'pill-info' : 'pill-neutral'} dot={false}>
            已自定义 {customizedCount} 项
          </Pill>
        </summary>
        <div className="settings-collapse-body">
          {(provider.text !== 'api' || provider.image !== 'api') && (
            <div className="settings-note">
              <span>
                {provider.text !== 'api' && `文本/看图当前为「${providerName(provider.text)}」`}
                {provider.text !== 'api' && provider.image !== 'api' && '，'}
                {provider.image !== 'api' && `生图当前为「${providerName(provider.image)}」`}
                ；对应分组将使用该渠道的模型配置，以下输入框已停用。
              </span>
            </div>
          )}

          <div>
            <div className="eyebrow" style={{ marginBottom: 8 }}>文本与看图（{TEXT_FEATURES.length} 项）</div>
            <div className="model-override-grid">
              {TEXT_FEATURES.map(([k, label]) => (
                <div key={k} className="model-override-row">
                  <label htmlFor={`ai-model-${k}`}>{label}</label>
                  <input
                    id={`ai-model-${k}`}
                    className="input mono"
                    disabled={provider.text !== 'api'}
                    placeholder="默认"
                    value={models[k] || ''}
                    onChange={e => setModels(prev => ({ ...prev, [k]: e.target.value }))}
                  />
                </div>
              ))}
            </div>
          </div>

          <div className="settings-divider" />

          <div>
            <div className="eyebrow" style={{ marginBottom: 8 }}>生图（{IMAGE_FEATURES.length} 项）</div>
            <div className="model-override-grid">
              {IMAGE_FEATURES.map(([k, label]) => (
                <div key={k} className="model-override-row">
                  <label htmlFor={`ai-model-${k}`}>{label}</label>
                  <input
                    id={`ai-model-${k}`}
                    className="input mono"
                    disabled={provider.image !== 'api'}
                    placeholder={FEATURE_HINT[k] || '默认'}
                    value={models[k] || ''}
                    onChange={e => setModels(prev => ({ ...prev, [k]: e.target.value }))}
                  />
                </div>
              ))}
            </div>
          </div>
        </div>
      </details>

      <DirtyBar
        dirty={dirty}
        saving={busy}
        onSave={save}
        onReset={() => { setProvider(baseProvider); setModels({ ...baseModels }) }}
      />
    </div>
  )
}
