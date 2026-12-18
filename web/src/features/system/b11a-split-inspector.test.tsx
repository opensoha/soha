/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import type { PermissionSnapshot } from '@/types'
import { AnnouncementsPage } from './announcements/page'
import { AuditLogsPage } from './audit/page'
import { OperationLogsPage } from './operation-logs/page'
import { systemQueries } from './queries'

const testState = vi.hoisted(() => ({
  get: vi.fn(),
  snapshot: {
    permissionKeys: ['system.announcements.view', 'system.audit.view', 'system.operations.view'],
    visibleMenuIds: [],
    visibleMenus: [],
  } as PermissionSnapshot,
}))

vi.mock('@/services/api-client', () => ({
  api: {
    get: (...args: unknown[]) => testState.get(...args),
    post: vi.fn(async () => ({ data: {} })),
    postWithSignal: vi.fn(async () => ({ data: {} })),
    put: vi.fn(async () => ({ data: {} })),
    delete: vi.fn(async () => ({ data: {} })),
  },
}))

vi.mock('@/features/auth', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/features/auth')>()
  return {
    ...actual,
    usePermissionSnapshot: () => ({
      isLoading: false,
      isSuccess: true,
      data: { data: testState.snapshot },
    }),
  }
})

let container: HTMLDivElement | null = null
let root: Root | null = null
let queryClient: QueryClient | null = null

async function flush(ticks = 3) {
  for (let i = 0; i < ticks; i += 1) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  }
}

async function renderNode(ui: ReactNode, initialEntries = ['/system/announcements']) {
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  await act(async () => {
    root!.render(
      <QueryClientProvider client={queryClient!}>
        <AntdApp>
          <MemoryRouter initialEntries={initialEntries}>
            <div className="soha-split-page-grid">
              <SplitCardDrawerHost />
              {ui}
            </div>
          </MemoryRouter>
        </AntdApp>
      </QueryClientProvider>,
    )
  })
  await flush()
}

function findButton(label: string, scope: ParentNode = document.body) {
  return Array.from(scope.querySelectorAll('button')).find(
    (button) => button.textContent?.replace(/\s+/g, '') === label,
  ) as HTMLButtonElement | undefined
}

beforeAll(() => {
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
      media: '',
      onchange: null,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      dispatchEvent: () => false,
    })),
  })
  Object.defineProperty(window, 'getComputedStyle', {
    writable: true,
    value: vi.fn(() => ({
      width: '0px',
      height: '0px',
      overflow: 'auto',
      getPropertyValue: () => '',
    })),
  })
})

beforeEach(() => {
  testState.snapshot = {
    permissionKeys: ['system.announcements.view', 'system.audit.view', 'system.operations.view'],
    visibleMenuIds: [],
    visibleMenus: [],
  }
})

afterEach(async () => {
  if (root) {
    await act(async () => {
      root!.unmount()
    })
    root = null
  }
  queryClient?.clear()
  queryClient = null
  container?.remove()
  container = null
  document.body.innerHTML = ''
  useSplitCardDrawerStore.getState().resetSplitCard()
  testState.get.mockReset()
})

