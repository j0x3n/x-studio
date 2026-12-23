import { useEffect, useState } from 'react'
import { Box, LoaderCircle, Trash2 } from 'lucide-react'
import { sizeText, type ModelCamera, type Prop } from '../lib/props'
import { sceneApi, type Layout, type ModelScene, type SceneModelInstance, type SceneModelPreview } from '../lib/scenes'
import { errText } from '../lib/toast'
import { ModelMessage } from './PropModel'
import { Field } from './ui'

const presets = [{ name: '斜俯视', yaw: 25, pitch: 35 }, { name: '低机位', yaw: 0, pitch: 10 }, { name: '顶拍', yaw: 0, pitch: 90 }]
export const newModelScene = (): ModelScene => ({ camera: { yaw: presets[0].yaw, pitch: presets[0].pitch, span_cm: 60, target: [0, 0, 0] }, instances: [] })

export function useModelScenePreview(layout: Layout, shop: number | null, enabled: boolean) {
  const [result, setResult] = useState<{ key: string; size: Layout['size']; shop: number | null; preview?: SceneModelPreview; error?: string } | null>(null)
  const [retry, setRetry] = useState(0)
  // Labels and notes affect the prompt but do not change model pixels or product bounds.
  const key = JSON.stringify({ size: layout.size, elements: layout.elements.map(e => ({ id: e.id, type: e.type, box: e.box })), model_scene: layout.model_scene })
  const shouldPreview = enabled && !!layout.model_scene?.instances.length

  useEffect(() => {
    if (!shouldPreview) return
    const controller = new AbortController()
    const payload = JSON.parse(key) as Layout
    const timer = window.setTimeout(async () => {
      try {
        const preview = await sceneApi.modelPreview(payload, shop, controller.signal)
        if (!controller.signal.aborted) setResult({ key, size: payload.size, shop, preview })
      } catch (e) {
        if (!controller.signal.aborted) setResult({ key, size: payload.size, shop, error: errText(e) })
      }
    }, 280)
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [key, shop, shouldPreview, retry])

  const sameFrame = shouldPreview && result?.size === layout.size && result.shop === shop
  const current = sameFrame && result.key === key ? result : null
  return {
    image: sameFrame ? result.preview?.image : undefined,
    models: sameFrame ? result.preview?.models || [] : [],
    pending: shouldPreview && !current,
    error: current?.error,
    warnings: current?.preview?.warnings || [],
    retry: () => { setResult(null); setRetry(n => n + 1) },
  }
}

export function ModelSceneStatus({ preview }: { preview: ReturnType<typeof useModelScenePreview> }) {
  if (preview.error) return <ModelMessage failed>{preview.error} <button type="button" className="btn btn-ghost btn-sm" onClick={preview.retry}>重试预览</button></ModelMessage>
  if (preview.pending) return <span className="model-busy help" role="status"><LoaderCircle size={14} />更新构图预览中…</span>
  if (preview.warnings.length) return <div className="model-scene-warnings" role="status">{preview.warnings.map(w => <div key={w}>{w}</div>)}</div>
  return null
}

function ModelNumber({ label, value, min, max, disabled, onChange }: { label: string; value: number; min: number; max: number; disabled?: boolean; onChange: (n: number) => void }) {
  const [text, setText] = useState<string | null>(null)
  const n = text === null || text === '' ? NaN : Number(text)
  return <Field label={label}><input className="input input-sm mono" type="number" inputMode="decimal" step="any" min={min} max={max} disabled={disabled} value={text ?? value}
    aria-invalid={text !== null && (!Number.isFinite(n) || n < min || n > max)} onBlur={() => setText(null)} onChange={e => {
      setText(e.target.value)
      const n = e.target.valueAsNumber
      if (Number.isFinite(n) && n >= min && n <= max) onChange(n)
    }} /></Field>
}

function Placement({ instance, prop, rendered, disabled, onChange, onRemove }: { instance: SceneModelInstance; prop?: Prop; rendered?: SceneModelPreview['models'][number]; disabled?: boolean; onChange: (i: SceneModelInstance) => void; onRemove: () => void }) {
  return <div className="model-placement">
    <div className="model-section-head"><b>道具位置</b>{!disabled && <button type="button" className="btn btn-ghost btn-icon btn-sm danger-text" aria-label="移除选中道具" title="移除选中道具" onClick={onRemove}><Trash2 /></button>}</div>
    {prop?.model ? <span className="help"><span className="mono">{sizeText((rendered?.spec ?? prop.model.spec).size_cm)}</span> · {prop.appearance_id ? '材质已确认' : '白模'} · 版本 {rendered?.version ?? prop.model.version}</span> : <span className="help">此道具不在当前店铺可用模型中。</span>}
    <div className="model-placement-fields">
      {['左右 X（cm）', '前后 Y（cm）', '高度 Z（cm）'].map((label, i) => <ModelNumber key={label} label={label} value={instance.position[i]} min={i === 2 ? 0 : -10000} max={10000} disabled={disabled} onChange={n => {
        const position = [...instance.position] as SceneModelInstance['position']; position[i] = n; onChange({ ...instance, position })
      }} />)}
      <ModelNumber label="旋转（°）" value={instance.rotation} min={-360} max={360} disabled={disabled} onChange={rotation => onChange({ ...instance, rotation })} />
    </div>
  </div>
}

export function ModelSceneControls({ scene, props, models, selected, disabled, onSelect, onChange }: { scene: ModelScene; props: Prop[]; models: SceneModelPreview['models']; selected: string; disabled?: boolean; onSelect: (id: string) => void; onChange: (next: ModelScene) => void }) {
  const instance = scene.instances.find(x => x.id === selected)
  const { camera } = scene
  const setCamera = (patch: Partial<ModelCamera>) => onChange({ ...scene, camera: { ...camera, ...patch } })
  return <div className="model-scene-controls">
    <div className="model-scene-group">
      <div className="model-section-head"><b>场景道具</b><span className="help mono">{scene.instances.length}/12</span></div>
      {scene.instances.length ? <div className="model-scene-instances">{scene.instances.map((i, index) => {
        const name = props.find(p => p.id === i.prop_id)?.name || `道具 #${i.prop_id}`
        return <button key={i.id} type="button" className={'layout-row' + (selected === i.id ? ' model-instance-on' : '')} aria-pressed={selected === i.id} onClick={() => onSelect(i.id)}><Box size={14} /><span className="ellipsis" title={name}>{name}</span><span className="help mono">{index + 1}</span></button>
      })}</div> : <span className="help">添加已确认的三维道具。</span>}
      {instance && <Placement key={instance.id} instance={instance} prop={props.find(p => p.id === instance.prop_id)} rendered={models.find(m => m.prop_id === instance.prop_id)} disabled={disabled}
        onChange={updated => onChange({ ...scene, instances: scene.instances.map(i => i.id === updated.id ? updated : i) })}
        onRemove={() => { onChange({ ...scene, instances: scene.instances.filter(i => i.id !== instance.id) }); onSelect('') }} />}
    </div>
    <div className="model-scene-group">
      <b>构图机位</b>
      <div className="model-camera-presets" role="group" aria-label="机位预设">{presets.map(({ name, yaw, pitch }) => <button key={name} type="button" className={'btn btn-ghost btn-sm' + (camera.yaw === yaw && camera.pitch === pitch ? ' model-view-active' : '')} aria-pressed={camera.yaw === yaw && camera.pitch === pitch} disabled={disabled} onClick={() => setCamera({ yaw, pitch })}>{name}</button>)}</div>
      <div className="model-placement-fields">
        <ModelNumber label="水平角（°）" value={camera.yaw} min={-360} max={360} disabled={disabled} onChange={yaw => setCamera({ yaw })} />
        <ModelNumber label="俯拍角（°）" value={camera.pitch} min={5} max={90} disabled={disabled} onChange={pitch => setCamera({ pitch })} />
        <ModelNumber label="取景高度（cm）" value={camera.span_cm} min={0.1} max={100000} disabled={disabled} onChange={span_cm => setCamera({ span_cm })} />
      </div>
    </div>
  </div>
}
