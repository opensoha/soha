/** @vitest-environment jsdom */

import { act } from 'react'
import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { DeliveryTestPlansPage } from './plans-page'
import { DeliveryTestRunsPage } from './runs-page'
import { DeliveryQualityGatesPage } from './gates-page'
import { sanitizeReturnTo } from './api'

const apiMocks = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  delete: vi.fn(),
}))

vi.mock('@/features/auth', () => ({
  hasPermission: () => true,
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: [
          'delivery.release-bundles.view',
          'delivery.execution-tasks.view',
          'delivery.workflows.view',
          'delivery.workflows.trigger',
        ],
      },
    },
    isError: false,
    isLoading: false,
  }),
}))

vi.mock('@/services/api-client', () => ({ api: apiMocks }))

const roots: Array<ReturnType<typeof createRoot>> = []

beforeAll(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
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
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  document.body.innerHTML = ''
  vi.clearAllMocks()
})

async function renderTesting(node: React.ReactNode, initialEntry: string) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={[initialEntry]}>{node}</MemoryRouter>
        </QueryClientProvider>
      </AntdApp>,
    )
  })
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
  return container
}

describe('Standalone Delivery Testing Pages', () => {
  it('renders standalone test plans page and preserves safe returnTo context', async () => {
    apiMocks.get.mockImplementation((url: string) => {
      if (url.startsWith('/delivery/test-plans')) {
        return Promise.resolve({
          data: [
            {
              id: 'plan-api',
              applicationId: 'app-1',
              key: 'order-api-smoke',
              name: '订单接口冒烟',
              testKind: 'api',
              executionMode: 'ci_agent_runner',
              runnerLabels: { os: 'linux', tools: 'pytest' },
              reportFormat: 'junit_xml',
              timeoutSeconds: 600,
              enabled: true,
              version: 2,
              createdAt: '2026-12-08T00:00:00Z',
              updatedAt: '2026-12-08T00:00:00Z',
            },
          ],
        })
      }
      return Promise.resolve({ data: [] })
    })

    const container = await renderTesting(
      <DeliveryTestPlansPage />,
      '/delivery/test-plans?returnTo=%2Fapplications%2Fapp-1%3Ftab%3Dservices%26serviceId%3Dsvc-1',
    )
    expect(container.querySelector('.soha-page')).not.toBeNull()
    expect(container.querySelector('[role="tab"]')).toBeNull()
    expect(container.textContent).toContain('返回原服务')
    expect(container.textContent).toContain('订单接口冒烟')
    expect(container.textContent).toContain('os=linux')
  })

  it('distinguishes promotion_eligible vs diagnostic_only (selected v2, live v1)', async () => {
    apiMocks.get.mockImplementation((url: string) => {
      if (url.startsWith('/delivery/test-runs')) {
        return Promise.resolve({
          data: [
            {
              id: 'run-diag',
              testPlanId: 'plan-api',
              testPlanVersion: 1,
              applicationId: 'app-1',
              applicationEnvironmentId: 'env-testa',
              releaseBundleId: 'bundle-v2',
              bundleArtifactDigest: 'sha256:v2',
              triggerSource: 'manual',
              status: 'passed',
              verdictScope: 'diagnostic_only',
              invalidationReason: 'observed_version_mismatch',
              observedTargetProof: {
                selectedBundleDigest: 'sha256:v2',
                observedDigest: 'sha256:v1',
                proofComplete: false,
              },
              totalCases: 12,
              passedCases: 12,
              failedCases: 0,
              skippedCases: 0,
              durationMs: 1200,
              createdAt: '2026-12-08T00:00:00Z',
              updatedAt: '2026-12-08T00:00:00Z',
            },
            {
              id: 'run-promo',
              testPlanId: 'plan-api',
              testPlanVersion: 1,
              applicationId: 'app-1',
              applicationEnvironmentId: 'env-testa',
              releaseBundleId: 'bundle-v2',
              bundleArtifactDigest: 'sha256:v2',
              triggerSource: 'workflow',
              status: 'passed',
              verdictScope: 'promotion_eligible',
              observedTargetProof: {
                selectedBundleDigest: 'sha256:v2',
                observedDigest: 'sha256:v2',
                proofComplete: true,
              },
              totalCases: 12,
              passedCases: 12,
              failedCases: 0,
              skippedCases: 0,
              durationMs: 1100,
              createdAt: '2026-12-08T00:05:00Z',
              updatedAt: '2026-12-08T00:05:00Z',
            },
          ],
        })
      }
      return Promise.resolve({ data: [] })
    })

    const container = await renderTesting(<DeliveryTestRunsPage />, '/delivery/test-runs')
    expect(container.textContent).toContain('调试通过（仅排障）')
    expect(container.textContent).toContain('可晋级通过（已证实实测版本）')
    expect(container.textContent).toContain('sha256:v1')
    expect(container.textContent).toContain('sha256:v2')
  })

  it('renders server-backed quality gates showing blocked diagnostic_only runs', async () => {
    apiMocks.get.mockImplementation((url: string) => {
      if (url.startsWith('/delivery/test-governance')) {
        return Promise.resolve({
          data: [
            {
              applicationId: 'app-1',
              applicationEnvironmentId: 'env-prod',
              environmentKey: 'prod',
              releaseBundleId: 'bundle-v2',
              bundleVersion: 'v2.0.0',
              artifactDigest: 'sha256:v2',
              decision: 'blocked',
              reasons: ['missing passing promotion_eligible testPlanId "plan-api"'],
              requiredPlans: [
                {
                  testPlanId: 'plan-api',
                  testPlanName: '订单接口冒烟',
                  status: 'passed',
                  verdictScope: 'diagnostic_only',
                  latestRunId: 'run-diag',
                  invalidationReason: 'observed_version_mismatch',
                  observedDigest: 'sha256:v1',
                },
              ],
            },
          ],
        })
      }
      return Promise.resolve({ data: [] })
    })

    const container = await renderTesting(<DeliveryQualityGatesPage />, '/delivery/quality-gates')
    expect(container.textContent).toContain('禁止晋级')
    expect(container.textContent).toContain('订单接口冒烟')
    expect(container.textContent).toContain('仅排障（不可晋级）')
    expect(container.textContent).toContain('去补跑')
  })

  it('rejects unsafe open-redirect returnTo values', () => {
    expect(sanitizeReturnTo('https://evil.example/phish')).toBeUndefined()
    expect(sanitizeReturnTo('//evil.example')).toBeUndefined()
    expect(sanitizeReturnTo('/applications/app-1?tab=services&serviceId=svc-1')).toBe(
      '/applications/app-1?tab=services&serviceId=svc-1',
    )
  })
})
