import type { ClusterNode, NodeCondition } from './types'
import type {
  MonitoringNode,
  MonitoringPanel,
  MonitoringSeries,
  MonitoringView,
} from '../node-metrics/types'
import { monitoringRatio } from '../node-metrics/model'

export const NODE_LIST_METRIC_MINUTES = 15

export function nodeReady(status: string) {
  return ['ready', 'true'].includes(status.toLowerCase())
}
export function conditionHealthy(condition: NodeCondition): boolean | undefined {
  if (!['True', 'False'].includes(condition.status)) return undefined
  if (condition.type === 'Ready') return condition.status === 'True'
  if (
    ['MemoryPressure', 'DiskPressure', 'PIDPressure', 'NetworkUnavailable'].includes(condition.type)
  )
    return condition.status === 'False'
  return undefined
}
export function filterNodes(
  nodes: ClusterNode[],
  keyword: string,
  ready: string,
  scheduling: string,
  role: string,
) {
  const terms = keyword.trim().toLowerCase().split(/\s+/).filter(Boolean)
  return nodes.filter((node) => {
    const text = [
      node.name,
      node.internalIp,
      ...(node.roles ?? []),
      ...Object.entries(node.labels ?? {}).map(([k, v]) => `${k}=${v}`),
      ...(node.taints ?? []).map((t) => `${t.key}=${t.value ?? ''}:${t.effect}`),
    ]
      .join(' ')
      .toLowerCase()
    return (
      terms.every((term) => text.includes(term)) &&
      (!ready || (ready === 'ready' ? nodeReady(node.status) : !nodeReady(node.status))) &&
      (!scheduling || node.unschedulable === (scheduling === 'cordoned')) &&
      (!role || (node.roles ?? []).includes(role))
    )
  })
}
type NodeIdentity = Pick<ClusterNode, 'name' | 'uid'>

function indexByNode<T extends { nodeRef: MonitoringNode['nodeRef'] }>(
  rows: T[],
  clusterId: string,
) {
  const indexed = new Map<string, T>()
  for (const row of rows) {
    const { nodeRef } = row
    if (
      nodeRef.clusterId === clusterId &&
      nodeRef.kind === 'Node' &&
      !nodeRef.namespace &&
      nodeRef.uid
    )
      indexed.set(nodeRef.uid, row)
  }
  return (node: NodeIdentity) => {
    const match = node.uid ? indexed.get(node.uid) : undefined
    return match?.nodeRef.name === node.name ? match : undefined
  }
}

export function indexNodeMetrics(data: MonitoringView | undefined, clusterId: string | null) {
  const panels = new Map<
    string,
    { panel: MonitoringPanel; find: (node: NodeIdentity) => MonitoringSeries | undefined }
  >()
  const verified = data?.clusterId === clusterId ? data : undefined
  if (verified) {
    for (const panel of verified.panels) {
      panels.set(panel.key, {
        panel,
        find: indexByNode(
          panel.series.filter((series) => series.metricKey === panel.key),
          verified.clusterId,
        ),
      })
    }
  }
  return {
    snapshot: indexByNode(verified?.nodes ?? [], clusterId ?? ''),
    panel: (key: string) => panels.get(key)?.panel,
    series: (node: NodeIdentity, key: string) => panels.get(key)?.find(node),
  }
}

export type NodeMetrics = ReturnType<typeof indexNodeMetrics>

export function nodeMetric(metrics: NodeMetrics, node: NodeIdentity, key: string) {
  const panel = metrics.panel(key)
  const series = metrics.series(node, key)
  const value = series?.latest
  const isSample = value != null && Number.isFinite(value) && value >= 0
  const reportedQuality = series?.quality ?? panel?.quality ?? 'empty'
  const quality = reportedQuality === 'valid' && !isSample ? 'empty' : reportedQuality
  return {
    value: quality === 'valid' && isSample ? value : null,
    quality,
    reason: series?.reasonCode ?? panel?.reasonCode,
    sampledAt: series?.sampledAt,
    points:
      quality === 'valid' || (quality === 'partial' && series?.reasonCode === 'sample_gaps')
        ? series?.points
        : undefined,
  }
}

export function nodeMetricTotal(
  metric: ReturnType<typeof nodeMetric>,
  denominator: ReturnType<typeof nodeMetric>,
) {
  const timestamp = Date.parse(metric.sampledAt ?? '')
  return Number.isFinite(timestamp) && timestamp === Date.parse(denominator.sampledAt ?? '')
    ? denominator.value
    : null
}

export function nodeUsage(
  metrics: NodeMetrics,
  node: NodeIdentity,
  kind: 'cpu' | 'memory' | 'tcp',
) {
  const metric = nodeMetric(metrics, node, kind === 'tcp' ? 'tcp.established' : `host.${kind}.used`)
  const snapshot = metrics.snapshot(node)
  const total =
    kind === 'cpu'
      ? snapshot?.quality === 'valid'
        ? snapshot.capacity.cpuCores
        : null
      : kind === 'memory'
        ? nodeMetricTotal(metric, nodeMetric(metrics, node, 'host.memory.total'))
        : null
  return { ...metric, total, percent: monitoringRatio(metric.value, total) }
}

export const NODE_TREND_WIDTH = 128
export const NODE_TREND_HEIGHT = 20
const trendInset = 2

export function nodeTrend(points: MonitoringSeries['points'] | undefined) {
  const observations = (points ?? [])
    .map(({ timestamp, value }) => ({
      timestamp,
      time: Date.parse(timestamp),
      value: value !== null && Number.isFinite(value) && value >= 0 ? value : null,
    }))
    .filter(({ time }) => Number.isFinite(time))
  const start = observations[0]?.time ?? 0
  const duration = (observations.at(-1)?.time ?? 0) - start
  const values = observations.flatMap(({ value }) => (value === null ? [] : [value]))
  const min = Math.min(...values)
  const max = Math.max(...values)
  const samples = observations.map(({ time, timestamp, value }) => ({
    timestamp,
    value,
    x:
      duration > 0
        ? trendInset + ((time - start) / duration) * (NODE_TREND_WIDTH - 2 * trendInset)
        : NODE_TREND_WIDTH / 2,
    y:
      value === null || max === min
        ? NODE_TREND_HEIGHT / 2
        : NODE_TREND_HEIGHT -
          trendInset -
          ((value - min) / (max - min)) * (NODE_TREND_HEIGHT - 2 * trendInset),
  }))
  const path: string[] = []
  const isolated = samples.filter((sample, index) => {
    if (sample.value === null) return false
    const previous = samples[index - 1]
    const next = samples[index + 1]
    const continues = previous && previous.value !== null
    if (!continues && (!next || next.value === null)) return true
    path.push(`${continues ? 'L' : 'M'}${sample.x.toFixed(2)} ${sample.y.toFixed(2)}`)
    return false
  })
  return { samples, path: path.join(''), isolated, hasValues: values.length > 0 }
}

export function nearestNodeTrendSample(
  samples: ReturnType<typeof nodeTrend>['samples'],
  x: number,
) {
  let closest = 0
  for (let index = 1; index < samples.length; index++) {
    if (Math.abs(samples[index].x - x) < Math.abs(samples[closest].x - x)) closest = index
  }
  return closest
}
