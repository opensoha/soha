/** @vitest-environment jsdom */
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { DeliveryArtifactTraceResponse, ExecutionArtifact, ReleaseBundle } from '../types'
import { ArtifactInventoryView } from './artifact-inventory-view'
import { ReleaseBundlesPage } from './list-page'
import { ArtifactTraceDrawer } from './artifact-trace-drawer'

const testState = vi.hoisted(() => ({
  bundles: [] as ReleaseBundle[],
  artifacts: [] as ExecutionArtifact[],
  trace: { sha256: '', matches: [] } as DeliveryArtifactTraceResponse,
}))

vi.mock('@/features/auth', () => ({
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: ['delivery.releases.trigger', 'delivery.execution-tasks.view'],
      },
    },
  }),
  hasPermission: (snapshot: { permissionKeys?: string[] } | undefined, key: string) =>
    Boolean(snapshot?.permissionKeys?.includes(key)),
}))

vi.mock('../queries', () => ({
  deliveryQueries: {
    releaseBundles: {
      list: () => ({
        queryKey: ['delivery', 'release-bundles', 'test'],
        queryFn: async () => testState.bundles,
      }),
    },
    artifacts: {
      list: () => ({
        queryKey: ['delivery', 'artifacts', 'test'],
        queryFn: async () => testState.artifacts,
      }),
      trace: () => ({
        queryKey: ['delivery', 'artifacts', 'trace', 'test'],
        queryFn: async () => testState.trace,
      }),
    },
    testing: {
      governanceMatrix: () => ({
        queryKey: ['delivery', 'testing', 'governance', 'test'],
        queryFn: async () => [
          {
            applicationId: 'app-1',
            applicationEnvironmentId: 'binding-1',
            releaseBundleId: 'bundle-1',
            decision: 'allowed',
            requiredPlans: [],
          },
        ],
      }),
    },
  },
}))

const mounted: Array<{ root: ReturnType<typeof createRoot>; container: HTMLDivElement }> = []

async function render(element: React.ReactNode) {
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
  mounted.push({ root, container })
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
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 30))
  })
  return container
}

describe('artifact center', () => {
  beforeEach(() => {
    testState.bundles = [
      {
        id: 'bundle-1',
        applicationId: 'app-1',
        applicationEnvironmentId: 'binding-1',
        version: 'v1.2.3',
        sourceType: 'workflow',
        status: 'completed',
        artifactKind: 'app_package',
        manifestDigest: 'sha256:manifest-1',
        signatureStatus: 'verified',
        signatureKeyId: 'release-key',
        packageFiles: [
          {
            artifactId: 'artifact-package',
            path: 'dist/app.apk',
            platform: 'android',
            arch: 'arm64',
            appVersion: '1.2.3',
            sha256: 'sha256:file-1',
            sizeBytes: 2048,
          },
          {
            artifactId: 'artifact-package-2',
            path: 'dist/app.ipa',
            platform: 'ios',
            arch: 'arm64',
            appVersion: '1.2.3',
            sha256: 'sha256:file-2',
            sizeBytes: 4096,
          },
        ],
        createdAt: '2026-12-09T00:00:00Z',
        updatedAt: '2026-12-09T00:00:00Z',
      },
    ]
    testState.artifacts = [
      {
        id: 'artifact-log',
        applicationId: 'app-1',
        releaseBundleId: 'bundle-1',
        kind: 'build_log',
        name: 'build.log',
        digest: 'sha256:log-1',
        sizeBytes: 512,
      },
    ]
    testState.trace = {
      sha256: 'sha256:file-1',
      matches: [
        {
          releaseBundle: testState.bundles[0],
          packageFile: testState.bundles[0].packageFiles?.[0],
          build: {
            buildId: 'build-1',
            executionTaskId: 'task-1',
            resolvedCommit: 'abcdef123456',
            refName: 'refs/tags/v1.2.3',
            status: 'completed',
          },
          testRuns: [
            {
              id: 'test-run-1',
              testPlanId: 'smoke',
              testPlanVersion: 1,
              applicationId: 'app-1',
              applicationEnvironmentId: 'binding-1',
              triggerSource: 'workflow',
              status: 'passed',
              verdictScope: 'promotion_eligible',
              totalCases: 10,
              passedCases: 10,
              failedCases: 0,
              skippedCases: 0,
              durationMs: 1000,
              createdAt: '2026-12-09T00:00:00Z',
              updatedAt: '2026-12-09T00:00:00Z',
            },
          ],
          approvals: [
            {
              planId: 'release-approval',
              status: 'approved',
              approverId: 'user-1',
              approvedAt: '2026-12-09T00:00:00Z',
            },
          ],
        },
      ],
    }
  })

  afterEach(async () => {
    for (const item of mounted.splice(0)) {
      await act(async () => item.root.unmount())
      item.container.remove()
    }
    vi.restoreAllMocks()
  })

  it('renders non-OCI artifact metadata and the server governance verdict', async () => {
    const container = await render(<ReleaseBundlesPage />)

    expect(container.textContent).toContain('App 安装包')
    expect(container.textContent).toContain('2 个文件 · sha256:manifest-1')
    expect(container.textContent).toContain('已验签')
    expect(container.textContent).toContain('允许晋级')
  })

  it('combines bundle package files and execution artifacts in one inventory', async () => {
    const container = await render(<ArtifactInventoryView />)

    expect(container.textContent).toContain('dist/app.apk')
    expect(container.textContent).toContain('dist/app.ipa')
    expect(container.textContent).toContain('build.log')
    expect(container.textContent).toContain('sha256:file-1')
    expect(container.querySelector('[aria-label="按 SHA-256 反查溯源"]')).not.toBeNull()
    expect(container.textContent).toContain('反查溯源')
  })

  it('shows bundle signature, build provenance, promotion evidence and approvals', async () => {
    await render(<ArtifactTraceDrawer sha256="sha256:file-1" onClose={() => undefined} />)

    expect(document.body.textContent).toContain('sha256:manifest-1')
    expect(document.body.textContent).toContain('abcdef123456')
    expect(document.body.textContent).toContain('refs/tags/v1.2.3')
    expect(document.body.textContent).toContain('可晋级')
    expect(document.body.textContent).toContain('user-1')
  })
})
