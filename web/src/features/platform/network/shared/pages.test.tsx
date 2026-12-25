/** @vitest-environment jsdom */

import { act } from 'react'
import type { ReactNode } from 'react'
import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { parse } from 'yaml'
import { IngressDetailPage } from '../ingresses/detail-page'
import { NetworkIngressesPage } from '../ingresses/list-page'
import { ServiceDetailPage } from '../services/detail-page'
import { NetworkServicesPage } from '../services/list-page'

const testState = vi.hoisted(() => ({
  responses: {} as Record<string, unknown>,
  scope: {
    clusterId: 'cluster-a' as string | null,
    namespace: 'team-a' as string | null,
    setClusterId: vi.fn(),
    setNamespace: vi.fn(),
  },
}))

const apiMocks = vi.hoisted(() => ({
  delete: vi.fn(),
  get: vi.fn((path: string) => Promise.resolve({ data: testState.responses[path] ?? [] })),
  getEnvelope: vi.fn((path: string) =>
    Promise.resolve(
      testState.responses[path] ?? {
        items: [],
        total: 0,
        totalReferences: 0,
        failed: 0,
        expiring30: 0,
        expiring7: 0,
        certificateLifecycle: true,
        observedAt: '2026-12-01T00:00:00Z',
        partial: false,
      },
    ),
  ),
  post: vi.fn((path: string, _body?: unknown) =>
    Promise.resolve({ data: testState.responses[path] ?? {} }),
  ),
  put: vi.fn((path: string, _body?: { content: string }) =>
    Promise.resolve({ data: testState.responses[path] ?? {} }),
  ),
}))

let cachedScopeKey = ''
let cachedResourceNamespaces: Record<string, string[] | 'all'> = {}
function getTestScope() {
  const { clusterId, namespace } = testState.scope
  const key = `${clusterId ?? ''}::${namespace ?? ''}`
  if (key !== cachedScopeKey) {
    cachedScopeKey = key
    const val: string[] | 'all' = namespace ? [namespace] : 'all'
    cachedResourceNamespaces = clusterId
      ? {
          [`${clusterId}::network:services`]: val,
          [`${clusterId}::network:ingresses`]: val,
        }
      : {}
  }
  return {
    ...testState.scope,
    resourceNamespaces: cachedResourceNamespaces,
    setResourceNamespaces: vi.fn(),
  }
}

vi.mock('@/stores/platform-scope-store', () => ({
  usePlatformScopeStore: () => getTestScope(),
}))

vi.mock('@/services/api-client', () => ({ api: apiMocks }))

vi.mock('@/features/auth', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/features/auth')>()),
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: [
          'platform.network.services.view',
          'platform.network.ingresses.view',
          'platform.network.ingresses.update',
          'platform.network.services.update',
          'platform.workloads.overview.view',
          'platform.pods.view',
          'platform.nodes.view',
        ],
      },
    },
  }),
}))

vi.mock('@/features/copilot', () => ({
  encodeAIContextForElement: () => 'ai-context',
  useAIPageContext: () => undefined,
}))

vi.mock('@/components/resource-events-timeline', () => ({
  ResourceEventsTimeline: () => <div data-testid="events-timeline" />,
}))

vi.mock('@/components/resource-metrics-panel', () => ({
  ResourceMetricsPanel: () => <div data-testid="metrics-panel" />,
}))

vi.mock('@/components/k8s-yaml-editor', () => ({
  K8sYamlEditor: () => <div data-testid="yaml-editor" />,
}))

vi.mock('@/components/admin-table', () => ({
  AdminTable: ({
    columns,
    dataSource,
    empty,
    headerExtra,
    localSorting,
    pageSize,
    paginationSummary,
    title,
    viewportScroll,
    virtual,
  }: {
    columns: Array<Record<string, any>>
    dataSource: Array<Record<string, any>>
    empty?: ReactNode
    headerExtra?: ReactNode
    localSorting?: boolean
    pageSize?: number
    paginationSummary?: ReactNode
    title?: ReactNode
    viewportScroll?: boolean
    virtual?: boolean
  }) => (
    <div
      data-page-size={pageSize}
      data-testid="admin-table"
      data-local-sorting={localSorting}
      data-viewport-scroll={viewportScroll}
      data-virtual={virtual}
    >
      {title ? <div data-testid="table-title">{title}</div> : null}
      {headerExtra ? <div data-testid="header-extra">{headerExtra}</div> : null}
      {paginationSummary ? <div data-testid="pagination-summary">{paginationSummary}</div> : null}
      <div data-testid="row-count">{dataSource.length}</div>
      {dataSource.length === 0 ? <div data-testid="empty">{empty}</div> : null}
      {dataSource.map((record, rowIndex) => (
        <div key={`${record.name}-${rowIndex}`} data-testid={`row-${rowIndex}`}>
          {columns.map((column, columnIndex) => {
            const value =
              typeof column.dataIndex === 'string' ? record[column.dataIndex] : undefined
            const content =
              typeof column.render === 'function' ? column.render(value, record, rowIndex) : value
            return (
              <div key={`${String(column.dataIndex)}-${columnIndex}`}>
                {content == null ? '' : content}
              </div>
            )
          })}
        </div>
      ))}
    </div>
  ),
}))

