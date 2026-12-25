/** @vitest-environment jsdom */

import type { SpaceMapAssistantVisitPage } from '@opensoha/contracts/gen/ts/sohaapi'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/services/api-error'
import { SpaceAssistantPreviewPage } from './page'

const mock = vi.hoisted(() => ({
  userId: '10000000-0000-4000-8000-000000000001',
  sessionGeneration: 9,
  permissions: [] as string[],
  get: vi.fn(),
}))

const portal = 'identity.portal.view'
const personal = 'observe.ai.chat'
const audit = 'space_map.assistant_visits.view_all'
const other = '10000000-0000-4000-8000-000000000002'
const from = '2026-11-25T00:00:00Z'
const until = '2026-12-02T00:00:00Z'

vi.mock('@/features/auth', () => ({
  hasPermission: (snapshot: { permissionKeys: string[] } | undefined, key: string) =>
    snapshot?.permissionKeys.includes(key) ?? false,
  usePermissionSnapshot: () => ({
    isPending: false,
    isError: false,
    data: { data: { permissionKeys: mock.permissions } },
  }),
}))

vi.mock('@/stores/auth-store', () => ({
  useAuthStore: (
    select: (state: {
      user: { userId: string; roles: string[] }
      accessToken: string
      sessionGeneration: number
    }) => unknown,
  ) =>
    select({
      user: { userId: mock.userId, roles: ['member'] },
      accessToken: 'session',
      sessionGeneration: mock.sessionGeneration,
    }),
}))

vi.mock('@/services/api-client', () => ({
  api: { get: (path: string) => mock.get(path) },
}))

vi.mock('./canvas', () => ({
  AssistantCanvas: ({
    onSelect,
    name,
    graph,
  }: {
    onSelect?: (id: string) => void
    name: (id: string) => string
    graph: { nodes: Array<{ id: string }> }
  }) => (
    <div data-testid="visit-graph">
      {graph.nodes.map(({ id }) =>
        onSelect ? (
          <button type="button" key={id} onClick={() => onSelect(id)}>
            {name(id)}
          </button>
        ) : (
          <span key={id}>{name(id)}</span>
        ),
      )}
    </div>
  ),
}))

function data(
  scope: 'self' | 'organization',
  values: Partial<SpaceMapAssistantVisitPage> = {},
): SpaceMapAssistantVisitPage {
  return {
    scope,
    viewerUserId: mock.userId,
    canViewOrganization: true,
    from,
    until,
    people: [
      { userId: mock.userId, displayName: '林晓' },
      { userId: other, displayName: '周远' },
    ],
    directions: [{ visitorUserId: mock.userId, recipientUserId: other, count: 2 }],
    records: [
      {
        id: 'latest',
        kind: 'inquiry',
        visitorUserId: mock.userId,
        recipientUserId: other,
        visitedAt: '2026-12-01T06:20:00Z',
      },
    ],
    graphTruncated: false,
    ...values,
  }
}

let container: HTMLDivElement
let root: ReturnType<typeof createRoot>
let client: QueryClient

beforeAll(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  window.matchMedia ??= () =>
    ({
      matches: false,
      addListener: () => undefined,
      removeListener: () => undefined,
    }) as unknown as MediaQueryList
})

