import { useMemo, useState, type KeyboardEvent } from 'react'
import { Button, Select, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementState } from '@/components/management-list'
import { releaseBoardQualitySignal } from '../delivery-status'
import type { ReleaseBoardEntry } from '../domain-types'

const { Text } = Typography

const STATUS_COLORS: Record<string, string> = {
  red: 'var(--soha-red)',
  gold: 'var(--soha-amber)',
  orange: 'var(--soha-amber)',
  blue: 'var(--soha-link)',
  green: 'var(--soha-green)',
}

export interface DeliveryStreamViewProps {
  board: ReleaseBoardEntry[]
  canViewBoard: boolean
  onInspectBoardEntry: (entry: ReleaseBoardEntry) => void
}

function environmentKeyOf(entry: ReleaseBoardEntry): string {
  return entry.environmentKey || entry.environmentId
}

function environmentLabelOf(entry: ReleaseBoardEntry): string {
  return entry.environmentName || entry.environmentKey || entry.environmentId
}

function streamEntryForBinding(entry: ReleaseBoardEntry): ReleaseBoardEntry {
  const bindingId = entry.applicationEnvironmentId
  // The board can fall back to application-wide records that don't describe this environment.
  return {
    ...entry,
    latestBuild:
      entry.latestBuild?.metadata?.applicationEnvironmentId === bindingId
        ? entry.latestBuild
        : undefined,
    latestBundle:
      entry.latestBundle?.applicationEnvironmentId === bindingId ? entry.latestBundle : undefined,
    latestExecutionTask:
      entry.latestExecutionTask?.applicationEnvironmentId === bindingId
        ? entry.latestExecutionTask
        : undefined,
  }
}

