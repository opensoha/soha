/** @vitest-environment jsdom */
import { act, lazy, useEffect, useImperativeHandle } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { ApiError } from '@/services/api-error'
import { deliveryKeys } from '../keys'
import { ApplicationWorkspaceRoute, type ApplicationWorkspaceDetailProps } from './workspace-shell'

const state = vi.hoisted(() => ({
  runtime: vi.fn(),
  services: vi.fn(),
  pods: vi.fn(),
}))

vi.mock('@/features/auth/permission-snapshot', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/features/auth/permission-snapshot')>()),
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: [
          'delivery.applications.view',
          'delivery.application-services.view',
          'delivery.application-services.create',
          'delivery.application-environments.create',
          'platform.pods.view',
        ],
      },
    },
  }),
}))
vi.mock('@/features/copilot', () => ({ useAIPageContext: vi.fn() }))
vi.mock('../api', () => ({
  deliveryApi: {
    applications: {
      get: async () => ({ id: 'app', name: 'Example' }),
      environmentNavigation: async () => [
        { applicationEnvironmentId: 'one', environmentId: 'one', environmentName: 'Env One' },
        { applicationEnvironmentId: 'two', environmentId: 'two', environmentName: 'Env Two' },
      ],
      serviceDirectory: state.services,
      environmentRuntimeSummary: state.runtime,
    },
    workloads: { servicePods: state.pods },
  },
}))

let host: HTMLDivElement
let root: ReturnType<typeof createRoot>
let client: QueryClient
const button = (label: string) =>
  Array.from(host.querySelectorAll('button')).find(
    (item) => item.textContent?.trim() === label || item.getAttribute('aria-label') === label,
  )

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((finish) => {
    resolve = finish
  })
  return { promise, resolve }
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('matchMedia', () => ({
    matches: false,
    addListener() {},
    removeListener() {},
    addEventListener() {},
    removeEventListener() {},
  }))
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  client = new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        staleTime: Infinity,
        placeholderData: (previous: unknown) => previous,
      },
    },
  })
  state.services.mockReset().mockResolvedValue([
    { id: 'api', name: 'API', key: 'api', serviceKind: 'deployment' },
    { id: 'worker', name: 'Worker', key: 'worker', serviceKind: 'deployment' },
  ])
  state.runtime.mockReset().mockImplementation(() => new Promise(() => {}))
  state.pods.mockReset().mockImplementation(() => new Promise(() => {}))
})

afterEach(async () => {
  await act(async () => root.unmount())
  client.clear()
  host.remove()
  vi.unstubAllGlobals()
})

async function render(
  Detail: React.ComponentType<ApplicationWorkspaceDetailProps>,
  path = '/applications/app',
) {
  await act(async () =>
    root.render(
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            <Route
              path="/applications/:applicationId"
              element={<ApplicationWorkspaceRoute Detail={Detail} />}
            />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    ),
  )
}

it.each([
  ['添加服务', 'createService'],
  ['添加环境', 'createEnvironment'],
] as const)(
  'renders the overview before importing Detail and replays %s once',
  async (label, action) => {
    const importResult = deferred<{
      default: React.ComponentType<ApplicationWorkspaceDetailProps>
    }>()
    const load = vi.fn(() => importResult.promise)
    const Detail = lazy(load)
    const handlers = { createService: vi.fn(), createEnvironment: vi.fn(), refreshRuntime: vi.fn() }
    function LoadedDetail({ actions, onActionsReady }: ApplicationWorkspaceDetailProps) {
      useImperativeHandle(actions, () => handlers, [])
      useEffect(() => onActionsReady(true), [onActionsReady])
      return null
    }

    await render(Detail)
    await vi.waitFor(() => expect(host.querySelector('[aria-label="服务卡片"]')).not.toBeNull())
    expect(host.textContent).toContain('待观测')
    expect(load).not.toHaveBeenCalled()
    const cards = host.querySelector('[aria-label="服务卡片"]')
    await act(async () => button(label)!.click())
    expect(load).toHaveBeenCalledOnce()
    expect(host.querySelector('[aria-label="服务卡片"]')).toBe(cards)
    expect(handlers[action]).not.toHaveBeenCalled()
    await act(async () => importResult.resolve({ default: LoadedDetail }))
    expect(handlers[action]).toHaveBeenCalledOnce()
  },
)