beforeEach(() => {
  mock.permissions = [portal, personal, audit]
  mock.sessionGeneration = 9
  mock.get.mockReset()
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(async () => {
  await act(async () => root.unmount())
  container.remove()
  client.clear()
})

async function settle(condition: () => boolean) {
  await vi.waitFor(async () => {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    expect(condition()).toBe(true)
  })
}

async function render() {
  await act(async () =>
    root.render(
      <QueryClientProvider client={client}>
        <SpaceAssistantPreviewPage />
      </QueryClientProvider>,
    ),
  )
}

function button(label: string, node: ParentNode = container) {
  return Array.from(node.querySelectorAll('button')).find(
    (element) =>
      element.getAttribute('aria-label') === label || element.textContent?.trim() === label,
  )
}

function scopeOption(label: string, node: ParentNode = container) {
  return Array.from(node.querySelectorAll<HTMLElement>('.ant-segmented-item')).find(
    (element) => element.textContent?.trim() === label,
  )
}

async function click(label: string, node: ParentNode = container) {
  const target = button(label, node)
  expect(target).toBeDefined()
  await act(async () => target?.click())
}

function params(path: string) {
  const url = new URL(path, 'https://soha.test')
  expect(url.pathname).toBe('/space-map/assistant-visits')
  return url.searchParams
}

describe('Assistant visit workspace', () => {
  it('loads only the caller’s outgoing visits by default and honors the response capability', async () => {
    mock.get.mockResolvedValue({ data: data('self', { canViewOrganization: false }) })
    await render()
    await settle(() => container.textContent?.includes('周远的助手') === true)
    expect(params(mock.get.mock.calls[0][0]).toString()).toBe('scope=self')
    expect(scopeOption('组织访问')).toBeUndefined()
    expect(container.querySelectorAll('[data-testid="visit-graph"] button')).toHaveLength(0)
    expect(container.querySelector('time[datetime="2026-12-01T06:20:00Z"]')).not.toBeNull()
    expect(container.querySelector('.soha-assistant-recipients')?.textContent).toContain('2 次')
  })

  it('freezes server window bounds for the next cursor and keeps the original direction count', async () => {
    mock.get.mockImplementation(async (path: string) => {
      if (!params(path).has('cursor')) return { data: data('self', { nextCursor: 'opaque+page=' }) }
      return {
        data: data('self', {
          directions: [{ visitorUserId: mock.userId, recipientUserId: other, count: 99 }],
          records: [
            {
              id: 'previous',
              kind: 'delegation',
              visitorUserId: mock.userId,
              recipientUserId: other,
              visitedAt: '2026-11-30T01:35:00Z',
            },
          ],
        }),
      }
    })
    await render()
    await settle(() => Boolean(button('下一页')))
    await click('下一页')
    await settle(() => container.querySelector('[aria-current="page"]')?.textContent === '2')
    const next = params(mock.get.mock.calls[1][0])
    expect(next.get('cursor')).toBe('opaque+page=')
    expect(next.get('from')).toBe(from)
    expect(next.get('until')).toBe(until)
    expect(container.querySelector('.soha-assistant-recipients')?.textContent).toContain('2 次')
    expect(container.querySelector('time[datetime="2026-11-30T01:35:00Z"]')).not.toBeNull()
    expect(container.textContent).toContain('委托')
  })

  it('requests organization explicitly, pivots by a node’s user ID, and hides organization data after revocation', async () => {
    mock.get.mockImplementation(async (path: string) => {
      const query = params(path)
      if (query.get('scope') !== 'organization') return { data: data('self') }
      const reverse = { visitorUserId: other, recipientUserId: mock.userId, count: 1 }
      return {
        data: data('organization', {
          directions: query.has('visitorUserId')
            ? [reverse]
            : [...data('self').directions, reverse],
          records: [],
        }),
      }
    })
    await render()
    await settle(() => Boolean(scopeOption('组织访问')))
    expect(mock.get).toHaveBeenCalledTimes(1)
    await act(async () => scopeOption('组织访问')?.click())
    await settle(() => Boolean(container.querySelector('[data-scope="organization"]')))
    const graph = container.querySelector('[data-testid="visit-graph"]')
    expect(graph).not.toBeNull()
    await click('周远的助手', graph!)
    await settle(
      () =>
        container.querySelector('.soha-assistant-ledger-intro h3')?.textContent === '周远的助手',
    )
    expect(params(mock.get.mock.calls[2][0]).get('visitorUserId')).toBe(other)
    expect(container.querySelector('.soha-assistant-recipients')?.textContent).toContain(
      '林晓的助手',
    )

    mock.permissions = [portal, personal]
    await render()
    expect(container.querySelector('[data-scope="organization"]')).toBeNull()
    await settle(() => Boolean(container.querySelector('[data-scope="self"]')))
    expect(scopeOption('组织访问')).toBeUndefined()
    expect(params(mock.get.mock.calls.at(-1)?.[0]).toString()).toBe('scope=self')
  })

  it.each([403, 503])('keeps service errors generic for HTTP %s', async (status) => {
    mock.get.mockRejectedValue(new ApiError(status, 'private diagnostic text'))
    await render()
    await settle(() => Boolean(container.querySelector('[role="alert"]')))
    expect(container.textContent).not.toContain('private diagnostic text')
    expect(container.querySelector('[data-testid="visit-graph"]')).toBeNull()
  })

  it('folds controls into floating card headers without a detached toolbar', async () => {
    mock.get.mockImplementation(async (path: string) => ({
      data: data(params(path).get('scope') === 'organization' ? 'organization' : 'self'),
    }))
    await render()
    await settle(() => Boolean(scopeOption('组织访问')))
    expect(container.querySelector('.soha-assistant-toolbar')).toBeNull()
    expect(
      container.querySelector('.soha-assistant-graph__head button[aria-label="刷新访问记录"]'),
    ).not.toBeNull()
    await act(async () => scopeOption('组织访问')?.click())
    await settle(() => Boolean(container.querySelector('[data-scope="organization"]')))
    expect(
      container.querySelector('.soha-assistant-visitors__head .soha-assistant-search'),
    ).not.toBeNull()
  })
})
