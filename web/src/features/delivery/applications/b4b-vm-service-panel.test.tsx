/** @vitest-environment jsdom */
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { App } from 'antd'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { DeliveryVMDeployment, DeliveryVMRuntime } from '../types'
import { VMServicePanel } from './vm-service-panel'

const apiMock = vi.hoisted(() => ({
  vmRuntime: vi.fn<() => Promise<DeliveryVMRuntime>>(),
  reprobe: vi.fn<(id: string, input?: { vmIds?: string[] }) => Promise<DeliveryVMDeployment>>(),
  retryFailed: vi.fn<
    (id: string, input?: { vmIds?: string[]; expectedCommandRevision?: number }) => Promise<DeliveryVMDeployment>
  >(),
  rollback: vi.fn<(id: string, input?: { vmIds?: string[]; reason?: string }) => Promise<DeliveryVMDeployment>>(),
  cancel: vi.fn<(id: string, input?: { vmIds?: string[]; reason?: string }) => Promise<DeliveryVMDeployment>>(),
}))

vi.mock('../api', () => ({
  deliveryApi: {
    workloads: {
      vmRuntime: () => apiMock.vmRuntime(),
    },
    releaseBundles: {
      list: async () => [],
    },
    vmDeployments: {
      reprobe: (id: string, input?: { vmIds?: string[] }) => apiMock.reprobe(id, input),
      retryFailed: (id: string, input?: { vmIds?: string[]; expectedCommandRevision?: number }) =>
        apiMock.retryFailed(id, input),
      rollback: (id: string, input?: { vmIds?: string[]; reason?: string }) =>
        apiMock.rollback(id, input),
      cancel: (id: string, input?: { vmIds?: string[]; reason?: string }) =>
        apiMock.cancel(id, input),
      create: async () => ({}) as DeliveryVMDeployment,
    },
  },
}))

const mountedRoots: Array<{ root: ReturnType<typeof createRoot>; container: HTMLDivElement }> = []

async function renderNode(element: ReactNode) {
  ;(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true
  const getComputedStyle = window.getComputedStyle.bind(window)
  vi.spyOn(window, 'getComputedStyle').mockImplementation((target: Element) =>
    getComputedStyle(target),
  )
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  window.matchMedia = vi.fn().mockReturnValue({
    matches: false,
    media: '',
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: vi.fn(),
  })

  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  mountedRoots.push({ root, container })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <App>
          <MemoryRouter>{element}</MemoryRouter>
        </App>
      </QueryClientProvider>,
    )
  })
  for (let i = 0; i < 3; i += 1) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  }
  return container
}

