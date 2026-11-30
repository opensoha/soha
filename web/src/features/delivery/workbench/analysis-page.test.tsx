/** @vitest-environment jsdom */

import { act } from 'react'
import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { DeliveryAnalysisPage } from './analysis-page'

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
          'delivery.applications.view',
          'delivery.workflows.view',
          'delivery.releases.view',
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

async function renderPage() {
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
          <MemoryRouter>
            <DeliveryAnalysisPage />
          </MemoryRouter>
        </QueryClientProvider>
      </AntdApp>,
    )
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  return container
}

describe('DeliveryAnalysisPage bounded reads', () => {
  it('bounds release bundle, execution task and release board list reads', async () => {
    await renderPage()

    expect(apiGet).toHaveBeenCalledWith('/delivery/release-bundles?limit=50', expect.anything())
    expect(apiGet).toHaveBeenCalledWith('/delivery/execution-tasks?limit=100', expect.anything())
    expect(apiGet).toHaveBeenCalledWith('/delivery/release-board?limit=100', expect.anything())
  })
})
