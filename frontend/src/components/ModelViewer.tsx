import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { Minus, Plus, RotateCcw } from 'lucide-react'
import type { MeshPreview, ModelCamera, ModelMesh, Point3 } from '../lib/props'

const radians = Math.PI / 180
const dot = (a: Point3, b: Point3) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2]
const subtract = (a: Point3, b: Point3): Point3 => [a[0] - b[0], a[1] - b[1], a[2] - b[2]]
const cross = (a: Point3, b: Point3): Point3 => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]]

function drawMesh(ctx: CanvasRenderingContext2D, mesh: ModelMesh, camera: ModelCamera, color: string) {
  const { width, height } = ctx.canvas
  const yaw = camera.yaw * radians, pitch = camera.pitch * radians
  const c = Math.cos(yaw), s = Math.sin(yaw), cp = Math.cos(pitch), sp = Math.sin(pitch)
  const right: Point3 = [c, s, 0], up: Point3 = [-s * sp, c * sp, cp], toward: Point3 = [s * cp, -c * cp, sp]
  const scale = height / camera.span_cm
  const screen = mesh.vertices.map((point): Point3 => {
    const v = subtract(point, camera.target)
    return [width / 2 + dot(v, right) * scale, height / 2 - dot(v, up) * scale, dot(v, toward)]
  })
  const hex = /^#[0-9a-f]{6}$/i.test(color) ? Number.parseInt(color.slice(1), 16) : 0xffffff
  const pixels = ctx.createImageData(width, height)
  const depth = new Float64Array(width * height).fill(-Infinity)
  for (const [i, j, k] of mesh.triangles) {
    const [a, b, c] = [screen[i], screen[j], screen[k]]
    const ab = subtract(b, a), ac = subtract(c, a)
    const area = ab[0] * ac[1] - ab[1] * ac[0]
    if (Math.abs(area) < 0.00001) continue
    const normal = cross(subtract(mesh.vertices[j], mesh.vertices[i]), subtract(mesh.vertices[k], mesh.vertices[i]))
    const light = 0.64 + 0.36 * Math.abs(dot(normal, [-0.42, -0.45, 0.79])) / Math.hypot(...normal)
    const rgb = [(hex >> 16) * light, ((hex >> 8) & 255) * light, (hex & 255) * light]
    const x0 = Math.max(0, Math.floor(Math.min(a[0], b[0], c[0])))
    const x1 = Math.min(width - 1, Math.ceil(Math.max(a[0], b[0], c[0])))
    const y0 = Math.max(0, Math.floor(Math.min(a[1], b[1], c[1])))
    const y1 = Math.min(height - 1, Math.ceil(Math.max(a[1], b[1], c[1])))
    for (let y = y0; y <= y1; y++) {
      for (let x = x0; x <= x1; x++) {
        const dx = x + 0.5 - a[0], dy = y + 0.5 - a[1]
        const wb = (dx * ac[1] - dy * ac[0]) / area
        const wc = (ab[0] * dy - ab[1] * dx) / area
        if (wb < 0 || wc < 0 || wb + wc > 1) continue
        const z = a[2] + wb * ab[2] + wc * ac[2]
        const pos = y * width + x
        if (z < depth[pos]) continue
        depth[pos] = z
        pixels.data[pos * 4] = rgb[0]
        pixels.data[pos * 4 + 1] = rgb[1]
        pixels.data[pos * 4 + 2] = rgb[2]
        pixels.data[pos * 4 + 3] = 255
      }
    }
  }
  ctx.putImageData(pixels, 0, 0)
}

const views = [
  { name: '斜视', yaw: 35, pitch: 30 }, { name: '正面', yaw: 0, pitch: 0 },
  { name: '左侧', yaw: -90, pitch: 0 }, { name: '右侧', yaw: 90, pitch: 0 },
  { name: '背面', yaw: 180, pitch: 0 }, { name: '俯视', yaw: 0, pitch: 90 },
]