let containers: HTMLDivElement[] = []
let roots: Array<ReturnType<typeof createRoot>> = []

function installDomMocks() {
  const getComputedStyle = window.getComputedStyle.bind(window)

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
  Object.defineProperty(window, 'getComputedStyle', {
    writable: true,
    value: (element: Element) => getComputedStyle(element),
  })
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('ResizeObserver', ResizeObserverMock)
}

async function flush() {
  await Promise.resolve()
  await Promise.resolve()
  await new Promise((resolve) => window.setTimeout(resolve, 0))
}

async function renderPage(
  node: ReactNode,
  route: string,
  routePath: string,
  extraRoutes?: ReactNode,
) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  containers.push(container)
  const root = createRoot(container)
  roots.push(root)
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

  await act(async () => {
    root.render(
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={[route]}>
            <Routes>
              <Route path={routePath} element={node} />
              {extraRoutes}
            </Routes>
          </MemoryRouter>
        </QueryClientProvider>
      </AntdApp>,
    )
  })
  await act(async () => {
    await flush()
  })
  return container
}

async function clickTab(container: HTMLElement, label: string) {
  const tab = Array.from(container.querySelectorAll<HTMLElement>('[role="tab"]')).find((item) =>
    item.textContent?.includes(label),
  )
  if (!tab) throw new Error(`Tab not found: ${label}`)
  await act(async () => {
    tab.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await flush()
  })
}

function setNativeInputValue(element: HTMLInputElement, value: string) {
  const descriptor = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(element), 'value')
  descriptor?.set?.call(element, value)
}

