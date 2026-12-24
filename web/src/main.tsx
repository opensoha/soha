import React from 'react'
import ReactDOM from 'react-dom/client'
import { BrowserRouter } from 'react-router-dom'
import { App as AntdApp, ConfigProvider } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import enUS from 'antd/locale/en_US'
import App from './App'
import { GlobalApiErrorHandler } from './components/global-api-error-handler'
import { SessionQueryProvider } from './components/session-query-provider'
import { useBrandingSettings } from '@/features/settings/use-branding-settings'
import { I18nProvider } from './i18n'
import { usePreferencesStore } from './stores/preferences-store'
import {
  applyAppTheme,
  DEFAULT_APP_THEME_ID,
  DEFAULT_THEME_COLOR_OVERRIDES,
  getAntdTheme,
  readStoredThemePreference,
  resolveThemeMode,
  watchSystemThemeMode,
  watchSystemMotion,
} from './theme/app-theme'
import {
  applyBrandingSettings,
  persistBrandingSettings,
  readStoredBrandingSettings,
} from './utils/branding'
import { installBrowserPopGuard } from './utils/browser-pop-guard'
import { getDefaultNotificationPlacement } from './utils/notification-placement'
import './styles/globals.css'
import './styles/shared-surfaces.css'

const storedThemePreference = readStoredThemePreference()
const initialResolvedTheme = resolveThemeMode(storedThemePreference.themeMode)

applyAppTheme(
  DEFAULT_APP_THEME_ID,
  storedThemePreference.themeMode,
  storedThemePreference.accentColor,
  initialResolvedTheme === 'dark'
    ? storedThemePreference.darkCanvasColor
    : storedThemePreference.lightCanvasColor,
  {
    cornerRadius: storedThemePreference.cornerRadius,
    colors:
      initialResolvedTheme === 'dark'
        ? storedThemePreference.themeColors.dark
        : storedThemePreference.themeColors.light,
  },
)
applyBrandingSettings(readStoredBrandingSettings())

function AppProviders() {
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const themeMode = usePreferencesStore((state) => state.themeMode)
  const accentColor = usePreferencesStore((state) => state.accentColor)
  const lightCanvasColor = usePreferencesStore((state) => state.lightCanvasColor)
  const darkCanvasColor = usePreferencesStore((state) => state.darkCanvasColor)
  const themeColors = usePreferencesStore(
    (state) => state.themeColors ?? DEFAULT_THEME_COLOR_OVERRIDES,
  )
  const cornerRadius = usePreferencesStore((state) => state.cornerRadius)
  const brandingQuery = useBrandingSettings()
  const [systemThemeVersion, setSystemThemeVersion] = React.useState(0)

  React.useEffect(() => setSystemThemeVersion((current) => current + 1), [])

  const notificationConfig = React.useMemo(
    () => ({
      placement: getDefaultNotificationPlacement(),
      top: 12,
      maxCount: 2,
      stack: false as const,
    }),
    [],
  )

  React.useEffect(() => {
    if (!brandingQuery.isSuccess || !brandingQuery.data?.data) return
    const branding = brandingQuery.data.data
    applyBrandingSettings(branding)
    persistBrandingSettings(branding)
  }, [brandingQuery.data, brandingQuery.isSuccess])

  React.useEffect(() => {
    if (themeMode !== 'system') return undefined
    return watchSystemThemeMode(() => setSystemThemeVersion((current) => current + 1))
  }, [themeMode])

  const resolvedThemeMode = React.useMemo(
    () => resolveThemeMode(themeMode),
    [themeMode, systemThemeVersion],
  )
  const activeCanvasColor = resolvedThemeMode === 'dark' ? darkCanvasColor : lightCanvasColor
  const activeModeColors = resolvedThemeMode === 'dark' ? themeColors.dark : themeColors.light

  React.useEffect(
    () =>
      watchSystemMotion(() => {
        applyAppTheme(DEFAULT_APP_THEME_ID, themeMode, accentColor, activeCanvasColor, {
          cornerRadius,
          colors: activeModeColors,
        })
        setSystemThemeVersion((current) => current + 1)
      }),
    [accentColor, activeCanvasColor, activeModeColors, cornerRadius, themeMode],
  )

  const antdTheme = React.useMemo(() => {
    const theme = getAntdTheme(
      resolvedThemeMode,
      accentColor,
      activeCanvasColor,
      cornerRadius,
      activeModeColors,
    )
    // Keep Antd's motion provider present from the first render to preserve page state.
    return systemThemeVersion === 0 ? { ...theme, token: { ...theme.token, motion: false } } : theme
  }, [
    accentColor,
    activeCanvasColor,
    activeModeColors,
    cornerRadius,
    resolvedThemeMode,
    systemThemeVersion,
  ])

  return (
    <ConfigProvider
      locale={localeCode === 'en_US' ? enUS : zhCN}
      theme={antdTheme}
      tooltip={{
        styles: {
          container: {
            border: '1px solid var(--soha-tip-border)',
            boxShadow: 'var(--soha-shadow-soft)',
          },
        },
      }}
    >
      <AntdApp notification={notificationConfig}>
        <GlobalApiErrorHandler />
        <I18nProvider>
          <App />
        </I18nProvider>
      </AntdApp>
    </ConfigProvider>
  )
}

installBrowserPopGuard()

ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <BrowserRouter basename={import.meta.env.BASE_URL}>
      <SessionQueryProvider>
        <AppProviders />
      </SessionQueryProvider>
    </BrowserRouter>
  </React.StrictMode>,
)
