/** @vitest-environment jsdom */

import { act } from 'react'
import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { DeliveryTestingPage } from './testing-page'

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

async function renderPage(initialEntry = '/delivery/testing') {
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
          <MemoryRouter initialEntries={[initialEntry]}>
            <DeliveryTestingPage />
          </MemoryRouter>
        </QueryClientProvider>
      </AntdApp>,
    )
    await new Promise((resolve) => setTimeout(resolve, 10))
  })
  return container
}

describe('DeliveryTestingPage bounded reads', () => {
  it('bounds test-plan, test-run and governance list reads by active tab', async () => {
    await renderPage('/delivery/testing?view=plans')
    expect(apiGet).toHaveBeenCalledWith('/delivery/test-plans?limit=100', expect.anything())

    await renderPage('/delivery/testing?view=runs')
    expect(apiGet).toHaveBeenCalledWith('/delivery/test-runs?limit=50', expect.anything())

    await renderPage('/delivery/testing?view=gates')
    expect(apiGet).toHaveBeenCalledWith('/delivery/test-governance?limit=50', expect.anything())
  })
})
