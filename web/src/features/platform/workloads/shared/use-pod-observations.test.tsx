/** @vitest-environment jsdom */
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { Pod } from '@/types'
import { matchSessionPods, mergePodObservations, usePodObservations } from './use-pod-observations'
import { workloadKeys } from './keys'

const state = vi.hoisted(() => ({ permissions: ['platform.pods.view'], read: vi.fn() }))
vi.mock('@/features/auth', async (original) => ({
  ...(await original<typeof import('@/features/auth')>()),
  usePermissionSnapshot: () => ({ data: { data: { permissionKeys: state.permissions } } }),
}))
vi.mock('../pods/api', () => ({ listPods: (...args: unknown[]) => state.read(...args) }))

let client: QueryClient
let root: ReturnType<typeof createRoot>
let container: HTMLDivElement
let result: ReturnType<typeof usePodObservations>
const scope = { clusterId: 'cluster-a', namespace: 'apps' }
function Probe({ active = true }: { active?: boolean }) {
  result = usePodObservations(scope, [pod('api', 'apps', 'api-uid')], active)
  return null
}
async function render(active = true) {
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <Probe active={active} />
      </QueryClientProvider>,
    )
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
}
beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  state.permissions = ['platform.pods.view']
  state.read.mockReset().mockResolvedValue([observedApi])
  client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})
afterEach(async () => {
  await act(async () => root.unmount())
  client.clear()
  container.remove()
  vi.unstubAllGlobals()
})

const pod = (name: string, namespace = 'apps', uid?: string): Pod => ({
  name,
  namespace,
  uid,
  phase: 'Running',
  readyContainers: '1/1',
  restarts: 0,
  ageSeconds: 60,
})
const observedApi = {
  ...pod('api', 'apps', 'api-uid'),
  cpu: '125m',
  allowedActions: ['view', 'logs'],
}
it('keeps controller membership and order while joining observations by namespace and name', () => {
  const members = [pod('worker'), pod('api')]
  const result = mergePodObservations(members, [
    { ...pod('api', 'other'), cpu: '999m' },
    { ...pod('api'), cpu: '125m', memory: '128Mi' },
    { ...pod('unrelated'), cpu: '2' },
  ])
  expect(result.map((item) => item.name)).toEqual(['worker', 'api'])
  expect(result[0]).toBe(members[0])
  expect(result[1].cpu).toBe('125m')
  expect(result[1].memory).toBe('128Mi')
  expect(members[1].cpu).toBeUndefined()
})
it('uses actual container observations and authoritative row permissions without inferring missing actions', () => {
  const result = mergePodObservations(
    [{ ...pod('api'), allowedActions: ['logs'] }],
    [
      {
        ...pod('api'),
        containerStatuses: [
          { name: 'init', kind: 'init', ready: false, state: 'terminated', exitCode: 0 },
          { name: 'app', kind: 'container', ready: true, state: 'running' },
        ],
      },
    ],
  )
  expect(result[0].containerStatuses?.map((item) => item.kind)).toEqual(['init', 'container'])
  expect(result[0].allowedActions).toBeUndefined()
})
it('keeps unknown usage unknown and preserves resource configuration when observations omit it', () => {
  const configured = { ...pod('api'), requests: { cpu: '50m' }, cpu: '10m' }
  const [result] = mergePodObservations([configured], [pod('api')])
  expect(result.requests).toEqual({ cpu: '50m' })
  expect(result.cpu).toBeUndefined()
  expect(result.memory).toBeUndefined()
})

it('only offers sessions for readable observations from the same namespace, name and UID', () => {
  const sameName = { ...pod('worker', 'apps', 'new-uid'), allowedActions: ['view', 'exec'] }
  const oldWorker = pod('worker', 'apps', 'old-uid')
  const otherNamespace = {
    ...pod('other', 'external', 'other-uid'),
    allowedActions: ['view', 'logs'],
  }
  const noView = { ...pod('no-view', 'apps', 'no-view-uid'), allowedActions: ['logs'] }
  const noUID = { ...pod('no-uid'), allowedActions: ['view', 'logs'] }
  expect(
    matchSessionPods(
      [oldWorker, otherNamespace, noView, noUID, pod('api', 'apps', 'api-uid')],
      [sameName, otherNamespace, noView, noUID, observedApi],
      scope.namespace,
    ),
  ).toEqual([observedApi])
  expect(mergePodObservations([oldWorker], [sameName])).toEqual([oldWorker])
})

it('reads observations only when requested and reuses the scoped Pod query', async () => {
  await render(false)
  expect(state.read).not.toHaveBeenCalled()
  expect(result.sessionPods).toEqual([])
  await render()
  expect(state.read).toHaveBeenCalledExactlyOnceWith(scope)
  expect(result.pods[0].cpu).toBe('125m')
  expect(result.sessionPods).toEqual([observedApi])
  expect(client.getQueryData(workloadKeys.list('pods', scope))).toEqual([observedApi])
  await act(async () => {
    await client.invalidateQueries({ queryKey: workloadKeys.list('pods', scope) })
  })
  expect(state.read).toHaveBeenCalledTimes(2)
})
it('does not read or expose cached observations after Pod permission is removed', async () => {
  client.setQueryData(workloadKeys.list('pods', scope), [observedApi])
  state.permissions = []
  await render()
  expect(state.read).not.toHaveBeenCalled()
  expect(result.query.isEnabled).toBe(false)
  expect(result.pods).toEqual([pod('api', 'apps', 'api-uid')])
  expect(result.sessionPods).toEqual([])
})
it('keeps the parent membership readable when the supplemental read fails', async () => {
  state.read.mockRejectedValue(new Error('Pod usage unavailable'))
  await render()
  expect(result.query.isError).toBe(true)
  expect(result.query.error?.message).toBe('Pod usage unavailable')
  expect(result.pods).toEqual([pod('api', 'apps', 'api-uid')])
  expect(result.sessionPods).toEqual([])
})
