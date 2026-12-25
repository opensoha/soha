/** @vitest-environment jsdom */

import { App as AntdApp } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { SplitCardDrawerHost, useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { I18nProvider } from '@/i18n'
import { ApiError } from '@/services/api-error'
import { usePreferencesStore } from '@/stores/preferences-store'
import type { PortalInboxList } from '@opensoha/contracts/gen/ts/sohaapi'
import type { PortalInboxItem } from '../shared/types'
import { PortalInboxPage } from './page'

const mocks = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  allowed: true,
}))
vi.mock('@/services/api-client', () => ({ api: { get: mocks.get, post: mocks.post } }))
vi.mock('@/features/auth', () => ({
  hasPermission: () => mocks.allowed,
  usePermissionSnapshot: () => ({
    data: { data: { permissionKeys: mocks.allowed ? ['identity.portal.view'] : [] } },
    error: null,
    isPending: false,
  }),
}))

const release: PortalInboxItem = {
  id: 'delivery/release:42',
  sourceId: 'release:42',
  category: 'delivery',
  subKind: 'release_approval',
  title: 'Deploy billing-api v2.8',
  summary: 'Roll out the approved build to the production billing namespace.',
  status: 'pending',
  priority: 'high',
  riskLevel: 'high',
  canApprove: true,
  canReject: true,
  requiresReasonOnReject: true,
  requesterId: 'eng-34',
  requesterName: 'Lin Chen',
  requesterDepartment: 'Billing engineering',
  resourceName: 'billing-api',
  environmentOrScope: 'Production',
  expectedDigest: 'sha256:6046',
  metadata: [{ key: 'artifact', label: 'Release artifact', value: 'billing-api@sha256:6046' }],
  createdAt: '2026-11-30T02:05:00Z',
  expiresAt: '2026-12-01T02:05:00Z',
  targetPath: '/delivery/approvals?release=42',
}

const inquiry: PortalInboxItem = {
  ...release,
  id: 'heya/inquiry:13',
  sourceId: 'inquiry:13',
  category: 'heya',
  subKind: 'inquiry',
  title: 'Confirm finance report access',
  summary: 'Finance requested access to the monthly reconciliation report.',
  priority: 'normal',
  riskLevel: undefined,
  expectedDigest: undefined,
  canApprove: false,
  canReject: false,
  requiresReasonOnReject: false,
  canReply: true,
  targetPath: '/heya?inquiry=00000000-0000-4000-8000-000000000013',
}

let root: Root
let container: HTMLDivElement
let client: QueryClient
let wide: boolean
let items: PortalInboxItem[]

function inboxData(rows: PortalInboxItem[]): PortalInboxList {
  return {
    items: rows,
    counts: {
      totalActionable: items.length,
      delivery: items.filter((item) => item.category === 'delivery').length,
      appHosting: 0,
      networkAccess: 0,
      heya: items.filter((item) => item.category === 'heya').length,
      aiGateway: 0,
      submittedPending: 1,
    },
    degradedSources: [{ category: 'ai_gateway', reason: 'Governance source timed out.' }],
  }
}

async function flush() {
  await act(async () => new Promise((resolve) => setTimeout(resolve, 15)))
}

async function render(withHost = false) {
  await act(async () => {
    root.render(
      <AntdApp>
        <QueryClientProvider client={client}>
          <MemoryRouter initialEntries={['/portal/inbox']}>
            <I18nProvider>
              {withHost ? (
                <div className="soha-workspace-body">
                  <PortalInboxPage />
                  <SplitCardDrawerHost />
                </div>
              ) : (
                <PortalInboxPage />
              )}
            </I18nProvider>
          </MemoryRouter>
        </QueryClientProvider>
      </AntdApp>,
    )
  })
  await flush()
}

function button(label: string) {
  const element = Array.from(document.querySelectorAll('button')).find(
    (entry) => entry.textContent?.trim() === label || entry.getAttribute('aria-label') === label,
  )
  if (!element) throw new Error(`Missing button: ${label}`)
  return element
}

async function click(element: HTMLElement) {
  await act(async () => element.click())
  await flush()
}

async function typeInto(element: HTMLInputElement | HTMLTextAreaElement, value: string) {
  const prototype =
    element instanceof HTMLInputElement ? HTMLInputElement.prototype : HTMLTextAreaElement.prototype
  await act(async () => {
    Object.getOwnPropertyDescriptor(prototype, 'value')?.set?.call(element, value)
    element.dispatchEvent(new Event('input', { bubbles: true }))
  })
}

