import { useRef, useState, type ReactNode } from 'react'

export type SwipeDir = 'left' | 'right' | 'up'

type Props = {
  children: ReactNode
  onSwipe: (dir: SwipeDir) => void
  disabled?: boolean
  leaving?: SwipeDir | null
}

// 纯 Pointer Events 划卡组件（不依赖第三方库）：
// 右划 = 待拍立淘（queued），左划 = 跳过（dismissed），上划 = 存灵感（inspiration）。
export function SwipeCard({ children, onSwipe, disabled, leaving }: Props) {
  const cardRef = useRef<HTMLDivElement>(null)
  const dragRef = useRef<{
    id: number
    startX: number
    startY: number
    startT: number
    dx: number
    dy: number
    active: boolean
  } | null>(null)
  const [offset, setOffset] = useState({ x: 0, y: 0 })
  const [dragging, setDragging] = useState(false)

  const shouldIgnore = (target: EventTarget | null) => {
    if (!(target instanceof Element)) return false
    return !!target.closest('button, a, input, textarea, select, [data-no-swipe="true"]')
  }

  const onPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (disabled || leaving || e.button !== 0 || shouldIgnore(e.target)) return
    dragRef.current = {
      id: e.pointerId,
      startX: e.clientX,
      startY: e.clientY,
      startT: performance.now(),
      dx: 0,
      dy: 0,
      active: true,
    }
    e.currentTarget.setPointerCapture(e.pointerId)
    setDragging(true)
  }

  const onPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const d = dragRef.current
    if (!d || !d.active || d.id !== e.pointerId) return
    d.dx = e.clientX - d.startX
    d.dy = e.clientY - d.startY
    setOffset({ x: d.dx, y: d.dy })
  }

  const finish = (e: React.PointerEvent<HTMLDivElement>, canceled: boolean) => {
    const d = dragRef.current
    if (!d || d.id !== e.pointerId) return
    dragRef.current = null
    setDragging(false)
    if (canceled || disabled) {
      setOffset({ x: 0, y: 0 })
      return
    }
    const width = cardRef.current?.offsetWidth || 340
    const dt = Math.max(16, performance.now() - d.startT)
    const vx = Math.abs(d.dx) / dt
    const vy = -d.dy / dt
    const absX = Math.abs(d.dx)
    const upY = -d.dy

    // 阈值：卡宽 30% 或速度 > 0.5 px/ms
    if (absX >= upY && (absX >= width * 0.3 || vx > 0.5)) {
      const dir: SwipeDir = d.dx > 0 ? 'right' : 'left'
      setOffset({ x: 0, y: 0 })
      onSwipe(dir)
      return
    }
    if (upY > absX && (upY >= Math.min(130, width * 0.32) || vy > 0.5)) {
      setOffset({ x: 0, y: 0 })
      onSwipe('up')
      return
    }
    setOffset({ x: 0, y: 0 })
  }

  const absX = Math.abs(offset.x)
  const upY = Math.max(0, -offset.y)
  const width = cardRef.current?.offsetWidth || 340
  const intent: SwipeDir | null = leaving
    ? leaving
    : dragging
      ? absX >= upY && absX > 24
        ? offset.x > 0
          ? 'right'
          : 'left'
        : upY > absX && upY > 24
          ? 'up'
          : null
      : null
  const opacity = leaving
    ? 1
    : intent === 'up'
      ? Math.min(1, upY / 90)
      : intent
        ? Math.min(1, absX / Math.max(90, width * 0.28))
        : 0

  const tx = leaving === 'right' ? 460 : leaving === 'left' ? -460 : offset.x
  const ty = leaving === 'up' ? -420 : offset.y
  const rot = leaving === 'right' ? 16 : leaving === 'left' ? -16 : offset.x * 0.045

  return (
    <div
      ref={cardRef}
      className={'sc-swipe-card' + (dragging ? ' dragging' : '') + (leaving ? ' leaving' : '')}
      style={{
        transform: `translate3d(${tx}px, ${ty}px, 0) rotate(${rot}deg)`,
        opacity: leaving ? 0 : 1,
      }}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={e => finish(e, false)}
      onPointerCancel={e => finish(e, true)}
    >
      {intent === 'right' && (
        <div className="sc-swipe-stamp right" style={{ opacity }}>待拍立淘</div>
      )}
      {intent === 'left' && (
        <div className="sc-swipe-stamp left" style={{ opacity }}>跳过</div>
      )}
      {intent === 'up' && (
        <div className="sc-swipe-stamp up" style={{ opacity }}>存灵感</div>
      )}
      {children}
    </div>
  )
}
