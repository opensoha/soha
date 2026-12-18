import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type PointerEvent,
  type ReactNode,
} from 'react'
import { useI18n } from '@/i18n'
import {
  dockDrop,
  dockGeometry,
  otherCard,
  type DockCard,
  type DockOrder,
  type DockSizes,
} from './dock-geometry'
import { DockResizeHandle } from './dock-resize-handle'
import { DOCK_GAP, DOCK_RIGHT_MIN_WIDTH } from './placement'
import { useRealtimeSessionDock } from './session-dock'

interface LayoutProps {
  children: ReactNode
  creation?: ReactNode
  creating: boolean
  sessionsVisible: boolean
  maximized: boolean
  workspaceWidth: number
  maxDockWidth: number
  platform: boolean
  title: string
}

function viewport() {
  return { height: Math.max(0, window.innerHeight - 2 * DOCK_GAP), mobile: window.innerWidth < 480 }
}

function useDockOffsets(right: number, bottom: number, previewing: boolean) {
  useLayoutEffect(() => {
    const style = document.documentElement.style
    style.setProperty('--soha-session-dock-right-offset', right + 'px')
    style.setProperty('--soha-session-dock-bottom-offset', bottom + 'px')
    if (!previewing) window.dispatchEvent(new Event('soha:session-dock-layout'))
  }, [right, bottom, previewing])
  useLayoutEffect(
    () => () => {
      const style = document.documentElement.style
      style.removeProperty('--soha-session-dock-right-offset')
      style.removeProperty('--soha-session-dock-bottom-offset')
      window.dispatchEvent(new Event('soha:session-dock-layout'))
    },
    [],
  )
}

interface Drag {
  pointerId: number
  startX: number
  startY: number
  left: number
  top: number
  card: DockCard
}

