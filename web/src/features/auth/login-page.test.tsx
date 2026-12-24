/** @vitest-environment jsdom */

import { act } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot } from 'react-dom/client'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from 'antd'
import { LoginPage } from './login-page'
import { OIDCCallbackPage } from './oidc-callback-page'
import {
  fetchAuthProviders,
  fetchLoginOptions,
  fetchPermissionSnapshot,
  loginWithPassword,
  restoreAuthSession,
} from '@/features/auth/auth-api'
import { authKeys } from '@/features/auth/keys'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import type { User } from '@/types'
import { defaultBrandingSettings } from '@/utils/branding'

vi.mock('@/features/auth/auth-api', async () => {
  const actual = await vi.importActual<typeof import('@/features/auth/auth-api')>(
    '@/features/auth/auth-api',
  )
  return {
    ...actual,
    fetchAuthProviders: vi.fn(async () => []),
    fetchLoginOptions: vi.fn(async () => ({ verification: { sliderEnabled: false } })),
    fetchPermissionSnapshot: vi.fn(async () => ({
      permissionKeys: [],
      visibleMenuIds: [],
      visibleMenus: [],
    })),
    loginWithPassword: vi.fn(),
    restoreAuthSession: vi.fn(async () => 'unauthenticated'),
  }
})

vi.mock('@/stores/preferences-store', () => {
  const state = {
    currentWorkspace: 'resource',
    localeCode: 'zh_CN',
    setThemeMode: vi.fn(),
    themeMode: 'light',
  }
  return {
    usePreferencesStore: Object.assign(
      (selector: (value: typeof state) => unknown) => selector(state),
      { getState: () => state },
    ),
  }
})

vi.mock('@/utils/branding', async () => ({
  ...(await vi.importActual<typeof import('@/utils/branding')>('@/utils/branding')),
  applyBrandingSettings: vi.fn(),
  persistBrandingSettings: vi.fn(),
  readStoredBrandingSettings: () => ({
    appTitle: 'Soha',
    collapsedLogoUrl: '',
    expandedLogoUrl: '',
    faviconUrl: '',
    loginLogoUrl: '',
    sidebarTitle: 'Soha',
    slogan: '让平台协作更简单',
  }),
}))

let containers: HTMLDivElement[] = []
let roots: Array<ReturnType<typeof createRoot>> = []

const user: User = {
  userId: 'user-1',
  userName: 'opensoha',
  email: 'opensoha@soha.local',
  roles: [],
  teams: [],
  projects: [],
  tags: [],
}

async function flushReact() {
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })
}

async function renderLoginPage(
  options: {
    prefetchLoginOptions?: boolean
    startAtOIDCCallback?: boolean
    previewThirdPartyLogin?: boolean
    initialPath?: string
  } = {},
) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  containers.push(container)

  const root = createRoot(container)
  roots.push(root)

  const queryClient = new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
      },
    },
  })

  if (options.prefetchLoginOptions) {
    await queryClient.prefetchQuery({
      queryKey: authKeys.loginOptions(),
      queryFn: fetchLoginOptions,
      staleTime: 60_000,
    })
  }

  const loginPath =
    options.initialPath ?? (options.previewThirdPartyLogin ? '/login?preview-sso=1' : '/login')
  await act(async () => {
    root.render(
      <QueryClientProvider client={queryClient}>
        <App>
          <MemoryRouter
            initialEntries={[
              options.startAtOIDCCallback ? '/login/callback?error=access_denied' : loginPath,
            ]}
          >
            <Routes>
              <Route path="/login" element={<LoginPage />} />
              <Route path="/login/callback" element={<OIDCCallbackPage />} />
              <Route path="/" element={<div>landing page</div>} />
              <Route path="/portal" element={<div>portal landing page</div>} />
            </Routes>
          </MemoryRouter>
        </App>
      </QueryClientProvider>,
    )
  })

  await flushReact()

  return container
}

