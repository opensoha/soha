/** @vitest-environment jsdom */

import { ApiError } from '@/services/api-error'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { I18nProvider } from '@/i18n'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from 'antd'
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { TLSItem, TLSPage } from './api'
import { TLSDetailCard } from './detail-card'
import { NetworkTLSCertificatesPage } from './page'

const mocks = vi.hoisted(() => ({
  getEnvelope: vi.fn(),
  post: vi.fn(),
  permissions: [] as string[],
}))

vi.mock('@/services/api-client', () => ({ api: mocks }))
vi.mock('@/features/auth', async (original) => ({
  ...(await original<typeof import('@/features/auth')>()),
  usePermissionSnapshot: () => ({ data: { data: { permissionKeys: mocks.permissions } } }),
}))

const item: TLSItem = {
  namespace: 'shared',
  secretName: 'gateway-cert',
  sources: [
    {
      kind: 'Gateway',
      name: 'edge',
      namespace: 'apps',
      listener: 'https',
      hosts: ['edge.example.test'],
      referenceGrant: 'allowed',
      referenceGrantName: 'gateway-grant',
    },
  ],
  secretReadable: true,
  secretType: 'kubernetes.io/tls',
  certificate: {
    name: 'gateway-cert',
    namespace: 'shared',
    status: 'available',
    notBefore: '2026-09-06T00:00:00Z',
    notAfter: '2026-12-05T12:00:00Z',
    fingerprint: 'old-fingerprint',
  },
  manager: {
    name: 'edge-cert',
    namespace: 'shared',
    uid: 'cert-1',
    resourceVersion: '12',
    ready: 'False',
  },
  managerStatus: 'managed',
  state: 'failed',
  canRetry: true,
}
function page(overrides?: Partial<TLSPage>): TLSPage {
  return {
    items: [item],
    total: 2,
    totalReferences: 3,
    failed: 1,
    expiring30: 2,
    expiring7: 1,
    observedAt: '2026-12-01T11:00:00Z',
    certificateLifecycle: true,
    partial: false,
    ...overrides,
  }
}

let container: HTMLDivElement
let root: Root
let client: QueryClient

function button(label: string, parent: ParentNode = container) {
  return [...parent.querySelectorAll('button')].find(
    (node) => node.textContent?.trim() === label || node.getAttribute('aria-label') === label,
  )!
}

async function render(node: ReactNode, path = '/network/tls-certificates') {
  await act(async () => {
    root.render(
      <MemoryRouter initialEntries={[path]}>
        <I18nProvider>
          <App>
            <QueryClientProvider client={client}>{node}</QueryClientProvider>
          </App>
        </I18nProvider>
      </MemoryRouter>,
    )
  })
}

const detail = <TLSDetailCard clusterId="cluster-a" namespace="apps" name="edge" kind="Gateway" />

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  vi.stubGlobal(
    'matchMedia',
    vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
    }),
  )
  mocks.permissions = [
    'platform.network.gateways.view',
    'platform.network.reference-grants.view',
    'platform.configuration.secrets.view',
    'platform.configuration.secret-data.view',
    'platform.network.certificates.retry',
  ]
  usePlatformScopeStore.setState({
    clusterId: 'cluster-a',
    namespace: 'apps',
    resourceNamespaces: { 'cluster-a::network:tls-certificates': ['apps'] },
  })
  usePreferencesStore.setState({ localeCode: 'en_US' })
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
})

afterEach(() => {
  act(() => root.unmount())
  client.clear()
  container.remove()
  vi.unstubAllGlobals()
})