export function DockLayout({
  children,
  creation,
  creating,
  sessionsVisible,
  maximized,
  workspaceWidth,
  maxDockWidth,
  platform,
  title,
}: LayoutProps) {
  const { order, moveCard } = useRealtimeSessionDock()
  const zh = useI18n().localeCode === 'zh_CN'
  const [screen, setScreen] = useState(viewport)
  const [sizes, setSizes] = useState<DockSizes>({})
  const [preview, setPreview] = useState<DockSizes | null>(null)
  const [drop, setDrop] = useState<{ card: DockCard; next: DockOrder } | null>(null)
  const drag = useRef<Drag | null>(null)
  const visible = { creation: creating, sessions: sessionsVisible }
  const bounds = { ...screen, width: workspaceWidth, maxWidth: maxDockWidth, visible }
  const geometry = dockGeometry(bounds, order, { ...sizes, ...preview })
  const { split, shared, stacked } = geometry
  useDockOffsets(
    maximized ? 0 : geometry.rightOffset,
    maximized ? 0 : geometry.bottomOffset,
    !!preview,
  )
  function cancelDrag() {
    drag.current = null
    setDrop(null)
  }
  useEffect(() => {
    function resize() {
      setScreen(viewport())
      cancelDrag()
    }
    function escape(event: KeyboardEvent) {
      if (event.key !== 'Escape' || !drag.current) return
      event.preventDefault()
      event.stopPropagation()
      cancelDrag()
    }
    window.addEventListener('resize', resize)
    window.addEventListener('keydown', escape, true)
    return () => {
      window.removeEventListener('resize', resize)
      window.removeEventListener('keydown', escape, true)
    }
  }, [])

  function startDrag(event: PointerEvent<HTMLElement>, card: DockCard) {
    const target = event.target
    if (
      maximized ||
      event.button !== 0 ||
      drag.current ||
      !(target instanceof Element) ||
      !target.closest('.soha-dock-grip')
    )
      return
    event.preventDefault()
    const area = event.currentTarget.parentElement!.getBoundingClientRect()
    event.currentTarget.setPointerCapture(event.pointerId)
    drag.current = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      left: area.left,
      top: area.top,
      card,
    }
  }
  function updateDrag(event: PointerEvent<HTMLElement>, commit = false) {
    const current = drag.current
    if (!current || current.pointerId !== event.pointerId) return
    const { card, startX, startY, left, top } = current
    const next =
      Math.hypot(event.clientX - startX, event.clientY - startY) < 5
        ? null
        : dockDrop(
            card,
            event.clientX - left,
            event.clientY - top,
            bounds,
            order,
            geometry.rect(otherCard(card)),
          )
    if (commit) {
      cancelDrag()
      if (next) moveCard(card, next)
    } else if (!next) setDrop(null)
    else if (
      !drop ||
      next.first !== drop.next.first ||
      next.positions[card] !== drop.next.positions[card]
    ) {
      setDrop({ card, next })
    }
  }

  function resize(key: keyof DockSizes, length = 1) {
    return {
      onPreview: (value: number | null) =>
        setPreview(value === null ? null : { [key]: value / length }),
      onCommit: (value: number) => setSizes((prev) => ({ ...prev, [key]: value / length })),
    }
  }
  const dropSide = drop?.next.positions[drop.card]
  const cardNames = { creation: zh ? '创建资源' : 'creation card', sessions: title }
  const dockName = zh ? '停靠区' : 'dock'
  return (
    <div
      className={`soha-dock-area${platform ? ' is-platform' : ''}${maximized ? ' is-maximized' : ''}`}
    >
      {(['creation', 'sessions'] as const).map((card) => {
        const right = order.positions[card] === 'right'
        const id = 'soha-dock-' + card
        const canResize = visible[card] && !maximized
        const first = order.first === card
        const subject = creating && sessionsVisible ? cardNames[card] : dockName
        const label = zh
          ? '调整' + subject + (right ? '宽度' : '高度')
          : 'Resize ' + subject + (right ? ' width' : ' height')
        return (
          <section
            key={card}
            id={id}
            aria-label={card === 'sessions' ? title : undefined}
            hidden={!visible[card]}
            className={`soha-dock-card ${id}${card === 'sessions' ? ' soha-realtime-session-dock' : ''}${maximized && visible[card] ? ' is-maximized' : ''}`}
            data-placement={order.positions[card]}
            style={maximized ? undefined : geometry.rect(card)}
            onPointerDown={(event) => startDrag(event, card)}
            onPointerMove={(event) => updateDrag(event)}
            onPointerUp={(event) => updateDrag(event, true)}
            onPointerCancel={(event) => {
              if (drag.current?.pointerId === event.pointerId) cancelDrag()
            }}
            onLostPointerCapture={(event) => {
              if (drag.current?.pointerId === event.pointerId) cancelDrag()
            }}
          >
            {card === 'creation' ? creation : children}
            {canResize && (right || !stacked || first) && (
              <DockResizeHandle
                axis={right ? 'x' : 'y'}
                edge={right ? 'left' : 'top'}
                direction={-1}
                controls={id}
                label={label}
                min={right ? DOCK_RIGHT_MIN_WIDTH : geometry.minHeight}
                max={right ? maxDockWidth : geometry.maxHeight}
                value={right ? geometry.railWidth : geometry.railHeight}
                {...resize(right ? 'width' : 'height')}
              />
            )}
            {canResize && shared && first && split.min < split.max && (
              <DockResizeHandle
                axis={stacked ? 'y' : 'x'}
                edge={stacked ? 'bottom' : 'right'}
                direction={1}
                controls="soha-dock-creation soha-dock-sessions"
                label={zh ? '调整卡片比例' : 'Resize split'}
                min={split.min}
                max={split.max}
                value={split.value}
                {...resize(split.ratioKey, split.length)}
              />
            )}
          </section>
        )
      })}
      {drop && (
        <div
          className="soha-dock-drop"
          style={dockGeometry(bounds, drop.next, sizes).rect(drop.card)}
        >
          <span>
            {dropSide === order.positions[drop.card]
              ? zh
                ? '交换位置'
                : 'Swap positions'
              : dropSide === 'right'
                ? zh
                  ? '停靠到右侧'
                  : 'Dock to right'
                : zh
                  ? '停靠到底部'
                  : 'Dock to bottom'}
          </span>
        </div>
      )}
    </div>
  )
}
