import { describe, it, expect } from 'vitest'
import {
  conditionHealthy,
  filterNodes,
  indexNodeMetrics,
  nearestNodeTrendSample,
  nodeTrend,
  nodeUsage,
} from './node-list-model'
import type { ClusterNode } from './types'
import type { MonitoringView } from '../node-metrics/types'
const nodes: ClusterNode[] = [
  {
    name: 'worker-a',
    uid: 'worker-a-uid',
    status: 'Ready',
    unschedulable: true,
    roles: ['worker'],
    internalIp: '10.0.0.1',
    labels: { pool: 'gpu' },
    taints: [{ key: 'dedicated', value: 'build', effect: 'NoSchedule' }],
    podCount: 0,
    ageSeconds: 0,
  },
  {
    name: 'master',
    status: 'Unknown',
    unschedulable: false,
    roles: ['control-plane'],
    podCount: 0,
    ageSeconds: 1,
  },
]
describe('node list semantics', () => {
  it('searches names, IP, roles, labels and taints with all terms', () => {
    for (const term of ['worker-a', '10.0.0.1', 'pool=gpu', 'dedicated=build', 'WORKER GPU'])
      expect(filterNodes(nodes, term, '', '', '').map((n) => n.name)).toEqual(['worker-a'])
    expect(filterNodes(nodes, 'worker master', '', '', '')).toEqual([])
  })
  it('keeps Ready and scheduling independent', () => {
    expect(filterNodes(nodes, '', 'ready', 'cordoned', 'worker')).toEqual([nodes[0]])
    expect(filterNodes(nodes, '', 'not-ready', 'schedulable', '')).toEqual([nodes[1]])
  })
  it('treats pressure False as healthy and Ready False as unhealthy', () => {
    expect(conditionHealthy({ type: 'DiskPressure', status: 'False' })).toBe(true)
    expect(conditionHealthy({ type: 'DiskPressure', status: 'True' })).toBe(false)
    expect(conditionHealthy({ type: 'Ready', status: 'False' })).toBe(false)
    expect(conditionHealthy({ type: 'Ready', status: 'Unknown' })).toBeUndefined()
  })
  it('never fabricates zero or accepts wrong-cluster, stale, partial metrics', () => {
    const worker = nodes[0]
    const nodeRef = { clusterId: 'c', kind: 'Node', name: worker.name, uid: worker.uid }
    const data = {
      clusterId: 'c',
      nodes: [],
      panels: [
        {
          key: 'host.cpu.used',
          quality: 'valid',
          series: [{ nodeRef, metricKey: 'host.cpu.used', quality: 'valid', latest: 0 }],
        },
      ],
    } as unknown as MonitoringView
    const metrics = indexNodeMetrics(data, 'c')
    expect(nodeUsage(metrics, worker, 'cpu').value).toBe(0)
    expect(nodeUsage(indexNodeMetrics(data, 'other'), worker, 'cpu').value).toBeNull()
    expect(nodeUsage(metrics, { ...worker, uid: 'recreated-node' }, 'cpu').value).toBeNull()
    expect(nodeUsage(metrics, { ...worker, uid: undefined }, 'cpu').value).toBeNull()
    for (const quality of ['partial', 'stale']) {
      data.panels[0].series[0].quality = quality as 'partial' | 'stale'
      expect(nodeUsage(metrics, worker, 'cpu').value).toBeNull()
    }
    expect(nodeUsage(indexNodeMetrics(undefined, 'c'), worker, 'memory').value).toBeNull()
  })

  it('plots samples along the time axis and keeps gaps selectable', () => {
    const points = [0, 5, null, 7, 10].map((value, index) => ({
      timestamp: `2026-11-17T01:0${[0, 1, 4, 5, 6][index]}:00Z`,
      value,
    }))
    const trend = nodeTrend(points)
    expect(trend.path).toBe('M2.00 18.00L22.67 10.00M105.33 6.80L126.00 2.00')
    expect(trend.samples[nearestNodeTrendSample(trend.samples, 67)].value).toBeNull()
    expect(trend.samples[nearestNodeTrendSample(trend.samples, 14)].value).toBe(5)
    expect(nodeTrend(points.slice(1, 4)).isolated.map((point) => point.value)).toEqual([5, 7])
    expect(nodeTrend(points.slice(0, 1)).isolated[0].value).toBe(0)
    expect(nodeTrend(points.slice(2, 3)).hasValues).toBe(false)
    expect(nodeTrend(points.map((point) => ({ ...point, value: 0 }))).path).toContain('M2.00 10.00')
  })
})
