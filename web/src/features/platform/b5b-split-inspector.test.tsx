/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { usePlatformSplitDetailStore } from '@/stores/platform-split-detail-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { toScopeKey } from '@/types'
import { ConfigurationConfigMapsPage } from './configuration/configmaps/list-page'
import { ConfigurationSecretsPage } from './configuration/secrets/list-page'
import { configurationQueries } from './configuration/shared/queries'
import { NetworkGatewaysPage } from './network/gateway-api/gateways-list-page'
import { gatewayAPIQueries } from './network/gateway-api/queries'
import { NetworkIngressesPage } from './network/ingresses/list-page'
import { ingressQueries } from './network/ingresses/queries'
import { NetworkServicesPage } from './network/services/list-page'
import { serviceQueries } from './network/services/queries'
import { NetworkTopologyRuntimePage } from './network/topology/runtime-page'
import type { NetworkTopologyView } from './network/topology/types'
import { persistentVolumeClaimQueries } from './storage/persistent-volume-claims/queries'
import { StoragePvcPage } from './storage/persistent-volume-claims/list-page'
import { toStorageScope } from './storage/shared/scope'

const navigateMock = vi.hoisted(() => vi.fn())
const testState = vi.hoisted(() => ({
  scope: {
    clusterId: 'cluster-a' as string | null,
    namespace: 'monitoring' as string | null,
    resourceNamespaces: {
      'cluster-a::configuration:configmaps': ['monitoring'],
      'cluster-a::configuration:secrets': ['monitoring'],
      'cluster-a::network:gateways': ['monitoring'],
      'cluster-a::network:ingresses': ['monitoring'],
      'cluster-a::network:services': ['monitoring'],
      'cluster-a::network:topology': ['monitoring'],
      'cluster-a::storage:PersistentVolumeClaim': ['monitoring'],
    } as Record<string, string[] | 'all'>,
    setClusterId: vi.fn(),
    setNamespace: vi.fn(),
    setResourceNamespaces: vi.fn(),
  },
  permissionKeys: [] as string[],
  breakpoints: { xs: true, sm: true, md: true, lg: false, xl: false } as Record<string, boolean>,
  topology: null as NetworkTopologyView | null,
}))

vi.mock('react-router-dom', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router-dom')>()),
  useNavigate: () => navigateMock,
}))

vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>()
  return {
    ...actual,
    Grid: {
      ...actual.Grid,
      useBreakpoint: () => testState.breakpoints,
    },
  }
})

vi.mock('@xyflow/react', () => ({
  Background: () => null,
  Controls: () => null,
  Handle: () => null,
  MarkerType: { ArrowClosed: 'arrowclosed' },
  Position: { Left: 'left', Right: 'right' },
  ReactFlow: ({ children }: { children?: ReactNode }) => (
    <div data-testid="react-flow-mock">{children}</div>
  ),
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
    get: vi.fn(async (path: string) => ({
      data: path.includes('topology') && testState.topology ? testState.topology : [],
    })),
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
  hasPermission: (_snapshot: { permissionKeys?: string[] } | undefined, permission: string) =>
    testState.permissionKeys.includes(permission),
  usePermissionSnapshot: () => ({
    isError: false,
    dataUpdatedAt: 1,
    data: { data: { permissionKeys: testState.permissionKeys } },
  }),
}))