describe('TLS lifecycle screen', () => {
  it('queries the selected scope and expiry window, shows true totals and follows the cursor', async () => {
    mocks.getEnvelope.mockImplementation((path: string) =>
      Promise.resolve(
        path.includes('cursor=second')
          ? page({ items: [{ ...item, secretName: 'second-cert' }] })
          : page({ nextCursor: 'second' }),
      ),
    )
    await render(
      <NetworkTLSCertificatesPage />,
      '/network/tls-certificates?state=expiring&windowDays=7',
    )
    await vi.waitFor(() =>
      expect(container.textContent).toContain('1 of 2 Secrets · 3 references total'),
    )
    expect(mocks.getEnvelope.mock.calls[0][0]).toBe(
      '/clusters/cluster-a/network/tls-certificates?namespaces=apps&state=expiring&windowDays=7&limit=25',
    )
    expect(
      container
        .querySelector('a[href^="/network/gateway-api/gateways/edge"]')
        ?.getAttribute('href'),
    ).toContain('namespace=apps&clusterId=cluster-a')
    await act(async () => button('Next page').click())
    await vi.waitFor(() => expect(container.textContent).toContain('Page 2'))
    await vi.waitFor(() => expect(container.textContent).toContain('second-cert'))
    expect(mocks.getEnvelope.mock.calls.at(-1)?.[0]).toContain('cursor=second')
  })

  it('keeps old-Agent summaries and the metadata-only Secret detail reachable', async () => {
    mocks.permissions = mocks.permissions.filter(
      (permission) => !permission.includes('secret-data'),
    )
    mocks.getEnvelope.mockResolvedValue(
      page({
        items: [{ ...item, manager: undefined, state: 'unknown' }],
        degradedReason: 'agent_unsupported',
        certificateLifecycle: false,
      }),
    )
    await render(detail)
    await vi.waitFor(() =>
      expect(container.textContent).toContain('does not support the cert-manager lifecycle'),
    )
    expect(container.textContent).toContain('kubernetes.io/tls')
    expect(
      container.querySelector('a[href^="/network/gateway-api/referencegrants/gateway-grant"]'),
    ).toBeTruthy()
    expect(container.querySelector('a[href^="/configuration/secrets/gateway-cert"]')).toBeTruthy()
    expect(button('Retry issuance')).toBeUndefined()
    expect(mocks.getEnvelope.mock.calls[0][0]).toBe(
      '/clusters/cluster-a/network/tls-certificates?namespaces=apps&sourceKind=Gateway&sourceName=edge&limit=25',
    )
  })

  it('submits one guarded retry, then observes the unfiltered source for new Secret evidence', async () => {
    mocks.getEnvelope.mockImplementation((path: string) =>
      Promise.resolve(
        path.includes('limit=100')
          ? page({
              items: [
                { ...item, certificate: { ...item.certificate!, fingerprint: 'new-fingerprint' } },
              ],
            })
          : page(),
      ),
    )
    mocks.post.mockResolvedValue({
      data: { outcome: 'accepted', certificate: item.manager, acceptedAt: '2026-12-01T11:00:01Z' },
    })
    await render(detail)
    await vi.waitFor(() => expect(button('Retry issuance')).toBeDefined())
    expect(mocks.post).not.toHaveBeenCalled()
    await act(async () => button('Retry issuance').click())
    const dialog = await vi.waitFor(() => {
      const modal = document.querySelector('[role="dialog"]')
      expect(modal).toBeTruthy()
      return modal!
    })
    await act(async () => button('Retry issuance', dialog).click())
    await vi.waitFor(() => expect(container.textContent).toContain('Secret updated'))
    expect(mocks.post).toHaveBeenCalledExactlyOnceWith(
      '/clusters/cluster-a/network/tls-certificates/shared/edge-cert/retry',
      { uid: 'cert-1', resourceVersion: '12', secretName: 'gateway-cert' },
    )
    expect(
      mocks.getEnvelope.mock.calls.some(([path]) =>
        path.includes('namespaces=apps&sourceKind=Gateway&sourceName=edge&limit=100'),
      ),
    ).toBe(true)
    expect(container.textContent).not.toContain('new-fingerprint')
  })

  it('isolates a conflict and hides protected cached rows after read denial', async () => {
    mocks.getEnvelope.mockResolvedValue(page())
    mocks.post.mockRejectedValue(new ApiError(409, 'Certificate changed', { method: 'POST' }))
    await render(detail)
    await vi.waitFor(() => expect(button('Retry issuance')).toBeDefined())
    await act(async () => button('Retry issuance').click())
    const dialog = document.querySelector('[role="dialog"]')!
    await act(async () => button('Retry issuance', dialog).click())
    await vi.waitFor(() => expect(dialog.textContent).toContain('review the refreshed record'))
    expect(button('Retry issuance', dialog).disabled).toBe(true)
    expect(mocks.post).toHaveBeenCalledTimes(1)
    await act(async () => button('Cancel', dialog).click())
    mocks.getEnvelope.mockRejectedValue(new ApiError(403, 'Denied', { method: 'GET' }))
    await act(async () => button('Refresh TLS certificates').click())
    await vi.waitFor(() => expect(container.textContent).toContain('access denied'))
    expect(container.textContent).not.toContain('gateway-cert')
    expect(button('Retry issuance')).toBeUndefined()
  })
})
