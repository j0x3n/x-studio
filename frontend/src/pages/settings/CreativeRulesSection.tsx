import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { ChevronRight, Info } from 'lucide-react'
import { api } from '../../lib/api'
import { useToast, errText } from '../../lib/toast'
import { mockOn, type CreativeSettings as CS } from '../../lib/creative'
import { Field, Loading, Pill } from '../../components/ui'
import { DirtyBar } from './DirtyBar'

const DEFAULTS: CS = {
  final_glance: true,
  max_images_per_listing: 40,
  auto_pass_score: 90,
  manual_score_min: 60,
  max_auto_redraw: 2,
  calibration_count: 20,
  calibration_agreement: 0.95,
  spot_check_rate: 0.1,
  size_tolerance: 0.2,
  size_compare_tolerance: 0.1,
  return_reason_threshold: 2,
}

type Preset = {
  key: 'strict' | 'balanced' | 'fast'
  name: string
  tag?: string
  desc: string
  values: CS
}

const PRESETS: Preset[] = [
  {
    key: 'strict',
    name: '严格人工把关',
    tag: '冷启动推荐',
    desc: '高分数线、更长校准期、20% 随机抽检，最大限度减少误放行风险。',
    values: {
      final_glance: true,
      max_images_per_listing: 40,
      auto_pass_score: 95,
      manual_score_min: 70,
      max_auto_redraw: 1,
      calibration_count: 30,
      calibration_agreement: 0.98,
      spot_check_rate: 0.2,
      size_tolerance: 0.15,
      size_compare_tolerance: 0.08,
      return_reason_threshold: 2,
    },
  },
  {
    key: 'balanced',
    name: '平衡自动分流',
    tag: '默认推荐',
    desc: '导出前仍需整套过目，校准稳定后自动放行高分副图，兼顾效率与安全。',
    values: { ...DEFAULTS },
  },
  {
    key: 'fast',
    name: '高效自动放行',
    desc: '关闭强制整套过目并放宽校准门槛，适合已稳定跑顺的成熟品类。',
    values: {
      final_glance: false,
      max_images_per_listing: 50,
      auto_pass_score: 85,
      manual_score_min: 55,
      max_auto_redraw: 2,
      calibration_count: 10,
      calibration_agreement: 0.9,
      spot_check_rate: 0.05,
      size_tolerance: 0.2,
      size_compare_tolerance: 0.12,
      return_reason_threshold: 3,
    },
  },
]

const CORE_NUM_FIELDS: { k: keyof CS; label: string; hint: string }[] = [
  { k: 'max_images_per_listing', label: '每套生成上限（次）', hint: '含重画、改字；达到后暂停，等待人工确认继续' },
  { k: 'max_auto_redraw', label: '每个位置自动重画次数', hint: '用完仍未达标则转人工审核' },
]

const SCORE_FIELDS: { k: keyof CS; label: string; hint: string; pct?: boolean }[] = [
  { k: 'auto_pass_score', label: '自动通过分数', hint: '两次复核总分均不低于此阈值' },
  { k: 'manual_score_min', label: '自动重画阈值', hint: '两次复核均低于此值且有剩余次数时自动重画' },
  { k: 'calibration_count', label: '校准期样本数', hint: '每类模特图前 N 张强制人工审核' },
  { k: 'calibration_agreement', label: '自动通过一致率阈值（%）', hint: '人工与 AI 判定一致率达到此值后开放自动通过', pct: true },
  { k: 'spot_check_rate', label: '随机抽检比例（%）', hint: '满足自动通过条件的图片按此比例转人工抽检', pct: true },
]

const TOLERANCE_FIELDS: { k: keyof CS; label: string; hint: string; pct?: boolean }[] = [
  { k: 'size_tolerance', label: '尺寸偏差上限（%）', hint: 'AI 估算尺寸与商品资料 mm 值的允许偏差', pct: true },
  { k: 'size_compare_tolerance', label: '多尺寸对比偏差上限（%）', hint: '各图之间视觉比例与实际 mm 比例的允许偏差', pct: true },
  { k: 'return_reason_threshold', label: '售后回流触发次数', hint: '同款同原因退货累计达到此次数时生成改图建议并收紧规则' },
]

const ALL_FIELDS = [...CORE_NUM_FIELDS, ...SCORE_FIELDS, ...TOLERANCE_FIELDS]

