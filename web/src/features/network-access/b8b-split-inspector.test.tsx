/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, useNavigate } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { usePreferencesStore } from '@/stores/preferences-store'
import { AccessNetworkEditor } from './access-network-editor'
import { EndpointDeviceDetailDrawer } from './device-detail-drawer'
import EndpointResponsePage from './endpoint-response/page'
import { NetworkAccessPage } from './page'
import ProxyConnectionsPage from './proxy-runtime/connections-page'
import VPNDashboardPage from './vpn-dashboard-page'
import VPNDocumentsPage from './vpn-documents-page'

const testState = vi.hoisted(() => ({
  permissionKeys: [] as string[],
  apiResponses: {} as Record<string, unknown>,
  recordedSpecs: [] as Array<{ field: string; spec: unknown }>,
  navigateFn: undefined as undefined | ((to: string) => void),
}))

vi.mock('@visactor/react-vchart', () => ({
  LineChart: ({ spec }: { spec: { seriesField?: string } & Record<string, unknown> }) => {
    const title = String(spec?.yField ?? testState.recordedSpecs.length)
    testState.recordedSpecs.push({ field: title, spec })
    return <div data-testid="vchart-line" />
  },
}))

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
    const sorted = Object.entries(testState.apiResponses).sort((a, b) => b[0].length - a[0].length)
    for (const [prefix, payload] of sorted) {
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
    toolbar,
    toolbarExtra,
  }: {
    columns?: Array<{
      dataIndex?: string | string[]
      key?: string
      render?: (value: unknown, record: Record<string, unknown>, index: number) => ReactNode
    }>
    dataSource?: Array<Record<string, unknown>>
    headerExtra?: ReactNode
    toolbar?: ReactNode
    toolbarExtra?: ReactNode
  }) => (
    <div data-testid="admin-table">
      {headerExtra}
      {toolbar}
      {toolbarExtra}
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
              key={`${String(record.id ?? record.sessionId ?? record.revision ?? record.gatewayId ?? record.name ?? rIndex)}-${column.key ?? String(column.dataIndex)}-${index}`}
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

function NavigatorBridge() {
  const navigate = useNavigate()
  testState.navigateFn = navigate
  return null
}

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
  testState.recordedSpecs = []
  testState.navigateFn = undefined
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

async function renderWithHost(ui: ReactNode, initialEntry = '/network-access/devices') {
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
            <NavigatorBridge />
            {ui}
            <SplitCardDrawerHost />
          </AntdApp>
        </QueryClientProvider>
      </MemoryRouter>,
    )
  })
  await flushUi()
  return { container, root, client }
}

