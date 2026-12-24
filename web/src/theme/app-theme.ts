import { theme as antdTheme } from 'antd'
import type { ThemeConfig } from 'antd'

export type AppThemeId = 'soha'

export type ThemeMode = 'light' | 'dark' | 'system'
export type ResolvedThemeMode = 'light' | 'dark'
export type LightCanvasPreset = 'apple' | 'google' | 'anthropic' | 'mist'
export type DualRailStage = 'expanded' | 'rail-only'
export type SiderFloatingStyle =
  | 'split-pods'
  | 'dual-rail'
  | 'vision-glass'
  | 'ghost-rail'
  | 'frosted'
  | 'recessed-well'
  | 'obsidian'
export type Overview3DMorphology = 'auto' | 'monoliths' | 'decks' | 'polyhedron' | 'terrain'
export type DrawerPresentationMode = 'floating' | 'split-card'

export const DEFAULT_ACCENT_COLOR = '#1677ff'
export const DEFAULT_LIGHT_CANVAS_COLOR = '#f4f4f4'
export const DEFAULT_DARK_CANVAS_COLOR = '#000000'
export const DEFAULT_CORNER_RADIUS = 10

export interface ModeColorOverrides {
  surface?: string
  border?: string
  navActive?: string
  ink?: string
  text?: string
  muted?: string
  success?: string
  warning?: string
  danger?: string
  sky1?: string
  sky2?: string
  sky3?: string
}

export type ModeColorKey = keyof ModeColorOverrides

export interface ThemeColorOverrides {
  light: ModeColorOverrides
  dark: ModeColorOverrides
}

export const DEFAULT_THEME_COLOR_OVERRIDES: ThemeColorOverrides = {
  light: {},
  dark: {},
}

export function deriveCornerRadiusScale(rawRadius?: number) {
  const r = Math.max(4, Math.min(20, Math.round(rawRadius ?? DEFAULT_CORNER_RADIUS)))
  const xs = Math.max(3, Math.round(r * 0.55))
  const control = Math.max(4, Math.round(r * 0.8))
  const panel = r
  const large = Math.round(r * 1.15)
  const bezel = large + 3
  const headerIsland = r >= 18 ? 999 : large
  const button = r >= 18 ? 999 : control
  return { r, xs, control, panel, large, bezel, headerIsland, button }
}

