import { create } from 'zustand'
import { persist } from 'zustand/middleware'
import type { BusinessWorkspaceType } from '@/types'
import type {
  AppThemeId,
  DrawerPresentationMode,
  DualRailStage,
  LightCanvasPreset,
  ModeColorKey,
  Overview3DMorphology,
  ResolvedThemeMode,
  ThemeColorOverrides,
  ThemeMode,
} from '@/theme/app-theme'
import {
  DEFAULT_ACCENT_COLOR,
  DEFAULT_APP_THEME_ID,
  DEFAULT_CORNER_RADIUS,
  DEFAULT_DARK_CANVAS_COLOR,
  DEFAULT_LIGHT_CANVAS_COLOR,
  DEFAULT_THEME_MODE,
} from '@/theme/app-theme'
import { clampK8sNavWidth, SHELL_K8S_NAV_DEFAULT_WIDTH } from '@/layouts/shell-layout'

export interface ApplicationListFilters {
  group?: string
  search?: string
  scope?: 'all' | 'favorites' | 'recent'
  view?: 'cards' | 'list'
}

interface PreferencesState {
  applicationListFilters: Record<string, ApplicationListFilters>
  setApplicationListFilters: (userId: string, filters: ApplicationListFilters) => void
  sidebarCollapsed: boolean
  currentWorkspace: BusinessWorkspaceType | null
  themeId: AppThemeId
  themeMode: ThemeMode
  accentColor: string
  lightCanvas: LightCanvasPreset
  lightCanvasColor: string
  darkCanvasColor: string
  themeColors: ThemeColorOverrides
  overview3dMorphology: Overview3DMorphology
  drawerPresentation: DrawerPresentationMode
  dualRailStage: DualRailStage
  cornerRadius: number
  localeCode: 'zh_CN' | 'en_US'
  companionMode: 'companion' | 'icon'
  companionBubbleEnabled: boolean
  selectedCompanionPluginId: string
  workbenchRailPinned: boolean
  setWorkbenchRailPinned: (pinned: boolean) => void
  toggleWorkbenchRailPinned: () => void
  k8sNavWidth: number
  setK8sNavWidth: (width: number) => void
  resetK8sNavWidth: () => void
  recentNavPaths: Record<string, string[]>
  recordRecentNavPath: (userId: string, path: string) => void
  applicationShortcuts: Record<string, { favorites: string[]; recent: string[] }>
  toggleFavoriteApplication: (userId: string, applicationId: string) => void
  visitApplication: (userId: string, applicationId: string) => void
  toggleSidebar: () => void
  setSidebarCollapsed: (collapsed: boolean) => void
  setCurrentWorkspace: (workspace: BusinessWorkspaceType | null) => void
  setThemeId: (themeId: AppThemeId) => void
  setThemeMode: (themeMode: ThemeMode) => void
  setAccentColor: (accentColor: string) => void
  setLightCanvas: (lightCanvas: LightCanvasPreset) => void
  setLightCanvasColor: (color: string) => void
  setDarkCanvasColor: (color: string) => void
  setThemeColorOverride: (mode: ResolvedThemeMode, key: ModeColorKey, color?: string) => void
  clearThemeColorOverrides: (mode: ResolvedThemeMode, keys?: ModeColorKey[]) => void
  setOverview3dMorphology: (mode: Overview3DMorphology) => void
  setDrawerPresentation: (mode: DrawerPresentationMode) => void
  setDualRailStage: (stage: DualRailStage) => void
  setCornerRadius: (radius: number) => void
  resetAppearanceDefaults: () => void
  setLocaleCode: (localeCode: 'zh_CN' | 'en_US') => void
  setCompanionMode: (mode: 'companion' | 'icon') => void
  setCompanionBubbleEnabled: (enabled: boolean) => void
  setSelectedCompanionPluginId: (pluginId: string) => void
}

