import { useEffect, useMemo, useState } from 'react'
import { Color } from 'three'
import { usePreferencesStore } from '@/stores/preferences-store'

export type OverviewArtworkVariant =
  | 'platform'
  | 'compute'
  | 'delivery'
  | 'monitoring'
  | 'ai'
  | 'identity'
  | 'governance'
  | 'security'

export type SpatialNodeStatus = 'primary' | 'healthy' | 'warning' | 'critical' | 'unknown'

export interface SpatialTelemetryNode {
  id: string
  label?: string
  title?: string
  metric?: string
  status?: SpatialNodeStatus
  path?: string
}

export interface OverviewR3FPalette {
  isLight: boolean
  primary: string
  secondary: string
  tertiary: string
  healthy: string
  warning: string
  critical: string
  /** Crisp architectural structural wireframe / edge stroke */
  edge: string
  /** Subtle secondary drafting line / grid stroke */
  hairline: string
  /** Translucent frosted glass core fill */
  glass: string
  /** Brushed precision titanium/aluminum metal */
  metal: string
  ambientIntensity: number
  keyIntensity: number
  fillIntensity: number
  rimIntensity: number
  envIntensity: number
}

const DOMAIN_DEFAULTS: Record<
  OverviewArtworkVariant,
  { light: [string, string, string]; dark: [string, string, string] }
> = {
  platform: {
    light: ['#2563eb', '#0284c7', '#4f46e5'],
    dark: ['#60a5fa', '#38bdf8', '#818cf8'],
  },
  compute: {
    light: ['#0f766e', '#059669', '#0284c7'],
    dark: ['#2dd4bf', '#34d399', '#38bdf8'],
  },
  delivery: {
    light: ['#6d28d9', '#4f46e5', '#0891b2'],
    dark: ['#c084fc', '#818cf8', '#22d3ee'],
  },
  monitoring: {
    light: ['#0e7490', '#2563eb', '#059669'],
    dark: ['#22d3ee', '#60a5fa', '#34d399'],
  },
  ai: {
    light: ['#7c3aed', '#db2777', '#0891b2'],
    dark: ['#c084fc', '#f472b6', '#22d3ee'],
  },
  governance: {
    light: ['#4338ca', '#0284c7', '#0f766e'],
    dark: ['#a5b4fc', '#38bdf8', '#2dd4bf'],
  },
  identity: {
    light: ['#0369a1', '#059669', '#4f46e5'],
    dark: ['#38bdf8', '#34d399', '#818cf8'],
  },
  security: {
    light: ['#0369a1', '#059669', '#4f46e5'],
    dark: ['#38bdf8', '#34d399', '#818cf8'],
  },
}

function safeHex(input: string, fallback: string): string {
  try {
    return `#${new Color(input).getHexString()}`
  } catch {
    return fallback
  }
}

export function statusColorHex(status: SpatialNodeStatus, palette: OverviewR3FPalette): string {
  if (status === 'critical') return palette.critical
  if (status === 'warning') return palette.warning
  if (status === 'healthy') return palette.healthy
  if (status === 'unknown') return palette.edge
  return palette.primary
}

/**
 * Reactively computes the minimalist architectural PBR + wireframe line palette
 * for all 7 Workbench Overview 3D stages, synced with Soha's light/dark theme,
 * Spotlight/Prism hero style, accent color, and 3-stop gradient presets.
 */
export function useOverviewR3FTheme(variant: OverviewArtworkVariant): OverviewR3FPalette {
  const themeMode = usePreferencesStore((s) => s.themeMode)
  const accentColor = usePreferencesStore((s) => s.accentColor)
  const overviewHeroStyle = usePreferencesStore((s) => s.overviewHeroStyle)
  const overviewGradientPreset = usePreferencesStore((s) => s.overviewGradientPreset)
  const overviewGradientStops = usePreferencesStore((s) => s.overviewGradientStops)
  const [domTick, setDomTick] = useState(0)

  useEffect(() => {
    const root = document.documentElement
    const observer = new MutationObserver(() => setDomTick((n) => n + 1))
    observer.observe(root, {
      attributes: true,
      attributeFilter: ['data-theme-mode', 'data-overview-hero', 'data-overview-gradient', 'style'],
    })
    return () => observer.disconnect()
  }, [])

  return useMemo(() => {
    void themeMode
    void accentColor
    void domTick

    const root = document.documentElement
    const isDarkTheme = root.getAttribute('data-theme-mode') === 'dark'
    const heroMode = root.dataset.overviewHero ?? overviewHeroStyle
    const isLight = heroMode !== 'spotlight' && !isDarkTheme

    const domainColors = DOMAIN_DEFAULTS[variant] ?? DOMAIN_DEFAULTS.platform
    const baseTriple = isLight ? domainColors.light : domainColors.dark
    const useCustomGradient = overviewGradientPreset !== 'workbench'

    const primary = useCustomGradient
      ? safeHex(overviewGradientStops[0], baseTriple[0])
      : baseTriple[0]
    const secondary = useCustomGradient
      ? safeHex(overviewGradientStops[1], baseTriple[1])
      : baseTriple[1]
    const tertiary = useCustomGradient
      ? safeHex(overviewGradientStops[2], baseTriple[2])
      : baseTriple[2]

    return {
      isLight,
      primary,
      secondary,
      tertiary,
      healthy: isLight ? '#059669' : '#34d399',
      warning: isLight ? '#d97706' : '#fbbf24',
      critical: isLight ? '#e11d48' : '#fb7185',
      edge: isLight ? '#334155' : '#cbd5e1',
      hairline: isLight ? '#94a3b8' : '#475569',
      glass: isLight ? '#ffffff' : '#1e293b',
      metal: isLight ? '#cbd5e1' : '#64748b',
      ambientIntensity: isLight ? 0.9 : 0.72,
      keyIntensity: isLight ? 1.65 : 1.9,
      fillIntensity: isLight ? 0.85 : 1.05,
      rimIntensity: isLight ? 0.7 : 1.35,
      envIntensity: isLight ? 1.0 : 1.15,
    }
  }, [
    themeMode,
    accentColor,
    overviewHeroStyle,
    overviewGradientPreset,
    overviewGradientStops,
    variant,
    domTick,
  ])
}