describe('B8b network-access SplitInspector behaviors', () => {
  it('docks AccessNetworkEditor in SplitInspector with sticky footer and pending close guard', async () => {
    const onClose = vi.fn()
    const baseProps = {
      siteId: 'site-1',
      bindings: [],
      bindingsLoading: false,
      blocked: false,
      feedback: null,
      onClose,
      onSave: vi.fn(),
      onPreview: vi.fn(),
    }

    const { root, client } = await renderWithHost(
      <AccessNetworkEditor {...baseProps} pending />,
      '/network-access/settings',
    )

    const host = document.querySelector('[data-testid="network-access-network-editor-inspector"]')
    expect(host).not.toBeNull()
    expect(
      host?.querySelector('.soha-split-card-drawer__footer .soha-network-inspector-footer'),
    ).not.toBeNull()

    const closeBtn = host?.querySelector<HTMLButtonElement>(
      'button.soha-split-card-drawer__close-btn',
    )
    await act(async () => {
      closeBtn?.click()
    })
    expect(onClose).not.toHaveBeenCalled()

    await act(async () => {
      root.render(
        <MemoryRouter initialEntries={['/network-access/settings']}>
          <QueryClientProvider client={client}>
            <AntdApp>
              <NavigatorBridge />
              <AccessNetworkEditor {...baseProps} pending={false} />
              <SplitCardDrawerHost />
            </AntdApp>
          </QueryClientProvider>
        </MemoryRouter>,
      )
    })
    await flushUi()

    const updatedCloseBtn = document.querySelector<HTMLButtonElement>(
      '[data-testid="network-access-network-editor-inspector"] button.soha-split-card-drawer__close-btn',
    )
    await act(async () => {
      updatedCloseBtn?.click()
    })
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('docks EndpointDeviceDetailDrawer with defaultWide toggle and canClose guard', async () => {
    const onClose = vi.fn()
    let blocked = true
    await renderWithHost(
      <EndpointDeviceDetailDrawer
        device={{
          id: 'dev-1',
          name: 'MacBook-Pro',
          ownerUserId: 'usr-1',
          platform: 'darwin',
          deviceType: 'laptop',
          ownershipType: 'company',
          managementState: 'managed',
          status: 'active',
          postureStatus: 'compliant',
          postureVersion: 1,
          lastSeenAt: '2026-12-01T00:00:00Z',
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
        }}
        canClose={() => !blocked}
        onClose={onClose}
      />,
      '/network-access/devices',
    )

    const host = document.querySelector('[data-testid="network-access-device-inspector"]')
    expect(host).not.toBeNull()
    expect(host?.classList.contains('is-wide')).toBe(true)

    const restoreBtn = host?.querySelector<HTMLButtonElement>('button[aria-label="恢复默认宽度"]')
    expect(restoreBtn?.getAttribute('aria-pressed')).toBe('true')
    await act(async () => {
      restoreBtn?.click()
    })
    await flushUi()
    expect(host?.classList.contains('is-wide')).toBe(false)

    const closeBtn = host?.querySelector<HTMLButtonElement>(
      'button.soha-split-card-drawer__close-btn',
    )
    await act(async () => {
      closeBtn?.click()
    })
    expect(onClose).not.toHaveBeenCalled()

    blocked = false
    await act(async () => {
      closeBtn?.click()
    })
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('opens read-only gateway SplitInspector on NetworkAccessPage and resets it on route change', async () => {
    testState.permissionKeys = ['network_access.gateways.view', 'network_access.sites.view']
    testState.apiResponses = {
      '/network-access/gateways': {
        data: [
          {
            id: 'gw-1',
            runtimeId: 'rt-1',
            siteId: 'site-1',
            name: 'Core Gateway',
            administrativeStatus: 'active',
            status: 'online',
            publicEndpointHost: 'gw.example.com',
            publicEndpointPort: 51820,
            overlayCidr: '100.64.0.1/24',
            routingMode: 'routed',
            mtu: 1420,
            persistentKeepaliveSeconds: 25,
            dnsServers: ['100.64.0.1'],
            wireguardPublicKey: 'SECRET_WG_PUB_KEY',
            createdAt: '2026-12-01T00:00:00Z',
            updatedAt: '2026-12-01T00:00:00Z',
          },
        ],
      },
      '/network-access/sites': { data: [] },
    }

    const { container } = await renderWithHost(<NetworkAccessPage />, '/network-access/gateways')
    const viewBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[data-testid="row-actions"] button'),
    ).find((b) => b.textContent?.includes('查看网关详情'))
    expect(viewBtn).toBeTruthy()
    expect(container.textContent).not.toContain('编辑网关')

    await act(async () => {
      viewBtn?.click()
    })
    await flushUi()

    const host = document.querySelector('[data-testid="network-access-gateway-inspector"]')
    expect(host).not.toBeNull()
    expect(host?.textContent).toContain('gw-1')
    expect(host?.textContent).toContain('gw.example.com:51820')
    expect(host?.textContent).not.toContain('SECRET_WG_PUB_KEY')

    await act(async () => {
      testState.navigateFn?.('/network-access/sites')
    })
    await flushUi()

    expect(document.querySelector('[data-testid="network-access-gateway-inspector"]')).toBeNull()
    expect(document.querySelector('.soha-split-card-drawer.is-closed')).not.toBeNull()
  })

  it('enforces 3-way inspector exclusivity and preserves LineChart spec identity on VPNDashboardPage', async () => {
    testState.permissionKeys = [
      'network_access.vpn_dashboard.view',
      'network_access.vpn_profiles.view',
      'network_access.vpn_sessions.view',
      'network_access.vpn_selection_policies.preview',
    ]
    testState.apiResponses = {
      '/network-access/vpn/dashboard': {
        data: {
          from: '2026-12-16T00:00:00Z',
          to: '2026-12-16T01:00:00Z',
          asOf: '2026-12-16T01:00:00Z',
          partial: false,
          telemetryAvailable: true,
          activeSessions: 1,
          availableGateways: 1,
          totalGateways: 1,
          attempts: 10,
          successes: 10,
          series: [
            {
              at: '2026-12-16T00:30:00Z',
              latencyP50Ms: 12,
              latencyP95Ms: 24,
              uploadBytes: 1024,
              downloadBytes: 2048,
              attempts: 5,
              fallbacks: 0,
            },
          ],
          gateways: [],
          sessions: [
            {
              sessionId: 'sess-1',
              decisionId: 'dec-1',
              subjectId: 'usr-1',
              deviceId: 'dev-1',
              profileName: 'Corp VPN',
              selection: 'auto',
              gatewayName: 'gw-1',
              mode: 'split',
              tunnelIP: '10.9.0.2',
              state: 'connected',
              lastHandshakeAt: '2026-12-16T00:59:00Z',
            },
          ],
          decisions: [],
        },
      },
      '/network-access/vpn/profiles': { data: [] },
      '/network-access/vpn/decisions/dec-1': {
        data: {
          id: 'dec-1',
          profileRevision: 1,
          selectionPolicyRevision: 1,
          strategy: 'latency',
          state: 'selected',
          reasonCode: 'lowest_rtt',
          createdAt: '2026-12-16T00:30:00Z',
          updatedAt: '2026-12-16T00:30:00Z',
          candidates: [],
        },
      },
      '/network-access/sessions/sess-1/vpn-revocation': { data: { revocation: null } },
    }

    const { container } = await renderWithHost(
      <VPNDashboardPage />,
      '/network-access/vpn/dashboard',
    )

    const trendsTab = Array.from(container.querySelectorAll<HTMLElement>('[role="tab"]')).find(
      (tab) => tab.textContent?.includes('趋势'),
    )
    expect(trendsTab).toBeTruthy()
    await act(async () => {
      trendsTab?.click()
    })
    await flushUi()

    const initialSpecs = testState.recordedSpecs.slice(0, 6).map((item) => item.spec)
    expect(initialSpecs.length).toBe(6)

    const previewBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(
      (b) => b.textContent?.includes('模拟选择'),
    )
    await act(async () => {
      previewBtn?.click()
    })
    await flushUi()

    expect(
      document.querySelector('[data-testid="network-access-vpn-preview-inspector"]'),
    ).not.toBeNull()
    expect(document.querySelectorAll('.soha-split-card-drawer__inner').length).toBe(1)
    expect(testState.recordedSpecs).toHaveLength(6)

    const sessionsTab = Array.from(container.querySelectorAll<HTMLElement>('[role="tab"]')).find(
      (tab) => tab.textContent?.includes('当前与历史会话'),
    )
    await act(async () => {
      sessionsTab?.click()
    })
    await flushUi()

    const detailBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[data-testid="row-actions"] button'),
    ).find((b) => b.textContent?.includes('连接详情'))
    await act(async () => {
      detailBtn?.click()
    })
    await flushUi()

    expect(
      document.querySelector('[data-testid="network-access-vpn-decision-inspector"]'),
    ).not.toBeNull()
    expect(
      document.querySelector('[data-testid="network-access-vpn-preview-inspector"]'),
    ).toBeNull()
    expect(document.querySelectorAll('.soha-split-card-drawer__inner').length).toBe(1)

    const revokeBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[data-testid="row-actions"] button'),
    ).find((b) => b.textContent?.includes('撤销与限制'))
    await act(async () => {
      revokeBtn?.click()
    })
    await flushUi()

    expect(
      document.querySelector('[data-testid="network-access-vpn-revocation-inspector"]'),
    ).not.toBeNull()
    expect(
      document.querySelector('[data-testid="network-access-vpn-decision-inspector"]'),
    ).toBeNull()
    expect(document.querySelectorAll('.soha-split-card-drawer__inner').length).toBe(1)

    await act(async () => {
      trendsTab?.click()
    })
    await flushUi()
    expect(testState.recordedSpecs).toHaveLength(6)
    testState.recordedSpecs.forEach((entry, idx) => {
      expect(entry.spec).toBe(initialSpecs[idx])
    })
  })

  it('docks EndpointResponsePage inspectors and clears inactive portals when switching tabs', async () => {
    testState.permissionKeys = [
      'network_access.endpoint_response_policies.view',
      'network_access.endpoint_response_events.view',
    ]
    testState.apiResponses = {
      '/network-access/endpoint-response-policies/pol-1/revisions': { data: [] },
      '/network-access/endpoint-response-policies': {
        data: [
          {
            id: 'pol-1',
            revision: 2,
            publishedRevision: 1,
            configuration: {
              name: 'Isolate Offline Endpoint',
              enabled: true,
              siteIds: ['site-1'],
              deviceStatuses: ['active'],
              steps: [],
            },
            createdAt: '2026-12-01T00:00:00Z',
            updatedAt: '2026-12-01T00:00:00Z',
          },
        ],
      },
      '/network-access/endpoint-response-events/evt-1': {
        data: {
          id: 'evt-1',
          policyId: 'pol-1',
          policyRevision: 1,
          deviceId: 'dev-1',
          subjectId: 'usr-1',
          sessionId: 'sess-1',
          nasId: 'nas-1',
          signal: 'service_unavailable',
          status: 'active',
          stage: 0,
          action: 'quarantine',
          notificationState: 'delivered',
          commandIds: [],
          restrictionEpoch: 1,
          triggeredAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
        },
      },
      '/network-access/endpoint-response-events': {
        data: [
          {
            id: 'evt-1',
            policyId: 'pol-1',
            policyRevision: 1,
            deviceId: 'dev-1',
            subjectId: 'usr-1',
            sessionId: 'sess-1',
            nasId: 'nas-1',
            signal: 'service_unavailable',
            status: 'active',
            stage: 0,
            action: 'quarantine',
            notificationState: 'delivered',
            commandIds: [],
            restrictionEpoch: 1,
            triggeredAt: '2026-12-01T00:00:00Z',
            updatedAt: '2026-12-01T00:00:00Z',
          },
        ],
      },
    }

    const { container } = await renderWithHost(
      <EndpointResponsePage />,
      '/network-access/endpoint-response',
    )

    const detailBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[data-testid="row-actions"] button'),
    ).find((b) => b.textContent?.includes('查看与预览'))
    expect(detailBtn).toBeTruthy()
    await act(async () => {
      detailBtn?.click()
    })
    await flushUi()

    expect(
      document.querySelector('[data-testid="network-access-response-policy-inspector"]'),
    ).not.toBeNull()
    expect(document.querySelectorAll('.soha-split-card-drawer__inner').length).toBe(1)

    const eventsTab = Array.from(container.querySelectorAll<HTMLElement>('[role="tab"]')).find(
      (tab) => tab.textContent?.includes('会话处置'),
    )
    await act(async () => {
      eventsTab?.click()
    })
    await flushUi()

    expect(
      document.querySelector('[data-testid="network-access-response-policy-inspector"]'),
    ).toBeNull()

    const viewEventBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[data-testid="row-actions"] button'),
    ).find((b) => b.textContent?.includes('查看会话处置'))
    expect(viewEventBtn).toBeTruthy()
    await act(async () => {
      viewEventBtn?.click()
    })
    await flushUi()

    expect(
      document.querySelector('[data-testid="network-access-response-event-inspector"]'),
    ).not.toBeNull()
    expect(document.querySelectorAll('.soha-split-card-drawer__inner').length).toBe(1)
  })

  it('docks VPNDocumentsPage revision history inside SplitInspector', async () => {
    testState.permissionKeys = ['network_access.vpn_profiles.view']
    testState.apiResponses = {
      '/network-access/vpn/profiles/prof-1/revisions': {
        data: [
          {
            revision: 2,
            createdBy: 'admin',
            createdAt: '2026-12-01T00:00:00Z',
            configuration: { name: 'Default Profile' },
          },
        ],
      },
      '/network-access/vpn/profiles': {
        data: [
          {
            id: 'prof-1',
            revision: 2,
            publishedRevision: 1,
            configuration: {
              name: 'Default Profile',
              mode: 'split',
              dnsMode: 'system',
              mtu: 1420,
              failClosed: false,
            },
            createdAt: '2026-12-01T00:00:00Z',
            updatedAt: '2026-12-01T00:00:00Z',
          },
        ],
      },
    }

    const vpn = await renderWithHost(<VPNDocumentsPage />, '/network-access/vpn/profiles')
    const revBtn = Array.from(
      vpn.container.querySelectorAll<HTMLButtonElement>('[data-testid="row-actions"] button'),
    ).find((b) => b.textContent?.includes('修订与回滚'))
    expect(revBtn).toBeTruthy()
    await act(async () => {
      revBtn?.click()
    })
    await flushUi()

    expect(
      document.querySelector('[data-testid="network-access-vpn-history-inspector"]'),
    ).not.toBeNull()
  })

  it('opens read-only ProxyConnectionsPage SplitInspector while hiding disconnect without permission or epoch match', async () => {
    const baseResponses = {
      '/network-access/proxy-instances/inst-1/traffic': {
        supported: false,
        samples: [],
      },
      '/network-access/proxy-instances': {
        items: [
          {
            id: 'inst-1',
            name: 'edge-proxy',
            engine: 'mihomo',
            status: 'online',
            enabled: true,
            desiredRevision: 3,
            observedRevision: 3,
            processEpoch: 'epoch-1',
            capabilities: ['traffic', 'connections', 'close_connection'],
            createdAt: '2026-12-01T00:00:00Z',
            updatedAt: '2026-12-01T00:00:00Z',
          },
        ],
      },
    }

    testState.permissionKeys = [
      'network_access.proxy_instances.view',
      'network_access.proxy_connections.view',
    ]
    testState.apiResponses = {
      ...baseResponses,
      '/network-access/proxy-instances/inst-1/connections': {
        instanceId: 'inst-1',
        state: 'available',
        processEpoch: 'epoch-1',
        freshness: 'fresh',
        observedAt: '2026-12-16T00:00:00Z',
        totalActive: 1,
        returnedCount: 1,
        truncated: false,
        connections: [
          {
            id: 'conn-99',
            destination: 'api.internal:443',
            network: 'tcp',
            uploadBytes: 512,
            downloadBytes: 1024,
            startedAt: '2026-12-16T00:00:00Z',
            processEpoch: 'epoch-1',
          },
        ],
      },
    }

    const proxyNoClose = await renderWithHost(
      <ProxyConnectionsPage />,
      '/network-access/proxy-connections',
    )
    const connBtns = Array.from(
      proxyNoClose.container.querySelectorAll<HTMLButtonElement>(
        '[data-testid="row-actions"] button',
      ),
    )
    expect(connBtns.some((b) => b.textContent?.includes('断开'))).toBe(false)
    const viewConnBtn = connBtns.find((b) => b.textContent?.includes('查看详情'))
    expect(viewConnBtn).toBeTruthy()

    await act(async () => {
      viewConnBtn?.click()
    })
    await flushUi()

    const connHost = document.querySelector(
      '[data-testid="network-access-proxy-connection-inspector"]',
    )
    expect(connHost).not.toBeNull()
    expect(connHost?.textContent).toContain('conn-99')
    expect(connHost?.textContent).toContain('api.internal:443')
    expect(connHost?.textContent).not.toContain('断开')

    await act(async () => {
      roots.splice(0).forEach((root) => root.unmount())
    })
    useSplitCardDrawerStore.getState().resetSplitCard()
    document.body.innerHTML = ''

    testState.permissionKeys = [
      'network_access.proxy_instances.view',
      'network_access.proxy_connections.view',
      'network_access.proxy_connections.close',
    ]
    testState.apiResponses = {
      ...baseResponses,
      '/network-access/proxy-instances/inst-1/connections': {
        instanceId: 'inst-1',
        state: 'available',
        processEpoch: 'stale-epoch',
        freshness: 'fresh',
        observedAt: '2026-12-16T00:00:00Z',
        totalActive: 1,
        returnedCount: 1,
        truncated: false,
        connections: [
          {
            id: 'conn-100',
            destination: 'db.internal:5432',
            network: 'tcp',
            uploadBytes: 128,
            downloadBytes: 256,
            startedAt: '2026-12-16T00:00:00Z',
            processEpoch: 'stale-epoch',
          },
        ],
      },
    }

    const proxyMismatch = await renderWithHost(
      <ProxyConnectionsPage />,
      '/network-access/proxy-connections',
    )
    const mismatchBtns = Array.from(
      proxyMismatch.container.querySelectorAll<HTMLButtonElement>(
        '[data-testid="row-actions"] button',
      ),
    )
    expect(mismatchBtns.some((b) => b.textContent?.includes('断开'))).toBe(false)
    const viewMismatchBtn = mismatchBtns.find((b) => b.textContent?.includes('查看详情'))
    expect(viewMismatchBtn).toBeTruthy()

    await act(async () => {
      viewMismatchBtn?.click()
    })
    await flushUi()

    const mismatchHost = document.querySelector(
      '[data-testid="network-access-proxy-connection-inspector"]',
    )
    expect(mismatchHost).not.toBeNull()
    expect(mismatchHost?.textContent).toContain('conn-100')
    expect(mismatchHost?.textContent).toContain('db.internal:5432')
    expect(mismatchHost?.textContent).not.toContain('断开')
  })
})