function toFormMap(v: CS): Record<string, string> {
  return Object.fromEntries(
    ALL_FIELDS.map(f => {
      const pct = 'pct' in f && f.pct
      const val = v[f.k] as number
      return [f.k, String(pct ? Math.round(val * 1000) / 10 : val)]
    })
  )
}

function matchPreset(glance: boolean, vals: Record<string, string>): Preset['key'] | 'custom' {
  for (const p of PRESETS) {
    if (p.values.final_glance !== glance) continue
    const pMap = toFormMap(p.values)
    if (ALL_FIELDS.every(f => Number(vals[f.k]) === Number(pMap[f.k]))) return p.key
  }
  return 'custom'
}

export function CreativeRulesSection() {
  const toast = useToast()
  const [loaded, setLoaded] = useState(false)
  const [baseGlance, setBaseGlance] = useState(true)
  const [baseVals, setBaseVals] = useState<Record<string, string>>(() => toFormMap(DEFAULTS))
  const [glance, setGlance] = useState(true)
  const [vals, setVals] = useState<Record<string, string>>(() => toFormMap(DEFAULTS))
  const [busy, setBusy] = useState(false)

  const [requireReview, setRequireReview] = useState<boolean | null>(null)
  const [legacyBusy, setLegacyBusy] = useState(false)

  useEffect(() => {
    const done = (c: Partial<CS>) => {
      const merged = { ...DEFAULTS, ...c }
      const map = toFormMap(merged)
      setBaseGlance(merged.final_glance)
      setGlance(merged.final_glance)
      setBaseVals(map)
      setVals(map)
      setLoaded(true)
    }
    if (mockOn()) { done({}); setRequireReview(true); return }
    api<{ creative?: Partial<CS> }>('/api/settings')
      .then(r => done(r.creative || {}))
      .catch(e => { toast(errText(e), 'error'); setLoaded(true) })
    api<{ require_review: boolean }>('/api/studio/settings')
      .then(r => setRequireReview(r.require_review))
      .catch(() => {})
  }, [toast])

  if (!loaded) return <Loading />

  const currentPreset = matchPreset(glance, vals)
  const dirty =
    glance !== baseGlance ||
    ALL_FIELDS.some(f => vals[f.k] !== baseVals[f.k])

  const applyPreset = (p: Preset) => {
    setGlance(p.values.final_glance)
    setVals(toFormMap(p.values))
  }

  const save = async () => {
    const body: Record<string, unknown> = { final_glance: glance }
    for (const f of ALL_FIELDS) {
      const n = Number(vals[f.k])
      if ((vals[f.k] || '').trim() === '' || !Number.isFinite(n) || n < 0) {
        toast(`「${f.label}」须为非负数值`, 'error')
        return
      }
      const pct = 'pct' in f && f.pct
      body[f.k] = pct ? n / 100 : Math.round(n)
    }
    setBusy(true)
    try {
      await api('/api/settings', { method: 'PATCH', body: { creative: body } })
      setBaseGlance(glance)
      setBaseVals({ ...vals })
      toast('出图质检规则已保存', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  const toggleLegacyReview = async (next: boolean) => {
    if (legacyBusy) return
    setLegacyBusy(true)
    try {
      const r = await api<{ require_review: boolean }>('/api/studio/settings', {
        method: 'PATCH',
        body: { require_review: next },
      })
      setRequireReview(r.require_review)
      toast(next ? '已开启：旧版出图后要审核通过才能下载' : '已关闭：旧版出图后可直接下载', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setLegacyBusy(false)
    }
  }

  return (
    <div className="stack">
      <div className="settings-note">
        <Info />
        <span>
          店铺固定模特与默认模板已整合到 <Link className="link" to="/settings/shops">店铺与渠道</Link>；
          校准一致率与售后回流改图建议已移至 <Link className="link" to="/creative/review?view=stats">复核队列</Link>。
        </span>
      </div>

      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">质检分流模式</div>
            <div className="panel-sub">首图、多尺寸对比图永远需要人工审核；预设用于快速设置其余副图的自动放行门槛</div>
          </div>
          {currentPreset === 'custom' && <Pill kind="pill-info" dot={false}>自定义参数</Pill>}
        </div>
        <div className="panel-pad">
          <div className="preset-grid">
            {PRESETS.map(p => (
              <button
                key={p.key}
                type="button"
                className={'preset-card' + (currentPreset === p.key ? ' active' : '')}
                onClick={() => applyPreset(p)}
              >
                <div className="preset-card-head">
                  <span className="preset-card-title">{p.name}</span>
                  {p.tag && <Pill kind={currentPreset === p.key ? 'pill-primary' : 'pill-neutral'} dot={false}>{p.tag}</Pill>}
                </div>
                <span className="preset-card-desc">{p.desc}</span>
                <div className="preset-card-meta">
                  <span>过审 ≥{p.values.auto_pass_score}</span>
                  <span>重画 &lt;{p.values.manual_score_min}</span>
                  <span>抽检 {Math.round(p.values.spot_check_rate * 100)}%</span>
                </div>
              </button>
            ))}
          </div>
        </div>
      </section>

      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">核心安全护栏</div>
            <div className="panel-sub">导出门禁与成本失控保护，建议保持合理上限</div>
          </div>
        </div>
        <div className="panel-pad stack">
          <label className="setting" style={{ cursor: 'pointer' }}>
            <div>
              <div className="cell-title">导出前强制整套终审</div>
              <div className="fs-12 t3">上线初期建议开启，导出前须人工确认整套成品</div>
            </div>
            <input type="checkbox" className="switch" checked={glance} onChange={e => setGlance(e.target.checked)} />
          </label>
          <div className="form-row">
            {CORE_NUM_FIELDS.map(f => (
              <Field key={f.k} label={f.label} hint={f.hint}>
                <input
                  className="input mono"
                  inputMode="numeric"
                  value={vals[f.k] ?? ''}
                  onChange={e => setVals(prev => ({ ...prev, [f.k]: e.target.value }))}
                />
              </Field>
            ))}
          </div>
        </div>
      </section>

      <details className="panel settings-collapse">
        <summary>
          <ChevronRight className="collapse-chevron" />
          <div className="collapse-titles">
            <div className="panel-title">自定义详细阈值（8 项）</div>
            <div className="panel-sub">微调复核分数线、校准期样本量、抽检率、尺寸偏差上限与售后回流触发条件</div>
          </div>
          <Pill kind="pill-neutral" dot={false}>
            {currentPreset === 'custom' ? '已自定义' : PRESETS.find(p => p.key === currentPreset)?.name}
          </Pill>
        </summary>
        <div className="settings-collapse-body">
          <div>
            <div className="eyebrow" style={{ marginBottom: 8 }}>评分与校准</div>
            <div className="form-row">
              {SCORE_FIELDS.map(f => (
                <Field key={f.k} label={f.label} hint={f.hint}>
                  <input
                    className="input mono"
                    inputMode="decimal"
                    value={vals[f.k] ?? ''}
                    onChange={e => setVals(prev => ({ ...prev, [f.k]: e.target.value }))}
                  />
                </Field>
              ))}
            </div>
          </div>
          <div className="settings-divider" />
          <div>
            <div className="eyebrow" style={{ marginBottom: 8 }}>尺寸偏差与售后回流</div>
            <div className="form-row">
              {TOLERANCE_FIELDS.map(f => (
                <Field key={f.k} label={f.label} hint={f.hint}>
                  <input
                    className="input mono"
                    inputMode="decimal"
                    value={vals[f.k] ?? ''}
                    onChange={e => setVals(prev => ({ ...prev, [f.k]: e.target.value }))}
                  />
                </Field>
              ))}
            </div>
          </div>
        </div>
      </details>

      {requireReview !== null && (
        <section className="panel">
          <div className="panel-head">
            <div className="titles">
              <div className="panel-title">旧版出图审核开关（兼容）</div>
              <div className="panel-sub">仅作用于旧版「出图审核（/review）」队列；拨动后立即生效</div>
            </div>
          </div>
          <div className="panel-pad">
            <label className="setting" style={{ cursor: 'pointer' }}>
              <div>
                <div className="cell-title">出图后需审核通过方可下载</div>
                <div className="fs-12 t3">关闭后，旧版出图任务完成后可直接下载成品</div>
              </div>
              <input
                type="checkbox"
                className="switch"
                disabled={legacyBusy}
                checked={requireReview}
                onChange={e => void toggleLegacyReview(e.target.checked)}
              />
            </label>
          </div>
        </section>
      )}

      <DirtyBar
        dirty={dirty}
        saving={busy}
        onSave={save}
        onReset={() => { setGlance(baseGlance); setVals({ ...baseVals }) }}
      />
    </div>
  )
}
