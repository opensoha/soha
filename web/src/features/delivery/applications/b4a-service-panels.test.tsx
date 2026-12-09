/** @vitest-environment jsdom */
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { App } from 'antd'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { DeliveryChannelPublication, DeliveryComposeRuntime, ReleaseTarget } from '../types'
import { ComposeServicePanel } from './compose-service-panel'
import { AppChannelServicePanel } from './app-channel-service-panel'

const apiMock = vi.hoisted(() => ({
  composeRuntime: vi.fn<() => Promise<DeliveryComposeRuntime>>(),
  listPublications: vi.fn<() => Promise<DeliveryChannelPublication[]>>(),
  reprobePublication: vi.fn<(id: string) => Promise<DeliveryChannelPublication>>(),
  withdrawPublication: vi.fn<
    (id: string, input?: { reason?: string }) => Promise<DeliveryChannelPublication>
  >(),
}))

vi.mock('../api', () => ({
  deliveryApi: {
    workloads: {
      composeRuntime: () => apiMock.composeRuntime(),
    },
    channelPublications: {
      list: () => apiMock.listPublications(),
      reprobe: (id: string) => apiMock.reprobePublication(id),
      withdraw: (id: string, input?: { reason?: string }) =>
        apiMock.withdrawPublication(id, input),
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

describe('B4a Compose and App Channel service panels', () => {
  beforeEach(() => {
    apiMock.composeRuntime.mockReset()
    apiMock.listPublications.mockReset()
    apiMock.reprobePublication.mockReset()
    apiMock.withdrawPublication.mockReset()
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

  it('renders Compose containers, endpoints, config mounts and permission-gated log/terminal actions', async () => {
    apiMock.composeRuntime.mockResolvedValue({
      applicationId: 'app-1',
      applicationEnvironmentId: 'env-1',
      serviceId: 'svc-web',
      targetId: 'tgt-compose',
      hostId: 'host-1',
      hostName: 'edge-docker-01',
      hostStatus: 'online',
      projectId: 'proj-1',
      projectName: 'shop-compose',
      projectSlug: 'shop-compose',
      projectStatus: 'running',
      containers: [
        {
          id: 'c-1',
          serviceName: 'web',
          containerId: 'cid-1234',
          image: 'registry.example.com/shop/web:v2@sha256:' + 'a'.repeat(64),
          imageDigest: 'sha256:' + 'a'.repeat(64),
          status: 'running',
          healthStatus: 'healthy',
          restartCount: 1,
          cpuPercent: 12.5,
          memoryBytes: 268435456,
          logsStreamUrl: '/api/v1/docker/projects/proj-1/logs/stream?serviceName=web',
          terminalUrl: '/api/v1/docker/projects/proj-1/runtime/terminal?serviceName=web',
          ports: [
            {
              name: 'http',
              url: 'https://shop.example.com',
              scope: 'external',
              protocol: 'tcp',
              hostPort: 8080,
              containerPort: 80,
              domainName: 'shop.example.com',
            },
          ],
        },
      ],
      endpoints: [
        {
          name: 'http',
          url: 'https://shop.example.com',
          scope: 'external',
          protocol: 'tcp',
          hostPort: 8080,
          containerPort: 80,
          domainName: 'shop.example.com',
        },
      ],
      configFileMounts: [
        {
          releaseBundleFilePath: 'configs/nginx.conf',
          targetRelativePath: 'conf.d/nginx.conf',
          mode: '0644',
        },
      ],
      canViewLogs: true,
      canOpenTerminal: false,
      canDeploy: true,
    })

    const container = await renderNode(
      <ComposeServicePanel
        applicationId="app-1"
        applicationEnvironmentId="env-1"
        serviceId="svc-web"
        canViewDockerRuntime
      />,
    )

    expect(container.textContent).toContain('shop-compose')
    expect(container.textContent).toContain('edge-docker-01')
    expect(container.textContent).toContain('https://shop.example.com')
    expect(container.textContent).toContain('configs/nginx.conf → conf.d/nginx.conf')
    expect(container.textContent).toContain('查看日志')
    expect(
      container.querySelector('a[href="/compute/runtimes/projects/proj-1?service=web&tab=logs"]'),
    ).not.toBeNull()
    expect(container.textContent).not.toContain('进入终端')
  })

  it('blocks Compose panel gracefully when docker.projects.view is missing', async () => {
    const container = await renderNode(
      <ComposeServicePanel
        applicationId="app-1"
        applicationEnvironmentId="env-1"
        serviceId="svc-web"
        canViewDockerRuntime={false}
      />,
    )
    expect(container.textContent).toContain('无 Docker 运行态查看权限')
    expect(apiMock.composeRuntime).not.toHaveBeenCalled()
  })

  it('renders App channel pending_channel_ack notice, selected files and invokes reprobe', async () => {
    const pub: DeliveryChannelPublication = {
      id: 'pub-1',
      applicationId: 'app-mobile',
      applicationEnvironmentId: 'env-prod',
      serviceId: 'svc-app',
      targetId: 'tgt-webhook',
      releaseBundleId: 'bundle-1',
      channelKind: 'controlled_webhook',
      channelKey: 'app-store',
      channelName: '外部应用商店',
      version: '2.1.0',
      manifestDigest: 'sha256:' + 'b'.repeat(64),
      selectedFileDigests: [
        {
          artifactId: 'art-1',
          path: 'dist/demo-android-arm64.apk',
          platform: 'android',
          arch: 'arm64',
          appVersion: '2.1.0',
          sha256: 'sha256:' + 'c'.repeat(64),
          sizeBytes: 15_728_640,
          downloadUrl: '/api/v1/delivery/artifacts/art-1/download',
        },
      ],
      executionStatus: 'completed',
      targetEffectiveStatus: 'pending_channel_ack',
      verificationStatus: 'pending',
      probeUrl: 'https://store.example.com/v2.1.0',
      createdAt: '2026-12-09T08:00:00Z',
      updatedAt: '2026-12-09T08:01:00Z',
    }
    apiMock.listPublications.mockResolvedValue([pub])
    apiMock.reprobePublication.mockResolvedValue({
      ...pub,
      targetEffectiveStatus: 'published_visible',
      verificationStatus: 'passed',
    })

    const targets: ReleaseTarget[] = [
      {
        id: 'tgt-webhook',
        clusterId: '',
        namespace: '',
        targetKind: 'artifact_channel',
        executorKind: 'artifact_publish',
        workloadKind: 'ArtifactChannel',
        workloadName: 'app-store',
        enabled: true,
        artifactPublish: {
          channelKind: 'controlled_webhook',
          channelKey: 'app-store',
          channelName: '外部应用商店',
        },
      },
    ]

    const container = await renderNode(
      <AppChannelServicePanel
        applicationId="app-mobile"
        applicationEnvironmentId="env-prod"
        serviceId="svc-app"
        targets={targets}
        canPublish
      />,
    )

    expect(container.textContent).toContain('外部应用商店')
    expect(container.textContent).toContain('等待渠道确认')
    expect(container.textContent).toContain('dist/demo-android-arm64.apk')
    expect(container.textContent).toContain('android / arm64')

    const reprobeBtn = Array.from(container.querySelectorAll('button')).find((btn) =>
      btn.textContent?.includes('补查渠道状态'),
    )
    expect(reprobeBtn).toBeDefined()
    await act(async () => {
      reprobeBtn?.click()
    })
    expect(apiMock.reprobePublication).toHaveBeenCalledWith('pub-1')
  })
})
