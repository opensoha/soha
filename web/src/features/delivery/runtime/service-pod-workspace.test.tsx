/** @vitest-environment jsdom */
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { ApplicationServicePods } from '../types'
import { ServicePodWorkspace } from './service-pod-workspace'

const state = vi.hoisted(() => ({ preview: vi.fn(), legacy: vi.fn() }))
vi.mock('../api', () => ({
  deliveryApi: { workloads: { podMetricsPreview: state.preview, runtime: state.legacy } },
}))
vi.mock('@/features/auth/permission-snapshot', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/features/auth/permission-snapshot')>()),
  usePermissionSnapshot: () => ({
    data: { data: { permissionKeys: ['delivery.applications.view', 'platform.pods.view'] } },
  }),
}))

let root: ReturnType<typeof createRoot>
let host: HTMLDivElement
let client: QueryClient
let intersect: () => void
const kinds = [
  'Deployment',
  'StatefulSet',
  'DaemonSet',
  'HelmRelease',
  'Job',
  'CronJob',
  'CustomResource',
]
const items: ApplicationServicePods['items'] = kinds.map((kind) => ({
  clusterId: 'cluster',
  workloadKind: kind,
  workloadName: kind.toLowerCase(),
  pod: {
    namespace: 'team',
    name: kind.toLowerCase() + '-pod',
    uid: kind + '-uid',
    phase: 'Running',
    readyContainers: '1/1',
    restarts: 0,
    ageSeconds: 1,
  },
}))

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('matchMedia', () => ({
    matches: false,
    addListener() {},
    removeListener() {},
    addEventListener() {},
    removeEventListener() {},
  }))
  vi.stubGlobal(
    'IntersectionObserver',
    class {
      private targets: Element[] = []
      constructor(callback: IntersectionObserverCallback) {
        intersect = () =>
          callback(
            this.targets.map(
              (target) => ({ target, isIntersecting: true }) as IntersectionObserverEntry,
            ),
            this as unknown as IntersectionObserver,
          )
      }
      observe(target: Element) {
        this.targets.push(target)
      }
      disconnect() {}
    },
  )
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
  state.preview.mockReset().mockImplementation(
    (_cluster, _namespace, _pod, _uid, signal: AbortSignal) =>
      new Promise((_, reject) => {
        signal.addEventListener('abort', () => reject(signal.reason), { once: true })
      }),
  )
  state.legacy.mockReset()
})
afterEach(async () => {
  await act(async () => root.unmount())
  client.clear()
  host.remove()
  vi.unstubAllGlobals()
})

function Workspace({ scope, onOpenRelations }: { scope: string; onOpenRelations: () => void }) {
  const projection = useQuery<ApplicationServicePods>({
    queryKey: ['pods', scope],
    queryFn: () => new Promise(() => {}),
  })
  return (
    <ServicePodWorkspace
      applicationId="app"
      workloads={[]}
      view="pods"
      projection={projection}
      podScope={scope}
      onOpenRelations={onOpenRelations}
    />
  )
}
async function render(scope: string, data: ApplicationServicePods, onOpenRelations = vi.fn()) {
  await act(async () => {
    client.setQueryData(['pods', scope], data)
    root.render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <Workspace scope={scope} onOpenRelations={onOpenRelations} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
  })
}
const cards = () =>
  Array.from(host.querySelectorAll('[data-testid="application-service-pod-card"]'))

it('renders the verified projection for every workload kind and aborts bounded visible previews on scope change', async () => {
  await render('one', { status: 'available', items })
  expect(cards()).toHaveLength(kinds.length)
  for (const kind of kinds) expect(host.textContent).toContain(kind.toLowerCase() + '-pod')
  expect(state.legacy).not.toHaveBeenCalled()
  expect(state.preview).not.toHaveBeenCalled()
  await act(async () => intersect())
  expect(state.preview).toHaveBeenCalledTimes(4)
  const oldSignals = state.preview.mock.calls.map((call) => call[4] as AbortSignal)
  expect(oldSignals.every((signal) => !signal.aborted)).toBe(true)
  await render('two', { status: 'available', items })
  expect(oldSignals.every((signal) => signal.aborted)).toBe(true)
  expect(state.preview).toHaveBeenCalledTimes(4)
  await act(async () => intersect())
  expect(state.preview).toHaveBeenCalledTimes(8)
})

it.each([
  ['relation_only', 'ownership_unverified', '尚未证实这些实例属于当前服务。'],
  ['unconfigured', undefined, '当前环境尚未部署此服务'],
  ['unavailable', 'forbidden', '无法读取一个或多个运行来源。'],
  ['unavailable', 'timeout', '部分运行来源的观测超时。'],
  ['unavailable', 'identity_mismatch', '源资源身份已变化，请核对资源关系。'],
  ['unavailable', 'source_unavailable', '一个或多个运行来源暂不可用。'],
  ['partial', 'observation_limit', '仅显示已验证归属的 Pod'],
] as const)(
  'reports %s (%s) without falling back to legacy Pods',
  async (status, reason, message) => {
    const open = vi.fn()
    await render('one', { status, reason, items: items.slice(0, 1) }, open)
    expect(host.textContent).toContain(message)
    expect(cards()).toHaveLength(status === 'partial' ? 1 : 0)
    expect(state.legacy).not.toHaveBeenCalled()
    if (status === 'relation_only') {
      const button = Array.from(host.querySelectorAll('button')).find((item) =>
        item.textContent?.includes('查看资源关系'),
      )
      await act(async () => button!.click())
      expect(open).toHaveBeenCalledOnce()
    }
  },
)
