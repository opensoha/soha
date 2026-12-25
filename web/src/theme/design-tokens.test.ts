// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest'
import {
  applyAppTheme,
  DEFAULT_ACCENT_COLOR,
  DEFAULT_DARK_CANVAS_COLOR,
  DEFAULT_LIGHT_CANVAS_COLOR,
  getAntdTheme,
  getThemePalette,
} from './app-theme'

afterEach(() => {
  document.documentElement.removeAttribute('style')
  delete document.documentElement.dataset.themeMode
  delete document.documentElement.dataset.paperGrain
  delete document.documentElement.dataset.overviewHero
  delete document.documentElement.dataset.overviewGradient
  document.body.removeAttribute('theme-mode')
})

describe('28 x Antd 6 default tokens', () => {
  it('emits locked light and dark default palettes, neutral tooltips, and pane 2 active tokens', () => {
    expect(DEFAULT_ACCENT_COLOR).toBe('#1677ff')
    expect(DEFAULT_LIGHT_CANVAS_COLOR).toBe('#f4f4f4')
    expect(DEFAULT_DARK_CANVAS_COLOR).toBe('#000000')

    applyAppTheme('soha', 'light')
    const root = document.documentElement
    expect(root.style.getPropertyValue('--soha-bg-wash')).toBe('#f4f4f4')
    expect(root.style.getPropertyValue('--soha-paper')).toBe('#ffffff')
    expect(root.style.getPropertyValue('--soha-panel-surface')).toBe('var(--soha-paper)')
    expect(root.style.getPropertyValue('--soha-primary')).toBe('#1677ff')
    expect(root.style.getPropertyValue('--soha-link')).toBe('#1677ff')
    expect(root.style.getPropertyValue('--soha-tip-bg')).toBe('#171717')
    expect(root.style.getPropertyValue('--soha-tip-ink')).toBe('#ffffff')
    expect(root.style.getPropertyValue('--soha-nav-active-bg')).toBe('#e6f4ff')
    expect(root.style.getPropertyValue('--soha-nav-active-ink')).toBe('#1677ff')
    expect(root.style.getPropertyValue('--soha-sky-c1')).toBe('#1677ff')
    expect(root.style.getPropertyValue('--soha-sky-c2')).toBe('#4096ff')
    expect(root.style.getPropertyValue('--soha-sky-c3')).toBe('#38bdf8')
    expect(root.style.getPropertyValue('--soha-right-rail-width')).toBe('0px')
    expect(root.dataset.paperGrain).toBeUndefined()
    expect(root.dataset.overviewHero).toBeUndefined()
    expect(root.dataset.overviewGradient).toBeUndefined()
    expect(root.style.getPropertyValue('--soha-stage-custom-c1')).toBe('')
    expect(root.style.getPropertyValue('--soha-shadow-float')).toBe(
      '0 12px 42px rgba(15, 23, 42, 0.14), 0 1px 4px rgba(15, 23, 42, 0.06)',
    )

    const lightAntd = getAntdTheme('light')
    expect(lightAntd.token?.colorPrimary).toBe('#1677ff')
    expect(lightAntd.token?.colorBgSpotlight).toBe('#171717')
    expect(lightAntd.components?.Tooltip?.colorBgSpotlight).toBe('#171717')
    expect(lightAntd.components?.Button?.primaryColor).toBe('#ffffff')
    expect(lightAntd.components?.Button?.defaultShadow).toBe('none')

    applyAppTheme('soha', 'dark')
    expect(root.style.getPropertyValue('--soha-bg-wash')).toBe('#000000')
    expect(root.style.getPropertyValue('--soha-paper')).toBe('#0a0a0a')
    expect(root.style.getPropertyValue('--soha-primary')).toBe('#1668dc')
    expect(root.style.getPropertyValue('--soha-link')).toBe('#3c89e8')
    expect(root.style.getPropertyValue('--soha-tip-bg')).toBe('#1f1f1f')
    expect(root.style.getPropertyValue('--soha-tip-ink')).toBe('#ededed')
    expect(root.style.getPropertyValue('--soha-nav-active-bg')).toBe('#112545')
    expect(root.style.getPropertyValue('--soha-nav-active-ink')).toBe('#65a9f3')
    expect(root.style.getPropertyValue('--soha-sky-c1')).toBe('#1668dc')
    expect(root.style.getPropertyValue('--soha-sky-c2')).toBe('#3c89e8')
    expect(root.style.getPropertyValue('--soha-sky-c3')).toBe('#22d3ee')
    expect(root.style.getPropertyValue('--soha-shadow-float')).toBe(
      '0 16px 48px rgba(0, 0, 0, 0.58)',
    )

    const darkPalette = getThemePalette('dark')
    expect(darkPalette.colorSuccess).toBe('#61d6a5')
    expect(darkPalette.colorWarning).toBe('#ffc062')
    expect(darkPalette.colorDanger).toBe('#ff7b83')

    applyAppTheme('soha', 'light', '#0f6a5c')
    expect(root.style.getPropertyValue('--soha-primary')).toBe('#0f6a5c')
    expect(root.style.getPropertyValue('--soha-sky-c1')).toBe('#0f6a5c')
  })

  it('applies per-mode ThemeColorOverrides across CSS variables and Antd theme tokens', () => {
    const root = document.documentElement
    const overrides = {
      surface: '#fcfcfd',
      border: '#cbd5e1',
      navActive: '#111827',
      ink: '#0f172a',
      text: '#334155',
      muted: '#64748b',
      success: '#15803d',
      warning: '#d97706',
      danger: '#dc2626',
      sky1: '#0ea5e9',
      sky2: '#6366f1',
      sky3: '#14b8a6',
    }
    applyAppTheme('soha', 'light', '#1677ff', '#f4f4f4', { colors: overrides })

    expect(root.style.getPropertyValue('--soha-paper')).toBe('#fcfcfd')
    expect(root.style.getPropertyValue('--soha-border')).toBe('#cbd5e1')
    expect(root.style.getPropertyValue('--soha-nav-active-ink')).toBe('#111827')
    expect(root.style.getPropertyValue('--soha-ink')).toBe('#0f172a')
    expect(root.style.getPropertyValue('--soha-text')).toBe('#334155')
    expect(root.style.getPropertyValue('--soha-muted')).toBe('#64748b')
    expect(root.style.getPropertyValue('--soha-green')).toBe('#15803d')
    expect(root.style.getPropertyValue('--soha-amber')).toBe('#d97706')
    expect(root.style.getPropertyValue('--soha-red')).toBe('#dc2626')
    expect(root.style.getPropertyValue('--soha-sky-c1')).toBe('#0ea5e9')
    expect(root.style.getPropertyValue('--soha-sky-c2')).toBe('#6366f1')
    expect(root.style.getPropertyValue('--soha-sky-c3')).toBe('#14b8a6')

    const customAntd = getAntdTheme('light', '#1677ff', '#f4f4f4', 10, overrides)
    expect(customAntd.token?.colorBgContainer).toBe('#fcfcfd')
    expect(customAntd.token?.colorBorder).toBe('#cbd5e1')
    expect(customAntd.token?.colorTextHeading).toBe('#0f172a')
    expect(customAntd.token?.colorText).toBe('#334155')
    expect(customAntd.token?.colorTextSecondary).toBe('#64748b')
    expect(customAntd.token?.colorSuccess).toBe('#15803d')
    expect(customAntd.token?.colorSuccessText).toBe('#15803d')
    expect(customAntd.token?.colorWarning).toBe('#d97706')
    expect(customAntd.token?.colorError).toBe('#dc2626')
  })
})
