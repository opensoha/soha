/** @vitest-environment jsdom */
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { ServiceDeliveryForm } from './service-delivery-form'
import type { ApplicationServiceComponent, DeliveryEnvironment } from '../types'

const state = vi.hoisted(() => ({
  environment: undefined as DeliveryEnvironment | undefined,
}))

vi.mock('@/features/auth', () => ({
  hasPermission: () => true,
  usePermissionSnapshot: () => ({ data: { data: ['delivery.workflows.view'] } }),
}))
vi.mock('../batches/target-editor', () => ({
  DeliveryTargetEditor: () => <div>交付目标编辑器</div>,
}))
vi.mock('../queries', () => ({
  deliveryQueries: {
    applications: {
      detail: () => ({
        queryKey: ['application-detail'],
        queryFn: async () => ({ application: { id: 'app', name: 'API' }, bindings: [] }),
      }),
    },
    environments: {
      list: () => ({
        queryKey: ['application-environments'],
        queryFn: async () => [
          {
            id: 'binding-prod',
            applicationId: 'app',
            environmentId: 'prod',
            environmentKey: 'prod',
            createdAt: '2026-12-08T00:00:00Z',
            updatedAt: '2026-12-08T00:00:00Z',
          },
        ],
      }),
    },
    environmentCatalog: {
      list: () => ({
        queryKey: ['environment-catalog'],
        queryFn: async () => (state.environment ? [state.environment] : []),
      }),
    },
    batches: {
      detail: () => ({ queryKey: ['batch-detail'], queryFn: async () => undefined }),
      list: () => ({ queryKey: ['batch-list'], queryFn: async () => [] }),
    },
  },
}))
vi.mock('../mutations', () => ({
  deliveryMutations: {
    batches: {
      create: () => ({ mutationFn: async () => ({ id: 'batch' }) }),
    },
  },
}))

const service = {
  id: 'service',
  applicationId: 'app',
  key: 'api',
  name: 'API',
  serviceKind: 'kubernetes_workload',
  enabled: true,
  buildSourceId: 'source',
  createdAt: '2026-12-08T00:00:00Z',
  updatedAt: '2026-12-08T00:00:00Z',
} as ApplicationServiceComponent

const containers: Array<{ root: ReturnType<typeof createRoot>; element: HTMLDivElement }> = []

async function renderForm() {
  ;(globalThis as Record<string, unknown>).IS_REACT_ACT_ENVIRONMENT = true
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  window.matchMedia = vi
    .fn()
    .mockReturnValue({ matches: false, addListener: vi.fn(), removeListener: vi.fn() })
  const element = document.createElement('div')
  document.body.append(element)
  const root = createRoot(element)
  containers.push({ root, element })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <App>
            <ServiceDeliveryForm
              service={service}
              applicationEnvironmentId="binding-prod"
              onClose={() => undefined}
            />
          </App>
        </MemoryRouter>
      </QueryClientProvider>,
    )
  })
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  return element
}

beforeEach(() => {
  state.environment = undefined
})

afterEach(async () => {
  for (const { root, element } of containers.splice(0)) {
    await act(async () => root.unmount())
    element.remove()
  }
  vi.unstubAllGlobals()
})

it('shows the effective safety floor and actual gates for a protected target environment', async () => {
  state.environment = {
    id: 'prod',
    key: 'prod',
    name: '生产',
    stageLevel: 4,
    sortOrder: 1,
    isProduction: true,
    requiresApproval: true,
    floorPolicy: {
      requirePreflight: true,
      requireSignedBundle: true,
      requiredTestPlanIds: ['plan-prod'],
    },
    enabled: true,
    createdAt: '2026-12-08T00:00:00Z',
    updatedAt: '2026-12-08T00:00:00Z',
  }
  const element = await renderForm()
  expect(element.textContent).toContain('环境安全下限已生效')
  expect(element.textContent).toContain('人工审批')
  expect(element.textContent).toContain('预检')
  expect(element.textContent).toContain('签名制品')
  expect(element.textContent).toContain('测试计划 plan-prod')
})

it('does not show a floor notice for an unprotected development environment', async () => {
  state.environment = {
    id: 'dev',
    key: 'dev',
    name: '开发',
    stageLevel: 1,
    sortOrder: 1,
    isProduction: false,
    requiresApproval: false,
    enabled: true,
    createdAt: '2026-12-08T00:00:00Z',
    updatedAt: '2026-12-08T00:00:00Z',
  }
  const element = await renderForm()
  expect(element.textContent).not.toContain('环境安全下限已生效')
})
