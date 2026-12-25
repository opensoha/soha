/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, useEffect, useState, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  SplitCardDrawerHost,
  SplitInspector,
  useSplitCardDrawerStore,
} from '@/components/split-card-drawer'
import { usePreferencesStore } from '@/stores/preferences-store'
import { AlertsPage } from './alerts/page'
import { DashboardMetricSeries } from './dashboards/detail-page'
import { EventsPage } from './events/page'
import { LogExplorer } from './logs/log-explorer'
import { OnCallBoardPage } from './oncall/board-page'
import { ObservabilityServicesPage } from './signals/services-page'
import { ObservabilityTracesPage } from './signals/traces-page'

const navigateMock = vi.hoisted(() => vi.fn())
const lineChartSpy = vi.hoisted(() => ({
  mountCount: 0,
  unmountCount: 0,
  specs: [] as unknown[],
}))

const testState = vi.hoisted(() => ({
  permissionKeys: [] as string[],
  apiResponses: {} as Record<string, unknown>,
  apiPostHandlers: {} as Record<string, (body: unknown) => unknown>,
  breakpoints: { xs: true, sm: true, md: true, lg: true, xl: true } as Record<string, boolean>,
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

vi.mock('@visactor/react-vchart', () => ({
  LineChart: ({ spec }: { spec: unknown }) => {
    lineChartSpy.specs.push(spec)
    useEffect(() => {
      lineChartSpy.mountCount += 1
      return () => {
        lineChartSpy.unmountCount += 1
      }
    }, [])
    return <div data-testid="mock-vchart-line" />
  },
}))

vi.mock('@/i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/i18n')>()),
  useI18n: () => ({
    localeCode: 'zh_CN' as const,
    t: (_key: string, fallback?: string) => fallback ?? _key,
  }),
}))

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
  const resolvePost = async (path: string, body: unknown) => {
    for (const [prefix, handler] of Object.entries(testState.apiPostHandlers)) {
      if (path === prefix || path.startsWith(prefix)) {
        return handler(body)
      }
    }
    return { data: {} }
  }
  return {
    ...actual,
    api: {
      get: vi.fn(resolvePath),
      getEnvelope: vi.fn(resolvePath),
      post: vi.fn(resolvePost),
      postWithSignal: vi.fn((path: string, body: unknown) => resolvePost(path, body)),
      put: vi.fn(async () => ({ data: {} })),
      delete: vi.fn(async () => ({ data: {} })),
    },
  }
})

vi.mock('@/features/copilot', () => ({
  encodeAIContextForElement: () => '{}',
  getAIWorkbenchPathForMode: () => '/ai',
  useAIPageContext: vi.fn(),
}))

vi.mock('@/features/platform', () => ({
  podQueries: {
    detail: () => ({
      queryKey: ['mock-pod-detail'],
      queryFn: async () => ({ containers: [] }),
    }),
  },
}))

vi.mock('@/components/platform-scope-toolbar', () => ({
  PlatformScopeToolbar: () => null,
}))

vi.mock('@/stores/platform-scope-store', () => ({
  usePlatformScopeStore: () => ({ clusterId: null, namespace: null }),
}))

vi.mock('@/features/auth', () => ({
  buildSameOriginStreamURL: (url: string) => url,
  hasPermission: (_snapshot: { permissionKeys?: string[] } | undefined, permission: string) =>
    testState.permissionKeys.includes(permission),
  usePermissionSnapshot: () => ({
    isEnabled: true,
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
    expandedRowRender,
  }: {
    columns?: Array<{
      dataIndex?: string | string[]
      key?: string
      render?: (value: unknown, record: Record<string, unknown>) => ReactNode
    }>
    dataSource?: Array<Record<string, unknown>>
    expandedRowRender?: (record: Record<string, unknown>) => ReactNode
  }) => (
    <div data-testid="admin-table">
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
              key={`${String(record.id ?? record.spanId ?? rIndex)}-${column.key ?? String(column.dataIndex)}-${index}`}
            >
              {column.render ? column.render(val, record) : (val as ReactNode)}
            </div>
          )
        }),
      )}
      {dataSource[0] && expandedRowRender ? expandedRowRender(dataSource[0]) : null}
    </div>
  ),
}))

const roots: Array<ReturnType<typeof createRoot>> = []

