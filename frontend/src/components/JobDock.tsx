import { useCallback, useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Sparkles, Loader2, CheckCircle2, AlertTriangle, X, Lightbulb, Square } from 'lucide-react'
import { api } from '../lib/api'
import { JOB_KICK, jobLabel, jobLink, type ActiveJob } from '../lib/jobs'
import { useToast } from '../lib/toast'

const live = (j: ActiveJob) => j.status === 'queued' || j.status === 'running'
const nameOf = (j: ActiveJob) => (jobLabel[j.kind] || '出图') + (j.product_name ? ` · ${j.product_name}` : '')

// 侧栏底部的全局出图进度：不管在哪个页面提交的生图任务，这里都会实时显示进度；
// 新任务加入、完成、失败时各弹一条小提示。
export function JobDock() {
  const toast = useToast()
  const nav = useNavigate()
  const [jobs, setJobs] = useState<ActiveJob[]>([])
  const [open, setOpen] = useState(false)
  const [hidden, setHidden] = useState<Set<number>>(new Set()) // 用户点了「清除」的已结束任务
  const [canceling, setCanceling] = useState<Set<number>>(new Set())
  const seen = useRef<Map<number, string> | null>(null) // 任务编号 → 上次看到的状态；null 表示还没拿到过第一份数据
  const timer = useRef(0)
  const busy = useRef(false)
  const box = useRef<HTMLDivElement>(null)

  const poll = useCallback(async () => {
    if (busy.current) return
    busy.current = true
    try {
      const { items } = await api<{ items: ActiveJob[] }>('/api/jobs/active')
      const prev = seen.current
      const next = new Map<number, string>()
      for (const j of items) {
        next.set(j.id, j.status)
        if (!prev) continue // 第一份数据只记下来，不弹提示
        const was = prev.get(j.id)
        if (j.status === 'done' && was !== 'done') toast(`${nameOf(j)} 已完成`, 'ok')
        if (j.status === 'failed' && was !== 'failed') toast(`${nameOf(j)} 失败：${j.message || '请到对应页面查看'}`, 'error')
      }
      seen.current = next
      setJobs(items)
    } catch { /* 网络抖动：下一轮再试 */ } finally { busy.current = false }
  }, [toast])
  const cancel = async (j: ActiveJob) => {
    if (canceling.has(j.id) || !confirm(`终止「${nameOf(j)}」？已生成的图片会保留。`)) return
    setCanceling(current => new Set([...current, j.id]))
    try {
      await api(`/api/jobs/${j.id}/cancel`, { method: 'POST' })
      toast('已终止出图', 'ok')
      await poll()
    } catch (e) { toast(e instanceof Error ? e.message : '终止失败', 'error') }
    finally { setCanceling(current => { const next = new Set(current); next.delete(j.id); return next }) }
  }

  // 有在跑的任务 2 秒一刷，空闲时 10 秒一刷；页面不可见时不刷，回来马上补一次
  const running = jobs.some(live)
  useEffect(() => {
    const loop = () => {
      if (!document.hidden) void poll()
      timer.current = window.setTimeout(loop, running ? 2000 : 10000)
    }
    timer.current = window.setTimeout(loop, 0)
    return () => clearTimeout(timer.current)
  }, [poll, running])
  useEffect(() => {
    // 提交任务后马上看一次，再补两次，赶在任务排上队的前后
    const kick = () => { void poll(); setTimeout(poll, 800); setTimeout(poll, 2500) }
    const vis = () => { if (!document.hidden) void poll() }
    window.addEventListener(JOB_KICK, kick)
    document.addEventListener('visibilitychange', vis)
    return () => { window.removeEventListener(JOB_KICK, kick); document.removeEventListener('visibilitychange', vis) }
  }, [poll])

  useEffect(() => {
    if (!open) return
    const f = (e: MouseEvent) => { if (box.current && !box.current.contains(e.target as Node)) setOpen(false) }
    const k = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    document.addEventListener('mousedown', f); addEventListener('keydown', k)
    return () => { document.removeEventListener('mousedown', f); removeEventListener('keydown', k) }
  }, [open])

  const shown = jobs.filter(j => live(j) || !hidden.has(j.id))
  if (!shown.length) return null
  const active = shown.filter(live)
  const failed = shown.filter(j => j.status === 'failed').length
  const canceled = shown.filter(j => j.status === 'canceled').length
  const pct = active.length ? Math.round(active.reduce((a, j) => a + (j.status === 'running' ? j.progress : 0), 0) / active.length) : 100
  const indeterminate = active.length > 0 && active.every(j => j.status === 'queued' || j.progress === 0)
  const title = active.length ? '出图中' : failed ? '出图失败' : canceled ? '出图已终止' : '出图完成'
  const count = active.length || failed || canceled

  return (
    <div className="job-dock" ref={box}>
      <button className={'job-card' + (active.length ? '' : failed ? ' bad' : ' ok')} onClick={() => setOpen(!open)} title="后台出图进度" aria-expanded={open}>
        {active.length ? <Loader2 className="spin" /> : failed ? <AlertTriangle /> : <CheckCircle2 />}
        <span className="job-card-body hide-rail">
          <span className="job-card-title"><b>{title}</b>{active.length > 0 && !indeterminate && <span className="mono t3">{pct + '%'}</span>}</span>
          {active.length > 0 && <span className={'progress' + (indeterminate ? ' indeterminate' : '')}><span style={{ width: indeterminate ? undefined : `${pct}%` }} /></span>}
        </span>
        {count > 1 && <span className="badge neutral job-card-count">{count}</span>}
      </button>
      {open && (
        <div className="job-pop">
          <div className="job-pop-head">
            <Sparkles size={14} /><b className="t1">后台出图</b>
            <span className="grow" />
            {shown.some(j => !live(j)) && <button className="btn btn-ghost btn-sm" onClick={() => setHidden(new Set([...hidden, ...shown.filter(j => !live(j)).map(j => j.id)]))}>清除已结束</button>}
            <button className="btn btn-ghost btn-icon btn-sm" onClick={() => setOpen(false)} aria-label="关闭"><X /></button>
          </div>
          <div className="job-list">
            {shown.slice(0, 10).map(j => {
              const link = jobLink(j)
              const jp = j.status === 'done' ? 100 : j.progress
              const indet = j.status === 'queued' || (j.status === 'running' && jp === 0)
              return (
                <div key={j.id} className="job-row-wrap">
                  <button className="job-row" disabled={!link} onClick={() => { setOpen(false); nav(link) }}>
                    {live(j) ? <Loader2 className="spin" /> : j.status === 'done' ? <CheckCircle2 className="job-ok" /> : j.status === 'canceled' ? <X className="t3" /> : <AlertTriangle className="job-bad" />}
                    <span className="grow" style={{ minWidth: 0 }}>
                      <span className="job-row-title ellipsis">{nameOf(j)}</span>
                      <span className={'progress' + (indet ? ' indeterminate' : '') + (j.status === 'failed' ? ' bad' : '')}><span style={{ width: indet ? undefined : `${jp}%` }} /></span>
                      <span className={'job-row-msg ellipsis' + (j.status === 'failed' ? ' job-bad' : ' t3')}>
                        {j.status === 'queued' ? '排队中' : j.status === 'done' ? '已完成' : j.status === 'canceled' ? '已终止' : j.message || (j.status === 'running' ? '处理中' : '失败')}
                        {j.status === 'running' && j.total ? ` · ${j.done}/${j.total} 张` : ''}
                      </span>
                    </span>
                    {j.status === 'running' && jp > 0 && <span className="mono t3">{jp}%</span>}
                  </button>
                  {live(j) && j.kind.startsWith('creative.') && <button className="btn btn-ghost btn-icon btn-sm job-cancel" disabled={canceling.has(j.id)} onClick={() => cancel(j)} title="终止出图" aria-label={`终止${nameOf(j)}`}><Square /></button>}
                </div>
              )
            })}
          </div>
          <div className="job-tip"><Lightbulb size={13} /><span>出图在后台跑，可以放心去做别的；完成或失败会弹提示，并进铃铛通知。</span></div>
        </div>
      )}
    </div>
  )
}
