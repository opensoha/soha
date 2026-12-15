import {
  useCallback,
  useEffect,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
} from 'react'

export const INSPECTOR_MIN_WIDTH = 320
export const INSPECTOR_MAX_WIDTH = 560
export const INSPECTOR_DEFAULT_WIDTH = 420
export const WIDE_INSPECTOR_MIN_WIDTH = 1040
const STORAGE_KEY = 'soha.assistant.inspectorWidth'
const KEYBOARD_STEP = 24

function clampWidth(value: number): number {
  return Math.max(INSPECTOR_MIN_WIDTH, Math.min(INSPECTOR_MAX_WIDTH, Math.round(value)))
}

function readStoredWidth(): number {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (!raw) return INSPECTOR_DEFAULT_WIDTH
    const parsed = Number(raw)
    return Number.isFinite(parsed) ? clampWidth(parsed) : INSPECTOR_DEFAULT_WIDTH
  } catch {
    return INSPECTOR_DEFAULT_WIDTH
  }
}

function persistWidth(width: number) {
  try {
    window.localStorage.setItem(STORAGE_KEY, String(width))
  } catch {
    // Ignore storage errors in private or restricted environments.
  }
}

export function useWideInspectorViewport(): boolean {
  const [wide, setWide] = useState(() =>
    typeof window !== 'undefined' ? window.innerWidth >= WIDE_INSPECTOR_MIN_WIDTH : true,
  )

  useEffect(() => {
    const onResize = () => setWide(window.innerWidth >= WIDE_INSPECTOR_MIN_WIDTH)
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  }, [])

  return wide
}

export function useInspectorResize() {
  const [width, setWidth] = useState<number>(() => readStoredWidth())
  const [isDragging, setIsDragging] = useState(false)

  const handlePointerDown = useCallback(
    (event: ReactPointerEvent<HTMLDivElement>) => {
      if (event.button !== 0) return
      event.preventDefault()
      const startX = event.clientX
      const startWidth = width
      let latestWidth = startWidth
      setIsDragging(true)

      const onPointerMove = (moveEvent: PointerEvent) => {
        latestWidth = clampWidth(startWidth + (startX - moveEvent.clientX))
        setWidth(latestWidth)
      }

      const onPointerUp = () => {
        setIsDragging(false)
        persistWidth(latestWidth)
        window.removeEventListener('pointermove', onPointerMove)
        window.removeEventListener('pointerup', onPointerUp)
        window.removeEventListener('pointercancel', onPointerUp)
      }

      window.addEventListener('pointermove', onPointerMove)
      window.addEventListener('pointerup', onPointerUp)
      window.addEventListener('pointercancel', onPointerUp)
    },
    [width],
  )

  const handleKeyDown = useCallback(
    (event: ReactKeyboardEvent<HTMLDivElement>) => {
      let next: number | null = null
      if (event.key === 'ArrowLeft') {
        next = clampWidth(width + KEYBOARD_STEP)
      } else if (event.key === 'ArrowRight') {
        next = clampWidth(width - KEYBOARD_STEP)
      } else if (event.key === 'Home') {
        next = INSPECTOR_MAX_WIDTH
      } else if (event.key === 'End') {
        next = INSPECTOR_MIN_WIDTH
      }
      if (next === null) return
      event.preventDefault()
      setWidth(next)
      persistWidth(next)
    },
    [width],
  )

  const resetWidth = useCallback(() => {
    setWidth(INSPECTOR_DEFAULT_WIDTH)
    persistWidth(INSPECTOR_DEFAULT_WIDTH)
  }, [])

  return {
    width,
    isDragging,
    handlePointerDown,
    handleKeyDown,
    resetWidth,
  }
}