describe('login page', () => {
  beforeAll(() => {
    class ResizeObserverMock {
      observe() {}
      unobserve() {}
      disconnect() {}
    }

    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: vi.fn().mockImplementation(() => ({
        matches: false,
        media: '',
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    })

    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    vi.stubGlobal('ResizeObserver', ResizeObserverMock)
    vi.stubGlobal(
      'requestAnimationFrame',
      vi.fn(() => 1),
    )
    vi.stubGlobal('cancelAnimationFrame', vi.fn())
  })

  beforeEach(() => {
    usePreferencesStore.getState().themeMode = 'light'
    vi.useFakeTimers()
    document.documentElement.dataset.themeMode = 'light'
    vi.mocked(fetchLoginOptions).mockResolvedValue({
      verification: { sliderEnabled: false },
    })
    vi.mocked(fetchPermissionSnapshot).mockResolvedValue({
      permissionKeys: [],
      visibleMenuIds: [],
      visibleMenus: [],
    })
    vi.mocked(restoreAuthSession).mockResolvedValue('unauthenticated')
    useAuthStore.getState().clearAuth()
  })

  afterEach(async () => {
    await act(async () => {
      for (const root of roots) {
        root.unmount()
      }
    })
    roots = []
    for (const container of containers) {
      container.remove()
    }
    containers = []
    vi.clearAllTimers()
    vi.useRealTimers()
    vi.clearAllMocks()
    useAuthStore.getState().clearAuth()
  })

  it('renders copyright on the login page', async () => {
    const container = await renderLoginPage()

    expect(container.querySelector('.soha-auth-copyright')?.textContent).toBe(
      '© 2026 Soha 版权所有，由项目贡献者设计与开发。',
    )
  })

  it('shows the official wordmark above the single login form with ambient sky canvas', async () => {
    const container = await renderLoginPage()

    expect(container.querySelector('main header h1 img')).toMatchObject({
      alt: 'OpenSoha',
      src: expect.stringMatching(/\/opensoha-wordmark-blue\.svg$/),
    })
    expect(container.querySelectorAll('h1')).toHaveLength(1)
    expect(container.querySelector('main header p')?.textContent).toBe('让平台协作更简单')
    expect(container.querySelectorAll('form')).toHaveLength(1)
    const skyCanvas = container.querySelector('canvas[data-testid="ambient-sky-login"]')
    expect(skyCanvas).not.toBeNull()
    expect(skyCanvas?.getAttribute('aria-hidden')).toBe('true')
    expect(container.querySelector('.soha-auth-provider-list')).toBeNull()
  })

  it('shows disabled provider icons with accessible names only in the preview', async () => {
    const container = await renderLoginPage({ previewThirdPartyLogin: true })
    const providerButtons = Array.from(
      container.querySelectorAll<HTMLButtonElement>('.soha-auth-provider-list button'),
    )

    expect(providerButtons.map((button) => button.getAttribute('aria-label'))).toEqual([
      '飞书（未配置）',
      '钉钉（未配置）',
      '企业微信（未配置）',
    ])
    for (const button of providerButtons) {
      expect(button.disabled).toBe(true)
      expect(button.querySelector('svg')).not.toBeNull()
      expect(button.textContent).toBe('')
    }
  })

  it('shows visible names for generic providers, repeated brands, and custom-icon providers', async () => {
    const iconUrl = '/icons/workforce.svg'
    const dingTalkIconUrl = '/icons/company-dingtalk.svg'
    vi.mocked(fetchAuthProviders).mockResolvedValueOnce([
      { id: 'workforce', type: 'oidc', name: 'Workforce SSO', enabled: true, iconUrl },
      { id: 'partner', type: 'oidc', name: 'Partner SSO', enabled: true },
      { id: 'legacy', type: 'saml', name: 'Legacy SSO', enabled: true },
      { id: 'platform', type: 'feishu', name: 'Platform Feishu', enabled: true },
      { id: 'support', type: 'feishu', name: 'Support Feishu', enabled: true },
      {
        id: 'company-dingtalk',
        type: 'dingtalk',
        name: 'Company DingTalk',
        enabled: true,
        iconUrl: dingTalkIconUrl,
      },
    ])

    const container = await renderLoginPage()
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10)
    })
    const providerButtons = Array.from(
      container.querySelectorAll<HTMLButtonElement>('.soha-auth-provider-list button'),
    )

    expect(providerButtons.map((button) => button.textContent)).toEqual([
      'Workforce SSO',
      'Partner SSO',
      'Legacy SSO',
      'Platform Feishu',
      'Support Feishu',
      'Company DingTalk',
    ])
    for (const button of providerButtons) {
      expect(button.disabled).toBe(false)
      expect(button.getAttribute('aria-label')).toBe(button.textContent)
    }
    expect(providerButtons[0]?.querySelector('img')?.getAttribute('src')).toBe(iconUrl)
    expect(providerButtons[5]?.querySelector('img')?.getAttribute('src')).toBe(dingTalkIconUrl)
  })

  it('uses the default positioning when the server slogan is empty', async () => {
    vi.mocked(fetchLoginOptions).mockResolvedValue({
      branding: {
        ...defaultBrandingSettings,
        slogan: '',
      },
      verification: { sliderEnabled: false },
    })

    const container = await renderLoginPage({ prefetchLoginOptions: true })

    expect(container.querySelector('h1 img')?.getAttribute('alt')).toBe('OpenSoha')
    expect(container.querySelector('.soha-auth-slogan')?.textContent).toBe(
      '让人手有限的团队，更轻松地管理、维护和保障业务运行。',
    )
  })

  it.each(['light', 'dark'] as const)(
    'uses public server branding in %s mode before login',
    async (mode) => {
      usePreferencesStore.getState().themeMode = mode
      vi.mocked(fetchLoginOptions).mockResolvedValue({
        branding: {
          appTitle: 'shanchui console',
          collapsedLogoUrl: 'https://cdn.example.com/icon.svg',
          expandedLogoUrl: 'https://cdn.example.com/sidebar-logo.svg',
          darkExpandedLogoUrl: 'https://cdn.example.com/sidebar-dark.svg',
          darkCollapsedLogoUrl: 'https://cdn.example.com/icon-dark.svg',
          faviconUrl: '',
          loginLogoUrl: 'https://cdn.example.com/login-logo.svg',
          sidebarTitle: 'shanchui',
          slogan: 'shanshui',
        },
        verification: { sliderEnabled: false },
      })

      const container = await renderLoginPage({ prefetchLoginOptions: true })

      expect(fetchLoginOptions).toHaveBeenCalledOnce()
      expect(container.querySelector('h1')?.textContent).toBe('shanchui')
      expect(container.querySelector('.soha-auth-brand-name')?.textContent).toBe('shanchui')
      expect(container.querySelector('.soha-auth-slogan')?.textContent).toBe('shanshui')
      expect(container.textContent).not.toContain('shanchui console')
      expect(container.querySelectorAll('h1')).toHaveLength(1)
      expect(container.querySelector<HTMLImageElement>('.soha-auth-brand-logo-img')).toMatchObject({
        alt: '',
        src:
          mode === 'dark'
            ? 'https://cdn.example.com/icon-dark.svg'
            : 'https://cdn.example.com/icon.svg',
      })
      expect(container.querySelectorAll('img')).toHaveLength(1)
      expect(
        container.querySelector('img[src="https://cdn.example.com/login-logo.svg"]'),
      ).toBeNull()
    },
  )

  it('keeps long custom branding and labelled password-manager inputs available together', async () => {
    const name = '企业研发与业务支持团队运维协作平台'
    const slogan = '从日常维护到跨团队协作\n让有限的人手从容应对不断发展的业务需要。'
    vi.mocked(fetchLoginOptions).mockResolvedValue({
      branding: { ...defaultBrandingSettings, sidebarTitle: name, slogan },
      verification: { sliderEnabled: false },
    })

    const container = await renderLoginPage({ prefetchLoginOptions: true })
    const username = container.querySelector<HTMLInputElement>('input[autocomplete="username"]')
    const password = container.querySelector<HTMLInputElement>(
      'input[autocomplete="current-password"]',
    )

    expect(container.querySelector('h1')?.textContent).toBe(name)
    expect(container.querySelector('.soha-auth-slogan')?.textContent).toBe(slogan)
    expect(container.querySelector('h1 span')).toBeNull()
    expect(container.querySelector('.soha-auth-brand-name')?.textContent).toBe(name)
    expect(container.querySelector('.soha-auth-brand-logo-img')).toMatchObject({
      src: expect.stringMatching(/\/opensoha-mark-blue\.svg$/),
    })
    expect(username).not.toBeNull()
    expect(password?.type).toBe('password')
    expect(container.querySelector(`label[for="${username?.id}"]`)?.textContent).toBe('用户名')
    expect(container.querySelector(`label[for="${password?.id}"]`)?.textContent).toBe('密码')
  })

  it('retains required slider verification and supports 20% arrow-key stepping', async () => {
    vi.mocked(fetchLoginOptions).mockResolvedValue({ verification: { sliderEnabled: true } })

    const container = await renderLoginPage({ prefetchLoginOptions: true })

    expect(container.textContent).toContain('向右滑动完成验证')
    const sliders = container.querySelectorAll<HTMLElement>('[role="slider"]')
    expect(sliders).toHaveLength(1)
    expect(container.querySelector('.ant-slider')).toBeNull()
    const sliderHandle = sliders[0]
    expect(container.querySelector('.soha-auth-slider-hint')?.getAttribute('aria-live')).toBe(
      'polite',
    )
    expect(container.querySelector<HTMLButtonElement>('button[type="submit"]')?.disabled).toBe(true)

    for (let step = 0; step < 2; step += 1) {
      await act(async () => {
        sliderHandle.dispatchEvent(
          new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true, cancelable: true }),
        )
      })
      await flushReact()
    }
    expect(sliderHandle.getAttribute('aria-valuenow')).toBe('40')
    expect(container.querySelector<HTMLButtonElement>('button[type="submit"]')?.disabled).toBe(true)

    for (let step = 0; step < 3; step += 1) {
      await act(async () => {
        sliderHandle.dispatchEvent(
          new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true, cancelable: true }),
        )
      })
      await flushReact()
    }

    expect(container.textContent).toContain('验证通过')
    expect(sliderHandle.getAttribute('aria-valuenow')).toBe('100')
    expect(container.querySelector<HTMLButtonElement>('button[type="submit"]')?.disabled).toBe(false)
  })

  it('prevents Enter submission while an IME composition session is active', async () => {
    const container = await renderLoginPage()
    const username = container.querySelector<HTMLInputElement>('input[autocomplete="username"]')
    const password = container.querySelector<HTMLInputElement>('input[autocomplete="current-password"]')
    expect(username).not.toBeNull()
    expect(password).not.toBeNull()

    const valueSetter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set
    await act(async () => {
      valueSetter?.call(username, 'admin')
      username?.dispatchEvent(new Event('input', { bubbles: true }))
      valueSetter?.call(password, 'secret')
      password?.dispatchEvent(new Event('input', { bubbles: true }))
      username?.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
    })
    await flushReact()

    const enterDuringIme = new KeyboardEvent('keydown', {
      key: 'Enter',
      bubbles: true,
      cancelable: true,
    })
    await act(async () => {
      username?.dispatchEvent(enterDuringIme)
    })
    await flushReact()

    expect(enterDuringIme.defaultPrevented).toBe(true)
    expect(loginWithPassword).not.toHaveBeenCalled()

    await act(async () => {
      username?.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true }))
    })
    await flushReact()
  })

  it('disables submission when login options fail before any successful read', async () => {
    vi.mocked(fetchLoginOptions).mockRejectedValue(new Error('登录选项暂时不可用'))

    const container = await renderLoginPage({ prefetchLoginOptions: true })

    await act(async () => {
      await vi.advanceTimersByTimeAsync(10)
    })

    const retry = document.querySelector(
      '.soha-read-feedback-notification button[aria-label="重试读取登录选项"]',
    )
    expect(retry).not.toBeNull()
    expect(
      container.querySelector<HTMLInputElement>('input[autocomplete="username"]')?.disabled,
    ).toBe(true)
    expect(container.querySelector<HTMLButtonElement>('button[type="submit"]')?.disabled).toBe(true)
  })

  it('stays on the login form after returning from a failed OIDC callback', async () => {
    useAuthStore.getState().setUser(user)
    vi.mocked(restoreAuthSession).mockResolvedValue('authenticated')
    const container = await renderLoginPage({ startAtOIDCCallback: true })
    const backToLogin = container.querySelector<HTMLAnchorElement>('a[href="/login"]')
    expect(backToLogin?.textContent).toBe('返回登录')

    await act(async () => backToLogin?.click())
    await flushReact()

    expect(container.textContent).toContain('登录控制台')
    expect(container.querySelector('input[autocomplete="username"]')).not.toBeNull()
    expect(useAuthStore.getState().user).toBeNull()
    expect(restoreAuthSession).not.toHaveBeenCalled()
  })

  it('restores an existing browser session from the login page', async () => {
    vi.mocked(restoreAuthSession)
      .mockResolvedValueOnce('unavailable')
      .mockImplementationOnce(async () => {
        useAuthStore.getState().setUser(user)
        useAuthStore.getState().setTokens('new-access-token')
        return 'authenticated'
      })

    const container = await renderLoginPage()

    expect(container.textContent).toContain('恢复登录状态')
    expect(container.textContent).toContain('后端服务暂时不可用')
    expect(container.textContent).not.toContain('登录控制台')

    await act(async () => {
      await vi.advanceTimersByTimeAsync(2_000)
    })
    await flushReact()

    expect(restoreAuthSession).toHaveBeenCalledTimes(2)
    await vi.waitFor(() => {
      expect(container.textContent).toContain('landing page')
    })
  }, 20_000)

  it('keeps the form hidden when login remounts with an active session before redirect', async () => {
    // The session query provider remounts its children after the new session is committed.
    useAuthStore.getState().setUser(user)
    useAuthStore.getState().setTokens('new-access-token')
    vi.mocked(fetchPermissionSnapshot).mockImplementationOnce(async () => {
      await new Promise<void>((resolve) => window.setTimeout(resolve, 1_000))
      return { permissionKeys: [], visibleMenuIds: [], visibleMenus: [] }
    })

    const container = await renderLoginPage({ previewThirdPartyLogin: true })

    expect(container.querySelector('[role="status"]')?.textContent).toContain('正在进入控制台')
    expect(container.querySelector('form')).toBeNull()
    expect(container.querySelector('.soha-auth-provider-list')).toBeNull()
    expect(container.textContent).not.toContain('landing page')

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1_000)
    })

    expect(container.textContent).toContain('landing page')
  })

  it('uses the portal as the default landing page when it is accessible', async () => {
    vi.mocked(fetchPermissionSnapshot).mockResolvedValue({
      permissionKeys: ['workbench.home.view', 'identity.portal.view'],
      visibleMenuIds: ['home-workbench'],
      visibleMenus: [{ id: 'home-workbench', path: '/portal' }],
    })
    vi.mocked(restoreAuthSession).mockImplementationOnce(async () => {
      useAuthStore.getState().setUser(user)
      useAuthStore.getState().setTokens('new-access-token')
      return 'authenticated'
    })

    const container = await renderLoginPage()

    await vi.waitFor(() => {
      expect(container.textContent).toContain('portal landing page')
    })
  })

  it('keeps the login form visible when reauth=1 is requested even with an active session', async () => {
    useAuthStore.getState().setUser(user)
    useAuthStore.getState().setTokens('existing-access-token')

    const container = await renderLoginPage({
      initialPath: '/login?reauth=1&return_to=%2Foauth2%2Fauthorize%3Fclient_id%3Dapp-1',
    })

    expect(container.querySelector('form')).not.toBeNull()
    expect(container.querySelector('input[autocomplete="username"]')).not.toBeNull()
    expect(container.textContent).toContain('请重新验证身份')
    expect(container.textContent).not.toContain('landing page')
    expect(restoreAuthSession).not.toHaveBeenCalled()
  })

  it('auto-redirects to single enabled provider unless local=1 or reauth=1 is set', async () => {
    vi.mocked(fetchLoginOptions).mockResolvedValue({
      verification: { sliderEnabled: false },
      autoRedirectSingleProvider: true,
    })
    vi.mocked(fetchAuthProviders).mockResolvedValue([
      { id: 'feishu-1', name: '飞书', type: 'feishu', enabled: true },
    ])
    const originalLocation = window.location
    const assign = vi.fn()
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, assign, origin: 'http://localhost:5173' },
    })
    try {
      const container = await renderLoginPage({ prefetchLoginOptions: true })
      await vi.waitFor(() => {
        expect(assign).toHaveBeenCalledWith('/api/v1/auth/login/feishu-1/start')
      })
      expect(container.textContent).toContain('正在前往 飞书 登录')

      assign.mockClear()
      await renderLoginPage({
        initialPath: '/login?local=1',
        prefetchLoginOptions: true,
      })
      expect(assign).not.toHaveBeenCalled()
    } finally {
      Object.defineProperty(window, 'location', {
        configurable: true,
        value: originalLocation,
      })
    }
  })
})
