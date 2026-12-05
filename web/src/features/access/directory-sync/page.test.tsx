/** @vitest-environment jsdom */

import { act } from 'react'
import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { beforeAll, beforeEach, afterEach, describe, expect, it, vi } from 'vitest'
import type { PermissionSnapshot } from '@/types'
import { DirectorySyncPage } from './page'

const state = vi.hoisted(() => ({
  snapshot: { permissionKeys: [], visibleMenuIds: [], visibleMenus: [] } as PermissionSnapshot,
  connections: [] as unknown[],
  runs: [] as unknown[],
  events: [] as unknown[],
  cancelSync: vi.fn(() => Promise.resolve(undefined)),
  retryEvent: vi.fn(() => Promise.resolve({ id: 'event-1', status: 'queued' })),
  runtimeStatus: undefined as unknown,
}))

vi.mock('@/features/auth/permission-snapshot', () => ({
  usePermissionSnapshot: () => ({ data: { data: state.snapshot }, isLoading: false }),
  hasPermission: (snapshot: PermissionSnapshot | undefined, key: string) =>
    snapshot?.permissionKeys.includes(key) ?? false,
}))

vi.mock('./api', () => ({
  directorySyncApi: {
    listConnections: vi.fn(() => Promise.resolve(state.connections)),
    listConflicts: vi.fn(() => Promise.resolve([])),
    listRuns: vi.fn(() => Promise.resolve(state.runs)),
    getRuntimeStatus: vi.fn(() => Promise.resolve(state.runtimeStatus)),
    listEvents: vi.fn(() => Promise.resolve(state.events)),
    retryEvent: state.retryEvent,
    createConnection: vi.fn(),
    updateConnection: vi.fn(),
    validateConnection: vi.fn(),
    preview: vi.fn(),
    startSync: vi.fn(),
    cancelSync: state.cancelSync,
    resolveConflict: vi.fn(),
  },
}))

let container: HTMLDivElement
let root: ReturnType<typeof createRoot>

async function renderPage() {
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  await act(async () => {
    root.render(
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <DirectorySyncPage />
        </QueryClientProvider>
      </AntdApp>,
    )
  })
  await act(async () => {
    await new Promise((resolve) => window.setTimeout(resolve, 0))
  })
}

