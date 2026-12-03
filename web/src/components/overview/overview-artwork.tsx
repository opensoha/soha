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
import { PlatformOverviewTelemetry } from './platform-overview-telemetry'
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
  const chinese = localeCode === 'zh_CN'
  const isPlatform = variant === 'platform'
  const navigate = useNavigate()
  const containerRef = useRef<HTMLDivElement>(null)

  // Let the platform renderer allocate the only context and handle initialization failure.
  const [webglReady, setWebglReady] = useState(() =>
    isPlatform ? typeof WebGL2RenderingContext !== 'undefined' : detectWebGLSupport(),
  )
  const [viewMode, setViewMode] = useState<'3d' | '2d' | '2d-with-stage'>('3d')
  const [hasEnteredViewport, setHasEnteredViewport] = useState(
    () => typeof IntersectionObserver === 'undefined',
  )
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

  const selectedNode = hoveredNode ?? pinnedNode
  const activeNode = isPlatform
    ? telemetryNodes?.find((node) => node.id === selectedNode?.id)
    : selectedNode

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
        const intersecting = entries[0]?.isIntersecting ?? true
        setVisible(intersecting)
        if (isPlatform && intersecting) setHasEnteredViewport(true)
      },
      { threshold: 0.02 },
    )
    io.observe(container)
    return () => io.disconnect()
  }, [isPlatform])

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

  const dockNodes = useMemo(
    () => telemetryNodes?.filter((n) => Boolean(n.label || n.title)) ?? [],
    [telemetryNodes],
  )

  const mountThree = webglReady && (!isPlatform || (hasEnteredViewport && viewMode !== '2d'))
  const showThree = mountThree && viewMode === '3d'
  const fallback = (
    <>
      <OverviewStageFallback variant={variant} />
      {isPlatform && telemetryNodes?.length ? (
        <PlatformOverviewTelemetry nodes={telemetryNodes} unavailable={!webglReady} />
      ) : null}
    </>
  )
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

      {!showThree ? fallback : null}
      {mountThree ? (
        <StageErrorBoundary fallback={showThree ? fallback : null} onError={handleUnavailable}>
          <Suspense fallback={showThree ? fallback : null}>
            <div hidden={!showThree}>
              <OverviewR3FStage
                variant={variant}
                telemetryNodes={telemetryNodes}
                motion={!reduceMotion}
                active={active && showThree}
                activeId={activeNode?.id ?? null}
                activeClickable={Boolean(activeNode?.path)}
                focusWorldPos={focusWorldPos}
                resetSeq={resetSeq}
                onHoverNode={handleHoverNode}
                onSelectNode={handleSelectNode}
                onClearFocus={handleClearFocus}
                onUnavailable={handleUnavailable}
              />
            </div>
          </Suspense>
        </StageErrorBoundary>
      ) : null}

      {/* Minimalist Top-Right Stage Controls & Anchored Node Inspector */}
      <div className="soha-overview-r3f-hud-top">
        {activeNode ? (
          <div className={`soha-overview-r3f-inspector is-${activeNode.status ?? 'primary'}`}>
            <div className="soha-overview-r3f-inspector__head">
              <span className="soha-overview-3d-tooltip__dot" />
              <strong>{activeNode.title ?? activeNode.label ?? activeNode.id}</strong>
            </div>
            {activeNode.metric ? (
              <div className="soha-overview-r3f-inspector__metric">
                {activeNode.metric}
                {activeNode.status === 'unknown' ? (chinese ? ' · 未知' : ' · Unknown') : null}
              </div>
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

        {isPlatform ? (
          <div
            className="soha-platform-stage-modes"
            role="group"
            aria-label={chinese ? '集群拓扑视图' : 'Cluster topology view'}
          >
            <button
              type="button"
              className="soha-overview-r3f-reset-btn"
              aria-pressed={!showThree}
              onClick={() => {
                handleClearFocus()
                // Keep the existing context idle so returning to 3D does not allocate another.
                setViewMode(mountThree ? '2d-with-stage' : '2d')
              }}
            >
              2D
            </button>
            <button
              type="button"
              className="soha-overview-r3f-reset-btn"
              aria-pressed={showThree}
              aria-disabled={!webglReady || undefined}
              onClick={() => {
                if (webglReady) setViewMode('3d')
              }}
            >
              3D
            </button>
          </div>
        ) : null}

        {showThree ? (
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
      {dockNodes.length > 0 && (!isPlatform || showThree) ? (
        <div
          className="soha-overview-r3f-dock"
          role="toolbar"
          aria-label={
            isPlatform
              ? chinese
                ? '集群拓扑节点'
                : 'Cluster topology nodes'
              : '3D Telemetry Nodes'
          }
        >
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
