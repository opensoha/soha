/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { usePreferencesStore } from '@/stores/preferences-store'
import { InternalWorkbenchAppHostingPage } from './app-hosting/page'
import { ApplicationDetailDrawer } from './applications/components/application-detail-drawer'
import { IdentityLoginRecordsPage } from './login-records/page'
import { OutpostDetailDrawer } from './outposts/components/outpost-detail-drawer'
import { IdentityProvidersPage } from './providers/list-page'
import { SoftwareLibraryPage } from './software/page'

const testState = vi.hoisted(() => ({
  permissionKeys: [] as string[],
  apiResponses: {} as Record<string, unknown>,
  breakpoints: { xs: true, sm: true, md: true, lg: true, xl: true } as Record<string, boolean>,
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

vi.mock('@/i18n', async (importOriginal) => {
  const { zhCN } = await import('@/i18n/locales/zh_CN')
  return {
    ...(await importOriginal<typeof import('@/i18n')>()),
    useI18n: () => ({
      localeCode: 'zh_CN' as const,
      t: (key: string, fallback?: string) => zhCN[key] || fallback || key,
    }),
  }
})

vi.mock('@/services/api-client', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/api-client')>()
  const resolvePath = async (path: string) => {
    for (const [prefix, payload] of Object.entries(testState.apiResponses)) {
      if (path === prefix || path.startsWith(prefix)) {
        return payload
      }
    }
    return { data: [] }
  }
  return {
    ...actual,
    api: {
      get: vi.fn(resolvePath),
      getEnvelope: vi.fn(resolvePath),
      post: vi.fn(async () => ({ data: {} })),
      put: vi.fn(async () => ({ data: {} })),
      delete: vi.fn(async () => ({ data: {} })),
      upload: vi.fn(async () => ({ data: {} })),
      getBlob: vi.fn(async () => new Blob()),
    },
  }
})

vi.mock('@/features/auth', () => ({
  hasPermission: (_snapshot: { permissionKeys?: string[] } | undefined, permission: string) =>
    testState.permissionKeys.includes(permission),
  usePermissionSnapshot: () => ({
    isEnabled: true,
    isLoading: false,
    isSuccess: true,
    isFetching: false,
    isError: false,
    dataUpdatedAt: 1,
    data: { data: { permissionKeys: testState.permissionKeys } },
  }),
}))

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (selector: (s: { user?: { userId: string } }) => unknown) =>
    selector({ user: { userId: 'user-1' } }),
}))

vi.mock('@/features/settings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/features/settings')>()),
  PluginStorageConnections: () => <div data-testid="plugin-storage-connections" />,
}))

vi.mock('@/components/table-row-action-menu', () => ({
  TableRowActionMenu: ({
    items = [],
  }: {
    items?: Array<{ key: string; label: string; onClick?: () => void; disabled?: boolean }>
  }) => (
    <div data-testid="row-actions">
      {items.map((item, idx) => (
        <button key={item.key || idx} type="button" disabled={item.disabled} onClick={item.onClick}>
          {item.label}
        </button>
      ))}
    </div>
  ),
}))