describe('directory sync page', () => {
  beforeAll(() => {
    const getComputedStyle = window.getComputedStyle.bind(window)
    vi.spyOn(window, 'getComputedStyle').mockImplementation((element) => getComputedStyle(element))
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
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
  })
  beforeEach(() => {
    state.connections = []
    state.runs = []
    state.events = []
    state.runtimeStatus = undefined
    state.snapshot = { permissionKeys: [], visibleMenuIds: [], visibleMenus: [] }
  })
  afterEach(async () => {
    await act(async () => root?.unmount())
    container?.remove()
    vi.clearAllMocks()
  })

  it('blocks users without directory view permission', async () => {
    await renderPage()
    expect(container.textContent).toContain('当前账号没有查看目录同步的权限。')
  })

  it('shows management actions according to directory permissions', async () => {
    state.snapshot.permissionKeys = ['access.directory.view', 'access.directory.create']
    await renderPage()
    expect(container.textContent).toContain('新增目录连接')
    expect(container.textContent).toContain('关键词')
  })

  it('renders organizations as always enabled and people as disabled by default', async () => {
    state.snapshot.permissionKeys = ['access.directory.view']
    state.connections = [
      {
        id: 'dir-1',
        name: '飞书通讯录',
        providerType: 'feishu',
        enabled: true,
        capabilities: ['organizations'],
        status: 'healthy',
        policy: {
          syncOrganizations: true,
          syncPeople: false,
          mode: 'manual',
          provisionMode: 'review_before_link',
        },
      },
    ]
    await renderPage()
    expect(container.textContent).toContain('飞书通讯录')
    expect(container.textContent).toContain('已开启')
    expect(container.textContent).toContain('未开启')
  })

  it('shows callback, event queue, and reconciliation status for a selected connection', async () => {
    state.snapshot.permissionKeys = ['access.directory.view', 'access.directory.sync']
    state.connections = [
      {
        id: 'dir-1',
        name: '飞书通讯录',
        providerType: 'feishu',
        enabled: true,
        capabilities: ['organizations', 'events'],
        status: 'healthy',
        policy: {
          syncOrganizations: true,
          syncPeople: true,
          mode: 'scheduled_and_realtime',
          schedule: '0 * * * *',
          fullReconcileSchedule: '0 3 * * *',
          provisionMode: 'create_and_link',
          userDisablePolicy: 'managed_only',
          missingObjectPolicy: 'archive',
        },
      },
    ]
    state.runtimeStatus = {
      connectionId: 'dir-1',
      callbackUrl: 'https://soha.example/api/v1/integrations/directory/dir-1/events',
      callbackConfigured: true,
      callbackStatus: 'verified',
      callbackVerifiedAt: '2026-07-28T01:00:00Z',
      lastEventAt: '2026-07-28T02:00:00Z',
      queuedEvents: 2,
      failedEvents: 1,
      needsFullReconcile: false,
      lastIncrementalRun: {
        id: 'run-1',
        connectionId: 'dir-1',
        trigger: 'webhook',
        mode: 'incremental',
        status: 'succeeded',
        finishedAt: '2026-07-28T02:00:00Z',
      },
    }
    state.events = [
      {
        id: 'event-1',
        providerEventId: 'provider-event-1',
        eventType: 'contact.user.updated_v3',
        status: 'failed',
        attempts: 3,
        occurredAt: '2026-07-28T02:00:00Z',
        receivedAt: '2026-07-28T02:00:01Z',
        errorSummary: 'temporary provider error',
      },
    ]

    await renderPage()
    const moreButton = container.querySelector<HTMLButtonElement>(
      'button[aria-label="更多操作：飞书通讯录"]',
    )
    await act(async () => moreButton?.click())
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, 0))
    })
    const recordsItem = [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')].find(
      (item) => item.textContent?.trim() === '同步记录',
    )
    await act(async () => recordsItem?.click())
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, 0))
    })

    const modalTitle = document.body.querySelector<HTMLElement>('.ant-modal-title')
    expect(modalTitle?.textContent).toBe('飞书通讯录 · 运行与事件')
    expect(modalTitle?.style.position).toBe('absolute')

    const runtimePanel = document.body.querySelector<HTMLElement>(
      '.ant-modal [role="tabpanel"][aria-hidden="false"] > .ant-space',
    )
    expect(runtimePanel?.style.minWidth).toBe('0')
    expect(
      [...(runtimePanel?.children ?? [])].every(
        (item) =>
          (item as HTMLElement).style.width === '100%' &&
          (item as HTMLElement).style.minWidth === '0',
      ),
    ).toBe(true)

    expect(document.body.textContent).toContain('事件回调地址')
    expect(document.body.textContent).toContain('待处理 2')
    expect(document.body.textContent).toContain('失败 1')
    expect(document.body.textContent).toContain('contact.user.updated_v3')
    expect(document.body.textContent).toContain('无需对账')

    const eventMoreButton = document.body.querySelector<HTMLButtonElement>(
      'button[aria-label="更多操作：provider-event-1"]',
    )
    await act(async () => eventMoreButton?.click())
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, 0))
    })
    const retryItem = [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')].find(
      (item) => item.textContent?.trim() === '重试',
    )
    await act(async () => retryItem?.click())
    expect(state.retryEvent).toHaveBeenCalledWith('dir-1', 'event-1')
  })

  it('cancels the active sync run using both connection id and active run id', async () => {
    state.snapshot.permissionKeys = ['access.directory.view', 'access.directory.sync']
    state.connections = [
      {
        id: 'dir-1',
        name: '飞书通讯录',
        providerType: 'feishu',
        enabled: true,
        capabilities: ['organizations'],
        status: 'healthy',
        policy: {
          syncOrganizations: true,
          syncPeople: false,
          mode: 'manual',
          provisionMode: 'review_before_link',
        },
      },
    ]
    state.runs = [
      {
        id: 'run-done',
        connectionId: 'dir-1',
        trigger: 'manual',
        status: 'succeeded',
      },
      {
        id: 'run-active',
        connectionId: 'dir-1',
        trigger: 'manual',
        status: 'running',
      },
    ]

    await renderPage()
    const moreButton = container.querySelector<HTMLButtonElement>(
      'button[aria-label="更多操作：飞书通讯录"]',
    )
    await act(async () => moreButton?.click())
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, 0))
    })
    const recordsItem = [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')].find(
      (item) => item.textContent?.trim() === '同步记录',
    )
    await act(async () => recordsItem?.click())
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, 0))
    })
    const runsTab = [...document.body.querySelectorAll<HTMLElement>('[role="tab"]')].find(
      (item) => item.textContent?.trim() === '运行历史',
    )
    await act(async () => runsTab?.click())
    await act(async () => {
      await new Promise((resolve) => window.setTimeout(resolve, 0))
    })
    const cancelButton = [...document.body.querySelectorAll<HTMLButtonElement>('button')].find(
      (button) => button.textContent?.replace(/\s/g, '') === '取消当前同步',
    )
    expect(cancelButton).toBeDefined()
    await act(async () => cancelButton?.click())
    expect(state.cancelSync).toHaveBeenCalledWith('dir-1', 'run-active')
  })
})
