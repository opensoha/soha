import { api } from '@/services/api-client'
import { claimApiErrorPresentation } from '@/services/api-error'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import {
  DEFAULT_ACCENT_COLOR,
  DEFAULT_CORNER_RADIUS,
  DEFAULT_DARK_CANVAS_COLOR,
  DEFAULT_LIGHT_CANVAS_COLOR,
  DEFAULT_THEME_COLOR_OVERRIDES,
  type ModeColorOverrides,
  type ThemeColorOverrides,
  type ThemeMode,
} from '@/theme/app-theme'
import type { ApiResponse } from '@/types'
import { useEffect, useRef } from 'react'

export interface ServerUIPreferences {
  themeMode?: ThemeMode
  localeCode?: 'zh_CN' | 'en_US'
  accentColor?: string
  lightCanvasColor?: string
  darkCanvasColor?: string
  cornerRadius?: number
  themeColors?: Partial<ThemeColorOverrides>
}

const HEX_COLOR_RE = /^#[0-9a-fA-F]{6}$/
const UI_PREFS_OWNER_KEY = 'soha-ui-prefs-owner'

function readUIPrefsOwner(): string | null {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return null
    return window.localStorage.getItem(UI_PREFS_OWNER_KEY)
  } catch {
    return null
  }
}

function writeUIPrefsOwner(userId: string): void {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return
    window.localStorage.setItem(UI_PREFS_OWNER_KEY, userId)
  } catch {
    // ignore storage quota or privacy mode errors
  }
}

function pickHex(raw: unknown): string | undefined {
  if (typeof raw !== 'string') return undefined
  const value = raw.trim().toLowerCase()
  return HEX_COLOR_RE.test(value) ? value : undefined
}

function sanitizeModeColors(raw: unknown): ModeColorOverrides {
  if (!raw || typeof raw !== 'object') return {}
  const src = raw as Record<string, unknown>
  const out: ModeColorOverrides = {}
  const keys: Array<keyof ModeColorOverrides> = [
    'surface',
    'border',
    'navActive',
    'ink',
    'text',
    'muted',
    'success',
    'warning',
    'danger',
    'sky1',
    'sky2',
    'sky3',
  ]
  for (const key of keys) {
    const color = pickHex(src[key])
    if (color) out[key] = color
  }
  return out
}

export function extractCurrentUIPreferences(): ServerUIPreferences {
  const s = usePreferencesStore.getState()
  const colors = s.themeColors ?? DEFAULT_THEME_COLOR_OVERRIDES
  return {
    themeMode: s.themeMode,
    localeCode: s.localeCode,
    accentColor: s.accentColor,
    lightCanvasColor: s.lightCanvasColor,
    darkCanvasColor: s.darkCanvasColor,
    cornerRadius: s.cornerRadius,
    themeColors: {
      light: sanitizeModeColors(colors.light),
      dark: sanitizeModeColors(colors.dark),
    },
  }
}

function isDefaultUIPreferences(prefs: ServerUIPreferences): boolean {
  const light = sanitizeModeColors(prefs.themeColors?.light)
  const dark = sanitizeModeColors(prefs.themeColors?.dark)
  return (
    (prefs.themeMode ?? 'light') === 'light' &&
    (prefs.localeCode ?? 'zh_CN') === 'zh_CN' &&
    (pickHex(prefs.accentColor) ?? DEFAULT_ACCENT_COLOR) === DEFAULT_ACCENT_COLOR &&
    (pickHex(prefs.lightCanvasColor) ?? DEFAULT_LIGHT_CANVAS_COLOR) ===
      DEFAULT_LIGHT_CANVAS_COLOR &&
    (pickHex(prefs.darkCanvasColor) ?? DEFAULT_DARK_CANVAS_COLOR) === DEFAULT_DARK_CANVAS_COLOR &&
    (prefs.cornerRadius ?? DEFAULT_CORNER_RADIUS) === DEFAULT_CORNER_RADIUS &&
    Object.keys(light).length === 0 &&
    Object.keys(dark).length === 0
  )
}

