import { useLayoutEffect } from 'react'
import { AppErrorBoundary } from './components/app-error-boundary'
import { useUIPreferencesSync } from './features/auth/ui-preferences-sync'
import { AppRouter } from './routes'
import { usePreferencesStore } from './stores/preferences-store'
import {
  applyAppTheme,
  DEFAULT_APP_THEME_ID,
  DEFAULT_THEME_COLOR_OVERRIDES,
  resolveThemeMode,
  watchSystemThemeMode,
} from './theme/app-theme'

export default function App() {
  const themeMode = usePreferencesStore((state) => state.themeMode)
  const accentColor = usePreferencesStore((state) => state.accentColor)
  const lightCanvasColor = usePreferencesStore((state) => state.lightCanvasColor)
  const darkCanvasColor = usePreferencesStore((state) => state.darkCanvasColor)
  const themeColors = usePreferencesStore(
    (state) => state.themeColors ?? DEFAULT_THEME_COLOR_OVERRIDES,
  )
  const cornerRadius = usePreferencesStore((state) => state.cornerRadius)
  useUIPreferencesSync()

  useLayoutEffect(() => {
    const resolved = resolveThemeMode(themeMode)
    const canvasColor = resolved === 'dark' ? darkCanvasColor : lightCanvasColor
    applyAppTheme(DEFAULT_APP_THEME_ID, themeMode, accentColor, canvasColor, {
      cornerRadius,
      colors: resolved === 'dark' ? themeColors.dark : themeColors.light,
    })
  }, [accentColor, cornerRadius, darkCanvasColor, lightCanvasColor, themeColors, themeMode])

  useLayoutEffect(() => {
    if (themeMode !== 'system') {
      return undefined
    }
    return watchSystemThemeMode(() => {
      const resolved = resolveThemeMode(themeMode)
      const canvasColor = resolved === 'dark' ? darkCanvasColor : lightCanvasColor
      applyAppTheme(DEFAULT_APP_THEME_ID, themeMode, accentColor, canvasColor, {
        cornerRadius,
        colors: resolved === 'dark' ? themeColors.dark : themeColors.light,
      })
    })
  }, [accentColor, cornerRadius, darkCanvasColor, lightCanvasColor, themeColors, themeMode])

  return (
    <AppErrorBoundary>
      <AppRouter />
    </AppErrorBoundary>
  )
}
