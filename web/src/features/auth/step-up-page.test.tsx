/** @vitest-environment jsdom */

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { StepUpPage } from './step-up-page'
import { providerPortalMFA } from '@/features/provider-portal'

vi.mock('@/features/provider-portal', async () => {
  const actual = await vi.importActual<typeof import('@/features/provider-portal')>(
    '@/features/provider-portal',
  )
  return {
    ...actual,
    providerPortalMFA: {
      ...actual.providerPortalMFA,
      credentials: vi.fn(async () => []),
      stepUp: vi.fn(async () => ({
        verified: true,
        authenticationMethods: ['totp'],
        authenticatedAt: '2026-01-01T00:00:00Z',
      })),
      beginPasskey: vi.fn(),
    },
    requestPasskeyAssertion: vi.fn(),
  }
})

let containers: HTMLDivElement[] = []
let roots: Array<ReturnType<typeof createRoot>> = []

async function flushReact() {
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
    await Promise.resolve()
  })
}

async function renderStepUp(initialPath: string) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  containers.push(container)
  const root = createRoot(container)
  roots.push(root)

  await act(async () => {
    root.render(
      <MemoryRouter initialEntries={[initialPath]}>
        <Routes>
          <Route path="/auth/step-up" element={<StepUpPage />} />
          <Route path="/portal" element={<div data-testid="portal-home">Portal Home</div>} />
          <Route
            path="/portal/security"
            element={<div data-testid="portal-security">Portal Security</div>}
          />
        </Routes>
      </MemoryRouter>,
    )
  })
  await flushReact()
  return container
}

beforeAll(() => {
  ;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  })
})

beforeEach(() => {
  vi.clearAllMocks()
})

afterEach(async () => {
  for (const root of roots) {
    await act(async () => {
      root.unmount()
    })
  }
  roots = []
  for (const container of containers) {
    container.remove()
  }
  containers = []
})

describe('StepUpPage', () => {
  it('guides users without bound MFA factors to /portal/security', async () => {
    vi.mocked(providerPortalMFA.credentials).mockResolvedValueOnce([])
    const container = await renderStepUp('/auth/step-up?return_to=%2Fportal')
    expect(container.textContent).toContain('尚未绑定多因素认证方式')
    const enrollBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('前往绑定多因素认证'),
    )
    expect(enrollBtn).toBeTruthy()
    await act(async () => {
      enrollBtn?.click()
    })
    await flushReact()
    expect(container.querySelector('[data-testid="portal-security"]')).toBeTruthy()
  })

  it('submits TOTP code to stepUp and navigates to safe SPA return_to', async () => {
    vi.mocked(providerPortalMFA.credentials).mockResolvedValueOnce([
      {
        id: 'totp-1',
        type: 'totp',
        displayName: 'Authenticator',
        createdAt: '2026-01-01T00:00:00Z',
      },
    ])
    vi.mocked(providerPortalMFA.stepUp).mockResolvedValueOnce({
      verified: true,
      authenticationMethods: ['totp'],
      authenticatedAt: '2026-01-01T00:00:00Z',
    })
    const container = await renderStepUp('/auth/step-up?return_to=%2Fportal')

    const input = container.querySelector('input') as HTMLInputElement
    expect(input).toBeTruthy()

    await act(async () => {
      const valueSetter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set
      valueSetter?.call(input, '123456')
      input.dispatchEvent(new Event('input', { bubbles: true }))
      input.dispatchEvent(new Event('change', { bubbles: true }))
    })
    await flushReact()

    const submitBtn = container.querySelector('button[type="submit"]') as HTMLButtonElement
    expect(submitBtn).toBeTruthy()
    await act(async () => {
      submitBtn.click()
    })
    await flushReact()

    expect(providerPortalMFA.stepUp).toHaveBeenCalledWith({ method: 'totp', code: '123456' })
    expect(container.querySelector('[data-testid="portal-home"]')).toBeTruthy()
  })

  it('falls back to /portal when return_to points to an external URL', async () => {
    vi.mocked(providerPortalMFA.credentials).mockResolvedValueOnce([
      {
        id: 'totp-1',
        type: 'totp',
        displayName: 'Authenticator',
        createdAt: '2026-01-01T00:00:00Z',
      },
    ])
    vi.mocked(providerPortalMFA.stepUp).mockResolvedValueOnce({
      verified: true,
      authenticationMethods: ['totp'],
      authenticatedAt: '2026-01-01T00:00:00Z',
    })
    const container = await renderStepUp('/auth/step-up?return_to=https%3A%2F%2Fevil.example')

    const input = container.querySelector('input') as HTMLInputElement
    await act(async () => {
      const valueSetter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set
      valueSetter?.call(input, '654321')
      input.dispatchEvent(new Event('input', { bubbles: true }))
      input.dispatchEvent(new Event('change', { bubbles: true }))
    })
    await flushReact()

    const submitBtn = container.querySelector('button[type="submit"]') as HTMLButtonElement
    await act(async () => {
      submitBtn.click()
    })
    await flushReact()

    expect(providerPortalMFA.stepUp).toHaveBeenCalledWith({ method: 'totp', code: '654321' })
    expect(container.querySelector('[data-testid="portal-home"]')).toBeTruthy()
  })
})
