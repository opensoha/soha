import { ArrowRightOutlined, ReloadOutlined } from '@ant-design/icons'
import {
  Component,
  Suspense,
  lazy,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useNavigate } from 'react-router-dom'
import { useI18n } from '@/i18n'
import type {
  OverviewArtworkVariant,
  SpatialNodeStatus,
  SpatialTelemetryNode,
} from './r3f/overview-r3f-theme'

export type { OverviewArtworkVariant, SpatialNodeStatus, SpatialTelemetryNode }

const OverviewR3FStage = lazy(() => import('./r3f/overview-r3f-stage'))

function detectWebGLSupport(): boolean {
  if (
    typeof window === 'undefined' ||
    typeof document === 'undefined' ||
    typeof WebGLRenderingContext === 'undefined'
  ) {
    return false
  }
  try {
    const canvas = document.createElement('canvas')
    return Boolean(canvas.getContext('webgl2') || canvas.getContext('webgl'))
  } catch {
    return false
  }
}

class StageErrorBoundary extends Component<
  { fallback: ReactNode; onError?: () => void; children: ReactNode },
  { hasError: boolean }
> {
  state = { hasError: false }

  static getDerivedStateFromError() {
    return { hasError: true }
  }

  componentDidCatch() {
    this.props.onError?.()
  }

  render() {
    if (this.state.hasError) return this.props.fallback
    return this.props.children
  }
}

function OverviewStageFallback({ variant }: { variant: OverviewArtworkVariant }) {
  return (
    <div className={`soha-overview-r3f-fallback is-${variant}`} aria-hidden="true">
      <div className="soha-overview-r3f-fallback__ring soha-overview-r3f-fallback__ring--outer" />
      <div className="soha-overview-r3f-fallback__ring soha-overview-r3f-fallback__ring--inner" />
      <div className="soha-overview-r3f-fallback__core" />
    </div>
  )
}

