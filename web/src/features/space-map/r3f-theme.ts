import { useEffect, useMemo, useState } from 'react'
import { Color } from 'three'
import { usePreferencesStore } from '@/stores/preferences-store'

export interface SpaceThemePalette {
  isDark: boolean
  modeKey: string
  // Backdrop & atmospheric tones
  backdrop: string
  fogColor: string
  // Floor & architectural framing
  officeFloorTop: string
  officeFloorEdge: string
  officeWallCurb: string
  officeGridMajor: string
  officeGridMinor: string
  machineFloorTop: string
  machineFloorEdge: string
  machineWallCurb: string
  machineGridMajor: string
  machineGridMinor: string
  machineAisleTint: string
  // Office furniture materials
  deskTop: string
  deskOccupiedTop: string
  deskEdge: string
  deskLeg: string
  deskMat: string
  monitorBody: string
  monitorScreenIdle: string
  monitorScreenActive: string
  chairFrame: string
  chairFabric: string
  chairOccupiedFabric: string
  // Machine room & hardware materials
  rackOuter: string
  rackInner: string
  rackRail: string
  rackGlass: string
  rackHeader: string
  serverChassis: string
  switchChassis: string
  deviceChassis: string
  // Semantic accents (follow active Soha theme & gradient stops)
  primary: string
  primaryHover: string
  accentSecondary: string
  accentTertiary: string
  success: string
  warning: string
  danger: string
  // Interaction & drafting states
  selectionColor: string
  hoverColor: string
  ghostValid: string
  ghostInvalid: string
  // Assistant 3D graph specific
  graphFloor: string
  graphGrid: string
  graphNodeIdle: string
  graphNodeCore: string
  graphNodeActive: string
  graphEdgeIdle: string
  graphEdgeMuted: string
  graphEdgeActive: string
  graphPulse: string
  // Studio lighting tuning
  ambientIntensity: number
  keyLightIntensity: number
  fillLightIntensity: number
  rimLightIntensity: number
  hemiSky: string
  hemiGround: string
  shadowOpacity: number
  envIntensity: number
}

function readCssColor(style: CSSStyleDeclaration, name: string, fallback: string): Color {
  const raw = style.getPropertyValue(name).trim()
  if (!raw) return new Color(fallback)
  try {
    return new Color(raw)
  } catch {
    return new Color(fallback)
  }
}

function mixHex(a: Color, b: Color, t: number): string {
  return `#${a.clone().lerp(b, t).getHexString()}`
}

