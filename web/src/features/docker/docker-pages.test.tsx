/** @vitest-environment jsdom */

import type { ReactNode } from 'react'
import { act, StrictMode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from 'antd'
import {
  SplitCardDrawerHost,
  SplitInspector,
  useSplitCardDrawerStore,
} from '@/components/split-card-drawer'
import { RuntimeHostModal, buildRuntimeHostPayload } from './hosts/create-page'
import { DockerHostDetailPage } from './hosts/detail-page'
import { DockerHostsPage, buildQuickHostPayload } from './hosts/page'
import { DockerProjectDetailPage } from './projects/detail-page'
import {
  DockerProjectsPage,
  buildContainerStartPayload,
  buildProjectPayload,
} from './projects/list-page'
import { PortsTable } from './ports/table'
import { ServicesTable } from './services/table'
import { OperationsTable } from './operations/table'
import { DockerOperationLogViewer } from './operations/operation-log-viewer'
import type {
  DockerContainerStartInput,
  DockerProjectInput,
  DockerQuickCreateHostInput,
} from './docker-types'

const testState = vi.hoisted(() => ({
  modules: {
    docker: true,
    virtualization: true,
    asset: false,
  },
  permissionSnapshot: {
    permissionKeys: ['docker.hosts.create', 'docker.hosts.update', 'docker.hosts.delete'],
    visibleMenuIds: [],
    visibleMenus: [],
  },
  apiGet: vi.fn(async (path: string): Promise<{ data: unknown }> => {
    if (path === '/modules') {
      return {
        data: [
          {
            descriptor: { id: 'docker', name: 'Docker', defaultPath: '/docker' },
            enabled: testState.modules.docker,
          },
          {
            descriptor: {
              id: 'virtualization',
              name: 'Virtualization',
              defaultPath: '/virtualization',
            },
            enabled: testState.modules.virtualization,
          },
          {
            descriptor: { id: 'asset', name: 'Asset', defaultPath: '/assets' },
            enabled: testState.modules.asset,
          },
        ],
      }
    }
    if (path === '/docker/hosts?page=1&pageSize=15') {
      return { data: { items: [], total: 0, page: 1, pageSize: 15 } }
    }
    if (path === '/docker/hosts/host-1') {
      return {
        data: {
          id: 'host-1',
          name: 'local-orbstack',
          status: 'online',
          architecture: 'arm64',
          environment: 'prod',
          vmId: 'vm-1',
          vmName: 'docker-vm',
          config: {
            hardwareFingerprint: {
              productSerial: 'SN-123456',
              productUuid: '11111111-2222-3333-4444-555555555555',
              sysVendor: 'QEMU',
              productName: 'Standard PC',
              macAddresses: ['52:54:00:12:34:56'],
              observedAt: '2026-12-19T00:00:00Z',
            },
          },
        },
      }
    }
    if (path === '/docker/projects?page=1&pageSize=50&hostId=host-1') {
      return {
        data: {
          items: [
            {
              id: 'project-1',
              hostId: 'host-1',
              name: 'soha-orbstack-smoke',
              sourceKind: 'single_container',
              status: 'running',
            },
          ],
          total: 1,
          page: 1,
          pageSize: 50,
        },
      }
    }
    if (path.startsWith('/docker/operations?hostId=host-1')) {
      return { data: { items: [], total: 0, page: 1, pageSize: 20 } }
    }
    if (path === '/docker/operations/op-view-1') {
      return {
        data: {
          id: 'op-view-1',
          operationKind: 'project_deploy',
          status: 'failed',
          requestedBy: 'ops',
          startedAt: '2026-12-19T01:00:00Z',
          finishedAt: '2026-12-19T01:02:00Z',
          operationState: { cancelable: false, retryable: true },
        },
      }
    }
    if (path === '/docker/operations/op-view-1/logs') {
      return {
        data: [
          {
            id: 'log-line-1',
            createdAt: '2026-12-19T01:00:05Z',
            logLevel: 'error',
            message: 'pull image failed: timeout',
          },
        ],
      }
    }
    if (path.startsWith('/compute/relations')) {
      return { data: { items: [] } }
    }
    if (path === '/docker/ports?page=1&pageSize=15') {
      return { data: { items: [], total: 0, page: 1, pageSize: 15 } }
    }
    if (path === '/docker/hosts?page=1&pageSize=200') {
      return {
        data: {
          items: [{ id: 'host-1', name: 'local-orbstack', architecture: 'arm64' }],
          total: 1,
          page: 1,
          pageSize: 200,
        },
      }
    }
    if (path === '/docker/projects?page=1&pageSize=200') {
      return {
        data: {
          items: [
            {
              id: 'project-1',
              hostId: 'host-1',
              name: 'soha-orbstack-smoke',
              sourceKind: 'single_container',
            },
          ],
          total: 1,
          page: 1,
          pageSize: 200,
        },
      }
    }
    if (path === '/docker/projects?page=1&pageSize=15') {
      return {
        data: {
          items: [
            {
              id: 'project-compose',
              hostId: 'host-1',
              name: 'soha-compose-stack',
              slug: 'soha-compose-stack',
              sourceKind: 'inline_compose',
              status: 'running',
              desiredState: 'running',
              environment: 'local',
            },
            {
              id: 'project-1',
              hostId: 'host-1',
              name: 'soha-orbstack-smoke',
              slug: 'soha-orbstack-smoke',
              sourceKind: 'single_container',
              status: 'running',
              desiredState: 'running',
              environment: 'local',
              owner: 'admin',
              config: {
                image: 'nginx:alpine',
                architecture: 'arm64',
                ports: [
                  { hostIp: '127.0.0.1', hostPort: 18083, containerPort: 80, protocol: 'tcp' },
                ],
              },
            },
          ],
          total: 2,
          page: 1,
          pageSize: 15,
        },
      }
    }
    if (path === '/docker/projects/project-1') {
      return {
        data: {
          id: 'project-1',
          hostId: 'host-1',
          name: 'soha-orbstack-smoke',
          slug: 'soha-orbstack-smoke',
          sourceKind: 'single_container',
          status: 'running',
          config: {
            image: 'nginx:alpine',
            serviceName: 'web',
            volumes: [{ target: '/usr/share/nginx/html' }],
          },
        },
      }
    }
    if (path === '/docker/projects/project-1/runtime/volumes?serviceName=web') {
      return {
        data: [
          {
            name: 'fixture',
            type: 'volume',
            target: '/data',
            readOnly: false,
            browseSupported: true,
          },
        ],
      }
    }
    if (
      path ===
      '/docker/projects/project-1/runtime/volume-files?serviceName=web&target=%2Fdata&path=%2F&limit=300'
    ) {
      return {
        data: {
          projectId: 'project-1',
          serviceName: 'web',
          target: '/data',
          path: '/',
          items: [{ name: 'readme.txt', path: '/readme.txt', kind: 'file', sizeBytes: 14 }],
        },
      }
    }
    if (path === '/docker/services?projectId=project-1&page=1&pageSize=100') {
      return {
        data: {
          items: [{ id: 'service-1', name: 'web', projectId: 'project-1' }],
          total: 1,
          page: 1,
          pageSize: 100,
        },
      }
    }
    if (path === '/docker/services?projectId=project-compose&page=1&pageSize=100') {
      return {
        data: {
          items: [
            {
              id: 'service-compose-web',
              projectId: 'project-compose',
              hostId: 'host-1',
              name: 'web',
              image: 'nginx:alpine',
              status: 'running',
              containerId: 'compose-web-1',
            },
          ],
          total: 1,
          page: 1,
          pageSize: 100,
        },
      }
    }
    if (path === '/docker/projects?page=1&pageSize=15&sourceKind=compose') {
      return { data: { items: [], total: 0, page: 1, pageSize: 15 } }
    }
    if (path === '/docker/projects?page=1&pageSize=15&sourceKind=single_container') {
      return {
        data: {
          items: [
            {
              id: 'project-1',
              hostId: 'host-1',
              name: 'soha-orbstack-smoke',
              slug: 'soha-orbstack-smoke',
              sourceKind: 'single_container',
              status: 'running',
              desiredState: 'running',
              environment: 'local',
              owner: 'admin',
              config: {
                image: 'nginx:alpine',
                architecture: 'arm64',
                ports: [
                  { hostIp: '127.0.0.1', hostPort: 18083, containerPort: 80, protocol: 'tcp' },
                ],
              },
            },
          ],
          total: 1,
          page: 1,
          pageSize: 15,
        },
      }
    }
    if (path === '/virtualization/clusters') {
      return {
        data: [
          {
            id: 'conn-pve',
            name: 'pve-a',
            provider: 'pve',
            enabled: true,
            config: { defaultBridge: 'vmbr0', defaultStorage: 'local-lvm' },
          },
          {
            id: 'conn-kv',
            name: 'kubevirt-a',
            provider: 'kubevirt',
            enabled: true,
            config: { backendUrl: 'https://kube.example:6443' },
          },
        ],
      }
    }
    if (path === '/virtualization/vms?page=1&pageSize=500') {
      return {
        data: {
          items: [
            {
              id: 'vm-1',
              name: 'docker-vm',
              provider: 'pve',
              connectionId: 'conn-pve',
              connectionName: 'pve-a',
              status: 'running',
            },
          ],
          total: 1,
          page: 1,
          pageSize: 500,
        },
      }
    }
    if (path === '/virtualization/images?page=1&pageSize=500') {
      return {
        data: {
          items: [
            {
              id: 'image-pve-template',
              name: 'ubuntu-template',
              provider: 'pve',
              connectionId: 'conn-pve',
              sourceKind: 'template',
              sourceRef: '9000',
            },
            {
              id: 'image-pve-iso',
              name: 'rocky.iso',
              provider: 'pve',
              connectionId: 'conn-pve',
              sourceKind: 'iso',
              sourceRef: 'local:iso/rocky.iso',
              node: 'pve-a',
            },
            {
              id: 'pve-network-vmbr0',
              name: 'vmbr0',
              provider: 'pve',
              connectionId: 'conn-pve',
              sourceKind: 'network',
              node: 'pve-a',
              config: { bridge: true, network: 'vmbr0' },
            },
            {
              id: 'pve-storage-local-lvm',
              name: 'local-lvm',
              provider: 'pve',
              connectionId: 'conn-pve',
              sourceKind: 'storage',
              node: 'pve-a',
              config: { supportsImages: true },
            },
            {
              id: 'image-kv',
              name: 'ubuntu-ds',
              provider: 'kubevirt',
              connectionId: 'conn-kv',
              sourceKind: 'datasource',
              sourceRef: 'default/ubuntu',
            },
            {
              id: 'nad-tenant',
              name: 'tenant-net',
              provider: 'kubevirt',
              connectionId: 'conn-kv',
              sourceKind: 'networkattachmentdefinition',
              namespace: 'default',
              config: { networkAttachmentDefinition: 'default/tenant-net' },
            },
          ],
          total: 6,
          page: 1,
          pageSize: 500,
        },
      }
    }
    if (path === '/virtualization/flavors') {
      return {
        data: [
          {
            id: 'flavor-1',
            name: 'standard-2c4g',
            cpu: 2,
            memoryMiB: 4096,
            diskGiB: 40,
            enabled: true,
          },
        ],
      }
    }
    throw new Error(`Unhandled GET ${path}`)
  }),
  apiPost: vi.fn(
    async (_path: string, _body?: unknown): Promise<{ data: unknown }> => ({
      data: { id: 'operation-1' },
    }),
  ),
  apiPostWithHeaders: vi.fn(async (_path: string, _body?: unknown, _headers?: HeadersInit) => ({
    data: { id: 'operation-1' },
  })),
  apiPostWithSignal: vi.fn(async (_path: string, _body: unknown, _signal: AbortSignal) => ({
    data: {
      entries: [
        {
          id: 'line-1',
          timestamp: '2026-09-21T12:00:00Z',
          message: 'service is ready',
          source: { kind: 'docker', dockerProjectId: 'project-1', dockerService: 'web' },
        },
      ],
      truncated: false,
    },
  })),
  apiPut: vi.fn(async (_path: string, _body?: unknown) => ({ data: { id: 'updated' } })),
  apiDelete: vi.fn(async (_path: string) => ({ data: undefined })),
}))

vi.mock('@/features/auth', () => ({
  hasPermission: (snapshot: { permissionKeys?: string[] } | undefined, key: string) =>
    snapshot?.permissionKeys?.includes(key) ?? false,
  usePermissionSnapshot: () => ({
    data: { data: testState.permissionSnapshot },
    isLoading: false,
    isSuccess: true,
    isFetching: false,
  }),
}))

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (select: (state: { user: { userId: string } }) => unknown) =>
    select({ user: { userId: 'viewer-1' } }),
}))

