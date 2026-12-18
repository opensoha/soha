/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, useEffect, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { usePlatformSplitDetailStore } from '@/stores/platform-split-detail-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { toScopeKey } from '@/types'
import { ClusterNodesPage } from './cluster-resources/nodes-list-page'
import { toClusterScope } from './cluster-resources/scope'
import { nodeQueries } from './cluster-resources/queries'
import { WorkloadsDeploymentsPage } from './workloads/deployments/list-page'
import { deploymentQueries } from './workloads/deployments/queries'
import { WorkloadsPodsPage } from './workloads/pods/list-page'
import { podQueries } from './workloads/pods/queries'
import { WorkloadRevisionHistory } from './workloads/shared/workload-revision-history'

const navigateMock = vi.hoisted(() => vi.fn())
const openSessionMock = vi.hoisted(() => vi.fn())
const closeSessionMock = vi.hoisted(() => vi.fn())
const testState = vi.hoisted(() => ({
  scope: {
    clusterId: 'cluster-a' as string | null,
    namespace: 'monitoring' as string | null,
    resourceNamespaces: {
      'cluster-a::workloads:deployments': ['monitoring'],
      'cluster-a::workloads:pods': ['monitoring'],
    } as Record<string, string[] | 'all'>,
    setClusterId: vi.fn(),
    setNamespace: vi.fn(),
    setResourceNamespaces: vi.fn(),
  },
  responses: {} as Record<string, unknown>,
}))

vi.mock('react-router-dom', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router-dom')>()),
  useNavigate: () => navigateMock,
}))

vi.mock('@/stores/platform-scope-store', () => ({
  usePlatformScopeStore: () => testState.scope,
}))

vi.mock('@/i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/i18n')>()),
  useI18n: () => ({
    localeCode: 'zh_CN' as const,
    t: (_key: string, fallback?: string) => fallback ?? _key,
  }),
}))

vi.mock('@/services/api-client', () => ({
  api: {
    get: vi.fn(async (path: string) => ({ data: testState.responses[path] ?? [] })),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn(),
  },
}))

vi.mock('@/features/copilot', () => ({
  encodeAIContextForElement: () => '{}',
  useAIPageContext: vi.fn(),
}))

vi.mock('@/features/auth', () => ({
  hasAllowedAction: (actions: string[] | undefined, action: string) =>
    actions?.includes(action) ?? false,
  hasPermission: () => true,
  usePermissionSnapshot: () => ({ isError: false, data: { data: { permissionKeys: [] } } }),
}))

vi.mock('@/features/platform/cluster-capabilities', () => ({
  useClusterCapability: () => ({
    disabled: false,
    isLoading: false,
    status: 'ready',
    reason: undefined,
  }),
  useClusterCapabilityForCluster: () => ({
    disabled: false,
    isLoading: false,
    status: 'ready',
    reason: undefined,
  }),
}))

vi.mock('@/features/platform/session-dock', () => ({
  useRealtimeSessionDock: () => ({
    openSession: openSessionMock,
    closeSession: closeSessionMock,
  }),
}))

vi.mock('@/features/platform/shared/resource-stream', () => ({
  useKubernetesResourceStream: () => ({
    live: true,
    status: 'live',
    lastEventAt: null,
  }),
}))

vi.mock('@/features/platform/node-resource-utils', () => ({
  NodeResourcePanel: () => <div>node-resource-panel</div>,
  parseStringMap: () => ({}),
  parseTaints: () => [],
  stringifyMap: () => '{}',
  stringifyTaints: () => '[]',
}))

vi.mock('@/components/admin-table', () => ({
  AdminTable: ({
    columns = [],
    dataSource = [],
    headerExtra,
  }: {
    columns?: Array<{
      dataIndex?: string
      key?: string
      render?: (value: unknown, record: Record<string, unknown>) => ReactNode
    }>
    dataSource?: Array<Record<string, unknown>>
    headerExtra?: ReactNode
  }) => (
    <div data-testid="admin-table">
      {headerExtra}
      {dataSource.flatMap((record) =>
        columns.map((column, index) => (
          <div key={`${String(record.name)}-${column.key ?? column.dataIndex}-${index}`}>
            {column.render
              ? column.render(record[column.dataIndex ?? ''], record)
              : (record[column.dataIndex ?? ''] as ReactNode)}
          </div>
        )),
      )}
    </div>
  ),
}))

const roots: Array<ReturnType<typeof createRoot>> = []

