import { useRef, useState, type PointerEvent as RPointerEvent } from 'react'
import { Box, Package, Plus, Trash2 } from 'lucide-react'
import { PLATE_SIZES, PRODUCT_COLOR, PROP_COLORS, type Layout, type LayoutElement, type ModelScene, type PlateSize } from '../lib/scenes'
import type { Prop } from '../lib/props'
import { Field } from './ui'
import { ModelSceneControls, ModelSceneStatus, newModelScene, useModelScenePreview } from './ModelSceneControls'
import { ModelMessage } from './PropModel'

// 布局框：在画布上拖出商品框和道具框的位置和大小。定场图按这张色块示意图摆道具，商品框留空给之后放商品。
export function colorOf(layout: Layout, el: LayoutElement) {
  if (el.type === 'product') return { name: '洋红', hex: PRODUCT_COLOR }
  const i = layout.elements.filter(e => e.type === 'prop').indexOf(el)
  const [name, hex] = PROP_COLORS[i % PROP_COLORS.length]
  return { name, hex }
}

const MIN = 0.04
const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v))
const round = (v: number) => Math.round(v * 1000) / 1000

export function SceneLayout({ layout, onChange, props, shopId, propsLoading, propsError, onRetryProps, disabled, previewAllowed }: { layout: Layout; onChange: (l: Layout) => void; props: Prop[]; shopId: number | null; propsLoading: boolean; propsError: string; onRetryProps: () => void; disabled?: boolean; previewAllowed: boolean }) {
  const canvas = useRef<HTMLDivElement>(null)
  const [sel, setSel] = useState<string>('')
  const drag = useRef<{ id: string; mode: 'move' | 'size'; x: number; y: number; box: [number, number, number, number] } | null>(null)
  const legacyBoxes = useRef<LayoutElement[]>([])
  const savedModelScene = useRef<ModelScene | null>(null)
  const [w, h] = layout.size.split('x').map(Number)
  const els = layout.elements
  const modelScene = layout.model_scene
  const modelPreview = useModelScenePreview(layout, shopId, previewAllowed)
  const selected = els.find(e => e.id === sel)
  const setEl = (id: string, patch: Partial<LayoutElement>) => onChange({ ...layout, elements: els.map(e => e.id === id ? { ...e, ...patch } : e) })
  const nextId = (prefix: string) => { let n = 1; while (els.some(e => e.id === `${prefix}${n}`)) n++; return `${prefix}${n}` }
  const add = (el: Omit<LayoutElement, 'id' | 'box' | 'note'>) => {
    const id = el.type === 'product' ? 'product' : nextId('prop')
    const box: [number, number, number, number] = el.type === 'product' ? [0.35, 0.4, 0.3, 0.2] : [round(0.1 + (els.length % 4) * 0.05), round(0.55 + (els.length % 3) * 0.05), 0.3, 0.25]
    onChange({ ...layout, elements: [...els, { ...el, id, box, note: '' }] }); setSel(id)
  }
  const remove = (id: string) => { onChange({ ...layout, elements: els.filter(e => e.id !== id) }); setSel('') }

  const down = (e: RPointerEvent, el: LayoutElement, mode: 'move' | 'size') => {
    if (disabled) return
    e.stopPropagation(); e.preventDefault()
    setSel(el.id)
    drag.current = { id: el.id, mode, x: e.clientX, y: e.clientY, box: [...el.box] }
    ;(e.target as Element).setPointerCapture?.(e.pointerId)
  }
  const move = (e: RPointerEvent) => {
    const d = drag.current
    const rect = canvas.current?.getBoundingClientRect()
    if (!d || !rect) return
    const dx = (e.clientX - d.x) / rect.width, dy = (e.clientY - d.y) / rect.height
    const [x, y, bw, bh] = d.box
    const box: [number, number, number, number] = d.mode === 'move'
      ? [round(clamp(x + dx, 0, 1 - bw)), round(clamp(y + dy, 0, 1 - bh)), bw, bh]
      : [x, y, round(clamp(bw + dx, MIN, 1 - x)), round(clamp(bh + dy, MIN, 1 - y))]
    setEl(d.id, { box })
  }
  const up = () => { drag.current = null }

  const changeMode = (mode: '2d' | '3d') => {
    if (mode === '3d' && !modelScene) {
      const boxes = els.filter(e => e.type === 'prop')
      if (boxes.length && !confirm('三维布局使用已确认的模型。切换后需重新添加道具，是否继续？')) return
      legacyBoxes.current = boxes
      onChange({ ...layout, elements: els.filter(e => e.type === 'product'), model_scene: savedModelScene.current || newModelScene() })
    } else if (mode === '2d' && modelScene) {
      if (modelScene.instances.length && !confirm('二维布局使用道具框。切换后需重新添加道具框，是否继续？')) return
      savedModelScene.current = modelScene
      onChange({ size: layout.size, elements: [...els, ...legacyBoxes.current] })
    }
    setSel('')
  }

  const usable = props.filter(p => !p.archived)
  const models = usable.filter(p => p.model && (!p.shop_id || p.shop_id === shopId))
  const addModel = (id: number) => {
    if (!modelScene || !models.some(p => p.id === id) || modelScene.instances.length >= 12) return
    let index = 1
    while (modelScene.instances.some(i => i.id === `model${index}`)) index++
    const instanceId = `model${index}`
    const { yaw, span_cm, target } = modelScene.camera
    const angle = yaw * Math.PI / 180
    const offset = (modelScene.instances.length % 2 ? 1 : -1) * span_cm * w / h / 4
    const x = round(clamp(target[0] + Math.cos(angle) * offset, -10000, 10000))
    const y = round(clamp(target[1] + Math.sin(angle) * offset, -10000, 10000))
    onChange({ ...layout, model_scene: { ...modelScene, instances: [...modelScene.instances, { id: instanceId, prop_id: id, position: [x, y, 0], rotation: 0 }] } })
    setSel(instanceId)
  }
  const hasProduct = els.some(e => e.type === 'product')
  const missingModel = !!modelScene?.instances.some(i => !models.some(p => p.id === i.prop_id)) && !propsLoading && !propsError
  return <div className="layout-edit">
    <div className="model-section-head">
      <div className="segmented" role="group" aria-label="布局方式">
        <button type="button" className={!modelScene ? 'active' : ''} aria-pressed={!modelScene} disabled={disabled} onClick={() => changeMode('2d')}>二维布局</button>
        <button type="button" className={modelScene ? 'active' : ''} aria-pressed={!!modelScene} disabled={disabled} onClick={() => changeMode('3d')}>三维布局</button>
      </div>
      {modelScene && <span className="help">按道具确认尺寸摆放</span>}
    </div>
    <div className="layout-tools">
      <select className="input input-sm" style={{ width: 110 }} disabled={disabled} value={layout.size} onChange={e => onChange({ ...layout, size: e.target.value as PlateSize })} aria-label="画布比例">
        {Object.entries(PLATE_SIZES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
      </select>
      {!hasProduct && <button type="button" className="btn btn-secondary btn-sm" disabled={disabled} onClick={() => add({ type: 'product', label: '商品' })}><Package />加商品框</button>}
      {modelScene ? <select className="input input-sm model-add" disabled={disabled || propsLoading || !!propsError || !models.length || modelScene.instances.length >= 12} value="" onChange={e => addModel(Number(e.target.value))} aria-label="添加三维道具">
        <option value="">{propsLoading ? '读取三维道具…' : propsError ? '三维道具读取失败' : models.length ? '添加三维道具…' : '暂无可用三维道具'}</option>
        {models.map(p => <option key={p.id} value={p.id}>{p.name} · {p.appearance_id ? '材质已确认' : '白模'}</option>)}
      </select> : <select className="input input-sm model-add" disabled={disabled || propsLoading || !!propsError || els.length >= 12} value="" onChange={e => { const p = usable.find(x => x.id === Number(e.target.value)); if (p) add({ type: 'prop', prop_id: p.id, label: p.name, prop_name: p.name, cover_url: p.cover_url }) }} aria-label="加道具">
        <option value="">{propsLoading ? '读取道具…' : propsError ? '道具读取失败' : usable.length ? '＋ 加道具框…' : '道具库还没有道具'}</option>
        {usable.map(p => <option key={p.id} value={p.id}>{p.name}{p.cover_url ? '' : '（没锁定图）'}</option>)}
      </select>}
      {!modelScene && <><span className="grow" /><span className="t4 fs-12 mono">{els.length}/12</span></>}
    </div>
    {propsError && <ModelMessage failed>道具库读取失败。{propsError} <button type="button" className="btn btn-ghost btn-sm" onClick={onRetryProps}>重试</button></ModelMessage>}
    {modelScene && !models.length && !propsLoading && !propsError && !disabled && <span className="help">请先在道具库确认一个通用或当前店铺的模型。</span>}
    {missingModel && <ModelMessage failed>部分道具在当前店铺不可用。请移除这些道具或调整适用店铺。</ModelMessage>}
    <div className="layout-body">
      <div className="model-stage">
      <div ref={canvas} className={'layout-canvas' + (modelScene ? ' model-stage-canvas' : '') + (h > w ? ' portrait' : h === w ? ' square' : '')} style={{ aspectRatio: `${w} / ${h}` }} onPointerMove={move} onPointerUp={up} onPointerCancel={up} onPointerDown={() => setSel('')}>
        {modelScene ? <>
          {modelPreview.image && <img src={modelPreview.image} alt="按确认尺寸渲染的道具布局" draggable={false} className={'model-stage-image' + (modelPreview.pending || modelPreview.error ? ' model-stage-image-old' : '')} />}
          {!modelPreview.image && <div className="layout-hint">{!previewAllowed ? '当前账号没有模型构图预览权限' : !modelScene.instances.length ? '添加三维道具后预览构图' : modelPreview.error ? '构图预览失败' : '渲染构图中…'}</div>}
        </> : !els.length && <div className="layout-hint">先加一个商品框，再把道具框拖到位置上</div>}
        {els.map(el => {
          const c = colorOf(layout, el)
          const [x, y, bw, bh] = el.box
          return <div key={el.id} className={'layout-box' + (el.type === 'product' ? ' product' : '') + (el.id === sel ? ' on' : '') + (disabled ? '' : ' movable')}
            style={{ left: `${x * 100}%`, top: `${y * 100}%`, width: `${bw * 100}%`, height: `${bh * 100}%`, borderColor: c.hex, background: c.hex + '33' }}
            onPointerDown={e => down(e, el, 'move')}>
            {el.cover_url && <img src={el.cover_url} alt="" draggable={false} />}
            <span className="layout-tag" style={{ background: c.hex }}>@{el.label || (el.type === 'product' ? '商品' : el.prop_name)}</span>
            {!disabled && <span className="layout-handle" style={{ background: c.hex }} onPointerDown={e => down(e, el, 'size')} />}
          </div>
        })}
      </div>
      {modelScene && <>
        <div className="model-stage-caption help"><Box size={14} />商品区域用于构图，商品比例待确认。</div>
        <ModelSceneStatus preview={modelPreview} />
      </>}
      </div>
      <div className="layout-side">
        {selected ? <div className="stack" style={{ gap: 8 }}>
          <div className="row" style={{ gap: 6 }}><span className="layout-dot" style={{ background: colorOf(layout, selected).hex }} /><b className="fs-13">{selected.type === 'product' ? '商品框' : selected.prop_name || '道具'}</b><span className="t4 fs-12">{colorOf(layout, selected).name}</span></div>
          <Field label="叫什么（摆放说明里用 @ 引用）"><input className="input input-sm" maxLength={40} disabled={disabled} value={selected.label} onChange={e => setEl(selected.id, { label: e.target.value })} /></Field>
          <Field label="备注"><textarea className="textarea" rows={2} maxLength={200} disabled={disabled} value={selected.note} placeholder="如：斜放、只露一角" onChange={e => setEl(selected.id, { note: e.target.value })} /></Field>
          <div className="t4 fs-12 mono">x {selected.box[0].toFixed(2)} · y {selected.box[1].toFixed(2)} · {selected.box[2].toFixed(2)}×{selected.box[3].toFixed(2)}</div>
          {!disabled && <button type="button" className="btn btn-ghost btn-sm danger-text" style={{ alignSelf: 'flex-start' }} onClick={() => remove(selected.id)}><Trash2 />删掉这个框</button>}
        </div> : <div className="stack" style={{ gap: 6 }}>
          {els.map(el => <button key={el.id} type="button" className="layout-row" onClick={() => setSel(el.id)}>
            <span className="layout-dot" style={{ background: colorOf(layout, el).hex }} /><span className="ellipsis">@{el.label}</span>
          </button>)}
          {!modelScene && <div className="help">{disabled ? '' : '拖框移动，拖右下角改大小；点框编辑名字和备注。'}商品框只能有一个，定场图里会留空。</div>}
          {!disabled && !els.length && !modelScene && <button type="button" className="btn btn-secondary btn-sm" onClick={() => add({ type: 'product', label: '商品' })}><Plus />加商品框</button>}
        </div>}
        {modelScene && <ModelSceneControls scene={modelScene} props={models} models={modelPreview.models} selected={sel} disabled={disabled} onSelect={setSel} onChange={next => onChange({ ...layout, model_scene: next })} />}
      </div>
    </div>
  </div>
}

// 摆放说明：输入 @ 时弹出布局里的框名，点一下插进去；引用了布局里没有的名字会提示
export function BriefInput({ value, onChange, names, disabled }: { value: string; onChange: (v: string) => void; names: string[]; disabled?: boolean }) {
  const ref = useRef<HTMLTextAreaElement>(null)
  const [query, setQuery] = useState<string | null>(null)
  const sync = () => {
    const el = ref.current
    if (!el) return
    const m = /@([^\s@]*)$/.exec(el.value.slice(0, el.selectionStart))
    setQuery(m ? m[1] : null)
  }
  const insert = (name: string) => {
    const el = ref.current
    if (!el) return
    const pos = el.selectionStart
    const before = el.value.slice(0, pos).replace(/@([^\s@]*)$/, '')
    const at = query === null ? (before && !/\s$/.test(before) ? ' ' : '') : ''
    const next = before + at + '@' + name + ' ' + el.value.slice(pos)
    onChange(next); setQuery(null)
    requestAnimationFrame(() => { el.focus(); const c = (before + at + '@' + name + ' ').length; el.setSelectionRange(c, c) })
  }
  const hits = query === null ? [] : names.filter(n => n.includes(query))
  const unknown = [...new Set([...value.matchAll(/@([^\s@，。、,.;；]+)/g)].map(m => m[1]))].filter(n => !names.includes(n))
  return <div className="brief">
    <textarea ref={ref} className="textarea" rows={3} maxLength={1000} disabled={disabled} value={value} placeholder="如：@商品 放在 @胡桃木托盘 中央偏右，@亚麻布 从左下角垂进画面"
      onChange={e => { onChange(e.target.value); requestAnimationFrame(sync) }} onKeyUp={sync} onClick={sync} onBlur={() => setTimeout(() => setQuery(null), 150)}
      onKeyDown={e => { if (e.key === 'Escape') setQuery(null); if ((e.key === 'Enter' || e.key === 'Tab') && hits.length) { e.preventDefault(); insert(hits[0]) } }} />
    {hits.length > 0 && <div className="brief-pop">{hits.map(n => <button key={n} type="button" onMouseDown={e => { e.preventDefault(); insert(n) }}>@{n}</button>)}</div>}
    <div className="inline fs-12">
      {!disabled && names.map(n => <button key={n} type="button" className="btn btn-ghost btn-sm brief-chip" onClick={() => insert(n)}>@{n}</button>)}
      {unknown.length > 0 && <span className="views-issue">布局里没有：{unknown.map(n => '@' + n).join('、')}</span>}
    </div>
  </div>
}
