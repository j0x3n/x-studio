import { useId, useState } from 'react'
import { Plus, Pencil, Trash2, Eye, EyeOff, Sparkles, CheckCircle2, AlertCircle, Image as ImageIcon, Loader2 } from 'lucide-react'
import {
  aiEndpointsApi,
  AI_ENDPOINT_PRESETS,
  GEMINI_IMAGE_MODELS,
  GEMINI_TEXT_MODELS,
  OPENAI_IMAGE_MODELS,
  OPENAI_TEXT_MODELS,
  type AIEndpoint,
  type AIEndpointInput,
  type AIEndpointTestResult,
  type AIProtocol,
} from '../lib/ai'
import { useToast, errText } from '../lib/toast'
import { Drawer, Field, Pill } from './ui'

type Props = {
  endpoints: AIEndpoint[]
  activeTextProvider: string
  activeImageProvider: string
  onChanged: () => Promise<void> | void
  onQuickAssign?: (kind: 'text' | 'image', ref: string) => Promise<void> | void
}

type FormState = {
  name: string
  protocol: AIProtocol
  base_url: string
  api_key: string
  text_model: string
  vision_model: string
  image_model: string
  image_alt_model: string
  image_size: '' | '1K' | '2K' | '4K'
  reasoning_effort: '' | 'none' | 'minimal' | 'low' | 'medium' | 'high'
  enabled: boolean
}

const emptyForm = (): FormState => ({
  name: '',
  protocol: 'gemini',
  base_url: '',
  api_key: '',
  text_model: '',
  vision_model: '',
  image_model: '',
  image_alt_model: '',
  image_size: '2K',
  reasoning_effort: '',
  enabled: true,
})

