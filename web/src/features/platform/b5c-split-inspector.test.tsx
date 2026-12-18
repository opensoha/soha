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
import { PlatformAccessControlClusterRolesPage } from './access-control/clusterroles/list-page'
import { PlatformAccessControlRolesPage } from './access-control/roles/list-page'
import { PlatformAccessControlServiceAccountsPage } from './access-control/serviceaccounts/list-page'
import { accessControlQueries } from './access-control/shared/queries'
import { HelmChartDrawer } from './extensions/helm/charts/chart-drawer'
import { helmQueries } from './extensions/helm/queries'
import { HelmReleasesPage } from './extensions/helm/releases/list-page'
import type { HelmChart, HelmRelease } from './extensions/helm/types'
import type { ManifestRuntimeRow } from './manifests/runtime-model'
import { ManifestRuntimeDrawer } from './manifests/runtime-drawer'
import { WorkloadFinOpsEntry } from './workload-finops/entry'

const navigateMock = vi.hoisted(() => vi.fn())
const testState = vi.hoisted(() => ({
  scope: {
    clusterId: 'cluster-a' as string | null,
    namespace: 'monitoring' as string | null,
    resourceNamespaces: {
      'cluster-a::access-control:roles': ['monitoring'],
      'cluster-a::access-control:serviceaccounts': ['monitoring'],
      'cluster-a::helm:releases': ['monitoring'],
    } as Record<string, string[] | 'all'>,
    setClusterId: vi.fn(),
    setNamespace: vi.fn(),
    setResourceNamespaces: vi.fn(),
  },
  permissionKeys: [] as string[],
  breakpoints: { xs: true, sm: true, md: true, lg: false, xl: false } as Record<string, boolean>,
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
    get: vi.fn(async () => ({ data: [] })),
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

vi.mock('@/features/platform/cluster-capabilities', () => ({
  useClusterCapability: () => ({
    isLoading: false,
    disabled: false,
    reason: '',
  }),
}))

vi.mock('@/features/platform/shared/resource-stream', () => ({
  useKubernetesResourceStream: () => ({
    live: true,
    status: 'live',
    lastEventAt: null,
  }),
}))


vi.mock('./workload-finops/panel', () => ({
  default: ({ kind, target }: { kind: string; target: { name: string } }) => (
    <div data-testid="finops-panel-mock">{`${kind}:${target.name}`}</div>
  ),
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
    'platform.helm.view',
    'platform.helm.values.view',
    'platform.access-control.roles.view',
    'platform.access-control.roles.update',
    'platform.access-control.cluster-roles.view',
    'platform.access-control.service-accounts.view',
    'platform.access-control.service-accounts.update',
  ]
  testState.breakpoints = { xs: true, sm: true, md: true, lg: false, xl: false }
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

const sampleChart: HelmChart = {
  packageId: 'pkg-nginx',
  name: 'nginx',
  repositoryName: 'bitnami',
  repositoryUrl: 'https://charts.bitnami.com/bitnami',
  latestVersion: '18.2.0',
  appVersion: '1.27.0',
  versionCount: 5,
}

const sampleManifestRow: ManifestRuntimeRow = {
  id: 'binding-1',
  applicationEnvironmentId: 'env-1',
  environmentKey: 'prod',
  clusterId: 'cluster-a',
  namespace: 'monitoring',
  overlay: {},
  status: 'synced',
  readState: 'ready',
  manifest: {
    id: 'manifest-1',
    name: 'ingress-gateway',
    applicationId: 'app-1',
    serviceId: 'svc-1',
    renderer: 'raw_yaml',
    status: 'published',
    currentRevision: 3,
    files: [],
    bindings: [],
    createdAt: '2026-08-27T09:00:00Z',
    updatedAt: '2026-08-27T10:00:00Z',
  },
}

const sampleRelease: HelmRelease = {
  name: 'ingress-nginx',
  namespace: 'monitoring',
  revision: '4',
  status: 'deployed',
  chart: 'ingress-nginx-4.11.0',
  appVersion: '1.11.0',
  ageSeconds: 1800,
  allowedActions: ['update', 'delete'],
}

function findResourceNameButton(container: HTMLElement, label: string) {
  return Array.from(container.querySelectorAll('button.soha-table-cell-link')).find((btn) =>
    btn.textContent?.includes(label),
  ) as HTMLButtonElement | undefined
}

describe('B5c SplitInspector integration', () => {
  it('docks HelmChartDrawer in defaultWide SplitInspector without modal mask', async () => {
    const { container } = await renderWithHost(
      <HelmChartDrawer chart={sampleChart} initialTab="overview" onClose={vi.fn()} />,
    )

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.classList.contains('is-wide')).toBe(true)
    expect(aside?.getAttribute('data-testid')).toBe('platform-helm-chart-inspector')
    expect(aside?.textContent).toContain('nginx')
    expect(document.body.querySelector('.ant-drawer-mask')).toBeNull()
  })

  it('docks ManifestRuntimeDrawer in defaultWide SplitInspector without modal mask', async () => {
    const { container } = await renderWithHost(
      <ManifestRuntimeDrawer selected={sampleManifestRow} onClose={vi.fn()} />,
    )

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.classList.contains('is-wide')).toBe(true)
    expect(aside?.getAttribute('data-testid')).toBe('platform-manifest-runtime-inspector')
    expect(aside?.textContent).toContain('ingress-gateway')
    expect(document.body.querySelector('.ant-drawer-mask')).toBeNull()
  })

  it('arms route-backed SplitInspector from HelmRelease name link and omits 速览 button', async () => {
    const { container } = await renderWithHost(<HelmReleasesPage />, (client) => {
      client.setQueryData(helmQueries.releases('cluster-a', 'monitoring').queryKey, [sampleRelease])
    })

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = findResourceNameButton(container, 'ingress-nginx')
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/helm/releases/ingress-nginx?namespace=monitoring&clusterId=cluster-a',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe('/helm/releases/ingress-nginx')
  })

  it('arms route-backed SplitInspector from Role name link without namespace drift or 速览 button', async () => {
    const scope = toScopeKey('cluster-a', 'monitoring')
    const { container } = await renderWithHost(<PlatformAccessControlRolesPage />, (client) => {
      client.setQueryData(accessControlQueries.list('roles', scope).queryKey, [
        {
          name: 'pod-reader',
          namespace: 'monitoring',
          ageSeconds: 90,
          allowedActions: ['update'],
        },
      ])
    })

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = findResourceNameButton(container, 'pod-reader')
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/platform-access-control/roles/pod-reader?clusterId=cluster-a&namespace=monitoring',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe(
      '/platform-access-control/roles/pod-reader',
    )
  })

  it('arms route-backed SplitInspector from ClusterRole name link without namespace param', async () => {
    const scope = toScopeKey('cluster-a', null)
    const { container } = await renderWithHost(
      <PlatformAccessControlClusterRolesPage />,
      (client) => {
        client.setQueryData(accessControlQueries.list('clusterroles', scope).queryKey, [
          {
            name: 'view',
            ageSeconds: 300,
            allowedActions: [],
          },
        ])
      },
    )

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = findResourceNameButton(container, 'view')
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/platform-access-control/clusterroles/view?clusterId=cluster-a',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe(
      '/platform-access-control/clusterroles/view',
    )
  })

  it('arms route-backed SplitInspector from ServiceAccount name link without 速览 button', async () => {
    const scope = toScopeKey('cluster-a', 'monitoring')
    const { container } = await renderWithHost(
      <PlatformAccessControlServiceAccountsPage />,
      (client) => {
        client.setQueryData(accessControlQueries.list('serviceaccounts', scope).queryKey, [
          {
            name: 'prometheus-sa',
            namespace: 'monitoring',
            ageSeconds: 200,
            allowedActions: ['update'],
          },
        ])
      },
    )

    expect(container.querySelector('button[aria-label^="速览"]')).toBeNull()
    const nameBtn = findResourceNameButton(container, 'prometheus-sa')
    expect(nameBtn).toBeDefined()

    await act(async () => {
      nameBtn!.click()
    })

    expect(navigateMock).toHaveBeenCalledWith(
      '/platform-access-control/serviceaccounts/prometheus-sa?clusterId=cluster-a&namespace=monitoring',
    )
    expect(usePlatformSplitDetailStore.getState().armedTarget).toBe(
      '/platform-access-control/serviceaccounts/prometheus-sa',
    )
  })

  it('opens centered Modal with lazy FinOpsPanel in WorkloadFinOpsEntry without docking SplitInspector', async () => {
    const { container } = await renderWithHost(
      <WorkloadFinOpsEntry
        kind="deployments"
        target={{ clusterId: 'cluster-a', namespace: 'monitoring', name: 'api-server' }}
      />,
    )

    const trigger = Array.from(container.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('FinOps'),
    )
    expect(trigger).toBeDefined()

    await act(async () => {
      trigger!.click()
    })

    await vi.waitFor(() => {
      expect(document.body.querySelector('.ant-modal')).not.toBeNull()
      expect(
        document.body.querySelector('[data-testid="finops-panel-mock"]')?.textContent,
      ).toContain('deployments:api-server')
    })
    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(true)
  })
})
