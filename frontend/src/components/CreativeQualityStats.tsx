import { useCallback, useEffect, useState } from 'react'
import { Check, Lock, Unlock, X } from 'lucide-react'
import { useAuth } from '../lib/auth'
import { useToast, errText } from '../lib/toast'
import { REASON, WEAR, creativeApi, slotName, type Stats } from '../lib/creative'
import { Empty, Loading, Pill } from './ui'

const catName = (c: string) => (c.startsWith('tight:') ? `${slotName(c.slice(6))}（售后收紧）` : WEAR[c] || c)
const pct = (n?: number) => (typeof n === 'number' ? `${Math.round(n * 1000) / 10}%` : '—')

export function CreativeQualityStats({ onOpenCountChange }: { onOpenCountChange?: (n: number) => void }) {
  const { can } = useAuth()
  const toast = useToast()
  const [st, setSt] = useState<Stats | null>(null)
  const load = useCallback(() => {
    creativeApi.stats()
      .then(res => {
        setSt(res)
        onOpenCountChange?.((res.suggestions || []).filter(x => x.status === 'open').length)
      })
      .catch(() => {
        setSt({ categories: [], suggestions: [] })
        onOpenCountChange?.(0)
      })
  }, [onOpenCountChange])
  useEffect(() => { load() }, [load])

  const tpl = can('creative.template')
  const review = can('creative.review')
  const act = async (f: () => Promise<unknown>) => {
    try { await f(); load() } catch (e) { toast(errText(e), 'error') }
  }

  if (!review) return <Empty title="没有复核权限" desc="需要 creative.review 权限才能查看校准一致率与售后改图建议。" />

  const openSuggestions = (st?.suggestions || []).filter(x => x.status === 'open')

  return (
    <div className="stack">
      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">校准和一致率</div>
            <div className="panel-sub">每类模特图人工审满校准张数、且人和 AI 一致率达标后，才开放自动通过</div>
          </div>
        </div>
        {!st ? <Loading /> : !st.categories.length ? <div className="panel-pad t3 fs-12">还没有人工判断记录。</div> : (
          <div className="table-wrap"><table className="table">
            <thead>
              <tr>
                <th>类别</th>
                <th className="num">已审</th>
                <th className="num">一致</th>
                <th className="num">一致率</th>
                <th className="num">自动通过率</th>
                <th className="num">人工改判率</th>
                <th className="num">关联退货</th>
                <th>状态</th>
                <th />
              </tr>
            </thead>
            <tbody>{st.categories.map(c => (
              <tr key={c.category}>
                <td>{catName(c.category)}</td>
                <td className="num mono">{c.total}</td>
                <td className="num mono">{c.agree}</td>
                <td className="num mono">{c.total ? pct(c.agree / c.total) : '—'}</td>
                <td className="num mono">{pct(c.auto_pass_rate)}</td>
                <td className="num mono">{pct(c.override_rate)}</td>
                <td className="num mono">{c.return_links ?? 0}</td>
                <td>
                  {c.tightened ? <Pill kind="pill-warning">已收紧</Pill> : c.open ? <Pill kind="pill-success">可自动通过</Pill> : <Pill kind="pill-neutral">校准中</Pill>}
                  {c.tightened_reason && <div className="cell-sub">{c.tightened_reason}</div>}
                </td>
                <td className="num">
                  {tpl && (c.tightened
                    ? <button type="button" className="btn btn-ghost btn-sm" onClick={() => act(() => creativeApi.calibration(c.category, { tightened: false }))}><Unlock />解除收紧</button>
                    : c.open && <button type="button" className="btn btn-ghost btn-sm" onClick={() => act(() => creativeApi.calibration(c.category, { open: false }))}><Lock />关闭自动通过</button>)}
                </td>
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </section>

      <section className="panel">
        <div className="panel-head">
          <div className="titles">
            <div className="panel-title">售后回流的改图建议</div>
            <div className="panel-sub">同一款同一个退货原因累计到触发次数，就建议改对应位置的图</div>
          </div>
          {st && openSuggestions.length > 0 && <Pill kind="pill-warning" dot={false}>{openSuggestions.length} 条待处理</Pill>}
        </div>
        {!st ? <Loading /> : !openSuggestions.length ? <Empty title="没有待处理的改图建议" /> : (
          <div className="list">{openSuggestions.map(x => (
            <div key={x.id} className="list-item">
              <span className="grow stack" style={{ gap: 2 }}>
                <span className="cell-title">{x.product_name || `上架版本 #${x.listing_id}`} · 改{slotName(x.slot)}</span>
                <span className="fs-12 t3">「{REASON[x.reason_code] || x.reason_code}」退货 {x.count} 次</span>
              </span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => act(() => creativeApi.suggestion(x.id, 'done'))}><Check />已改</button>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => act(() => creativeApi.suggestion(x.id, 'ignored'))}><X />忽略</button>
            </div>
          ))}</div>
        )}
      </section>
    </div>
  )
}