function LocationProbe() {
  const location = useLocation()
  return <output data-testid="location">{`${location.pathname}${location.search}`}</output>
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
  testState.apiPostHandlers = {}
  testState.breakpoints = { xs: true, sm: true, md: true, lg: true, xl: true }
  lineChartSpy.mountCount = 0
  lineChartSpy.unmountCount = 0
  lineChartSpy.specs = []
  navigateMock.mockReset()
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

async function renderWithHost(ui: ReactNode, initialEntry = '/monitoring-workbench') {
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
            <LocationProbe />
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

describe('B7 observability SplitInspector & chart stability', () => {
  it('docks AlertEventDetailDrawer in SplitCardDrawerHost with body actions, permission gating, and full-page navigation', async () => {
    testState.apiResponses = {
      '/alert-events/evt-1': {
        data: {
          id: 'evt-1',
          ruleId: 'rule-1',
          title: 'CPU High',
          severity: 'critical',
          status: 'firing',
          sourceType: 'prometheus',
          sourceSystem: 'Prometheus',
          clusterId: 'cluster-a',
          namespace: 'prod',
          summary: 'CPU usage above 95%',
          startsAt: '2026-12-01T00:00:00Z',
          lastSeenAt: '2026-12-01T00:05:00Z',
          labels: { service: 'api-gateway' },
          annotations: { runbook: 'https://ops.local/cpu' },
        },
      },
      '/alert-events': {
        data: [
          {
            id: 'evt-1',
            ruleId: 'rule-1',
            title: 'CPU High',
            severity: 'critical',
            status: 'firing',
            sourceType: 'prometheus',
            sourceSystem: 'Prometheus',
            clusterId: 'cluster-a',
            namespace: 'prod',
            summary: 'CPU usage above 95%',
            startsAt: '2026-12-01T00:00:00Z',
            lastSeenAt: '2026-12-01T00:05:00Z',
          },
        ],
      },
      '/alert-rules/rule-1': {
        data: {
          id: 'rule-1',
          name: 'CPU High Rule',
          type: 'metric',
          enabled: true,
          severity: 'critical',
          notificationPolicyId: 'policy-1',
          healingPolicyIds: ['heal-1'],
        },
      },
      '/alert-rule-runs?ruleId=rule-1': { items: [] },
      '/healing-runs?eventId=evt-1': { data: [] },
      '/notification-policies/policy-1/preview?eventId=evt-1': { data: [] },
      '/alert-delivery-logs?alertId=evt-1': { data: [] },
    }

    const container = await renderWithHost(<AlertsPage />, '/monitoring-workbench/alerts')
    const openBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('查看告警详情'),
    )
    expect(openBtn).toBeTruthy()
    await act(async () => {
      openBtn?.click()
    })
    await flushUi(14)

    const host = document.querySelector('[data-testid="alert-event-drawer"]')
    expect(host).not.toBeNull()
    expect(host?.textContent).toContain('CPU High')
    expect(host?.querySelector('button[aria-label="恢复默认宽度"]')).not.toBeNull()
    expect(
      host?.querySelector('.soha-split-card-drawer__body .soha-alert-inspector-actions'),
    ).not.toBeNull()
    expect(
      host?.querySelector('.soha-split-card-drawer__actions .soha-alert-inspector-actions'),
    ).toBeNull()

    const headerActionButtons = Array.from(
      host?.querySelectorAll('.soha-split-card-drawer__actions button') ?? [],
    ).map((b) => b.getAttribute('aria-label'))
    expect(headerActionButtons).toEqual(['恢复默认宽度', '在详情页打开', '关闭右侧卡片'])

    const bodyText = host?.querySelector('.soha-alert-inspector-actions')?.textContent ?? ''
    expect(bodyText).not.toContain('确认')
    expect(bodyText).not.toContain('恢复')
    expect(bodyText).not.toContain('发起自愈')

    const fullBtn = host?.querySelector<HTMLButtonElement>('button[aria-label="在详情页打开"]')
    await act(async () => {
      fullBtn?.click()
    })
    await flushUi()

    expect(navigateMock).toHaveBeenCalledWith('/monitoring-workbench/alerts/evt-1')
    expect(document.querySelector('[data-testid="alert-event-drawer"]')).toBeNull()
  })

  it('inspects EventsPage rows in a 400px SplitInspector without fabricating empty payloads', async () => {
    testState.apiResponses = {
      '/events': {
        data: [
          {
            id: 'ev-with-payload',
            source: 'alertmanager',
            category: 'alert',
            severity: 'warning',
            clusterId: 'cluster-a',
            namespace: 'default',
            summary: 'Memory pressure',
            payload: { pod: 'web-0', percent: 91 },
            occurredAt: '2026-12-01T01:00:00Z',
          },
          {
            id: 'ev-empty-payload',
            source: 'scheduler',
            category: 'schedule',
            severity: 'info',
            summary: 'Pod scheduled',
            occurredAt: '2026-12-01T01:05:00Z',
          },
        ],
      },
    }

    const container = await renderWithHost(<EventsPage />, '/monitoring-workbench/events')
    const inspectBtns = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[data-testid="row-actions"] button'),
    ).filter((b) => b.textContent?.includes('查看事件详情'))
    expect(inspectBtns).toHaveLength(2)
    await act(async () => {
      inspectBtns[0]?.click()
    })
    await flushUi()

    const host = document.querySelector('[data-testid="observability-event-inspector"]')
    expect(host).not.toBeNull()
    expect(host?.querySelector('button[aria-label="加宽分栏"]')).not.toBeNull()
    expect(host?.textContent).toContain('Memory pressure')
    expect(host?.textContent).toContain('"pod": "web-0"')

    await act(async () => {
      inspectBtns[1]?.click()
    })
    await flushUi()

    expect(host?.textContent).toContain('Pod scheduled')
    expect(host?.textContent).toContain('无附加 Payload')
    expect(host?.textContent).not.toContain('"pod": "web-0"')
  })

  it('opens OnCallBoardPage day details in a 400px SplitInspector with permission gating', async () => {
    testState.apiResponses = {
      '/oncall/schedules': {
        data: [{ id: 'sch-1', name: '核心值班', timezone: 'Asia/Shanghai', enabled: true }],
      },
      '/oncall/rotations': {
        data: [
          {
            id: 'rot-1',
            scheduleId: 'sch-1',
            name: '主轮值',
            mode: 'weekly',
            participants: ['alice', 'bob'],
            enabled: true,
          },
        ],
      },
      '/oncall/tasks': { data: [] },
      '/access/users': { data: [{ id: 'alice', username: 'alice', displayName: 'Alice' }] },
    }

    const container = await renderWithHost(<OnCallBoardPage />, '/monitoring-workbench/oncall')
    const dayCell = container.querySelector<HTMLElement>('.ant-picker-cell-in-view')
    expect(dayCell).not.toBeNull()
    await act(async () => {
      dayCell?.click()
    })
    await flushUi()

    const host = document.querySelector('[data-testid="oncall-day-inspector"]')
    expect(host).not.toBeNull()
    expect(host?.querySelector('button[aria-label="加宽分栏"]')).not.toBeNull()
    expect(host?.textContent).toContain('核心值班')
    expect(host?.textContent).toContain('主轮值')
    expect(host?.textContent).not.toContain('覆盖当日')

    const closeBtn = host?.querySelector<HTMLButtonElement>('button[aria-label="关闭右侧卡片"]')
    await act(async () => {
      closeBtn?.click()
    })
    await flushUi()
    expect(document.querySelector('[data-testid="oncall-day-inspector"]')).toBeNull()
  })

  it('docks ObservabilityServicesPage inspector with native dependency table and wide toggle', async () => {
    const service = {
      id: 'checkout',
      name: 'checkout',
      displayName: 'Checkout API',
      namespace: 'apps',
      status: 'healthy',
      instances: [{ id: 'inst-1' }],
      endpoints: [{ name: 'http-8080', status: 'healthy' }],
    }
    testState.apiResponses = {
      '/observability/services/checkout/topology': {
        data: {
          beta: true,
          edges: [
            {
              sourceServiceId: 'checkout',
              targetServiceId: 'payments',
              status: 'healthy',
              requestRate: 12.5,
              errorRate: 0.01,
              latencyP95Ms: 42.3,
            },
          ],
          nodes: [],
        },
        meta: { state: 'success' },
      },
      '/observability/services/checkout': {
        data: service,
        meta: { state: 'success' },
      },
      '/observability/services': {
        items: [service],
        meta: { state: 'success' },
      },
    }

    const container = await renderWithHost(
      <ObservabilityServicesPage />,
      '/monitoring-workbench/services',
    )
    const serviceBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('Checkout API'),
    )
    expect(serviceBtn).toBeTruthy()
    await act(async () => {
      serviceBtn?.click()
    })
    await flushUi()

    const host = document.querySelector('[data-testid="observability-service-inspector"]')
    expect(host).not.toBeNull()
    expect(host?.querySelector('table[aria-label="服务依赖数据表"]')?.textContent).toContain(
      'payments',
    )

    const restoreBtn = host?.querySelector<HTMLButtonElement>('button[aria-label="恢复默认宽度"]')
    expect(restoreBtn?.getAttribute('aria-pressed')).toBe('true')
    await act(async () => {
      restoreBtn?.click()
    })
    await flushUi()
    const widenBtn = host?.querySelector<HTMLButtonElement>('button[aria-label="加宽分栏"]')
    expect(widenBtn?.getAttribute('aria-pressed')).toBe('false')
  })

  it('opens ObservabilityTracesPage Span quick-inspect with tags, waterfall, and correlated log link', async () => {
    testState.apiPostHandlers = {
      '/observability/traces/query': () => ({
        data: {
          backendType: 'jaeger',
          dataSourceId: 'jaeger-main',
          meta: { state: 'success' },
          services: ['checkout'],
          spans: [
            {
              traceId: 'trace-abc',
              spanId: 'span-1',
              parentSpanId: 'span-0',
              service: 'checkout',
              operation: 'POST /orders',
              startTime: '2026-12-01T02:00:00Z',
              durationMs: 88.4,
              error: true,
              tags: { 'http.status_code': '502' },
            },
          ],
        },
      }),
    }

    const container = await renderWithHost(
      <ObservabilityTracesPage />,
      '/monitoring-workbench/traces?dataSourceId=jaeger-main&cluster=cluster-a&namespace=apps&service=checkout&traceId=trace-abc&from=2026-12-01T01%3A45%3A00Z&to=2026-12-01T02%3A15%3A00Z',
    )

    const inspectBtn = Array.from(
      container.querySelectorAll<HTMLButtonElement>('[data-testid="row-actions"] button'),
    ).find((b) => b.textContent?.includes('在分栏查看 Span'))
    expect(inspectBtn).toBeTruthy()
    await act(async () => {
      inspectBtn?.click()
    })
    await flushUi()

    const host = document.querySelector('[data-testid="observability-trace-inspector"]')
    expect(host).not.toBeNull()
    expect(host?.textContent).toContain('trace-abc')
    expect(host?.textContent).toContain('span-1')
    expect(host?.textContent).toContain('502')
    expect(host?.querySelector('.soha-trace-inspector-waterfall')).not.toBeNull()

    const logsBtn = Array.from(host?.querySelectorAll('button') ?? []).find((b) =>
      b.textContent?.includes('关联日志'),
    )
    expect(logsBtn).toBeTruthy()
    await act(async () => {
      logsBtn?.click()
    })
    await flushUi()

    expect(navigateMock).toHaveBeenCalledTimes(1)
    const navigatedUrl = String(navigateMock.mock.calls[0]?.[0] ?? '')
    expect(navigatedUrl).toContain('/monitoring-workbench/logs?')
    expect(navigatedUrl).toContain('traceId=trace-abc')
    expect(navigatedUrl).toContain('spanId=span-1')
  })

  it('opens LogExplorer inspector only in standalone mode and omits it when embedded', async () => {
    testState.apiPostHandlers = {
      '/clusters/': () => ({
        data: {
          mode: 'history',
          entries: [
            {
              timestamp: '2026-12-01T03:00:00Z',
              severity: 'error',
              message: 'upstream timeout on /v1/pay',
              traceId: 'trace-log-1',
              spanId: 'span-log-1',
              source: { domain: 'kubernetes', podName: 'pay-0', containerName: 'pay' },
            },
          ],
          meta: { state: 'success' },
        },
      }),
      '/docker/projects/': () => ({
        data: {
          mode: 'live',
          entries: [
            {
              timestamp: '2026-12-01T03:00:00Z',
              severity: 'info',
              message: 'embedded docker line',
              source: { domain: 'docker', serviceName: 'web' },
            },
          ],
          meta: { state: 'success' },
        },
      }),
    }

    const standalone = await renderWithHost(
      <LogExplorer autoStart clusterId="cluster-a" namespace="prod" />,
      '/monitoring-workbench/logs',
    )
    const submitBtn = Array.from(standalone.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('查询日志'),
    )
    if (submitBtn && !standalone.querySelector('.soha-log-result-row')) {
      await act(async () => {
        submitBtn.click()
      })
      await flushUi()
    }
    const detailsEl = standalone.querySelector<HTMLDetailsElement>('.soha-log-result-row')
    expect(detailsEl).not.toBeNull()
    if (detailsEl) detailsEl.open = true
    const splitBtn = Array.from(standalone.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('在分栏查看'),
    )
    expect(splitBtn).toBeTruthy()
    await act(async () => {
      splitBtn?.click()
    })
    await flushUi()

    const host = document.querySelector('[data-testid="observability-log-inspector"]')
    expect(host).not.toBeNull()
    expect(host?.textContent).toContain('upstream timeout on /v1/pay')
    expect(host?.textContent).toContain('trace-log-1')

    await act(async () => {
      roots.splice(0).forEach((r) => r.unmount())
    })
    useSplitCardDrawerStore.getState().resetSplitCard()
    document.body.innerHTML = ''

    const embedded = await renderWithHost(
      <LogExplorer
        autoStart
        embedded
        preset={{ source: 'docker', dockerProjectId: 'proj-1', dockerService: 'web' }}
        target={{ kind: 'docker', projectId: 'proj-1', serviceName: 'web' }}
      />,
      '/compute/runtimes/projects/proj-1',
    )
    expect(embedded.textContent).toContain('embedded docker line')
    expect(document.querySelector('[data-testid="observability-log-inspector"]')).toBeNull()
  })

  it('keeps DashboardMetricSeries LineChart mounted with identical spec across data table and SplitInspector toggles', async () => {
    const series = [
      {
        key: 'cpu',
        label: 'CPU 使用率',
        latest: 42.5,
        unit: '%',
        points: [
          { timestamp: '2026-12-01T00:00:00Z', value: 40 },
          { timestamp: '2026-12-01T00:05:00Z', value: 42.5 },
        ],
      },
    ]

    function Harness() {
      const [inspectorOpen, setInspectorOpen] = useState(false)
      return (
        <div>
          <button
            type="button"
            data-testid="toggle-sibling-inspector"
            onClick={() => setInspectorOpen((prev) => !prev)}
          >
            切换分栏
          </button>
          <DashboardMetricSeries panelType="timeseries" series={series} />
          <SplitInspector
            dataTestId="dashboard-sibling-inspector"
            onClose={() => setInspectorOpen(false)}
            open={inspectorOpen}
            title="同页分栏"
          >
            <div>分栏内容</div>
          </SplitInspector>
        </div>
      )
    }

    const container = await renderWithHost(<Harness />, '/monitoring-workbench/dashboards/d-1')
    expect(lineChartSpy.mountCount).toBe(1)
    expect(lineChartSpy.unmountCount).toBe(0)
    const initialSpec = lineChartSpy.specs[0]

    const details = container.querySelector<HTMLDetailsElement>('.soha-dashboard-data-details')
    expect(details).not.toBeNull()
    await act(async () => {
      if (details) {
        details.open = true
        details.dispatchEvent(new Event('toggle'))
      }
    })
    await flushUi()

    const toggleBtn = container.querySelector<HTMLButtonElement>(
      '[data-testid="toggle-sibling-inspector"]',
    )
    await act(async () => {
      toggleBtn?.click()
    })
    await flushUi()
    expect(document.querySelector('[data-testid="dashboard-sibling-inspector"]')).not.toBeNull()

    await act(async () => {
      toggleBtn?.click()
    })
    await flushUi()

    expect(lineChartSpy.mountCount).toBe(1)
    expect(lineChartSpy.unmountCount).toBe(0)
    expect(lineChartSpy.specs).toHaveLength(1)
    expect(Object.is(lineChartSpy.specs[0], initialSpec)).toBe(true)
  })
})
