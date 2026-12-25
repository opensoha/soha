/** @vitest-environment jsdom */

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App as AntdApp } from 'antd'
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import type { PermissionSnapshot } from '@/types'
import { directorySyncQueries } from './directory-sync/queries'
import { AccessPoliciesPage } from './policies/page'
import { AccessRolesPage } from './roles/page'
import type { AccessPolicy, AccessRole, AccessUser } from './shared/types'
import { AccessUsersPage } from './users/page'

const testState = vi.hoisted(() => ({
  get: vi.fn(),
  snapshot: {
    permissionKeys: ['access.users.view'],
    visibleMenuIds: [],
    visibleMenus: [],
  } as PermissionSnapshot,
}))

vi.mock('@/services/api-client', () => ({
  api: {
    get: (...args: unknown[]) => testState.get(...args),
    post: vi.fn(async () => ({ data: {} })),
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

async function renderNode(ui: ReactNode, initialEntries = ['/access/users']) {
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

const sampleUser: AccessUser = {
  id: 'u-alice',
  username: 'alice',
  displayName: 'Alice Chen',
  email: 'alice@example.test',
  status: 'active',
  tags: ['platform'],
  roles: ['role-viewer'],
  teams: ['team-core'],
  projects: ['opensoha'],
  loginSources: [{ type: 'local' }],
  lastLoginAt: '2026-12-16T08:00:00Z',
}

const sampleRole: AccessRole = {
  id: 'role-viewer',
  name: '只读审计员',
  scope: 'custom',
  permissionKeys: ['access.roles.view'],
  userCount: 3,
}

const samplePolicy: AccessPolicy = {
  id: 'policy-readonly',
  name: '研发只读策略',
  effect: 'allow',
  priority: 100,
  subjects: { roles: ['role-viewer'], teams: [], projects: [], users: [], tags: [] },
  clusters: { ids: ['cluster-1'], regions: [], environments: ['prod'], labels: {} },
  namespaces: { names: ['default'], ownerTeams: [], labels: {} },
  resources: { kinds: ['pod'], names: [], labels: {} },
  actions: ['get', 'list'],
  conditions: { sources: ['console'], approvalStates: ['approved'] },
  reason: '生产排查只读白名单',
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
    permissionKeys: ['access.users.view'],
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

describe('B11a access SplitInspector & polling guard behaviors', () => {
  it('opens 400px read-only inspector on AccessUsersPage without privilege escalation or catalog overfetch, and transitions to edit modal when writable', async () => {
    testState.get.mockImplementation(async (path: unknown) => {
      if (path === '/access/users') return { data: [sampleUser] }
      return { data: [] }
    })

    await renderNode(<AccessUsersPage />, ['/access/users'])

    const getPaths = testState.get.mock.calls.map(([path]) => path)
    expect(getPaths).toContain('/access/users')
    expect(getPaths).not.toContain('/access/roles')
    expect(getPaths).not.toContain('/access/teams')
    expect(document.querySelector('button[aria-label="更多操作：alice"]')).toBeNull()

    const nameBtn = findButton('alice')
    expect(nameBtn).toBeDefined()
    await act(async () => {
      nameBtn!.click()
    })
    await flush()

    const inspector = document.querySelector(
      '[data-testid="access-user-inspector"]',
    ) as HTMLElement | null
    expect(inspector).not.toBeNull()
    expect(inspector!.classList.contains('is-wide')).toBe(false)
    expect(inspector!.style.flexBasis).toBe('400px')
    expect(inspector!.textContent).toContain('Alice Chen')
    expect(inspector!.textContent).toContain('alice@example.test')
    expect(findButton('编辑', inspector!)).toBeUndefined()

    await act(async () => {
      root!.unmount()
      root = null
    })
    container?.remove()
    container = null
    useSplitCardDrawerStore.getState().resetSplitCard()
    testState.get.mockClear()

    testState.snapshot = {
      permissionKeys: ['access.users.view', 'access.users.update'],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    await renderNode(<AccessUsersPage />, ['/access/users'])

    await act(async () => {
      findButton('alice')!.click()
    })
    await flush()

    const writableInspector = document.querySelector(
      '[data-testid="access-user-inspector"]',
    ) as HTMLElement | null
    expect(writableInspector).not.toBeNull()
    const editBtn = findButton('编辑', writableInspector!)
    expect(editBtn).toBeDefined()

    await act(async () => {
      editBtn!.click()
    })
    await flush()

    expect(document.querySelector('[data-testid="access-user-inspector"]')).toBeNull()
    expect(document.body.querySelector('.ant-modal')).not.toBeNull()
  })

  it('opens 400px read-only inspector for view-only AccessRolesPage users without row action menu', async () => {
    testState.snapshot = {
      permissionKeys: ['access.roles.view'],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    testState.get.mockImplementation(async (path: unknown) => {
      if (path === '/access/roles') return { data: [sampleRole] }
      return { data: [] }
    })

    await renderNode(<AccessRolesPage />, ['/access/roles'])

    expect(document.querySelector('button[aria-label="更多操作：只读审计员"]')).toBeNull()
    const roleBtn = findButton('只读审计员')
    expect(roleBtn).toBeDefined()

    await act(async () => {
      roleBtn!.click()
    })
    await flush()

    const inspector = document.querySelector(
      '[data-testid="access-role-inspector"]',
    ) as HTMLElement | null
    expect(inspector).not.toBeNull()
    expect(inspector!.classList.contains('is-wide')).toBe(false)
    expect(inspector!.style.flexBasis).toBe('400px')
    expect(inspector!.textContent).toContain('role-viewer')
    expect(findButton('编辑', inspector!)).toBeUndefined()
  })

  it('opens 400px read-only inspector for view-only AccessPoliciesPage users without row action menu', async () => {
    testState.snapshot = {
      permissionKeys: ['access.policies.view'],
      visibleMenuIds: [],
      visibleMenus: [],
    }
    testState.get.mockImplementation(async (path: unknown) => {
      if (path === '/access/policies') return { data: [samplePolicy] }
      return { data: [] }
    })

    await renderNode(<AccessPoliciesPage />, ['/access/policies'])

    expect(document.querySelector('button[aria-label="更多操作：研发只读策略"]')).toBeNull()
    const policyBtn = findButton('研发只读策略')
    expect(policyBtn).toBeDefined()

    await act(async () => {
      policyBtn!.click()
    })
    await flush()

    const inspector = document.querySelector(
      '[data-testid="access-policy-inspector"]',
    ) as HTMLElement | null
    expect(inspector).not.toBeNull()
    expect(inspector!.classList.contains('is-wide')).toBe(false)
    expect(inspector!.style.flexBasis).toBe('400px')
    expect(inspector!.textContent).toContain('100')
    expect(inspector!.textContent).toContain('生产排查只读白名单')
    expect(findButton('编辑', inspector!)).toBeUndefined()
  })

  it('sets refetchIntervalInBackground: false on all 3 directorySync polling queries', () => {
    expect(directorySyncQueries.runs('dir-1').refetchIntervalInBackground).toBe(false)
    expect(directorySyncQueries.runtimeStatus('dir-1').refetchIntervalInBackground).toBe(false)
    expect(directorySyncQueries.events('dir-1').refetchIntervalInBackground).toBe(false)
  })
})
