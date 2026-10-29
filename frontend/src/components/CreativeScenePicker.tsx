import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { sceneApi, SCENE_SOURCE, type Scene } from '../lib/scenes'
import { planApi } from '../lib/views'
import type { Product } from '../lib/types'
import { errText } from '../lib/toast'
import { Field } from './ui'

export function CreativeScenePicker({ listingId, product, value, onChange }: {
  listingId: number; product: Product; value: number; onChange: (id: number) => void
}) {
  const shopId = product.listings.find(l => l.id === listingId)?.shop_id
  const [scenes, setScenes] = useState<Scene[]>([])
  const [inherit, setInherit] = useState('商品方案 / 店铺默认')
  const [inheritedId, setInheritedId] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    let stopped = false
    setLoading(true); setError('')
    Promise.all([sceneApi.list({ shop_id: shopId }), sceneApi.bindings([listingId]), planApi.ofProduct(product.id)])
      .then(([list, bindings, plan]) => {
        if (stopped) return
        setScenes(list)
        const binding = bindings.listings[0]
        const planScene = plan.effective.scene_id
        setInheritedId(planScene || binding?.scene_id || 0)
        setInherit(planScene
          ? `${list.find(s => s.id === planScene)?.name || '已选场景'} · 商品方案`
          : binding?.scene_name ? `${binding.scene_name} · ${SCENE_SOURCE[binding.source]}` : '商品方案 / 店铺默认')
      }).catch(e => { if (!stopped) setError(errText(e)) })
      .finally(() => { if (!stopped) setLoading(false) })
    return () => { stopped = true }
  }, [shopId, listingId, product.id, retry])
  const chosen = scenes.find(s => s.id === (value || inheritedId))
  return <Field label={`拍摄场景${scenes.length ? ` · ${scenes.length} 个可选` : ''}`} hint="决定背景、光线和穿搭；本次选择只用于这套新图。">
    <select className="input" aria-label="拍摄场景" value={value} disabled={loading || !!error} onChange={e => onChange(Number(e.target.value))}>
      <option value={0}>{loading ? '正在加载场景…' : `沿用：${inherit}`}</option>
      {value > 0 && !scenes.some(s => s.id === value) && <option value={value}>所选场景已不可用，请重新选择</option>}
      {scenes.map(s => <option key={s.id} value={s.id}>{s.name}{s.is_default ? '（默认）' : ''}</option>)}
    </select>
    <Link className="link fs-12" to="/scenes">管理场景库</Link>
    {error && <div className="fs-12 ts-bad" role="alert">场景加载失败：{error} <button type="button" className="btn btn-ghost btn-sm" onClick={() => setRetry(n => n + 1)}>重试</button></div>}
    {chosen && <div className="fs-12 t3">{[chosen.still, chosen.light, chosen.wear].filter(Boolean).join(' · ')}</div>}
  </Field>
}
