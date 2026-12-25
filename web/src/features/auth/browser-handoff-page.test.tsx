/** @vitest-environment jsdom */

import { act } from 'react'
import { App } from 'antd'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/services/api-error'
import { usePreferencesStore } from '@/stores/preferences-store'
import { BrowserHandoffPage } from './browser-handoff-page'
import { completeBrowserHandoff, inspectBrowserHandoff } from './browser-handoff-api'

vi.mock('./browser-handoff-api', () => ({
  completeBrowserHandoff: vi.fn(),
  inspectBrowserHandoff: vi.fn(),
}))

const roots: Root[] = []

async function flushReact() {
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })
}

async function waitForText(container: HTMLElement, text: string) {
  for (let attempt = 0; attempt < 50; attempt += 1) {
    if (container.textContent?.includes(text)) return
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
  }
}

async function renderPage(navigate = vi.fn()) {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

  await act(async () => {
    root.render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter initialEntries={['/auth/browser-handoff/handoff-1']}>
          <App>
            <Routes>
              <Route
                path="/auth/browser-handoff/:handoffId"
                element={<BrowserHandoffPage navigate={navigate} />}
              />
            </Routes>
          </App>
        </MemoryRouter>
      </QueryClientProvider>,
    )
  })
  await flushReact()
  return { container, navigate }
}

beforeAll(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn().mockImplementation(() => ({
      addEventListener: vi.fn(),
      addListener: vi.fn(),
      matches: false,
      removeEventListener: vi.fn(),
      removeListener: vi.fn(),
    })),
  })
})

beforeEach(() => {
  vi.clearAllMocks()
  usePreferencesStore.setState({ themeMode: 'light', localeCode: 'zh_CN' })
  vi.mocked(inspectBrowserHandoff).mockResolvedValue({
    status: 'pending',
    expiresAt: '2026-08-31T01:01:00Z',
    accountName: 'OpenSoha',
    application: {
      id: 'app-1',
      name: 'Soha Console',
    },
  })
  vi.mocked(completeBrowserHandoff).mockResolvedValue({
    status: 'completed',
    destinationUrl: '/portal',
  })
})

afterEach(async () => {
  await act(async () => {
    for (const root of roots.splice(0)) root.unmount()
  })
  document.body.innerHTML = ''
})