beforeAll(() => {
  class ResizeObserverMock {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn().mockImplementation(() => ({
      matches: false,
      media: '',
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  })
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('ResizeObserver', ResizeObserverMock)
})

beforeEach(() => {
  usePreferencesStore.setState({ drawerPresentation: 'split-card' })
  useSplitCardDrawerStore.getState().resetSplitCard()
  usePlatformSplitDetailStore.getState().clear()
  testState.scope.clusterId = 'cluster-a'
  testState.scope.namespace = 'monitoring'
  testState.responses = {}
  navigateMock.mockReset()
  openSessionMock.mockReset()
  closeSessionMock.mockReset()
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  useSplitCardDrawerStore.getState().resetSplitCard()
  usePlatformSplitDetailStore.getState().clear()
  document.body.innerHTML = ''
})

async function renderWithHost(node: ReactNode, seed?: (client: QueryClient) => void) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  seed?.(client)
  await act(async () => {
    root.render(
      <MemoryRouter>
        <AntdApp>
          <QueryClientProvider client={client}>
            <div className="soha-workspace-body">
              <div className="soha-content">{node}</div>
              <SplitCardDrawerHost />
            </div>
          </QueryClientProvider>
        </AntdApp>
      </MemoryRouter>,
    )
    await Promise.resolve()
    await Promise.resolve()
  })
  return { container, client }
}

describe('B5a SplitInspector integration', () => {
  it('docks WorkloadRevisionHistory in defaultWide SplitInspector without overlay mask', async () => {
    const { container } = await renderWithHost(
      <WorkloadRevisionHistory
        records={[
          {
            revision: '7',
            name: 'web-rs-7',
            namespace: 'monitoring',
            images: ['nginx:1.27'],
            replicas: 2,
            readyReplicas: 2,
          },
        ]}
        currentRevision="7"
        loading={false}
        onRefresh={vi.fn()}
        renderRevision={(record) => <div>diff-body-{record.revision}</div>}
      />,
    )

    const viewBtn = Array.from(container.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('模板与差异'),
    )
    expect(viewBtn).toBeDefined()
    await act(async () => {
      viewBtn!.click()
    })

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside).not.toBeNull()
    expect(aside?.hidden).toBe(false)
    expect(aside?.getAttribute('data-testid')).toBe('platform-workload-revision-inspector')
    expect(aside?.classList.contains('is-wide')).toBe(true)
    expect(aside?.textContent).toContain('diff-body-7')
    expect(document.querySelector('.ant-drawer-mask')).toBeNull()
  })

  it('arms route-backed SplitInspector from Deployment name link and omits 速览 button', async () => {
    const scope = toScopeKey('cluster-a', 'monitoring')
    const { container } = await renderWithHost(<WorkloadsDeploymentsPage />, (client) => {
      client.setQueryData(deploymentQueries.list(scope).queryKey, [
        {
          name: 'api-gateway',
          namespace: 'monitoring',
          uid: 'dep-1',
          desiredReplicas: 3,
          readyReplicas: 3,
          updatedReplicas: 3,
          available: 3,
          ageSeconds: 120,
          allowedActions: [],
        },
      ])
    })

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = Array.from(container.querySelectorAll('button.soha-table-cell-link')).find(
      (btn) => btn.textContent?.includes('api-gateway'),
    ) as HTMLButtonElement | undefined
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/workloads/deployments/api-gateway?clusterId=cluster-a&namespace=monitoring',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe(
      '/workloads/deployments/api-gateway',
    )
  })

  it('arms route-backed SplitInspector from Node name link without 速览 button', async () => {
    const scope = toClusterScope('cluster-a')
    const { container } = await renderWithHost(<ClusterNodesPage />, (client) => {
      client.setQueryData(nodeQueries.list(scope).queryKey, [
        {
          name: 'node-worker-1',
          status: 'ready',
          unschedulable: false,
          roles: ['worker'],
          internalIp: '10.0.0.12',
          version: 'v1.31.2',
          podCount: 14,
          taints: [],
          ageSeconds: 3600,
          allowedActions: [],
        },
      ])
    })

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nodeLink = container.querySelector('a.soha-node-name') as HTMLAnchorElement | null
    expect(nodeLink?.getAttribute('href')).toContain(
      '/cluster-resources/nodes/node-worker-1?clusterId=cluster-a',
    )

    await act(async () => {
      nodeLink!.click()
    })

    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe(
      '/cluster-resources/nodes/node-worker-1',
    )
  })

  it('arms route-backed SplitInspector from Pod name link without remounting list or opening session dock', async () => {
    let mountCount = 0
    let unmountCount = 0
    function SessionDockProbe() {
      useEffect(() => {
        mountCount += 1
        return () => {
          unmountCount += 1
        }
      }, [])
      return <div data-testid="session-dock-probe">live-session</div>
    }

    const scope = toScopeKey('cluster-a', 'monitoring')
    const { container } = await renderWithHost(
      <>
        <WorkloadsPodsPage />
        <SessionDockProbe />
      </>,
      (client) => {
        client.setQueryData(podQueries.list(scope).queryKey, [
          {
            name: 'pod-a',
            namespace: 'monitoring',
            uid: 'uid-a',
            phase: 'Running',
            readyContainers: '1/1',
            restarts: 0,
            nodeName: 'node-1',
            podIp: '10.244.0.11',
            qosClass: 'Burstable',
            ageSeconds: 90,
            allowedActions: ['logs', 'exec'],
          },
          {
            name: 'pod-b',
            namespace: 'monitoring',
            uid: 'uid-b',
            phase: 'Running',
            readyContainers: '2/2',
            restarts: 1,
            nodeName: 'node-2',
            podIp: '10.244.0.12',
            qosClass: 'Guaranteed',
            ageSeconds: 180,
            allowedActions: ['logs'],
          },
        ])
      },
    )

    expect(mountCount).toBe(1)
    expect(unmountCount).toBe(0)
    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()

    const linkA = Array.from(container.querySelectorAll('a.soha-pod-table-name-link')).find((el) =>
      el.textContent?.includes('pod-a'),
    ) as HTMLElement | undefined
    const linkB = Array.from(container.querySelectorAll('a.soha-pod-table-name-link')).find((el) =>
      el.textContent?.includes('pod-b'),
    ) as HTMLElement | undefined
    expect(linkA).toBeDefined()
    expect(linkB).toBeDefined()

    await act(async () => {
      linkA!.click()
    })
    expect(navigateMock).toHaveBeenCalledWith(
      '/workloads/pods/pod-a?clusterId=cluster-a&namespace=monitoring',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe('/workloads/pods/pod-a')

    await act(async () => {
      linkB!.click()
    })
    expect(navigateMock).toHaveBeenCalledWith(
      '/workloads/pods/pod-b?clusterId=cluster-a&namespace=monitoring',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe('/workloads/pods/pod-b')

    expect(mountCount).toBe(1)
    expect(unmountCount).toBe(0)
    expect(openSessionMock).not.toHaveBeenCalled()
    expect(closeSessionMock).not.toHaveBeenCalled()
  })
})