vi.mock('@/features/platform/shared/resource-stream', () => ({
  useKubernetesResourceStream: () => ({
    live: true,
    status: 'live',
    lastEventAt: null,
  }),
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
  testState.permissionKeys = [
    'platform.network.services.view',
    'platform.network.services.update',
    'platform.network.ingresses.view',
    'platform.network.ingresses.update',
    'platform.network.gateways.view',
    'platform.network.topology.view',
    'platform.storage.persistent-volume-claims.view',
    'platform.configuration.config-maps.view',
    'platform.configuration.secrets.view',
  ]
  testState.breakpoints = { xs: true, sm: true, md: true, lg: false, xl: false }
  testState.topology = null
  navigateMock.mockReset()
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

function findResourceNameButton(container: HTMLElement, label: string) {
  return Array.from(container.querySelectorAll('button.soha-table-cell-link')).find((btn) =>
    btn.textContent?.includes(label),
  ) as HTMLButtonElement | undefined
}

describe('B5b SplitInspector integration', () => {
  it('arms route-backed SplitInspector from Service name link and omits 速览 button', async () => {
    const scope = toScopeKey('cluster-a', 'monitoring')
    const { container } = await renderWithHost(<NetworkServicesPage />, (client) => {
      client.setQueryData(serviceQueries.list(scope).queryKey, [
        {
          name: 'web-svc',
          namespace: 'monitoring',
          type: 'ClusterIP',
          clusterIp: '10.96.0.10',
          ports: ['80/TCP'],
          selector: { app: 'web' },
          ageSeconds: 120,
          allowedActions: ['update'],
        },
      ])
    })

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = findResourceNameButton(container, 'web-svc')
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/network/services/web-svc?namespace=monitoring&clusterId=cluster-a',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe('/network/services/web-svc')
  })

  it('arms route-backed SplitInspector from Ingress name link without 速览 button', async () => {
    const scope = toScopeKey('cluster-a', 'monitoring')
    const { container } = await renderWithHost(<NetworkIngressesPage />, (client) => {
      client.setQueryData(ingressQueries.list(scope).queryKey, [
        {
          name: 'api-ing',
          namespace: 'monitoring',
          className: 'nginx',
          hosts: ['api.example.com'],
          address: '192.168.10.20',
          backendServices: ['web-svc'],
          ageSeconds: 240,
          allowedActions: ['update'],
        },
      ])
    })

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = findResourceNameButton(container, 'api-ing')
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/network/ingresses/api-ing?namespace=monitoring&clusterId=cluster-a',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe('/network/ingresses/api-ing')
  })

  it('arms route-backed SplitInspector from Gateway name link without 速览 button', async () => {
    const scope = toScopeKey('cluster-a', 'monitoring')
    const { container } = await renderWithHost(<NetworkGatewaysPage />, (client) => {
      client.setQueryData(gatewayAPIQueries.list('gateways', scope).queryKey, [
        {
          name: 'edge-gw',
          namespace: 'monitoring',
          gatewayClass: 'envoy',
          addresses: ['10.10.0.5'],
          listenerCount: 2,
          ageSeconds: 300,
          allowedActions: [],
        },
      ])
    })

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = findResourceNameButton(container, 'edge-gw')
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/network/gateway-api/gateways/edge-gw?namespace=monitoring&clusterId=cluster-a',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe(
      '/network/gateway-api/gateways/edge-gw',
    )
  })

  it('arms route-backed SplitInspector from PVC name link without 速览 button', async () => {
    const scope = toStorageScope('cluster-a', 'monitoring')
    const { container } = await renderWithHost(<StoragePvcPage />, (client) => {
      client.setQueryData(persistentVolumeClaimQueries.list(scope).queryKey, [
        {
          name: 'data-pvc',
          namespace: 'monitoring',
          status: 'Bound',
          requested: '20Gi',
          volumeName: 'pv-001',
          storageClass: 'fast-ssd',
          accessModes: ['ReadWriteOnce'],
          ageSeconds: 400,
          allowedActions: [],
        },
      ])
    })

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = findResourceNameButton(container, 'data-pvc')
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/storage/persistentvolumeclaims/data-pvc?clusterId=cluster-a&namespace=monitoring',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe(
      '/storage/persistentvolumeclaims/data-pvc',
    )
  })

  it('arms route-backed SplitInspector from ConfigMap name link without 速览 button', async () => {
    const scope = toScopeKey('cluster-a', 'monitoring')
    const { container } = await renderWithHost(<ConfigurationConfigMapsPage />, (client) => {
      client.setQueryData(configurationQueries.list('configmaps', scope).queryKey, [
        {
          name: 'app-cm',
          namespace: 'monitoring',
          dataEntries: 5,
          ageSeconds: 100,
          allowedActions: [],
        },
      ])
    })

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = findResourceNameButton(container, 'app-cm')
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/configuration/configmaps/app-cm?namespace=monitoring&clusterId=cluster-a',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe(
      '/configuration/configmaps/app-cm',
    )
  })

  it('arms route-backed SplitInspector from Secret name link without 速览 button', async () => {
    const scope = toScopeKey('cluster-a', 'monitoring')
    const { container } = await renderWithHost(<ConfigurationSecretsPage />, (client) => {
      client.setQueryData(configurationQueries.list('secrets', scope).queryKey, [
        {
          name: 'db-secret',
          namespace: 'monitoring',
          type: 'Opaque',
          dataEntries: 2,
          ageSeconds: 100,
          allowedActions: [],
        },
      ])
    })

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = findResourceNameButton(container, 'db-secret')
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/configuration/secrets/db-secret?namespace=monitoring&clusterId=cluster-a',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe(
      '/configuration/secrets/db-secret',
    )
  })

  it('switches Topology coverage and narrow evidence SplitInspectors without Drawer masks', async () => {
    testState.breakpoints = { xs: true, sm: true, md: false, lg: false, xl: false }
    testState.topology = {
      clusterId: 'cluster-a',
      source: 'kubernetes',
      generatedAt: '2026-12-16T10:00:00Z',
      summary: {
        entryCount: 0,
        routeCount: 0,
        serviceCount: 1,
        missingServiceCount: 0,
        backendPodCount: 1,
        pendingRouteCount: 0,
      },
      warnings: [],
      nodes: [
        {
          id: 'service:monitoring/web-svc',
          type: 'service',
          label: 'web-svc',
          provider: 'kubernetes',
          resolutionState: 'resolved',
        },
        {
          id: 'pod:monitoring/orphan-pod',
          type: 'pod',
          label: 'orphan-pod',
          provider: 'kubernetes',
          resolutionState: 'resolved',
        },
      ],
      edges: [
        {
          id: 'e1',
          source: 'service:monitoring/web-svc',
          target: 'service:monitoring/web-svc',
          relation: 'resolves',
          resolutionState: 'resolved',
        },
      ],
      coverage: [
        {
          sourceId: 'kubernetes.services',
          provider: 'kubernetes',
          state: 'available',
        },
      ],
    }

    const { container } = await renderWithHost(<NetworkTopologyRuntimePage />)
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    const coverageBtn = Array.from(container.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('数据覆盖'),
    )
    expect(coverageBtn).toBeDefined()
    await act(async () => {
      coverageBtn!.click()
    })

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.classList.contains('is-wide')).toBe(true)
    expect(aside?.getAttribute('data-testid')).toBe('platform-topology-coverage-inspector')
    expect(document.querySelector('.ant-drawer-mask')).toBeNull()

    const orphanBtn = Array.from(container.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('orphan-pod'),
    )
    expect(orphanBtn).toBeDefined()
    await act(async () => {
      orphanBtn!.click()
    })

    expect(aside?.hidden).toBe(false)
    expect(aside?.getAttribute('data-testid')).toBe('platform-topology-evidence-inspector')
    expect(aside?.style.flexBasis).toBe('400px')
    expect(aside?.textContent).toContain('orphan-pod')
  })
})