describe('browser handoff page', () => {
  it('shows the bound App account and does not complete on page load', async () => {
    const { container } = await renderPage()
    await waitForText(container, 'Soha Console')

    expect(container.textContent).toContain('OpenSoha')
    expect(container.textContent).not.toContain('@soha.local')
    expect(container.textContent).toContain('Soha Console')
    expect(completeBrowserHandoff).not.toHaveBeenCalled()
  })

  it('completes only after explicit confirmation', async () => {
    const storageWrite = vi.spyOn(Storage.prototype, 'setItem')
    const { container, navigate } = await renderPage()
    await waitForText(container, 'Soha Console')
    const continueButton = [...container.querySelectorAll('button')].find((button) =>
      button.textContent?.includes('继续'),
    )

    await act(async () => continueButton?.click())
    await waitForText(container, 'Soha Console')

    expect(completeBrowserHandoff).toHaveBeenCalledWith('handoff-1')
    expect(navigate).toHaveBeenCalledWith('http://localhost:3000/portal')
    expect(storageWrite).not.toHaveBeenCalled()
    storageWrite.mockRestore()
  })

  it('renders inspection failures without completing', async () => {
    vi.mocked(inspectBrowserHandoff).mockRejectedValueOnce(new Error('handoff expired'))
    const { container } = await renderPage()
    await waitForText(container, 'handoff expired')
    expect(container.querySelector('[role="alert"].soha-context-feedback')?.textContent).toContain(
      'handoff expired',
    )
    expect(document.querySelector('.ant-notification-notice')).toBeNull()
    expect(completeBrowserHandoff).not.toHaveBeenCalled()
  })

  it('keeps the confirmation page visible when the browser account conflicts', async () => {
    vi.mocked(completeBrowserHandoff).mockRejectedValueOnce(new Error('browser account conflict'))
    const { container, navigate } = await renderPage()
    await waitForText(container, 'Soha Console')
    const continueButton = [...container.querySelectorAll('button')].find((button) =>
      button.textContent?.includes('继续'),
    )

    await act(async () => continueButton?.click())
    await waitForText(container, 'browser account conflict')

    expect(container.querySelector('[role="alert"].soha-context-feedback')?.textContent).toContain(
      'browser account conflict',
    )
    expect(document.querySelector('.ant-notification-notice')).toBeNull()
    expect(container.textContent).toContain('继续登录')
    expect(continueButton?.isConnected).toBe(true)
    expect(navigate).not.toHaveBeenCalled()
  })

  it('renders 410 expired completion inline without unknown-outcome warning and disables continue', async () => {
    vi.mocked(completeBrowserHandoff).mockRejectedValueOnce(
      new ApiError(410, '浏览器授权已失效或已使用', {
        method: 'POST',
        path: '/auth/browser-handoff/handoff-1/complete',
        requestId: 'req-410',
      }),
    )
    const { container, navigate } = await renderPage()
    await waitForText(container, 'Soha Console')
    const continueButton = [...container.querySelectorAll('button')].find((button) =>
      button.textContent?.includes('继续'),
    )

    await act(async () => continueButton?.click())
    await waitForText(container, '登录交接已失效')

    const alert = container.querySelector('[role="alert"].soha-context-feedback')
    expect(alert?.textContent).toContain('登录交接已失效')
    expect(alert?.textContent).toContain('浏览器授权已失效或已使用')
    expect(alert?.textContent).not.toContain('请求结果不明')
    expect(alert?.textContent).not.toContain('请求结果尚未确认')
    const details = alert?.querySelector('details')
    expect(details).not.toBeNull()
    expect(details?.open).toBe(false)
    expect(details?.textContent).toContain('req-410')
    expect(continueButton?.disabled).toBe(true)
    expect(document.querySelector('.ant-notification-notice')).toBeNull()
    expect(navigate).not.toHaveBeenCalled()
  })

  it('uses AuthStageShell with no top-right controls and follows en_US locale', async () => {
    usePreferencesStore.setState({ themeMode: 'dark', localeCode: 'en_US' })
    const { container } = await renderPage()
    await waitForText(container, 'Continue in browser')

    expect(container.querySelector('.soha-auth-shell')).not.toBeNull()
    expect(container.querySelector('.soha-browser-handoff-theme-toggle')).toBeNull()
    expect(container.querySelector('.soha-auth-theme-toggle')).toBeNull()
    expect(container.querySelector('.soha-auth-locale-toggle')).toBeNull()
    expect(container.querySelector('.soha-auth-stage-dual-brand')).not.toBeNull()
    expect(container.textContent).toContain('Continue in browser')
    expect(container.textContent).toContain('Soha Connect account')
    expect(container.textContent).toContain('Continue sign-in')
    expect(container.textContent).toContain('Cancel')
  })

  it('hydrates dark theme, en_US locale, and palette from handoff.uiPreferences', async () => {
    usePreferencesStore.setState({ themeMode: 'light', localeCode: 'zh_CN', cornerRadius: 10 })
    vi.mocked(inspectBrowserHandoff).mockResolvedValueOnce({
      status: 'pending',
      expiresAt: '2026-08-31T01:01:00Z',
      accountName: 'OpenSoha',
      application: { id: 'app-1', name: 'Pi Proxy Demo' },
      uiPreferences: {
        themeMode: 'dark',
        localeCode: 'en_US',
        accentColor: '#7c3aed',
        cornerRadius: 16,
        themeColors: { dark: { sky1: '#a855f7' } },
      },
    })
    const { container } = await renderPage()
    await waitForText(container, 'Continue in browser')
    const state = usePreferencesStore.getState()
    expect(state.themeMode).toBe('dark')
    expect(state.localeCode).toBe('en_US')
    expect(state.accentColor).toBe('#7c3aed')
    expect(state.cornerRadius).toBe(16)
    expect(state.themeColors.dark.sky1).toBe('#a855f7')
  })
})
