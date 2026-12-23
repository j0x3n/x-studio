import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { RefreshCw, MessageSquareText, ListPlus, Check, X, ExternalLink } from 'lucide-react'
import { useAuth } from '../lib/auth'
import { useToast, errText } from '../lib/toast'
import { fmtAgo } from '../lib/format'
import { Topbar, Pill, Loading, Empty, Tabs } from '../components/ui'
import { NewTaskDrawer } from '../components/TaskViews'
import { LEVEL, RULE, marketApi, type Advice as Row } from '../lib/market'
import type { Job } from '../lib/types'
import '../styles/market.css'

type Status = 'open' | 'done' | 'ignored' | 'expired'
const PAGE_SIZE = 50

export function Advice() {
  const { me, can } = useAuth()
  const toast = useToast()
  const shops = me?.shops || []
  const [shopId, setShopId] = useState(shops[0]?.id || 0)
  const [status, setStatus] = useState<Status>('open')
  const [page, setPage] = useState(1)
  const [rows, setRows] = useState<Row[] | null>(null)
  const [total, setTotal] = useState(0)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [task, setTask] = useState<Row | null>(null)
  const [job, setJob] = useState<Job | null>(null)
  const [jobError, setJobError] = useState('')
  const [jobRetry, setJobRetry] = useState(0)
  const request = useRef(0)
  const currentShop = useRef(shopId)
  currentShop.current = shopId
  const load = useCallback(async () => {
    const seq = ++request.current
    setRows(null); setError('')
    if (!shopId) { setRows([]); setTotal(0); return }
    try {
      const result = await marketApi.advice({ shop_id: shopId || undefined, status, page })
      if (seq === request.current) { setRows(result.items || []); setTotal(result.total) }
    } catch (e) { if (seq === request.current) setError(errText(e)) }
  }, [shopId, status, page])
  useEffect(() => { void load(); return () => { request.current++ } }, [load])
  useEffect(() => {
    let stop = false
    setJob(null); setJobError('')
    if (shopId) marketApi.latestAdviceJob(shopId).then(r => { if (!stop) setJob(r.job) }).catch(e => { if (!stop) setJobError(errText(e)) })
    return () => { stop = true }
  }, [shopId, jobRetry])
  useEffect(() => {
    if (!job || (job.status !== 'queued' && job.status !== 'running')) return
    let stop = false
    const timer = window.setTimeout(async () => {
      try {
        const result = await marketApi.adviceJob(job.id)
        if (stop) return
        setJob(result.job); setJobError('')
        if (result.job.status === 'done') void load()
      } catch (e) { if (!stop) setJobError(errText(e)) }
    }, 1500)
    return () => { stop = true; clearTimeout(timer) }
  }, [job, load, jobRetry])
  const recompute = async () => {
    const selected = shopId
    setBusy(true); setJobError('')
    try {
      const result = await marketApi.recompute(selected)
      if (selected !== currentShop.current) return
      if (result.job_id) setJob({ id: result.job_id, kind: 'market.diagnose', status: result.status, progress: 0, message: '', created_at: '', finished_at: '' })
      else if (result.mock) { toast('诊断已完成', 'ok'); void load() }
      else throw new Error('诊断提交未返回任务编号，请重试')
    } catch (e) { if (selected === currentShop.current) setJobError(errText(e)) } finally { setBusy(false) }
  }
  const patch = async (r: Row, body: { status?: 'done' | 'ignored'; task_id?: number }) => {
    try { await marketApi.patchAdvice(r.id, body); if (r.shop_id === currentShop.current) void load() } catch (e) { toast(errText(e), 'error') }
  }
  const groups = new Map<string, Row[]>()
  for (const r of rows || []) {
    const k = r.listing_id ? `${r.listing_id}` : 'shop'
    groups.set(k, [...(groups.get(k) || []), r])
  }
  return <>
    <Topbar title="运营建议">
      {shops.length > 1 && <select className="input" style={{ width: 160 }} value={shopId} onChange={e => { setShopId(Number(e.target.value)); setPage(1); setTask(null) }}>{shops.map(s => <option key={s.id} value={s.id}>{s.name}</option>)}</select>}
      <button className="btn btn-secondary" disabled={busy || !shopId || job?.status === 'queued' || job?.status === 'running'} onClick={recompute}><RefreshCw />重算</button>
    </Topbar>
    <div className="scroll"><main className="content" style={{ maxWidth: 1080 }}>
      {(job || jobError) && <div className="panel panel-pad row" role="status" style={{ gap: 8 }}>
        <span>{jobError ? `诊断任务：${jobError}` : job?.status === 'failed' ? `诊断失败：${job.message || '请重试'}` : job?.status === 'done' ? job.message || '诊断已完成' : job?.status === 'queued' ? '诊断排队中' : `诊断进行中${job?.message ? `：${job.message}` : '…'}`}</span>
        {jobError && <button className="btn btn-secondary btn-sm" onClick={() => setJobRetry(n => n + 1)}>重试</button>}
      </div>}
      <Tabs value={status} onChange={v => { setStatus(v); setPage(1) }} items={[{ key: 'open', label: '待处理' }, { key: 'done', label: '已处理' }, { key: 'ignored', label: '已忽略' }, { key: 'expired', label: '已失效' }]} />
      {error ? <section className="panel panel-pad stack"><span>{error}</span><div><button className="btn btn-secondary" onClick={load}>重新加载</button></div></section> : !rows ? <Loading /> : !rows.length ? <section className="panel"><Empty title={status === 'open' ? '没有待处理的建议' : '这里是空的'} /></section> : [...groups.entries()].map(([k, list]) => <section key={k} className="panel">
        <div className="panel-head"><div className="titles"><div className="panel-title">{list[0].product_name || (k === 'shop' ? '全店' : `上架版本 #${k}`)}</div><div className="panel-sub">{list.length} 条建议</div></div>{list[0].product_id && <Link className="btn btn-ghost btn-sm" to={`/products/${list[0].product_id}`}><ExternalLink />商品</Link>}</div>
        <div className="mk-advice">{list.map(r => <AdviceCard key={r.id} r={r} canTask={can('task.view')} onTask={() => setTask(r)} onPatch={b => patch(r, b)} />)}</div>
      </section>)}
      {!error && rows && (page > 1 || total > PAGE_SIZE) && <div className="row" style={{ gap: 8 }}><button className="btn btn-secondary btn-sm" disabled={page <= 1} onClick={() => setPage(page - 1)}>上一页</button><span>第 {page} 页，共 {total} 条</span><button className="btn btn-secondary btn-sm" disabled={page * PAGE_SIZE >= total} onClick={() => setPage(page + 1)}>下一页</button></div>}
    </main></div>
    {task && <NewTaskDrawer target={task.listing_id ? { type: 'listing', id: task.listing_id, label: task.product_name } : null}
      initial={{ title: `${task.product_name ? task.product_name + '：' : ''}${RULE[task.rule] || task.rule}${task.keyword ? `「${task.keyword}」` : ''}`, body: ['事实：', ...task.facts.map(f => '- ' + f), ...(task.guesses.length ? ['推测：', ...task.guesses.map(f => '- ' + f)] : []), ...(task.explain ? ['', task.explain] : [])].join('\n') }}
      onClose={() => setTask(null)} onCreated={t => { void patch(task, { task_id: t.id }); setTask(null) }} />}
  </>
}

