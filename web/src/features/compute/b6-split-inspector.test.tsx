/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, useState, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  SplitCardDrawerHost,
  SplitInspector,
  useSplitCardDrawerStore,
} from '@/components/split-card-drawer'
import { usePreferencesStore } from '@/stores/preferences-store'
import { DockerProjectsPage } from '../docker/projects/list-page'
import { DockerProjectVolumesPanel } from '../docker/runtime/volumes-panel'
import { VirtualizationClustersPage } from '../virtualization/clusters/list-page'
import { VirtualizationVmsPage } from '../virtualization/virtual-machines/list-page'
import { VMConsole } from '../virtualization/vm-console'
import { ComputeTasksPage } from './tasks/page'

const navigateMock = vi.hoisted(() => vi.fn())
const rfbConstructorSpy = vi.hoisted(() => vi.fn())
const rfbDisconnectSpy = vi.hoisted(() => vi.fn())

const testState = vi.hoisted(() => ({
  permissionKeys: [] as string[],
  apiResponses: {} as Record<string, unknown>,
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

vi.mock('@/i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/i18n')>()),
  useI18n: () => ({
    localeCode: 'zh_CN' as const,
    t: (_key: string, fallback?: string) => fallback ?? _key,
  }),
}))

vi.mock('@/services/api-client', () => {
  const resolveGet = async (path: string) => {
    for (const [prefix, data] of Object.entries(testState.apiResponses)) {
      if (path === prefix || path.startsWith(prefix)) {
        return { data }
      }
    }
    if (path.includes('?')) {
      return { data: { items: [], total: 0, page: 1, pageSize: 15 } }
    }
    return { data: [] }
  }
  return {
    api: {
      get: vi.fn(resolveGet),
      getEnvelope: vi.fn(resolveGet),
      post: vi.fn(async () => ({ data: {} })),
      postIdempotent: vi.fn(async () => ({ data: {} })),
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

vi.mock('@/features/modules', () => ({
  useWorkbenchModuleEnabled: () => ({
    moduleEnabled: true,
    isLoading: false,
  }),
}))

vi.mock('@/features/auth', () => ({
  buildSameOriginStreamURL: (url: string) => url,
  withStreamTicket: vi.fn(async (url: string) => `${url}?ticket=mock`),
  hasAllowedAction: (actions: string[] | undefined, action: string) =>
    actions?.includes(action) ?? false,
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

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (selector: (s: { user?: { userId: string } }) => unknown) =>
    selector({ user: { userId: 'user-1' } }),
}))

vi.mock('./tasks/use-compute-task-stream', () => ({
  useComputeTaskStream: () => ({
    status: 'idle',
    lastEventAt: null,
    task: undefined,
  }),
}))

vi.mock('../virtualization/use-task-stream', () => ({
  useTaskStream: () => ({
    status: 'idle',
    task: undefined,
  }),
}))

vi.mock('@novnc/novnc', () => ({
  default: class MockRFB extends EventTarget {
    scaleViewport = false
    resizeSession = false
    disconnect = rfbDisconnectSpy
    constructor(target: unknown, url: string) {
      super()
      rfbConstructorSpy(target, url)
    }
    clipboardPasteFrom = vi.fn()
    sendCtrlAltDel = vi.fn()
  },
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
      {dataSource.flatMap((record, rIndex) =>
        columns.map((column, index) => (
          <div
            key={`${String(record.id ?? record.key ?? rIndex)}-${column.key ?? column.dataIndex}-${index}`}
          >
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
  usePreferencesStore.setState({ drawerPresentation: 'split-card', themeMode: 'light' })
  useSplitCardDrawerStore.getState().resetSplitCard()
  testState.permissionKeys = [
    'docker.hosts.view',
    'docker.projects.view',
    'docker.services.view',
    'docker.services.logs',
    'docker.services.terminal',
    'docker.dlp-policy.view',
    'docker.dlp-events.view',
    'docker.dlp-appeals.review',
    'virtualization.clusters.view',
    'virtualization.clusters.update',
    'virtualization.vms.view',
    'virtualization.vms.console',
    'virtualization.operations.view',
    'platform.clusters.view',
    'platform.nodes.view',
  ]
  testState.apiResponses = {}
  testState.breakpoints = { xs: true, sm: true, md: true, lg: false, xl: false }
  navigateMock.mockReset()
  rfbConstructorSpy.mockReset()
  rfbDisconnectSpy.mockReset()
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  useSplitCardDrawerStore.getState().resetSplitCard()
  document.body.innerHTML = ''
})

async function settle() {
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
}

async function renderWithHost(node: ReactNode, initialEntries: string[] = ['/']) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  await act(async () => {
    root.render(
      <MemoryRouter initialEntries={initialEntries}>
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
  })
  await settle()
  return { container, client }
}

describe('B6 SplitInspector integration', () => {
  it('docks ComputeTasksPage task logs in defaultWide SplitInspector without modal mask', async () => {
    testState.apiResponses = {
      '/compute/tasks/virtualization/task-1/logs': {
        items: [
          { id: 'l1', logLevel: 'info', message: 'booted', createdAt: '2026-12-16T00:00:00Z' },
        ],
      },
      '/compute/tasks/virtualization/task-1': {
        id: 'task-1',
        domain: 'virtualization',
        operationKind: 'vm_create',
        normalizedStatus: 'succeeded',
        summary: 'vm-alpha booted',
        createdAt: '2026-12-16T00:00:00Z',
        availableActions: [],
      },
      '/compute/tasks': { items: [], nextCursor: '' },
    }

    const { container } = await renderWithHost(<ComputeTasksPage />, [
      '/compute/tasks/operations?domain=virtualization&taskId=task-1&view=logs',
    ])

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.classList.contains('is-wide')).toBe(true)
    expect(aside?.getAttribute('data-testid')).toBe('compute-task-logs-inspector')
    expect(aside?.textContent).toContain('task-1')
    expect(aside?.textContent).toContain('vm-alpha booted')
    expect(document.body.querySelector('.ant-drawer-mask')).toBeNull()
  })

  it('keeps CapacityPolicyDrawer and WorkerPoolsDrawer mutually exclusive inside SplitCardDrawerHost', async () => {
    testState.apiResponses = {
      '/virtualization/clusters/conn-1/capacity-policy': {
        connectionId: 'conn-1',
        revision: 1,
        cpuOvercommitRatio: 2,
        memoryOvercommitRatio: 1.5,
      },
      '/virtualization/worker-pools': [],
      '/virtualization/clusters': [
        {
          id: 'conn-1',
          name: 'pve-prod',
          provider: 'pve',
          enabled: true,
          status: 'healthy',
          endpoint: 'https://pve.local:8006',
        },
      ],
      '/virtualization/operations': { items: [], total: 0, page: 1, pageSize: 10 },
      '/compute/tasks': { items: [], nextCursor: '' },
    }

    const { container } = await renderWithHost(<VirtualizationClustersPage />)

    const capBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('容量与超分'),
    )
    expect(capBtn).toBeDefined()
    await act(async () => {
      capBtn!.click()
    })
    await settle()

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.getAttribute('data-testid')).toBe('virtualization-capacity-policy-inspector')
    expect(aside?.textContent).toContain('pve-prod · 容量与超分')

    const poolsBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('节点池'),
    )
    expect(poolsBtn).toBeDefined()
    await act(async () => {
      poolsBtn!.click()
    })
    await settle()

    expect(aside?.hidden).toBe(false)
    expect(aside?.getAttribute('data-testid')).toBe('virtualization-worker-pools-inspector')
    expect(aside?.textContent).not.toContain('pve-prod · 容量与超分')
    expect(aside?.textContent).toContain('节点池 · pve-prod')
  })

  it('keeps DockerContentDLP and DockerDLPActivity mutually exclusive in DockerProjectVolumesPanel', async () => {
    testState.apiResponses = {
      '/docker/projects/proj-1/runtime/volumes': [{ target: '/data', name: 'data' }],
      '/docker/projects/proj-1/runtime/volume-files': { items: [] },
      '/docker/projects/proj-1/content-dlp': {
        projectId: 'proj-1',
        revision: 1,
        publishedVersion: 1,
        draft: {
          enabled: true,
          mode: 'audit',
          ruleIds: [],
          customPatterns: [],
          networkAction: 'none',
        },
      },
    }

    function Harness() {
      const [activeDlpPanel, setActiveDlpPanel] = useState<'dlp-policy' | 'dlp-activity' | null>(
        null,
      )
      return (
        <DockerProjectVolumesPanel
          enabled
          projectId="proj-1"
          serviceName="web"
          serviceOptions={[{ label: 'web', value: 'web' }]}
          onServiceChange={vi.fn()}
          activeDlpPanel={activeDlpPanel}
          onActiveDlpPanelChange={setActiveDlpPanel}
        />
      )
    }

    const { container } = await renderWithHost(<Harness />)

    const policyBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('内容防护'),
    )
    expect(policyBtn).toBeDefined()
    await act(async () => {
      policyBtn!.click()
    })
    await settle()

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.getAttribute('data-testid')).toBe('docker-dlp-policy-inspector')
    expect(document.body.querySelector('.ant-drawer-mask')).toBeNull()

    const activityBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('申诉与联动记录'),
    )
    expect(activityBtn).toBeDefined()
    await act(async () => {
      activityBtn!.click()
    })
    await settle()

    expect(aside?.hidden).toBe(false)
    expect(aside?.getAttribute('data-testid')).toBe('docker-dlp-activity-inspector')
    expect(aside?.textContent).not.toContain('卷文件内容防护')
    expect(aside?.textContent).toContain('内容传输申诉与网络联动')
  })

  it('opens 400px Docker project SplitInspector with permission-gated actions and /compute/runtimes/projects/:id navigation', async () => {
    testState.apiResponses = {
      '/docker/hosts': {
        items: [{ id: 'host-1', name: 'orb-host' }],
        total: 1,
        page: 1,
        pageSize: 200,
      },
      '/docker/projects': {
        items: [
          {
            id: 'proj-1',
            name: 'api-stack',
            hostId: 'host-1',
            status: 'running',
            sourceKind: 'inline_compose',
            config: {},
          },
        ],
        total: 1,
        page: 1,
        pageSize: 15,
      },
      '/compute/tasks': { items: [], nextCursor: '' },
    }

    const { container } = await renderWithHost(<DockerProjectsPage />)

    const inspectBtn = container.querySelector(
      'button[aria-label="速览 api-stack"]',
    ) as HTMLButtonElement | null
    expect(inspectBtn).not.toBeNull()
    await act(async () => {
      inspectBtn!.click()
    })

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.classList.contains('is-wide')).toBe(false)
    expect(aside?.style.flexBasis).toBe('400px')
    expect(aside?.getAttribute('data-testid')).toBe('docker-project-inspector')
    expect(aside?.textContent).toContain('orb-host')

    const logsBtn = Array.from(aside!.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('查看日志'),
    )
    expect(logsBtn).toBeDefined()
    await act(async () => {
      logsBtn!.click()
    })
    expect(navigateMock).toHaveBeenCalledWith('/compute/runtimes/projects/proj-1?tab=logs')

    const fullBtn = aside!.querySelector('button[aria-label="打开完整详情页"]') as HTMLButtonElement
    await act(async () => {
      fullBtn.click()
    })
    expect(navigateMock).toHaveBeenCalledWith('/compute/runtimes/projects/proj-1')
  })

  it('opens 400px VM SplitInspector keeping console session state distinct from running powerState', async () => {
    testState.apiResponses = {
      '/virtualization/clusters': [{ id: 'c-1', name: 'pve-prod', provider: 'pve' }],
      '/virtualization/vms': {
        items: [
          {
            id: 'vm-1',
            name: 'ubuntu-node',
            connectionId: 'c-1',
            connectionName: 'pve-prod',
            provider: 'pve',
            powerState: 'running',
            status: 'running',
            cpu: 4,
            memoryMiB: 8192,
            diskGiB: 80,
            node: 'pve-01',
            ipAddresses: ['10.20.0.15'],
          },
        ],
        total: 1,
        page: 1,
        pageSize: 15,
      },
      '/virtualization/images': [],
      '/virtualization/flavors': [],
    }

    const { container } = await renderWithHost(<VirtualizationVmsPage />)

    const inspectBtn = container.querySelector(
      'button[aria-label="速览 ubuntu-node"]',
    ) as HTMLButtonElement | null
    expect(inspectBtn).not.toBeNull()
    await act(async () => {
      inspectBtn!.click()
    })

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.classList.contains('is-wide')).toBe(false)
    expect(aside?.style.flexBasis).toBe('400px')
    expect(aside?.getAttribute('data-testid')).toBe('virtualization-vm-inspector')
    expect(aside?.textContent).toContain('未打开（需在详情页建立会话）')
    expect(aside?.textContent).not.toContain('已连接')

    const fullBtn = aside!.querySelector('button[aria-label="打开完整详情页"]') as HTMLButtonElement
    await act(async () => {
      fullBtn.click()
    })
    expect(navigateMock).toHaveBeenCalledWith('/compute/virtualization/vms/vm-1')
  })

  it('never reconstructs or disconnects VMConsole RFB when toggling themeMode or SplitInspector', async () => {
    testState.apiResponses = {
      '/virtualization/vms/vm-1/console': {
        ready: true,
        type: 'vnc',
        url: 'ws://localhost/console',
      },
    }

    function CoexistHarness() {
      const [open, setOpen] = useState(false)
      return (
        <div>
          <button type="button" data-testid="toggle-inspector" onClick={() => setOpen((v) => !v)}>
            toggle
          </button>
          <VMConsole vmId="vm-1" />
          <SplitInspector
            title="VM Info"
            width={400}
            open={open}
            onClose={() => setOpen(false)}
            dataTestId="coexist-inspector"
          >
            <div>Details</div>
          </SplitInspector>
        </div>
      )
    }

    const { container } = await renderWithHost(<CoexistHarness />)

    expect(rfbConstructorSpy).toHaveBeenCalledTimes(1)
    expect(rfbDisconnectSpy).not.toHaveBeenCalled()

    await act(async () => {
      usePreferencesStore.setState({ themeMode: 'dark' })
      ;(container.querySelector('[data-testid="toggle-inspector"]') as HTMLButtonElement).click()
    })
    await settle()

    const aside = container.querySelector('aside.soha-split-card-drawer') as HTMLElement | null
    expect(aside?.hidden).toBe(false)
    expect(aside?.getAttribute('data-testid')).toBe('coexist-inspector')

    await act(async () => {
      ;(container.querySelector('[data-testid="toggle-inspector"]') as HTMLButtonElement).click()
      usePreferencesStore.setState({ themeMode: 'light' })
    })
    await settle()

    expect(rfbConstructorSpy).toHaveBeenCalledTimes(1)
    expect(rfbDisconnectSpy).not.toHaveBeenCalled()
  })
})