it('aborts previous environment and service reads and discards their late results', async () => {
  const envOne = deferred<unknown>()
  const envTwo = deferred<unknown>()
  const apiOne = deferred<unknown>()
  const apiTwo = deferred<unknown>()
  const workerTwo = deferred<unknown>()
  state.runtime.mockImplementation((_app, env) => (env === 'one' ? envOne : envTwo).promise)
  state.pods.mockImplementation(
    (_app, env, service) =>
      (env === 'one' ? apiOne : service === 'api' ? apiTwo : workerTwo).promise,
  )
  function Detail({ workspace }: ApplicationWorkspaceDetailProps) {
    const projection = workspace.servicePodsQuery.data
    return (
      <output>
        {workspace.runtimeSummary?.observedAt}
        {projection?.items.map((item) => item.pod.name)}
      </output>
    )
  }
  await render(Detail, '/applications/app?applicationEnvironmentId=one&serviceId=api')
  await vi.waitFor(() =>
    expect(state.pods).toHaveBeenCalledWith('app', 'one', 'api', expect.any(AbortSignal)),
  )
  const podResult = (name: string) => ({ status: 'available', items: [{ pod: { name } }] })
  await act(async () => {
    client.setQueryData(deliveryKeys.applications.environmentRuntimeSummary('app', 'one'), {
      environment: { applicationEnvironmentId: 'one' },
      observationStatus: 'available',
      observedAt: '2026-11-29T00:00:00Z',
    })
    client.setQueryData(
      deliveryKeys.workloads.servicePods('app', 'one', 'api'),
      podResult('cached-pod'),
    )
  })
  await vi.waitFor(() => expect(host.querySelector('output')?.textContent).toContain('cached-pod'))
  const oldRuntimeSignal = state.runtime.mock.calls[0][2] as AbortSignal
  const oldPodSignal = state.pods.mock.calls[0][3] as AbortSignal
  await act(async () => button('Env Two')!.click())
  expect(host.querySelector('output')?.textContent).toBe('')
  expect(oldRuntimeSignal.aborted).toBe(true)
  expect(oldPodSignal.aborted).toBe(true)
  await vi.waitFor(() =>
    expect(state.pods).toHaveBeenCalledWith('app', 'two', 'api', expect.any(AbortSignal)),
  )
  const apiSignal = state.pods.mock.calls[1][3] as AbortSignal
  await act(async () => host.querySelector<HTMLButtonElement>('button[title="Worker"]')!.click())
  expect(apiSignal.aborted).toBe(true)
  await act(async () => {
    envOne.resolve({
      environment: { applicationEnvironmentId: 'one' },
      observationStatus: 'available',
      observedAt: 'old environment',
    })
    apiOne.resolve(podResult('old-app-pod'))
    apiTwo.resolve(podResult('old-service-pod'))
    workerTwo.resolve(podResult('current-pod'))
  })
  await vi.waitFor(() => expect(host.querySelector('output')?.textContent).toBe('current-pod'))
})

it.each([
  [new ApiError(403, 'Forbidden'), '无运行态查看权限', false],
  [new ApiError(504, 'Timeout'), '当前环境运行观测超时', true],
  [
    new ApiError(502, 'Cluster unavailable', { code: 'cluster_unavailable' }),
    '当前环境集群不可用',
    true,
  ],
])('keeps the directory usable during regional failure %s', async (error, status, retry) => {
  state.runtime.mockRejectedValue(error)
  const Detail = vi.fn(() => null)
  await render(Detail)
  await vi.waitFor(() => expect(host.textContent).toContain(status))
  expect(host.querySelector('[aria-label="服务卡片"]')?.textContent).toContain('API')
  expect(Boolean(button('重试'))).toBe(retry)
  if (error.status === 403) expect(button('构建与更新')).toBeUndefined()
  expect(Detail).not.toHaveBeenCalled()
})

it('shows an empty directory only after a successful directory read', async () => {
  const services = deferred<unknown>()
  state.services.mockReturnValue(services.promise)
  await render(() => null)
  await vi.waitFor(() => expect(host.textContent).toContain('正在加载服务档案'))
  expect(host.textContent).not.toContain('暂无服务')
  await act(async () => services.resolve([]))
  await vi.waitFor(() => expect(host.textContent).toContain('暂无服务'))
})
