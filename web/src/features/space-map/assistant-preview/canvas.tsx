import { MinusOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import { useCallback, useMemo, useRef, useState } from 'react'
import type { PointerEvent as ReactPointerEvent, WheelEvent as ReactWheelEvent } from 'react'
import type { Translate, VisitScene } from './model'

type NodeRole = 'tx' | 'rx' | 'hub'

interface LayoutNode {
  id: string
  x: number
  y: number
  w: number
  h: number
  role: NodeRole
  outVisits: number
  inVisits: number
}

interface LayoutEdge {
  key: string
  fromId: string
  toId: string
  count: number
  path: string
  labelX: number
  labelY: number
  bidirectionalOffset: number
}

const VIEW_W = 860
const VIEW_H = 520
const NODE_W = 168
const NODE_H = 54

function buildCommunicationLayout(
  graph: VisitScene,
  selectedId?: string,
): {
  nodes: LayoutNode[]
  edges: LayoutEdge[]
  exchangeBus: { x: number; y: number; h: number; channels: number; totalVisits: number } | null
} {
  const outMap = new Map<string, number>()
  const inMap = new Map<string, number>()
  const pairSet = new Set<string>()
  for (const d of graph.directions) {
    outMap.set(d.visitorUserId, (outMap.get(d.visitorUserId) ?? 0) + d.count)
    inMap.set(d.recipientUserId, (inMap.get(d.recipientUserId) ?? 0) + d.count)
    pairSet.add(`${d.visitorUserId}=>${d.recipientUserId}`)
  }

  const senders = graph.nodes.filter((n) => (outMap.get(n.id) ?? 0) > 0)
  const isSingleSenderFlow =
    (Boolean(selectedId) &&
      graph.directions.every((d) => d.visitorUserId === selectedId)) ||
    senders.length === 1

  const nodePos = new Map<string, LayoutNode>()
  let exchangeBus: { x: number; y: number; h: number; channels: number; totalVisits: number } | null =
    null

  if (isSingleSenderFlow && graph.nodes.length > 0) {
    const primaryId =
      selectedId && graph.nodes.some((n) => n.id === selectedId)
        ? selectedId
        : (senders[0]?.id ?? graph.nodes[0].id)
    const recipients = graph.nodes.filter((n) => n.id !== primaryId)
    const centerY = VIEW_H / 2

    nodePos.set(primaryId, {
      id: primaryId,
      x: 112,
      y: centerY,
      w: NODE_W,
      h: NODE_H,
      role: (inMap.get(primaryId) ?? 0) > 0 ? 'hub' : 'tx',
      outVisits: outMap.get(primaryId) ?? 0,
      inVisits: inMap.get(primaryId) ?? 0,
    })

    const count = Math.max(1, recipients.length)
    const spanY = Math.min(VIEW_H - 110, Math.max(110, (count - 1) * 96))
    const startY = centerY - spanY / 2
    recipients.forEach((node, idx) => {
      const y = count === 1 ? centerY : startY + (spanY * idx) / (count - 1)
      nodePos.set(node.id, {
        id: node.id,
        x: 742,
        y,
        w: NODE_W,
        h: NODE_H,
        role: (outMap.get(node.id) ?? 0) > 0 ? 'hub' : 'rx',
        outVisits: outMap.get(node.id) ?? 0,
        inVisits: inMap.get(node.id) ?? 0,
      })
    })

    const totalVisits = graph.directions.reduce((acc, d) => acc + d.count, 0)
    exchangeBus = {
      x: 416,
      y: centerY,
      h: Math.max(88, Math.min(280, count * 56 + 32)),
      channels: graph.directions.length,
      totalVisits,
    }
  } else {
    // Multi-initiator 3-column communication switching layout: TX (left) -> HUB (center) -> RX (right)
    const leftIds: string[] = []
    const midIds: string[] = []
    const rightIds: string[] = []

    for (const n of graph.nodes) {
      const o = outMap.get(n.id) ?? 0
      const i = inMap.get(n.id) ?? 0
      if (o > 0 && i === 0) leftIds.push(n.id)
      else if (i > 0 && o === 0) rightIds.push(n.id)
      else midIds.push(n.id)
    }

    // Balance layout if everything landed in midIds
    if (leftIds.length === 0 && rightIds.length === 0 && midIds.length >= 2) {
      const half = Math.ceil(midIds.length / 2)
      leftIds.push(...midIds.splice(0, half))
      rightIds.push(...midIds.splice(0))
    }

    const placeCol = (ids: string[], x: number, defaultRole: NodeRole) => {
      const c = ids.length
      if (!c) return
      const span = Math.min(VIEW_H - 96, Math.max(84, (c - 1) * 86))
      const top = VIEW_H / 2 - span / 2
      ids.forEach((id, idx) => {
        const y = c === 1 ? VIEW_H / 2 : top + (span * idx) / (c - 1)
        const o = outMap.get(id) ?? 0
        const i = inMap.get(id) ?? 0
        nodePos.set(id, {
          id,
          x,
          y,
          w: NODE_W,
          h: NODE_H,
          role: o > 0 && i > 0 ? 'hub' : defaultRole,
          outVisits: o,
          inVisits: i,
        })
      })
    }

    const hasMid = midIds.length > 0
    placeCol(leftIds, hasMid ? 124 : 168, 'tx')
    placeCol(midIds, VIEW_W / 2, 'hub')
    placeCol(rightIds, hasMid ? VIEW_W - 124 : VIEW_W - 168, 'rx')
  }

  const edges: LayoutEdge[] = []
  for (const dir of graph.directions) {
    const src = nodePos.get(dir.visitorUserId)
    const dst = nodePos.get(dir.recipientUserId)
    if (!src || !dst) continue

    const hasReverse = pairSet.has(`${dir.recipientUserId}=>${dir.visitorUserId}`)
    const offset = hasReverse ? (src.id < dst.id ? -16 : 16) : 0

    let path: string
    let labelX: number
    let labelY: number

    if (src.id === dst.id) {
      const x0 = src.x + src.w / 2
      const y0 = src.y - 10
      path = `M ${x0} ${y0} C ${x0 + 62} ${y0 - 44}, ${x0 + 62} ${y0 + 54}, ${x0} ${src.y + 10}`
      labelX = x0 + 52
      labelY = src.y
    } else if (exchangeBus && Math.abs(src.x - dst.x) > 300) {
      // Single-sender flow routed cleanly through the central signal exchange bus
      const goingRight = dst.x > src.x
      const sx = goingRight ? src.x + src.w / 2 : src.x - src.w / 2
      const tx = goingRight ? dst.x - dst.w / 2 : dst.x + dst.w / 2
      const bxIn = goingRight ? exchangeBus.x - 42 : exchangeBus.x + 42
      const bxOut = goingRight ? exchangeBus.x + 42 : exchangeBus.x - 42
      const sy = src.y + offset * 0.4
      const ty = dst.y + offset * 0.4
      const busTapY = exchangeBus.y + (ty - exchangeBus.y) * 0.42
      path = [
        `M ${sx} ${sy}`,
        `C ${sx + (bxIn - sx) * 0.55} ${sy}, ${bxIn - (bxIn - sx) * 0.38} ${busTapY}, ${bxIn} ${busTapY}`,
        `L ${bxOut} ${busTapY}`,
        `C ${bxOut + (tx - bxOut) * 0.45} ${busTapY}, ${tx - (tx - bxOut) * 0.45} ${ty}, ${tx} ${ty}`,
      ].join(' ')
      labelX = (bxOut + tx) * 0.52
      labelY = (busTapY + ty) * 0.5 + (ty >= exchangeBus.y ? 2 : -2)
    } else {
      const sameCol = Math.abs(src.x - dst.x) < 40
      if (sameCol) {
        const side = src.x < VIEW_W / 2 ? -1 : 1
        const sx = src.x + (side * src.w) / 2
        const tx = dst.x + (side * dst.w) / 2
        const bend = side * (64 + Math.abs(offset))
        path = `M ${sx} ${src.y} C ${sx + bend} ${src.y}, ${tx + bend} ${dst.y}, ${tx} ${dst.y}`
        labelX = sx + bend * 0.78
        labelY = (src.y + dst.y) / 2
      } else {
        const goingRight = dst.x > src.x
        const sx = goingRight ? src.x + src.w / 2 : src.x - src.w / 2
        const tx = goingRight ? dst.x - dst.w / 2 : dst.x + dst.w / 2
        const sy = src.y + offset * 0.55
        const ty = dst.y + offset * 0.55
        const dx = Math.abs(tx - sx) * 0.46
        const c1x = goingRight ? sx + dx : sx - dx
        const c2x = goingRight ? tx - dx : tx + dx
        path = `M ${sx} ${sy} C ${c1x} ${sy}, ${c2x} ${ty}, ${tx} ${ty}`
        labelX = (sx + tx) / 2
        labelY = (sy + ty) / 2 + (offset ? offset * 0.35 : 0)
      }
    }

    edges.push({
      key: `${dir.visitorUserId}->${dir.recipientUserId}`,
      fromId: dir.visitorUserId,
      toId: dir.recipientUserId,
      count: dir.count,
      path,
      labelX,
      labelY,
      bidirectionalOffset: offset,
    })
  }

  return {
    nodes: Array.from(nodePos.values()),
    edges,
    exchangeBus,
  }
}

export function AssistantCanvas({
  graph,
  selectedId,
  name,
  text,
  onSelect,
}: {
  graph: VisitScene
  selectedId?: string
  name: (id: string) => string
  text: Translate
  onSelect?: (id: string) => void
}) {
  const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null)
  const [hoveredEdgeKey, setHoveredEdgeKey] = useState<string | null>(null)
  const [zoom, setZoom] = useState(1)
  const [pan, setPan] = useState({ x: 0, y: 0 })
  const dragRef = useRef<{ x: number; y: number; panX: number; panY: number } | null>(null)

  const layout = useMemo(
    () => buildCommunicationLayout(graph, selectedId),
    [graph, selectedId],
  )

  const maxCount = useMemo(
    () => Math.max(1, ...layout.edges.map((e) => e.count)),
    [layout.edges],
  )

  const focusNodeId = hoveredNodeId ?? selectedId ?? null

  const activeEdgeKeys = useMemo(() => {
    if (hoveredEdgeKey) return new Set([hoveredEdgeKey])
    if (!focusNodeId) return null
    const set = new Set<string>()
    for (const edge of layout.edges) {
      if (edge.fromId === focusNodeId || edge.toId === focusNodeId) set.add(edge.key)
    }
    return set
  }, [focusNodeId, hoveredEdgeKey, layout.edges])

  const activeNodeIds = useMemo(() => {
    if (hoveredEdgeKey) {
      const edge = layout.edges.find((e) => e.key === hoveredEdgeKey)
      return edge ? new Set([edge.fromId, edge.toId]) : null
    }
    if (!focusNodeId) return null
    const set = new Set<string>([focusNodeId])
    for (const edge of layout.edges) {
      if (edge.fromId === focusNodeId) set.add(edge.toId)
      if (edge.toId === focusNodeId) set.add(edge.fromId)
    }
    return set
  }, [focusNodeId, hoveredEdgeKey, layout.edges])

  const resetView = useCallback(() => {
    setZoom(1)
    setPan({ x: 0, y: 0 })
  }, [])

  const stepZoom = useCallback((factor: number) => {
    setZoom((z) => Math.max(0.6, Math.min(2.2, Math.round(z * factor * 100) / 100)))
  }, [])

  const handleWheel = useCallback((event: ReactWheelEvent<HTMLDivElement>) => {
    event.preventDefault()
    const factor = event.deltaY < 0 ? 1.1 : 0.91
    setZoom((z) => Math.max(0.6, Math.min(2.2, Math.round(z * factor * 100) / 100)))
  }, [])

  const handlePointerDown = useCallback(
    (event: ReactPointerEvent<HTMLDivElement>) => {
      if ((event.target as HTMLElement).closest('button, [data-interactive="true"]')) return
      dragRef.current = { x: event.clientX, y: event.clientY, panX: pan.x, panY: pan.y }
      event.currentTarget.setPointerCapture(event.pointerId)
    },
    [pan.x, pan.y],
  )

  const handlePointerMove = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    if (!dragRef.current) return
    const dx = event.clientX - dragRef.current.x
    const dy = event.clientY - dragRef.current.y
    setPan({ x: dragRef.current.panX + dx, y: dragRef.current.panY + dy })
  }, [])

  const handlePointerUp = useCallback(() => {
    dragRef.current = null
  }, [])

  const handleKeyDown = useCallback(
    (event: React.KeyboardEvent<HTMLDivElement>) => {
      if (event.key === '+' || event.key === '=') {
        event.preventDefault()
        stepZoom(1.15)
      } else if (event.key === '-') {
        event.preventDefault()
        stepZoom(0.87)
      } else if (event.key === '0') {
        event.preventDefault()
        resetView()
      } else if (event.key === 'ArrowLeft') {
        event.preventDefault()
        setPan((p) => ({ ...p, x: p.x + 28 }))
      } else if (event.key === 'ArrowRight') {
        event.preventDefault()
        setPan((p) => ({ ...p, x: p.x - 28 }))
      } else if (event.key === 'ArrowUp') {
        event.preventDefault()
        setPan((p) => ({ ...p, y: p.y + 28 }))
      } else if (event.key === 'ArrowDown') {
        event.preventDefault()
        setPan((p) => ({ ...p, y: p.y - 28 }))
      }
    },
    [resetView, stepZoom],
  )

  return (
    <>
      <div className="soha-assistant-canvas" data-state="ready">
        <div
          className="soha-assistant-viewport soha-assistant-2d-stage"
          role="group"
          aria-label={text(
            '二维通信路由画布，方向键平移，加号和减号缩放',
            '2D communication routing canvas. Use arrow keys to pan and plus or minus to zoom.',
          )}
          tabIndex={0}
          onWheel={handleWheel}
          onPointerDown={handlePointerDown}
          onPointerMove={handlePointerMove}
          onPointerUp={handlePointerUp}
          onPointerCancel={handlePointerUp}
          onKeyDown={handleKeyDown}
        >
          <svg
            className="soha-assistant-svg"
            viewBox={`0 0 ${VIEW_W} ${VIEW_H}`}
            preserveAspectRatio="xMidYMid meet"
            role="img"
            aria-label={text('个人助手通信路由拓扑图', 'Personal assistant communication topology')}
          >
            <defs>
              <pattern
                id="soha-comm-grid"
                width="24"
                height="24"
                patternUnits="userSpaceOnUse"
              >
                <path
                  d="M 24 0 L 0 0 0 24"
                  fill="none"
                  className="soha-comm-grid-line"
                  strokeWidth="0.7"
                />
                <circle cx="0" cy="0" r="1" className="soha-comm-grid-dot" />
              </pattern>
              <marker
                id="soha-comm-arrow"
                viewBox="0 0 10 10"
                refX="8.5"
                refY="5"
                markerWidth="6.5"
                markerHeight="6.5"
                orient="auto-start-reverse"
              >
                <path d="M 1 1.5 L 9 5 L 1 8.5 L 2.8 5 z" className="soha-comm-arrow-fill" />
              </marker>
              <marker
                id="soha-comm-arrow-active"
                viewBox="0 0 10 10"
                refX="8.5"
                refY="5"
                markerWidth="7"
                markerHeight="7"
                orient="auto-start-reverse"
              >
                <path
                  d="M 1 1.5 L 9 5 L 1 8.5 L 2.8 5 z"
                  className="soha-comm-arrow-fill is-active"
                />
              </marker>
            </defs>

            <rect x="0" y="0" width={VIEW_W} height={VIEW_H} fill="url(#soha-comm-grid)" />

            <g
              transform={`translate(${VIEW_W / 2 + pan.x}, ${VIEW_H / 2 + pan.y}) scale(${zoom}) translate(${-VIEW_W / 2}, ${-VIEW_H / 2})`}
            >
              {/* Communication Signal Lines */}
              <g className="soha-comm-edges">
                {layout.edges.map((edge) => {
                  const isHighlighted = !activeEdgeKeys || activeEdgeKeys.has(edge.key)
                  const isFocused = Boolean(
                    hoveredEdgeKey === edge.key ||
                      (hoveredNodeId &&
                        (edge.fromId === hoveredNodeId || edge.toId === hoveredNodeId)) ||
                      (selectedId && edge.fromId === selectedId),
                  )
                  const weight = 1.6 + (edge.count / maxCount) * 1.8
                  const duration = `${Math.max(1.8, 3.6 - (edge.count / maxCount) * 1.4).toFixed(2)}s`
                  const countText = text(`${edge.count} 次`, `${edge.count}×`)
                  const pillW = Math.max(40, countText.length * 9 + 14)

                  return (
                    <g
                      key={edge.key}
                      className={`soha-comm-edge${isFocused ? ' is-active' : ''}${
                        !isHighlighted ? ' is-dimmed' : ''
                      }`}
                      data-interactive="true"
                      onMouseEnter={() => setHoveredEdgeKey(edge.key)}
                      onMouseLeave={() => setHoveredEdgeKey(null)}
                    >
                      {/* Invisible wider hit target for easy hover */}
                      <path
                        d={edge.path}
                        fill="none"
                        stroke="transparent"
                        strokeWidth={14}
                      />
                      {/* Base static communication channel */}
                      <path
                        d={edge.path}
                        fill="none"
                        className="soha-comm-edge__track"
                        strokeWidth={weight}
                        markerEnd={
                          isFocused ? 'url(#soha-comm-arrow-active)' : 'url(#soha-comm-arrow)'
                        }
                      />
                      {/* Animated dashed signal carrier */}
                      <path
                        d={edge.path}
                        fill="none"
                        className="soha-comm-edge__pulse"
                        strokeWidth={Math.max(1.6, weight - 0.3)}
                      />
                      {/* Animated packet dot gliding along the exact path */}
                      {isHighlighted && (
                        <circle r={isFocused ? 3.8 : 2.8} className="soha-comm-edge__packet">
                          <animateMotion
                            dur={duration}
                            repeatCount="indefinite"
                            path={edge.path}
                          />
                        </circle>
                      )}
                      {/* Call-count pill on the trace */}
                      <g transform={`translate(${edge.labelX}, ${edge.labelY})`}>
                        <rect
                          x={-pillW / 2}
                          y={-11}
                          width={pillW}
                          height={22}
                          rx={11}
                          className="soha-comm-edge__pill"
                        />
                        <text
                          textAnchor="middle"
                          dominantBaseline="central"
                          className="soha-comm-edge__pill-text"
                        >
                          {countText}
                        </text>
                      </g>
                    </g>
                  )
                })}
              </g>

              {/* Central Signal Exchange Hub (shown in single-initiator flow mode) */}
              {layout.exchangeBus && (
                <g
                  className="soha-comm-bus"
                  transform={`translate(${layout.exchangeBus.x}, ${layout.exchangeBus.y})`}
                >
                  <rect
                    x={-42}
                    y={-layout.exchangeBus.h / 2}
                    width={84}
                    height={layout.exchangeBus.h}
                    rx={12}
                    className="soha-comm-bus__body"
                  />
                  <line
                    x1={-24}
                    y1={-layout.exchangeBus.h / 2 + 24}
                    x2={24}
                    y2={-layout.exchangeBus.h / 2 + 24}
                    className="soha-comm-bus__rule"
                  />
                  <text
                    y={-layout.exchangeBus.h / 2 + 15}
                    textAnchor="middle"
                    className="soha-comm-bus__tag"
                  >
                    ROUTER
                  </text>
                  <text y={-4} textAnchor="middle" className="soha-comm-bus__title">
                    {text('通信转换', 'Exchange')}
                  </text>
                  <text y={16} textAnchor="middle" className="soha-comm-bus__meta">
                    {text(
                      `${layout.exchangeBus.channels} 路 · ${layout.exchangeBus.totalVisits} 次`,
                      `${layout.exchangeBus.channels} ch · ${layout.exchangeBus.totalVisits}×`,
                    )}
                  </text>
                </g>
              )}

              {/* Communication Endpoint Nodes */}
              <g className="soha-comm-nodes">
                {layout.nodes.map((node) => {
                  const label = name(node.id)
                  const isSelected = node.id === selectedId
                  const isHovered = node.id === hoveredNodeId
                  const isDimmed = Boolean(activeNodeIds && !activeNodeIds.has(node.id))
                  const clickable = Boolean(onSelect)
                  const roleTag =
                    node.role === 'tx'
                      ? text('发起 TX', 'TX')
                      : node.role === 'rx'
                        ? text('接收 RX', 'RX')
                        : text('双向 HUB', 'HUB')
                  const statText =
                    node.role === 'tx'
                      ? text(`发起 ${node.outVisits} 次`, `Out ${node.outVisits}`)
                      : node.role === 'rx'
                        ? text(`接收 ${node.inVisits} 次`, `In ${node.inVisits}`)
                        : text(
                            `发 ${node.outVisits} · 收 ${node.inVisits}`,
                            `Out ${node.outVisits} · In ${node.inVisits}`,
                          )
                  const shortLabel = label.length > 10 ? `${label.slice(0, 9)}…` : label

                  return (
                    <g
                      key={node.id}
                      transform={`translate(${node.x - node.w / 2}, ${node.y - node.h / 2})`}
                      className={`soha-comm-node is-${node.role}${isSelected ? ' is-selected' : ''}${
                        isHovered ? ' is-hovered' : ''
                      }${isDimmed ? ' is-dimmed' : ''}${clickable ? ' is-clickable' : ''}`}
                      data-interactive="true"
                      role={clickable ? 'button' : undefined}
                      tabIndex={clickable ? 0 : undefined}
                      aria-label={label}
                      aria-pressed={clickable ? isSelected : undefined}
                      onMouseEnter={() => setHoveredNodeId(node.id)}
                      onMouseLeave={() => setHoveredNodeId(null)}
                      onClick={() => onSelect?.(node.id)}
                      onKeyDown={(e) => {
                        if (clickable && (e.key === 'Enter' || e.key === ' ')) {
                          e.preventDefault()
                          onSelect?.(node.id)
                        }
                      }}
                    >
                      <rect
                        x={0}
                        y={0}
                        width={node.w}
                        height={node.h}
                        rx={10}
                        className="soha-comm-node__card"
                      />
                      {/* Left RX terminal socket */}
                      {(node.role === 'rx' || node.role === 'hub') && (
                        <circle cx={0} cy={node.h / 2} r={4.2} className="soha-comm-node__port" />
                      )}
                      {/* Right TX terminal socket */}
                      {(node.role === 'tx' || node.role === 'hub') && (
                        <circle
                          cx={node.w}
                          cy={node.h / 2}
                          r={4.2}
                          className="soha-comm-node__port is-tx"
                        />
                      )}
                      {/* Active indicator dot */}
                      <circle cx={15} cy={18} r={3.5} className="soha-comm-node__dot" />
                      {/* Node title */}
                      <text x={25} y={22} className="soha-comm-node__name">
                        {shortLabel}
                      </text>
                      {/* Role chip + count */}
                      <text x={14} y={41} className="soha-comm-node__role">
                        {roleTag}
                      </text>
                      <text
                        x={node.w - 12}
                        y={41}
                        textAnchor="end"
                        className="soha-comm-node__stat"
                      >
                        {statText}
                      </text>
                      <title>{`${label} (${statText})`}</title>
                    </g>
                  )
                })}
              </g>
            </g>
          </svg>
        </div>

        {/* Floating glass HUD toolbar matching /space/office */}
        <div className="soha-assistant-hud" role="toolbar" aria-label={text('画布缩放控制', 'Canvas zoom controls')}>
          <button
            type="button"
            className="soha-assistant-hud__btn"
            aria-label={text('放大', 'Zoom in')}
            onClick={() => stepZoom(1.18)}
          >
            <PlusOutlined />
          </button>
          <button
            type="button"
            className="soha-assistant-hud__btn"
            aria-label={text('缩小', 'Zoom out')}
            onClick={() => stepZoom(0.84)}
          >
            <MinusOutlined />
          </button>
          <button
            type="button"
            className="soha-assistant-hud__btn"
            onClick={resetView}
          >
            <ReloadOutlined />
            <span>{text('重置视角', 'Reset view')}</span>
          </button>
        </div>
      </div>

      <div className="soha-assistant-graph-footer">
        <div className="soha-assistant-legend" aria-label={text('图例', 'Legend')}>
          <span data-tone="active">
            {text('通信信道（信号流向）', 'Signal channel (flow direction)')}
          </span>
          <span data-tone="rx">
            {text('TX 发起 · RX 接收', 'TX Initiator · RX Recipient')}
          </span>
        </div>
        <span>
          {text(
            '拖动画布平移 · 滚轮缩放 · 悬停高亮通信路径',
            'Drag to pan · Scroll to zoom · Hover to trace route',
          )}
        </span>
      </div>
    </>
  )
}
