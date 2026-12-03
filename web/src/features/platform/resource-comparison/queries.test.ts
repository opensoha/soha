import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import { ApiError } from '@/services/api-error'
import { toScopeKey } from '@/types'
import { comparisonQueries } from './queries'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/services/api-client', () => ({ api: { get } }))

afterEach(() => {
  get.mockReset()
})

function deployment(namespace: string, replicas: number) {
  return {
    data: {
      kind: 'Deployment',
      name: 'app',
      namespace,
      content: `kind: Deployment\nmetadata: { name: app, namespace: ${namespace} }\nspec: { replicas: ${replicas} }`,
    },
  }
}

it.each([401, 403])(
  'isolates the two GETs and erases a formerly readable side on %d',
  async (status) => {
    const client = new QueryClient()
    const left = comparisonQueries.manifest(
      'deployments',
      toScopeKey('production', 'apps'),
      'app',
      ['left', 1, 2, 0],
      true,
    )
    const right = comparisonQueries.manifest(
      'deployments',
      toScopeKey('staging', 'qa'),
      'app',
      ['right', 1, 2, 0],
      true,
    )
    const denial = new ApiError(status, 'Denied')
    get.mockImplementation((path: string) =>
      path.includes('/production/') ? deployment('apps', 3) : deployment('qa', 1),
    )

    await Promise.all([client.fetchQuery(left), client.fetchQuery(right)])
    expect(get.mock.calls.map(([path]) => path)).toEqual([
      '/clusters/production/workloads/deployments/app/yaml?namespace=apps',
      '/clusters/staging/workloads/deployments/app/yaml?namespace=qa',
    ])
    expect(client.getQueryData(left.queryKey)?.content).toContain('replicas: 3')
    expect(client.getQueryData(right.queryKey)?.content).toContain('replicas: 1')

    get.mockRejectedValueOnce(denial)
    const observer = new QueryObserver(client, right)
    const result = await observer.refetch()
    expect(result.error).toBe(denial)
    expect(result.data).toBeUndefined()
    expect(client.getQueryData(right.queryKey)).toBeUndefined()
    expect(client.getQueryData(left.queryKey)?.content).toContain('replicas: 3')
    client.clear()
  },
)

it('reads ConfigMap YAML from the existing scoped ConfigMap endpoint', async () => {
  const client = new QueryClient()
  get.mockResolvedValue({
    data: {
      kind: 'ConfigMap',
      name: 'settings',
      namespace: 'apps',
      content:
        'kind: ConfigMap\nmetadata: { name: settings, namespace: apps }\ndata: { mode: compare }',
    },
  })
  const result = await client.fetchQuery(
    comparisonQueries.manifest(
      'configmaps',
      toScopeKey('cluster', 'apps'),
      'settings',
      ['left', 1, 2, 0],
      true,
    ),
  )
  expect(get.mock.calls.map(([path]) => path)).toEqual([
    '/clusters/cluster/configuration/configmaps/settings/yaml?namespace=apps',
  ])
  expect(result.content).toContain('mode: compare')
  client.clear()
})
