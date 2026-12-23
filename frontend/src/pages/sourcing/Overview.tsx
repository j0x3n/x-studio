import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Copy, ListChecks, RefreshCw, SlidersHorizontal } from 'lucide-react'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import {
  fmtMoney,
  fmtRange,
  getSettings,
  getSummary,
  type BudgetSummary,
  type SourcingSettingsResp,
} from '../../lib/sourcing'
import { Empty, Loading, Pill, Topbar } from '../../components/ui'

export function SourcingOverview() {
  const { can } = useAuth()
  const toast = useToast()
  const [summary, setSummary] = useState<BudgetSummary | null>(null)
  const [settingsResp, setSettingsResp] = useState<SourcingSettingsResp | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const [s, cfg] = await Promise.all([getSummary(), getSettings()])
      setSummary(s)
      setSettingsResp(cfg)
    } catch (e) {
      setError(errText(e))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (can('sourcing.view')) load()
    else setLoading(false)
  }, [can, load])

  if (!can('sourcing.view')) {
    return (
      <>
        <Topbar crumbs={['选品', '总览']} />
        <div className="scroll">
          <main className="content">
            <Empty title="没有查看选品的权限" desc="请联系管理员在「账号与权限」中为你的角色勾选 sourcing.view。" />
          </main>
        </div>
      </>
    )
  }

  const copyQuoteUrl = async () => {
    const url = settingsResp?.quote_url
    if (!url) return
    try {
      await navigator.clipboard.writeText(url)
      toast('已复制商家报价链接', 'ok')
    } catch {
      toast('复制失败，请到选品设置手动复制', 'error')
    }
  }

  const settings = settingsResp?.settings
  const cap = Math.max(summary?.budget_cap || 1, 1)
  const lowPct = summary ? Math.min(100, (summary.grand_total_low / cap) * 100) : 0
  const highPct = summary ? Math.min(100, (summary.grand_total_high / cap) * 100) : 0
  const launchDays = settings?.launch_date
    ? Math.ceil((new Date(settings.launch_date + 'T00:00:00').getTime() - Date.now()) / 86400000)
    : null

  return (
    <>
      <Topbar crumbs={['选品', '总览']} sub="实时汇总拿样区间预算、商家报价进展、六大品类缺口与待审/早鸟计数。">
        {settingsResp?.quote_url && (
          <button type="button" className="btn btn-secondary" onClick={copyQuoteUrl}>
            <Copy />复制报价链接
          </button>
        )}
        <Link className="btn btn-primary" to="/sourcing/items">
          <ListChecks />在选列表
        </Link>
        {can('sourcing.admin') && (
          <Link className="btn btn-secondary" to="/sourcing/settings">
            <SlidersHorizontal />设置
          </Link>
        )}
      </Topbar>

      <div className="scroll">
        <main className="content sourcing-page sc-stack">
          {error && (
            <div className="sc-error">
              <span>加载失败：{error}</span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={load}>
                <RefreshCw />重试
              </button>
            </div>
          )}

          {loading && !summary ? (
            <Loading />
          ) : summary ? (
            <>
              <section className="sc-card">
                <div className="sc-card-head">
                  <div>
                    <h2 className="sc-card-title">{settings?.title || '选品拿样工作台'}</h2>
                    <div className="sc-hero-meta" style={{ marginTop: 4 }}>
                      {settings?.launch_date && (
                        <Pill kind={launchDays !== null && launchDays <= 14 ? 'pill-warning' : 'pill-info'} dot={false}>
                          上新目标 {settings.launch_date}
                          {launchDays !== null && Number.isFinite(launchDays)
                            ? launchDays >= 0 ? ` · 剩 ${launchDays} 天` : ` · 已过 ${-launchDays} 天`
                            : ''}
                        </Pill>
                      )}
                      {settings?.reserve_note && <span className="sc-sub">{settings.reserve_note}</span>}
                    </div>
                  </div>
                  <Pill kind={summary.over_cap_high ? 'pill-danger' : 'pill-success'}>
                    {summary.over_cap_high
                      ? (summary.over_cap_mid ? '中位已超预算上限' : '最高档略超预算上限')
                      : `余量 ¥${fmtMoney(Math.max(0, summary.budget_cap - summary.grand_total_high))}`}
                  </Pill>
                </div>

                <div className="sc-meter-track" aria-label="预算区间进度条">
                  <div className={'sc-meter-low' + (summary.over_cap_mid ? ' over' : '')} style={{ width: `${lowPct}%` }} />
                  <div
                    className={'sc-meter-range' + (summary.over_cap_high ? ' over' : '')}
                    style={{ left: `${lowPct}%`, width: `${Math.max(0, highPct - lowPct)}%` }}
                  />
                </div>
                <div className="sc-meter-legend">
                  <span>
                    有效总计（含运费 ¥{fmtMoney(summary.freight_total)} + 包材 ¥{fmtMoney(summary.pkg_budget)}）：
                    <strong className="mono">{fmtRange(summary.grand_total_low, summary.grand_total_high)}</strong>
                  </span>
                  <span className="mono">预算上限 ¥{fmtMoney(summary.budget_cap)}</span>
                </div>

                <div className="sc-kpi-grid">
                  <div className="sc-kpi">
                    <span className="sc-kpi-label">计划拿样区间</span>
                    <span className="sc-kpi-val">{fmtRange(summary.planned_low, summary.planned_high)}</span>
                    <span className="sc-sub">不含包材与运费</span>
                  </div>
                  <div className="sc-kpi">
                    <span className="sc-kpi-label">当前有效区间</span>
                    <span className="sc-kpi-val">{fmtRange(summary.effective_low, summary.effective_high)}</span>
                    <span className="sc-sub">实录优先，其次商家报价</span>
                  </div>
                  <div className="sc-kpi">
                    <span className="sc-kpi-label">运费 + 包材</span>
                    <span className="sc-kpi-val">¥{fmtMoney(summary.freight_total + summary.pkg_budget)}</span>
                    <span className="sc-sub">运费 ¥{fmtMoney(summary.freight_total)} / 包材 ¥{fmtMoney(summary.pkg_budget)}</span>
                  </div>
                  <div className="sc-kpi">
                    <span className="sc-kpi-label">总计 vs 上限</span>
                    <span className={'sc-kpi-val' + (summary.over_cap_high ? ' danger' : ' success')}>
                      {fmtRange(summary.grand_total_low, summary.grand_total_high)}
                    </span>
                    <span className="sc-sub">上限 ¥{fmtMoney(summary.budget_cap)}</span>
                  </div>
                </div>
              </section>

              <section className="sc-card">
                <div className="sc-card-head">
                  <h2 className="sc-card-title">选品池与进度</h2>
                  <span className="sc-sub">点击卡片直达对应筛选</span>
                </div>
                <div className="sc-stat-grid">
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=main">
                    <span className="num">{summary.main_count}</span>
                    <span className="lbl">主推款</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=backup">
                    <span className="num">{summary.backup_count}</span>
                    <span className="lbl">替补款</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=eliminated">
                    <span className="num">{summary.eliminated_count}</span>
                    <span className="lbl">淘汰复盘</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=active&priority=P0">
                    <span className="num">{summary.p0_count}</span>
                    <span className="lbl">P0 必拿</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=active&status=taken">
                    <span className="num">{summary.taken_count}</span>
                    <span className="lbl">已拿样</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=active&status=quoted">
                    <span className="num">{summary.quoted_count}</span>
                    <span className="lbl">已询价</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=active">
                    <span className="num">{summary.supplier_quoted_count}</span>
                    <span className="lbl">商家已报价</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=active&status=skip">
                    <span className="num">{summary.skip_count}</span>
                    <span className="lbl">已放弃</span>
                  </Link>
                  <div className="sc-stat-tile" style={{ cursor: 'default' }}>
                    <span className="num">{summary.inbox_count}</span>
                    <span className="lbl">待审池（P5 开放）</span>
                  </div>
                  <div className="sc-stat-tile" style={{ cursor: 'default' }}>
                    <span className="num">{summary.early_trend_due}</span>
                    <span className="lbl">早鸟到期（P5 开放）</span>
                  </div>
                </div>
              </section>

              <section className="sc-card">
                <div className="sc-card-head">
                  <h2 className="sc-card-title">六大品类缺口</h2>
                  <span className="sc-sub">按当前在选 {summary.active_count} 款与目标占比核算，点击查看品类</span>
                </div>
                <div className="sc-gap-grid">
                  {(summary.gaps || []).map(g => {
                    const need = g.gap > 0
                    return (
                      <Link
                        key={g.category}
                        className={'sc-gap-card' + (need ? ' need' : '')}
                        to={`/sourcing/items?pool=active&category=${encodeURIComponent(g.category)}`}
                      >
                        <div className="sc-gap-top">
                          <span className="sc-gap-cat">{g.category}</span>
                          <Pill kind={need ? 'pill-warning' : 'pill-neutral'} dot={false}>
                            {Math.round(g.target_share * 100)}%
                          </Pill>
                        </div>
                        <div className="sc-gap-cnt">
                          {g.count} <span className="sc-sub">/ 目标 {g.target_count}</span>
                        </div>
                        <div className="sc-gap-meta sc-gap-diff">
                          {need ? `缺口 +${g.gap.toFixed(1)}` : g.gap === 0 ? '已达标' : `超出 ${Math.abs(g.gap).toFixed(1)}`}
                        </div>
                      </Link>
                    )
                  })}
                </div>
              </section>
            </>
          ) : null}
        </main>
      </div>
    </>
  )
}
