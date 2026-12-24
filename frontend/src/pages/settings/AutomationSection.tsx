import { useEffect, useState } from 'react'
import { api } from '../../lib/api'
import { useToast, errText } from '../../lib/toast'
import { Field, Loading } from '../../components/ui'
import { TaskRulesTab } from '../TaskRules'
import { DirtyBar } from './DirtyBar'

type ItemCodeRule = { prefix: string; date: 'none' | 'day' | 'month' | 'year'; separator: string; digits: number; start: number }
const DEFAULT_CODE_RULE: ItemCodeRule = { prefix: 'WL', date: 'none', separator: '', digits: 6, start: 1 }

type FormRule = {
  prefix: string
  date: ItemCodeRule['date']
  separator: string
  digits: string
  start: string
}

const toForm = (r: ItemCodeRule): FormRule => ({
  prefix: r.prefix,
  date: r.date,
  separator: r.separator,
  digits: String(r.digits),
  start: String(r.start),
})

export function AutomationSection() {
  return (
    <div className="stack">
      <ItemCodePanel />
      <TaskRulesTab />
    </div>
  )
}

function ItemCodePanel() {
  const toast = useToast()
  const [base, setBase] = useState<FormRule>(() => toForm(DEFAULT_CODE_RULE))
  const [form, setForm] = useState<FormRule>(() => toForm(DEFAULT_CODE_RULE))
  const [loaded, setLoaded] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const load = async () => {
    setError('')
    try {
      const settings = await api<{ item_code_rule?: ItemCodeRule }>('/api/settings')
      const saved = settings.item_code_rule || DEFAULT_CODE_RULE
      const f = toForm(saved)
      setBase(f)
      setForm(f)
      setLoaded(true)
    } catch (e) {
      setError(errText(e))
    }
  }
  useEffect(() => { void load() }, [])

  const valid =
    /^[A-Za-z0-9_-]{0,16}$/.test(form.prefix) &&
    /^\d+$/.test(form.digits) &&
    Number(form.digits) >= 1 &&
    Number(form.digits) <= 12 &&
    /^\d+$/.test(form.start) &&
    Number(form.start) >= 1 &&
    Number(form.start) <= 999999999999

  const today = new Intl.DateTimeFormat('en-CA', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).formatToParts(new Date())
  const date = ['year', 'month', 'day'].map(k => today.find(p => p.type === k)?.value || '').join('')
  const datePart = form.date === 'day' ? date : form.date === 'month' ? date.slice(0, 6) : form.date === 'year' ? date.slice(0, 4) : ''
  const preview = valid
    ? [form.prefix, datePart, String(Number(form.start)).padStart(Number(form.digits), '0')].filter(Boolean).join(form.separator)
    : '请填写有效规则'

  const dirty = JSON.stringify(form) !== JSON.stringify(base)

  const save = async () => {
    if (!valid || !loaded || busy) return
    setBusy(true)
    try {
      await api('/api/settings', {
        method: 'PATCH',
        body: {
          item_code_rule: {
            prefix: form.prefix,
            date: form.date,
            separator: form.separator,
            digits: Number(form.digits),
            start: Number(form.start),
          },
        },
      })
      setBase(form)
      toast('编码规则已保存', 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">物料编码规则</div>
            <div className="panel-sub">成品、原料配件、包装耗材共用；新建时留空自动生成，也可手动填写</div>
          </div>
        </div>
        {error ? (
          <div className="panel-pad stack">
            <span className="danger-text fs-13">{error}</span>
            <div><button type="button" className="btn btn-secondary btn-sm" onClick={() => void load()}>重新加载</button></div>
          </div>
        ) : !loaded ? (
          <Loading />
        ) : (
          <div className="panel-pad stack">
            <div className="form-row">
              <Field label="前缀" hint="最多 16 位，支持英文字母、数字、横线和下划线，可留空">
                <input
                  className="input mono"
                  maxLength={16}
                  placeholder="如 WL、SKU、MAT"
                  value={form.prefix}
                  onChange={e => setForm(prev => ({ ...prev, prefix: e.target.value }))}
                />
              </Field>
              <Field label="日期" hint="按北京时间；选用日期后，每个日期单独计数">
                <select
                  className="input"
                  value={form.date}
                  onChange={e => setForm(prev => ({ ...prev, date: e.target.value as ItemCodeRule['date'] }))}
                >
                  <option value="none">不包含日期</option>
                  <option value="day">年月日（YYYYMMDD）</option>
                  <option value="month">年月（YYYYMM）</option>
                  <option value="year">年份（YYYY）</option>
                </select>
              </Field>
            </div>
            <div className="form-row">
              <Field label="分隔符">
                <select
                  className="input"
                  value={form.separator}
                  onChange={e => setForm(prev => ({ ...prev, separator: e.target.value }))}
                >
                  <option value="">无</option>
                  <option value="-">横线 -</option>
                  <option value="_">下划线 _</option>
                </select>
              </Field>
              <Field label="序号位数" hint="1–12 位，不足补 0；超出位数后正常递增">
                <input
                  className="input mono"
                  type="number"
                  min={1}
                  max={12}
                  step={1}
                  value={form.digits}
                  onChange={e => setForm(prev => ({ ...prev, digits: e.target.value }))}
                />
              </Field>
            </div>
            <div className="form-row">
              <Field label="起始序号" hint="首次使用从此序号起；已使用的规则继续递增，调小不会回退">
                <input
                  className="input mono"
                  type="number"
                  min={1}
                  max={999999999999}
                  step={1}
                  value={form.start}
                  onChange={e => setForm(prev => ({ ...prev, start: e.target.value }))}
                />
              </Field>
              <Field label="样式预览" hint="按起始序号展示，实际编码会继续递增并跳过已占用编码">
                <div className="input mono" style={{ display: 'flex', alignItems: 'center' }}>{preview}</div>
              </Field>
            </div>
            <div className="t3 fs-12">修改规则不改变已有物料编码；切回已用过的前缀和日期时，接着原序号生成。</div>
          </div>
        )}
      </section>

      <DirtyBar
        dirty={dirty}
        saving={busy}
        disabled={!valid || !loaded}
        saveLabel="保存编码规则"
        onSave={save}
        onReset={() => setForm(base)}
      />
    </>
  )
}
