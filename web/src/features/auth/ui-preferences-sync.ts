import { api } from '@/services/api-client'
import { claimApiErrorPresentation } from '@/services/api-error'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import {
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

export function applyServerUIPreferences(prefs?: ServerUIPreferences | null): boolean {
  if (!prefs || typeof prefs !== 'object') return false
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
  }
  if (prefs.localeCode === 'zh_CN' || prefs.localeCode === 'en_US') {
    patch.localeCode = prefs.localeCode
  }
  const accentColor = pickHex(prefs.accentColor)
  if (accentColor) patch.accentColor = accentColor
  const lightCanvasColor = pickHex(prefs.lightCanvasColor)
  if (lightCanvasColor) patch.lightCanvasColor = lightCanvasColor
  const darkCanvasColor = pickHex(prefs.darkCanvasColor)
  if (darkCanvasColor) patch.darkCanvasColor = darkCanvasColor
  if (
    typeof prefs.cornerRadius === 'number' &&
    Number.isFinite(prefs.cornerRadius) &&
    prefs.cornerRadius >= 4 &&
    prefs.cornerRadius <= 20
  ) {
    patch.cornerRadius = Math.round(prefs.cornerRadius)
  }
  if (prefs.themeColors && typeof prefs.themeColors === 'object') {
    patch.themeColors = {
      light: sanitizeModeColors(prefs.themeColors.light),
      dark: sanitizeModeColors(prefs.themeColors.dark),
    }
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
    cornerRadius: prefs.cornerRadius ?? 10,
    light: sanitizeModeColors(prefs.themeColors?.light),
    dark: sanitizeModeColors(prefs.themeColors?.dark),
  })
}

async function fetchServerUIPreferences(): Promise<ServerUIPreferences | null> {
  try {
    const response = await api.get<ApiResponse<ServerUIPreferences | null>>(
      '/auth/profile/ui-preferences',
    )
    return response.data ?? null
  } catch (error) {
    claimApiErrorPresentation(error instanceof Error ? error : null)
    return null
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

  // Hydrate or bootstrap per-user UI preferences when authenticated session starts.
  useEffect(() => {
    if (!accessToken || !userId) {
      hydratedUserRef.current = null
      lastSyncedSignatureRef.current = null
      return
    }
    let cancelled = false
    void fetchServerUIPreferences().then(async (serverPrefs) => {
      if (cancelled) return
      if (serverPrefs) {
        applyServerUIPreferences(serverPrefs)
        lastSyncedSignatureRef.current = serializePreferences(extractCurrentUIPreferences())
        hydratedUserRef.current = userId
        return
      }
      const current = extractCurrentUIPreferences()
      const sig = serializePreferences(current)
      lastSyncedSignatureRef.current = sig
      hydratedUserRef.current = userId
      await saveServerUIPreferences(current)
    })
    return () => {
      cancelled = true
    }
  }, [accessToken, userId])

  // Debounce pushing local Appearance & Palette / Locale edits back to Soha Core.
  useEffect(() => {
    if (!accessToken || !userId || hydratedUserRef.current !== userId) return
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
    const timer = window.setTimeout(() => {
      lastSyncedSignatureRef.current = sig
      void saveServerUIPreferences(current)
    }, 350)
    return () => window.clearTimeout(timer)
  }, [
    accentColor,
    accessToken,
    cornerRadius,
    darkCanvasColor,
    lightCanvasColor,
    localeCode,
    themeColors,
    themeMode,
    userId,
  ])
}
