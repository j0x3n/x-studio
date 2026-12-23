import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { ExternalLink, RefreshCw, Send, Trash2 } from 'lucide-react'
import { useAuth } from '../../lib/auth'
import { useToast, errText } from '../../lib/toast'
import {
  CHANNEL_LABEL,
  CHANNEL_PILL,
  FEED_STATUSES,
  FEED_STATUS_MAP,
  deleteFeed,
  extractUrlsFromText,
  fmtDateTime,
  listFeed,
  submitFeed,
  type FeedLink,
  type FeedStatus,
  type FeedSubmitResp,
} from '../../lib/sourcing'
import { Empty, Field, Loading, Pill, Tabs, Topbar } from '../../components/ui'

export function SourcingFeed() {
  const { can } = useAuth()
  const toast = useToast()
  const canEdit = can('sourcing.edit')

  const [statusFilter, setStatusFilter] = useState<FeedStatus | 'all'>('all')
  const [items, setItems] = useState<FeedLink[]>([])
  const [counts, setCounts] = useState<Record<FeedStatus, number>>({
    pending: 0,
    fetched: 0,
    failed: 0,
    ignored: 0,
  })
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const [rawText, setRawText] = useState('')
  const [note, setNote] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [lastResult, setLastResult] = useState<FeedSubmitResp | null>(null)

  const extracted = useMemo(() => extractUrlsFromText(rawText), [rawText])

  const load = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const resp = await listFeed(statusFilter)
      setItems(resp.items || [])
      if (resp.counts) setCounts(resp.counts)
    } catch (e) {
      setError(errText(e))
    } finally {
      setLoading(false)
    }
  }, [statusFilter])

  useEffect(() => {
    if (can('sourcing.view')) load()
    else setLoading(false)
  }, [can, load])

  const onSubmit = async () => {
    if (extracted.length === 0) {
      toast('请粘贴至少一条 http:// 或 https:// 链接', 'error')
      return
    }
    setSubmitting(true)
    setLastResult(null)
    try {
      const res = await submitFeed(extracted, note.trim())
      setLastResult(res)
      if (res.created > 0) {
        toast(`已投喂 ${res.created} 条链接${res.duplicates > 0 ? `，跳过重复 ${res.duplicates} 条` : ''}`, 'ok')
        setRawText('')
        setNote('')
      } else if (res.duplicates > 0) {
        toast(`${res.duplicates} 条链接均已存在`, 'ok')
      }
      load()
    } catch (e) {
      toast(errText(e), 'error')
    } finally {
      setSubmitting(false)
    }
  }

  const onDelete = async (fl: FeedLink) => {
    if (!confirm('确认删除这条投喂记录？')) return
    try {
      await deleteFeed(fl.id)
      toast('已删除', 'ok')
      load()
    } catch (e) {
      toast(errText(e), 'error')
    }
  }

  if (!can('sourcing.view')) {
    return (
      <>
        <Topbar crumbs={['选品', '随手投喂']} />
        <div className="scroll">
          <main className="content">
            <Empty title="没有查看选品的权限" desc="请联系管理员在「账号与权限」中为你的角色勾选 sourcing.view。" />
          </main>
        </div>
      </>
    )
  }

  const totalCount = counts.pending + counts.fetched + counts.failed + counts.ignored
  const tabItems = FEED_STATUSES.map(s => ({
    key: s.value,
    label: s.label,
    count: s.value === 'all' ? totalCount : counts[s.value] || 0,
  }))

  return (
    <>
      <Topbar crumbs={['选品', '随手投喂']} sub="粘贴小红书/日韩站/淘宝分享文案或链接，自动提取去重后进入抓取队列。">
        <button type="button" className="btn btn-secondary" onClick={load}>
          <RefreshCw />刷新
        </button>
      </Topbar>

      <div className="scroll">
        <main className="content sourcing-page sc-stack">
          {canEdit && (
            <section className="sc-card">
              <div className="sc-card-head">
                <h2 className="sc-card-title">批量投喂链接</h2>
                <Pill kind={extracted.length > 0 ? 'pill-info' : 'pill-neutral'} dot={false}>
                  已识别 {extracted.length} 条链接
                </Pill>
              </div>
              <textarea
                className="input sc-feed-textarea"
                rows={4}
                placeholder="直接粘贴整段小红书分享文案，或多行 URL（自动去重并过滤 tracking 参数）…"
                value={rawText}
                onChange={e => setRawText(e.target.value)}
              />
              <div className="sc-row" style={{ alignItems: 'flex-end' }}>
                <div style={{ flex: 1, minWidth: 200 }}>
                  <Field label="备注（可选）">
                    <input
                      className="input"
                      placeholder="比如：想找这种无痛耳骨夹 / 优先看淡水珠款"
                      value={note}
                      onChange={e => setNote(e.target.value)}
                    />
                  </Field>
                </div>
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={submitting || extracted.length === 0}
                  onClick={onSubmit}
                >
                  <Send />{submitting ? '提交中…' : `投喂${extracted.length > 0 ? ` (${extracted.length})` : ''}`}
                </button>
              </div>

              {lastResult && (
                <div className="sc-feed-report">
                  <div>
                    <strong>本次结果：</strong>新增 {lastResult.created} 条，重复 {lastResult.duplicates} 条。
                  </div>
                  {lastResult.results.filter(r => r.duplicate || r.error).map((r, i) => (
                    <div key={i} className="sc-sub">
                      {r.duplicate ? `重复（${r.reason || '已存在'}）：` : `失败（${r.error}）：`}
                      <span className="mono">{r.url}</span>
                    </div>
                  ))}
                </div>
              )}
            </section>
          )}

          <section className="sc-card">
            <div className="sc-card-head">
              <Tabs value={statusFilter} items={tabItems} onChange={k => setStatusFilter(k as FeedStatus | 'all')} />
            </div>

            {error && (
              <div className="sc-error">
                <span>加载失败：{error}</span>
                <button type="button" className="btn btn-secondary btn-sm" onClick={load}>重试</button>
              </div>
            )}

            {loading ? (
              <Loading />
            ) : items.length === 0 ? (
              <Empty title="暂无投喂记录" desc="在上方粘贴小红书或日韩设计师站链接即可入队。" />
            ) : (
              <div className="sc-feed-list">
                {items.map(fl => {
                  const st = FEED_STATUS_MAP[fl.status] || FEED_STATUS_MAP.pending
                  return (
                    <div key={fl.id} className="sc-feed-row">
                      <div className="sc-feed-main">
                        <div className="sc-row">
                          <Pill kind={st.kind} dot={false}>{st.label}</Pill>
                          {fl.channel && (
                            <Pill kind={CHANNEL_PILL[fl.channel] || 'pill-neutral'} dot={false}>
                              {CHANNEL_LABEL[fl.channel] || fl.channel}
                            </Pill>
                          )}
                          {fl.author_name && <span className="sc-sub">{fl.author_name}</span>}
                          <span className="sc-sub">{fmtDateTime(fl.created_at)}</span>
                        </div>
                        <a href={fl.url} target="_blank" rel="noreferrer" className="sc-feed-url mono">
                          <ExternalLink />{fl.url}
                        </a>
                        {fl.note && <div className="sc-sub">备注：{fl.note}</div>}
                        {fl.error && <div className="sc-feed-err">错误：{fl.error}</div>}
                      </div>
                      <div className="sc-row" style={{ flexShrink: 0 }}>
                        {fl.candidate_id && (
                          <Link className="btn btn-secondary btn-sm" to="/sourcing/inbox">
                            去待审
                          </Link>
                        )}
                        {canEdit && (
                          <button type="button" className="btn btn-ghost btn-icon btn-sm" aria-label="删除" onClick={() => onDelete(fl)}>
                            <Trash2 />
                          </button>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </section>
        </main>
      </div>
    </>
  )
}
