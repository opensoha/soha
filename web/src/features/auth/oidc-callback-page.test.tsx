/** @vitest-environment jsdom */

import { App as AntApp } from 'antd'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { OIDCCallbackPage } from './oidc-callback-page'

const mockNavigate = vi.fn()
const mockExchangeOIDCCode = vi.fn()
const mockFetchPermissionSnapshot = vi.fn()
const mockPublishAuthSessionAvailable = vi.fn()

vi.mock('react-router-dom', async (importOriginal) => {
  const actual = await importOriginal<typeof import('react-router-dom')>()
  return {
    ...actual,
    useNavigate: () => mockNavigate,
  }
})

vi.mock('@/features/auth/auth-api', () => ({
  exchangeOIDCCode: (...args: unknown[]) => mockExchangeOIDCCode(...args),
  fetchPermissionSnapshot: (...args: unknown[]) => mockFetchPermissionSnapshot(...args),
  logoutAuthSession: vi.fn(),
}))

vi.mock('@/features/auth/auth-session-channel', () => ({
  publishAuthSessionAvailable: () => mockPublishAuthSessionAvailable(),
}))

describe('OIDCCallbackPage', () => {
  let container: HTMLDivElement
  let root: Root

  beforeAll(() => {
    ;(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
    if (!window.matchMedia) {
      window.matchMedia = vi.fn().mockImplementation((query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      }))
    }
  })

  beforeEach(() => {
    mockNavigate.mockReset()
    mockExchangeOIDCCode.mockReset()
    mockFetchPermissionSnapshot.mockReset()
    mockPublishAuthSessionAvailable.mockReset()
    window.history.replaceState({}, '', '/login/callback?code=one-time-code&return_to=%2Fportal')
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
  })

  afterEach(async () => {
    await act(async () => {
      root.unmount()
    })
    container.remove()
    window.history.replaceState({}, '', '/')
  })

  it('strips ?code= from URL immediately before exchange resolves and broadcasts session availability', async () => {
    let resolveExchange!: (value: { user: { roles: string[] } }) => void
    mockExchangeOIDCCode.mockReturnValue(
      new Promise((resolve) => {
        resolveExchange = resolve
      }),
    )

    await act(async () => {
      root.render(
        <AntApp>
          <MemoryRouter initialEntries={['/login/callback?code=one-time-code&return_to=%2Fportal']}>
            <OIDCCallbackPage />
          </MemoryRouter>
        </AntApp>,
      )
    })

    expect(window.location.search).toBe('')
    expect(mockExchangeOIDCCode).toHaveBeenCalledWith('one-time-code')

    await act(async () => {
      resolveExchange({ user: { roles: ['member'] } })
      await Promise.resolve()
    })

    expect(mockPublishAuthSessionAvailable).toHaveBeenCalledTimes(1)
    expect(mockNavigate).toHaveBeenCalledWith('/portal', { replace: true })
  })
})
