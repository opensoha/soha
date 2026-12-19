/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  SplitCardDrawerHost,
  SplitInspector,
  useSplitCardDrawerStore,
} from '@/components/split-card-drawer'
import { useSplitDetailStore } from '@/stores/platform-split-detail-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { VirtualizationVmsPage } from './list-page'
import { VirtualizationVmDetailPage } from './detail-page'

const navigateMock = vi.hoisted(() => vi.fn())

const testState = vi.hoisted(() => ({
  permissionKeys: [
    'virtualization.vms.view',
    'virtualization.vms.create',
    'virtualization.vms.power',
    'virtualization.vms.resize',
    'virtualization.vms.delete',
    'virtualization.vms.console',
    'virtualization.vms.metrics',
    'virtualization.vms.connect',
    'virtualization.operations.view',
    'virtualization.operations.retry',
  ] as string[],
  assetModuleEnabled: false,
  apiResponses: {} as Record<string, unknown>,
}))

vi.mock('react-router-dom', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router-dom')>()),
  useNavigate: () => navigateMock,
}))

vi.mock('@/i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/i18n')>()),
  useI18n: () => ({
    localeCode: 'zh_CN' as const,
    t: (_key: string, fallback?: string) => fallback ?? _key,
  }),
}))

vi.mock('@/features/copilot', () => ({
  getAIWorkbenchPathForMode: () => '/ai',
  useAIPageContext: vi.fn(),
}))