vi.mock('@/components/admin-table', () => ({
  AdminTable: ({
    columns = [],
    dataSource = [],
    headerExtra,
    pageSize,
    pagination,
  }: {
    columns?: Array<{
      dataIndex?: string | string[]
      key?: string
      render?: (value: unknown, record: Record<string, unknown>, index: number) => ReactNode
    }>
    dataSource?: Array<Record<string, unknown>>
    headerExtra?: ReactNode
    pageSize?: number
    pagination?: false | { pageSize?: number }
  }) => (
    <div
      data-testid="admin-table"
      data-page-size={
        pageSize ?? (pagination && typeof pagination === 'object' ? pagination.pageSize : undefined)
      }
    >
      {headerExtra}
      {dataSource.flatMap((record, rIndex) =>
        columns.map((column, index) => {
          const val = Array.isArray(column.dataIndex)
            ? column.dataIndex.reduce<unknown>(
                (acc, key) =>
                  acc && typeof acc === 'object'
                    ? (acc as Record<string, unknown>)[key]
                    : undefined,
                record,
              )
            : column.dataIndex
              ? record[column.dataIndex]
              : undefined
          return (
            <div
              key={`${String(record.id ?? record.key ?? rIndex)}-${column.key ?? String(column.dataIndex)}-${index}`}
            >
              {column.render ? column.render(val, record, rIndex) : (val as ReactNode)}
            </div>
          )
        }),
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
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('ResizeObserver', ResizeObserverMock)
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn(() => ({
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
})

beforeEach(() => {
  testState.permissionKeys = []
  testState.apiResponses = {}
  testState.breakpoints = { xs: true, sm: true, md: true, lg: true, xl: true }
  usePreferencesStore.setState({ drawerPresentation: 'split-card' })
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  useSplitCardDrawerStore.getState().resetSplitCard()
  document.body.innerHTML = ''
})

async function flushUi(ticks = 8) {
  for (let i = 0; i < ticks; i += 1) {
    await act(async () => {
      await Promise.resolve()
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
  }
}

async function renderWithHost(ui: ReactNode, initialEntry = '/identity') {
  const client = new QueryClient({
    defaultOptions: {
      queries: { retry: false, staleTime: Infinity },
      mutations: { retry: false },
    },
  })
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)

  await act(async () => {
    root.render(
      <MemoryRouter initialEntries={[initialEntry]}>
        <QueryClientProvider client={client}>
          <AntdApp>
            {ui}
            <SplitCardDrawerHost />
          </AntdApp>
        </QueryClientProvider>
      </MemoryRouter>,
    )
  })
  await flushUi()
  return container
}

describe('B8a identity SplitInspector behaviors', () => {
  it('enforces mutual exclusivity between ObjectStorageConfig and SoftwareFileDetailDrawer in SoftwareLibraryPage', async () => {
    testState.permissionKeys = [
      'software.package.view',
      'settings.system-integrations.view',
      'system.audit.view',
    ]
    testState.apiResponses = {
      '/software/packages/pkg-1/download-records': { items: [], total: 0 },
      '/software/packages': {
        items: [
          {
            id: 'pkg-1',
            softwareId: 'cli',
            name: 'Soha CLI',
            version: '1.0.0',
            platform: 'darwin',
            arch: 'arm64',
            fileName: 'soha-cli.tar.gz',
            sizeBytes: 2048,
            sha256: 'abc123',
            downloadPath: '/downloads/soha-cli.tar.gz',
            downloadCount: 3,
            storageIntegrationId: 'storage-1',
            createdAt: '2026-12-01T00:00:00Z',
            updatedAt: '2026-12-01T00:00:00Z',
          },
        ],
        total: 1,
      },
      '/software/storage': {
        data: { objectCount: 1, totalBytes: 2048 },
      },
      '/system-integrations': {
        items: [
          {
            id: 'storage-1',
            category: 'storage',
            providerType: 's3',
            name: 'Primary S3',
            enabled: true,
            healthStatus: 'healthy',
            configuration: [{ key: 'bucket', value: 'packages' }],
          },
        ],
        total: 1,
      },
    }

    const container = await renderWithHost(<SoftwareLibraryPage />, '/internal-workbench/software')
    const storageBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('对象存储'),
    )
    expect(storageBtn).toBeTruthy()
    await act(async () => {
      storageBtn?.click()
    })
    await flushUi()

    expect(
      document.querySelector('[data-testid="identity-object-storage-inspector"]'),
    ).not.toBeNull()
    expect(document.querySelector('[data-testid="identity-software-file-inspector"]')).toBeNull()

    const fileBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('soha-cli.tar.gz'),
    )
    expect(fileBtn).toBeTruthy()
    await act(async () => {
      fileBtn?.click()
    })
    await flushUi()

    expect(
      document.querySelector('[data-testid="identity-software-file-inspector"]'),
    ).not.toBeNull()
    expect(document.querySelector('[data-testid="identity-object-storage-inspector"]')).toBeNull()

    await act(async () => {
      storageBtn?.click()
    })
    await flushUi()

    expect(
      document.querySelector('[data-testid="identity-object-storage-inspector"]'),
    ).not.toBeNull()
    expect(document.querySelector('[data-testid="identity-software-file-inspector"]')).toBeNull()

    const closeBtn = document.querySelector<HTMLButtonElement>('.soha-split-card-drawer__close-btn')
    await act(async () => {
      closeBtn?.click()
    })
    await flushUi()
    expect(document.querySelector('[data-testid="identity-object-storage-inspector"]')).toBeNull()
    expect(document.querySelector('.soha-split-card-drawer.is-closed')).not.toBeNull()
  })

  it('docks ApplicationDetailDrawer with tabs, permission gating, and clean close', async () => {
    const onClose = vi.fn()
    testState.permissionKeys = ['identity.applications.view']
    testState.apiResponses = {
      '/identity/applications/app-1': {
        data: {
          id: 'app-1',
          name: 'Docs Portal',
          slug: 'docs-portal',
          providerType: 'oidc',
          status: 'enabled',
          launchUrl: 'https://docs.example.com',
          portalVisible: true,
          featured: false,
          updatedAt: '2026-12-01T00:00:00Z',
        },
      },
      '/identity/providers': { data: [] },
      '/identity/outposts': { data: [] },
      '/identity/audit/events': { data: [] },
    }

    await renderWithHost(
      <ApplicationDetailDrawer id="app-1" onClose={onClose} onEdit={vi.fn()} />,
      '/identity/applications',
    )

    const host = document.querySelector('[data-testid="identity-application-inspector"]')
    expect(host).not.toBeNull()
    expect(host?.textContent).toContain('Docs Portal')
    expect(host?.textContent).toContain('认证配置')
    expect(host?.textContent).toContain('访问范围')
    expect(host?.textContent).toContain('接入记录')

    const editBtn = Array.from(host?.querySelectorAll('button') ?? []).find((b) =>
      b.textContent?.includes('编辑应用'),
    )
    expect(editBtn?.disabled).toBe(true)

    const closeBtn = host?.querySelector<HTMLButtonElement>('button[aria-label="关闭右侧卡片"]')
    await act(async () => {
      closeBtn?.click()
    })
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('docks OutpostDetailDrawer with wide toggle and update permission gating', async () => {
    testState.permissionKeys = ['identity.outposts.view']
    testState.apiResponses = {
      '/identity/outposts/out-1': {
        data: {
          id: 'out-1',
          name: 'Edge Outpost 1',
          mode: 'standalone',
          status: 'active',
          runtimeStatus: 'healthy',
          runtimeReason: 'awaiting_registration',
          endpoints: [],
        },
      },
      '/identity/providers': { data: [] },
      '/identity/applications': { data: [] },
    }

    await renderWithHost(
      <OutpostDetailDrawer id="out-1" onClose={vi.fn()} onEdit={vi.fn()} />,
      '/identity/outposts',
    )

    const host = document.querySelector('[data-testid="identity-outpost-inspector"]')
    expect(host).not.toBeNull()
    expect(host?.textContent).toContain('Edge Outpost 1')

    const editBtn = Array.from(host?.querySelectorAll('button') ?? []).find(
      (b) => b.textContent?.replace(/\s+/g, '') === '编辑',
    )
    expect(editBtn?.disabled).toBe(true)

    const restoreBtn = host?.querySelector<HTMLButtonElement>('button[aria-label="恢复默认宽度"]')
    expect(restoreBtn?.getAttribute('aria-pressed')).toBe('true')
    await act(async () => {
      restoreBtn?.click()
    })
    await flushUi()
    const widenBtn = host?.querySelector<HTMLButtonElement>('button[aria-label="加宽分栏"]')
    expect(widenBtn?.getAttribute('aria-pressed')).toBe('false')
  })

  it('docks InternalWorkbenchAppHostingPage app inspector with body action bar and read-only gating', async () => {
    testState.permissionKeys = ['apphosting.admin.view']
    const hostedApp = {
      id: 'hosted-1',
      name: '季度看板',
      description: '内部看板',
      kind: 'static',
      dnsLabel: 'q3-board',
      host: 'q3.apps.example.com',
      url: 'https://q3.apps.example.com',
      spaFallback: true,
      ownerUserId: 'user-1',
      maintainers: [],
      maintainerCount: 0,
      maintainerUserIds: [],
      visibility: { mode: 'private' },
      status: 'active',
      createdAt: '2026-12-01T00:00:00Z',
      updatedAt: '2026-12-01T00:00:00Z',
    }
    testState.apiResponses = {
      '/app-hosting/apps/hosted-1/visitor-attributes': { data: { granted: [] } },
      '/app-hosting/apps/hosted-1/runtime-usage': {
        data: { status: 'unavailable', warningBytes: 200 * 1024 ** 2, warning: false },
      },
      '/app-hosting/apps/hosted-1/revisions': { data: { items: [], total: 0 } },
      '/app-hosting/apps/hosted-1': { data: hostedApp },
      '/app-hosting/apps': { data: { items: [hostedApp], total: 1 } },
      '/app-hosting/approvals': { data: { items: [], total: 0 } },
    }

    const container = await renderWithHost(
      <InternalWorkbenchAppHostingPage />,
      '/internal-workbench/app-hosting',
    )
    const detailBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[data-testid="row-actions"] button'),
    ).find((b) => b.textContent?.includes('详情'))
    expect(detailBtn).toBeTruthy()
    await act(async () => {
      detailBtn?.click()
    })
    await flushUi()

    const host = document.querySelector('[data-testid="identity-hosted-app-inspector"]')
    expect(host).not.toBeNull()
    expect(
      host?.querySelector(
        '.soha-split-card-drawer__body .soha-identity-app-hosting-inspector-actions',
      ),
    ).not.toBeNull()
    expect(
      host?.querySelector(
        '.soha-split-card-drawer__actions .soha-identity-app-hosting-inspector-actions',
      ),
    ).toBeNull()

    for (const label of ['强制封停', '归属转交', '彻底删除']) {
      const btn = Array.from(host?.querySelectorAll('button') ?? []).find((b) =>
        b.textContent?.includes(label),
      )
      expect(btn?.disabled).toBe(true)
    }
  })

  it('opens IdentityLoginRecordsPage read-only SplitInspector with copyable fields and preserved pageSize', async () => {
    testState.permissionKeys = ['identity.audit.view', 'identity.applications.view']
    testState.apiResponses = {
      '/identity/audit/events': {
        data: [
          {
            id: 'rec-1',
            action: 'oidc.authorize',
            result: 'success',
            actorId: 'usr-9988',
            actorName: 'Alice',
            sourceIp: '10.8.4.12',
            createdAt: '2026-12-01T09:00:00Z',
            resourceKind: 'IdentityProvider',
            resourceName: 'provider-1',
            summary: '',
            metadata: { applicationId: 'app-1' },
          },
        ],
      },
      '/identity/applications': {
        data: [
          { id: 'app-1', name: 'Docs App', slug: 'docs', providerType: 'oidc', status: 'enabled' },
        ],
      },
    }

    const container = await renderWithHost(<IdentityLoginRecordsPage />, '/identity/login-records')
    const tableEl = container.querySelector('[data-testid="admin-table"]')
    expect(tableEl?.getAttribute('data-page-size')).toBe('15')

    const inspectBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[data-testid="row-actions"] button'),
    ).find((b) => b.textContent?.includes('查看详情'))
    expect(inspectBtn).toBeTruthy()
    await act(async () => {
      inspectBtn?.click()
    })
    await flushUi()

    const host = document.querySelector('[data-testid="identity-login-record-inspector"]')
    expect(host).not.toBeNull()
    expect(host?.querySelector('button[aria-label="加宽分栏"]')).not.toBeNull()
    expect(host?.textContent).toContain('usr-9988')
    expect(host?.textContent).toContain('10.8.4.12')
    expect(host?.textContent).toContain('Docs App')

    const closeBtn = host?.querySelector<HTMLButtonElement>('button[aria-label="关闭右侧卡片"]')
    await act(async () => {
      closeBtn?.click()
    })
    await flushUi()
    expect(document.querySelector('[data-testid="identity-login-record-inspector"]')).toBeNull()
  })

  it('keeps IdentityProvidersPage inline master-detail workspace without rendering a SplitInspector or Drawer', async () => {
    testState.permissionKeys = ['identity.providers.view', 'identity.applications.view']
    testState.apiResponses = {
      '/identity/providers/prov-1/setup': {
        data: { providerId: 'prov-1', issues: [], endpoints: {} },
      },
      '/identity/providers/prov-1/oidc-clients': { data: [] },
      '/identity/providers/prov-1/saml/certificates': { items: [] },
      '/identity/providers/prov-1': {
        data: {
          id: 'prov-1',
          name: 'Core OIDC',
          type: 'oidc',
          status: 'enabled',
          enabled: true,
          applicationId: 'app-1',
        },
      },
      '/identity/providers': {
        data: [
          {
            id: 'prov-1',
            name: 'Core OIDC',
            type: 'oidc',
            status: 'enabled',
            enabled: true,
            applicationId: 'app-1',
          },
        ],
      },
      '/identity/applications': {
        data: [
          { id: 'app-1', name: 'Docs App', slug: 'docs', providerType: 'oidc', status: 'enabled' },
        ],
      },
      '/identity/runtime/capabilities': {
        data: { samlApplicationProvider: { available: false } },
      },
    }

    const container = await renderWithHost(<IdentityProvidersPage />, '/identity/providers')
    expect(container.querySelector('.soha-identity-provider-detail')).not.toBeNull()
    expect(document.querySelector('.soha-split-card-drawer:not(.is-closed)')).toBeNull()
    expect(document.querySelector('.soha-split-card-drawer__inner')).toBeNull()
    expect(document.querySelector('.ant-drawer')).toBeNull()
  })
})