function computePalette(
  root: HTMLElement,
  gradientStops: [string, string, string],
): SpaceThemePalette {
  const style = getComputedStyle(root)
  const isDark = root.getAttribute('data-theme-mode') === 'dark'

  const canvas = readCssColor(style, '--soha-bg-canvas', isDark ? '#0b0e13' : '#f5f5f7')
  const surface = readCssColor(style, '--soha-bg-surface', isDark ? '#141923' : '#ffffff')
  const surfaceElevated = readCssColor(
    style,
    '--soha-bg-surface-elevated',
    isDark ? '#1c2331' : '#ffffff',
  )
  const ink = readCssColor(style, '--soha-text-primary', isDark ? '#e8eef8' : '#18212f')
  const muted = readCssColor(style, '--soha-text-tertiary', isDark ? '#7b879a' : '#7b8594')
  const primary = readCssColor(style, '--soha-primary', isDark ? '#6366f1' : '#364fc7')
  const primaryHover = readCssColor(style, '--soha-primary-hover', isDark ? '#818cf8' : '#4c6ef5')
  const teal = readCssColor(style, '--soha-accent-teal', isDark ? '#2dd4bf' : '#0f766e')
  const cyan = readCssColor(style, '--soha-accent-cyan', isDark ? '#38bdf8' : '#0284c7')
  const violet = readCssColor(style, '--soha-accent-violet', isDark ? '#a78bfa' : '#6d28d9')
  const success = readCssColor(style, '--soha-success', isDark ? '#34d399' : '#2b7a56')
  const warning = readCssColor(style, '--soha-warning', isDark ? '#fbbf24' : '#a66c1e')
  const danger = readCssColor(style, '--soha-danger', isDark ? '#f87171' : '#bf5230')

  const stopB = new Color(gradientStops[1] || `#${cyan.getHexString()}`)
  const stopC = new Color(gradientStops[2] || `#${violet.getHexString()}`)
  const warmWood = new Color(isDark ? '#4a433b' : '#e6dfd5')
  const coolSteel = new Color(isDark ? '#2a3548' : '#2c3544')
  const darkSlate = new Color(isDark ? '#182234' : '#1e2633')
  const pureWhite = new Color('#ffffff')

  // Build harmonised light & dark PBR palettes that follow Soha's dynamic accent & canvas
  const officeFloorTop = isDark
    ? mixHex(surfaceElevated, primary, 0.08)
    : mixHex(surface, canvas, 0.14)
  const officeFloorEdge = isDark
    ? mixHex(coolSteel, primary, 0.18)
    : mixHex(canvas, ink, 0.16)
  const officeWallCurb = isDark
    ? mixHex(coolSteel, primary, 0.25)
    : mixHex(surface, ink, 0.08)

  const machineFloorTop = isDark
    ? mixHex(darkSlate, coolSteel, 0.45)
    : mixHex(canvas, coolSteel, 0.14)
  const machineFloorEdge = isDark
    ? mixHex(coolSteel, primary, 0.24)
    : mixHex(coolSteel, canvas, 0.35)
  const machineWallCurb = isDark
    ? mixHex(coolSteel, cyan, 0.28)
    : mixHex(coolSteel, surface, 0.45)

  return {
    isDark,
    modeKey: `${isDark ? 'dark' : 'light'}:${canvas.getHexString()}:${primary.getHexString()}:${stopB.getHexString()}`,
    backdrop: `#${canvas.getHexString()}`,
    fogColor: `#${canvas.getHexString()}`,

    officeFloorTop,
    officeFloorEdge,
    officeWallCurb,
    officeGridMajor: isDark ? mixHex(surface, ink, 0.16) : mixHex(surface, ink, 0.12),
    officeGridMinor: isDark ? mixHex(surface, ink, 0.07) : mixHex(surface, ink, 0.055),

    machineFloorTop,
    machineFloorEdge,
    machineWallCurb,
    machineGridMajor: isDark ? mixHex(coolSteel, cyan, 0.28) : mixHex(coolSteel, canvas, 0.58),
    machineGridMinor: isDark ? mixHex(coolSteel, ink, 0.11) : mixHex(coolSteel, canvas, 0.78),
    machineAisleTint: isDark ? mixHex(canvas, primary, 0.18) : mixHex(surface, primary, 0.09),

    deskTop: isDark ? mixHex(surfaceElevated, warmWood, 0.32) : mixHex(pureWhite, warmWood, 0.42),
    deskOccupiedTop: isDark
      ? mixHex(surfaceElevated, primary, 0.22)
      : mixHex(pureWhite, primary, 0.09),
    deskEdge: isDark ? mixHex(surfaceElevated, ink, 0.2) : mixHex(warmWood, ink, 0.18),
    deskLeg: isDark ? mixHex(coolSteel, ink, 0.28) : mixHex(coolSteel, pureWhite, 0.32),
    deskMat: isDark ? mixHex(darkSlate, primary, 0.18) : mixHex(coolSteel, surface, 0.62),
    monitorBody: isDark ? '#1a202c' : '#262f3d',
    monitorScreenIdle: isDark ? mixHex(darkSlate, primary, 0.14) : mixHex(coolSteel, primary, 0.18),
    monitorScreenActive: isDark ? mixHex(primary, cyan, 0.35) : mixHex(primary, cyan, 0.25),
    chairFrame: isDark ? '#2a3342' : '#4a5568',
    chairFabric: isDark ? mixHex(surfaceElevated, muted, 0.28) : mixHex(canvas, ink, 0.22),
    chairOccupiedFabric: isDark ? mixHex(primary, surface, 0.22) : mixHex(primary, pureWhite, 0.18),

    rackOuter: isDark ? '#334155' : '#2d3748',
    rackInner: isDark ? '#182030' : '#1b222e',
    rackRail: isDark ? '#64748b' : '#64748b',
    rackGlass: isDark ? mixHex(cyan, primary, 0.4) : mixHex(cyan, coolSteel, 0.5),
    rackHeader: isDark ? mixHex(coolSteel, primary, 0.45) : mixHex(coolSteel, primary, 0.28),
    serverChassis: isDark ? mixHex(coolSteel, primary, 0.38) : mixHex(coolSteel, primary, 0.2),
    switchChassis: isDark ? mixHex(coolSteel, teal, 0.42) : mixHex(coolSteel, teal, 0.28),
    deviceChassis: isDark ? mixHex(coolSteel, violet, 0.38) : mixHex(coolSteel, violet, 0.24),

    primary: `#${primary.getHexString()}`,
    primaryHover: `#${primaryHover.getHexString()}`,
    accentSecondary: `#${stopB.getHexString()}`,
    accentTertiary: `#${stopC.getHexString()}`,
    success: `#${success.getHexString()}`,
    warning: `#${warning.getHexString()}`,
    danger: `#${danger.getHexString()}`,

    selectionColor: `#${primary.getHexString()}`,
    hoverColor: `#${primaryHover.getHexString()}`,
    ghostValid: `#${primary.getHexString()}`,
    ghostInvalid: `#${danger.getHexString()}`,

    graphFloor: isDark ? mixHex(canvas, surface, 0.55) : mixHex(surface, canvas, 0.22),
    graphGrid: isDark ? mixHex(surface, primary, 0.24) : mixHex(canvas, ink, 0.13),
    graphNodeIdle: isDark ? mixHex(surfaceElevated, ink, 0.38) : mixHex(surface, ink, 0.36),
    graphNodeCore: isDark ? mixHex(primary, cyan, 0.35) : mixHex(primary, pureWhite, 0.15),
    graphNodeActive: `#${primary.getHexString()}`,
    graphEdgeIdle: isDark ? mixHex(muted, cyan, 0.35) : mixHex(muted, primary, 0.28),
    graphEdgeMuted: isDark ? mixHex(surface, muted, 0.25) : mixHex(canvas, muted, 0.28),
    graphEdgeActive: `#${primary.getHexString()}`,
    graphPulse: `#${stopB.getHexString()}`,

    ambientIntensity: isDark ? 0.78 : 0.65,
    keyLightIntensity: isDark ? 2.15 : 1.75,
    fillLightIntensity: isDark ? 0.95 : 0.72,
    rimLightIntensity: isDark ? 1.15 : 0.48,
    hemiSky: isDark ? mixHex(primary, pureWhite, 0.68) : '#f8fafc',
    hemiGround: isDark ? '#131c2e' : '#cbd5e1',
    shadowOpacity: isDark ? 0.42 : 0.26,
    envIntensity: isDark ? 1.05 : 0.85,
  }
}

