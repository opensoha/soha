/** @vitest-environment jsdom */

import { act } from 'react'
import { App as AntdApp } from 'antd'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApplicationsPage } from './list-page'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import type { DeliveryApplication } from '../types'

const testState = vi.hoisted(() => ({
  permissionKeys: [] as string[],
  applications: [] as DeliveryApplication[],
  apiGet: vi.fn(),
}))

vi.mock('@/features/auth', () => ({
  hasPermission: (snapshot: { permissionKeys?: string[] } | undefined, key: string) =>
    snapshot?.permissionKeys?.includes(key) ?? false,
  usePermissionSnapshot: () => ({
    data: { data: { permissionKeys: testState.permissionKeys } },
    error: null,
  }),
}))

vi.mock('@/services/api-client', () => ({
  api: { get: testState.apiGet },
}))

vi.mock('../application-center-model', () => ({
  splitApplicationGroups: (value?: string | string[] | null) => {
    const raw = Array.isArray(value) ? value.join(',') : String(value ?? '')
    return Array.from(
      new Set(
        raw
          .split(/[,，;；/]/)
          .map((item) => item.trim())
          .filter(Boolean),
      ),
    )
  },
  useApplicationCenterState: () => ({
    applicationsQuery: {
      data: testState.applications,
      error: null,
      isError: false,
      isFetching: false,
      isLoading: false,
      refetch: vi.fn(),
    },
    applicationGroupOptions: [],
    bindingsQuery: { data: [], error: null },
    canCreateApplication: false,
    canCreateBinding: false,
    canUpdateBinding: false,
    deleteAppMutation: { mutateAsync: vi.fn() },
    setAppModalVisible: vi.fn(),
    setBuildSources: vi.fn(),
    setEditingApp: vi.fn(),
  }),
  ApplicationCenterModals: () => null,
  ApplicationForm: () => null,
}))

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

beforeEach(() => {
  useAuthStore.setState({ user: null })
  usePreferencesStore.setState({ applicationShortcuts: {}, applicationListFilters: {} })
  testState.permissionKeys = [
    'delivery.applications.view',
    'delivery.application-services.view',
  ]
  testState.apiGet.mockReset()
})

afterEach(async () => {
  await act(async () => {
    roots.splice(0).forEach((root) => root.unmount())
  })
  document.body.innerHTML = ''
  vi.clearAllMocks()
})

async function renderPage() {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  await act(async () => {
    root.render(
      <AntdApp>
        <MemoryRouter>
          <ApplicationsPage />
        </MemoryRouter>
      </AntdApp>,
    )
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
  return container
}

async function setSearch(container: HTMLElement, value: string) {
  const input = container.querySelector<HTMLInputElement>(
    'input[aria-label="搜索应用或服务类型"]',
  )!
  const setter = Object.getOwnPropertyDescriptor(
    window.HTMLInputElement.prototype,
    'value',
  )?.set
  await act(async () => {
    setter?.call(input, value)
    input.dispatchEvent(new Event('input', { bubbles: true }))
    input.dispatchEvent(new Event('change', { bubbles: true }))
    await new Promise((resolve) => setTimeout(resolve, 0))
  })
}

describe('ApplicationsPage service summary', () => {
  it('renders 100 application service counts without per-application service reads', async () => {
    testState.applications = Array.from({ length: 100 }, (_, index) => ({
      id: `app-${index}`,
      name: `Application ${index}`,
      key: `application-${index}`,
      group: '',
      language: 'go',
      enabled: true,
      serviceCount: index === 0 ? 0 : index === 1 ? 2 : index === 99 ? undefined : 1,
      serviceKinds:
        index === 0
          ? ['job']
          : index === 1
            ? ['helm_release']
            : index === 99
              ? []
              : ['kubernetes_workload'],
      createdAt: '2026-11-29T00:00:00Z',
      updatedAt: '2026-11-29T00:00:00Z',
    })) as DeliveryApplication[]

    const container = await renderPage()

    expect(container.querySelectorAll('.soha-application-card')).toHaveLength(100)
    expect(container.textContent).toContain('0 个服务')
    expect(container.textContent).toContain('2 个服务')
    expect(container.textContent).toContain('服务数量不可用')
    expect(testState.apiGet).not.toHaveBeenCalled()
    expect(
      testState.apiGet.mock.calls.some(([path]) =>
        /^\/applications\/[^/]+\/services$/.test(String(path)),
      ),
    ).toBe(false)
  })

  it('filters by raw service kinds and readable service kind labels', async () => {
    testState.applications = [
      {
        id: 'app-job',
        name: 'Batch Jobs',
        key: 'batch-jobs',
        group: '',
        language: 'go',
        enabled: true,
        serviceCount: 0,
        serviceKinds: ['job'],
        createdAt: '2026-11-29T00:00:00Z',
        updatedAt: '2026-11-29T00:00:00Z',
      },
      {
        id: 'app-helm',
        name: 'Helm App',
        key: 'helm-app',
        group: '',
        language: 'go',
        enabled: true,
        serviceCount: 2,
        serviceKinds: ['helm_release'],
        createdAt: '2026-11-29T00:00:00Z',
        updatedAt: '2026-11-29T00:00:00Z',
      },
    ] as DeliveryApplication[]
    const container = await renderPage()

    await setSearch(container, 'helm')
    expect(container.querySelectorAll('.soha-application-card')).toHaveLength(1)
    expect(container.textContent).toContain('Helm App')
    expect(container.textContent).not.toContain('Batch Jobs')

    await setSearch(container, '批处理任务')
    expect(container.querySelectorAll('.soha-application-card')).toHaveLength(1)
    expect(container.textContent).toContain('Batch Jobs')
    expect(container.textContent).not.toContain('Helm App')
  })

  it('does not expose service counts or service-kind search without service read permission', async () => {
    testState.permissionKeys = ['delivery.applications.view']
    testState.applications = [
      {
        id: 'app-helm',
        name: 'Helm App',
        key: 'helm-app',
        group: '',
        language: 'go',
        enabled: true,
        serviceCount: 2,
        serviceKinds: ['helm_release'],
        createdAt: '2026-11-29T00:00:00Z',
        updatedAt: '2026-11-29T00:00:00Z',
      },
    ] as DeliveryApplication[]
    const container = await renderPage()

    expect(container.textContent).not.toContain('2 个服务')
    await setSearch(container, 'helm_release')
    expect(container.querySelectorAll('.soha-application-card')).toHaveLength(0)
    expect(container.textContent).toContain('没有匹配的应用')
  })
})