function resetLocalUIPreferences(): void {
  usePreferencesStore.setState({
    themeMode: 'light',
    localeCode: 'zh_CN',
    accentColor: DEFAULT_ACCENT_COLOR,
    lightCanvasColor: DEFAULT_LIGHT_CANVAS_COLOR,
    darkCanvasColor: DEFAULT_DARK_CANVAS_COLOR,
    cornerRadius: DEFAULT_CORNER_RADIUS,
    themeColors: { light: {}, dark: {} },
  })
}

export function applyServerUIPreferences(
  prefs?: ServerUIPreferences | null,
  options?: { replace?: boolean },
): boolean {
  if (!prefs || typeof prefs !== 'object') return false
  const replace = Boolean(options?.replace)
  const patch: Partial<{
    themeMode: ThemeMode
    localeCode: 'zh_CN' | 'en_US'
    accentColor: string
    lightCanvasColor: string
    darkCanvasColor: string
    cornerRadius: number
    themeColors: ThemeColorOverrides
  }> = {}

  if (prefs.themeMode === 'light' || prefs.themeMode === 'dark' || prefs.themeMode === 'system') {
    patch.themeMode = prefs.themeMode
  } else if (replace) {
    patch.themeMode = 'light'
  }
  if (prefs.localeCode === 'zh_CN' || prefs.localeCode === 'en_US') {
    patch.localeCode = prefs.localeCode
  } else if (replace) {
    patch.localeCode = 'zh_CN'
  }
  const accentColor = pickHex(prefs.accentColor)
  if (accentColor) {
    patch.accentColor = accentColor
  } else if (replace) {
    patch.accentColor = DEFAULT_ACCENT_COLOR
  }
  const lightCanvasColor = pickHex(prefs.lightCanvasColor)
  if (lightCanvasColor) {
    patch.lightCanvasColor = lightCanvasColor
  } else if (replace) {
    patch.lightCanvasColor = DEFAULT_LIGHT_CANVAS_COLOR
  }
  const darkCanvasColor = pickHex(prefs.darkCanvasColor)
  if (darkCanvasColor) {
    patch.darkCanvasColor = darkCanvasColor
  } else if (replace) {
    patch.darkCanvasColor = DEFAULT_DARK_CANVAS_COLOR
  }
  if (
    typeof prefs.cornerRadius === 'number' &&
    Number.isFinite(prefs.cornerRadius) &&
    prefs.cornerRadius >= 4 &&
    prefs.cornerRadius <= 20
  ) {
    patch.cornerRadius = Math.round(prefs.cornerRadius)
  } else if (replace) {
    patch.cornerRadius = DEFAULT_CORNER_RADIUS
  }
  if (prefs.themeColors && typeof prefs.themeColors === 'object') {
    patch.themeColors = {
      light: sanitizeModeColors(prefs.themeColors.light),
      dark: sanitizeModeColors(prefs.themeColors.dark),
    }
  } else if (replace) {
    patch.themeColors = { light: {}, dark: {} }
  }
  if (Object.keys(patch).length === 0) return false
  usePreferencesStore.setState(patch)
  return true
}

function serializePreferences(prefs: ServerUIPreferences): string {
  return JSON.stringify({
    themeMode: prefs.themeMode ?? '',
    localeCode: prefs.localeCode ?? '',
    accentColor: prefs.accentColor ?? '',
    lightCanvasColor: prefs.lightCanvasColor ?? '',
    darkCanvasColor: prefs.darkCanvasColor ?? '',
    cornerRadius: prefs.cornerRadius ?? DEFAULT_CORNER_RADIUS,
    light: sanitizeModeColors(prefs.themeColors?.light),
    dark: sanitizeModeColors(prefs.themeColors?.dark),
  })
}

async function fetchServerUIPreferences(): Promise<
  { ok: true; data: ServerUIPreferences | null } | { ok: false }
