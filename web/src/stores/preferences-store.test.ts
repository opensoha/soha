// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import {
  DEFAULT_ACCENT_COLOR,
  DEFAULT_DARK_CANVAS_COLOR,
  DEFAULT_LIGHT_CANVAS_COLOR,
} from '@/theme/app-theme'
import { usePreferencesStore } from './preferences-store'

describe('preferences-store migration to v9', () => {
  it('defaults to 28 x Antd 6 tokens, rail-only stage, empty themeColors, and drops removed fields', () => {
    const state = usePreferencesStore.getState()
    expect(state.accentColor).toBe(DEFAULT_ACCENT_COLOR)
    expect(state.lightCanvasColor).toBe(DEFAULT_LIGHT_CANVAS_COLOR)
    expect(state.darkCanvasColor).toBe(DEFAULT_DARK_CANVAS_COLOR)
    expect(state.dualRailStage).toBe('rail-only')
    expect(state.themeColors).toEqual({ light: {}, dark: {} })
    expect('paperGrain' in state).toBe(false)
    expect('overviewHeroStyle' in state).toBe(false)
    expect('overviewGradientPreset' in state).toBe(false)
    expect('overviewGradientStops' in state).toBe(false)
  })

  it('isolates light/dark theme color overrides and supports individual and full resets', () => {
    const store = usePreferencesStore.getState()
    store.setThemeColorOverride('light', 'surface', '#f9fafb')
    store.setThemeColorOverride('dark', 'surface', '#111827')
    store.setThemeColorOverride('light', 'sky1', '#10b981')
    expect(usePreferencesStore.getState().themeColors).toEqual({
      light: { surface: '#f9fafb', sky1: '#10b981' },
      dark: { surface: '#111827' },
    })

    store.clearThemeColorOverrides('light', ['sky1'])
    expect(usePreferencesStore.getState().themeColors.light).toEqual({ surface: '#f9fafb' })
    expect(usePreferencesStore.getState().themeColors.dark).toEqual({ surface: '#111827' })

    store.resetAppearanceDefaults()
    expect(usePreferencesStore.getState().themeColors).toEqual({ light: {}, dark: {} })
  })

  it('migrates legacy defaults from v5–v7, strips removed visual fields, and keeps explicit custom colors', () => {
    const migrate = usePreferencesStore.persist.getOptions().migrate
    expect(migrate).toBeTypeOf('function')

    const migratedLegacy = migrate!(
      {
        accentColor: '#364fc7',
        lightCanvasColor: '#f5f5f7',
        darkCanvasColor: '#0b0e13',
        dualRailStage: 'expanded',
        paperGrain: true,
        overviewHeroStyle: 'spotlight',
        overviewGradientPreset: 'crystal-nebula',
        overviewGradientStops: ['#4f46e5', '#06b6d4', '#a855f7'],
      },
      5,
    ) as unknown as Record<string, unknown>

    expect(migratedLegacy.accentColor).toBe('#1677ff')
    expect(migratedLegacy.lightCanvasColor).toBe('#f4f4f4')
    expect(migratedLegacy.darkCanvasColor).toBe('#000000')
    expect(migratedLegacy.dualRailStage).toBe('rail-only')
    expect('paperGrain' in migratedLegacy).toBe(false)
    expect('overviewHeroStyle' in migratedLegacy).toBe(false)
    expect('overviewGradientPreset' in migratedLegacy).toBe(false)
    expect('overviewGradientStops' in migratedLegacy).toBe(false)

    const migratedV7 = migrate!(
      {
        accentColor: '#1677ff',
        paperGrain: true,
        overviewHeroStyle: 'prism',
        overviewGradientPreset: 'workbench',
        overviewGradientStops: ['#1677ff', '#4096ff', '#38bdf8'],
      },
      7,
    ) as unknown as Record<string, unknown>
    expect('paperGrain' in migratedV7).toBe(false)
    expect('overviewHeroStyle' in migratedV7).toBe(false)
    expect('overviewGradientPreset' in migratedV7).toBe(false)
    expect('overviewGradientStops' in migratedV7).toBe(false)
    expect(migratedV7.themeColors).toEqual({ light: {}, dark: {} })

    const migratedV8 = migrate!(
      {
        accentColor: '#1677ff',
      },
      8,
    ) as unknown as Record<string, unknown>
    expect(migratedV8.themeColors).toEqual({ light: {}, dark: {} })

    const migratedCustom = migrate!(
      {
        accentColor: '#0f6a5c',
        lightCanvasColor: '#eef4f2',
        darkCanvasColor: '#09101d',
        dualRailStage: 'expanded',
        paperGrain: true,
      },
      5,
    ) as unknown as Record<string, unknown>

    expect(migratedCustom.accentColor).toBe('#0f6a5c')
    expect(migratedCustom.lightCanvasColor).toBe('#eef4f2')
    expect(migratedCustom.darkCanvasColor).toBe('#09101d')
    expect(migratedCustom.dualRailStage).toBe('rail-only')
    expect('paperGrain' in migratedCustom).toBe(false)
  })

  it('migrates to v10 with workbenchRailPinned + recentNavPaths and deduplicates recent paths', () => {
    const store = usePreferencesStore.getState()
    expect(store.workbenchRailPinned).toBe(true)
    expect(store.recentNavPaths).toEqual({})

    const migrate = usePreferencesStore.persist.getOptions().migrate
    const migratedV9 = migrate!({ accentColor: '#1677ff' }, 9) as unknown as Record<string, unknown>
    expect(migratedV9.workbenchRailPinned).toBe(true)
    expect(migratedV9.recentNavPaths).toEqual({})

    store.setWorkbenchRailPinned(false)
    expect(usePreferencesStore.getState().workbenchRailPinned).toBe(false)
    store.toggleWorkbenchRailPinned()
    expect(usePreferencesStore.getState().workbenchRailPinned).toBe(true)

    store.recordRecentNavPath('u1', '/login')
    store.recordRecentNavPath('u1', '/auth/sso')
    expect(usePreferencesStore.getState().recentNavPaths.u1).toBeUndefined()

    const paths = [
      '/workloads/pods',
      '/workloads/deployments',
      '/network/services',
      '/network/ingresses',
      '/configuration/configmaps',
      '/configuration/secrets',
      '/storage/persistentvolumeclaims',
      '/cluster-resources/nodes',
      '/cluster-resources/namespaces',
    ]
    paths.forEach((p) => store.recordRecentNavPath('u1', p))
    store.recordRecentNavPath('u1', '/workloads/pods')

    expect(usePreferencesStore.getState().recentNavPaths.u1).toEqual([
      '/workloads/pods',
      '/cluster-resources/namespaces',
      '/cluster-resources/nodes',
      '/storage/persistentvolumeclaims',
      '/configuration/secrets',
      '/configuration/configmaps',
      '/network/ingresses',
      '/network/services',
    ])
  })
})
