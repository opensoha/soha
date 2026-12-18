import { memo, useEffect, useMemo, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { useDeferredOverlay } from '@/components/use-deferred-overlay'
import { Popover, Progress, Tooltip, Typography } from 'antd'
import { MetadataTag } from '@/components/status-tag'
import { useI18n } from '@/i18n'
import { formatMetricValue } from '@/components/resource-metrics-format'
import { qualityLabels, reasonLabels } from '../node-metrics/model'
import type { NodeTaint } from './types'
import {
  NODE_LIST_METRIC_MINUTES,
  NODE_TREND_HEIGHT,
  NODE_TREND_WIDTH,
  nearestNodeTrendSample,
  nodeTrend,
  type nodeUsage,
} from './node-list-model'

const sampleTimeFormat = {
  zh: new Intl.DateTimeFormat('zh-CN', { timeStyle: 'medium' }),
  en: new Intl.DateTimeFormat('en-US', { timeStyle: 'medium' }),
}

export const NodeTaints = memo(function NodeTaints({
  taints,
  compact = false,
}: {
  taints?: NodeTaint[] | null
  compact?: boolean
}) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const { activated, open, setOpen, activate, activateOnHover, cancelHover, triggerRef } =
    useDeferredOverlay<HTMLButtonElement>()
  const hasTaints = Boolean(taints?.length)
  useEffect(() => {
    if (!hasTaints) setOpen(false)
  }, [hasTaints, setOpen])
  const closeOnEscape = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key !== 'Escape') return
    event.preventDefault()
    event.stopPropagation()
    setOpen(false)
    triggerRef.current?.focus()
  }
  if (taints == null)
    return <Typography.Text type="secondary">{zh ? '未提供' : 'Not reported'}</Typography.Text>
  if (!taints.length)
    return <Typography.Text type="secondary">{zh ? '无污点' : 'None'}</Typography.Text>
  const content = activated ? (
    <div className="soha-node-taint-details" onKeyDown={closeOnEscape}>
      {taints.map((t) => (
        <div key={`${t.key}:${t.effect}`}>
          <Typography.Text
            code
          >{`${t.key}${t.value ? `=${t.value}` : ''}:${t.effect}`}</Typography.Text>
        </div>
      ))}
    </div>
  ) : null
  const trigger = (
    <button
      ref={triggerRef}
      aria-expanded={open}
      onMouseEnter={activated ? undefined : activateOnHover}
      onMouseLeave={activated ? undefined : cancelHover}
      onClick={activated ? undefined : activate}
      onKeyDown={(event) => {
        closeOnEscape(event)
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault()
          if (activated) setOpen((current) => !current)
          else activate()
        }
      }}
      type="button"
      className="soha-node-taint-trigger"
      aria-label={zh ? '查看节点污点' : 'View node taints'}
    >
      <span className="soha-node-taints">
        {(compact ? taints.slice(0, 1) : taints).map((t) => (
          <MetadataTag
            key={`${t.key}:${t.effect}`}
            tone={t.effect === 'NoExecute' ? 'orange' : 'purple'}
            label={
              <span className="soha-node-taint-label">
                {t.key.split('/').pop()}
                {t.value ? `=${t.value}` : ''}
              </span>
            }
          />
        ))}
        {compact && taints.length > 1 && <MetadataTag label={`+${taints.length - 1}`} />}
      </span>
    </button>
  )
  if (!activated) return trigger
  return (
    <Popover
      open={open}
      onOpenChange={setOpen}
      trigger={['hover', 'click']}
      title={zh ? '节点污点' : 'Node taints'}
      content={content}
    >
      {trigger}
    </Popover>
  )
})
export const NodeUsageCell = memo(
  function NodeUsageCell({
    usage,
    kind,
    canRead = true,
    failed = false,
    loading = false,
    showTrend = false,
  }: {
    usage: ReturnType<typeof nodeUsage>
    kind: 'cpu' | 'memory' | 'tcp'
    canRead?: boolean
    failed?: boolean
    loading?: boolean
    showTrend?: boolean
  }) {
    const { localeCode, t } = useI18n()
    const { activated, open, setOpen, activate, activateOnHover, cancelHover, triggerRef } =
      useDeferredOverlay<HTMLSpanElement>()
    const zh = localeCode === 'zh_CN'
    const unit = kind === 'cpu' ? 'cores' : kind === 'memory' ? 'bytes' : 'count'
    const label = usage.value === null ? '—' : formatMetricValue(usage.value, unit)
    const metricName =
      kind === 'tcp'
        ? zh
          ? 'TCP 已建立连接数'
          : 'Established TCP connections'
        : kind === 'cpu'
          ? 'CPU'
          : zh
            ? '内存'
            : 'Memory'
    const sourceLabel = kind === 'tcp' ? metricName : zh ? '主机实际使用' : 'Host usage'
    const trend = useMemo(
      () => nodeTrend(showTrend ? usage.points : undefined),
      [showTrend, usage.points],
    )
    const [sampleIndex, setSampleIndex] = useState<number | null>(null)
    const lastIndex = trend.samples.length - 1
    const currentIndex = Math.min(sampleIndex ?? lastIndex, lastIndex)
    const sample = trend.hasValues ? trend.samples[currentIndex] : undefined
    const sampleTime = sample
      ? sampleTimeFormat[zh ? 'zh' : 'en'].format(new Date(sample.timestamp))
      : undefined
    const sampleValue =
      sample?.value == null ? (zh ? '无采样' : 'No sample') : formatMetricValue(sample.value, unit)
    const trendLabel = zh
      ? `最近 ${NODE_LIST_METRIC_MINUTES} 分钟趋势`
      : `Last ${NODE_LIST_METRIC_MINUTES} minutes`
    const reason = !canRead
      ? zh
        ? '无监控查看权限'
        : 'Monitoring permission required'
      : failed
        ? zh
          ? '监控读取失败'
          : 'Monitoring read failed'
        : loading
          ? zh
            ? '正在读取节点指标'
            : 'Loading node metrics'
          : t(`nodeMetrics.quality.${usage.quality}`, qualityLabels[usage.quality] || usage.quality)
    const detail =
      usage.value === null
        ? reason
        : `${sourceLabel} ${label}${usage.total != null ? ` / ${formatMetricValue(usage.total, unit)}` : ''}${usage.percent != null ? ` · ${usage.percent.toFixed(1)}%${kind === 'cpu' ? (zh ? ' · 基准：节点 CPU 容量快照' : ' · Basis: Node CPU capacity snapshot') : ''}` : ''}`
    const closeTooltip = () => {
      setOpen(false)
      setSampleIndex(null)
    }
    const inspectPoint = (event: PointerEvent<SVGSVGElement>) => {
      const { left, width } = event.currentTarget.getBoundingClientRect()
      if (!width) return
      const x = ((event.clientX - left) / width) * NODE_TREND_WIDTH
      const nextIndex = nearestNodeTrendSample(trend.samples, x)
      if (nextIndex !== sampleIndex) setSampleIndex(nextIndex)
      if (!open) activate()
    }
    const onKeyDown = (event: KeyboardEvent<HTMLSpanElement>) => {
      if (event.key === 'Escape' && open) {
        event.preventDefault()
        event.stopPropagation()
        closeTooltip()
        return
      }
      if (!trend.hasValues) return
      const nextIndex = {
        ArrowLeft: currentIndex - 1,
        ArrowRight: currentIndex + 1,
        ArrowDown: currentIndex - 1,
        ArrowUp: currentIndex + 1,
        Home: 0,
        End: lastIndex,
      }[event.key]
      if (nextIndex === undefined) return
      event.preventDefault()
      setSampleIndex(Math.max(0, Math.min(lastIndex, nextIndex)))
      if (!open) activate()
    }
    const trigger = (
      <span
        ref={triggerRef}
        onMouseEnter={activated ? undefined : activateOnHover}
        onMouseLeave={activated ? undefined : cancelHover}
        onFocus={activated ? undefined : activate}
        onKeyDown={onKeyDown}
        className={showTrend ? 'soha-node-usage soha-node-usage-trend' : 'soha-node-usage'}
        data-metric={kind}
        tabIndex={0}
        role={sample ? 'slider' : undefined}
        aria-label={
          sample
            ? `${metricName} · ${trendLabel}`
            : kind === 'tcp' && usage.value !== null
              ? detail
              : `${metricName} ${detail}`
        }
        aria-valuemin={sample ? 1 : undefined}
        aria-valuemax={sample ? trend.samples.length : undefined}
        aria-valuenow={sample ? currentIndex + 1 : undefined}
        aria-valuetext={sample ? `${sampleTime} · ${sampleValue}` : undefined}
      >
        {showTrend ? (
          trend.hasValues && (
            <svg
              className="soha-node-trend"
              viewBox={`0 0 ${NODE_TREND_WIDTH} ${NODE_TREND_HEIGHT}`}
              preserveAspectRatio="none"
              aria-hidden="true"
              onPointerMove={inspectPoint}
              onPointerDown={inspectPoint}
            >
              <path
                d={trend.path}
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
                vectorEffect="non-scaling-stroke"
              />
              {trend.isolated.map((point) => (
                <circle key={point.timestamp} cx={point.x} cy={point.y} r="2" fill="currentColor" />
              ))}
              {open && sample && (
                <>
                  <line
                    className="soha-node-trend-cursor"
                    x1={sample.x}
                    x2={sample.x}
                    y1={0}
                    y2={NODE_TREND_HEIGHT}
                    vectorEffect="non-scaling-stroke"
                  />
                  {sample.value !== null && (
                    <circle
                      className="soha-node-trend-point"
                      cx={sample.x}
                      cy={sample.y}
                      r="2.5"
                      fill="currentColor"
                    />
                  )}
                </>
              )}
            </svg>
          )
        ) : usage.percent === null ? (
          <span className="soha-node-usage-rail" aria-hidden="true" />
        ) : (
          <Progress
            percent={Math.min(100, Math.max(0, usage.percent ?? 0))}
            showInfo={false}
            styles={{ rail: { background: 'var(--soha-fill-medium)' }, track: { opacity: 0.28 } }}
            strokeColor={
              usage.percent != null && usage.percent >= 85
                ? 'var(--soha-warning)'
                : 'var(--soha-primary)'
            }
            size={{ height: 20 }}
          />
        )}
        <span>{label}</span>
      </span>
    )
    if (!activated) return trigger
    return (
      <Tooltip
        open={open}
        onOpenChange={(next) => (next ? setOpen(true) : closeTooltip())}
        trigger={['hover', 'focus']}
        title={
          <>
            <div>
              {sample ? (
                <>
                  <time dateTime={sample.timestamp}>{sampleTime}</time> · {sampleValue}
                </>
              ) : (
                detail
              )}
            </div>
            {trend.hasValues && <div>Prometheus · {trendLabel}</div>}
            {usage.reason && (
              <div>
                {t(
                  `nodeMetrics.reason.${usage.reason}`,
                  reasonLabels[usage.reason] || usage.reason,
                )}
              </div>
            )}
            {!sample && usage.sampledAt && (
              <div>
                {zh ? '采样' : 'Sample'} {new Date(usage.sampledAt).toLocaleTimeString()}
              </div>
            )}
          </>
        }
      >
        {trigger}
      </Tooltip>
    )
  },
  (previous, next) =>
    previous.kind === next.kind &&
    previous.canRead === next.canRead &&
    previous.failed === next.failed &&
    previous.loading === next.loading &&
    previous.showTrend === next.showTrend &&
    previous.usage.points === next.usage.points &&
    (['value', 'quality', 'reason', 'sampledAt', 'total', 'percent'] as const).every((field) =>
      Object.is(previous.usage[field], next.usage[field]),
    ),
)
