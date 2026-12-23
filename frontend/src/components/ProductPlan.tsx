import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Save, RotateCcw } from 'lucide-react'
import { useAuth } from '../lib/auth'
import { useToast, errText } from '../lib/toast'
import { planApi, type Plan, type PlanOverrides, type ProductPlan as PP } from '../lib/views'
import type { Product } from '../lib/types'
import { Empty, Loading, Pill } from './ui'
import { OverrideFields, usePlanOptions } from './PlanEditor'

const EMPTY_CFG = { template_set: {}, models: {}, scene_id: null, detail_layout: '', copy_blocks: {} }

// 商品的出图方案：引用一个方案（改方案会影响这款之后出的图），再按需单独覆盖几项
export function ProductPlan({ product, onChange, inWorkbench }: { product: Product; onChange?: () => void | Promise<void>; inWorkbench?: boolean }) {
  const { can } = useAuth()
  const toast = useToast()
  const options = usePlanOptions()
  const [d, setD] = useState<PP | null>(null)
  const [plans, setPlans] = useState<Plan[] | null>(null)
  const [planId, setPlanId] = useState<number | null>(null)
  const [ov, setOv] = useState<PlanOverrides>({})
  const [busy, setBusy] = useState(false)
  const edit = can('product.edit')
  const load = useCallback(() => planApi.ofProduct(product.id).then(r => { setD(r); setPlanId(r.plan?.id ?? null); setOv(r.overrides) }).catch(e => toast(errText(e), 'error')), [product.id, toast])
  useEffect(() => { load() }, [load])
  useEffect(() => { planApi.list().then(setPlans).catch(() => setPlans([])) }, [])
  if (!d || !plans || !options) return <section className="panel"><Loading /></section>
  const cat = product.category?.key
  const fits = plans.filter(p => !p.categories.length || !cat || p.categories.includes(cat))
  const chosen = planId === d.plan?.id ? d.plan : plans.find(p => p.id === planId) || null
  const base = chosen || EMPTY_CFG
  const dirty = planId !== (d.plan?.id ?? null) || JSON.stringify(ov) !== JSON.stringify(d.overrides)
  const ownCount = Object.keys(ov.template_set || {}).length + Object.keys(ov.models || {}).length + Object.keys(ov.copy_blocks || {}).length + ('scene_id' in ov ? 1 : 0) + ('detail_layout' in ov ? 1 : 0) + ('main_visual' in ov ? 1 : 0) + (ov.packaging_prop_id != null ? 1 : 0)
  const save = async () => {
    setBusy(true)
    try {
      const latest = await planApi.ofProduct(product.id)
      const next = { ...ov, packaging_prop_id: latest.overrides.packaging_prop_id }
      if (JSON.stringify(ov.main_visual) === JSON.stringify(d.overrides.main_visual)) {
        if (latest.overrides.main_visual === undefined) delete next.main_visual
        else next.main_visual = latest.overrides.main_visual
      }
      if (ov.copy_blocks?.about === d.overrides.copy_blocks?.about) {
        const copyBlocks = { ...ov.copy_blocks }
        const about = latest.overrides.copy_blocks?.about
        if (about == null) delete copyBlocks.about
        else copyBlocks.about = about
        if (ov.copy_blocks || about != null) next.copy_blocks = copyBlocks
      }
      await planApi.setProduct(product.id, { ...(planId !== (d.plan?.id ?? null) ? { plan_id: planId } : {}), plan_overrides: next })
      toast('出图方案已保存', 'ok')
      await load()
      await onChange?.()
    }
    catch (e) { toast(errText(e), 'error') } finally { setBusy(false) }
  }
  return <section className="panel">
    <div className="panel-head">
      <div className="titles">
        <div className="panel-title inline">出图方案{ownCount > 0 && <Pill kind="pill-info" dot={false}>已覆盖 {ownCount} 项</Pill>}</div>
        <div className="panel-sub">新生成的图片使用当前方案；商品专属设置优先于方案默认设置。</div>
      </div>
      {can('creative.template') && <Link className="btn btn-ghost btn-sm" to="/templates?mode=plans">管理方案</Link>}
      {edit && dirty && <button className="btn btn-ghost btn-sm" disabled={busy} onClick={() => { setPlanId(d.plan?.id ?? null); setOv(d.overrides) }}><RotateCcw />还原</button>}
      {edit && <button className={`btn btn-${inWorkbench ? 'secondary' : 'primary'} btn-sm`} disabled={busy || !dirty} onClick={save}><Save />保存</button>}
    </div>
    <div className="panel-pad stack">
      <div className="row" style={{ gap: 8 }}>
        <select className="input" style={{ width: 260 }} disabled={!edit} value={planId || 0} onChange={e => setPlanId(Number(e.target.value) || null)} aria-label="引用方案">
          <option value={0}>不引用方案（按店铺设置）</option>
          {fits.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
          {d.plan && !fits.some(p => p.id === d.plan!.id) && <option value={d.plan.id}>{d.plan.name}{d.plan.archived ? '（已归档）' : ''}</option>}
        </select>
        {chosen?.note && <span className="t3 fs-12 ellipsis">{chosen.note}</span>}
        {chosen?.archived && <Pill kind="pill-neutral" dot={false}>方案已归档</Pill>}
      </div>
      {!fits.length && !d.plan && <Empty title="暂无适用品类的方案" desc="可在「模板库 → 出图方案」创建模板、模特与场景组合。" />}
      <OverrideFields base={base} value={ov} onChange={setOv} options={options} categories={cat ? [cat] : undefined} disabled={!edit || busy} hideAbout={inWorkbench} />
    </div>
  </section>
}
