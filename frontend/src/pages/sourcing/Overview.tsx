import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { CalendarCheck, Copy, ListChecks, RefreshCw, SlidersHorizontal } from 'lucide-react'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import {
  checkinLaunch,
  fmtDateTime,
  fmtOptRange,
  getSettings,
  getSummary,
  localTodayISO,
  type BudgetSummary,
  type SourcingSettingsResp,
} from '../../lib/sourcing'
import { Empty, Loading, Pill, Topbar } from '../../components/ui'

function formatDaysAgo(days: number | null | undefined): string {
  if (days == null) return '暂无'
  if (days <= 0) return '今天'
  return `${days} 天`
}

function shortDate(iso: string | undefined): string {
  return iso ? iso.slice(0, 10) : ''
}

export function SourcingOverview() {
  const { can } = useAuth()
  const toast = useToast()
  const [summary, setSummary] = useState<BudgetSummary | null>(null)
  const [settingsResp, setSettingsResp] = useState<SourcingSettingsResp | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [checkinOpen, setCheckinOpen] = useState(false)
  const [checkinDate, setCheckinDate] = useState(() => localTodayISO())
  const [checkingIn, setCheckingIn] = useState(false)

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

  const today = localTodayISO()
  const openCheckin = () => {
    setCheckinDate(localTodayISO())
    setCheckinOpen(v => !v)
  }
  const submitCheckin = async () => {
    if (!checkinDate) return
    setCheckingIn(true)
    try {
      const res = await checkinLaunch(checkinDate)
      setSummary(res.summary)
      setSettingsResp(prev => (prev ? { ...prev, settings: res.settings } : prev))
      setCheckinOpen(false)
      toast(`已记录最近上新日期 ${res.last_launch_date}`, 'ok')
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setCheckingIn(false)
    }
  }

  const listingDays = summary?.days_since_listing ?? null
  const listingTone = listingDays == null ? '' : listingDays >= 30 ? 'danger' : listingDays >= 14 ? 'warn' : 'ok'
  const listingBadge = listingDays == null
    ? null
    : listingDays >= 30
      ? { kind: 'pill-danger', label: '久未上新' }
      : listingDays >= 14
        ? { kind: 'pill-warning', label: '该上新了' }
        : { kind: 'pill-success', label: '节奏正常' }

  const sourcingDays = summary?.days_since_sourcing ?? null
  const sourcingTone = sourcingDays == null ? '' : sourcingDays >= 14 ? 'danger' : sourcingDays >= 7 ? 'warn' : ''
  const sourcingBadge = sourcingDays == null
    ? null
    : sourcingDays >= 14
      ? { kind: 'pill-danger', label: '久未选品' }
      : sourcingDays >= 7
        ? { kind: 'pill-warning', label: '待补新款' }
        : { kind: 'pill-success', label: '保持活跃' }

  const recentQuotes = summary?.recent_supplier_quotes || []

  return (
    <>
      <Topbar crumbs={['选品', '总览']} sub="跟踪选品与上新节奏、本周新增、报价拿样漏斗、六大品类缺口与最新商家报价。">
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
                    <h2 className="sc-card-title">{settingsResp?.settings?.title || '选品工作台'}</h2>
                    <span className="sc-sub">
                      本周（{summary.week_start} 起）选品与上新节奏提醒
                    </span>
                  </div>
                  {summary.last_supplier_quote_at && (
                    <Pill kind="pill-teal" dot={false}>
                      最近商家报价 {formatDaysAgo(summary.days_since_supplier_quote)}
                    </Pill>
                  )}
                </div>

                <div className="sc-kpi-grid">
                  <div className={'sc-kpi' + (listingTone ? ` ${listingTone}` : '')}>
                    <div className="sc-kpi-head">
                      <span className="sc-kpi-label">距上次上新</span>
                      {listingBadge && <Pill kind={listingBadge.kind} dot={false}>{listingBadge.label}</Pill>}
                    </div>
                    <Link
                      to="/products"
                      className={'sc-kpi-val sc-kpi-link' + (listingTone === 'danger' ? ' danger' : listingTone === 'warn' ? ' warn' : listingTone === 'ok' ? ' success' : '')}
                    >
                      {formatDaysAgo(listingDays)}
                    </Link>
                    <div className="sc-kpi-foot">
                      <span className="sc-sub">
                        {summary.last_listing_at
                          ? summary.last_listing_source === 'published'
                            ? `上次上架 ${shortDate(summary.last_listing_at)}`
                            : summary.last_listing_source === 'manual'
                              ? `手动记录 ${shortDate(summary.last_listing_at)}`
                              : `最近建款 ${shortDate(summary.last_listing_at)} · 尚无上架`
                          : '暂无上新记录'}
                      </span>
                      {can('sourcing.edit') && (
                        <button type="button" className="btn btn-secondary sc-kpi-btn" onClick={openCheckin}>
                          <CalendarCheck />记一次上新
                        </button>
                      )}
                    </div>
                  </div>

                  <Link to="/sourcing/items?pool=active&sort=updated_desc" className={'sc-kpi' + (sourcingTone ? ` ${sourcingTone}` : '')}>
                    <div className="sc-kpi-head">
                      <span className="sc-kpi-label">距上次选品</span>
                      {sourcingBadge && <Pill kind={sourcingBadge.kind} dot={false}>{sourcingBadge.label}</Pill>}
                    </div>
                    <span className={'sc-kpi-val' + (sourcingTone === 'danger' ? ' danger' : sourcingTone === 'warn' ? ' warn' : '')}>
                      {formatDaysAgo(sourcingDays)}
                    </span>
                    <span className="sc-sub">
                      {summary.last_sourcing_at ? `最近 ${shortDate(summary.last_sourcing_at)} · ` : ''}近 30 天新增 {summary.month_items_added} 款
                    </span>
                  </Link>

                  <div className="sc-kpi">
                    <div className="sc-kpi-head">
                      <span className="sc-kpi-label">本周选品</span>
                      {summary.week_products_created > 0 && (
                        <Pill kind="pill-info" dot={false}>建款 +{summary.week_products_created}</Pill>
                      )}
                    </div>
                    <span className="sc-kpi-val">+{summary.week_items_added} 款</span>
                    <span className="sc-sub">
                      商家新报 +{summary.week_supplier_quoted} · 拿样 +{summary.week_taken} · 待审 +{summary.week_candidates_added}
                    </span>
                  </div>

                  <Link to="/sourcing/items?pool=active&status=quoted" className="sc-kpi">
                    <div className="sc-kpi-head">
                      <span className="sc-kpi-label">已报价待拿样</span>
                      {summary.p0_pending_count > 0 && (
                        <Pill kind="pill-warning" dot={false}>P0 未拿 {summary.p0_pending_count}</Pill>
                      )}
                    </div>
                    <span className="sc-kpi-val">{summary.quoted_not_taken_count} 款</span>
                    <span className="sc-sub">
                      待报价 {summary.pending_quote_count} 款 · 已拿样 {summary.taken_count} 款
                    </span>
                  </Link>
                </div>

                {checkinOpen && (
                  <div className="sc-checkin-bar">
                    <span className="sc-sub" style={{ color: 'var(--text-2)', fontWeight: 500 }}>记录最近一次上新日期</span>
                    <input
                      type="date"
                      className="input"
                      max={today}
                      value={checkinDate}
                      onChange={e => setCheckinDate(e.target.value)}
                      style={{ width: 152, flex: '0 0 auto' }}
                    />
                    <button type="button" className="btn btn-primary btn-sm" disabled={checkingIn || !checkinDate} onClick={submitCheckin}>
                      {checkingIn ? '保存中…' : '确认记录'}
                    </button>
                    <button type="button" className="btn btn-ghost btn-sm" onClick={() => setCheckinOpen(false)}>
                      取消
                    </button>
                  </div>
                )}
              </section>

              <section className="sc-card">
                <div className="sc-card-head">
                  <h2 className="sc-card-title">选品池与推进漏斗</h2>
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
                    <span className="lbl">P0 必拿（未拿 {summary.p0_pending_count}）</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=active&status=pending">
                    <span className="num">{summary.pending_quote_count}</span>
                    <span className="lbl">待报价</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=active&status=quoted">
                    <span className="num">{summary.quoted_count}</span>
                    <span className="lbl">已询价</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=active">
                    <span className="num">{summary.supplier_quoted_count}</span>
                    <span className="lbl">商家已报价</span>
                  </Link>
                  <Link className="sc-stat-tile" to="/sourcing/items?pool=active&status=taken">
                    <span className="num">{summary.taken_count}</span>
                    <span className="lbl">已拿样</span>
                  </Link>
                  <div className="sc-stat-tile" style={{ cursor: 'default' }}>
                    <span className="num">{summary.inbox_count}</span>
                    <span className="lbl">待审池（P5 开放）</span>
                  </div>
                  <div className="sc-stat-tile" style={{ cursor: 'default' }}>
                    <span className="num">{summary.queued_count}</span>
                    <span className="lbl">待拍立淘（P5 开放）</span>
                  </div>
                  <div className="sc-stat-tile" style={{ cursor: 'default' }}>
                    <span className="num">{summary.feed_pending_count}</span>
                    <span className="lbl">待抓投喂（P5 开放）</span>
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

              <section className="sc-card">
                <div className="sc-card-head">
                  <h2 className="sc-card-title">最新商家报价动态</h2>
                  {recentQuotes.length > 0 && (
                    <span className="sc-sub">最近 {recentQuotes.length} 条</span>
                  )}
                </div>
                {recentQuotes.length === 0 ? (
                  <div className="sc-row" style={{ justifyContent: 'space-between' }}>
                    <span className="sc-sub">暂无商家报价，可把报价链接发给档口直接填价。</span>
                    {settingsResp?.quote_url && (
                      <button type="button" className="btn btn-secondary btn-sm" onClick={copyQuoteUrl}>
                        <Copy />复制报价链接
                      </button>
                    )}
                  </div>
                ) : (
                  <div className="sc-quote-feed">
                    {recentQuotes.map(q => (
                      <Link key={q.id} to={`/sourcing/items/${q.id}`} className="sc-quote-row">
                        <span className="sc-slot-chip">{q.slot}</span>
                        <div className="sc-quote-row-main">
                          <div className="sc-quote-row-title">{q.cn_name} <span className="sc-sub">· {q.category}</span></div>
                          {q.note && <div className="sc-quote-row-note">{q.note}</div>}
                        </div>
                        <div className="sc-quote-row-right">
                          <span className="sc-quote-row-price">{fmtOptRange(q.quote_low, q.quote_high) || '仅备注'}</span>
                          <span className="sc-sub">{fmtDateTime(q.updated_at)}</span>
                        </div>
                      </Link>
                    ))}
                  </div>
                )}
              </section>
            </>
          ) : null}
        </main>
      </div>
    </>
  )
}