describe('B11a system SplitInspector & polling guard behaviors', () => {
  it('switches mutually exclusively between AnnouncementsPage preview and receipts SplitInspectors', async () => {
    testState.get.mockImplementation(async (path: unknown) => {
      if (path === '/announcements') {
        return {
          data: [
            {
              id: 'ann-1',
              title: '系统维护公告',
              content: '今晚维护 15 分钟',
              level: 'info',
              status: 'published',
              audience: 'all',
              sticky: false,
              publishedAt: '2026-12-16T08:00:00Z',
              createdAt: '2026-12-16T08:00:00Z',
              updatedAt: '2026-12-16T08:00:00Z',
            },
          ],
        }
      }
      if (String(path).startsWith('/announcements/ann-1/receipts')) {
        return {
          data: {
            items: [
              {
                userId: 'u-1',
                username: 'ada',
                teamNames: ['研发中心'],
                isRead: true,
              },
            ],
            total: 1,
            page: 1,
            pageSize: 15,
            readCount: 1,
            unreadCount: 0,
          },
        }
      }
      return { data: [] }
    })

    await renderNode(<AnnouncementsPage />, ['/system/announcements'])

    const moreBtn = document.querySelector(
      'button[aria-label="更多操作：系统维护公告"]',
    ) as HTMLButtonElement | null
    expect(moreBtn).not.toBeNull()
    await act(async () => {
      moreBtn!.click()
    })
    await flush()

    const previewMenuItem = Array.from(
      document.body.querySelectorAll<HTMLElement>(
        '.ant-dropdown:not(.ant-dropdown-hidden) [role="menuitem"]',
      ),
    ).find((el) => el.textContent?.trim() === '预览')
    expect(previewMenuItem).toBeDefined()
    await act(async () => {
      previewMenuItem!.click()
    })
    await flush()

    expect(
      document.querySelector('[data-testid="system-announcement-preview-inspector"]'),
    ).not.toBeNull()
    expect(
      document.querySelector('[data-testid="system-announcement-receipts-inspector"]'),
    ).toBeNull()

    await act(async () => {
      moreBtn!.click()
    })
    await flush()

    const receiptsMenuItem = Array.from(
      document.body.querySelectorAll<HTMLElement>(
        '.ant-dropdown:not(.ant-dropdown-hidden) [role="menuitem"]',
      ),
    ).find((el) => el.textContent?.trim() === '阅读情况')
    expect(receiptsMenuItem).toBeDefined()
    await act(async () => {
      receiptsMenuItem!.click()
    })
    await flush()

    expect(
      document.querySelector('[data-testid="system-announcement-receipts-inspector"]'),
    ).not.toBeNull()
    expect(
      document.querySelector('[data-testid="system-announcement-preview-inspector"]'),
    ).toBeNull()

    const titleBtn = findButton('系统维护公告')
    expect(titleBtn).toBeDefined()
    await act(async () => {
      titleBtn!.click()
    })
    await flush()

    expect(
      document.querySelector('[data-testid="system-announcement-preview-inspector"]'),
    ).not.toBeNull()
    expect(
      document.querySelector('[data-testid="system-announcement-receipts-inspector"]'),
    ).toBeNull()
  })

  it('opens AuditLogsPage SplitInspector (wide) and preserves it when opening AssistantInquiryAudit modal', async () => {
    testState.get.mockImplementation(async (path: unknown) => {
      if (String(path).startsWith('/audit/logs')) {
        return {
          data: [
            {
              id: 'audit-1',
              createdAt: '2026-12-16T08:00:00Z',
              actorId: 'u-1',
              actorName: 'Alice',
              action: 'inquiry.create',
              resourceKind: 'inquiry',
              resourceName: 'inq-uuid-1',
              result: 'success',
              summary: '创建协作问询',
            },
          ],
        }
      }
      if (String(path).startsWith('/audit/summary')) return { data: {} }
      return { data: [] }
    })

    await renderNode(<AuditLogsPage />, ['/system/audit'])

    const moreBtn = document.querySelector(
      'button[aria-label="更多操作：audit-1"]',
    ) as HTMLButtonElement | null
    expect(moreBtn).not.toBeNull()
    await act(async () => {
      moreBtn!.click()
    })
    await flush()

    const detailItem = Array.from(
      document.body.querySelectorAll<HTMLElement>(
        '.ant-dropdown:not(.ant-dropdown-hidden) [role="menuitem"]',
      ),
    ).find((el) => el.textContent?.includes('查看详情'))
    expect(detailItem).toBeDefined()
    await act(async () => {
      detailItem!.click()
    })
    await flush()

    const inspector = document.querySelector(
      '[data-testid="system-audit-log-inspector"]',
    ) as HTMLElement | null
    expect(inspector).not.toBeNull()
    expect(inspector!.classList.contains('is-wide')).toBe(true)

    const inquiryBtn = findButton('查看问询正文', inspector!)
    expect(inquiryBtn).toBeDefined()
    await act(async () => {
      inquiryBtn!.click()
    })
    await flush()

    expect(document.body.querySelector('.ant-modal')).not.toBeNull()
    expect(document.querySelector('[data-testid="system-audit-log-inspector"]')).not.toBeNull()
  })

  it('opens OperationLogsPage SplitInspector (wide) and closes cleanly', async () => {
    testState.get.mockImplementation(async (path: unknown) => {
      if (String(path).startsWith('/operations/summary')) return { data: {} }
      if (String(path).startsWith('/operations/logs')) {
        return {
          data: [
            {
              id: 'op-1',
              createdAt: '2026-12-16T08:00:00Z',
              actorId: 'u-1',
              actorName: 'Alice',
              operationType: 'access.user.update',
              targetScope: { module: 'access', resourceKind: 'user', resourceName: 'alice' },
              result: 'success',
              summary: '更新用户资料',
            },
          ],
        }
      }
      return { data: [] }
    })

    await renderNode(<OperationLogsPage />, ['/system/operation-logs'])

    const moreBtn = document.querySelector(
      'button[aria-label="更多操作：op-1"]',
    ) as HTMLButtonElement | null
    expect(moreBtn).not.toBeNull()
    await act(async () => {
      moreBtn!.click()
    })
    await flush()

    const detailItem = Array.from(
      document.body.querySelectorAll<HTMLElement>(
        '.ant-dropdown:not(.ant-dropdown-hidden) [role="menuitem"]',
      ),
    ).find((el) => el.textContent?.includes('查看详情'))
    expect(detailItem).toBeDefined()
    await act(async () => {
      detailItem!.click()
    })
    await flush()

    const inspector = document.querySelector(
      '[data-testid="system-operation-log-inspector"]',
    ) as HTMLElement | null
    expect(inspector).not.toBeNull()
    expect(inspector!.classList.contains('is-wide')).toBe(true)

    const closeBtn = inspector!.querySelector(
      '.soha-split-card-drawer__close-btn',
    ) as HTMLButtonElement | null
    expect(closeBtn).not.toBeNull()
    await act(async () => {
      closeBtn!.click()
    })
    await flush()

    expect(document.querySelector('[data-testid="system-operation-log-inspector"]')).toBeNull()
  })

  it('sets refetchIntervalInBackground: false on systemQueries.sessions', () => {
    expect(systemQueries.sessions().refetchIntervalInBackground).toBe(false)
  })
})