export function DeliveryStreamView({
  board,
  canViewBoard,
  onInspectBoardEntry,
}: DeliveryStreamViewProps) {
  const [selectedEnv, setSelectedEnv] = useState<string>('all')

  const envOptions = useMemo(() => {
    const seen = new Map<string, string>()
    for (const entry of board) {
      const key = environmentKeyOf(entry)
      if (!seen.has(key)) {
        seen.set(key, environmentLabelOf(entry))
      }
    }
    return [
      { value: 'all', label: '全部环境' },
      ...[...seen.entries()].map(([value, label]) => ({ value, label })),
    ]
  }, [board])

  const effectiveEnv =
    selectedEnv === 'all' || envOptions.some((option) => option.value === selectedEnv)
      ? selectedEnv
      : 'all'

  const filtered = useMemo(() => {
    const rows =
      effectiveEnv === 'all'
        ? board
        : board.filter((entry) => environmentKeyOf(entry) === effectiveEnv)
    return rows.map((row) => {
      const entry = streamEntryForBinding(row)
      const signal = releaseBoardQualitySignal(entry)
      return {
        entry,
        signal,
        color: STATUS_COLORS[signal.color] ?? 'var(--soha-muted)',
      }
    })
  }, [board, effectiveEnv])

  const blockedFirst = filtered.find(({ signal }) => signal.value === 'blocked')?.entry

  if (!canViewBoard) {
    return <ManagementState compact kind="no-permission" title="无发布看板查看权限" />
  }

  const handleNodeKeyDown = (event: KeyboardEvent<SVGGElement>, entry: ReleaseBoardEntry) => {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      onInspectBoardEntry(entry)
    }
  }

  const visibleNodes = filtered.slice(0, 16)
  const legend = [...new Map(visibleNodes.map((node) => [node.signal.value, node])).values()]
  const rowStep = 56
  const topOffset = 46
  const svgHeight = Math.max(240, topOffset + Math.max(1, visibleNodes.length - 1) * rowStep + 46)
  const anchorY = svgHeight / 2

  return (
    <div className="soha-delivery-stream">
      <div className="soha-delivery-stream__bar">
        <div className="soha-delivery-stream__controls">
          <span className="soha-delivery-stream__legend-title">
            <span className="soha-delivery-stream__dot" aria-hidden="true" />
            <Text strong>实时流线拓扑</Text>
          </span>
          <Select
            aria-label="流线环境筛选"
            value={effectiveEnv}
            onChange={setSelectedEnv}
            options={envOptions}
            style={{ minWidth: 160 }}
          />
          {legend.length > 0 && (
            <span className="soha-delivery-stream__legend" aria-label="节点状态图例">
              {legend.map(({ signal, color }) => (
                <span key={signal.value} className="soha-delivery-stream__legend-item">
                  <i style={{ background: color }} aria-hidden="true" />
                  <span>{signal.label}</span>
                </span>
              ))}
            </span>
          )}
        </div>
        {blockedFirst ? (
          <Button
            danger
            icon={<AnimatedIcon name="alert-triangle" />}
            onClick={() => onInspectBoardEntry(blockedFirst)}
          >
            定位异常节点
          </Button>
        ) : null}
      </div>

      {!visibleNodes.length ? (
        <ManagementState compact kind="empty" title="当前环境下暂无可展示的交付流线" />
      ) : (
        <div className="soha-delivery-stream__canvas">
          <svg
            viewBox={`0 0 760 ${svgHeight}`}
            width="100%"
            height={svgHeight}
            role="img"
            aria-label="持续交付应用与环境流线拓扑图"
          >
            <circle cx="68" cy={anchorY} r="8" fill="var(--soha-link)" />
            <text
              x="68"
              y={anchorY + 26}
              textAnchor="middle"
              fontSize="12"
              fill="var(--soha-muted)"
            >
              代码源 / 制品
            </text>
            <circle cx="692" cy={anchorY} r="8" fill="var(--soha-green)" />
            <text
              x="692"
              y={anchorY + 26}
              textAnchor="middle"
              fontSize="12"
              fill="var(--soha-muted)"
            >
              集群交付
            </text>
            {visibleNodes.map(({ entry, signal, color }, index) => {
              const y = topOffset + index * rowStep
              const envText = environmentLabelOf(entry)
              const label = `${entry.applicationName} · ${envText}`
              const truncated = label.length > 22 ? `${label.slice(0, 21)}…` : label
              return (
                <g
                  key={entry.applicationEnvironmentId}
                  className="soha-delivery-stream__node-group"
                  role="button"
                  tabIndex={0}
                  aria-label={`${label}，状态 ${signal.label}`}
                  onClick={() => onInspectBoardEntry(entry)}
                  onKeyDown={(event) => handleNodeKeyDown(event, entry)}
                >
                  <path
                    d={`M 76 ${anchorY} C 176 ${anchorY}, 194 ${y}, 258 ${y}`}
                    fill="none"
                    stroke={color}
                    strokeWidth="1.6"
                    strokeOpacity="0.72"
                  />
                  <path
                    d={`M 502 ${y} C 568 ${y}, 586 ${anchorY}, 684 ${anchorY}`}
                    fill="none"
                    stroke={color}
                    strokeWidth="1.6"
                    strokeDasharray={signal.value === 'blocked' ? '5 4' : undefined}
                  />
                  <rect
                    x="258"
                    y={y - 18}
                    width="244"
                    height="36"
                    rx="8"
                    fill="var(--soha-paper)"
                    stroke={color}
                    strokeWidth="1.25"
                  />
                  <text x="272" y={y + 4} fontSize="12" fontWeight="600" fill="var(--soha-ink)">
                    {truncated}
                  </text>
                  <text
                    x="490"
                    y={y + 4}
                    textAnchor="end"
                    fontSize="12"
                    fontWeight="500"
                    fill={color}
                  >
                    {signal.label}
                  </text>
                </g>
              )
            })}
          </svg>
          {filtered.length > visibleNodes.length ? (
            <div className="soha-delivery-stream__footnote">
              当前仅展示前 {visibleNodes.length} 个环境链路，完整列表请前往发布看板筛选。
            </div>
          ) : null}
        </div>
      )}
    </div>
  )
}

export default DeliveryStreamView