function normalizeHexColor(input?: string, fallback: string = DEFAULT_ACCENT_COLOR): string {
  const value = (input || '').trim()
  if (/^#[0-9a-fA-F]{6}$/.test(value)) return value.toLowerCase()
  if (/^#[0-9a-fA-F]{3}$/.test(value)) {
    const [, r, g, b] = value
    return `#${r}${r}${g}${g}${b}${b}`.toLowerCase()
  }
  return fallback.toLowerCase()
}

function hexToRgbTuple(
  hex: string,
  fallback: string = DEFAULT_ACCENT_COLOR,
): [number, number, number] {
  const clean = normalizeHexColor(hex, fallback).slice(1)
  return [
    Number.parseInt(clean.slice(0, 2), 16),
    Number.parseInt(clean.slice(2, 4), 16),
    Number.parseInt(clean.slice(4, 6), 16),
  ]
}

function mixRgb(
  base: [number, number, number],
  target: [number, number, number],
  weight: number,
): string {
  const clamp = (n: number) => Math.max(0, Math.min(255, Math.round(n)))
  const r = clamp(base[0] * (1 - weight) + target[0] * weight)
  const g = clamp(base[1] * (1 - weight) + target[1] * weight)
  const b = clamp(base[2] * (1 - weight) + target[2] * weight)
  return `#${[r, g, b].map((c) => c.toString(16).padStart(2, '0')).join('')}`
}

export function deriveAccentTokens(accentHex: string | undefined, mode: ResolvedThemeMode) {
  const normalized = normalizeHexColor(accentHex)
  if (normalized === '#1677ff') {
    if (mode === 'dark') {
      return {
        primary: '#1668dc',
        primaryRgb: '22, 104, 220',
        primaryHover: '#3c89e8',
        primaryActive: '#1554ad',
        primaryLightDefault: '#112545',
        primaryLightHover: '#15325b',
        primaryLightActive: '#1d447d',
        buttonPrimary: '#1668dc',
        buttonHover: '#3c89e8',
        buttonActive: '#1554ad',
        buttonRgbString: '22, 104, 220',
        link: '#3c89e8',
        linkHover: '#65a9f3',
        navActiveBg: '#112545',
        navActiveHoverBg: '#15325b',
        navActiveInk: '#65a9f3',
        navActiveBorder: 'rgba(101, 169, 243, 0.28)',
      }
    }
    return {
      primary: '#1677ff',
      primaryRgb: '22, 119, 255',
      primaryHover: '#4096ff',
      primaryActive: '#0958d9',
      primaryLightDefault: '#e6f4ff',
      primaryLightHover: '#d9ecff',
      primaryLightActive: '#bae0ff',
      buttonPrimary: '#1677ff',
      buttonHover: '#4096ff',
      buttonActive: '#0958d9',
      buttonRgbString: '22, 119, 255',
      link: '#1677ff',
      linkHover: '#69b1ff',
      navActiveBg: '#e6f4ff',
      navActiveHoverBg: '#d9ecff',
      navActiveInk: '#1677ff',
      navActiveBorder: 'rgba(22, 119, 255, 0.22)',
    }
  }
  const effectiveHex =
    mode === 'dark' ? mixRgb(hexToRgbTuple(normalized), [255, 255, 255], 0.28) : normalized
  const rgb = hexToRgbTuple(effectiveHex)
  const rgbString = `${rgb[0]}, ${rgb[1]}, ${rgb[2]}`
  const buttonPrimary =
    mode === 'dark' ? mixRgb(hexToRgbTuple(normalized), [255, 255, 255], 0.12) : normalized
  const buttonRgb = hexToRgbTuple(buttonPrimary)
  const primaryHover =
    mode === 'dark' ? mixRgb(rgb, [255, 255, 255], 0.16) : mixRgb(rgb, [255, 255, 255], 0.14)
  const primaryLightDefault =
    mode === 'dark' ? `rgba(${rgbString}, 0.14)` : mixRgb(rgb, [255, 255, 255], 0.91)
  const primaryLightHover =
    mode === 'dark' ? `rgba(${rgbString}, 0.20)` : mixRgb(rgb, [255, 255, 255], 0.85)
  return {
    primary: effectiveHex,
    primaryRgb: rgbString,
    primaryHover,
    primaryActive: mixRgb(rgb, [0, 0, 0], 0.16),
    primaryLightDefault,
    primaryLightHover,
    primaryLightActive:
      mode === 'dark' ? `rgba(${rgbString}, 0.26)` : mixRgb(rgb, [255, 255, 255], 0.78),
    buttonPrimary,
    buttonHover: mixRgb(buttonRgb, [255, 255, 255], 0.13),
    buttonActive: mixRgb(buttonRgb, [0, 0, 0], 0.15),
    buttonRgbString: `${buttonRgb[0]}, ${buttonRgb[1]}, ${buttonRgb[2]}`,
    link: effectiveHex,
    linkHover: primaryHover,
    navActiveBg: primaryLightDefault,
    navActiveHoverBg: primaryLightHover,
    navActiveInk: effectiveHex,
    navActiveBorder: `rgba(${rgbString}, ${mode === 'dark' ? '0.28' : '0.22'})`,
  }
}

export interface ThemePalette {
  primaryRgb: string
  primary: string
  primaryHover: string
  primaryActive: string
  primaryLightDefault: string
  primaryLightHover: string
  primaryLightActive: string
  primaryDisabled: string
  colorSuccess: string
  colorWarning: string
  colorDanger: string
  colorInfo: string
  controlOutline: string
  colorBgBase: string
  colorBgLayout: string
  colorBgContainer: string
  colorBgElevated: string
  colorBgMuted: string
  colorBorder: string
  colorBorderSecondary: string
  colorFill: string
  colorFillSecondary: string
  colorFillTertiary: string
  colorFillQuaternary: string
  colorText: string
  colorTextHeading: string
  colorTextSecondary: string
  colorTextTertiary: string
  colorTextQuaternary: string
  link: string
  linkHover: string
  primaryShadow: string
  tipBg: string
  tipInk: string
  tipBorder: string
  navActiveBg: string
  navActiveHoverBg: string
  navActiveInk: string
  navActiveBorder: string
  colorCodeBg: string
  colorCodeText: string
  terminalBg: string
  terminalFg: string
  terminalCursor: string
  terminalBorder: string
  terminalMuted: string
  terminalRowDivider: string
  terminalOverlayBg: string
  colorPrimaryBg: string
  colorPrimaryBgHover: string
  colorPrimaryBorder: string
  colorPrimaryBorderHover: string
  boxShadow: string
  boxShadowSecondary: string
  accentBlue: string
  accentBlueRgb: string
  accentCyan: string
  accentCyanRgb: string
  accentViolet: string
  accentTeal: string
  accentTealRgb: string
  gradientPrimary: string
  gradientSubtle: string
  gradientPanel: string
  glassBg: string
  glassBgStrong: string
  glassBorder: string
  glassShadow: string
  workflowCanvasBg: string
  workflowCanvasGrid: string
  workflowCanvasGlow: string
  workflowNodeBg: string
  workflowNodeBorder: string
  workflowNodeSelectedBorder: string
  workflowNodeSelectedRing: string
  workflowEdgeDefault: string
  workflowEdgeSuccess: string
  workflowEdgeFailure: string
  workflowInspectorBg: string
  graphScope: string
  graphService: string
  graphSpan: string
  graphLog: string
  graphMetric: string
  graphHypothesis: string
  graphMuted: string
  graphRecommendation: string
  dataPanelBg: string
  dataPanelBorder: string
  dataRowHoverBg: string
  dataRowSelectedBg: string
  listItemActiveBg: string
  listItemActiveBorder: string
}

const PREFERENCES_STORAGE_KEY = 'soha-prefs'

export const DEFAULT_APP_THEME_ID: AppThemeId = 'soha'
export const DEFAULT_THEME_MODE: ThemeMode = 'light'

export const appThemeOptions: Array<{ id: AppThemeId; label: string }> = [
  { id: 'soha', label: 'Soha' },
]

export const themeModeOptions: Array<{ value: ThemeMode; label: string }> = [
  { value: 'light', label: '浅色' },
  { value: 'dark', label: '深色' },
  { value: 'system', label: '跟随系统' },
]

const APP_FONT_FAMILY =
  "Geist, -apple-system, BlinkMacSystemFont, 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans SC', sans-serif"
const APP_SERIF_FONT_FAMILY = "'Songti SC', 'STSong', 'Noto Serif SC', Georgia, serif"
const APP_MONO_FONT_FAMILY =
  "'Geist Mono', 'JetBrains Mono', ui-monospace, 'SFMono-Regular', Menlo, Monaco, Consolas, 'Liberation Mono', monospace"
const APP_FONT_SIZE = 14
const APP_LINE_HEIGHT_PX = 22
const APP_LINE_HEIGHT = APP_LINE_HEIGHT_PX / APP_FONT_SIZE
const APP_SUPPORTING_FONT_SIZE = 12
const APP_SUPPORTING_LINE_HEIGHT_PX = 18
const APP_CONTROL_FONT_SIZE = 13
const APP_SECTION_FONT_SIZE = 16
const APP_SECTION_LINE_HEIGHT_PX = 24
const APP_METRIC_FONT_SIZE = 34
const APP_SUMMARY_FONT_SIZE = 22
const APP_CARD_PADDING = 20
// Shared by the overview canvas and its CSS slot; not a global chart size.
export const OVERVIEW_COMPACT_CHART_SIZE = 64
const APP_CONTROL_HEIGHT = 32
// The app sidebar is compact; other menus retain the component's standard height.
const APP_SIDEBAR_ITEM_HEIGHT = 31
const GLASS_BLUR = '20px'

const THEME_PALETTES: Record<ResolvedThemeMode, ThemePalette> = {
  light: {
    primaryRgb: '15, 106, 92',
    primary: '#0f6a5c',
    primaryHover: '#14806f',
    primaryActive: '#0b5247',
    primaryLightDefault: '#e2f3ef',
    primaryLightHover: '#cdebe4',
    primaryLightActive: '#bce3da',
    primaryDisabled: '#9dc2bb',
    colorSuccess: '#16805a',
    colorWarning: '#b4690e',
    colorDanger: '#cf222e',
    colorInfo: '#1677ff',
    controlOutline: 'rgba(22, 119, 255, 0.16)',
    colorBgBase: '#f4f4f4',
    colorBgLayout: '#f4f4f4',
    colorBgContainer: '#ffffff',
    colorBgElevated: '#ffffff',
    colorBgMuted: '#fafafa',
    colorBorder: '#e5e5e5',
    colorBorderSecondary: '#eaeaea',
    colorFill: '#d4d4d8',
    colorFillSecondary: '#e4e4e7',
    colorFillTertiary: '#f4f4f5',
    colorFillQuaternary: '#fafafa',
    colorText: '#444444',
    colorTextHeading: '#000000',
    colorTextSecondary: '#666666',
    colorTextTertiary: '#76767d',
    colorTextQuaternary: '#9a9aa1',
    link: '#1677ff',
    linkHover: '#69b1ff',
    primaryShadow: '0 2px 0 rgba(5, 145, 255, 0.12)',
    tipBg: '#171717',
    tipInk: '#ffffff',
    tipBorder: 'transparent',
    navActiveBg: '#e6f4ff',
    navActiveHoverBg: '#d9ecff',
    navActiveInk: '#1677ff',
    navActiveBorder: 'rgba(22, 119, 255, 0.22)',
    colorCodeBg: '#0f171e',
    colorCodeText: '#f1f5f9',
    terminalBg: '#0c1218',
    terminalFg: '#e2e8f0',
    terminalCursor: '#2dd4bf',
    terminalBorder: 'rgba(15, 35, 42, 0.14)',
    terminalMuted: 'rgba(148, 163, 184, 0.88)',
    terminalRowDivider: 'rgba(255, 255, 255, 0.06)',
    terminalOverlayBg: 'rgba(12, 18, 24, 0.92)',
    colorPrimaryBg: '#e2f3ef',
    colorPrimaryBgHover: '#cdebe4',
    colorPrimaryBorder: 'rgba(15, 106, 92, 0.24)',
    colorPrimaryBorderHover: 'rgba(15, 106, 92, 0.42)',
    boxShadow: '0 24px 60px -18px rgba(15, 20, 28, 0.075), 0 4px 16px -4px rgba(15, 20, 28, 0.03)',
    boxShadowSecondary:
      '0 18px 42px -12px rgba(15, 20, 28, 0.09), 0 2px 8px -2px rgba(15, 20, 28, 0.035)',
    accentBlue: '#0f6a5c',
    accentBlueRgb: '15, 106, 92',
    accentCyan: '#0d8a78',
    accentCyanRgb: '13, 138, 120',
    accentViolet: '#0284c7',
    accentTeal: '#14806f',
    accentTealRgb: '20, 128, 111',
    gradientPrimary: 'linear-gradient(150deg, #127868 0%, #0b4f45 100%)',
    gradientSubtle:
      'linear-gradient(135deg, rgba(15, 106, 92, 0.05) 0%, rgba(235, 237, 240, 0.7) 100%)',
    gradientPanel: 'linear-gradient(180deg, #ffffff 0%, #fafafa 100%)',
    glassBg: 'rgba(255, 255, 255, 0.84)',
    glassBgStrong: 'rgba(255, 255, 255, 0.94)',
    glassBorder: 'rgba(29, 29, 31, 0.08)',
    glassShadow: '0 18px 42px -14px rgba(15, 20, 28, 0.08), 0 2px 8px -2px rgba(15, 20, 28, 0.03)',
    workflowCanvasBg: 'linear-gradient(180deg, #f8f8fa 0%, #ebedf0 100%)',
    workflowCanvasGrid: 'rgba(29, 29, 31, 0.06)',
    workflowCanvasGlow:
      'radial-gradient(circle at top left, rgba(15, 106, 92, 0.08), transparent 40%)',
    workflowNodeBg: 'rgba(255, 255, 255, 0.96)',
    workflowNodeBorder: 'rgba(29, 29, 31, 0.10)',
    workflowNodeSelectedBorder: '#0f6a5c',
    workflowNodeSelectedRing: 'rgba(15, 106, 92, 0.16)',
    workflowEdgeDefault: '#9a9aa1',
    workflowEdgeSuccess: '#128064',
    workflowEdgeFailure: '#c94f38',
    workflowInspectorBg: 'rgba(250, 250, 252, 0.94)',
    graphScope: '#0f6a5c',
    graphService: '#0d8a78',
    graphSpan: '#76767d',
    graphLog: '#b8741a',
    graphMetric: '#14806f',
    graphHypothesis: '#c94f38',
    graphMuted: '#76767d',
    graphRecommendation: '#0f6a5c',
    dataPanelBg: '#ffffff',
    dataPanelBorder: '#dfe2e7',
    dataRowHoverBg: 'rgba(15, 106, 92, 0.038)',
    dataRowSelectedBg: '#eaf6f3',
    listItemActiveBg: '#0f6a5c',
    listItemActiveBorder: 'rgba(15, 106, 92, 0.25)',
  },
  dark: {
    primaryRgb: '45, 212, 191',
    primary: '#14b8a6',
    primaryHover: '#2dd4bf',
    primaryActive: '#0d9488',
    primaryLightDefault: 'rgba(45, 212, 191, 0.12)',
    primaryLightHover: 'rgba(45, 212, 191, 0.18)',
    primaryLightActive: 'rgba(45, 212, 191, 0.24)',
    primaryDisabled: 'rgba(100, 116, 139, 0.34)',
    colorSuccess: '#61d6a5',
    colorWarning: '#ffc062',
    colorDanger: '#ff7b83',
    colorInfo: '#1668dc',
    controlOutline: 'rgba(60, 137, 232, 0.24)',
    colorBgBase: '#000000',
    colorBgLayout: '#000000',
    colorBgContainer: '#0a0a0a',
    colorBgElevated: '#0a0a0a',
    colorBgMuted: '#161616',
    colorBorder: '#2e2e2e',
    colorBorderSecondary: '#222222',
    colorFill: '#333d4f',
    colorFillSecondary: '#252d3b',
    colorFillTertiary: '#1a202b',
    colorFillQuaternary: '#161616',
    colorText: '#c2cad5',
    colorTextHeading: '#ededed',
    colorTextSecondary: '#a0a9b6',
    colorTextTertiary: '#7c8594',
    colorTextQuaternary: '#5c6472',
    link: '#3c89e8',
    linkHover: '#65a9f3',
    primaryShadow: '0 2px 0 rgba(0, 40, 100, 0.28)',
    tipBg: '#1f1f1f',
    tipInk: '#ededed',
    tipBorder: '#2e2e2e',
    navActiveBg: '#112545',
    navActiveHoverBg: '#15325b',
    navActiveInk: '#65a9f3',
    navActiveBorder: 'rgba(101, 169, 243, 0.28)',
    colorCodeBg: '#080a0e',
    colorCodeText: '#f1f5f9',
    terminalBg: '#080a0e',
    terminalFg: '#e2e8f0',
    terminalCursor: '#2dd4bf',
    terminalBorder: 'rgba(148, 163, 184, 0.14)',
    terminalMuted: 'rgba(148, 163, 184, 0.85)',
    terminalRowDivider: 'rgba(255, 255, 255, 0.06)',
    terminalOverlayBg: 'rgba(8, 10, 14, 0.92)',
    colorPrimaryBg: 'rgba(45, 212, 191, 0.11)',
    colorPrimaryBgHover: 'rgba(45, 212, 191, 0.17)',
    colorPrimaryBorder: 'rgba(45, 212, 191, 0.28)',
    colorPrimaryBorderHover: 'rgba(45, 212, 191, 0.44)',
    boxShadow: '0 18px 42px -12px rgba(0, 0, 0, 0.62)',
    boxShadowSecondary: '0 24px 56px -14px rgba(0, 0, 0, 0.72), 0 2px 8px rgba(0, 0, 0, 0.45)',
    accentBlue: '#f1f5f9',
    accentBlueRgb: '241, 245, 249',
    accentCyan: '#2dd4bf',
    accentCyanRgb: '45, 212, 191',
    accentViolet: '#38bdf8',
    accentTeal: '#14b8a6',
    accentTealRgb: '20, 184, 166',
    gradientPrimary: 'linear-gradient(150deg, #115e59 0%, #0f3d3e 100%)',
    gradientSubtle:
      'linear-gradient(135deg, rgba(45, 212, 191, 0.08) 0%, rgba(18, 22, 29, 0.7) 100%)',
    gradientPanel: 'linear-gradient(180deg, #161b24 0%, #12161d 100%)',
    glassBg: 'rgba(18, 22, 29, 0.84)',
    glassBgStrong: 'rgba(24, 29, 38, 0.94)',
    glassBorder: 'rgba(148, 163, 184, 0.12)',
    glassShadow: '0 24px 56px -12px rgba(0, 0, 0, 0.72)',
    workflowCanvasBg: 'linear-gradient(180deg, #0b0e13 0%, #12161d 100%)',
    workflowCanvasGrid: 'rgba(148, 163, 184, 0.07)',
    workflowCanvasGlow:
      'radial-gradient(circle at top left, rgba(45, 212, 191, 0.10), transparent 40%)',
    workflowNodeBg: 'rgba(24, 29, 38, 0.94)',
    workflowNodeBorder: 'rgba(148, 163, 184, 0.14)',
    workflowNodeSelectedBorder: '#2dd4bf',
    workflowNodeSelectedRing: 'rgba(45, 212, 191, 0.22)',
    workflowEdgeDefault: '#475569',
    workflowEdgeSuccess: '#34d399',
    workflowEdgeFailure: '#f87171',
    workflowInspectorBg: 'rgba(24, 29, 38, 0.94)',
    graphScope: '#f1f5f9',
    graphService: '#2dd4bf',
    graphSpan: '#94a3b8',
    graphLog: '#fbbf24',
    graphMetric: '#34d399',
    graphHypothesis: '#f87171',
    graphMuted: '#64748b',
    graphRecommendation: '#2dd4bf',
    dataPanelBg: '#12161d',
    dataPanelBorder: '#222936',
    dataRowHoverBg: 'rgba(45, 212, 191, 0.05)',
    dataRowSelectedBg: 'rgba(45, 212, 191, 0.11)',
    listItemActiveBg: '#115e59',
    listItemActiveBorder: 'rgba(45, 212, 191, 0.28)',
  },
}

export function resolveThemeMode(themeMode: ThemeMode): ResolvedThemeMode {
  if (themeMode !== 'system') return themeMode
  if (typeof window === 'undefined') return 'light'
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

export function deriveCanvasTokens(canvasHex: string | undefined, mode: ResolvedThemeMode) {
  const fallback = mode === 'dark' ? DEFAULT_DARK_CANVAS_COLOR : DEFAULT_LIGHT_CANVAS_COLOR
  const bg = normalizeHexColor(canvasHex, fallback)
  const rgb = hexToRgbTuple(bg, fallback)
  if (mode === 'dark') {
    const isDefault = bg === DEFAULT_DARK_CANVAS_COLOR
    const container = isDefault ? '#0a0a0a' : mixRgb(rgb, [226, 232, 240], 0.036)
    const elevated = isDefault ? '#0a0a0a' : mixRgb(rgb, [226, 232, 240], 0.068)
    const muted = isDefault ? '#161616' : mixRgb(rgb, [226, 232, 240], 0.018)
    const border = isDefault ? '#2e2e2e' : mixRgb(rgb, [148, 163, 184], 0.14)
    const borderSecondary = isDefault ? '#222222' : mixRgb(rgb, [148, 163, 184], 0.095)
    const containerRgb = hexToRgbTuple(container, '#0a0a0a')
    const elevatedRgb = hexToRgbTuple(elevated, '#0a0a0a')
    return {
      colorBgBase: bg,
      colorBgLayout: bg,
      colorBgContainer: container,
      colorBgElevated: elevated,
      colorBgMuted: muted,
      colorBorder: border,
      colorBorderSecondary: borderSecondary,
      bgOat: isDefault ? '#161616' : mixRgb(rgb, [226, 232, 240], 0.052),
      bgSurfaceSoft: isDefault ? '#161616' : mixRgb(rgb, [226, 232, 240], 0.044),
      glassBg: `rgba(${containerRgb[0]}, ${containerRgb[1]}, ${containerRgb[2]}, 0.94)`,
      glassBgStrong: `rgba(${elevatedRgb[0]}, ${elevatedRgb[1]}, ${elevatedRgb[2]}, 0.98)`,
      dataPanelBg: container,
      dataPanelBorder: border,
    }
  }
  const isDefaultLight = bg === DEFAULT_LIGHT_CANVAS_COLOR
  const muted = isDefaultLight ? '#fafafa' : mixRgb(rgb, [15, 23, 42], 0.042)
  const border = isDefaultLight ? '#e5e5e5' : mixRgb(rgb, [15, 23, 42], 0.092)
  const borderSecondary = isDefaultLight ? '#eaeaea' : mixRgb(rgb, [15, 23, 42], 0.056)
  return {
    colorBgBase: bg,
    colorBgLayout: bg,
    colorBgContainer: '#ffffff',
    colorBgElevated: '#ffffff',
    colorBgMuted: muted,
    colorBorder: border,
    colorBorderSecondary: borderSecondary,
    bgOat: isDefaultLight ? '#fafafa' : mixRgb(rgb, [15, 23, 42], 0.064),
    bgSurfaceSoft: '#fafafa',
    glassBg: 'rgba(255, 255, 255, 0.96)',
    glassBgStrong: '#ffffff',
    dataPanelBg: '#ffffff',
    dataPanelBorder: border,
  }
}

export function resolveDefaultSkyStops(
  resolvedMode: ResolvedThemeMode,
  accentColor?: string,
): [string, string, string] {
  const accent = deriveAccentTokens(accentColor, resolvedMode)
  if (normalizeHexColor(accentColor) === DEFAULT_ACCENT_COLOR) {
    return resolvedMode === 'dark'
      ? ['#1668dc', '#3c89e8', '#22d3ee']
      : ['#1677ff', '#4096ff', '#38bdf8']
  }
  return [
    accent.primary,
    accent.primaryHover,
    mixRgb(hexToRgbTuple(accent.primary), [255, 255, 255], resolvedMode === 'dark' ? 0.36 : 0.42),
  ]
}

export function getThemePalette(
  themeMode: ThemeMode | ResolvedThemeMode,
  accentColor?: string,
  canvasColor?: string,
  overrides?: ModeColorOverrides,
): ThemePalette {
  const resolvedMode = themeMode === 'system' ? resolveThemeMode(themeMode) : themeMode
  const base = THEME_PALETTES[resolvedMode]
  const accent = deriveAccentTokens(accentColor, resolvedMode)
  const canvas = deriveCanvasTokens(canvasColor, resolvedMode)
  const isDark = resolvedMode === 'dark'

  let colorBgContainer = canvas.colorBgContainer
  let colorBgElevated = canvas.colorBgElevated
  let colorBgMuted = canvas.colorBgMuted
  let dataPanelBg = canvas.dataPanelBg
  let glassBg = canvas.glassBg
  let glassBgStrong = canvas.glassBgStrong

  if (overrides?.surface) {
    const surfaceHex = normalizeHexColor(overrides.surface, colorBgContainer)
    const sRgb = hexToRgbTuple(surfaceHex, colorBgContainer)
    colorBgContainer = surfaceHex
    colorBgElevated = surfaceHex
    dataPanelBg = surfaceHex
    glassBgStrong = surfaceHex
    glassBg = `rgba(${sRgb[0]}, ${sRgb[1]}, ${sRgb[2]}, ${isDark ? '0.94' : '0.96'})`
    colorBgMuted = isDark ? mixRgb(sRgb, [255, 255, 255], 0.06) : mixRgb(sRgb, [15, 23, 42], 0.03)
  }

  const surfaceRgb = hexToRgbTuple(colorBgContainer)
  let colorBorder = canvas.colorBorder
  let colorBorderSecondary = canvas.colorBorderSecondary
  let dataPanelBorder = canvas.dataPanelBorder
  if (overrides?.border) {
    const borderHex = normalizeHexColor(overrides.border, colorBorder)
    const bRgb = hexToRgbTuple(borderHex, colorBorder)
    colorBorder = borderHex
    dataPanelBorder = borderHex
    colorBorderSecondary = mixRgb(bRgb, surfaceRgb, 0.38)
  }

  let navActiveBg = accent.navActiveBg
  let navActiveHoverBg = accent.navActiveHoverBg
  let navActiveInk = accent.navActiveInk
  let navActiveBorder = accent.navActiveBorder
  if (overrides?.navActive) {
    const navHex = normalizeHexColor(overrides.navActive, navActiveInk)
    const nRgb = hexToRgbTuple(navHex, navActiveInk)
    const nRgbStr = `${nRgb[0]}, ${nRgb[1]}, ${nRgb[2]}`
    navActiveBg = isDark ? `rgba(${nRgbStr}, 0.24)` : mixRgb(nRgb, [255, 255, 255], 0.9)
    navActiveHoverBg = isDark ? `rgba(${nRgbStr}, 0.32)` : mixRgb(nRgb, [255, 255, 255], 0.84)
    navActiveInk = isDark ? mixRgb(nRgb, [255, 255, 255], 0.34) : navHex
    navActiveBorder = `rgba(${nRgbStr}, ${isDark ? '0.36' : '0.26'})`
  }

  const colorTextHeading = overrides?.ink
    ? normalizeHexColor(overrides.ink, base.colorTextHeading)
    : base.colorTextHeading
  const colorText = overrides?.text
    ? normalizeHexColor(overrides.text, base.colorText)
    : base.colorText
  const colorTextSecondary = overrides?.muted
    ? normalizeHexColor(overrides.muted, base.colorTextSecondary)
    : base.colorTextSecondary
  const colorTextTertiary = overrides?.muted
    ? mixRgb(hexToRgbTuple(colorTextSecondary, base.colorTextSecondary), surfaceRgb, 0.22)
    : base.colorTextTertiary

  const colorSuccess = overrides?.success
    ? normalizeHexColor(overrides.success, base.colorSuccess)
    : base.colorSuccess
  const colorWarning = overrides?.warning
    ? normalizeHexColor(overrides.warning, base.colorWarning)
    : base.colorWarning
  const colorDanger = overrides?.danger
    ? normalizeHexColor(overrides.danger, base.colorDanger)
    : base.colorDanger

  return {
    ...base,
    colorBgBase: canvas.colorBgBase,
    colorBgLayout: canvas.colorBgLayout,
    colorBgContainer,
    colorBgElevated,
    colorBgMuted,
    colorBorder,
    colorBorderSecondary,
    glassBg,
    glassBgStrong,
    dataPanelBg,
    dataPanelBorder,
    colorTextHeading,
    colorText,
    colorTextSecondary,
    colorTextTertiary,
    colorSuccess,
    colorWarning,
    colorDanger,
    primary: accent.primary,
    primaryRgb: accent.primaryRgb,
    primaryHover: accent.primaryHover,
    primaryActive: accent.primaryActive,
    primaryLightDefault: accent.primaryLightDefault,
    primaryLightHover: accent.primaryLightHover,
    primaryLightActive: accent.primaryLightActive,
    controlOutline: `rgba(${accent.primaryRgb}, 0.20)`,
    colorInfo: accent.primary,
    colorPrimaryBg: accent.primaryLightDefault,
    colorPrimaryBgHover: accent.primaryLightHover,
    colorPrimaryBorder: `rgba(${accent.primaryRgb}, 0.26)`,
    colorPrimaryBorderHover: `rgba(${accent.primaryRgb}, 0.44)`,
    accentBlue: resolvedMode === 'dark' ? colorText : accent.primary,
    accentBlueRgb: resolvedMode === 'dark' ? '241, 245, 249' : accent.primaryRgb,
    accentCyan: accent.primary,
    accentCyanRgb: accent.primaryRgb,
    listItemActiveBg: accent.buttonPrimary,
    listItemActiveBorder: `rgba(${accent.primaryRgb}, 0.28)`,
    dataRowHoverBg:
      resolvedMode === 'dark'
        ? `rgba(${accent.primaryRgb}, 0.055)`
        : `rgba(${accent.primaryRgb}, 0.036)`,
    dataRowSelectedBg: accent.primaryLightDefault,
    link: accent.link,
    linkHover: accent.linkHover,
    navActiveBg,
    navActiveHoverBg,
    navActiveInk,
    navActiveBorder,
  }
}

export function readThemeCssVariable(name: string, fallback: string): string {
  if (typeof window === 'undefined') return fallback
  const value = window.getComputedStyle(document.documentElement).getPropertyValue(name).trim()
  return value || fallback
}

const THEME_CSS_VAR_COLOR_PATTERN = /^var\((--[^),]+)(?:,\s*(.+))?\)$/

export function resolveThemeColorReference(value: string, fallback?: string): string {
  const match = value.match(THEME_CSS_VAR_COLOR_PATTERN)
  if (!match) return value
  const [, variableName, inlineFallback] = match
  const resolved = readThemeCssVariable(variableName, inlineFallback?.trim() || fallback || value)
  if (THEME_CSS_VAR_COLOR_PATTERN.test(resolved) && resolved !== value) {
    return resolveThemeColorReference(resolved, fallback)
  }
  return resolved
}

export function readTerminalThemeColors() {
  const mode =
    typeof document !== 'undefined' && document.documentElement.dataset.themeMode === 'dark'
      ? 'dark'
      : 'light'
  const palette = getThemePalette(mode)

  return {
    background: readThemeCssVariable('--soha-terminal-bg', palette.terminalBg),
    foreground: readThemeCssVariable('--soha-terminal-fg', palette.terminalFg),
    cursor: readThemeCssVariable('--soha-terminal-cursor', palette.terminalCursor),
  }
}

function deriveSemanticAntdTokens(hex: string, resolvedMode: ResolvedThemeMode) {
  const rgb = hexToRgbTuple(hex)
  const rgbStr = `${rgb[0]}, ${rgb[1]}, ${rgb[2]}`
  const isDark = resolvedMode === 'dark'
  const hover = isDark ? mixRgb(rgb, [255, 255, 255], 0.18) : mixRgb(rgb, [255, 255, 255], 0.14)
  const active = isDark ? mixRgb(rgb, [0, 0, 0], 0.12) : mixRgb(rgb, [0, 0, 0], 0.16)
  return {
    bg: isDark ? `rgba(${rgbStr}, 0.16)` : mixRgb(rgb, [255, 255, 255], 0.92),
    bgHover: isDark ? `rgba(${rgbStr}, 0.24)` : mixRgb(rgb, [255, 255, 255], 0.84),
    border: isDark ? `rgba(${rgbStr}, 0.32)` : mixRgb(rgb, [255, 255, 255], 0.68),
    borderHover: isDark ? `rgba(${rgbStr}, 0.42)` : mixRgb(rgb, [255, 255, 255], 0.5),
    hover,
    active,
    text: normalizeHexColor(hex),
    textHover: hover,
    textActive: active,
  }
}

export function getAntdTheme(
  themeMode: ThemeMode | ResolvedThemeMode,
  accentColor?: string,
  canvasColor?: string,
  cornerRadius?: number,
  overrides?: ModeColorOverrides,
): ThemeConfig {
  const resolvedMode = themeMode === 'system' ? resolveThemeMode(themeMode) : themeMode
  const palette = getThemePalette(resolvedMode, accentColor, canvasColor, overrides)
  const accent = deriveAccentTokens(accentColor, resolvedMode)
  const radiusScale = deriveCornerRadiusScale(cornerRadius)
  const customSuccess = overrides?.success
    ? deriveSemanticAntdTokens(palette.colorSuccess, resolvedMode)
    : undefined
  const customWarning = overrides?.warning
    ? deriveSemanticAntdTokens(palette.colorWarning, resolvedMode)
    : undefined
  const customDanger = overrides?.danger
    ? deriveSemanticAntdTokens(palette.colorDanger, resolvedMode)
    : undefined

  return {
    algorithm: resolvedMode === 'dark' ? antdTheme.darkAlgorithm : antdTheme.defaultAlgorithm,
    token: {
      motion: !prefersReducedMotion(),
      colorPrimary: palette.primary,
      colorSuccess: palette.colorSuccess,
      colorWarning: palette.colorWarning,
      colorError: palette.colorDanger,
      colorInfo: palette.colorInfo,
      colorLink: palette.link,
      colorLinkHover: palette.linkHover,
      colorLinkActive: palette.primaryActive,
      colorTextBase: palette.colorText,
      colorText: palette.colorText,
      colorTextHeading: palette.colorTextHeading,
      colorTextSecondary: palette.colorTextSecondary,
      colorTextTertiary: palette.colorTextTertiary,
      colorTextQuaternary: palette.colorTextQuaternary,
      colorTextDisabled: palette.colorTextQuaternary,
      colorTextLightSolid: palette.tipInk,
      colorBgBase: palette.colorBgBase,
      colorBgContainer: palette.colorBgContainer,
      colorBgElevated: palette.colorBgElevated,
      colorBgLayout: palette.colorBgLayout,
      colorBgSpotlight: palette.tipBg,
      colorBgMask: resolvedMode === 'dark' ? 'rgba(7, 17, 31, 0.72)' : 'rgba(15, 23, 42, 0.42)',
      colorPrimaryBg: palette.colorPrimaryBg,
      colorPrimaryBgHover: palette.colorPrimaryBgHover,
      colorPrimaryBorder: palette.colorPrimaryBorder,
      colorPrimaryBorderHover: palette.colorPrimaryBorderHover,
      colorPrimaryHover: palette.primaryHover,
      colorPrimaryActive: palette.primaryActive,
      colorPrimaryText: palette.primary,
      colorPrimaryTextHover: palette.primaryHover,
      colorPrimaryTextActive: palette.primaryActive,
      colorSuccessBg:
        customSuccess?.bg ?? (resolvedMode === 'dark' ? 'rgba(74, 222, 128, 0.16)' : '#f0fdf4'),
      colorSuccessBgHover:
        customSuccess?.bgHover ??
        (resolvedMode === 'dark' ? 'rgba(74, 222, 128, 0.24)' : '#dcfce7'),
      colorSuccessBorder:
        customSuccess?.border ?? (resolvedMode === 'dark' ? 'rgba(74, 222, 128, 0.32)' : '#bbf7d0'),
      colorSuccessBorderHover:
        customSuccess?.borderHover ??
        (resolvedMode === 'dark' ? 'rgba(74, 222, 128, 0.42)' : '#86efac'),
      colorSuccessHover: customSuccess?.hover ?? (resolvedMode === 'dark' ? '#86efac' : '#16a34a'),
      colorSuccessActive:
        customSuccess?.active ?? (resolvedMode === 'dark' ? '#4ade80' : '#15803d'),
      colorSuccessText: customSuccess?.text ?? (resolvedMode === 'dark' ? '#86efac' : '#16a34a'),
      colorSuccessTextHover:
        customSuccess?.textHover ?? (resolvedMode === 'dark' ? '#86efac' : '#16a34a'),
      colorSuccessTextActive:
        customSuccess?.textActive ?? (resolvedMode === 'dark' ? '#4ade80' : '#15803d'),
      colorWarningBg:
        customWarning?.bg ?? (resolvedMode === 'dark' ? 'rgba(251, 146, 60, 0.16)' : '#fff7ed'),
      colorWarningBgHover:
        customWarning?.bgHover ??
        (resolvedMode === 'dark' ? 'rgba(251, 146, 60, 0.24)' : '#fed7aa'),
      colorWarningBorder:
        customWarning?.border ?? (resolvedMode === 'dark' ? 'rgba(251, 146, 60, 0.32)' : '#fdba74'),
      colorWarningBorderHover:
        customWarning?.borderHover ??
        (resolvedMode === 'dark' ? 'rgba(251, 146, 60, 0.42)' : '#fb923c'),
      colorWarningHover: customWarning?.hover ?? (resolvedMode === 'dark' ? '#fdba74' : '#ea580c'),
      colorWarningActive:
        customWarning?.active ?? (resolvedMode === 'dark' ? '#fb923c' : '#c2410c'),
      colorWarningText: customWarning?.text ?? (resolvedMode === 'dark' ? '#fdba74' : '#ea580c'),
      colorWarningTextHover:
        customWarning?.textHover ?? (resolvedMode === 'dark' ? '#fdba74' : '#ea580c'),
      colorWarningTextActive:
        customWarning?.textActive ?? (resolvedMode === 'dark' ? '#fb923c' : '#c2410c'),
      colorErrorBg:
        customDanger?.bg ?? (resolvedMode === 'dark' ? 'rgba(248, 113, 113, 0.16)' : '#fef2f2'),
      colorErrorBgHover:
        customDanger?.bgHover ??
        (resolvedMode === 'dark' ? 'rgba(248, 113, 113, 0.24)' : '#fecaca'),
      colorErrorBorder:
        customDanger?.border ?? (resolvedMode === 'dark' ? 'rgba(248, 113, 113, 0.32)' : '#fca5a5'),
      colorErrorBorderHover:
        customDanger?.borderHover ??
        (resolvedMode === 'dark' ? 'rgba(248, 113, 113, 0.42)' : '#f87171'),
      colorErrorHover: customDanger?.hover ?? (resolvedMode === 'dark' ? '#fca5a5' : '#dc2626'),
      colorErrorActive: customDanger?.active ?? (resolvedMode === 'dark' ? '#f87171' : '#b91c1c'),
      colorErrorText: customDanger?.text ?? (resolvedMode === 'dark' ? '#fca5a5' : '#dc2626'),
      colorErrorTextHover:
        customDanger?.textHover ?? (resolvedMode === 'dark' ? '#fca5a5' : '#dc2626'),
      colorErrorTextActive:
        customDanger?.textActive ?? (resolvedMode === 'dark' ? '#f87171' : '#b91c1c'),
      colorInfoBg: palette.colorPrimaryBg,
      colorInfoBgHover: palette.colorPrimaryBgHover,
      colorInfoBorder: palette.colorPrimaryBorder,
      colorInfoBorderHover: palette.colorPrimaryBorderHover,
      colorInfoHover: palette.primaryHover,
      colorInfoActive: palette.primaryActive,
      colorInfoText: palette.primary,
      colorInfoTextHover: palette.primaryHover,
      colorInfoTextActive: palette.primaryActive,
      colorFill: palette.colorFill,
      colorFillSecondary: palette.colorFillSecondary,
      colorFillTertiary: palette.colorFillTertiary,
      colorFillQuaternary: palette.colorFillQuaternary,
      colorBorder: palette.colorBorder,
      colorBorderSecondary: palette.colorBorderSecondary,
      colorBgTextHover: palette.colorFillQuaternary,
      colorBgTextActive: palette.colorPrimaryBg,
      controlItemBgHover: palette.colorFillQuaternary,
      controlItemBgActive: palette.colorPrimaryBg,
      controlItemBgActiveHover: palette.colorPrimaryBgHover,
      controlOutline: palette.controlOutline,
      controlHeight: APP_CONTROL_HEIGHT,
      fontFamily: APP_FONT_FAMILY,
      fontSize: APP_FONT_SIZE,
      fontSizeSM: APP_SUPPORTING_FONT_SIZE,
      fontSizeLG: APP_SECTION_FONT_SIZE,
      fontSizeXL: 20,
      fontSizeHeading1: 30,
      fontSizeHeading2: 24,
      fontSizeHeading3: 20,
      fontSizeHeading4: 16,
      fontSizeHeading5: 14,
      lineHeight: APP_LINE_HEIGHT,
      lineHeightSM: APP_SUPPORTING_LINE_HEIGHT_PX / APP_SUPPORTING_FONT_SIZE,
      lineHeightLG: APP_SECTION_LINE_HEIGHT_PX / APP_SECTION_FONT_SIZE,
      lineHeightHeading1: 38 / 30,
      lineHeightHeading2: 32 / 24,
      lineHeightHeading3: 28 / 20,
      lineHeightHeading4: 24 / 16,
      lineHeightHeading5: 22 / 14,
      borderRadius: radiusScale.panel,
      borderRadiusXS: radiusScale.xs,
      borderRadiusSM: radiusScale.control,
      borderRadiusLG: radiusScale.large,
      padding: 16,
      paddingSM: 12,
      paddingLG: 24,
      margin: 16,
      marginSM: 12,
      marginLG: 24,
      boxShadow: palette.boxShadow,
      boxShadowSecondary: palette.boxShadowSecondary,
    },
    components: {
      // Tag uses semantic base colors as text; scope readable foregrounds to this component.
      Tag:
        resolvedMode === 'light'
          ? {
              colorSuccess: '#15803d',
              colorWarning: '#c2410c',
              green7: '#237804',
              gold7: '#874d00',
            }
          : {},
      Tooltip: {
        colorBgSpotlight: palette.tipBg,
        colorTextLightSolid: palette.tipInk,
        fontSize: APP_SUPPORTING_FONT_SIZE,
        lineHeight: APP_SUPPORTING_LINE_HEIGHT_PX / APP_SUPPORTING_FONT_SIZE,
        controlHeight: 28,
        paddingSM: 8,
        paddingXS: 8,
      },
      Breadcrumb: {
        fontSize: APP_SUPPORTING_FONT_SIZE,
        lineHeight: 20 / APP_SUPPORTING_FONT_SIZE,
      },
      Layout: {
        bodyBg: palette.colorBgLayout,
        headerBg: palette.colorBgContainer,
        headerColor: palette.colorText,
        lightSiderBg: palette.colorBgContainer,
        siderBg: palette.colorBgContainer,
        triggerBg: palette.colorBgContainer,
        triggerColor: palette.colorTextSecondary,
        lightTriggerBg: palette.colorBgContainer,
        lightTriggerColor: palette.colorTextSecondary,
      },
      Menu: {
        fontSize: APP_SUPPORTING_FONT_SIZE,
        lineHeight: 20 / APP_SUPPORTING_FONT_SIZE,
        itemBg: 'transparent',
        subMenuItemBg: 'transparent',
        popupBg: palette.colorBgElevated,
        itemColor: palette.colorTextSecondary,
        itemHoverColor: palette.colorText,
        itemHoverBg: palette.colorFillQuaternary,
        itemActiveBg: palette.colorFillQuaternary,
        itemSelectedColor: palette.colorText,
        itemSelectedBg: palette.primaryLightDefault,
        subMenuItemSelectedColor: palette.colorText,
        groupTitleColor: palette.colorTextTertiary,
        darkItemBg: 'transparent',
        darkSubMenuItemBg: 'transparent',
        darkPopupBg: palette.colorBgElevated,
        darkItemColor: palette.colorTextSecondary,
        darkItemHoverColor: palette.colorText,
        darkItemHoverBg: palette.colorFillQuaternary,
        darkItemSelectedColor: palette.colorText,
        darkItemSelectedBg: palette.primaryLightDefault,
        darkGroupTitleColor: palette.colorTextTertiary,
        itemBorderRadius: 7,
        subMenuItemBorderRadius: 7,
        itemMarginInline: 8,
        itemHeight: 38,
        groupTitleFontSize: APP_SUPPORTING_FONT_SIZE,
        groupTitleLineHeight: '20px',
      },
      Table: {
        lineHeight: 20 / APP_SUPPORTING_FONT_SIZE,
        cellFontSize: APP_FONT_SIZE,
        cellFontSizeMD: APP_FONT_SIZE,
        cellFontSizeSM: APP_SUPPORTING_FONT_SIZE,
        borderColor: palette.colorBorder,
        headerBg: palette.colorBgMuted,
        headerColor: palette.colorText,
        headerSplitColor: palette.colorBorder,
        cellPaddingBlockSM: 8,
        cellPaddingBlockMD: 12,
        cellPaddingBlock: 12,
        cellPaddingInlineSM: 12,
        cellPaddingInlineMD: 12,
        cellPaddingInline: 12,
        headerSortActiveBg: palette.colorFillQuaternary,
        headerSortHoverBg: palette.colorFillQuaternary,
        rowHoverBg: palette.dataRowHoverBg,
        rowSelectedBg: palette.colorPrimaryBg,
        rowSelectedHoverBg: palette.colorPrimaryBgHover,
        bodySortBg: palette.colorBgContainer,
        rowExpandedBg: palette.colorBgElevated,
        footerBg: palette.colorBgMuted,
        footerColor: palette.colorTextSecondary,
        fixedHeaderSortActiveBg: palette.colorFillQuaternary,
        stickyScrollBarBg:
          resolvedMode === 'dark' ? 'rgba(113, 113, 122, 0.32)' : 'rgba(161, 161, 170, 0.24)',
      },
      Card: {
        headerFontSize: APP_SECTION_FONT_SIZE,
        headerFontSizeSM: APP_FONT_SIZE,
        headerBg: 'transparent',
        actionsBg: palette.colorFillQuaternary,
        extraColor: palette.colorTextSecondary,
        headerPadding: APP_CARD_PADDING,
        bodyPadding: APP_CARD_PADDING,
      },
      Button: {
        contentFontSize: APP_CONTROL_FONT_SIZE,
        contentFontSizeSM: APP_SUPPORTING_FONT_SIZE,
        colorPrimary: accent.buttonPrimary,
        colorPrimaryHover: accent.buttonHover,
        colorPrimaryActive: accent.buttonActive,
        primaryShadow: palette.primaryShadow,
        defaultShadow: 'none',
        dangerShadow: 'none',
        defaultBorderColor: palette.colorBorder,
        defaultColor: palette.colorText,
        defaultBg: palette.colorBgContainer,
        defaultHoverBg: palette.colorFillTertiary,
        defaultHoverBorderColor: palette.colorPrimaryBorder,
        defaultHoverColor: palette.colorText,
        defaultActiveBg: palette.colorFillSecondary,
        defaultActiveBorderColor: palette.colorPrimaryBorder,
        defaultActiveColor: palette.colorText,
        primaryColor: '#ffffff',
        solidTextColor: '#ffffff',
        dangerColor: '#ffffff',
        fontWeight: 600,
        borderRadius: radiusScale.button,
      },
      Input: {
        inputFontSize: APP_CONTROL_FONT_SIZE,
        inputFontSizeSM: APP_SUPPORTING_FONT_SIZE,
        activeBg: palette.colorBgContainer,
        hoverBg: palette.colorBgContainer,
        addonBg: palette.colorBgMuted,
        activeShadow: 'none',
        errorActiveShadow: 'none',
        warningActiveShadow: 'none',
        hoverBorderColor: palette.colorPrimaryBorderHover,
        activeBorderColor: palette.primary,
        borderRadius: radiusScale.control,
      },
      InputNumber: {
        inputFontSize: APP_CONTROL_FONT_SIZE,
        inputFontSizeSM: APP_SUPPORTING_FONT_SIZE,
      },
      DatePicker: {
        inputFontSize: APP_CONTROL_FONT_SIZE,
        inputFontSizeSM: APP_SUPPORTING_FONT_SIZE,
      },
      Select: {
        fontSize: APP_CONTROL_FONT_SIZE,
        lineHeight: APP_LINE_HEIGHT_PX / APP_CONTROL_FONT_SIZE,
        optionFontSize: APP_CONTROL_FONT_SIZE,
        selectorBg: palette.colorBgContainer,
        hoverBorderColor: palette.colorPrimaryBorderHover,
        activeBorderColor: palette.primary,
        activeOutlineColor: palette.controlOutline,
        optionSelectedBg: palette.colorPrimaryBg,
        optionActiveBg: palette.colorFillQuaternary,
        optionSelectedColor: palette.colorText,
        optionSelectedFontWeight: 500,
        multipleItemBg: palette.colorFillQuaternary,
        multipleItemBorderColor: palette.colorBorder,
        borderRadius: radiusScale.control,
      },
      Form: {
        labelFontSize: APP_CONTROL_FONT_SIZE,
        itemMarginBottom: 20,
      },
      Tabs: {
        titleFontSize: APP_FONT_SIZE,
        titleFontSizeSM: APP_CONTROL_FONT_SIZE,
        titleFontSizeLG: APP_SECTION_FONT_SIZE,
        horizontalItemGutter: 24,
      },
      Alert: {
        borderRadiusLG: radiusScale.panel,
      },
      Drawer: {
        colorBgElevated: palette.colorBgContainer,
        colorBgMask: resolvedMode === 'dark' ? 'rgba(3, 6, 14, 0.58)' : 'rgba(15, 23, 42, 0.22)',
      },
      Modal: {
        titleFontSize: APP_SECTION_FONT_SIZE,
        titleLineHeight: APP_SECTION_LINE_HEIGHT_PX / APP_SECTION_FONT_SIZE,
        borderRadiusLG: radiusScale.large,
        headerBg: 'transparent',
        contentBg: palette.colorBgContainer,
        footerBg: 'transparent',
        titleColor: palette.colorText,
        colorBgMask: resolvedMode === 'dark' ? 'rgba(3, 6, 14, 0.58)' : 'rgba(15, 23, 42, 0.22)',
      },
      Notification: {
        width: 320,
      },
      Progress: {
        defaultColor: palette.primary,
        remainingColor: palette.colorFillQuaternary,
        lineBorderRadius: 999,
      },
      Steps: {
        iconSize: 32,
      },
      Switch: {
        trackHeight: 24,
        trackMinWidth: 44,
        handleSize: 20,
        innerMinMargin: 4,
        innerMaxMargin: 24,
      },
      Slider: {
        railBg: palette.colorFillQuaternary,
        railHoverBg: palette.colorFillSecondary,
        trackBg: palette.colorFillQuaternary,
        trackHoverBg: palette.colorFillSecondary,
        handleColor: palette.primary,
        handleActiveColor: palette.primaryHover,
        handleActiveOutlineColor: palette.controlOutline,
        handleSize: 18,
        handleSizeHover: 20,
        railSize: 6,
      },
      ColorPicker: {
        borderRadius: radiusScale.control,
      },
    },
  }
}

export function getAppThemeLabel(): string {
  return 'Soha'
}

export function applyAppTheme(
  _themeId: AppThemeId,
  themeMode: ThemeMode,
  accentColor?: string,
  canvasColor?: string,
  options?: {
    cornerRadius?: number
    colors?: ModeColorOverrides
  },
) {
  if (typeof document === 'undefined') return
  const resolvedMode = resolveThemeMode(themeMode)
  const palette = getThemePalette(resolvedMode, accentColor, canvasColor, options?.colors)
  const accent = deriveAccentTokens(accentColor, resolvedMode)
  const canvas = deriveCanvasTokens(canvasColor, resolvedMode)
  const radiusScale = deriveCornerRadiusScale(options?.cornerRadius)
  const root = document.documentElement
  delete root.dataset.lightCanvas
  delete root.dataset.tableStyle
  delete root.dataset.paperGrain
  delete root.dataset.overviewHero
  delete root.dataset.overviewGradient
  root.dataset.siderStyle = 'dual-rail'

  const [defSky1, defSky2, defSky3] = resolveDefaultSkyStops(resolvedMode, accentColor)
  const sky1 = options?.colors?.sky1 ? normalizeHexColor(options.colors.sky1, defSky1) : defSky1
  const sky2 = options?.colors?.sky2 ? normalizeHexColor(options.colors.sky2, defSky2) : defSky2
  const sky3 = options?.colors?.sky3 ? normalizeHexColor(options.colors.sky3, defSky3) : defSky3

  root.style.setProperty('--soha-sky-c1', sky1)
  root.style.setProperty('--soha-sky-c2', sky2)
  root.style.setProperty('--soha-sky-c3', sky3)
  root.style.setProperty('--soha-sky-opacity', resolvedMode === 'dark' ? '0.38' : '0.44')
  root.style.setProperty('--soha-login-sky-opacity', resolvedMode === 'dark' ? '0.48' : '0.56')
  const motion = antdTheme.getDesignToken(
    getAntdTheme(resolvedMode, accentColor, canvasColor, options?.cornerRadius, options?.colors),
  )
  root.style.setProperty(
    '--soha-motion-duration-fast',
    motion.motion ? motion.motionDurationFast : '0s',
  )
  root.style.setProperty(
    '--soha-motion-duration-mid',
    motion.motion ? motion.motionDurationMid : '0s',
  )
  root.style.setProperty(
    '--soha-motion-duration-slow',
    motion.motion ? motion.motionDurationSlow : '0s',
  )
  root.style.setProperty('--soha-motion-ease', motion.motionEaseInOut)
  root.style.setProperty('--soha-motion-ease-out', motion.motionEaseOut)
  root.style.setProperty('--soha-motion-activity', 'calc(var(--soha-motion-duration-mid) * 9)')

  root.style.setProperty('--soha-primary-rgb', palette.primaryRgb)
  root.style.setProperty('--soha-primary', palette.primary)
  root.style.setProperty('--soha-primary-hover', palette.primaryHover)
  root.style.setProperty('--soha-primary-active', palette.primaryActive)
  root.style.setProperty('--soha-primary-light-default', palette.primaryLightDefault)
  root.style.setProperty('--soha-primary-light-hover', palette.primaryLightHover)
  root.style.setProperty('--soha-primary-light-active', palette.primaryLightActive)
  root.style.setProperty('--soha-primary-disabled', palette.primaryDisabled)
  root.style.setProperty('--soha-accent-blue', palette.accentBlue)
  root.style.setProperty('--soha-accent-blue-rgb', palette.accentBlueRgb)
  root.style.setProperty('--soha-accent-cyan', palette.accentCyan)
  root.style.setProperty('--soha-accent-cyan-rgb', palette.accentCyanRgb)
  root.style.setProperty('--soha-accent-violet', palette.accentViolet)
  root.style.setProperty('--soha-accent-teal', palette.accentTeal)
  root.style.setProperty('--soha-accent-teal-rgb', palette.accentTealRgb)
  root.style.setProperty('--soha-gradient-primary', palette.gradientPrimary)
  root.style.setProperty('--soha-gradient-subtle', palette.gradientSubtle)
  root.style.setProperty('--soha-gradient-panel', palette.gradientPanel)
  root.style.setProperty('--soha-glass-bg', palette.glassBg)
  root.style.setProperty('--soha-glass-bg-strong', palette.glassBgStrong)
  root.style.setProperty('--soha-glass-border', palette.glassBorder)
  root.style.setProperty('--soha-glass-shadow', palette.glassShadow)
  root.style.setProperty('--soha-glass-blur', GLASS_BLUR)
  root.style.setProperty('--soha-bg-base', palette.colorBgBase)
  root.style.setProperty('--soha-bg-canvas', palette.colorBgLayout)
  root.style.setProperty('--soha-bg-layout', palette.colorBgLayout)
  root.style.setProperty('--soha-bg-surface', palette.colorBgContainer)
  root.style.setProperty('--soha-bg-surface-elevated', palette.colorBgElevated)
  root.style.setProperty('--soha-bg-surface-muted', palette.colorBgMuted)
  root.style.setProperty('--soha-fill-strong', palette.colorFill)
  root.style.setProperty('--soha-fill-medium', palette.colorFillSecondary)
  root.style.setProperty('--soha-fill-weak', palette.colorFillQuaternary)
  root.style.setProperty('--soha-fill-subtle', palette.colorFillQuaternary)
  root.style.setProperty('--soha-border-color', palette.colorBorder)
  root.style.setProperty('--soha-border-color-strong', palette.colorBorderSecondary)
  root.style.setProperty('--soha-text-primary', palette.colorText)
  root.style.setProperty('--soha-text-secondary', palette.colorTextSecondary)
  root.style.setProperty('--soha-text-tertiary', palette.colorTextTertiary)
  root.style.setProperty('--soha-text-quaternary', palette.colorTextQuaternary)
  root.style.setProperty('--soha-text-inverse', '#ffffff')
  root.style.setProperty('--soha-code-bg', palette.colorCodeBg)
  root.style.setProperty('--soha-code-fg', palette.colorCodeText)
  root.style.setProperty('--soha-terminal-bg', palette.terminalBg)
  root.style.setProperty('--soha-terminal-fg', palette.terminalFg)
  root.style.setProperty('--soha-terminal-cursor', palette.terminalCursor)
  root.style.setProperty('--soha-terminal-border', palette.terminalBorder)
  root.style.setProperty('--soha-terminal-muted', palette.terminalMuted)
  root.style.setProperty('--soha-terminal-row-divider', palette.terminalRowDivider)
  root.style.setProperty('--soha-terminal-overlay-bg', palette.terminalOverlayBg)
  root.style.setProperty('--soha-shadow-soft', palette.boxShadowSecondary)
  root.style.setProperty('--soha-shadow-strong', palette.boxShadow)
  root.style.setProperty('--soha-shadow-panel', palette.boxShadowSecondary)
  root.style.setProperty('--soha-danger', palette.colorDanger)
  root.style.setProperty('--soha-success', palette.colorSuccess)
  root.style.setProperty('--soha-warning', palette.colorWarning)
  root.style.setProperty('--soha-info', palette.colorInfo)
  // Quantitative resource bars use yellow between request and limit, with readable labels.
  root.style.setProperty('--soha-resource-success', resolvedMode === 'dark' ? '#73d13d' : '#237804')
  root.style.setProperty('--soha-resource-warning', resolvedMode === 'dark' ? '#d4b106' : '#fadb14')
  root.style.setProperty('--soha-resource-danger', resolvedMode === 'dark' ? '#ff7875' : '#cf1322')
  root.style.setProperty('--soha-resource-on-fill', resolvedMode === 'dark' ? '#101c2d' : '#ffffff')
  root.style.setProperty('--soha-resource-on-warning', '#101c2d')
  root.style.setProperty(
    '--soha-resource-request-on-fill',
    resolvedMode === 'dark' ? '#237804' : '#b7eb8f',
  )
  root.style.setProperty('--soha-resource-request-on-warning', '#237804')
  root.style.setProperty(
    '--soha-resource-limit-on-fill',
    resolvedMode === 'dark' ? '#a8071a' : '#ffccc7',
  )
  root.style.setProperty('--soha-table-header-bg', palette.colorBgContainer)
  root.style.setProperty('--soha-table-header-sort-bg', palette.colorFillQuaternary)
  root.style.setProperty('--soha-table-row-hover-bg', palette.dataRowHoverBg)
  root.style.setProperty('--soha-table-row-selected-bg', palette.colorPrimaryBg)
  root.style.setProperty('--soha-table-row-selected-hover-bg', palette.colorPrimaryBgHover)
  root.style.setProperty('--soha-table-link-color', palette.colorText)
  root.style.setProperty('--soha-table-link-hover-color', accent.primary)
  root.style.setProperty('--soha-menu-item-hover-bg', palette.colorFillQuaternary)
  root.style.setProperty('--soha-menu-item-selected-bg', palette.listItemActiveBg)
  root.style.setProperty('--soha-menu-item-selected-color', '#f8fafc')
  root.style.setProperty('--soha-brand-teal', accent.primary)
  root.style.setProperty('--soha-brand-teal-rgb', accent.primaryRgb)
  root.style.setProperty('--soha-brand-teal-soft', accent.primaryLightDefault)
  root.style.setProperty('--soha-bg-oat', canvas.bgOat)
  root.style.setProperty('--soha-bg-surface-soft', canvas.bgSurfaceSoft)
  root.style.setProperty(
    '--soha-hairline',
    resolvedMode === 'dark' ? 'rgba(148, 163, 184, 0.10)' : 'rgba(29, 29, 31, 0.065)',
  )
  root.style.setProperty(
    '--soha-hairline-strong',
    resolvedMode === 'dark' ? 'rgba(148, 163, 184, 0.16)' : 'rgba(29, 29, 31, 0.105)',
  )
  root.style.setProperty(
    '--soha-bezel-bg',
    resolvedMode === 'dark' ? 'rgba(148, 163, 184, 0.055)' : 'rgba(29, 29, 36, 0.042)',
  )
  root.style.setProperty(
    '--soha-inner-highlight',
    resolvedMode === 'dark'
      ? 'inset 0 1px 0 rgba(255, 255, 255, 0.065)'
      : 'inset 0 1px 0 rgba(255, 255, 255, 0.92)',
  )
  root.style.setProperty('--soha-ease-fluid', 'cubic-bezier(0.32, 0.72, 0, 1)')
  root.style.setProperty('--soha-ease-expo', 'cubic-bezier(0.16, 1, 0.3, 1)')
  root.style.setProperty('--soha-font-serif', APP_SERIF_FONT_FAMILY)
  root.style.setProperty('--soha-font-mono', APP_MONO_FONT_FAMILY)
  root.style.setProperty('--soha-overview-card-bg', palette.colorBgContainer)
  root.style.setProperty('--soha-overview-card-success-bg', palette.colorBgContainer)
  root.style.setProperty('--soha-overview-card-warning-bg', palette.colorBgContainer)
  root.style.setProperty('--soha-overview-card-danger-bg', palette.colorBgContainer)
  root.style.setProperty('--soha-overview-icon-bg', palette.colorBgContainer)
  root.style.setProperty('--soha-overview-brand-border', palette.colorBorder)
  root.style.setProperty('--soha-workflow-canvas-bg', palette.workflowCanvasBg)
  root.style.setProperty('--soha-workflow-canvas-grid', palette.workflowCanvasGrid)
  root.style.setProperty('--soha-workflow-canvas-glow', palette.workflowCanvasGlow)
  root.style.setProperty('--soha-workflow-node-bg', palette.workflowNodeBg)
  root.style.setProperty('--soha-workflow-node-border', palette.workflowNodeBorder)
  root.style.setProperty('--soha-workflow-node-selected-border', palette.workflowNodeSelectedBorder)
  root.style.setProperty('--soha-workflow-node-selected-ring', palette.workflowNodeSelectedRing)
  root.style.setProperty('--soha-workflow-edge-default', palette.workflowEdgeDefault)
  root.style.setProperty('--soha-workflow-edge-success', palette.workflowEdgeSuccess)
  root.style.setProperty('--soha-workflow-edge-failure', palette.workflowEdgeFailure)
  root.style.setProperty('--soha-workflow-inspector-bg', palette.workflowInspectorBg)
  root.style.setProperty('--soha-graph-scope', palette.graphScope)
  root.style.setProperty('--soha-graph-service', palette.graphService)
  root.style.setProperty('--soha-graph-span', palette.graphSpan)
  root.style.setProperty('--soha-graph-log', palette.graphLog)
  root.style.setProperty('--soha-graph-metric', palette.graphMetric)
  root.style.setProperty('--soha-graph-hypothesis', palette.graphHypothesis)
  root.style.setProperty('--soha-graph-muted', palette.graphMuted)
  root.style.setProperty('--soha-graph-recommendation', palette.graphRecommendation)
  root.style.setProperty('--soha-data-panel-bg', palette.dataPanelBg)
  root.style.setProperty('--soha-data-panel-border', palette.dataPanelBorder)
  root.style.setProperty('--soha-data-row-hover-bg', palette.dataRowHoverBg)
  root.style.setProperty('--soha-data-row-selected-bg', palette.dataRowSelectedBg)
  root.style.setProperty('--soha-list-item-active-bg', palette.listItemActiveBg)
  root.style.setProperty('--soha-list-item-active-border', palette.listItemActiveBorder)
  root.style.setProperty('--soha-font-family', APP_FONT_FAMILY)
  root.style.setProperty('--soha-font-size', `${APP_FONT_SIZE}px`)
  root.style.setProperty('--soha-line-height', `${APP_LINE_HEIGHT_PX}px`)
  root.style.setProperty('--soha-font-size-supporting', `${APP_SUPPORTING_FONT_SIZE}px`)
  root.style.setProperty('--soha-font-size-control', `${APP_CONTROL_FONT_SIZE}px`)
  root.style.setProperty('--soha-font-size-section', `${APP_SECTION_FONT_SIZE}px`)
  root.style.setProperty('--soha-line-height-supporting', `${APP_SUPPORTING_LINE_HEIGHT_PX}px`)
  root.style.setProperty('--soha-line-height-section', `${APP_SECTION_LINE_HEIGHT_PX}px`)
  root.style.setProperty('--soha-font-size-metric', `${APP_METRIC_FONT_SIZE}px`)
  root.style.setProperty('--soha-font-size-summary', `${APP_SUMMARY_FONT_SIZE}px`)
  root.style.setProperty('--soha-card-padding', `${APP_CARD_PADDING}px`)
  root.style.setProperty('--soha-overview-chart-size', `${OVERVIEW_COMPACT_CHART_SIZE}px`)
  root.style.setProperty('--soha-control-height', `${APP_CONTROL_HEIGHT}px`)
  root.style.setProperty('--soha-sidebar-item-height', `${APP_SIDEBAR_ITEM_HEIGHT}px`)
  root.style.setProperty('--soha-radius-xs', `${radiusScale.xs}px`)
  root.style.setProperty('--soha-radius', `${radiusScale.control}px`)
  root.style.setProperty('--soha-radius-control', `${radiusScale.control}px`)
  root.style.setProperty('--soha-radius-panel', `${radiusScale.panel}px`)
  root.style.setProperty('--soha-radius-lg', `${radiusScale.large}px`)
  root.style.setProperty('--soha-radius-bezel', `${radiusScale.bezel}px`)
  root.style.setProperty('--soha-radius-header', `${radiusScale.headerIsland}px`)
  root.style.setProperty('--soha-radius-btn', `${radiusScale.button}px`)
  root.style.setProperty('--soha-management-query-field-default-width', '300px')
  root.style.setProperty('--soha-management-toolbar-search-width', '300px')
  root.style.setProperty('--soha-bg-wash', palette.colorBgLayout)
  root.style.setProperty('--soha-paper', palette.colorBgContainer)
  root.style.setProperty('--soha-panel-surface', 'var(--soha-paper)')
  root.style.setProperty('--soha-slot', palette.colorBgMuted)
  root.style.setProperty('--soha-line', palette.colorBorderSecondary)
  root.style.setProperty('--soha-border', palette.colorBorder)
  root.style.setProperty('--soha-ink', palette.colorTextHeading)
  root.style.setProperty('--soha-text', palette.colorText)
  root.style.setProperty('--soha-muted', palette.colorTextSecondary)
  root.style.setProperty('--soha-inverse', '#ffffff')
  root.style.setProperty('--soha-primary-shadow', palette.primaryShadow)
  root.style.setProperty(
    '--soha-shadow-float',
    resolvedMode === 'dark'
      ? '0 16px 48px rgba(0, 0, 0, 0.58)'
      : '0 12px 42px rgba(15, 23, 42, 0.14), 0 1px 4px rgba(15, 23, 42, 0.06)',
  )
  root.style.setProperty('--soha-link', palette.link)
  root.style.setProperty('--soha-link-hover', palette.linkHover)
  root.style.setProperty('--soha-tip-bg', palette.tipBg)
  root.style.setProperty('--soha-tip-ink', palette.tipInk)
  root.style.setProperty('--soha-tip-border', palette.tipBorder)
  root.style.setProperty('--soha-nav-active-bg', palette.navActiveBg)
  root.style.setProperty('--soha-nav-active-hover-bg', palette.navActiveHoverBg)
  root.style.setProperty('--soha-nav-active-ink', palette.navActiveInk)
  root.style.setProperty('--soha-nav-active-border', palette.navActiveBorder)
  root.style.setProperty('--soha-green', palette.colorSuccess)
  root.style.setProperty('--soha-amber', palette.colorWarning)
  root.style.setProperty('--soha-red', palette.colorDanger)
  root.style.setProperty('--soha-right-rail-width', '0px')
  root.style.setProperty('color-scheme', resolvedMode)

  document.body.setAttribute('theme-mode', resolvedMode)
  root.dataset.themeMode = resolvedMode
}

export function watchSystemThemeMode(onChange: () => void) {
  if (typeof window === 'undefined') return () => {}
  const media = window.matchMedia('(prefers-color-scheme: dark)')
  const handler = () => onChange()
  if (typeof media.addEventListener === 'function') {
    media.addEventListener('change', handler)
    return () => media.removeEventListener('change', handler)
  }
  media.addListener(handler)
  return () => media.removeListener(handler)
}

function prefersReducedMotion() {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  )
}

