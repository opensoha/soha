/** @vitest-environment jsdom */

import { act, createElement } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/services/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import {
  DEFAULT_ACCENT_COLOR,
  DEFAULT_CORNER_RADIUS,
  DEFAULT_DARK_CANVAS_COLOR,
  DEFAULT_LIGHT_CANVAS_COLOR,
} from '@/theme/app-theme'
import { applyServerUIPreferences, useUIPreferencesSync } from './ui-preferences-sync'

vi.mock('@/services/api-client', () => ({
  api: {
    get: vi.fn(),
    put: vi.fn(),
  },
}))

const roots: Root[] = []

function SyncProbe() {
  useUIPreferencesSync()
  return null
}

async function flushAsync() {
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
    await Promise.resolve()
  })
}

async function mountProbe() {
  const container = document.createElement('div')
  document.body.appendChild(container)
  const root = createRoot(container)
  roots.push(root)
  await act(async () => {
    root.render(createElement(SyncProbe))
  })
  await flushAsync()
  return { root, container }
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.clearAllMocks()
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  window.localStorage.clear()
  usePreferencesStore.setState({
    themeMode: 'light',
    localeCode: 'zh_CN',
    accentColor: DEFAULT_ACCENT_COLOR,
    lightCanvasColor: DEFAULT_LIGHT_CANVAS_COLOR,
    darkCanvasColor: DEFAULT_DARK_CANVAS_COLOR,
    cornerRadius: DEFAULT_CORNER_RADIUS,
    themeColors: { light: {}, dark: {} },
  })
  useAuthStore.setState({
    accessToken: null,
    user: null,
  })
})

afterEach(async () => {
  await act(async () => {
    for (const root of roots.splice(0)) root.unmount()
  })
  document.body.innerHTML = ''
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('ui-preferences-sync', () => {
  it('clears stale local overrides when applying server preferences in replace mode', () => {
    usePreferencesStore.setState({
      themeMode: 'dark',
      localeCode: 'en_US',
      accentColor: '#7c3aed',
      cornerRadius: 16,
      themeColors: { light: { surface: '#fafafa' }, dark: { sky1: '#22d3ee' } },
    })

    const changed = applyServerUIPreferences({ themeMode: 'light' }, { replace: true })
    expect(changed).toBe(true)

    const next = usePreferencesStore.getState()
    expect(next.themeMode).toBe('light')
    expect(next.localeCode).toBe('zh_CN')
    expect(next.accentColor).toBe(DEFAULT_ACCENT_COLOR)
    expect(next.lightCanvasColor).toBe(DEFAULT_LIGHT_CANVAS_COLOR)
    expect(next.darkCanvasColor).toBe(DEFAULT_DARK_CANVAS_COLOR)
    expect(next.cornerRadius).toBe(DEFAULT_CORNER_RADIUS)
    expect(next.themeColors).toEqual({ light: {}, dark: {} })
  })

  it('does not overwrite server preferences when initial GET fails', async () => {
    vi.mocked(api.get).mockRejectedValueOnce(new Error('network down'))
    usePreferencesStore.setState({ themeMode: 'dark', localeCode: 'en_US' })
    useAuthStore.setState({
      accessToken: 'tok-1',
      user: {
        userId: 'u-1',
        userName: 'alice',
        email: 'alice@example.com',
        roles: [],
        teams: [],
        projects: [],
        tags: [],
      },
    })

    await mountProbe()

    expect(api.get).toHaveBeenCalledWith('/auth/profile/ui-preferences')
    expect(api.put).not.toHaveBeenCalled()
    await act(async () => {
      vi.advanceTimersByTime(1000)
    })
    expect(api.put).not.toHaveBeenCalled()
  })

  it('resets local overrides on account switch when the new user has no server preferences', async () => {
    window.localStorage.setItem('soha-ui-prefs-owner', 'u-alice')
    usePreferencesStore.setState({
      themeMode: 'dark',
      localeCode: 'en_US',
      accentColor: '#7c3aed',
      cornerRadius: 18,
    })
    vi.mocked(api.get).mockResolvedValueOnce({ data: null })
    useAuthStore.setState({
      accessToken: 'tok-bob',
      user: {
        userId: 'u-bob',
        userName: 'bob',
        email: 'bob@example.com',
        roles: [],
        teams: [],
        projects: [],
        tags: [],
      },
    })

    await mountProbe()

    expect(api.put).not.toHaveBeenCalled()
    expect(window.localStorage.getItem('soha-ui-prefs-owner')).toBe('u-bob')
    const state = usePreferencesStore.getState()
    expect(state.themeMode).toBe('light')
    expect(state.localeCode).toBe('zh_CN')
    expect(state.accentColor).toBe(DEFAULT_ACCENT_COLOR)
    expect(state.cornerRadius).toBe(DEFAULT_CORNER_RADIUS)
  })

  it('bootstraps customized local preferences once for a first-time user without prior owner', async () => {
    usePreferencesStore.setState({ themeMode: 'dark', localeCode: 'en_US', accentColor: '#2563eb' })
    vi.mocked(api.get).mockResolvedValueOnce({ data: null })
    vi.mocked(api.put).mockResolvedValueOnce({ data: null })
    useAuthStore.setState({
      accessToken: 'tok-1',
      user: {
        userId: 'u-new',
        userName: 'nina',
        email: 'nina@example.com',
        roles: [],
        teams: [],
        projects: [],
        tags: [],
      },
    })

    await mountProbe()

    expect(api.put).toHaveBeenCalledTimes(1)
    expect(api.put).toHaveBeenCalledWith(
      '/auth/profile/ui-preferences',
      expect.objectContaining({
        themeMode: 'dark',
        localeCode: 'en_US',
        accentColor: '#2563eb',
      }),
    )
    expect(window.localStorage.getItem('soha-ui-prefs-owner')).toBe('u-new')
  })

  it('retries failed debounced PUT on next edit without prematurely advancing synced signature', async () => {
    vi.mocked(api.get).mockResolvedValueOnce({ data: { themeMode: 'light', localeCode: 'zh_CN' } })
    vi.mocked(api.put)
      .mockRejectedValueOnce(new Error('temporary error'))
      .mockResolvedValueOnce({ data: null })
    useAuthStore.setState({
      accessToken: 'tok-1',
      user: {
        userId: 'u-1',
        userName: 'alice',
        email: 'alice@example.com',
        roles: [],
        teams: [],
        projects: [],
        tags: [],
      },
    })

    await mountProbe()
    expect(api.put).not.toHaveBeenCalled()

    await act(async () => {
      usePreferencesStore.setState({ themeMode: 'dark' })
    })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(400)
    })
    expect(api.put).toHaveBeenCalledTimes(1)

    await act(async () => {
      usePreferencesStore.setState({ localeCode: 'en_US' })
    })
    await act(async () => {
      await vi.advanceTimersByTimeAsync(400)
    })
    expect(api.put).toHaveBeenCalledTimes(2)
    expect(api.put).toHaveBeenLastCalledWith(
      '/auth/profile/ui-preferences',
      expect.objectContaining({
        themeMode: 'dark',
        localeCode: 'en_US',
      }),
    )
  })
})