vi.mock('@/features/modules', () => ({
  useWorkbenchModuleEnabled: (id: string) => ({
    moduleEnabled: id === 'asset' ? testState.assetModuleEnabled : true,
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

vi.mock('../use-task-stream', () => ({
  useTaskStream: () => ({
    status: 'idle',
    task: undefined,
  }),
}))

vi.mock('../vm-console', () => ({
  VMConsole: ({ vmId }: { vmId: string }) => <div data-testid="mock-vm-console">{vmId}</div>,
}))

vi.mock('./access-panel', () => ({
  VMAccessPanel: ({ vm }: { vm: { id: string } }) => <div data-testid="mock-vm-ssh">{vm.id}</div>,
}))

vi.mock('./metrics-panel', () => ({
  VMMetricsPanel: ({ vmId }: { vmId: string }) => <div data-testid="mock-vm-metrics">{vmId}</div>,
}))

vi.mock('@/services/api-client', () => {
  const resolveGet = async (path: string) => {
    if (path in testState.apiResponses) {
      return { data: testState.apiResponses[path] }
    }
    for (const [prefix, data] of Object.entries(testState.apiResponses)) {
      if (path.startsWith(prefix)) {
        return { data }
      }
    }
    if (path.includes('?')) {
      return { data: { items: [], total: 0, page: 1, pageSize: 12 } }
    }
    return { data: [] }
  }
  return {
    api: {
      get: vi.fn(resolveGet),
      getEnvelope: vi.fn(resolveGet),
      post: vi.fn(async () => ({ data: {} })),
      postWithHeaders: vi.fn(async () => ({ data: {} })),
      put: vi.fn(async () => ({ data: {} })),
      delete: vi.fn(async () => ({ data: {} })),
    },
  }
})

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
  window.localStorage.clear()
  usePreferencesStore.setState({ drawerPresentation: 'split-card', themeMode: 'light' })
  useSplitCardDrawerStore.getState().resetSplitCard()
  useSplitDetailStore.getState().clear()
  testState.assetModuleEnabled = false
  navigateMock.mockReset()
  testState.apiResponses = {
    '/virtualization/clusters': [
      { id: 'c-pve', name: 'pve-prod', provider: 'pve' },
      { id: 'c-kv', name: 'kv-prod', provider: 'kubevirt' },
    ],
    '/virtualization/images': { items: [], total: 0, page: 1, pageSize: 500 },
    '/virtualization/flavors': [],
    '/virtualization/operations': [
      {
        id: 'op-fail-1',
        vmId: 'vm-run',
        operationType: 'vm_action',
        action: 'resize',
        status: 'failed',
        message: 'insufficient memory',
        createdAt: '2026-12-19T01:00:00Z',
      },
    ],
    '/virtualization/vms': {
      items: [
        {
          id: 'vm-run',
          name: 'app-node-01',
          connectionId: 'c-pve',
          connectionName: 'pve-prod',
          provider: 'pve',
          node: 'pve-01',
          status: 'running',
          powerState: 'running',
          cpu: 4,
          memoryMiB: 8192,
          diskGiB: 80,
          ipAddresses: [],
          labels: {
            'soha.io/owner': 'alice',
            'soha.io/team': 'platform',
            'soha.io/env': 'prod',
            'soha.io/purpose': 'API gateway',
            'soha.io/asset-id': 'AST-001',
          },
          allowedActions: ['restart', 'stop', 'resize', 'delete'],
        },
        {
          id: 'vm-stop',
          name: 'db-node-02',
          connectionId: 'c-pve',
          connectionName: 'pve-prod',
          provider: 'pve',
          node: 'pve-01',
          status: 'stopped',
          powerState: 'stopped',
          cpu: 2,
          memoryMiB: 4096,
          diskGiB: 40,
          ipAddresses: ['10.20.0.22'],
          allowedActions: ['start', 'resize'],
        },
        {
          id: 'vm-stale',
          name: 'stale-node-03',
          connectionId: 'c-kv',
          connectionName: 'kv-prod',
          provider: 'kubevirt',
          namespace: 'apps',
          status: 'stale',
          powerState: 'running',
          cpu: 2,
          memoryMiB: 2048,
          diskGiB: 30,
          ipAddresses: ['10.30.0.3'],
          allowedActions: [],
        },
      ],
      total: 3,
      page: 1,
      pageSize: 12,
    },
    '/virtualization/vms/vm-run/detail': {
      vm: {
        id: 'vm-run',
        name: 'app-node-01',
        connectionId: 'c-pve',
        connectionName: 'pve-prod',
        provider: 'pve',
        node: 'pve-01',
        status: 'running',
        powerState: 'running',
        cpu: 4,
        memoryMiB: 8192,
        diskGiB: 80,
        ipAddresses: ['10.20.0.10'],
        labels: {
          'soha.io/owner': 'alice',
          'soha.io/team': 'platform',
          'soha.io/env': 'prod',
          'soha.io/purpose': 'API gateway',
          'soha.io/asset-id': 'AST-001',
        },
        allowedActions: ['restart', 'stop'],
      },
      operations: [],
      logs: [],
    },
  }
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  useSplitCardDrawerStore.getState().resetSplitCard()
  useSplitDetailStore.getState().clear()
  document.body.innerHTML = ''
})

async function renderNode(node: ReactNode, initialEntry = '/compute/virtualization/vms') {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  await act(async () => {
    root.render(
      <MemoryRouter initialEntries={[initialEntry]}>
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
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  return container
}

describe('B3 VM Card Wall and Detail Pane-4 adaptation', () => {
  it('renders 3-part machine cards by default with specs, Guest Agent hint, micro-badges, stale priority, and inline task bar', async () => {
    const container = await renderNode(<VirtualizationVmsPage />)

    expect(container.querySelector('[data-testid="vm-card-wall"]')).not.toBeNull()
    expect(container.querySelector('.soha-management-query-card')).toBeNull()

    const runningCard = container.querySelector('[data-testid="vm-card-vm-run"]')!
    expect(runningCard.textContent).toContain('app-node-01')
    expect(runningCard.textContent).toContain('8 GiB')
    expect(runningCard.textContent).toContain('80 GiB')
    expect(runningCard.textContent).toContain('未上报 IP（需安装 Guest Agent）')
    expect(runningCard.textContent).toContain('prod')
    expect(runningCard.textContent).toContain('alice')
    expect(runningCard.textContent).toContain('VNC')
    expect(runningCard.textContent).toContain('SSH')
    expect(runningCard.textContent).toContain('insufficient memory')
    expect(runningCard.textContent).toContain('查看日志')
    expect(runningCard.textContent).toContain('重试')

    const staleCard = container.querySelector('[data-testid="vm-card-vm-stale"]')!
    expect(staleCard.textContent).toContain('stale')
    expect(staleCard.textContent).not.toContain('running')
  })

  it('groups VMs by host node with aggregated vCPU and memory and supports collapsing', async () => {
    const container = await renderNode(<VirtualizationVmsPage />)

    const hostToggle = container.querySelector<HTMLButtonElement>(
      'button[aria-label="按宿主机分组"]',
    )
    expect(hostToggle).not.toBeNull()
    expect(hostToggle?.getAttribute('aria-pressed')).toBe('false')
    await act(async () => {
      hostToggle!.click()
    })
    expect(hostToggle?.getAttribute('aria-pressed')).toBe('true')

    const headers = Array.from(
      container.querySelectorAll<HTMLButtonElement>('.soha-vm-host-group__header'),
    )
    expect(headers).toHaveLength(2)
    expect(headers[0].textContent).toContain('pve-01')
    expect(headers[0].textContent).toContain('2 台')
    expect(headers[0].textContent).toContain('6 vCPU')
    expect(headers[0].textContent).toContain('12 GiB')

    await act(async () => {
      headers[0].click()
    })
    expect(headers[0].getAttribute('aria-expanded')).toBe('false')
    expect(container.querySelector('[data-testid="vm-card-vm-run"]')).toBeNull()
  })

  it('toggles between card wall and compact table view and persists preference', async () => {
    const container = await renderNode(<VirtualizationVmsPage />)
    expect(container.querySelector('[data-testid="vm-card-wall"]')).not.toBeNull()

    const toggleBtn = container.querySelector<HTMLButtonElement>(
      'button[aria-label="切换为表格视图"]',
    )!
    await act(async () => {
      toggleBtn.click()
    })
    expect(window.localStorage.getItem('soha:compute:vm-view-mode')).toBe('table')
    expect(container.querySelector('[data-testid="vm-card-wall"]')).toBeNull()
    expect(container.querySelector('.ant-table')).not.toBeNull()
  })

  it('arms Compute Pane-4 split navigation when clicking card, VNC, or SSH quick buttons', async () => {
    const container = await renderNode(<VirtualizationVmsPage />)

    const card = container.querySelector<HTMLElement>('[data-testid="vm-card-vm-run"]')!
    await act(async () => {
      card.click()
    })
    expect(navigateMock).toHaveBeenCalledWith('/compute/virtualization/vms/vm-run')

    const vncBtn = Array.from(card.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('VNC'),
    )!
    await act(async () => {
      vncBtn.click()
    })
    expect(navigateMock).toHaveBeenCalledWith('/compute/virtualization/vms/vm-run?tab=console')

    const sshBtn = Array.from(card.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('SSH'),
    )!
    await act(async () => {
      sshBtn.click()
    })
    expect(navigateMock).toHaveBeenCalledWith('/compute/virtualization/vms/vm-run?tab=ssh')
  })

  it('syncs VM detail ?tab=console, renders soha.io ownership card on overview, removes entry cards, and hides asset chrome when disabled', async () => {
    const consoleContainer = await renderNode(
      <VirtualizationVmDetailPage />,
      '/compute/virtualization/vms/vm-run?tab=console',
    )
    expect(consoleContainer.querySelector('[data-testid="mock-vm-console"]')).not.toBeNull()

    const overviewContainer = await renderNode(
      <VirtualizationVmDetailPage assetContextSlot={<div data-testid="asset-slot">asset</div>} />,
      '/compute/virtualization/vms/vm-run?tab=overview',
    )
    expect(overviewContainer.querySelector('.soha-vm-entry-grid')).toBeNull()
    expect(overviewContainer.querySelector('[data-testid="asset-slot"]')).toBeNull()

    const ownershipCard = overviewContainer.querySelector(
      '[data-testid="vm-ownership-asset-card"]',
    )!
    expect(ownershipCard.textContent).toContain('alice')
    expect(ownershipCard.textContent).toContain('platform')
    expect(ownershipCard.textContent).toContain('prod')
    expect(ownershipCard.textContent).toContain('API gateway')
    expect(ownershipCard.textContent).toContain('AST-001')
  })

  it('renders ComputeInteractivePaneBar and compresses header actions inside SplitInspector, and mounts assetContextSlot only when asset module is enabled', async () => {
    testState.assetModuleEnabled = true
    const consoleContainer = await renderNode(
      <SplitInspector
        open
        width={520}
        title="app-node-01"
        onClose={() => undefined}
        onOpenFull={() => undefined}
        dataTestId="vm-detail-split-console"
      >
        <VirtualizationVmDetailPage />
      </SplitInspector>,
      '/compute/virtualization/vms/vm-run?tab=console',
    )

    const consoleAside = consoleContainer.querySelector('[data-testid="vm-detail-split-console"]')!
    expect(consoleAside.textContent).toContain('加宽至 56%')
    expect(consoleAside.querySelector('button[aria-label="更多操作：app-node-01"]')).not.toBeNull()

    const overviewContainer = await renderNode(
      <VirtualizationVmDetailPage
        assetContextSlot={<div data-testid="asset-slot">asset-info</div>}
      />,
      '/compute/virtualization/vms/vm-run?tab=overview',
    )
    expect(overviewContainer.querySelector('[data-testid="asset-slot"]')?.textContent).toBe(
      'asset-info',
    )
  })
})