export function ModelViewer({ preview, color }: { preview: MeshPreview; color?: string }) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const drag = useRef<{ x: number; y: number; yaw: number; pitch: number } | null>(null)
  const [angles, setAngles] = useState<{ yaw: number; pitch: number } | null>(null)
  const [zoom, setZoom] = useState(1)
  const yaw = angles?.yaw ?? preview.camera.yaw, pitch = angles?.pitch ?? preview.camera.pitch

  useEffect(() => {
    const el = canvas.current
    const ctx = el?.getContext('2d')
    if (!el || !ctx) return
    let frame = 0
    const redraw = () => {
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(() => {
        const dpr = Math.min(devicePixelRatio || 1, 1.5)
        el.width = Math.max(1, Math.round(el.clientWidth * dpr))
        el.height = Math.max(1, Math.round(el.clientHeight * dpr))
        const aspect = el.width / el.height
        drawMesh(ctx, preview.mesh, { ...preview.camera, yaw, pitch, span_cm: preview.camera.span_cm / (zoom * Math.min(1, aspect)) }, color || '')
      })
    }
    const observer = new ResizeObserver(redraw)
    observer.observe(el)
    redraw()
    return () => { observer.disconnect(); cancelAnimationFrame(frame) }
  }, [preview, color, yaw, pitch, zoom])

  const zoomBy = (factor: number) => setZoom(z => Math.max(0.3, Math.min(3, z * factor)))
  const reset = () => { setAngles(null); setZoom(1) }
  const turn = (dx: number, dy: number, y = yaw, p = pitch) => setAngles({ yaw: (y + dx) % 360, pitch: Math.max(-85, Math.min(90, p + dy)) })
  const keyDown = (e: KeyboardEvent<HTMLCanvasElement>) => {
    switch (e.key) {
      case 'ArrowLeft': turn(-10, 0); break
      case 'ArrowRight': turn(10, 0); break
      case 'ArrowUp': turn(0, 10); break
      case 'ArrowDown': turn(0, -10); break
      case '+': case '=': zoomBy(1.2); break
      case '-': zoomBy(1 / 1.2); break
      default: return
    }
    e.preventDefault()
  }
  const pointerDown = (e: PointerEvent<HTMLCanvasElement>) => {
    if (e.button !== 0 || drag.current) return
    drag.current = { x: e.clientX, y: e.clientY, yaw, pitch }
    e.currentTarget.setPointerCapture(e.pointerId)
  }
  const pointerMove = (e: PointerEvent<HTMLCanvasElement>) => {
    const d = drag.current
    if (d && e.currentTarget.hasPointerCapture(e.pointerId)) turn((e.clientX - d.x) * 0.6, (e.clientY - d.y) * 0.6, d.yaw, d.pitch)
  }

  return <div className="model-viewer">
    <canvas ref={canvas} tabIndex={0} aria-label="三维道具预览，方向键旋转，加减键缩放" onKeyDown={keyDown}
      onPointerDown={pointerDown} onPointerMove={pointerMove} onLostPointerCapture={() => { drag.current = null }} />
    <div className="model-view-tools">
      <div className="model-view-presets" role="group" aria-label="预览视角">{views.map(v => <button key={v.name} type="button" className={'btn btn-ghost btn-sm' + (yaw === v.yaw && pitch === v.pitch ? ' model-view-active' : '')} aria-pressed={yaw === v.yaw && pitch === v.pitch} onClick={() => setAngles(v)}>{v.name}</button>)}</div>
      <div className="model-view-zoom" role="group" aria-label="预览缩放">
        <button type="button" className="btn btn-ghost btn-icon btn-sm" aria-label="缩小预览" disabled={zoom <= 0.3} onClick={() => zoomBy(1 / 1.2)}><Minus /></button>
        <button type="button" className="btn btn-ghost btn-icon btn-sm" aria-label="放大预览" disabled={zoom >= 3} onClick={() => zoomBy(1.2)}><Plus /></button>
        <button type="button" className="btn btn-ghost btn-icon btn-sm" aria-label="重置视角和缩放" onClick={reset}><RotateCcw /></button>
      </div>
    </div>
  </div>
}
