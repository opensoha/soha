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

const apiGet = vi.hoisted(() => vi.fn())

vi.mock('@/features/auth', () => ({
  hasPermission: () => true,
  usePermissionSnapshot: () => ({
    data: {
      data: {
        permissionKeys: [
          'delivery.release-bundles.view',
          'delivery.execution-tasks.view',
          'delivery.release-board.view',
          'delivery.workflows.view',
        ],
      },
    },
    isError: false,
    isLoading: false,
  }),
}))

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

async function renderNode(node: React.ReactNode, initialEntry: string) {
  apiGet.mockResolvedValue({ data: [] })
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
    await new Promise((resolve) => setTimeout(resolve, 10))
  })
  return container
}

describe('Standalone delivery testing pages', () => {
  it('bounds list reads per standalone page and omits tabbed shell title', async () => {
    const plansContainer = await renderNode(<DeliveryTestPlansPage />, '/delivery/test-plans')
    expect(plansContainer.querySelector('.soha-page')).not.toBeNull()
    expect(plansContainer.textContent).not.toContain('测试中心')
    expect(apiGet).toHaveBeenCalledWith('/delivery/test-plans?limit=100', expect.anything())

    const runsContainer = await renderNode(<DeliveryTestRunsPage />, '/delivery/test-runs')
    expect(runsContainer.querySelector('.soha-page')).not.toBeNull()
    expect(apiGet).toHaveBeenCalledWith('/delivery/test-runs?limit=50', expect.anything())

    const gatesContainer = await renderNode(<DeliveryQualityGatesPage />, '/delivery/quality-gates')
    expect(gatesContainer.querySelector('.soha-page')).not.toBeNull()
    expect(apiGet).toHaveBeenCalledWith('/delivery/test-governance?limit=50', expect.anything())
  })
})
