import { describe, expect, it, vi } from 'vitest'
import { invalidateCreatedResourceQueries } from './mutations'

describe('resource creation invalidation', () => {
  it('refreshes only affected resource families and deduplicates namespaces', async () => {
    const invalidateQueries = vi.fn(async () => undefined)
    const queryClient = { invalidateQueries } as never
    await invalidateCreatedResourceQueries(queryClient, [
      {
        clusterId: 'c1',
        apiVersion: 'v1',
        kind: 'ConfigMap',
        name: 'a',
        namespace: 'minio',
        scopeMode: 'namespace',
      },
      {
        clusterId: 'c1',
        apiVersion: 'v1',
        kind: 'ConfigMap',
        name: 'b',
        namespace: 'ops',
        scopeMode: 'namespace',
      },
      {
        clusterId: 'c1',
        apiVersion: 'v1',
        kind: 'Service',
        name: 'api',
        namespace: 'ops',
        scopeMode: 'namespace',
      },
    ])

    expect(invalidateQueries).toHaveBeenCalledTimes(2)
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: ['platform', 'configuration', 'configmaps', 'list'],
    })
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: ['platform', 'network', 'services', 'list'],
    })
  })

  it('refreshes YAML-only targets and Namespace options after creation', async () => {
    const invalidateQueries = vi.fn(async () => undefined)
    await invalidateCreatedResourceQueries({ invalidateQueries } as never, [
      { clusterId: 'c1', apiVersion: 'v1', kind: 'Namespace', name: 'ops', scopeMode: 'cluster' },
      {
        clusterId: 'c1',
        apiVersion: 'gateway.networking.k8s.io/v1',
        kind: 'Gateway',
        name: 'public',
        namespace: 'ops',
        scopeMode: 'namespace',
      },
    ])

    expect(invalidateQueries).toHaveBeenCalledTimes(3)
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: ['platform', 'cluster-resources', 'namespaces', 'list'],
    })
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: ['platform', 'resource-creation', 'namespaces', 'c1'],
    })
    expect(invalidateQueries).toHaveBeenCalledWith({
      queryKey: ['platform', 'network', 'gateways', 'list'],
    })
  })
})