> {
  try {
    const response = await api.get<ApiResponse<ServerUIPreferences | null>>(
      '/auth/profile/ui-preferences',
    )
    return { ok: true, data: response.data ?? null }
  } catch (error) {
    claimApiErrorPresentation(error instanceof Error ? error : null)
    return { ok: false }
  }
}

async function saveServerUIPreferences(prefs: ServerUIPreferences): Promise<boolean> {
  try {
    await api.put('/auth/profile/ui-preferences', prefs)
    return true
  } catch (error) {
    claimApiErrorPresentation(error instanceof Error ? error : null)
    return false
  }
}

export function useUIPreferencesSync() {
  const accessToken = useAuthStore((state) => state.accessToken)
  const userId = useAuthStore((state) => state.user?.userId)
  const themeMode = usePreferencesStore((state) => state.themeMode)
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const accentColor = usePreferencesStore((state) => state.accentColor)
  const lightCanvasColor = usePreferencesStore((state) => state.lightCanvasColor)
  const darkCanvasColor = usePreferencesStore((state) => state.darkCanvasColor)
  const cornerRadius = usePreferencesStore((state) => state.cornerRadius)
  const themeColors = usePreferencesStore(
    (state) => state.themeColors ?? DEFAULT_THEME_COLOR_OVERRIDES,
  )

  const hydratedUserRef = useRef<string | null>(null)
  const lastSyncedSignatureRef = useRef<string | null>(null)

  const isAuthenticated = Boolean(accessToken)

  // Hydrate or bootstrap per-user UI preferences when authenticated session starts.
  useEffect(() => {
    if (!isAuthenticated || !userId) {
      hydratedUserRef.current = null
      lastSyncedSignatureRef.current = null
      return
    }
    if (hydratedUserRef.current === userId) {
      return
    }
    let cancelled = false
    void fetchServerUIPreferences().then(async (result) => {
      if (cancelled || !result.ok) return
      if (result.data !== null) {
        applyServerUIPreferences(result.data, { replace: true })
        writeUIPrefsOwner(userId)
        lastSyncedSignatureRef.current = serializePreferences(extractCurrentUIPreferences())
        hydratedUserRef.current = userId
        return
      }
      const previousOwner = readUIPrefsOwner()
      if (previousOwner && previousOwner !== userId) {
        // Account switched on a shared browser: clear prior user's local overrides without leaking them.
        resetLocalUIPreferences()
        writeUIPrefsOwner(userId)
        lastSyncedSignatureRef.current = serializePreferences(extractCurrentUIPreferences())
        hydratedUserRef.current = userId
        return
      }
      const current = extractCurrentUIPreferences()
      const sig = serializePreferences(current)
      if (!isDefaultUIPreferences(current)) {
        const saved = await saveServerUIPreferences(current)
        if (cancelled) return
        if (saved) {
          lastSyncedSignatureRef.current = sig
          writeUIPrefsOwner(userId)
        }
        hydratedUserRef.current = userId
        return
      }
      writeUIPrefsOwner(userId)
      lastSyncedSignatureRef.current = sig
      hydratedUserRef.current = userId
    })
    return () => {
      cancelled = true
    }
  }, [isAuthenticated, userId])

  // Debounce pushing local Appearance & Palette / Locale edits back to Soha Core.
  useEffect(() => {
    if (!isAuthenticated || !userId || hydratedUserRef.current !== userId) return
    const current: ServerUIPreferences = {
      themeMode,
      localeCode,
      accentColor,
      lightCanvasColor,
      darkCanvasColor,
      cornerRadius,
      themeColors,
    }
    const sig = serializePreferences(current)
    if (sig === lastSyncedSignatureRef.current) return
    let cancelled = false
    const timer = window.setTimeout(() => {
      void saveServerUIPreferences(current).then((saved) => {
        if (cancelled || !saved) return
        lastSyncedSignatureRef.current = sig
        writeUIPrefsOwner(userId)
      })
    }, 350)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [
    accentColor,
    cornerRadius,
    darkCanvasColor,
    isAuthenticated,
    lightCanvasColor,
    localeCode,
    themeColors,
    themeMode,
    userId,
  ])
}
