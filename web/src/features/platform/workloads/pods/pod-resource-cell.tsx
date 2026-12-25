import { parseCpuValue, parseMemoryValue } from '@/features/platform/workloads-model'
import { Tooltip } from 'antd'
import { memo } from 'react'
import { useDeferredOverlay } from '@/components/use-deferred-overlay'
import type { Pod } from './types'
import './pod-resource-cell.css'

export function podResourceColumnWidth(resource: 'cpu' | 'memory', pods: readonly Pod[]) {
  return Math.max(112, podResourceMinimumWidth(resource, pods))
}

export function podResourceMinimumWidth(resource: 'cpu' | 'memory', pods: readonly Pod[]) {
  const characters = pods.reduce(
    (longest, pod) => Math.max(longest, formatPodResourceValue(resource, pod[resource]).length),
    6,
  )
  // Keep an 80px bar after the table applies 12px cell padding on each side.
  return Math.max(104, characters * 8 + 40)
}

function formatPodResourceValue(resource: 'cpu' | 'memory', value?: string) {
  const amount = getPodResourceAmount(resource, value)
  if (!Number.isFinite(amount) || amount < 0) return '—'
  if (resource === 'cpu') return `${Number((amount * 1000).toFixed(2))}m`
  const [unit, divisor] =
    amount >= 1024 ** 3
      ? ['Gi', 1024 ** 3]
      : amount >= 1024 ** 2
        ? ['Mi', 1024 ** 2]
        : amount >= 1024
          ? ['Ki', 1024]
          : ['B', 1]
  return `${Number((amount / Number(divisor)).toFixed(2))}${unit}`
}

export function getPodResourceAmount(resource: 'cpu' | 'memory', value?: string) {
  return resource === 'cpu' ? parseCpuValue(value) : parseMemoryValue(value)
}