beforeAll(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const getComputedStyle = window.getComputedStyle.bind(window)
  vi.spyOn(window, 'getComputedStyle').mockImplementation((element) => getComputedStyle(element))
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    value: (media: string) => ({
      matches: wide && /min-width/.test(media),
      media,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }),
  })
})

beforeEach(() => {
  vi.resetAllMocks()
  wide = true
  mocks.allowed = true
  items = [release, inquiry]
  usePreferencesStore.setState({ drawerPresentation: 'split-card', localeCode: 'en_US' })
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
  mocks.get.mockImplementation(async (path: string) => {
    const { searchParams } = new URL(path, 'http://test.local')
    const category = searchParams.get('category')
    const query = searchParams.get('query') ?? ''
    const limit = Number(searchParams.get('limit'))
    const matching = items.filter(
      (item) => (!category || item.category === category) && item.title.includes(query),
    )
    return { data: inboxData(matching.slice(0, limit)) }
  })
  mocks.post.mockImplementation(async (_path: string, { decision }) => {
    const [item] = items
    items = items.slice(1)
    const status = { approve: 'approved', reject: 'rejected', reply: 'replied' } as const
    return { data: { id: item.id, status: status[decision as keyof typeof status] } }
  })
})

afterEach(async () => {
  await act(async () => root.unmount())
  useSplitCardDrawerStore.getState().resetSplitCard()
  client.clear()
  container.remove()
  usePreferencesStore.setState({ localeCode: 'zh_CN' })
})

