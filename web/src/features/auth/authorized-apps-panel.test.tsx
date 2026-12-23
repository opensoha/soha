/** @vitest-environment jsdom */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from 'antd'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { AuthorizedAppsPanel } from './authorized-apps-panel'
import { listAuthorizedApps, revokeAuthorizedApp } from './oidc-consent-api'

beforeAll(() => {
  ;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
  if (!window.matchMedia) {
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: (query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: () => {},
        removeListener: () => {},
        addEventListener: () => {},
        removeEventListener: () => {},
        dispatchEvent: () => false,
      }),
    })
  }
})

vi.mock('./oidc-consent-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./oidc-consent-api')>()
  return {
    ...actual,
    listAuthorizedApps: vi.fn(),
    revokeAuthorizedApp: vi.fn(async () => ({ revoked: true })),
  }
})

let root: Root
let container: HTMLDivElement

async function flush() {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 20))
  })
}

async function mount() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
  await act(async () => {
    root.render(
      <App>
        <QueryClientProvider client={queryClient}>
          <AuthorizedAppsPanel />
        </QueryClientProvider>
      </App>,
    )
  })
  await flush()
}

beforeEach(() => {
  vi.clearAllMocks()
})

afterEach(async () => {
  if (root) {
    await act(async () => root.unmount())
  }
  container?.remove()
})

describe('AuthorizedAppsPanel', () => {
  it('renders authorized apps and revokes after confirmation', async () => {
    vi.mocked(listAuthorizedApps).mockResolvedValue([
      {
        id: 'g-1',
        clientId: 'client-acme',
        providerId: 'prov-1',
        applicationId: 'app-1',
        applicationName: 'Acme Docs',
        grantedScopes: ['openid', 'profile', 'email'],
        activeSessionCount: 2,
        grantedAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      },
    ])
    await mount()
    expect(container.textContent).toContain('Acme Docs')
    expect(container.textContent).toContain('client-acme')
    expect(container.textContent).toContain('个人资料')
    const revokeBtn = [...container.querySelectorAll('button')].find((el) =>
      el.textContent?.includes('撤销授权'),
    )!
    await act(async () => revokeBtn.click())
    await flush()
    const confirmBtn = [...document.querySelectorAll('.ant-modal-confirm-btns button')].find((el) =>
      el.textContent?.replace(/\s/g, '').includes('撤销授权'),
    ) as HTMLButtonElement | undefined
    expect(confirmBtn).toBeTruthy()
    await act(async () => confirmBtn!.click())
    await flush()
    expect(revokeAuthorizedApp).toHaveBeenCalledWith('client-acme')
  })
})