function AdviceCard({ r, canTask, onTask, onPatch }: { r: Row; canTask: boolean; onTask: () => void; onPatch: (b: { status?: 'done' | 'ignored' }) => void }) {
  const toast = useToast()
  const [explain, setExplain] = useState(r.explain)
  const [busy, setBusy] = useState(false)
  const lv = LEVEL[r.level] || LEVEL.info
  const ask = async () => {
    setBusy(true)
    try { setExplain((await marketApi.explain(r.id)).explain) } catch (e) { toast(errText(e), 'error') } finally { setBusy(false) }
  }
  const col = (title: string, items: string[], empty: string) => (
    <div className="mk-col"><div className="fs-12 t3">{title}</div>{items.length ? <ul>{items.map((x, i) => <li key={i}>{x}</li>)}</ul> : <div className="fs-12 t4">{empty}</div>}</div>
  )
  return (
    <div className="mk-card">
      <div className="row" style={{ gap: 8 }}>
        <Pill kind={lv.pill}>{lv.label}</Pill>
        <span className="cell-title">{RULE[r.rule] || r.rule}{r.keyword && <span className="t2">「{r.keyword}」</span>}</span>
        <span className="grow" />
        <span className="fs-12 t4">{fmtAgo(r.updated_at)}</span>
      </div>
      <div className="mk-cols">
        {col('事实', r.facts, '—')}
        {col('推测', r.guesses, '没有推测')}
        {col('缺什么数据', r.missing, '数据齐全')}
      </div>
      {explain && <div className="mk-explain fs-13">{explain}</div>}
      {r.hero_b_item_id && <div className="fs-12 t3">这款有 AI 出的首图 B 版，可以在商品的「AI 出图」里换上。</div>}
      {r.status === 'open' && (
        <div className="row" style={{ gap: 6 }}>
          {!explain && <button className="btn btn-ghost btn-sm" disabled={busy} onClick={ask}><MessageSquareText />{busy ? '解释中…' : 'AI 解释'}</button>}
          {canTask && (r.task_id ? <Link className="btn btn-ghost btn-sm" to={`/tasks/${r.task_id}`}>已建任务 #{r.task_id}</Link> : <button className="btn btn-ghost btn-sm" onClick={onTask}><ListPlus />建任务</button>)}
          <span className="grow" />
          <button className="btn btn-secondary btn-sm" onClick={() => onPatch({ status: 'done' })}><Check />已处理</button>
          <button className="btn btn-ghost btn-sm" onClick={() => onPatch({ status: 'ignored' })}><X />忽略</button>
        </div>
      )}
    </div>
  )
}