describe('B4b VMServicePanel partial success and recovery', () => {
  beforeEach(() => {
    apiMock.vmRuntime.mockReset()
    apiMock.reprobe.mockReset()
    apiMock.retryFailed.mockReset()
    apiMock.rollback.mockReset()
    apiMock.cancel.mockReset()
  })

  afterEach(async () => {
    for (const mounted of mountedRoots.splice(0)) {
      await act(async () => {
        mounted.root.unmount()
      })
      mounted.container.remove()
    }
    vi.restoreAllMocks()
  })

  it('renders dual-channel hosts, 6-host partial_success status, sanitized command preview and reprobe action', async () => {
    const dep: DeliveryVMDeployment = {
      id: 'dep-vm-1',
      applicationId: 'app-orders',
      applicationEnvironmentId: 'env-prod',
      serviceId: 'svc-api',
      targetId: 'tgt-vm',
      releaseBundleId: 'bundle-v2',
      action: 'deploy',
      artifactPath: 'dist/orders-linux-amd64.tar.gz',
      artifactSha256: 'sha256:' + 'a'.repeat(64),
      deployDir: '/opt/soha/orders-api',
      commandRevision: 3,
      commandRevisionDigest: 'sha256:' + 'b'.repeat(64),
      status: 'partial_success',
      waveSize: 3,
      stopOnWaveFailure: true,
      summary: {
        totalHosts: 4,
        switchedCount: 2,
        unchangedCount: 1,
        unknownCount: 1,
        failedCount: 1,
        verifiedCount: 2,
      },
      allowedRecoveryActions: ['reprobe', 'create_rollback_plan'],
      hosts: [
        {
          id: 'h-1',
          deploymentId: 'dep-vm-1',
          vmId: 'vm-1',
          vmName: 'orders-prod-01',
          hostAddress: '10.10.1.11',
          waveIndex: 0,
          frozenTransportMode: 'ssh_relay',
          executionStatus: 'completed',
          targetEffectiveStatus: 'switched',
          verificationStatus: 'passed',
          observedReleaseDigest: 'sha256:' + 'a'.repeat(64),
          allowedActions: ['rollback'],
          createdAt: '2026-12-09T09:00:00Z',
          updatedAt: '2026-12-09T09:01:00Z',
        },
        {
          id: 'h-2',
          deploymentId: 'dep-vm-1',
          vmId: 'vm-2',
          vmName: 'orders-prod-02',
          hostAddress: '10.10.1.12',
          waveIndex: 0,
          frozenTransportMode: 'vm_agent',
          agentId: 'agent-vm-02',
          executionStatus: 'completed',
          targetEffectiveStatus: 'switched',
          verificationStatus: 'passed',
          observedReleaseDigest: 'sha256:' + 'a'.repeat(64),
          allowedActions: ['rollback'],
          createdAt: '2026-12-09T09:00:00Z',
          updatedAt: '2026-12-09T09:01:00Z',
        },
        {
          id: 'h-3',
          deploymentId: 'dep-vm-1',
          vmId: 'vm-3',
          vmName: 'orders-prod-03',
          hostAddress: '10.10.1.13',
          waveIndex: 1,
          frozenTransportMode: 'ssh_relay',
          executionStatus: 'unknown',
          targetEffectiveStatus: 'unknown',
          verificationStatus: 'unknown',
          allowedActions: ['reprobe'],
          createdAt: '2026-12-09T09:00:00Z',
          updatedAt: '2026-12-09T09:02:00Z',
        },
        {
          id: 'h-4',
          deploymentId: 'dep-vm-1',
          vmId: 'vm-4',
          vmName: 'orders-prod-04',
          hostAddress: '10.10.1.14',
          waveIndex: 1,
          frozenTransportMode: 'vm_agent',
          executionStatus: 'failed',
          targetEffectiveStatus: 'unchanged',
          verificationStatus: 'failed',
          allowedActions: ['retry'],
          createdAt: '2026-12-09T09:00:00Z',
          updatedAt: '2026-12-09T09:02:00Z',
        },
      ],
      createdAt: '2026-12-09T09:00:00Z',
      updatedAt: '2026-12-09T09:02:00Z',
    }

    apiMock.vmRuntime.mockResolvedValue({
      applicationId: 'app-orders',
      applicationEnvironmentId: 'env-prod',
      serviceId: 'svc-api',
      targetId: 'tgt-vm',
      deployDir: '/opt/soha/orders-api',
      transportMode: 'auto',
      commandRevision: 3,
      commandRevisionDigest: 'sha256:' + 'b'.repeat(64),
      sanitizedCommandPreview: [
        { field: 'reloadCommand', sanitizedPreview: 'systemctl reload orders-api' },
      ],
      canDeploy: true,
      canEditCommands: true,
      hosts: [
        {
          vmId: 'vm-1',
          vmName: 'orders-prod-01',
          hostAddress: '10.10.1.11',
          status: 'running',
          resolvedTransportMode: 'ssh_relay',
          waveIndex: 0,
          targetEffectiveStatus: 'switched',
          verificationStatus: 'passed',
        },
        {
          vmId: 'vm-2',
          vmName: 'orders-prod-02',
          hostAddress: '10.10.1.12',
          status: 'running',
          resolvedTransportMode: 'vm_agent',
          agentId: 'agent-vm-02',
          waveIndex: 0,
          targetEffectiveStatus: 'switched',
          verificationStatus: 'passed',
        },
        {
          vmId: 'vm-3',
          vmName: 'orders-prod-03',
          hostAddress: '10.10.1.13',
          status: 'running',
          resolvedTransportMode: 'ssh_relay',
          waveIndex: 1,
          targetEffectiveStatus: 'unknown',
          verificationStatus: 'unknown',
        },
        {
          vmId: 'vm-4',
          vmName: 'orders-prod-04',
          hostAddress: '10.10.1.14',
          status: 'running',
          resolvedTransportMode: 'vm_agent',
          waveIndex: 1,
          targetEffectiveStatus: 'unchanged',
          verificationStatus: 'failed',
        },
      ],
      latestDeployment: dep,
    })
    apiMock.reprobe.mockResolvedValue(dep)

    const container = await renderNode(
      <VMServicePanel
        applicationId="app-orders"
        applicationEnvironmentId="env-prod"
        serviceId="svc-api"
        canViewVMs
      />,
    )

    expect(container.textContent).toContain('/opt/soha/orders-api')
    expect(container.textContent).toContain('systemctl reload orders-api')
    expect(container.textContent).toContain('部分成功')
    expect(container.textContent).toContain('SSH 中转 (ssh_relay)')
    expect(container.textContent).toContain('常驻 Agent (vm_agent)')
    expect(container.textContent).toContain('已切换')
    expect(container.textContent).toContain('结果未知')
    expect(container.textContent).toContain('仍在旧版')

    const reprobeBtn = Array.from(container.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('补查未知主机'),
    )
    expect(reprobeBtn).toBeDefined()
    await act(async () => {
      reprobeBtn?.click()
    })
    expect(apiMock.reprobe).toHaveBeenCalledWith('dep-vm-1', undefined)
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    expect(apiMock.vmRuntime.mock.calls.length).toBeGreaterThanOrEqual(2)
  })

  it('blocks VM panel gracefully without virtualization.vms.view permission', async () => {
    const container = await renderNode(
      <VMServicePanel
        applicationId="app-orders"
        applicationEnvironmentId="env-prod"
        serviceId="svc-api"
        canViewVMs={false}
      />,
    )
    expect(container.textContent).toContain('无虚拟机运行态查看权限')
    expect(apiMock.vmRuntime).not.toHaveBeenCalled()
  })
})
