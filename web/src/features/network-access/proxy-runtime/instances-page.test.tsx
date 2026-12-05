/** @vitest-environment jsdom */
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from 'antd'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import type { NetworkProxyInstance } from '@opensoha/contracts/gen/ts/sohaapi'
import ProxyInstancesPage from './instances-page'

const state = vi.hoisted(() => ({
  permissions: [] as string[],
  instances: [] as NetworkProxyInstance[],
}))

vi.mock('@/features/auth', () => ({
  hasPermission: (_snapshot: unknown, key: string) => state.permissions.includes(key),
  usePermissionSnapshot: () => ({ data: { data: {} }, isLoading: false }),
}))
vi.mock('@/i18n', () => ({
  localeText: (locale: string, zh: string, en: string) => (locale === 'zh_CN' ? zh : en),
  useI18n: () => ({
    localeCode: 'zh_CN' as const,
    t: (_key: string, fallback = '') => fallback,
  }),
}))
vi.mock('./api', () => ({
  createInstance: vi.fn(),
  updateConfiguration: vi.fn(),
  createEnrollment: vi.fn(),
  listInstances: vi.fn(),
  getConfigurationHistory: vi.fn(),
  restoreConfiguration: vi.fn(),
}))
vi.mock('./queries', () => ({
  proxyKeys: { all: ['network-access', 'proxy-instances'] },
  proxyQueries: {
    instances: (_filters: unknown, enabled: boolean) => ({
      queryKey: ['proxy-instances', enabled],
      queryFn: async () => state.instances,
      enabled,
      retry: false,
    }),
    history: (_id: string, enabled: boolean) => ({
      queryKey: ['proxy-history', enabled],
      queryFn: async () => [],
      enabled,
      retry: false,
    }),
  },
}))

const instance = (overrides: Partial<NetworkProxyInstance>): NetworkProxyInstance => ({
  id: 'proxy-mihomo',
  name: 'Mihomo active',
  engine: 'mihomo',
  enabled: true,
  status: 'online',
  capabilities: [],
  desiredRevision: 1,
  observedRevision: 1,
  createdAt: '2026-09-27T00:00:00Z',
  updatedAt: '2026-09-27T00:00:00Z',
  ...overrides,
})

let container: HTMLDivElement
let root: ReturnType<typeof createRoot>
let client: QueryClient

beforeAll(() => {
  Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true })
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
    value: vi.fn(() => ({
      matches: false,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  })
  const computed = window.getComputedStyle.bind(window)
  vi.spyOn(window, 'getComputedStyle').mockImplementation((element) => computed(element))
})

beforeEach(() => {
  state.permissions = [
    'network_access.proxy_instances.view',
    'network_access.proxy_instances.create',
    'network_access.proxy_instances.update',
    'network_access.enrollments.create',
  ]
  state.instances = [
    instance({}),
    instance({
      id: 'proxy-external',
      name: 'External active',
      engine: 'external',
      engineDescriptor: {
        engineId: 'custom-kernel',
        adapterId: 'adapter-1',
        version: '1.0.0',
        protocolMajor: 1,
        protocolMinor: 0,
        capabilities: [],
      },
    }),
  ]
})

afterEach(async () => {
  await act(async () => root?.unmount())
  client?.clear()
  container?.remove()
  document.body.innerHTML = ''
})

async function render() {
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () =>
    root.render(
      <QueryClientProvider client={client}>
        <App>
          <MemoryRouter>
            <ProxyInstancesPage />
          </MemoryRouter>
        </App>
      </QueryClientProvider>,
    ),
  )
  await act(async () => new Promise((resolve) => window.setTimeout(resolve, 20)))
}

async function click(element: Element | null | undefined) {
  expect(element).toBeTruthy()
  await act(async () => {
    element!.dispatchEvent(new MouseEvent('click', { bubbles: true }))
  })
  await act(async () => new Promise((resolve) => window.setTimeout(resolve, 0)))
}

describe('proxy instances supported engines', () => {
  it('offers only supported engines in the filter and create modal without legacy read-only badges', async () => {
    await render()
    expect(container.textContent).not.toContain('旧版 · 只读')
    const filterSelect = container.querySelector('.ant-select-content')
    expect(filterSelect).not.toBeNull()
    await act(async () => {
      filterSelect!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
    })
    await act(async () => new Promise((resolve) => window.setTimeout(resolve, 0)))
    const filterOptions = [...document.body.querySelectorAll('.ant-select-item-option')].map(
      (option) => option.textContent,
    )
    expect(filterOptions).toEqual(['mihomo', 'external'])

    const add = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (button) => button.textContent?.replace(/\s/g, '') === '新增实例',
    )
    await click(add)
    const modal = document.querySelector('.ant-modal')
    expect(modal).not.toBeNull()
    const select = modal!.querySelector('.ant-select-content')
    expect(select).not.toBeNull()
    await act(async () => {
      select!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
    })
    await act(async () => new Promise((resolve) => window.setTimeout(resolve, 0)))
    const dropdowns = [...document.body.querySelectorAll('.ant-select-dropdown')]
    const createDropdown = dropdowns[dropdowns.length - 1]
    const options = [...createDropdown.querySelectorAll('.ant-select-item-option')].map(
      (option) => option.textContent,
    )
    expect(options).toEqual(['mihomo', 'external'])
  })
})