export function OverviewDomainArtwork({
  variant,
  telemetryNodes,
  className,
}: {
  variant: OverviewArtworkVariant
  telemetryNodes?: SpatialTelemetryNode[]
  centerBias?: number
  className?: string
}) {
  const { localeCode } = useI18n()
  const navigate = useNavigate()
  const containerRef = useRef<HTMLDivElement>(null)

  const [webglReady, setWebglReady] = useState<boolean>(() => detectWebGLSupport())
  const [visible, setVisible] = useState(true)
  const [pageHidden, setPageHidden] = useState(
    () => typeof document !== 'undefined' && document.hidden,
  )
  const [reduceMotion, setReduceMotion] = useState(
    () =>
      typeof window !== 'undefined' &&
      typeof window.matchMedia === 'function' &&
      window.matchMedia('(prefers-reduced-motion: reduce)').matches,
  )

  const [hoveredNode, setHoveredNode] = useState<SpatialTelemetryNode | null>(null)
  const [pinnedNode, setPinnedNode] = useState<SpatialTelemetryNode | null>(null)
  const [focusWorldPos, setFocusWorldPos] = useState<[number, number, number] | null>(null)
  const [resetSeq, setResetSeq] = useState(0)

  const activeNode = hoveredNode ?? pinnedNode

  useEffect(() => {
    setHoveredNode(null)
    setPinnedNode(null)
    setFocusWorldPos(null)
  }, [variant])

  useEffect(() => {
    const container = containerRef.current
    if (!container || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver(
      (entries) => {
        setVisible(entries[0]?.isIntersecting ?? true)
      },
      { threshold: 0.02 },
    )
    io.observe(container)
    return () => io.disconnect()
  }, [])

  useEffect(() => {
    if (typeof document === 'undefined') return
    const handleVisibility = () => setPageHidden(document.hidden)
    document.addEventListener('visibilitychange', handleVisibility)
    return () => document.removeEventListener('visibilitychange', handleVisibility)
  }, [])

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
    const onChange = () => setReduceMotion(mq.matches)
    mq.addEventListener?.('change', onChange)
    return () => mq.removeEventListener?.('change', onChange)
  }, [])

  const handleHoverNode = useCallback(
    (node: SpatialTelemetryNode | null, worldPos?: [number, number, number]) => {
      setHoveredNode(node)
      if (node && worldPos) {
        setFocusWorldPos(worldPos)
      } else if (!node && !pinnedNode) {
        setFocusWorldPos(null)
      }
    },
    [pinnedNode],
  )

  const handleSelectNode = useCallback(
    (node: SpatialTelemetryNode, worldPos?: [number, number, number]) => {
      if (node.path) {
        navigate(node.path)
        return
      }
      setPinnedNode((prev) => (prev?.id === node.id ? null : node))
      setFocusWorldPos(worldPos ?? null)
    },
    [navigate],
  )

  const handleDockSelect = useCallback(
    (node: SpatialTelemetryNode) => {
      if (pinnedNode?.id === node.id && node.path) {
        navigate(node.path)
        return
      }
      setPinnedNode((prev) => (prev?.id === node.id ? null : node))
    },
    [navigate, pinnedNode],
  )

  const handleClearFocus = useCallback(() => {
    setHoveredNode(null)
    setPinnedNode(null)
    setFocusWorldPos(null)
  }, [])

  const handleResetView = useCallback(() => {
    handleClearFocus()
    setResetSeq((n) => n + 1)
  }, [handleClearFocus])

  const handleUnavailable = useCallback(() => {
    setWebglReady(false)
    setHoveredNode(null)
    setPinnedNode(null)
  }, [])

  const dockNodes = useMemo(() => telemetryNodes?.filter((n) => Boolean(n.label || n.title)) ?? [], [
    telemetryNodes,
  ])

  const fallback = <OverviewStageFallback variant={variant} />
  const active = visible && !pageHidden

  return (
    <div
      ref={containerRef}
      className={['soha-overview-hero-art', `is-${variant}`, className].filter(Boolean).join(' ')}
      onPointerLeave={() => setHoveredNode(null)}
    >
      <div
        className="soha-overview-hero-aurora soha-overview-hero-aurora--primary"
        aria-hidden="true"
      />
      <div
        className="soha-overview-hero-aurora soha-overview-hero-aurora--secondary"
        aria-hidden="true"
      />

      {webglReady ? (
        <StageErrorBoundary fallback={fallback} onError={handleUnavailable}>
          <Suspense fallback={fallback}>
            <OverviewR3FStage
              variant={variant}
              telemetryNodes={telemetryNodes}
              motion={!reduceMotion}
              active={active}
              activeId={activeNode?.id ?? null}
              activeClickable={Boolean(activeNode?.path)}
              focusWorldPos={focusWorldPos}
              resetSeq={resetSeq}
              onHoverNode={handleHoverNode}
              onSelectNode={handleSelectNode}
              onClearFocus={handleClearFocus}
              onUnavailable={handleUnavailable}
            />
          </Suspense>
        </StageErrorBoundary>
      ) : (
        fallback
      )}

      {/* Minimalist Top-Right Stage Controls & Anchored Node Inspector */}
      <div className="soha-overview-r3f-hud-top">
        {activeNode ? (
          <div className={`soha-overview-r3f-inspector is-${activeNode.status ?? 'primary'}`}>
            <div className="soha-overview-r3f-inspector__head">
              <span className="soha-overview-3d-tooltip__dot" />
              <strong>{activeNode.title ?? activeNode.label ?? activeNode.id}</strong>
            </div>
            {activeNode.metric ? (
              <div className="soha-overview-r3f-inspector__metric">{activeNode.metric}</div>
            ) : null}
            {activeNode.path ? (
              <button
                type="button"
                className="soha-overview-r3f-inspector__cta"
                onClick={() => navigate(activeNode.path!)}
              >
                <span>{localeCode === 'zh_CN' ? '下钻视图' : 'Inspect'}</span>
                <ArrowRightOutlined />
              </button>
            ) : null}
          </div>
        ) : null}

        {webglReady ? (
          <button
            type="button"
            className="soha-overview-r3f-reset-btn"
            title={localeCode === 'zh_CN' ? '重置 3D 视角' : 'Reset 3D view'}
            aria-label={localeCode === 'zh_CN' ? '重置 3D 视角' : 'Reset 3D view'}
            onClick={handleResetView}
          >
            <ReloadOutlined />
          </button>
        ) : null}
      </div>

      {/* Ultra-Minimal Bottom Hairline Node Focus Dock */}
      {dockNodes.length > 0 ? (
        <div className="soha-overview-r3f-dock" role="toolbar" aria-label="3D Telemetry Nodes">
          {dockNodes.map((node) => {
            const isSelected = activeNode?.id === node.id
            const status = node.status ?? 'primary'
            return (
              <button
                key={node.id}
                type="button"
                className={[
                  'soha-overview-r3f-dock__item',
                  `is-${status}`,
                  isSelected ? 'is-active' : '',
                ]
                  .filter(Boolean)
                  .join(' ')}
                onMouseEnter={() => setHoveredNode(node)}
                onMouseLeave={() => setHoveredNode(null)}
                onClick={() => handleDockSelect(node)}
              >
                <span className="soha-overview-r3f-dock__dot" />
                <span>{node.label ?? node.title}</span>
              </button>
            )
          })}
        </div>
      ) : null}
    </div>
  )
}
