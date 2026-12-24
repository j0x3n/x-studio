import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { ExternalLink } from 'lucide-react'
import { api } from '../../lib/api'
import { useToast, errText } from '../../lib/toast'
import { mockOn } from '../../lib/creative'
import { Field, Loading } from '../../components/ui'
import { DirtyBar } from './DirtyBar'

type MarketCfg = {
  remind_enabled: boolean
  remind_time: string
  title_change_days: number
  min_paid_price: number
  new_listing_days: number
}

const MARKET_DEFAULTS: MarketCfg = {
  remind_enabled: true,
  remind_time: '10:00',
  title_change_days: 7,
  min_paid_price: 99,
  new_listing_days: 14,
}

export function MarketRulesSection() {
  const toast = useToast()
  const [loaded, setLoaded] = useState(false)
  const [base, setBase] = useState<MarketCfg>(MARKET_DEFAULTS)
  const [m, setM] = useState<MarketCfg>(MARKET_DEFAULTS)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (mockOn()) { setLoaded(true); return }
    api<{ market?: Partial<MarketCfg> }>('/api/settings')
      .then(r => {
        const next = { ...MARKET_DEFAULTS, ...(r.market || {}) }
        setBase(next)
        setM(next)
        setLoaded(true)
      })
      .catch(e => { toast(errText(e), 'error'); setLoaded(true) })
  }, [toast])

  if (!loaded) return <Loading />

  const dirty = JSON.stringify(m) !== JSON.stringify(base)
  const num = (k: keyof MarketCfg) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setM(prev => ({ ...prev, [k]: Math.max(0, Math.floor(Number(e.target.value) || 0)) }))

  const save = async () => {
    if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(m.remind_time)) {
      toast('请输入 HH:MM 格式的提醒时间（如 10:00）', 'error')
      return
    }
    setBusy(true)
    try {
      await api('/api/settings', { method: 'PATCH', body: { market: m } })
      setBase(m)
      toast('数据与运营规则已保存', 'ok')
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
            <div className="panel-title">数据提醒与诊断门槛</div>
            <div className="panel-sub">服务端不登录淘宝；按设定时间发送站内提醒，通过浏览器采集助手手动上报数据</div>
          </div>
        </div>
        <div className="panel-pad stack">
          <label className="setting" style={{ cursor: 'pointer' }}>
            <div>
              <div className="cell-title">每日数据导入提醒</div>
              <div className="fs-12 t3">按北京时间定时发送站内提醒</div>
            </div>
            <input
              type="checkbox"
              className="switch"
              checked={m.remind_enabled}
              onChange={e => setM(prev => ({ ...prev, remind_enabled: e.target.checked }))}
            />
          </label>
          <div className="form-row">
            <Field label="提醒时间（北京时间）">
              <input
                className="input mono"
                value={m.remind_time}
                onChange={e => setM(prev => ({ ...prev, remind_time: e.target.value }))}
              />
            </Field>
            <Field label="同款标题修改间隔（天）" hint="控制修改频率，避免影响效果归因">
              <input className="input mono" inputMode="numeric" value={m.title_change_days} onChange={num('title_change_days')} />
            </Field>
            <Field label="付费推广最低售价（元）" hint="低于此价格的商品默认建议自然搜索流量">
              <input className="input mono" inputMode="numeric" value={m.min_paid_price} onChange={num('min_paid_price')} />
            </Field>
            <Field label="新品期（天）" hint="上架后此周期内优先投放中长尾关键词">
              <input className="input mono" inputMode="numeric" value={m.new_listing_days} onChange={num('new_listing_days')} />
            </Field>
          </div>
        </div>
      </section>

      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">相关配置快捷入口</div>
            <div className="panel-sub">单店预算与采集令牌已收口到对应专属页面，避免重复配置</div>
          </div>
        </div>
        <div className="panel-pad stack">
          <div className="settings-shortcut-row">
            <div>
              <div className="cell-title">各店铺推广日预算</div>
              <div className="fs-12 t3">在店铺配置页「文案口吻与推广预算」中按店维护</div>
            </div>
            <Link className="btn btn-secondary btn-sm" to="/settings/shops">前往店铺与渠道<ExternalLink /></Link>
          </div>
          <div className="settings-shortcut-row">
            <div>
              <div className="cell-title">采集助手令牌与接入说明</div>
              <div className="fs-12 t3">统一在「令牌与外部接入」管理 `market.ingest` 令牌</div>
            </div>
            <Link className="btn btn-secondary btn-sm" to="/settings/integrations?scope=market.ingest">管理采集令牌<ExternalLink /></Link>
          </div>
        </div>
      </section>

      <DirtyBar
        dirty={dirty}
        saving={busy}
        onSave={save}
        onReset={() => setM(base)}
      />
    </div>
  )
}
