/** @vitest-environment jsdom */

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, Route, Routes, useSearchParams } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { usePreferencesStore } from '@/stores/preferences-store'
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
          <Route path="/portal/profile" element={<PortalProfileSecurityRoute />} />
        </Routes>
      </MemoryRouter>,
    )
  })
  await flushReact()
  return container
}

function PortalProfileSecurityRoute() {
  const [searchParams] = useSearchParams()
  return (
    <div
      data-testid="portal-security"
      data-tab={searchParams.get('tab') ?? ''}
      data-return-to={searchParams.get('return_to') ?? ''}
    >
      Portal Profile Security
    </div>
  )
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
  usePreferencesStore.setState({ themeMode: 'light', localeCode: 'zh_CN' })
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
  it('guides users without bound MFA factors to security with the original return target', async () => {
    vi.mocked(providerPortalMFA.credentials).mockResolvedValueOnce([])
    const container = await renderStepUp(
      '/auth/step-up?return_to=%2Fportal%2Fmy-apps%3Ftab%3Dactive',
    )
    expect(container.textContent).toContain('尚未绑定多因素认证方式')
    const enrollBtn = Array.from(container.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('前往绑定多因素认证'),
    )
    expect(enrollBtn).toBeTruthy()
    await act(async () => {
      enrollBtn?.click()
    })
    await flushReact()
    expect(
      container.querySelector('[data-testid="portal-security"]')?.getAttribute('data-tab'),
    ).toBe('security')
    expect(
      container.querySelector('[data-testid="portal-security"]')?.getAttribute('data-return-to'),
    ).toBe('/portal/my-apps?tab=active')
  })

  it('distinguishes a credentials load failure from having no bound factors and retries', async () => {
    vi.mocked(providerPortalMFA.credentials)
      .mockRejectedValueOnce(new Error('身份服务暂时不可用'))
      .mockResolvedValueOnce([])
    const container = await renderStepUp('/auth/step-up?return_to=%2Fportal')

    expect(container.textContent).toContain('无法加载安全验证方式')
    expect(container.textContent).toContain('身份服务暂时不可用')
    expect(container.textContent).not.toContain('尚未绑定多因素认证方式')

    const retryBtn = Array.from(container.querySelectorAll('button')).find((candidate) =>
      candidate.textContent?.includes('重试'),
    )
    expect(retryBtn).toBeTruthy()
    await act(async () => {
      retryBtn?.click()
    })
    await flushReact()

    expect(providerPortalMFA.credentials).toHaveBeenCalledTimes(2)
    expect(container.textContent).not.toContain('无法加载安全验证方式')
    expect(container.textContent).toContain('尚未绑定多因素认证方式')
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

  it('renders unified AuthStageShell in English without top-right toggles when localeCode is en_US', async () => {
    usePreferencesStore.setState({ themeMode: 'dark', localeCode: 'en_US' })
    vi.mocked(providerPortalMFA.credentials).mockResolvedValueOnce([])
    const container = await renderStepUp('/auth/step-up?return_to=%2Fportal')

    expect(container.querySelector('.soha-auth-shell')).not.toBeNull()
    expect(container.querySelector('.soha-auth-theme-toggle')).toBeNull()
    expect(container.querySelector('.soha-auth-locale-toggle')).toBeNull()
    expect(container.textContent).toContain('Additional verification')
    expect(container.textContent).toContain('No MFA method enrolled')
    expect(container.textContent).toContain('Set up MFA')
  })
})
