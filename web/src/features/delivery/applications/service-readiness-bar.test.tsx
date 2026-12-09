/** @vitest-environment jsdom */

import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { ServiceReadinessBar } from './service-readiness-bar'
import { normalizeServiceTabParam } from './service-workspace-model'

const apiGet = vi.hoisted(() => vi.fn())
vi.mock('@/services/api-client', () => ({ api: { get: apiGet } }))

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

describe('ServiceReadinessBar', () => {
  it('answers active version, candidate, target env, missing gate evidence, and drill-down returnTo', async () => {
    apiGet.mockImplementation((url: string) => {
      if (url.startsWith('/delivery/release-bundles')) {
        return Promise.resolve({
          data: [
            {
              id: 'bundle-v2',
              version: 'v2.0.0',
              artifactDigest: 'sha256:v2222222222222222',
              status: 'ready',
            },
          ],
        })
      }
      if (url.startsWith('/delivery/test-governance')) {
        return Promise.resolve({
          data: [
            {
              applicationId: 'app-1',
              applicationEnvironmentId: 'env-prod',
              environmentKey: 'prod',
              releaseBundleId: 'bundle-v2',
              decision: 'blocked',
              requiredPlans: [
                {
                  testPlanId: 'plan-smoke',
                  testPlanName: '订单接口冒烟',
                  status: 'passed',
                  verdictScope: 'diagnostic_only',
                  latestRunId: 'run-diag-1',
                  invalidationReason: 'observed_version_mismatch',
                },
              ],
            },
          ],
        })
      }
      return Promise.resolve({ data: [] })
    })

    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    roots.push(root)
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    await act(async () => {
      root.render(
        <QueryClientProvider client={client}>
          <MemoryRouter>
            <ServiceReadinessBar
              applicationId="app-1"
              applicationEnvironmentId="env-prod"
              environmentName="生产环境"
              environmentCatalog={{
                isProduction: true,
                requiresApproval: true,
                floorPolicy: { requirePreflight: true, requiredTestPlanIds: ['plan-smoke'] },
              }}
              serviceId="svc-order"
              serviceName="订单服务"
              serviceTab="tests"
              slotLabel="本地部署"
              workloads={[
                {
                  clusterId: 'c1',
                  namespace: 'prod',
                  workloadKind: 'Deployment',
                  workloadName: 'order',
                  observedDigest: 'sha256:livev1digest',
                  observedVersionStatus: 'verified',
                  latestRelease: { id: 'rel-1', metadata: { image: 'registry.local/order:v1' } },
                } as never,
              ]}
              canViewTesting
              canRelease
              onTriggerRelease={() => undefined}
            />
          </MemoryRouter>
        </QueryClientProvider>,
      )
    })
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 25))
    })
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 25))
    })

    expect(container.textContent).toContain('sha256:livev1digest')
    expect(container.textContent).toContain('v2.0.0')
    expect(container.textContent).toContain('生产环境')
    expect(container.textContent).toContain('门禁未通过')
    expect(container.textContent).toContain('订单接口冒烟')
    expect(container.textContent).toContain('查看异常测试')

    const inspectLink = Array.from(container.querySelectorAll('a')).find((a) =>
      a.textContent?.includes('查看异常测试'),
    )
    expect(inspectLink?.getAttribute('href')).toContain('testRunId=run-diag-1')
    expect(inspectLink?.getAttribute('href')).toContain(
      'returnTo=%2Fapplications%2Fapp-1%3Ftab%3Dservices%26applicationEnvironmentId%3Denv-prod%26serviceId%3Dsvc-order%26serviceTab%3Dtests',
    )
  })

  it('never renders a false green light when signature verification is unavailable or approval is pending', async () => {
    apiGet.mockImplementation((url: string) => {
      if (url.startsWith('/delivery/release-bundles')) {
        return Promise.resolve({
          data: [
            {
              id: 'bundle-v2',
              version: 'v2.0.0',
              artifactDigest: 'sha256:v2222222222222222',
              status: 'ready',
            },
          ],
        })
      }
      if (url.startsWith('/delivery/test-governance')) {
        return Promise.resolve({
          data: [
            {
              applicationId: 'app-1',
              applicationEnvironmentId: 'env-prod',
              environmentKey: 'prod',
              releaseBundleId: 'bundle-v2',
              decision: 'blocked',
              requireSignedBundle: true,
              signatureStatus: 'unavailable',
              reasons: ['signature_verification_unavailable'],
              requiredPlans: [],
            },
          ],
        })
      }
      return Promise.resolve({ data: [] })
    })

    const container = document.createElement('div')
    document.body.appendChild(container)
    const root = createRoot(container)
    roots.push(root)
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })

    await act(async () => {
      root.render(
        <QueryClientProvider client={client}>
          <MemoryRouter>
            <ServiceReadinessBar
              applicationId="app-1"
              applicationEnvironmentId="env-prod"
              environmentName="生产环境"
              serviceId="svc-order"
              slotLabel="本地部署"
              workloads={[]}
              canViewTesting
              canRelease={false}
            />
          </MemoryRouter>
        </QueryClientProvider>,
      )
    })
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 25))
    })
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 25))
    })

    expect(container.textContent).not.toContain('满足晋级门禁')
    expect(container.textContent).toContain('门禁未通过')
    expect(container.textContent).toContain('签名验签暂不可用')
  })

  it('normalizes legacy and B2 serviceTab values without falling back to pods', () => {
    expect(normalizeServiceTabParam('tests')).toBe('tests')
    expect(normalizeServiceTabParam('records')).toBe('records')
    expect(normalizeServiceTabParam('events')).toBe('events')
    expect(normalizeServiceTabParam('releases')).toBe('records')
    expect(normalizeServiceTabParam('status')).toBe('records')
    expect(normalizeServiceTabParam('basic')).toBe('configuration')
    expect(normalizeServiceTabParam('runtime')).toBe('runtime')
    expect(normalizeServiceTabParam('related-resources')).toBe('related-resources')
    expect(normalizeServiceTabParam('resources')).toBe('resources')
    expect(normalizeServiceTabParam('unknown-value')).toBe('pods')
  })
})