vi.mock('@/services/api-client', async () => ({
  ApiError: (await import('@/services/api-error')).ApiError,
  api: {
    get: (path: string) => testState.apiGet(path),
    post: (path: string, body?: unknown) => testState.apiPost(path, body),
    postWithSignal: (path: string, body: unknown, signal: AbortSignal) =>
      testState.apiPostWithSignal(path, body, signal),
    postWithHeaders: (path: string, body: unknown, headers: HeadersInit) =>
      testState.apiPostWithHeaders(path, body, headers),
    put: (path: string, body?: unknown) => testState.apiPut(path, body),
    delete: (path: string) => testState.apiDelete(path),
  },
}))

let containers: HTMLDivElement[] = []
let roots: Array<ReturnType<typeof createRoot>> = []

async function renderWithProviders(node: ReactNode, route = '/') {
  const container = document.createElement('div')
  document.body.appendChild(container)
  containers.push(container)

  const root = createRoot(container)
  roots.push(root)
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

  await act(async () => {
    root.render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={[route]}>
          <App>
            <div className="soha-workspace-body">
              <div className="soha-content">{node}</div>
              <SplitCardDrawerHost />
            </div>
          </App>
        </MemoryRouter>
      </QueryClientProvider>,
    )
  })

  await settleQueries(queryClient)
  return container
}

