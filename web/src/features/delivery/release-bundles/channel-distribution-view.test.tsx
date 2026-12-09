/** @vitest-environment jsdom */
import { act, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { App } from 'antd'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { DeliveryArtifactTraceResponse, DeliveryChannelPublication } from '../types'
import { ChannelDistributionView } from './channel-distribution-view'
import { ArtifactTraceDrawer } from './artifact-trace-drawer'

const testState = vi.hoisted(() => ({
  permissions: ['delivery.release-bundles.view', 'delivery.releases.trigger'] as string[],
  publications: [] as DeliveryChannelPublication[],
  trace: {
    sha256: 'sha256:' + 'd'.repeat(64),
    matches: [],
  } as DeliveryArtifactTraceResponse,
  reprobe: vi.fn<(id: string) => Promise<DeliveryChannelPublication>>(),
}))

vi.mock('@/features/auth', () => ({
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: testState.permissions,
      },
    },
  }),
  hasPermission: (snapshot: { permissionKeys?: string[] } | undefined, key: string) =>
    Boolean(snapshot?.permissionKeys?.includes(key)),
}))

vi.mock('../api', () => ({
  deliveryApi: {
    applications: {
      list: async () => [{ id: 'app-1', key: 'desktop', name: '桌面客户端' }],
      detail: async () => ({ bindings: [] }),
    },
    releaseBundles: {
      list: async () => [],
    },
    channelPublications: {
      list: async () => testState.publications,
      reprobe: (id: string) => testState.reprobe(id),
      publish: async () => testState.publications[0],
      withdraw: async () => testState.publications[0],
    },
    artifacts: {
      trace: async () => testState.trace,
    },
  },
}))

const mountedRoots: Array<{ root: ReturnType<typeof createRoot>; container: HTMLDivElement }> = []

async function renderView(element: ReactNode) {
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

describe('ChannelDistributionView and ArtifactTraceDrawer B4a', () => {
  beforeEach(() => {
    testState.reprobe.mockReset()
    const pub: DeliveryChannelPublication = {
      id: 'pub-webhook-1',
      applicationId: 'app-1',
      applicationEnvironmentId: 'env-1',
      releaseBundleId: 'bundle-1',
      channelKind: 'controlled_webhook',
      channelKey: 'beta',
      channelName: '内测渠道',
      version: '3.0.0-beta.1',
      manifestDigest: 'sha256:' + 'e'.repeat(64),
      selectedFileDigests: [
        {
          artifactId: 'art-1',
          path: 'dist/desktop-darwin-arm64.dmg',
          platform: 'darwin',
          arch: 'arm64',
          sha256: 'sha256:' + 'd'.repeat(64),
          sizeBytes: 42_000_000,
        },
      ],
      executionStatus: 'completed',
      targetEffectiveStatus: 'pending_channel_ack',
      verificationStatus: 'pending',
      probeUrl: 'https://cdn.example.com/beta/latest.json',
      downloadUrl: 'https://cdn.example.com/beta/3.0.0-beta.1/manifest.json',
      createdAt: '2026-12-09T08:00:00Z',
      updatedAt: '2026-12-09T08:05:00Z',
    }
    testState.publications = [pub]
    testState.reprobe.mockResolvedValue({
      ...pub,
      targetEffectiveStatus: 'published_visible',
      verificationStatus: 'passed',
    })
    testState.trace = {
      sha256: 'sha256:' + 'd'.repeat(64),
      matches: [
        {
          releaseBundle: {
            id: 'bundle-1',
            applicationId: 'app-1',
            version: '3.0.0-beta.1',
            sourceType: 'build',
            status: 'ready',
            artifactKind: 'app_package',
            manifestDigest: 'sha256:' + 'e'.repeat(64),
            signatureStatus: 'verified',
            signatureKeyId: 'release-ed25519',
            createdAt: '2026-12-09T07:50:00Z',
            updatedAt: '2026-12-09T07:50:00Z',
          },
          channelPublications: [pub],
        },
      ],
    }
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

  it('displays channel matrix three-state tags and triggers reprobe via row menu', async () => {
    const container = await renderView(<ChannelDistributionView />)
    expect(container.textContent).toContain('内测渠道')
    expect(container.textContent).toContain('受控 Webhook')
    expect(container.textContent).toContain('执行完成')
    expect(container.textContent).toContain('等待渠道确认')
    expect(container.textContent).toContain('发布到渠道')

    const actionTrigger = container.querySelector<HTMLButtonElement>(
      'button[aria-label*="操作"], button[aria-label*="内测渠道"]',
    )
    expect(actionTrigger).not.toBeNull()
    await act(async () => {
      actionTrigger?.click()
    })
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    const reprobeItem = Array.from(document.body.querySelectorAll('[role="menuitem"]')).find((el) =>
      el.textContent?.includes('补查渠道状态'),
    ) as HTMLElement | undefined
    expect(reprobeItem).toBeDefined()
    await act(async () => {
      reprobeItem?.click()
    })
    expect(testState.reprobe).toHaveBeenCalledWith('pub-webhook-1')
  })

  it('shows channelPublications inside ArtifactTraceDrawer', async () => {
    await renderView(
      <ArtifactTraceDrawer sha256={'sha256:' + 'd'.repeat(64)} onClose={() => undefined} />,
    )
    expect(document.body.textContent).toContain('渠道分发记录')
    expect(document.body.textContent).toContain('内测渠道')
    expect(document.body.textContent).toContain('等待渠道确认')
  })
})