describe('PortalInboxPage', () => {
  it('shows actionable counts, source degradation, and detail, then approves with the digest', async () => {
    await render()
    expect(mocks.get).toHaveBeenCalledWith('/portal/inbox?view=actionable&limit=200')
    expect(container.querySelector('section[aria-label="Inbox"]')).not.toBeNull()
    expect(container.querySelector('.soha-inbox-queue .soha-inbox-views')).not.toBeNull()
    expect(container.querySelector('h1')).toBeNull()
    expect(container.textContent).toContain('Governance source timed out.')
    expect(container.querySelector('article')?.textContent).toContain('Billing engineering')
    expect(container.querySelector('article')?.textContent).toContain('billing-api@sha256:6046')
    expect(container.querySelector('article a')?.getAttribute('href')).toBe(release.targetPath)
    expect(container.querySelectorAll('.soha-inbox-filter__count')).toHaveLength(7)

    await click(button('Approve'))
    expect(mocks.post).toHaveBeenCalledWith('/portal/inbox/delivery%2Frelease%3A42/decide', {
      decision: 'approve',
      expectedDigest: release.expectedDigest,
    })
    expect(container.querySelector('.soha-inbox-receipt')?.textContent).toContain('Approved')
    expect(container.querySelector('article h2')?.textContent).toBe(inquiry.title)
    expect(container.querySelector('.soha-inbox-filter__count')?.textContent).toBe('1')
  })

  it('requires a nonblank rejection reason and sends trimmed text', async () => {
    await render()
    await click(button('Reject'))
    const field = container.querySelector<HTMLTextAreaElement>('textarea')!
    await typeInto(field, '   ')
    expect(button('Confirm rejection').disabled).toBe(true)
    expect(mocks.post).not.toHaveBeenCalled()
    await typeInto(field, '  Recheck the production diff.  ')
    await click(button('Confirm rejection'))
    expect(mocks.post).toHaveBeenCalledWith('/portal/inbox/delivery%2Frelease%3A42/decide', {
      decision: 'reject',
      reason: 'Recheck the production diff.',
      expectedDigest: release.expectedDigest,
    })
  })

  it('requires a recovery reason for a versioned network access decision', async () => {
    const recovery: PortalInboxItem = {
      ...release,
      id: 'network_admission:event-1:2',
      sourceId: 'event-1:2',
      category: 'network_access',
      subKind: 'network_admission',
      canReject: false,
      expectedDigest: undefined,
    }
    items = [recovery]
    await render()
    await click(button('Restore access'))
    expect(button('Restore access').disabled).toBe(true)
    await typeInto(container.querySelector('textarea')!, '  Endpoint verified.  ')
    await click(button('Restore access'))
    expect(mocks.post).toHaveBeenCalledWith(
      '/portal/inbox/network_admission%3Aevent-1%3A2/decide',
      {
        decision: 'approve',
        reason: 'Endpoint verified.',
      },
    )
  })

  it('opens a narrow-screen drawer and replies to a Heya inquiry', async () => {
    wide = false
    items = [inquiry]
    await render()
    expect(container.querySelector('article')).toBeNull()
    await click(container.querySelector<HTMLButtonElement>('button[aria-haspopup="dialog"]')!)
    const drawer = document.querySelector('[role="dialog"]')
    expect(drawer?.querySelector('h2')?.textContent).toBe(inquiry.title)
    expect(drawer?.querySelector('a')?.getAttribute('href')).toBe(inquiry.targetPath)
    await click(button('Reply'))
    expect(button('Send reply').disabled).toBe(true)
    await typeInto(drawer!.querySelector('textarea')!, 'Review scheduled for Tuesday.')
    await click(button('Send reply'))
    expect(mocks.post).toHaveBeenCalledWith('/portal/inbox/heya%2Finquiry%3A13/decide', {
      decision: 'reply',
      replyContent: 'Review scheduled for Tuesday.',
    })
  })

  it('uses keyboard queue focus and sends view, source, and search filters to the server', async () => {
    await render()
    const rows = container.querySelectorAll<HTMLButtonElement>('.soha-inbox-row')
    await act(async () => {
      rows[0].focus()
      rows[0].dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }))
    })
    expect(document.activeElement).toBe(rows[1])
    await click(rows[1])
    expect(container.querySelector('article h2')?.textContent).toBe(inquiry.title)
    const submitted = Array.from(container.querySelectorAll('label')).find(
      (label) => label.textContent === 'My requests',
    )
    await click(submitted!)
    expect(container.querySelector('article')?.textContent).toContain('Self-approval is prohibited')
    expect(container.querySelector('article button')).toBeNull()
    await click(container.querySelectorAll<HTMLButtonElement>('.soha-inbox-filter')[1])
    const search = container.querySelector<HTMLInputElement>('input[aria-label="Search inbox"]')!
    await typeInto(search, '  billing-api  ')
    await act(async () => {
      search.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
      search.dispatchEvent(new KeyboardEvent('keypress', { key: 'Enter', bubbles: true }))
    })
    await flush()
    expect(mocks.get).toHaveBeenCalledWith(
      '/portal/inbox?category=delivery&view=submitted&query=billing-api&limit=200',
    )
  })

  it('shows a persistent read failure and recovers when retried', async () => {
    const successfulRead = mocks.get.getMockImplementation()!
    mocks.get.mockRejectedValue(new ApiError(503, 'Upstream unavailable', { method: 'GET' }))
    await render()
    expect(container.textContent).toContain('Could not load the inbox')
    expect(container.textContent).toContain('Upstream unavailable')
    mocks.get.mockImplementation(successfulRead)
    await click(button('Retry'))
    expect(container.querySelector('article h2')?.textContent).toBe(release.title)
  })

  it('hides cached work when the server revokes inbox access', async () => {
    await render()
    expect(container.querySelector('article')).not.toBeNull()
    mocks.get.mockRejectedValue(new ApiError(403, 'Inbox access revoked', { method: 'GET' }))
    await click(button('Refresh inbox'))
    expect(container.querySelector('article')).toBeNull()
    expect(container.querySelector('.soha-read-feedback')).not.toBeNull()
    expect(container.textContent).not.toContain(release.title)
  })

  it('does not request inbox data without portal permission', async () => {
    mocks.allowed = false
    await render()
    expect(container.textContent).toContain('You do not have access to the inbox')
    expect(container.querySelector('nav a[href="/portal/inbox"]')).toBeNull()
    expect(mocks.get).not.toHaveBeenCalled()
  })

  it('keeps an empty queue distinct from a degraded source', async () => {
    items = []
    await render()
    expect(container.textContent).toContain('No matching items from the available sources.')
    expect(container.textContent).toContain('Governance source timed out.')
    expect(container.querySelectorAll('.soha-inbox-row')).toHaveLength(0)
  })

  it('opens and closes narrow-screen inbox details inside SplitCardDrawerHost', async () => {
    wide = false
    items = [inquiry]
    await render(true)
    await click(container.querySelector<HTMLButtonElement>('button[aria-haspopup="dialog"]')!)

    const inspector = container.querySelector<HTMLElement>('[data-testid="inbox-item-inspector"]')
    expect(inspector).not.toBeNull()
    expect(inspector?.hidden).toBe(false)
    expect(inspector?.textContent).toContain(inquiry.title)

    const closeBtn = inspector?.querySelector<HTMLButtonElement>(
      '.soha-split-card-drawer__close-btn',
    )
    expect(closeBtn).not.toBeNull()
    await click(closeBtn!)
    expect(inspector?.hidden).toBe(true)
  })
})