async function settleQueries(queryClient: QueryClient) {
  let idleTicks = 0
  for (let index = 0; index < 50; index += 1) {
    await act(async () => {
      await Promise.resolve()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    if (queryClient.isFetching() === 0 && queryClient.isMutating() === 0) {
      idleTicks += 1
      if (idleTicks >= 3) {
        return
      }
    } else {
      idleTicks = 0
    }
  }
}

async function changeInput(input: HTMLInputElement | null, value: string) {
  expect(input).not.toBeNull()
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set
  await act(async () => {
    setter?.call(input, value)
    input?.dispatchEvent(new Event('input', { bubbles: true }))
  })
}

async function clickButton(label: string) {
  const normalized = label.replace(/\s+/g, '')
  const button = Array.from(document.querySelectorAll('button')).find(
    (item) => item.textContent?.replace(/\s+/g, '') === normalized,
  )
  expect(button).toBeDefined()
  await act(async () => button?.click())
}

describe('docker pages', () => {
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    useSplitCardDrawerStore.getState().resetSplitCard()
    testState.modules = {
      docker: true,
      virtualization: true,
      asset: false,
    }
    testState.permissionSnapshot = {
      permissionKeys: ['docker.hosts.create', 'docker.hosts.update', 'docker.hosts.delete'],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    testState.apiGet.mockClear()
    testState.apiPost.mockClear()
    testState.apiPostWithSignal.mockClear()
    testState.apiPostWithHeaders.mockClear()
    testState.apiPut.mockClear()
    testState.apiDelete.mockClear()
    class ResizeObserverMock {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
    vi.stubGlobal('ResizeObserver', ResizeObserverMock)
    vi.stubGlobal(
      'matchMedia',
      vi.fn().mockImplementation((query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        addListener: vi.fn(),
        removeListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    )
    Object.defineProperty(window, 'getComputedStyle', {
      configurable: true,
      writable: true,
      value: vi.fn().mockReturnValue({
        width: '0px',
        height: '0px',
        overflow: 'auto',
        getPropertyValue: () => '',
      }),
    })
  })

  afterEach(async () => {
    for (const root of roots) {
      await act(async () => root.unmount())
    }
    useSplitCardDrawerStore.getState().resetSplitCard()
    roots = []
    containers.forEach((container) => container.remove())
    containers = []
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('uses server retryability for historical direct operations', async () => {
    testState.permissionSnapshot.permissionKeys = [
      'docker.operations.view',
      'docker.operations.retry',
    ]
    const items = [
      {
        id: 'old-log-read',
        operationKind: 'service_action',
        status: 'failed',
        operationState: { retryable: false },
      },
      {
        id: 'old-port-reserve',
        operationKind: 'port_reserve',
        status: 'failed',
        operationState: { retryable: false },
      },
      {
        id: 'service-restart',
        operationKind: 'service_action',
        status: 'failed',
        operationState: { retryable: true },
      },
      { id: 'older-server-deploy', operationKind: 'project_deploy', status: 'failed' },
    ]
    const fallback = testState.apiGet.getMockImplementation()!
    await testState.apiGet.withImplementation(
      async (path: string) => {
        if (path.startsWith('/docker/operations?')) {
          return { data: { items, total: items.length, page: 1, pageSize: 15 } }
        }
        return fallback(path)
      },
      async () => {
        const container = await renderWithProviders(<OperationsTable />)
        for (const item of items) {
          const row = container.querySelector(`tr[data-row-key="${item.id}"]`)
          expect(row).not.toBeNull()
          expect(row?.querySelector('.soha-docker-task-primary-trigger')).not.toBeNull()
          const trigger = row?.querySelector<HTMLButtonElement>(
            `button[aria-label="更多操作：${item.id}"]`,
          )
          expect(trigger).not.toBeNull()
          await act(async () => {
            trigger?.click()
            await Promise.resolve()
            await new Promise((resolve) => setTimeout(resolve, 0))
          })
          const menuLabels = Array.from(
            document.body.querySelectorAll<HTMLElement>(
              '.ant-dropdown:not(.ant-dropdown-hidden) [role="menuitem"]',
            ),
          ).map((node) => node.textContent?.trim())
          expect(menuLabels).toContain('查看日志')
          expect(menuLabels.includes('重试任务')).toBe(item.operationState?.retryable ?? true)
          await act(async () => {
            trigger?.click()
            await Promise.resolve()
          })
        }
        expect(testState.apiPost).not.toHaveBeenCalled()
      },
    )
  })

  it('opens selected service logs directly without enqueueing an action', async () => {
    testState.permissionSnapshot.permissionKeys = ['docker.services.view', 'docker.services.logs']
    const originalGet = testState.apiGet.getMockImplementation()!
    testState.apiGet.mockImplementation(async (path: string) => {
      if (
        path === '/docker/services?page=1&pageSize=5&projectId=project-1' ||
        path === '/docker/services?projectId=project-1&page=1&pageSize=5'
      ) {
        return originalGet('/docker/services?projectId=project-1&page=1&pageSize=100')
      }
      return originalGet(path)
    })
    try {
      const container = await renderWithProviders(
        <ServicesTable embedded fixedProjectId="project-1" />,
      )
      await act(async () => {
        container.querySelector<HTMLButtonElement>('button[aria-label="更多操作：web"]')?.click()
        await Promise.resolve()
        await new Promise((resolve) => setTimeout(resolve, 0))
      })
      const viewLogsItem = Array.from(
        document.body.querySelectorAll<HTMLElement>('[role="menuitem"]'),
      ).find((node) => node.textContent?.trim() === '查看日志')
      expect(viewLogsItem).toBeDefined()
      await act(async () => {
        viewLogsItem?.click()
        await Promise.resolve()
      })
      for (let i = 0; i < 30 && !testState.apiPostWithSignal.mock.calls.length; i++) {
        await act(async () => {
          await new Promise((resolve) => setTimeout(resolve, 0))
        })
      }
      expect(testState.apiPostWithSignal).toHaveBeenCalledWith(
        '/docker/projects/project-1/logs/query',
        expect.objectContaining({ selector: expect.objectContaining({ dockerService: 'web' }) }),
        expect.any(AbortSignal),
      )
      expect(document.body.textContent).toContain('服务日志 · web')
      expect(testState.apiPost.mock.calls.some(([path]) => path.includes('/actions/'))).toBe(false)
      await act(async () => document.querySelector<HTMLButtonElement>('.ant-drawer-close')?.click())
    } finally {
      testState.apiGet.mockImplementation(originalGet)
    }
  })

  it('builds quick host payload with virtualization resource ids and GiB sizing', () => {
    const payload = buildQuickHostPayload({
      name: 'docker-dev',
      architecture: 'arm64',
      virtualizationConnectionId: 'conn-pve',
      imageId: 'image-pve-template',
      flavorId: 'flavor-1',
      network: 'vmbr0',
      cloudInit: '#cloud-config\npackages:\n  - docker.io',
      config: { providerParams: { snippetStorage: 'local' } },
      cpuCoreCount: 4,
      memoryGiB: 8,
      diskGiB: 80,
      availablePortStart: 20000,
      availablePortEnd: 39999,
    }) satisfies DockerQuickCreateHostInput

    expect(payload).toMatchObject({
      name: 'docker-dev',
      architecture: 'arm64',
      virtualizationConnectionId: 'conn-pve',
      imageId: 'image-pve-template',
      flavorId: 'flavor-1',
      network: 'vmbr0',
      cloudInit: '#cloud-config\npackages:\n  - docker.io',
      config: { providerParams: { snippetStorage: 'local' } },
      memoryBytes: 8 * 1024 ** 3,
      diskBytes: 80 * 1024 ** 3,
    })
    expect(payload).not.toHaveProperty('memoryGiB')
    expect(payload).not.toHaveProperty('diskGiB')
  })

  it('builds quick host payload with KubeVirt network provider params', () => {
    const payload = buildQuickHostPayload({
      name: 'docker-kubevirt',
      architecture: 'amd64',
      virtualizationConnectionId: 'conn-kv',
      imageId: 'image-kv',
      flavorId: 'flavor-1',
      network: 'apps/docker-build-net',
      config: {
        providerParams: {
          networkType: 'multus',
          networkAttachmentDefinition: 'apps/docker-build-net',
          interfaceModel: 'virtio',
          interfaceBinding: 'bridge',
          interfaceName: 'net1',
        },
      },
      cpuCoreCount: 4,
      memoryGiB: 8,
      diskGiB: 80,
    }) satisfies DockerQuickCreateHostInput

    expect(payload).toMatchObject({
      virtualizationConnectionId: 'conn-kv',
      imageId: 'image-kv',
      network: 'apps/docker-build-net',
      config: {
        providerParams: {
          networkType: 'multus',
          networkAttachmentDefinition: 'apps/docker-build-net',
          interfaceModel: 'virtio',
          interfaceBinding: 'bridge',
          interfaceName: 'net1',
        },
      },
      memoryBytes: 8 * 1024 ** 3,
      diskBytes: 80 * 1024 ** 3,
    })
  })

  it('builds compose project payload with typed labels and config', () => {
    const payload = buildProjectPayload({
      hostId: 'host-1',
      name: 'preview-stack',
      sourceKind: '',
      status: '',
      composeContent: '',
      labels: { app: 'preview', managed: true },
      config: {
        serviceName: 'web',
        image: 'nginx:alpine',
        ports: [{ hostPort: 18080, containerPort: 80 }],
      },
    }) satisfies DockerProjectInput

    expect(payload).toMatchObject({
      hostId: 'host-1',
      name: 'preview-stack',
      sourceKind: 'inline_compose',
      status: 'draft',
      composeContent: expect.stringContaining('nginx:alpine'),
      labels: { app: 'preview', managed: true },
      config: {
        serviceName: 'web',
        image: 'nginx:alpine',
        ports: [{ hostPort: 18080, containerPort: 80 }],
      },
    })

    expect(
      buildProjectPayload({
        hostId: 'host-1',
        name: 'remote-stack',
        sourceKind: 'url',
        sourceRef: 'https://example.com/compose.yaml',
        composeContent: 'services:\n  web:\n    image: nginx:alpine\n',
      }).composeContent,
    ).toBeUndefined()
  })

  it('builds structured container start payload for quick Docker app launch', () => {
    const payload = buildContainerStartPayload({
      hostId: 'host-1',
      name: 'preview-api',
      image: 'nginx:alpine',
      architecture: 'arm64',
      restartPolicy: 'unless-stopped',
      ports: [
        {
          name: 'http',
          hostIp: '0.0.0.0',
          hostPort: 18080,
          containerPort: 80,
          protocol: 'tcp',
          exposureScope: 'internal',
          domainName: 'preview.internal.example.com',
          domainScheme: 'https',
          domainTlsEnabled: true,
        },
        {
          name: 'admin',
          hostIp: '127.0.0.1',
          hostPort: 18081,
          containerPort: 8080,
          protocol: 'tcp',
          exposureScope: 'vpn',
        },
      ],
      volumes: [
        { type: 'bind', source: '/data/preview', target: '/usr/share/nginx/html', readOnly: true },
      ],
      environmentVariables: [{ name: 'APP_ENV', value: 'test' }],
      resources: { cpus: 0.5, memoryMiB: 512, memoryReservationMiB: 256 },
      labels: { app: 'preview-api' },
      config: { command: 'nginx -g daemon off;' },
    }) satisfies DockerContainerStartInput

    expect(payload).toMatchObject({
      hostId: 'host-1',
      architecture: 'arm64',
      containerPort: 80,
      hostPort: 18080,
      domainScheme: 'https',
      ports: [
        { hostPort: 18080, containerPort: 80, protocol: 'tcp' },
        { hostPort: 18081, containerPort: 8080, exposureScope: 'vpn' },
      ],
      volumes: [{ source: '/data/preview', target: '/usr/share/nginx/html', readOnly: true }],
      environmentVariables: [{ name: 'APP_ENV', value: 'test' }],
      resources: {
        cpus: 0.5,
        memoryBytes: 512 * 1024 ** 2,
        memoryReservationBytes: 256 * 1024 ** 2,
      },
      labels: { app: 'preview-api' },
      config: { command: 'nginx -g daemon off;' },
    })
    expect(payload).not.toHaveProperty('resources.memoryMiB')
    expect(payload).not.toHaveProperty('resources.memoryReservationMiB')
  })

  it('builds Git Dockerfile source payload and pins local image pull policy', () => {
    const payload = buildContainerStartPayload({
      hostId: 'host-1',
      name: 'preview-api',
      image: 'preview-api:git-main',
      sourceKind: 'git_dockerfile',
      gitBuild: {
        repositoryUrl: 'https://github.com/opensoha/example.git',
        ref: 'feature/runtime',
        dockerfilePath: 'deploy/Dockerfile',
        contextDir: '.',
        pull: true,
      },
      ports: [{ hostPort: 18080, containerPort: 8080 }],
    }) satisfies DockerContainerStartInput

    expect(payload).toMatchObject({
      sourceKind: 'git_dockerfile',
      image: 'preview-api:git-main',
      imagePullPolicy: 'never',
      gitBuild: {
        repositoryUrl: 'https://github.com/opensoha/example.git',
        ref: 'feature/runtime',
        dockerfilePath: 'deploy/Dockerfile',
        contextDir: '.',
        pull: true,
        noCache: false,
      },
    })
  })

  it('defaults runtime-host onboarding to quick Agent installation', async () => {
    await renderWithProviders(
      <RuntimeHostModal onClose={() => undefined} open />,
      '/compute/runtimes/hosts',
    )

    expect(document.body.textContent).toContain('接入运行时主机')
    expect(document.body.textContent).toContain('快速安装 Agent')
    expect(document.body.textContent).toContain('已有 Agent')
    expect(document.body.textContent).not.toContain('Agent Endpoint')
    const labels = Array.from(document.querySelectorAll('label')).map((item) => item.textContent)
    expect(labels).not.toContain('Agent ID')
    expect(labels).not.toContain('IP 地址')
    expect(labels).not.toContain('Docker 版本')
    expect(labels).not.toContain('Compose 版本')
    expect(labels).not.toContain('架构')
    expect(document.body.textContent).not.toContain('虚拟化连接')
    expect(document.body.textContent).not.toContain('启动源')
    expect(testState.apiGet).not.toHaveBeenCalledWith('/virtualization/clusters')

    const manualOption = Array.from(document.querySelectorAll('.ant-segmented-item')).find((item) =>
      item.textContent?.includes('已有 Agent'),
    ) as HTMLElement | undefined
    await act(async () => manualOption?.click())
    expect(document.body.textContent).toContain('Agent Endpoint')

    expect(document.querySelector('.soha-step-form__steps')).toBeNull()
    expect(document.body.textContent).toContain('关联虚拟机')
    expect(document.querySelector('#availablePortStart')).not.toBeNull()
    expect(testState.apiGet).toHaveBeenCalledWith('/virtualization/vms?page=1&pageSize=500')
  })

  it.each([['ports', '新增映射', () => <PortsTable />, 'hostPort', '']] as const)(
    'opens %s with defaults and validates the single form',
    async (resource, label, page, field, value) => {
      testState.permissionSnapshot.permissionKeys = [
        `docker.${resource}.view`,
        `docker.${resource}.create`,
      ]
      await renderWithProviders(<StrictMode>{page()}</StrictMode>, `/compute/runtimes/${resource}`)
      await clickButton(label)
      expect(document.querySelector('.soha-step-form__steps')).toBeNull()
      const input = document.querySelector<HTMLInputElement | HTMLTextAreaElement>(`#${field}`)
      expect(input).not.toBeNull()
      expect(input?.value).toContain(value)
      const inspector = document.querySelector('[data-testid="docker-port-form-inspector"]')
      expect(inspector).not.toBeNull()
      expect(document.querySelector('.ant-modal')).toBeNull()
      expect(inspector?.textContent).toContain('tcp')
      expect(inspector?.textContent).toContain('内部')
      await act(async () => {
        inspector
          ?.querySelector('form')
          ?.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
        await new Promise((resolve) => setTimeout(resolve, 0))
      })
      expect(testState.apiPost).not.toHaveBeenCalled()
      expect(document.querySelector('#name')?.getAttribute('aria-invalid')).toBe('true')
      expect(document.querySelector('#hostPort')?.getAttribute('aria-invalid')).toBe('true')
      expect(document.querySelector('#containerPort')?.getAttribute('aria-invalid')).toBe('true')
    },
  )

  it('removes the new host when Agent installation command generation fails', async () => {
    testState.apiPost.mockImplementation(async (path: string) => {
      if (path === '/docker/hosts') return { data: { id: 'host-created', name: 'runtime-a' } }
      if (path === '/docker/hosts/host-created/agent-installation') {
        throw new Error(
          'Soha 对外访问地址尚未配置，请前往“设置中心 > 运行时配置”设置“访问地址”后重试',
        )
      }
      throw new Error(`Unhandled POST ${path}`)
    })

    await renderWithProviders(
      <RuntimeHostModal onClose={() => undefined} open />,
      '/compute/runtimes/hosts',
    )
    await changeInput(document.querySelector<HTMLInputElement>('#name'), 'runtime-a')
    await clickButton('生成安装命令')
    await act(async () => {
      await Promise.resolve()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    await vi.waitFor(() => expect(testState.apiDelete).toHaveBeenCalledWith('/docker/hosts/host-created'))
    await vi.waitFor(() => expect(document.body.textContent).toContain('Soha 对外访问地址尚未配置'))
    expect(document.body.textContent).not.toContain('Agent 安装命令生成失败')
    expect(document.body.textContent).toContain('临时主机记录已自动清理')
  })

  it('maps existing-host resource sizes to bytes', () => {
    const payload = buildRuntimeHostPayload({
      connectionMode: 'quick',
      name: 'existing-host',
      cpuCoreCount: 6,
      memoryGiB: 12,
      diskGiB: 96,
      virtualizationConnectionId: 'conn-pve',
      vmId: 'vm-1',
      vmName: 'docker-vm',
    })

    expect(payload).toMatchObject({
      name: 'existing-host',
      cpuCoreCount: 6,
      memoryBytes: 12 * 1024 ** 3,
      diskBytes: 96 * 1024 ** 3,
      virtualizationConnectionId: 'conn-pve',
      vmId: 'vm-1',
      vmName: 'docker-vm',
    })
    expect(payload).not.toHaveProperty('connectionMode')
  })

  it('opens one existing-host onboarding action', async () => {
    await renderWithProviders(<DockerHostsPage />, '/compute/runtimes/hosts')

    const createButton = Array.from(document.querySelectorAll('button')).find(
      (button) => button.textContent === '新增主机',
    )
    expect(createButton).toBeTruthy()
    await act(async () => createButton?.click())

    expect(document.body.textContent).toContain('接入运行时主机')
    expect(document.body.textContent).not.toContain('从虚拟化资源构建')
  })

  it('aggregates compose and single-container projects in one tree table', async () => {
    testState.permissionSnapshot = {
      permissionKeys: [
        'docker.projects.view',
        'docker.projects.create',
        'docker.projects.update',
        'docker.projects.delete',
        'docker.projects.deploy',
        'docker.ports.create',
        'docker.ports.update',
        'docker.ports.delete',
      ],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    await renderWithProviders(<DockerProjectsPage />)

    expect(document.querySelector('.soha-docker-management-tabs')).toBeNull()
    expect(document.body.textContent).toContain('soha-compose-stack')
    expect(document.body.textContent).toContain('soha-orbstack-smoke')
    expect(document.body.textContent).toContain('Compose')
    expect(document.body.textContent).toContain('单容器')
    const tableHeaders = Array.from(document.querySelectorAll('th')).map((item) =>
      item.textContent?.trim(),
    )
    expect(tableHeaders).toContain('项目')
    expect(tableHeaders).toContain('服务')
    expect(tableHeaders).not.toContain('服务 / 项目')
    expect(tableHeaders).toContain('镜像')
    expect(tableHeaders).toContain('端口')
    expect(tableHeaders).not.toContain('镜像 / 端口')
    expect(document.body.textContent).toContain('nginx:alpine')
    expect(document.body.textContent).toContain('127.0.0.1:18083 -> 80/tcp')
    expect(testState.apiGet).not.toHaveBeenCalledWith('/docker/hosts?page=1&pageSize=200')
  })

  it('reviews a redeploy plan before idempotent execution', async () => {
    testState.permissionSnapshot = {
      permissionKeys: ['docker.projects.view', 'docker.projects.deploy'],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    testState.apiPost.mockResolvedValueOnce({
      data: {
        capability: 'docker.projects.deploy.trigger',
        target: 'project-1',
        ready: true,
        riskLevel: 'execute',
        requiresApproval: true,
        changes: [
          {
            action: 'redeploy',
            resource: 'docker-project',
            summary: '销毁并重建 soha-orbstack-smoke，保留数据卷。',
            sensitiveValuesRedacted: false,
          },
        ],
        warnings: ['将重新拉取镜像。'],
      },
    } as never)
    await renderWithProviders(<DockerProjectsPage />)

    await act(async () => {
      ;(
        document.querySelector(
          'button[aria-label="更多操作：soha-compose-stack"]',
        ) as HTMLButtonElement | null
      )?.click()
      await Promise.resolve()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    const composeMenuLabels = Array.from(
      document.body.querySelectorAll<HTMLElement>(
        '.ant-dropdown:not(.ant-dropdown-hidden) [role="menuitem"]',
      ),
    ).map((node) => node.textContent?.trim())
    expect(composeMenuLabels).not.toContain('销毁重建应用')

    const smokeTrigger = document.querySelector(
      'button[aria-label="更多操作：soha-orbstack-smoke"]',
    ) as HTMLButtonElement | null
    expect(smokeTrigger).not.toBeNull()
    await act(async () => {
      smokeTrigger?.click()
      await Promise.resolve()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    const redeployItem = Array.from(
      document.body.querySelectorAll<HTMLElement>(
        '.ant-dropdown:not(.ant-dropdown-hidden) [role="menuitem"]',
      ),
    ).find((node) => node.textContent?.trim() === '销毁重建应用')
    expect(redeployItem).toBeDefined()
    await act(async () => {
      redeployItem?.click()
      await Promise.resolve()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(testState.apiPost).toHaveBeenCalledWith('/docker/projects/project-1/deploy/plan', {
      action: 'redeploy',
    })
    expect(document.body.textContent).toContain('销毁并重建 soha-orbstack-smoke')
    expect(document.body.textContent).toContain('将重新拉取镜像')
    const approvalCheckbox = document.querySelector(
      '.ant-modal input[type="checkbox"]',
    ) as HTMLInputElement | null
    expect(approvalCheckbox).not.toBeNull()
    await act(async () => approvalCheckbox?.click())
    const confirmButton = Array.from(document.querySelectorAll('.ant-modal-footer button')).find(
      (button) => button.textContent?.includes('销毁重建'),
    ) as HTMLButtonElement | undefined
    expect(confirmButton).toBeDefined()
    await act(async () => {
      confirmButton?.click()
      await Promise.resolve()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(testState.apiPostWithHeaders).toHaveBeenCalledWith(
      '/docker/projects/project-1/deploy',
      { action: 'redeploy' },
      expect.objectContaining({ 'Idempotency-Key': expect.any(String) }),
    )
  })

  it('opens quick start as a two-step Pane-4 inspector and reveals Git Dockerfile fields', async () => {
    testState.permissionSnapshot = {
      permissionKeys: [
        'docker.projects.view',
        'docker.projects.create',
        'docker.projects.update',
        'docker.projects.delete',
        'docker.projects.deploy',
        'docker.ports.create',
        'docker.ports.update',
        'docker.ports.delete',
      ],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    await renderWithProviders(<DockerProjectsPage />)

    expect(
      Array.from(document.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('快速启动'),
      ),
    ).toBeUndefined()
    expect(
      Array.from(document.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('创建 Compose'),
      ),
    ).toBeUndefined()
    const createButton = Array.from(document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('新建容器'),
    )
    expect(createButton).toBeDefined()
    await act(async () => {
      createButton?.click()
      await Promise.resolve()
    })

    const inspector = document.querySelector('[data-testid="docker-container-create-inspector"]')
    expect(inspector).not.toBeNull()
    expect(document.querySelector('.ant-modal')).toBeNull()
    const nameInput = inspector?.querySelector('input#name') as HTMLInputElement | null
    expect(nameInput).not.toBeNull()
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set
      setter?.call(nameInput, 'shared-app')
      nameInput?.dispatchEvent(new Event('input', { bubbles: true }))
      nameInput?.dispatchEvent(new Event('change', { bubbles: true }))
    })

    const stepTitles = Array.from(inspector?.querySelectorAll('.ant-steps-item-title') ?? [])
      .map((item) => item.textContent?.trim())
      .filter(Boolean)
    expect(stepTitles).toEqual(['基础与镜像', '端口、卷与运行配置'])
    expect(inspector?.textContent).toContain('部署方式')
    expect(inspector?.textContent).toContain('应用与目标')
    expect(inspector?.textContent).toContain('已有镜像')
    const activeStep = inspector?.querySelector('form > div:not([hidden])')
    expect(
      Array.from(activeStep?.querySelectorAll('.soha-compute-form-section__title') ?? []).map(
        (item) => item.textContent?.trim(),
      ),
    ).toEqual(['部署方式', '应用与目标', '来源方式', '镜像与构建'])
    const gitSegment = Array.from(inspector?.querySelectorAll('.ant-segmented-item') ?? []).find(
      (item) => item.textContent?.includes('Git 构建'),
    ) as HTMLElement | undefined
    expect(gitSegment).toBeDefined()
    await act(async () => {
      gitSegment?.click()
      await Promise.resolve()
    })

    expect(inspector?.textContent).toContain('Git 仓库')
    expect(inspector?.textContent).toContain('分支 / Tag / Commit')
    expect(inspector?.textContent).toContain('Dockerfile')
    expect(inspector?.textContent).toContain('构建目录')

    // Switching to Compose preserves shared application name
    const composeSegment = Array.from(
      inspector?.querySelectorAll('.ant-segmented-item') ?? [],
    ).find((item) => item.textContent?.includes('Compose 编排')) as HTMLElement | undefined
    expect(composeSegment).toBeDefined()
    await act(async () => {
      composeSegment?.click()
      await Promise.resolve()
    })
    expect((inspector?.querySelector('input#name') as HTMLInputElement | null)?.value).toBe(
      'shared-app',
    )
    expect(inspector?.textContent).toContain('项目设置')
  })

  it('defaults unified Docker create inspector to Compose when only create permission is granted', async () => {
    testState.permissionSnapshot = {
      permissionKeys: ['docker.projects.view', 'docker.projects.create'],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    await renderWithProviders(<DockerProjectsPage />)

    const createButton = Array.from(document.querySelectorAll('button')).find((button) =>
      button.textContent?.includes('新建容器'),
    )
    expect(createButton).toBeDefined()
    await act(async () => {
      createButton?.click()
      await Promise.resolve()
    })

    const inspector = document.querySelector('[data-testid="docker-container-create-inspector"]')
    expect(inspector).not.toBeNull()
    expect(document.querySelector('.ant-modal')).toBeNull()
    expect(inspector?.textContent).toContain('新建容器')

    const singleOption = Array.from(inspector?.querySelectorAll('.ant-segmented-item') ?? []).find(
      (item) => item.textContent?.includes('单容器'),
    )
    expect(singleOption?.classList.contains('ant-segmented-item-disabled')).toBe(true)

    const stepTitles = Array.from(inspector?.querySelectorAll('.ant-steps-item-title') ?? [])
      .map((item) => item.textContent?.trim())
      .filter(Boolean)
    expect(stepTitles).toEqual(['基础与项目设置', '编排内容'])

    const stepPanels = Array.from(inspector?.querySelectorAll('form > div') ?? []) as HTMLElement[]
    expect(stepPanels).toHaveLength(2)
    expect(stepPanels[0]?.textContent).toContain('Docker 主机')
    expect(stepPanels[0]?.textContent).toContain('描述')
    expect(stepPanels[0]?.textContent).not.toContain('Slug')
    expect(stepPanels[0]?.textContent).toContain('负责人')
    expect(stepPanels[0]?.textContent).toContain('TTL 秒数')
    expect(stepPanels[0]?.textContent).not.toContain('目标态')
    expect(stepPanels[0]?.textContent).not.toContain('状态')
    expect(stepPanels[1]?.textContent).toContain('在线编辑')
    expect(stepPanels[1]?.textContent).toContain('在线获取')
    expect(stepPanels[1]?.textContent).toContain('Git 仓库')
    expect(stepPanels[1]?.textContent).not.toContain('项目模板')
    expect(stepPanels[1]?.textContent).toContain('.env')
    expect(stepPanels[1]?.textContent).not.toContain('来源引用')
    expect(stepPanels[1]?.textContent).not.toContain('模板 ID')

    const ttlInput = inspector?.querySelector('#ttlSeconds') as HTMLInputElement | null
    expect(ttlInput?.value).toBe('600')

    const urlSegment = Array.from(inspector?.querySelectorAll('.ant-segmented-item') ?? []).find(
      (item) => item.textContent?.includes('在线获取'),
    ) as HTMLElement | undefined
    await act(async () => {
      urlSegment?.click()
      await Promise.resolve()
    })
    expect(inspector?.textContent).toContain('Compose URL')
    expect(inspector?.textContent).not.toContain('项目模板')
  })

  it('expands compose projects with their services when service access is available', async () => {
    testState.permissionSnapshot = {
      permissionKeys: ['docker.projects.view', 'docker.services.view'],
      visibleMenuIds: [],
      visibleMenus: [],
    }

    const container = await renderWithProviders(<DockerProjectsPage />)

    expect(container.textContent).toContain('soha-compose-stack')
    expect(container.textContent).toContain('web')
    expect(container.textContent).toContain('compose-web-1')
    expect(testState.apiGet).toHaveBeenCalledWith(
      '/docker/services?projectId=project-compose&page=1&pageSize=100',
    )
    expect(testState.apiGet).not.toHaveBeenCalledWith('/docker/services?page=1&pageSize=300')
    expect(
      container.querySelector('[data-row-key="project-compose:service:service-compose-web"]'),
    ).not.toBeNull()
  })

  it('fails closed when the Docker module is disabled', async () => {
    testState.modules = {
      docker: false,
      virtualization: true,
      asset: false,
    }
    testState.permissionSnapshot = {
      permissionKeys: [
        'docker.projects.view',
        'docker.projects.create',
        'docker.projects.update',
        'docker.projects.delete',
        'docker.projects.deploy',
        'docker.services.view',
        'docker.services.create',
        'docker.services.update',
        'docker.services.delete',
        'docker.ports.create',
        'docker.ports.update',
        'docker.ports.delete',
      ],
      visibleMenuIds: [],
      visibleMenus: [],
    }

    await renderWithProviders(<DockerProjectsPage />)

    expect(testState.apiGet).toHaveBeenCalledWith('/modules')
    expect(testState.apiGet).not.toHaveBeenCalledWith('/docker/projects?page=1&pageSize=15')
    expect(testState.apiGet).not.toHaveBeenCalledWith('/docker/hosts?page=1&pageSize=200')
    expect(document.body.textContent).not.toContain('新建容器')
    expect(document.body.textContent).not.toContain('创建 Compose')
    expect(document.body.textContent).not.toContain('快速启动')
  })

  it('hides Docker runtime tabs and does not fetch runtime data without service permissions', async () => {
    testState.permissionSnapshot = {
      permissionKeys: ['docker.projects.view'],
      visibleMenuIds: [],
      visibleMenus: [],
    }

    const container = await renderWithProviders(
      <Routes>
        <Route path="/docker/projects/:projectId" element={<DockerProjectDetailPage />} />
      </Routes>,
      '/docker/projects/project-1',
    )

    const tabTexts = Array.from(container.querySelectorAll('.ant-tabs-tab-btn'))
      .map((node) => node.textContent?.trim())
      .filter(Boolean)
    expect(container.querySelector('.soha-management-detail-header')).not.toBeNull()
    expect(tabTexts).toContain('资源关系')
    expect(container.querySelector('.soha-resource-tabs')).not.toBeNull()
    expect(container.querySelector('.soha-workload-detail-tabs')).not.toBeNull()
    expect(tabTexts).toContain('概览')
    expect(tabTexts).toContain('配置')
    expect(tabTexts).not.toContain('日志')
    expect(tabTexts).not.toContain('Shell')
    expect(tabTexts).not.toContain('卷文件')
    expect(container.textContent).toContain('Docker 主机')
    expect(container.textContent).not.toContain('项目概览')
    expect(container.textContent).not.toContain('容器状态')
    expect(testState.apiGet).toHaveBeenCalledWith('/docker/projects/project-1')
    expect(testState.apiGet).not.toHaveBeenCalledWith(
      '/docker/services?projectId=project-1&page=1&pageSize=100',
    )
    expect(testState.apiGet.mock.calls.some(([path]) => String(path).includes('/runtime/'))).toBe(
      false,
    )
  })

  it.each([
    ['view only', ['docker.projects.view', 'docker.services.view']],
    [
      'view and legacy manage',
      ['docker.projects.view', 'docker.services.view', 'docker.services.manage'],
    ],
    ['files without inventory', ['docker.projects.view', 'docker.services.files']],
  ])('does not load volume files with %s permissions', async (_name, permissionKeys) => {
    testState.permissionSnapshot = {
      permissionKeys: permissionKeys as string[],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    const container = await renderWithProviders(
      <Routes>
        <Route path="/docker/projects/:projectId" element={<DockerProjectDetailPage />} />
      </Routes>,
      '/docker/projects/project-1',
    )
    expect(
      Array.from(container.querySelectorAll('.ant-tabs-tab-btn')).map((node) =>
        node.textContent?.trim(),
      ),
    ).not.toContain('卷文件')
    expect(
      testState.apiGet.mock.calls.some(([path]) => String(path).includes('/runtime/volume')),
    ).toBe(false)
    expect(
      testState.apiPost.mock.calls.some(([path]) =>
        String(path).includes('/runtime/volume-file/read'),
      ),
    ).toBe(false)
  })

  it('opens volume files with explicit inventory and file permissions', async () => {
    testState.apiPost.mockResolvedValueOnce({
      data: {
        file: {
          projectId: 'project-1',
          serviceName: 'web',
          target: '/data',
          path: '/readme.txt',
          content: 'synthetic file',
          sizeBytes: 14,
          truncated: false,
        },
      },
    })

    testState.permissionSnapshot = {
      permissionKeys: ['docker.projects.view', 'docker.services.view', 'docker.services.files'],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    const container = await renderWithProviders(
      <Routes>
        <Route path="/docker/projects/:projectId" element={<DockerProjectDetailPage />} />
      </Routes>,
      '/docker/projects/project-1',
    )
    const volumesTab = Array.from(
      container.querySelectorAll<HTMLElement>('.ant-tabs-tab-btn'),
    ).find((node) => node.textContent?.trim() === '卷文件')
    expect(volumesTab).toBeDefined()
    expect(
      testState.apiGet.mock.calls.some(([path]) => String(path).includes('/runtime/volume')),
    ).toBe(false)
    await act(async () => volumesTab?.click())
    await vi.waitFor(async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0))
      })
      expect(testState.apiGet).toHaveBeenCalledWith(
        '/docker/projects/project-1/runtime/volumes?serviceName=web',
      )
      expect(testState.apiGet).toHaveBeenCalledWith(
        '/docker/projects/project-1/runtime/volume-files?serviceName=web&target=%2Fdata&path=%2F&limit=300',
      )
      expect(container.querySelector('.soha-docker-volume-file-row')?.textContent).toContain(
        'readme.txt',
      )
    })
    await act(async () =>
      container.querySelector<HTMLButtonElement>('.soha-docker-volume-file-row')?.click(),
    )
    await vi.waitFor(async () => {
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0))
      })
      expect(testState.apiPost).toHaveBeenCalledWith(
        '/docker/projects/project-1/runtime/volume-file/read',
        { serviceName: 'web', target: '/data', path: '/readme.txt', limitBytes: 262144 },
      )
      expect(testState.apiPost).toHaveBeenCalledTimes(1)
      expect(
        testState.apiGet.mock.calls.some(([path]) =>
          String(path).includes('/runtime/volume-file?'),
        ),
      ).toBe(false)
      expect(
        container.querySelector<HTMLTextAreaElement>('.soha-docker-volume-preview textarea')?.value,
      ).toBe('synthetic file')
    })
  })

  it('gates project overview services and log tabs with their matching permissions', async () => {
    testState.permissionSnapshot = {
      permissionKeys: ['docker.projects.view', 'docker.services.view'],
      visibleMenuIds: [],
      visibleMenus: [],
    }

    let container = await renderWithProviders(
      <Routes>
        <Route path="/docker/projects/:projectId" element={<DockerProjectDetailPage />} />
      </Routes>,
      '/docker/projects/project-1',
    )
    let tabTexts = Array.from(container.querySelectorAll('.ant-tabs-tab-btn')).map((node) =>
      node.textContent?.trim(),
    )
    expect(tabTexts).not.toContain('服务')
    expect(tabTexts).not.toContain('日志')
    expect(container.textContent).toContain('容器状态')
    expect(container.textContent).not.toContain('项目概览')
    expect(container.textContent).toContain('Docker 主机')
    expect(container.textContent).toContain('容器 1')
    expect(
      container.querySelector('[role="tabpanel"][aria-hidden="false"] .soha-admin-table-shell'),
    ).not.toBeNull()
    expect(testState.apiGet).toHaveBeenCalledWith(
      '/docker/services?page=1&pageSize=5&projectId=project-1',
    )

    container.remove()
    testState.permissionSnapshot = {
      permissionKeys: ['docker.projects.view', 'docker.services.logs'],
      visibleMenuIds: [],
      visibleMenus: [],
    }

    container = await renderWithProviders(
      <Routes>
        <Route path="/docker/projects/:projectId" element={<DockerProjectDetailPage />} />
      </Routes>,
      '/docker/projects/project-1',
    )
    tabTexts = Array.from(container.querySelectorAll('.ant-tabs-tab-btn')).map((node) =>
      node.textContent?.trim(),
    )
    expect(tabTexts).not.toContain('服务')
    expect(tabTexts).toContain('日志')
  })

  it('omits list filters from project overview services and port tabs', async () => {
    testState.permissionSnapshot = {
      permissionKeys: [
        'docker.projects.view',
        'docker.services.view',
        'docker.services.logs',
        'docker.ports.view',
        'docker.ports.create',
      ],
      visibleMenuIds: [],
      visibleMenus: [],
    }

    const container = await renderWithProviders(
      <Routes>
        <Route path="/docker/projects/:projectId" element={<DockerProjectDetailPage />} />
      </Routes>,
      '/docker/projects/project-1',
    )

    expect(
      container.querySelector('[role="tabpanel"][aria-hidden="false"] .soha-vrt-query'),
    ).toBeNull()
    expect(
      container.querySelector('[role="tabpanel"][aria-hidden="false"] .soha-admin-table-shell'),
    ).not.toBeNull()

    const portTab = Array.from(container.querySelectorAll<HTMLElement>('.ant-tabs-tab-btn')).find(
      (item) => item.textContent?.trim() === '端口映射',
    )
    expect(portTab).toBeDefined()
    await act(async () => portTab?.click())
    expect(
      container.querySelector('[role="tabpanel"][aria-hidden="false"] .soha-vrt-query'),
    ).toBeNull()
    expect(
      container.querySelector('[role="tabpanel"][aria-hidden="false"] .soha-admin-table-shell'),
    ).not.toBeNull()

    expect(container.textContent).toContain('新增映射')
  })

  it('distinguishes standalone vs VM-backed Docker hosts with inline unified search and no expandable row', async () => {
    const defaultImpl = testState.apiGet.getMockImplementation()!
    testState.apiGet.mockImplementation(async (path: string) => {
      if (path.startsWith('/docker/hosts?page=1&pageSize=15')) {
        return {
          data: {
            items: [
              { id: 'h-bare', name: 'bare-metal-01', status: 'online', architecture: 'amd64' },
              {
                id: 'h-vm',
                name: 'vm-docker-01',
                status: 'online',
                architecture: 'arm64',
                vmId: 'vm-1',
                vmName: 'docker-vm',
              },
            ],
            total: 2,
            page: 1,
            pageSize: 15,
          },
        }
      }
      return defaultImpl(path)
    })
    try {
      const container = await renderWithProviders(<DockerHostsPage />, '/compute/runtimes/hosts')
      expect(
        container.querySelector('.soha-admin-table-toolbar .soha-compute-toolbar.is-inline'),
      ).not.toBeNull()
      expect(container.querySelector('.soha-compute-filter-btn')).toBeNull()
      expect(container.querySelector('.soha-vrt-query')).toBeNull()
      expect(container.querySelector('.ant-table-row-expand-icon')).toBeNull()
      expect(container.textContent).toContain('bare-metal-01')
      expect(container.textContent).toContain('独立主机')
      expect(container.textContent).toContain('vm-docker-01')
      expect(container.textContent).toContain('VM 承载')
      expect(
        container.querySelector('a[href="/compute/virtualization/vms/vm-1"]')?.textContent,
      ).toContain('docker-vm')

      const searchInput = container.querySelector<HTMLInputElement>(
        '.soha-compute-toolbar__search input',
      )
      expect(searchInput).not.toBeNull()
      await act(async () => {
        const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set
        setter?.call(searchInput, 'vm-docker')
        searchInput!.dispatchEvent(new Event('input', { bubbles: true }))
        searchInput!.dispatchEvent(new Event('change', { bubbles: true }))
      })
      await vi.waitFor(() => {
        expect(testState.apiGet).toHaveBeenCalledWith(
          '/docker/hosts?page=1&pageSize=15&search=vm-docker',
        )
      })

      const statusHeader = Array.from(
        container.querySelectorAll<HTMLElement>('.ant-table-column-sorters'),
      ).find((el) => el.textContent?.includes('状态'))
      expect(statusHeader).toBeDefined()
      await act(async () => {
        statusHeader!.click()
      })
      await vi.waitFor(() => {
        expect(testState.apiGet).toHaveBeenCalledWith(
          '/docker/hosts?page=1&pageSize=15&search=vm-docker&sortBy=status&sortOrder=asc',
        )
      })
    } finally {
      testState.apiGet.mockImplementation(defaultImpl)
    }
  })

  it('renders Docker host hardware fingerprint, hosted projects tab, and gates assetContextSlot behind asset module', async () => {
    testState.permissionSnapshot = {
      permissionKeys: [
        'docker.hosts.view',
        'docker.projects.view',
        'docker.projects.create',
        'docker.projects.deploy',
        'docker.ports.create',
      ],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    testState.modules.asset = false
    const container = await renderWithProviders(
      <Routes>
        <Route
          path="/compute/runtimes/hosts/:id"
          element={<DockerHostDetailPage assetContextSlot={<div>资产上下文卡片</div>} />}
        />
      </Routes>,
      '/compute/runtimes/hosts/host-1',
    )
    const fpCard = container.querySelector('[data-testid="docker-host-hardware-fingerprint"]')
    expect(fpCard).not.toBeNull()
    expect(fpCard?.textContent).toContain('SN-123456')
    expect(fpCard?.textContent).toContain('11111111-2222-3333-4444-555555555555')
    expect(fpCard?.textContent).toContain('QEMU / Standard PC')
    expect(fpCard?.textContent).toContain('52:54:00:12:34:56')
    expect(container.querySelector('[data-testid="docker-host-asset-slot"]')).toBeNull()

    const projectsTab = Array.from(
      container.querySelectorAll<HTMLElement>('.ant-tabs-tab-btn'),
    ).find((node) => node.textContent?.trim() === '容器项目')
    expect(projectsTab).toBeDefined()
    await act(async () => projectsTab?.click())
    await vi.waitFor(() =>
      expect(container.textContent).toContain('在此主机快速启动'),
    )
    expect(container.textContent).toContain('soha-orbstack-smoke')

    testState.modules.asset = true
    const containerWithAsset = await renderWithProviders(
      <Routes>
        <Route
          path="/compute/runtimes/hosts/:id"
          element={<DockerHostDetailPage assetContextSlot={<div>资产上下文卡片</div>} />}
        />
      </Routes>,
      '/compute/runtimes/hosts/host-1',
    )
    expect(
      containerWithAsset.querySelector('[data-testid="docker-host-asset-slot"]')?.textContent,
    ).toContain('资产上下文卡片')
  })

  it('shows ComputeInteractivePaneBar inside SplitInspector on DockerProjectDetailPage logs and terminal tabs', async () => {
    testState.permissionSnapshot = {
      permissionKeys: [
        'docker.projects.view',
        'docker.services.view',
        'docker.services.logs',
        'docker.services.terminal',
      ],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    const container = await renderWithProviders(
      <Routes>
        <Route
          path="/compute/runtimes/projects/:projectId"
          element={
            <SplitInspector open title="项目详情" onClose={() => undefined} onOpenFull={() => undefined}>
              <DockerProjectDetailPage />
            </SplitInspector>
          }
        />
      </Routes>,
      '/compute/runtimes/projects/project-1?tab=logs',
    )
    const aside = container.querySelector('aside.soha-split-card-drawer')
    expect(aside).not.toBeNull()
    expect(aside?.textContent).toContain('加宽视图')
    expect(aside?.textContent).toContain('打开完整页')

    const shellTab = Array.from(aside?.querySelectorAll<HTMLElement>('.ant-tabs-tab-btn') ?? []).find(
      (node) => node.textContent?.trim() === 'Shell',
    )
    expect(shellTab).toBeDefined()
    await act(async () => shellTab?.click())
    expect(aside?.textContent).toContain('加宽视图')
    expect(aside?.textContent).toContain('打开完整页')
  })

  it('renders DockerOperationLogViewer status, timestamps, logs, and action gates', async () => {
    testState.permissionSnapshot = {
      permissionKeys: ['docker.operations.view', 'docker.operations.retry'],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    const container = await renderWithProviders(
      <DockerOperationLogViewer operationId="op-view-1" />,
    )
    await vi.waitFor(() => expect(container.textContent).toContain('pull image failed: timeout'))
    expect(container.textContent).toContain('op-view-1')
    expect(container.textContent).toContain('失败')
    const timeLabel = new Intl.DateTimeFormat('zh-CN', {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
    })
    expect(container.textContent).toContain(timeLabel.format(new Date('2026-12-19T01:00:00Z')))
    expect(container.textContent).toContain(timeLabel.format(new Date('2026-12-19T01:02:00Z')))
    const buttons = Array.from(container.querySelectorAll('button')).map((b) =>
      b.textContent?.replace(/\s+/g, ''),
    )
    expect(buttons.some((label) => label?.includes('重试'))).toBe(true)
    expect(buttons.some((label) => label?.includes('取消'))).toBe(false)
  })
})
