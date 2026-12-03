import { QueryClient } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import { workloadFinOpsQueries } from './queries'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/services/api-client', () => ({ api: { get } }))

afterEach(() => {
  get.mockReset()
})

it('loads a scoped workload recommendation using GET and passes cancellation through', async () => {
  const client = new QueryClient()
  const target = { clusterId: 'cluster-b', name: 'app', namespace: 'production' }
  const data = { kind: 'statefulsets', namespace: 'production', name: 'app' }
  get.mockResolvedValue({ data })
  await expect(
    client.fetchQuery(workloadFinOpsQueries.detail('statefulsets', target, 9, true)),
  ).resolves.toBe(data)
  expect(get).toHaveBeenCalledExactlyOnceWith(
    '/clusters/cluster-b/workloads/statefulsets/app/finops?namespace=production',
    { signal: expect.any(AbortSignal) },
  )
  client.clear()
})

it('rejects a recommendation for a different resource', async () => {
  const client = new QueryClient()
  get.mockResolvedValue({ data: { kind: 'deployments', name: 'app', namespace: 'other' } })
  await expect(
    client.fetchQuery(
      workloadFinOpsQueries.detail(
        'deployments',
        { clusterId: 'cluster-a', name: 'app', namespace: 'apps' },
        9,
        true,
      ),
    ),
  ).rejects.toThrow('does not match the requested resource')
  client.clear()
})
