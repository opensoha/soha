import { useCallback, useLayoutEffect, useRef, type KeyboardEvent, type PointerEvent } from 'react'

interface DockResizeHandleProps {
  axis: 'x' | 'y'
  direction: 1 | -1
  label: string
  value: number
  min: number
  max: number
  controls: string
  edge: 'left' | 'top' | 'right' | 'bottom'
  onPreview: (value: number | null) => void
  onCommit: (value: number) => void
}

interface DockDrag {
  pointerId: number
  handle: HTMLDivElement
  start: number
  startValue: number
  value: number
  frame?: number
}

const KEYBOARD_STEP = 32

function clamp(value: number, min: number, max: number) {
  return Math.min(max, Math.max(min, value))
}

export function DockResizeHandle({
  axis,
  direction,
  label,
  value,
  min,
  max,
  controls,
  edge,
  onPreview,
  onCommit,
}: DockResizeHandleProps) {
  const dragRef = useRef<DockDrag | null>(null)
  const current = useRef({ value, min, max, onPreview, onCommit })
  useLayoutEffect(() => {
    current.current = { value, min, max, onPreview, onCommit }
  }, [value, min, max, onPreview, onCommit])

  const endDrag = useCallback((pointerId?: number) => {
    const drag = dragRef.current
    if (!drag || (pointerId !== undefined && drag.pointerId !== pointerId)) return
    dragRef.current = null
    if (drag.frame !== undefined) cancelAnimationFrame(drag.frame)
    if (drag.handle.hasPointerCapture?.(drag.pointerId))
      drag.handle.releasePointerCapture(drag.pointerId)
    drag.handle.setAttribute('aria-valuenow', String(current.current.value))
    current.current.onPreview(null)
    return drag
  }, [])

  useLayoutEffect(() => {
    const move = (event: globalThis.PointerEvent) => {
      const drag = dragRef.current
      if (!drag || drag.pointerId !== event.pointerId) return
      event.preventDefault()
      const coordinate = axis === 'x' ? event.clientX : event.clientY
      const { min, max } = current.current
      const next = clamp(
        Math.round(drag.startValue + (coordinate - drag.start) * direction),
        min,
        max,
      )
      if (drag.value === next) return
      drag.value = next
      if (drag.frame !== undefined) return
      drag.frame = requestAnimationFrame(() => {
        drag.frame = undefined
        current.current.onPreview(drag.value)
        drag.handle.setAttribute('aria-valuenow', String(drag.value))
      })
    }
    const commit = (event: globalThis.PointerEvent) => {
      const drag = endDrag(event.pointerId)
      if (drag) {
        const { onCommit, min, max } = current.current
        onCommit(clamp(drag.value, min, max))
      }
    }
    const cancel = (event: globalThis.PointerEvent) => endDrag(event.pointerId)
    window.addEventListener('pointermove', move, { passive: false })
    window.addEventListener('pointerup', commit)
    window.addEventListener('pointercancel', cancel)
    return () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', commit)
      window.removeEventListener('pointercancel', cancel)
      endDrag()
    }
  }, [axis, controls, direction, edge, endDrag])

  const handlePointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0 || dragRef.current) return
    event.preventDefault()
    event.currentTarget.setPointerCapture?.(event.pointerId)
    dragRef.current = {
      pointerId: event.pointerId,
      handle: event.currentTarget,
      start: axis === 'x' ? event.clientX : event.clientY,
      startValue: value,
      value,
    }
  }

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (dragRef.current) return
    const forward = axis === 'x' ? 'ArrowRight' : 'ArrowDown'
    const backward = axis === 'x' ? 'ArrowLeft' : 'ArrowUp'
    let next: number
    if (event.key === 'Home') next = min
    else if (event.key === 'End') next = max
    else if (event.key === forward) next = value + KEYBOARD_STEP * direction
    else if (event.key === backward) next = value - KEYBOARD_STEP * direction
    else return
    event.preventDefault()
    onCommit(clamp(next, min, max))
  }

  return (
    <div
      aria-controls={controls}
      aria-label={label}
      aria-orientation={axis === 'x' ? 'vertical' : 'horizontal'}
      aria-valuemax={max}
      aria-valuemin={min}
      aria-valuenow={value}
      className="soha-realtime-session-dock__resize-handle"
      data-edge={edge}
      role="separator"
      tabIndex={0}
      onKeyDown={handleKeyDown}
      onLostPointerCapture={(event) => endDrag(event.pointerId)}
      onPointerDown={handlePointerDown}
    />
  )
}