/**
 * Reactively tracks Soha's dynamic theme store (light/dark mode, accent preset,
 * light/dark canvas color, gradient stops) and root CSS custom properties so all
 * 3D scenes immediately harmonize with live system theme changes.
 */
export function useSpaceTheme(): SpaceThemePalette {
  const themeMode = usePreferencesStore((s) => s.themeMode)
  const accentColor = usePreferencesStore((s) => s.accentColor)
  const lightCanvasColor = usePreferencesStore((s) => s.lightCanvasColor)
  const darkCanvasColor = usePreferencesStore((s) => s.darkCanvasColor)
  const overviewGradientStops = usePreferencesStore((s) => s.overviewGradientStops)
  const [domTick, setDomTick] = useState(0)

  useEffect(() => {
    const root = document.documentElement
    const observer = new MutationObserver(() => {
      setDomTick((n) => n + 1)
    })
    observer.observe(root, {
      attributes: true,
      attributeFilter: ['data-theme-mode', 'data-theme', 'style'],
    })
    return () => observer.disconnect()
  }, [])

  return useMemo(() => {
    void themeMode
    void accentColor
    void lightCanvasColor
    void darkCanvasColor
    void domTick
    return computePalette(document.documentElement, overviewGradientStops)
  }, [themeMode, accentColor, lightCanvasColor, darkCanvasColor, overviewGradientStops, domTick])
}