describe('network core pages', () => {
  beforeAll(installDomMocks)

  beforeEach(() => {
    testState.scope.clusterId = 'cluster-a'
    testState.scope.namespace = 'team-a'
    testState.responses = {}
    vi.clearAllMocks()
  })

  afterEach(async () => {
    await act(async () => {
      for (const root of roots) root.unmount()
    })
    roots = []
    for (const container of containers) container.remove()
    containers = []
  })

  it('preserves Service list search and API path with shared continuous browsing', async () => {
    const yamlPath = '/clusters/cluster-a/network/services/core-dns/yaml?namespace=team-a'
    const planPath = '/clusters/cluster-a/resources/update-plan'
    testState.responses['/clusters/cluster-a/network/services?namespaces=team-a'] = [
      {
        name: 'core-dns',
        namespace: 'team-a',
        type: 'ClusterIP',
        clusterIp: '10.43.0.10',
        ports: ['53/UDP'],
        ageSeconds: 60,
        allowedActions: ['view', 'update'],
      },
      {
        name: 'web',
        namespace: 'team-a',
        type: 'NodePort',
        clusterIp: '10.43.1.20',
        ports: ['80/TCP'],
        portMappings: [
          {
            name: 'http',
            protocol: 'TCP',
            targetPort: '8080',
            port: 80,
            nodePort: 30001,
          },
        ],
        ageSeconds: 120,
        allowedActions: ['view'],
      },
    ]
    testState.responses[yamlPath] = {
      kind: 'Service',
      name: 'core-dns',
      namespace: 'team-a',
      content: JSON.stringify({
        apiVersion: 'v1',
        kind: 'Service',
        metadata: {
          labels: { 'k8s-app': 'kube-dns' },
          name: 'core-dns',
          namespace: 'team-a',
          resourceVersion: '12',
          uid: 'test-service-uid',
        },
        spec: {
          clusterIP: '10.43.0.10',
          clusterIPs: ['10.43.0.10'],
          ports: [{ name: 'dns', port: 53, protocol: 'UDP', targetPort: 'dns' }],
          selector: { 'k8s-app': 'kube-dns' },
          type: 'ClusterIP',
        },
      }),
    }
    testState.responses[planPath] = {
      capability: 'k8s.resources.update',
      target: 'cluster-a/team-a/Service/core-dns',
      ready: true,
      riskLevel: 'mutate',
      requiresApproval: false,
      changes: [{ action: 'update', resource: 'Service/core-dns', summary: 'dry-run passed' }],
      warnings: [],
    }
    const container = await renderPage(
      <NetworkServicesPage />,
      '/network/services',
      '/network/services',
    )

    expect(apiMocks.get).toHaveBeenCalledWith(
      '/clusters/cluster-a/network/services?namespaces=team-a',
    )
    expect(
      container.querySelector('[data-testid="admin-table"]')?.getAttribute('data-page-size'),
    ).toBeNull()
    expect(
      container.querySelector('[data-testid="admin-table"]')?.getAttribute('data-local-sorting'),
    ).toBe('true')
    expect(
      container.querySelector('[data-testid="admin-table"]')?.getAttribute('data-viewport-scroll'),
    ).toBe('true')
    expect(container.querySelector('[data-testid="pagination-summary"]')).toBeNull()
    expect(
      container.querySelector('[data-testid="admin-table"]')?.getAttribute('data-virtual'),
    ).toBe('true')
    expect(container.textContent).toContain('NodePort: 30001')
    expect(container.querySelector('[data-port-field=name]')?.textContent).toBe('http')
    expect(container.querySelector('[data-port-field=port]')?.textContent).toBe('80')
    expect(container.querySelector('[data-port-field=protocol]')?.textContent).toBe('TCP')
    expect(container.querySelector('[data-port-field=targetPort]')?.textContent).toBe('8080')
    expect(
      Array.from(container.querySelectorAll('[data-port-field]')).map((el) =>
        el.getAttribute('data-port-field'),
      ),
    ).toEqual(['name', 'protocol', 'port', 'targetPort', 'nodePort'])
    expect(container.textContent).toContain('8080')
    expect(container.querySelectorAll('.soha-service-port-arrow')).toHaveLength(1)
    expect(
      container.querySelectorAll('.soha-metadata-tag:not(.soha-namespace-scope-tag)'),
    ).toHaveLength(8)
    expect(container.querySelectorAll('.soha-namespace-scope-tag')).toHaveLength(2)
    expect(container.querySelectorAll('.ant-tag-gold')).toHaveLength(1)
    expect(container.querySelectorAll('.soha-service-port-list .soha-metadata-tag')).toHaveLength(6)
    const input = container.querySelector(
      'input[placeholder="搜索 Service / namespace / type / port / selector"]',
    ) as HTMLInputElement
    await act(async () => {
      setNativeInputValue(input, 'core')
      input.dispatchEvent(new Event('input', { bubbles: true }))
      input.dispatchEvent(new Event('change', { bubbles: true }))
      await flush()
    })
    expect(container.querySelector('[data-testid="row-count"]')?.textContent).toBe('1')
    await act(async () => {
      container.querySelector<HTMLButtonElement>('button[aria-label="更多操作：core-dns"]')!.click()
      await flush()
    })
    const editAction = [...document.querySelectorAll<HTMLElement>('[role="menuitem"]')].find(
      (item) => item.textContent === '编辑',
    )
    expect(editAction).toBeTruthy()
    await act(async () => {
      editAction!.click()
      await flush()
    })
    await act(flush)
    await act(flush)
    expect(apiMocks.get).toHaveBeenCalledWith(yamlPath)
    await act(async () => {
      await vi.waitFor(() => expect(document.querySelector('#name')).not.toBeNull())
    })
    const dialog = document.querySelector<HTMLElement>('[role="dialog"]')
    expect(dialog?.textContent).toContain('编辑 Service · core-dns')
    const nameInput = Array.from(dialog?.querySelectorAll<HTMLInputElement>('input') ?? []).find(
      (input) => input.value === 'core-dns',
    )
    expect(nameInput?.disabled).toBe(true)

    const nextButton = Array.from(dialog?.querySelectorAll<HTMLButtonElement>('button') ?? []).find(
      (button) => button.textContent?.includes('下一步'),
    )
    expect(nextButton).toBeUndefined()
    expect(dialog?.querySelector<HTMLInputElement>('input[aria-label="容器端口"]')?.value).toBe(
      'dns',
    )

    const saveButton = Array.from(dialog?.querySelectorAll<HTMLButtonElement>('button') ?? []).find(
      (button) => button.textContent?.includes('预检更改'),
    )
    await act(async () => {
      saveButton?.click()
      await flush()
    })
    await act(flush)
    expect(apiMocks.post).toHaveBeenCalledWith(
      planPath,
      expect.objectContaining({ kind: 'Service', name: 'core-dns', requireObservedIdentity: true }),
    )
    const confirmButton = Array.from(document.querySelectorAll<HTMLButtonElement>('button')).find(
      (button) => button.textContent?.includes('确认更新'),
    )
    await act(async () => {
      confirmButton?.click()
      await flush()
    })
    await act(flush)
    const [, request] = apiMocks.put.mock.calls[apiMocks.put.mock.calls.length - 1] ?? []
    expect(apiMocks.put).toHaveBeenCalledWith(
      yamlPath,
      expect.objectContaining({ requireObservedIdentity: true }),
    )
    expect(parse(request?.content ?? '')).toMatchObject({
      metadata: {
        name: 'core-dns',
        namespace: 'team-a',
        resourceVersion: '12',
        uid: 'test-service-uid',
      },
      spec: {
        clusterIP: '10.43.0.10',
        clusterIPs: ['10.43.0.10'],
        ports: [{ name: 'dns', port: 53, protocol: 'UDP', targetPort: 'dns' }],
      },
    })
  })

  it('renders Ingress list from the unchanged endpoint', async () => {
    testState.responses['/clusters/cluster-a/network/ingresses?namespaces=team-a'] = [
      {
        name: 'web',
        namespace: 'team-a',
        className: 'nginx',
        hosts: ['example.test'],
        address: '10.0.0.1',
        backendServices: ['web'],
        ageSeconds: 60,
        allowedActions: ['view'],
      },
    ]
    const container = await renderPage(
      <NetworkIngressesPage />,
      '/network/ingresses',
      '/network/ingresses',
    )

    expect(apiMocks.get).toHaveBeenCalledWith(
      '/clusters/cluster-a/network/ingresses?namespaces=team-a',
    )
    expect(container.textContent).toContain('example.test')
    expect(container.textContent).toContain('web')
  })

  it('keeps five Service tabs and loads only configuration, backends and YAML', async () => {
    const detailPath = '/clusters/cluster-a/network/services/api/detail?namespace=team-a'
    const metricsPath = '/clusters/cluster-a/network/services/api/metrics?namespace=team-a'
    const eventsPath = '/clusters/cluster-a/events?namespaces=team-a&limit=100'
    const yamlPath = '/clusters/cluster-a/network/services/api/yaml?namespace=team-a'
    testState.responses[detailPath] = {
      name: 'api',
      namespace: 'team-a',
      type: 'ClusterIP',
      clusterIp: '10.43.0.20',
      ports: ['80/TCP'],
      portMappings: [
        {
          name: 'http',
          protocol: 'TCP',
          targetPort: '8080',
          port: 80,
        },
      ],
      selector: { app: 'api' },
      ageSeconds: 60,
      backendPods: [
        {
          name: 'api-1',
          namespace: 'team-a',
          phase: 'Running',
          readyContainers: '1/1',
          restarts: 0,
          labels: { app: 'api' },
          ageSeconds: 30,
        },
      ],
      endpoints: [{ address: '10.43.0.30', targetRef: 'Pod/unknown-namespace' }],
    }
    testState.responses[metricsPath] = { rangeMinutes: 60 }
    testState.responses[eventsPath] = []
    testState.responses[yamlPath] = {
      kind: 'Service',
      name: 'api',
      namespace: 'team-a',
      content: 'kind: Service',
    }
    const container = await renderPage(
      <ServiceDetailPage />,
      '/network/services/api?namespace=team-a',
      '/network/services/:serviceName',
    )
    const requested = () => apiMocks.get.mock.calls.map(([path]) => path as string)

    expect(requested()).toEqual([detailPath, yamlPath])
    expect(container.textContent).toContain('api-1')
    expect(container.querySelector('[data-port-field=port]')?.textContent).toBe('80')
    expect(container.querySelector('[data-port-field=protocol]')?.textContent).toBe('TCP')
    expect(container.textContent).toContain('8080')
    expect(container.querySelectorAll('[role=tab]')).toHaveLength(5)
    expect(requested()).not.toContain(metricsPath)
    expect(requested()).not.toContain(eventsPath)
    expect(requested().filter((path) => path === yamlPath)).toHaveLength(1)

    expect(Array.from(container.querySelectorAll('[role=tab]')).map((t) => t.textContent)).toEqual([
      'Overview',
      '后端',
      '诊断',
      '关联资源',
      'YAML',
    ])
    await clickTab(container, '后端')
    expect(container.textContent).toContain('Pod/unknown-namespace')
    expect(container.querySelector('a[href*="unknown-namespace"]')).toBeNull()
    expect(container.querySelector('a[href*="/workloads/pods/api-1"]')).not.toBeNull()
    expect(requested()).not.toContain(metricsPath)
    expect(requested()).not.toContain(eventsPath)
    await clickTab(container, 'YAML')
    expect(requested()).toContain(yamlPath)
    await act(async () => {
      await flush()
    })
    expect(container.querySelector('[data-testid="yaml-editor"]')).not.toBeNull()
  })

  it('reads Ingress configuration once for overview and keeps events and graph lazy', async () => {
    const detailPath = '/clusters/cluster-a/network/ingresses/web/detail?namespace=team-a'
    const yamlPath = '/clusters/cluster-a/network/ingresses/web/yaml?namespace=team-a'
    testState.responses[detailPath] = {
      name: 'web',
      namespace: 'team-a',
      className: 'nginx',
      routes: [
        {
          host: 'example.test',
          path: '/',
          pathType: 'Prefix',
          tls: false,
          serviceName: 'web',
          servicePort: '80',
        },
      ],
      address: '10.0.0.1',
      backendServices: ['web'],
      ageSeconds: 60,
    }
    testState.responses[yamlPath] = {
      kind: 'Ingress',
      name: 'web',
      namespace: 'team-a',
      content: 'kind: Ingress',
    }
    const container = await renderPage(
      <IngressDetailPage />,
      '/network/ingresses/web?namespace=team-a',
      '/network/ingresses/:name',
    )
    const requested = () => apiMocks.get.mock.calls.map(([path]) => path as string)

    expect(requested()).toEqual([detailPath, yamlPath])
    expect(
      requested().some((path) => path.includes('/events') || path.includes('/resources/graph')),
    ).toBe(false)
    expect(container.querySelectorAll('[role=tab]')).toHaveLength(5)
    await clickTab(container, 'YAML')
    expect(requested()).toContain(yamlPath)
  })
  it.each(['preflight', 'confirm'])(
    'blocks stale Ingress source at %s on the URL cluster',
    async (step) => {
      const prefix = '/clusters/cluster-b/network/ingresses/web'
      const yamlPath = prefix + '/yaml?namespace=team-b'
      const planPath = '/clusters/cluster-b/resources/update-plan'
      testState.responses[prefix + '/detail?namespace=team-b'] = {
        name: 'web',
        namespace: 'team-b',
        className: 'nginx',
        ageSeconds: 60,
        allowedActions: ['view', 'update'],
      }
      const updateSource = (resourceVersion: string) => {
        testState.responses[yamlPath] = {
          kind: 'Ingress',
          name: 'web',
          namespace: 'team-b',
          content: JSON.stringify({
            apiVersion: 'networking.k8s.io/v1',
            kind: 'Ingress',
            metadata: {
              name: 'web',
              namespace: 'team-b',
              resourceVersion,
              uid: 'test-ingress-uid',
            },
            spec: { defaultBackend: { service: { name: 'web', port: { number: 80 } } } },
          }),
        }
      }
      updateSource('12')
      testState.responses[planPath] = {
        capability: 'k8s.resources.update',
        target: 'cluster-b/team-b/Ingress/web',
        ready: true,
        riskLevel: 'mutate',
        requiresApproval: false,
        changes: [{ action: 'update', resource: 'Ingress/web', summary: 'dry-run passed' }],
        warnings: [],
      }
      const container = await renderPage(
        <IngressDetailPage />,
        '/network/ingresses/web?clusterId=cluster-b&namespace=team-b',
        '/network/ingresses/:name',
      )
      const edit = container.querySelector<HTMLButtonElement>('button[aria-label="编辑 Ingress"]')
      expect(edit).not.toBeNull()
      await act(async () => {
        edit?.click()
        await flush()
      })
      await act(flush)
      const clickDialogButton = async (label: string) => {
        const button = Array.from(
          document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button'),
        ).find((candidate) => candidate.textContent?.includes(label))
        expect(button?.disabled).toBe(false)
        await act(async () => {
          button?.click()
          await flush()
        })
        await act(flush)
      }
      if (step === 'preflight') updateSource('13')
      await clickDialogButton('预检更改')
      if (step === 'confirm') {
        expect(apiMocks.post).toHaveBeenCalledWith(
          planPath,
          expect.objectContaining({
            kind: 'Ingress',
            name: 'web',
            requireObservedIdentity: true,
            content: expect.stringContaining('test-ingress-uid'),
          }),
        )
        updateSource('13')
        await clickDialogButton('确认更新')
      } else {
        expect(apiMocks.post).not.toHaveBeenCalled()
      }
      expect(apiMocks.put).not.toHaveBeenCalled()
      expect(document.body.textContent).toContain('Ingress 配置已改变')
      expect(apiMocks.get.mock.calls.every(([path]) => !path.includes('cluster-a'))).toBe(true)
    },
  )
})