export function AIEndpointsPanel({ endpoints, activeTextProvider, activeImageProvider, onChanged, onQuickAssign }: Props) {
  const toast = useToast()
  const modelListId = useId()
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [editing, setEditing] = useState<AIEndpoint | null>(null)
  const [form, setForm] = useState<FormState>(emptyForm)
  const [showKey, setShowKey] = useState(false)
  const [busy, setBusy] = useState<'' | 'save' | 'ping' | 'image'>('')
  const [formError, setFormError] = useState('')
  const [testResult, setTestResult] = useState<AIEndpointTestResult | null>(null)
  const [fetchedModels, setFetchedModels] = useState<string[]>([])
  const [rowBusyId, setRowBusyId] = useState<number | null>(null)
  const [rowResults, setRowResults] = useState<Record<number, AIEndpointTestResult>>({})
  const [confirmDeleteId, setConfirmDeleteId] = useState<number | null>(null)

  const openCreate = () => {
    setEditing(null)
    setForm({ ...emptyForm(), ...AI_ENDPOINT_PRESETS[0].values, api_key: '', enabled: true })
    setShowKey(false)
    setFormError('')
    setTestResult(null)
    setFetchedModels([])
    setDrawerOpen(true)
  }

  const openEdit = (ep: AIEndpoint) => {
    setEditing(ep)
    setForm({
      name: ep.name,
      protocol: ep.protocol,
      base_url: ep.base_url,
      api_key: '',
      text_model: ep.text_model,
      vision_model: ep.vision_model,
      image_model: ep.image_model,
      image_alt_model: ep.image_alt_model,
      image_size: ep.image_size || '',
      reasoning_effort: ep.reasoning_effort || '',
      enabled: ep.enabled,
    })
    setShowKey(false)
    setFormError('')
    setTestResult(null)
    setFetchedModels([])
    setDrawerOpen(true)
  }

  const applyPreset = (presetKey: string) => {
    const preset = AI_ENDPOINT_PRESETS.find(p => p.key === presetKey)
    if (!preset) return
    setForm(prev => ({
      ...prev,
      ...preset.values,
      image_size: preset.values.image_size || '',
      reasoning_effort: preset.values.reasoning_effort || '',
    }))
    setTestResult(null)
    setFormError('')
  }

  const buildPayload = (): AIEndpointInput => ({
    name: form.name.trim(),
    protocol: form.protocol,
    base_url: form.base_url.trim(),
    api_key: form.api_key.trim(),
    text_model: form.text_model.trim(),
    vision_model: form.vision_model.trim(),
    image_model: form.image_model.trim(),
    image_alt_model: form.image_alt_model.trim(),
    image_size: form.protocol === 'gemini' ? form.image_size : '',
    reasoning_effort: form.protocol === 'openai' ? form.reasoning_effort : '',
    enabled: form.enabled,
  })

  const runDrawerTest = async (mode: 'ping' | 'image') => {
    if (busy) return
    setFormError('')
    setTestResult(null)
    setBusy(mode)
    try {
      const payload = buildPayload()
      const res = await aiEndpointsApi.test({
        ...payload,
        id: editing?.id,
        mode,
      })
      setTestResult(res)
      if (res.models && res.models.length > 0) {
        setFetchedModels(res.models)
      }
    } catch (e) {
      setFormError(errText(e))
    } finally {
      setBusy('')
    }
  }

  const saveDrawer = async () => {
    if (busy) return
    setFormError('')
    const payload = buildPayload()
    if (!payload.name) {
      setFormError('请填写渠道名称')
      return
    }
    if (!payload.base_url) {
      setFormError('请填写接口地址（Base URL）')
      return
    }
    if (!editing && !payload.api_key) {
      setFormError('请填写 API Key')
      return
    }
    setBusy('save')
    try {
      if (editing) {
        await aiEndpointsApi.patch(editing.id, payload)
        toast('AI 渠道已更新', 'ok')
      } else {
        await aiEndpointsApi.create(payload)
        toast('AI 渠道已添加', 'ok')
      }
      setDrawerOpen(false)
      await onChanged()
    } catch (e) {
      setFormError(errText(e))
    } finally {
      setBusy('')
    }
  }

  const testRow = async (ep: AIEndpoint) => {
    if (rowBusyId !== null) return
    setRowBusyId(ep.id)
    try {
      const res = await aiEndpointsApi.test({ id: ep.id, mode: 'ping' })
      setRowResults(prev => ({ ...prev, [ep.id]: res }))
      toast(res.ok ? `${ep.name}：${res.message}` : `${ep.name}：${res.message}`, res.ok ? 'ok' : 'error')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setRowBusyId(null)
    }
  }

  const removeRow = async (ep: AIEndpoint) => {
    if (rowBusyId !== null) return
    setRowBusyId(ep.id)
    try {
      await aiEndpointsApi.remove(ep.id)
      setConfirmDeleteId(null)
      toast('AI 渠道已删除', 'ok')
      await onChanged()
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setRowBusyId(null)
    }
  }

  const imageSuggestions = form.protocol === 'gemini' ? GEMINI_IMAGE_MODELS : OPENAI_IMAGE_MODELS
  const textSuggestions = form.protocol === 'gemini' ? GEMINI_TEXT_MODELS : OPENAI_TEXT_MODELS
  const datalistModels = [...new Set([...fetchedModels, ...textSuggestions, ...imageSuggestions.map(m => m.id)])]

  return (
    <>
      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">第三方 AI 渠道（中转站 / 官方接口）</div>
            <div className="panel-sub">接入 Google Gemini（支持 Nano Banana 3）、OpenAI 官方或兼容中转站，下方「当前通道分配」切换后立即生效</div>
          </div>
          <button type="button" className="btn btn-primary btn-sm" onClick={openCreate}>
            <Plus />添加渠道
          </button>
        </div>
        <div className="panel-pad stack" style={{ gap: 10 }}>
          {endpoints.length === 0 ? (
            <div className="t3">暂无第三方 AI 渠道，点击右上角「添加渠道」配置中转站或 Gemini 官方接口（如 Nano Banana 3）。</div>
          ) : (
            <div className="ai-ep-list">
              {endpoints.map(ep => {
                const ref = `custom:${ep.id}`
                const isText = activeTextProvider === ref
                const isImage = activeImageProvider === ref
                const rowTest = rowResults[ep.id]
                const rowBusy = rowBusyId === ep.id
                return (
                  <div key={ep.id} className="ai-ep-card">
                    <div className="ai-ep-head">
                      <div className="inline" style={{ gap: 6, minWidth: 0, flex: 1 }}>
                        <strong className="t1">{ep.name}</strong>
                        <Pill kind={ep.protocol === 'gemini' ? 'pill-purple' : 'pill-info'} dot={false}>
                          {ep.protocol === 'gemini' ? 'Gemini 原生' : 'OpenAI 兼容'}
                        </Pill>
                        <Pill kind={ep.enabled ? 'pill-success' : 'pill-neutral'}>
                          {ep.enabled ? '已启用' : '已停用'}
                        </Pill>
                        {isText && <Pill kind="pill-primary" dot={false}>当前文本</Pill>}
                        {isImage && <Pill kind="pill-primary" dot={false}>当前生图</Pill>}
                      </div>
                      <div className="inline" style={{ gap: 6, flexShrink: 0 }}>
                        {onQuickAssign && ep.enabled && !isText && (
                          <button type="button" className="btn btn-soft btn-sm" disabled={rowBusy} onClick={() => void onQuickAssign('text', ref)}>
                            设为文本
                          </button>
                        )}
                        {onQuickAssign && ep.enabled && !isImage && (
                          <button type="button" className="btn btn-soft btn-sm" disabled={rowBusy} onClick={() => void onQuickAssign('image', ref)}>
                            设为生图
                          </button>
                        )}
                        <button type="button" className="btn btn-secondary btn-sm" disabled={rowBusy} onClick={() => testRow(ep)}>
                          {rowBusy ? <Loader2 className="spin" /> : null}测试连接
                        </button>
                        <button type="button" className="btn btn-secondary btn-sm" disabled={rowBusy} onClick={() => openEdit(ep)}>
                          <Pencil />编辑
                        </button>
                        {confirmDeleteId === ep.id ? (
                          <>
                            <button type="button" className="btn btn-danger btn-sm" disabled={rowBusy} onClick={() => removeRow(ep)}>
                              确认删除
                            </button>
                            <button type="button" className="btn btn-ghost btn-sm" disabled={rowBusy} onClick={() => setConfirmDeleteId(null)}>
                              取消
                            </button>
                          </>
                        ) : (
                          <button type="button" className="btn btn-ghost btn-sm" disabled={rowBusy} onClick={() => setConfirmDeleteId(ep.id)}>
                            <Trash2 />删除
                          </button>
                        )}
                      </div>
                    </div>
                    <div className="ai-ep-meta">
                      <span className="mono">{ep.base_url}</span>
                      {ep.api_key_preview && <span className="mono t3">Key: {ep.api_key_preview}</span>}
                      {ep.text_model && <span>文本: <code className="mono">{ep.text_model}</code></span>}
                      {ep.vision_model && ep.vision_model !== ep.text_model && <span>看图: <code className="mono">{ep.vision_model}</code></span>}
                      {ep.image_model && <span>生图: <code className="mono">{ep.image_model}</code></span>}
                      {ep.protocol === 'gemini' && ep.image_size && <span>分辨率: <code className="mono">{ep.image_size}</code></span>}
                    </div>
                    {rowTest && (
                      <div className={`ai-test-box ${rowTest.ok ? 'ok' : 'bad'}`}>
                        {rowTest.ok ? <CheckCircle2 /> : <AlertCircle />}
                        <span>{rowTest.message}</span>
                        <span className="mono t3">{rowTest.latency_ms}ms</span>
                      </div>
                    )}
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </section>

      {drawerOpen && (
        <Drawer
          title={editing ? `编辑渠道：${editing.name}` : '添加第三方 AI 渠道'}
          width={520}
          onClose={() => { if (!busy) setDrawerOpen(false) }}
          foot={
            <>
              <button type="button" className="btn btn-secondary" disabled={!!busy} onClick={() => runDrawerTest('ping')}>
                {busy === 'ping' ? <Loader2 className="spin" /> : <Sparkles />}测试连接
              </button>
              <button type="button" className="btn btn-secondary" disabled={!!busy || !form.image_model.trim()} onClick={() => runDrawerTest('image')}>
                {busy === 'image' ? <Loader2 className="spin" /> : <ImageIcon />}测试生图
              </button>
              <span className="grow" />
              <button type="button" className="btn btn-ghost" disabled={!!busy} onClick={() => setDrawerOpen(false)}>取消</button>
              <button type="button" className="btn btn-primary" disabled={!!busy} onClick={saveDrawer}>
                {busy === 'save' ? '保存中…' : '保存渠道'}
              </button>
            </>
          }
        >
          <datalist id={modelListId}>
            {datalistModels.map(m => <option key={m} value={m} />)}
          </datalist>

          {!editing && (
            <div className="form-field">
              <span className="label">快速预设</span>
              <div className="ai-preset-row">
                {AI_ENDPOINT_PRESETS.map(p => (
                  <button
                    key={p.key}
                    type="button"
                    className="chip outline"
                    title={p.desc}
                    onClick={() => applyPreset(p.key)}
                  >
                    {p.label}
                  </button>
                ))}
              </div>
            </div>
          )}

          <div className="form-row">
            <Field label="渠道名称" req>
              <input
                className="input"
                maxLength={60}
                placeholder="如：Gemini 官方 / XX中转站"
                value={form.name}
                onChange={e => setForm({ ...form, name: e.target.value })}
              />
            </Field>
            <Field label="接口协议" req hint={form.protocol === 'gemini' ? '原生 /v1beta/models/...:generateContent' : '兼容 /v1/chat/completions 与 /v1/images/*'}>
              <select
                className="input"
                value={form.protocol}
                onChange={e => {
                  const next = e.target.value as AIProtocol
                  setForm(prev => ({
                    ...prev,
                    protocol: next,
                    image_size: next === 'gemini' ? (prev.image_size || '2K') : '',
                    reasoning_effort: next === 'openai' ? prev.reasoning_effort : '',
                  }))
                }}
              >
                <option value="gemini">Gemini 原生（官方 / 中转）</option>
                <option value="openai">OpenAI 兼容（官方 / 中转）</option>
              </select>
            </Field>
          </div>

          <Field
            label="接口地址（Base URL）"
            req
            hint={form.protocol === 'gemini'
              ? '官方填 https://generativelanguage.googleapis.com ；中转站填根地址或带 /v1beta'
              : '填到 /v1 为止，如 https://api.openai.com/v1 或 https://relay.example.com/v1'}
          >
            <input
              className="input mono"
              placeholder={form.protocol === 'gemini' ? 'https://generativelanguage.googleapis.com' : 'https://api.openai.com/v1'}
              value={form.base_url}
              onChange={e => setForm({ ...form, base_url: e.target.value })}
            />
          </Field>

          <Field
            label="API Key"
            req={!editing}
            hint={editing ? `留空则保留已保存的密钥（当前：${editing.api_key_preview || '已设置'}）` : '密钥仅保存在服务器数据库，不会在页面明文返回'}
          >
            <div className="ai-key-wrap">
              <input
                className="input mono"
                type={showKey ? 'text' : 'password'}
                autoComplete="new-password"
                placeholder={editing ? '留空保留原密钥' : '填写 API Key'}
                value={form.api_key}
                onChange={e => setForm({ ...form, api_key: e.target.value })}
              />
              <button
                type="button"
                className="btn btn-secondary btn-icon"
                aria-label={showKey ? '隐藏密钥' : '显示密钥'}
                onClick={() => setShowKey(v => !v)}
              >
                {showKey ? <EyeOff /> : <Eye />}
              </button>
            </div>
          </Field>

          <div className="form-row">
            <Field label="文本模型" hint="用于文案、推荐、对话、诊断等">
              <input
                className="input mono"
                list={modelListId}
                placeholder={form.protocol === 'gemini' ? 'gemini-2.5-pro' : 'gpt-5.4'}
                value={form.text_model}
                onChange={e => setForm({ ...form, text_model: e.target.value })}
              />
            </Field>
            <Field label="看图模型（可选）" hint="留空则自动复用文本模型">
              <input
                className="input mono"
                list={modelListId}
                placeholder="留空复用文本模型"
                value={form.vision_model}
                onChange={e => setForm({ ...form, vision_model: e.target.value })}
              />
            </Field>
          </div>
          <div className="ai-chip-row">
            <span className="t3 fs-12">常用文本：</span>
            {textSuggestions.map(m => (
              <button key={m} type="button" className="chip outline mono" onClick={() => setForm({ ...form, text_model: m })}>
                {m}
              </button>
            ))}
          </div>

          <div className="form-row">
            <Field label="生图模型" hint={form.protocol === 'gemini' ? '支持 Nano Banana 3（gemini-nano-banana-3）' : '填中转站或官方生图模型 ID'}>
              <input
                className="input mono"
                list={modelListId}
                placeholder={form.protocol === 'gemini' ? 'gemini-nano-banana-3' : 'gpt-image-1'}
                value={form.image_model}
                onChange={e => setForm({ ...form, image_model: e.target.value })}
              />
            </Field>
            <Field label="生图备用模型（可选）" hint="主模型失败或自动重画时切换">
              <input
                className="input mono"
                list={modelListId}
                placeholder={form.protocol === 'gemini' ? 'gemini-3-pro-image' : ''}
                value={form.image_alt_model}
                onChange={e => setForm({ ...form, image_alt_model: e.target.value })}
              />
            </Field>
          </div>
          <div className="ai-chip-row">
            <span className="t3 fs-12">常用生图：</span>
            {imageSuggestions.map(m => (
              <button key={m.id} type="button" className="chip outline" onClick={() => setForm({ ...form, image_model: m.id })}>
                <span className="mono">{m.id}</span>
                {m.label !== m.id && <span className="t3">({m.label})</span>}
              </button>
            ))}
          </div>

          {form.protocol === 'gemini' ? (
            <Field label="Gemini 输出分辨率" hint="Nano Banana 3 推荐 2K（可保证竖版 2:3 与方图清晰度）">
              <select
                className="input"
                value={form.image_size}
                onChange={e => setForm({ ...form, image_size: e.target.value as FormState['image_size'] })}
              >
                <option value="">自动（Banana 3 默认 2K）</option>
                <option value="1K">1K</option>
                <option value="2K">2K（推荐）</option>
                <option value="4K">4K</option>
              </select>
            </Field>
          ) : (
            <Field label="推理强度（可选）" hint="非 OpenAI 推理模型或部分中转站建议留空「不传」">
              <select
                className="input"
                value={form.reasoning_effort}
                onChange={e => setForm({ ...form, reasoning_effort: e.target.value as FormState['reasoning_effort'] })}
              >
                <option value="">不传（推荐，兼容性最好）</option>
                <option value="none">none</option>
                <option value="minimal">minimal</option>
                <option value="low">low</option>
                <option value="medium">medium</option>
                <option value="high">high</option>
              </select>
            </Field>
          )}

          <label className="option">
            <input
              type="checkbox"
              className="check"
              checked={form.enabled}
              onChange={e => setForm({ ...form, enabled: e.target.checked })}
            />
            <div>
              <div className="title">启用此渠道</div>
              <div className="desc">停用后无法被新任务选择（正在使用中的渠道需先切换再停用）</div>
            </div>
          </label>

          {testResult && (
            <div className={`ai-test-box ${testResult.ok ? 'ok' : 'bad'}`}>
              {testResult.ok ? <CheckCircle2 /> : <AlertCircle />}
              <div className="grow">
                <div>{testResult.message} <span className="mono t3">({testResult.latency_ms}ms)</span></div>
                {testResult.models && testResult.models.length > 0 && (
                  <div className="t3 fs-12" style={{ marginTop: 4 }}>
                    已加入输入框候选项：{testResult.models.slice(0, 6).join('、')}{testResult.models.length > 6 ? ` 等 ${testResult.models.length} 个` : ''}
                  </div>
                )}
              </div>
            </div>
          )}

          {formError && <div className="form-err">{formError}</div>}
        </Drawer>
      )}
    </>
  )
}
