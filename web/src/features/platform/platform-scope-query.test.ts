import { describe, expect, it } from 'vitest'
import { buildClusterListPath, buildClusterScopedPath } from './platform-scope-query'

describe('buildClusterScopedPath', () => {
  it('omits a missing or blank namespace from an item request', () => {
    const path = 'workloads/pods/web/detail'
    expect(buildClusterScopedPath('cluster-a', path)).toBe('/clusters/cluster-a/workloads/pods/web/detail')
    expect(buildClusterScopedPath('cluster-a', path, '')).toBe('/clusters/cluster-a/workloads/pods/web/detail')
    expect(buildClusterScopedPath('cluster-a', path, '   ')).toBe('/clusters/cluster-a/workloads/pods/web/detail')
  })

  it('includes namespace when a concrete namespace is selected', () => {
    expect(buildClusterScopedPath('cluster-a', 'workloads/pods/web/detail', 'kube-system')).toBe(
      '/clusters/cluster-a/workloads/pods/web/detail?namespace=kube-system',
    )
  })

  it('merges extra query params with the namespace filter', () => {
    expect(buildClusterListPath('cluster-a', 'events', 'prod,staging', { limit: 200, source: ' live ' })).toBe(
      '/clusters/cluster-a/events?namespaces=prod%2Cstaging&limit=200&source=live',
    )
  })

  it('skips blank extra query params', () => {
    expect(buildClusterListPath('cluster-a', 'events', null, { limit: 200, source: '   ', empty: '' })).toBe(
      '/clusters/cluster-a/events?limit=200',
    )
  })
})
