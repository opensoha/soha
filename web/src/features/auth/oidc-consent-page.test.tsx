/** @vitest-environment jsdom */
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { OIDCConsentPage } from './oidc-consent-page'
import { decideOIDCConsent, inspectOIDCConsent } from './oidc-consent-api'

vi.mock('./oidc-consent-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./oidc-consent-api')>()
  return {
    ...actual,
    inspectOIDCConsent: vi.fn(),
    decideOIDCConsent: vi.fn(),
  }
})
vi.mock('./auth-api', () => ({ restoreAuthSession: vi.fn(async () => 'unauthenticated') }))

const sampleView = {
  clientId: 'third-party-app',
  applicationName: 'Acme Docs',
  applicationDescription: '内部协作文档',
  redirectHost: 'https://docs.example.com',
  requestedScopes: ['openid', 'profile', 'email', 'offline_access'],
  previouslyGrantedScopes: ['openid', 'profile'],
  consentPolicy: 'first_time' as const,
  expiresAt: new Date(Date.now() + 60_000).toISOString(),
  user: {
    userId: 'u-1',
    userName: 'zhangsan',
    displayName: '张三',
    email: 'zhangsan@example.com',
  },
}

let root: Root
let container: HTMLDivElement

async function flush() {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 10))
  })
}

async function mount(options: { redirect?: (url: string) => void; formPost?: (action: string, fields: Record<string, string>) => void } = {}) {
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
  await act(async () => {
    root.render(
      <MemoryRouter>
        <OIDCConsentPage redirect={options.redirect} formPost={options.formPost} />
      </MemoryRouter>,
    )
  })
  await flush()
}

function button(text: string) {
  return [...container.querySelectorAll('button')].find((el) =>
    el.textContent?.replace(/\s/g, '').includes(text.replace(/\s/g, '')),
  )!
}

beforeEach(() => {
  sessionStorage.clear()
  window.history.replaceState({}, '', '/oauth2/consent')
  vi.clearAllMocks()
  usePreferencesStore.setState({ themeMode: 'light', localeCode: 'zh_CN' })
  useAuthStore.setState({
    accessToken: 'token-123',
    user: { userId: 'u-1', userName: 'zhangsan', email: 'zhangsan@example.com', roles: [], teams: [], projects: [], tags: [] },
  })
})

afterEach(async () => {
  if (root) {
    await act(async () => root.unmount())
  }
  container?.remove()
})

describe('OIDCConsentPage', () => {
  it('shows expired notice when token is missing', async () => {
    await mount()
    expect(container.textContent).toContain('授权请求已过期或无效')
  })

  it('renders requested scopes, marks newly added scopes, and redirects on approve', async () => {
    window.history.replaceState({}, '', `/oauth2/consent#token=${'a'.repeat(43)}`)
    vi.mocked(inspectOIDCConsent).mockResolvedValue(sampleView)
    vi.mocked(decideOIDCConsent).mockResolvedValue({
      status: 'approved',
      responseMode: 'query',
      redirectUrl: 'https://docs.example.com/callback?code=c1&state=s1',
    })
    const redirect = vi.fn()
    await mount({ redirect })
    expect(window.location.hash).toBe('')
    expect(container.textContent).toContain('允许 Acme Docs 访问你的 Soha 账号？')
    expect(container.textContent).toContain('https://docs.example.com')
    expect(container.textContent).toContain('张三')
    expect(container.textContent).toContain('新增')
    await act(async () => button('允许授权').click())
    await flush()
    expect(redirect).toHaveBeenCalledWith('https://docs.example.com/callback?code=c1&state=s1')
  })

  it('supports form_post deny response', async () => {
    window.history.replaceState({}, '', `/oauth2/consent#token=${'b'.repeat(43)}`)
    vi.mocked(inspectOIDCConsent).mockResolvedValue(sampleView)
    vi.mocked(decideOIDCConsent).mockResolvedValue({
      status: 'denied',
      responseMode: 'form_post',
      actionUri: 'https://docs.example.com/callback',
      formFields: { error: 'access_denied', state: 's2' },
    })
    const formPost = vi.fn()
    await mount({ formPost })
    await act(async () => button('拒绝').click())
    await flush()
    expect(formPost).toHaveBeenCalledWith('https://docs.example.com/callback', {
      error: 'access_denied',
      state: 's2',
    })
  })

  it('renders English copy and scope descriptions when localeCode is en_US', async () => {
    usePreferencesStore.setState({ themeMode: 'dark', localeCode: 'en_US' })
    window.history.replaceState({}, '', `/oauth2/consent#token=${'c'.repeat(43)}`)
    vi.mocked(inspectOIDCConsent).mockResolvedValue(sampleView)
    await mount()
    expect(container.textContent).toContain('Allow Acme Docs to access your Soha account?')
    expect(container.textContent).toContain('This application is requesting access to (4):')
    expect(container.textContent).toContain('Basic identity')
    expect(container.textContent).toContain('Offline access')
    expect(container.textContent).toContain('New')
    expect(container.textContent).toContain('Allow')
    expect(container.textContent).toContain('Deny')
  })
})