export const PodResourceCell = memo(
  function PodResourceCell({
    pod: record,
    resource,
    localeCode,
  }: {
    pod: Pick<Pod, 'name' | 'cpu' | 'memory' | 'requests' | 'limits'>
    resource: 'cpu' | 'memory'
    localeCode: 'zh_CN' | 'en_US'
  }) {
    const { triggerRef, activated, open, setOpen, activate } =
      useDeferredOverlay<HTMLButtonElement>()
    const usageValue = resource === 'cpu' ? record.cpu : record.memory
    const requestValue = record.requests?.[resource]
    const limitValue = record.limits?.[resource]
    const usageAmount = getPodResourceAmount(resource, usageValue)
    const requestAmount = getPodResourceAmount(resource, requestValue)
    const limitAmount = getPodResourceAmount(resource, limitValue)
    const hasUsage = Number.isFinite(usageAmount) && usageAmount >= 0
    const hasRequest = Number.isFinite(requestAmount) && requestAmount >= 0
    const hasLimit = Number.isFinite(limitAmount) && limitAmount > 0
    const baselineAmount = hasLimit ? limitAmount : hasRequest ? requestAmount : 0
    const hasBaseline = baselineAmount > 0
    const percent =
      hasUsage && hasBaseline ? Math.min(100, (usageAmount / baselineAmount) * 100) : 0
    const label = resource === 'cpu' ? 'CPU' : localeCode === 'zh_CN' ? '内存' : 'Memory'
    const usageLabel = formatPodResourceValue(resource, usageValue)
    const unsetLabel = localeCode === 'zh_CN' ? '未设置' : 'Not set'
    const missingLabel = localeCode === 'zh_CN' ? '暂无指标' : 'No metrics'
    const requestLabel = hasRequest ? formatPodResourceValue(resource, requestValue) : unsetLabel
    const limitLabel = hasLimit ? formatPodResourceValue(resource, limitValue) : unsetLabel
    const usageText = localeCode === 'zh_CN' ? '使用' : 'Usage'
    const requestText = localeCode === 'zh_CN' ? '请求' : 'Request'
    const limitText = localeCode === 'zh_CN' ? '限制' : 'Limit'
    const tone =
      !hasUsage || !hasBaseline
        ? 'unknown'
        : hasLimit && usageAmount / limitAmount >= 0.9
          ? 'danger'
          : hasRequest && usageAmount > requestAmount
            ? 'warning'
            : 'success'
    const statusText =
      tone === 'danger'
        ? localeCode === 'zh_CN'
          ? '接近或达到限制'
          : 'Near or above limit'
        : tone === 'warning'
          ? localeCode === 'zh_CN'
            ? '超过请求'
            : 'Above request'
          : tone === 'success'
            ? localeCode === 'zh_CN'
              ? hasRequest
                ? '请求以内'
                : '低于限制的 90%'
              : hasRequest
                ? 'Within request'
                : 'Below 90% of limit'
            : ''
    const baselineText = hasLimit
      ? ''
      : hasBaseline
        ? localeCode === 'zh_CN'
          ? '以请求为比例基准'
          : 'Relative to request'
        : localeCode === 'zh_CN'
          ? '无比例基准'
          : 'No comparison baseline'
    const tooltipTitle = [
      label,
      `${usageText} ${hasUsage ? usageLabel : missingLabel}`,
      `${requestText} ${requestLabel}`,
      `${limitText} ${limitLabel}`,
      baselineText,
      statusText,
    ]
      .filter(Boolean)
      .join(' · ')
    const tooltipContent = (
      <div className="soha-pod-resource-tooltip">
        <div className="soha-pod-resource-tooltip__header">
          <strong>{label}</strong>
          <span className={`soha-pod-resource-tooltip__status is-${tone}`}>
            {statusText || (hasUsage ? baselineText : missingLabel)}
          </span>
        </div>
        <dl className="soha-pod-resource-tooltip__facts">
          <div className="is-usage">
            <dt>{localeCode === 'zh_CN' ? '实际用量' : 'Usage'}</dt>
            <dd>{hasUsage ? usageLabel : missingLabel}</dd>
          </div>
          <div>
            <dt>{requestText}</dt>
            <dd>{requestLabel}</dd>
          </div>
          <div>
            <dt>{limitText}</dt>
            <dd>{limitLabel}</dd>
          </div>
        </dl>
        <div className="soha-pod-resource-tooltip__basis">
          {baselineText || (localeCode === 'zh_CN' ? '以限额为比例基准' : 'Relative to limit')}
        </div>
      </div>
    )
    const rail = (
      <div className="soha-pod-resource-progress-wrap" aria-hidden>
        <span className="soha-pod-resource-progress-fill" style={{ width: `${percent}%` }} />
      </div>
    )

    const trigger = (
      <button
        ref={triggerRef}
        type="button"
        className={`soha-pod-resource-limit-cell is-${tone}`}
        aria-label={`${record.name} · ${tooltipTitle}`}
        onMouseEnter={activated ? undefined : activate}
        onFocus={activated ? undefined : activate}
        onClick={activated ? undefined : activate}
      >
        {rail}
        <span className="soha-pod-resource-value" aria-hidden>
          {usageLabel}
        </span>
      </button>
    )
    if (!activated) return trigger
    return (
      <Tooltip
        open={open}
        onOpenChange={setOpen}
        title={tooltipContent}
        placement="top"
        trigger={['hover', 'focus', 'click']}
        classNames={{
          root: 'soha-pod-resource-tooltip-popup',
          arrow: 'soha-pod-resource-tooltip-arrow',
        }}
        styles={{
          root: { width: 260, maxWidth: 'calc(100vw - 16px)' },
          container: { padding: 12 },
        }}
      >
        {trigger}
      </Tooltip>
    )
  },
  (previous, next) =>
    previous.resource === next.resource &&
    previous.localeCode === next.localeCode &&
    previous.pod.name === next.pod.name &&
    previous.pod[previous.resource] === next.pod[next.resource] &&
    previous.pod.requests?.[previous.resource] === next.pod.requests?.[next.resource] &&
    previous.pod.limits?.[previous.resource] === next.pod.limits?.[next.resource],
)