export const usePreferencesStore = create<PreferencesState>()(
  persist(
    (set) => ({
      sidebarCollapsed: false,
      currentWorkspace: null,
      themeId: DEFAULT_APP_THEME_ID,
      themeMode: DEFAULT_THEME_MODE,
      accentColor: DEFAULT_ACCENT_COLOR,
      lightCanvas: 'apple',
      lightCanvasColor: DEFAULT_LIGHT_CANVAS_COLOR,
      darkCanvasColor: DEFAULT_DARK_CANVAS_COLOR,
      themeColors: { light: {}, dark: {} },
      overview3dMorphology: 'auto',
      drawerPresentation: 'split-card',
      dualRailStage: 'rail-only',
      cornerRadius: DEFAULT_CORNER_RADIUS,
      localeCode: 'zh_CN',
      companionMode: 'companion',
      companionBubbleEnabled: true,
      selectedCompanionPluginId: 'builtin.soha-companion',
      workbenchRailPinned: true,
      k8sNavWidth: SHELL_K8S_NAV_DEFAULT_WIDTH,
      recentNavPaths: {},
      applicationShortcuts: {},
      applicationListFilters: {},
      setApplicationListFilters: (userId, filters) =>
        set((state) => ({
          applicationListFilters: { ...state.applicationListFilters, [userId]: filters },
        })),
      toggleFavoriteApplication: (userId, applicationId) =>
        set((state) => {
          const current = state.applicationShortcuts[userId] ?? { favorites: [], recent: [] }
          return {
            applicationShortcuts: {
              ...state.applicationShortcuts,
              [userId]: {
                ...current,
                favorites: current.favorites.includes(applicationId)
                  ? current.favorites.filter((id) => id !== applicationId)
                  : [...current.favorites, applicationId],
              },
            },
          }
        }),
      visitApplication: (userId, applicationId) =>
        set((state) => {
          const current = state.applicationShortcuts[userId] ?? { favorites: [], recent: [] }
          if (current.recent[0] === applicationId) return state
          return {
            applicationShortcuts: {
              ...state.applicationShortcuts,
              [userId]: {
                ...current,
                recent: [
                  applicationId,
                  ...current.recent.filter((id) => id !== applicationId),
                ].slice(0, 12),
              },
            },
          }
        }),
      toggleSidebar: () => set((s) => ({ sidebarCollapsed: !s.sidebarCollapsed })),
      setSidebarCollapsed: (collapsed) => set({ sidebarCollapsed: collapsed }),
      setCurrentWorkspace: (currentWorkspace) => set({ currentWorkspace }),
      setThemeId: (themeId) => set({ themeId }),
      setThemeMode: (themeMode) => set({ themeMode }),
      setAccentColor: (accentColor) => set({ accentColor }),
      setLightCanvas: (lightCanvas) => set({ lightCanvas }),
      setLightCanvasColor: (lightCanvasColor) => set({ lightCanvasColor }),
      setDarkCanvasColor: (darkCanvasColor) => set({ darkCanvasColor }),
      setThemeColorOverride: (mode, key, color) =>
        set((state) => {
          const nextMode = { ...(state.themeColors?.[mode] ?? {}) }
          if (color) {
            nextMode[key] = color
          } else {
            delete nextMode[key]
          }
          return {
            themeColors: {
              light: { ...(state.themeColors?.light ?? {}) },
              dark: { ...(state.themeColors?.dark ?? {}) },
              [mode]: nextMode,
            },
          }
        }),
      clearThemeColorOverrides: (mode, keys) =>
        set((state) => {
          const nextMode = keys ? { ...(state.themeColors?.[mode] ?? {}) } : {}
          if (keys) {
            for (const key of keys) {
              delete nextMode[key]
            }
          }
          return {
            themeColors: {
              light: { ...(state.themeColors?.light ?? {}) },
              dark: { ...(state.themeColors?.dark ?? {}) },
              [mode]: nextMode,
            },
          }
        }),
      setOverview3dMorphology: (overview3dMorphology) => set({ overview3dMorphology }),
      setDrawerPresentation: (drawerPresentation) => set({ drawerPresentation }),
      setDualRailStage: (dualRailStage) => set({ dualRailStage }),
      setCornerRadius: (cornerRadius) => set({ cornerRadius }),
      resetAppearanceDefaults: () =>
        set({
          accentColor: DEFAULT_ACCENT_COLOR,
          lightCanvas: 'apple',
          lightCanvasColor: DEFAULT_LIGHT_CANVAS_COLOR,
          darkCanvasColor: DEFAULT_DARK_CANVAS_COLOR,
          themeColors: { light: {}, dark: {} },
          overview3dMorphology: 'auto',
          drawerPresentation: 'split-card',
          dualRailStage: 'rail-only',
          cornerRadius: DEFAULT_CORNER_RADIUS,
        }),
      setLocaleCode: (localeCode) => set({ localeCode }),
      setCompanionMode: (companionMode) => set({ companionMode }),
      setCompanionBubbleEnabled: (companionBubbleEnabled) => set({ companionBubbleEnabled }),
      setSelectedCompanionPluginId: (selectedCompanionPluginId) =>
        set({ selectedCompanionPluginId }),
      setWorkbenchRailPinned: (workbenchRailPinned) => set({ workbenchRailPinned }),
      toggleWorkbenchRailPinned: () =>
        set((state) => ({ workbenchRailPinned: !(state.workbenchRailPinned ?? true) })),
      setK8sNavWidth: (width) => set({ k8sNavWidth: clampK8sNavWidth(width) }),
      resetK8sNavWidth: () => set({ k8sNavWidth: SHELL_K8S_NAV_DEFAULT_WIDTH }),
      recordRecentNavPath: (userId, path) =>
        set((state) => {
          const normalized = path.trim()
          if (!normalized || normalized === '/login' || normalized.startsWith('/auth/')) {
            return state
          }
          const current = state.recentNavPaths?.[userId] ?? []
          if (current[0] === normalized) return state
          return {
            recentNavPaths: {
              ...state.recentNavPaths,
              [userId]: [normalized, ...current.filter((item) => item !== normalized)].slice(0, 8),
            },
          }
        }),
    }),
    {
      name: 'soha-prefs',
      version: 11,
      migrate: (persistedState, version) => {
        const prev = (persistedState ?? {}) as Partial<PreferencesState> & {
          dualRailStage?: string
        }
        let next: Partial<PreferencesState> = { ...prev }
        if (version < 5) {
          next = {
            ...next,
            drawerPresentation: prev.drawerPresentation ?? 'split-card',
            dualRailStage: 'rail-only',
            cornerRadius: DEFAULT_CORNER_RADIUS,
          }
        }
        if (version < 6) {
          const prevAccent = next.accentColor?.trim().toLowerCase()
          const prevLightCanvas = next.lightCanvasColor?.trim().toLowerCase()
          const prevDarkCanvas = next.darkCanvasColor?.trim().toLowerCase()
          next = {
            ...next,
            accentColor:
              !prevAccent || prevAccent === '#364fc7' ? DEFAULT_ACCENT_COLOR : next.accentColor,
            lightCanvasColor:
              !prevLightCanvas || prevLightCanvas === '#f5f5f7' || prevLightCanvas === '#f6f8fb'
                ? DEFAULT_LIGHT_CANVAS_COLOR
                : next.lightCanvasColor,
            darkCanvasColor:
              !prevDarkCanvas || prevDarkCanvas === '#0b0e13'
                ? DEFAULT_DARK_CANVAS_COLOR
                : next.darkCanvasColor,
            dualRailStage: 'rail-only',
          }
        }
        if (version < 8) {
          const cleaned = { ...next } as Record<string, unknown>
          delete cleaned.paperGrain
          delete cleaned.overviewHeroStyle
          delete cleaned.overviewGradientPreset
          delete cleaned.overviewGradientStops
          next = cleaned as Partial<PreferencesState>
        }
        if (version < 9) {
          next = {
            ...next,
            themeColors: {
              light: { ...(next.themeColors?.light ?? {}) },
              dark: { ...(next.themeColors?.dark ?? {}) },
            },
          }
        }
        if (version < 10) {
          next = {
            ...next,
            workbenchRailPinned: prev.workbenchRailPinned ?? true,
            recentNavPaths: prev.recentNavPaths ?? {},
          }
        }
        if (version < 11) {
          next = {
            ...next,
            k8sNavWidth: clampK8sNavWidth(prev.k8sNavWidth),
          }
        }
        return next as PreferencesState
      },
    },
  ),
)
