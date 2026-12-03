/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import { useAuthStore } from '@/stores/auth-store'
import FinOpsPanel from './panel'

const get = vi.hoisted(() => vi.fn())
vi.mock('@/services/api-client', () => ({ api: { get } }))
vi.mock('@/components/request-feedback', () => ({ ReadFeedback: () => null }))
vi.mock('@/i18n', () => ({ useI18n: () => ({ localeCode: 'en_US' }) }))

it('uses the authenticated permission snapshot to load and display read-only FinOps evidence', async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  useAuthStore.setState({ accessToken: 'session' })
  get.mockImplementation(async (path: string) => {
    if (path === '/access/permission-snapshot') {
      return {
        data: {
          permissionKeys: ['platform.deployment.view'],
          visibleMenuIds: [],
          visibleMenus: [],
        },
      }
    }
    if (path !== '/clusters/production/workloads/deployments/app/finops?namespace=apps') {
      throw new Error(`Unexpected request: ${path}`)
    }
    return {
      data: {
        kind: 'deployments',
        name: 'app',
        namespace: 'apps',
        windowStart: '2026-11-18T00:00:00Z',
        windowEnd: '2026-12-02T00:00:00Z',
        stepSeconds: 300,
        minimumCoverage: 0.9,
        containers: [
          {
            name: 'api',
            cpu: {
              request: 500,
              percentile: 180,
              suggestedRequest: 180,
              estimatedRelease: 320,
              reductionFraction: 0.64,
            },
            memory: { reason: 'insufficient_coverage', coverage: 0.85 },
          },
        ],
        replicas: {
          current: 3,
          suggested: 2,
          confidence: 'low',
          reason: 'workload_traffic_slo_unverified',
        },
        reasons: [],
      },
    }
  })

  try {
    await act(async () => {
      root.render(
        <QueryClientProvider client={client}>
          <FinOpsPanel
            kind="deployments"
            target={{ clusterId: 'production', namespace: 'apps', name: 'app' }}
          />
        </QueryClientProvider>,
      )
    })
    await vi.waitFor(async () => {
      await act(async () => {})
      expect(container.textContent).toContain('Observation window')
    })
    expect(container.textContent).toContain('320 mCPU · 64%')
    expect(container.textContent).toContain('Sample coverage is below 90%.')
    expect(container.textContent).toContain('Low confidence')
    expect(container.textContent).toContain('Recommendations only.')
  } finally {
    await act(async () => root.unmount())
    client.clear()
    container.remove()
    useAuthStore.setState({ accessToken: null })
    get.mockReset()
    vi.unstubAllGlobals()
  }
})