export function watchSystemMotion(onChange: () => void) {
  if (typeof window === 'undefined') return () => {}
  const media = window.matchMedia('(prefers-reduced-motion: reduce)')
  media.addEventListener('change', onChange)
  return () => media.removeEventListener('change', onChange)
}

export interface StoredThemePreference {
  themeId: AppThemeId
  themeMode: ThemeMode
  accentColor: string
  lightCanvasColor: string
  darkCanvasColor: string
  themeColors: ThemeColorOverrides
  cornerRadius: number
}

const DEFAULT_STORED_THEME_PREFERENCE: StoredThemePreference = {
  themeId: DEFAULT_APP_THEME_ID,
  themeMode: DEFAULT_THEME_MODE,
  accentColor: DEFAULT_ACCENT_COLOR,
  lightCanvasColor: DEFAULT_LIGHT_CANVAS_COLOR,
  darkCanvasColor: DEFAULT_DARK_CANVAS_COLOR,
  themeColors: DEFAULT_THEME_COLOR_OVERRIDES,
  cornerRadius: DEFAULT_CORNER_RADIUS,
}

export function readStoredThemePreference(): StoredThemePreference {
  if (typeof window === 'undefined') {
    return DEFAULT_STORED_THEME_PREFERENCE
  }

  try {
    const raw = window.localStorage.getItem(PREFERENCES_STORAGE_KEY)
    if (!raw) {
      return DEFAULT_STORED_THEME_PREFERENCE
    }

    const parsed = JSON.parse(raw)
    const state = parsed?.state ?? parsed
    const themeMode: ThemeMode = ['light', 'dark', 'system'].includes(state?.themeMode)
      ? state.themeMode
      : DEFAULT_THEME_MODE
    const accentColor =
      typeof state?.accentColor === 'string'
        ? normalizeHexColor(state.accentColor, DEFAULT_ACCENT_COLOR)
        : DEFAULT_ACCENT_COLOR
    const lightCanvasColor =
      typeof state?.lightCanvasColor === 'string'
        ? normalizeHexColor(state.lightCanvasColor, DEFAULT_LIGHT_CANVAS_COLOR)
        : DEFAULT_LIGHT_CANVAS_COLOR
    const darkCanvasColor =
      typeof state?.darkCanvasColor === 'string'
        ? normalizeHexColor(state.darkCanvasColor, DEFAULT_DARK_CANVAS_COLOR)
        : DEFAULT_DARK_CANVAS_COLOR
    const cornerRadius =
      typeof state?.cornerRadius === 'number' && Number.isFinite(state.cornerRadius)
        ? Math.max(4, Math.min(20, Math.round(state.cornerRadius)))
        : DEFAULT_CORNER_RADIUS
    const themeColors: ThemeColorOverrides = {
      light:
        state?.themeColors?.light && typeof state.themeColors.light === 'object'
          ? state.themeColors.light
          : {},
      dark:
        state?.themeColors?.dark && typeof state.themeColors.dark === 'object'
          ? state.themeColors.dark
          : {},
    }

    return {
      themeId: DEFAULT_APP_THEME_ID,
      themeMode,
      accentColor,
      lightCanvasColor,
      darkCanvasColor,
      themeColors,
      cornerRadius,
    }
  } catch {
    return DEFAULT_STORED_THEME_PREFERENCE
  }
}
