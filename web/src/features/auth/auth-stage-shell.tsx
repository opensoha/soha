import { AmbientSkyCanvas } from '@/components/ambient-sky-canvas'
import { AnimatedIcon } from '@/components/animated-icon'
import { localeText } from '@/i18n'
import { usePreferencesStore } from '@/stores/preferences-store'
import { resolveThemeMode } from '@/theme/app-theme'
import { appBrowserPath, appRouterPath } from '@/utils/app-base'
import {
  defaultBrandingSettings,
  readStoredBrandingSettings,
  resolveBrandingLogos,
} from '@/utils/branding'
import { SwapOutlined } from '@ant-design/icons'
import { Button, Card } from 'antd'
import type { ReactNode } from 'react'
import './auth-stage-shell.css'
import './login-page.css'

interface AuthStageShellProps {
  ariaLabelledBy?: string
  cardClassName?: string
  children: ReactNode
}

export function AuthStageShell({ ariaLabelledBy, cardClassName, children }: AuthStageShellProps) {
  const themeMode = usePreferencesStore((state) => state.themeMode)
  const setThemeMode = usePreferencesStore((state) => state.setThemeMode)
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const setLocaleCode = usePreferencesStore((state) => state.setLocaleCode)
  const resolvedTheme = resolveThemeMode(themeMode)
  const copyrightText = localeText(
    localeCode,
    '© 2026 Soha 版权所有，由项目贡献者设计与开发。',
    '© 2026 Soha. Designed and built by project contributors.',
  )

  return (
    <div className="soha-auth-shell">
      <AmbientSkyCanvas variant="login" />
      <div className="soha-auth-stage-controls">
        <Button
          type="text"
          className="soha-auth-locale-toggle"
          aria-label={localeText(localeCode, '切换到英文', 'Switch to Chinese')}
          onClick={() => setLocaleCode(localeCode === 'zh_CN' ? 'en_US' : 'zh_CN')}
        >
          {localeCode === 'zh_CN' ? 'EN' : '中'}
        </Button>
        <Button
          type="text"
          className="soha-auth-theme-toggle"
          aria-label={
            resolvedTheme === 'dark'
              ? localeText(localeCode, '切换浅色模式', 'Switch to light mode')
              : localeText(localeCode, '切换深色模式', 'Switch to dark mode')
          }
          icon={<AnimatedIcon name={resolvedTheme === 'dark' ? 'sun' : 'moon'} />}
          onClick={() => setThemeMode(resolvedTheme === 'dark' ? 'light' : 'dark')}
        />
      </div>
      <main className="soha-auth-layout soha-auth-stage-bezel">
        <Card
          className={
            cardClassName
              ? `soha-auth-panel soha-auth-stage-card ${cardClassName}`
              : 'soha-auth-panel soha-auth-stage-card'
          }
          variant="borderless"
        >
          <section className="soha-auth-stage-inner" aria-labelledby={ariaLabelledBy}>
            {children}
          </section>
        </Card>
      </main>
      <div className="soha-auth-copyright">{copyrightText}</div>
    </div>
  )
}

function useBrandMarkUrl() {
  const themeMode = usePreferencesStore((state) => state.themeMode)
  const resolvedTheme = resolveThemeMode(themeMode)
  const branding = readStoredBrandingSettings()
  const logos = resolveBrandingLogos(branding, resolvedTheme)
  const isDefault =
    appRouterPath(logos.collapsedLogoUrl) === appRouterPath(defaultBrandingSettings.collapsedLogoUrl)
  return isDefault ? appBrowserPath('/opensoha-mark-blue.svg') : logos.collapsedLogoUrl
}

export function AuthStageBrandMark({ alt = 'Soha' }: { alt?: string }) {
  const markUrl = useBrandMarkUrl()
  return (
    <div className="soha-auth-stage-brand">
      <span className="soha-auth-stage-brand-badge">
        <img src={markUrl} alt={alt} />
      </span>
    </div>
  )
}

export function AuthStageDualBrandMark({
  appIconUrl,
  appName,
}: {
  appIconUrl?: string
  appName: string
}) {
  const markUrl = useBrandMarkUrl()
  return (
    <div className="soha-auth-stage-dual-brand" aria-hidden="true">
      <span className="soha-auth-stage-brand-badge">
        <img src={markUrl} alt="" />
      </span>
      <span className="soha-auth-stage-connector">
        <SwapOutlined />
      </span>
      <span className="soha-auth-stage-brand-badge is-app" title={appName}>
        {appIconUrl ? <img src={appIconUrl} alt="" /> : <AnimatedIcon name="layout-grid" />}
      </span>
    </div>
  )
}
