import { AmbientSkyCanvas } from '@/components/ambient-sky-canvas'
import { AnimatedIcon } from '@/components/animated-icon'
import { localeText } from '@/i18n'
import { usePreferencesStore } from '@/stores/preferences-store'
import { appBrowserPath } from '@/utils/app-base'
import { SwapOutlined } from '@ant-design/icons'
import { Card } from 'antd'
import type { ReactNode } from 'react'
import './auth-stage-shell.css'
import './login-page.css'

interface AuthStageShellProps {
  ariaLabelledBy?: string
  cardClassName?: string
  children: ReactNode
}

export function AuthStageShell({ ariaLabelledBy, cardClassName, children }: AuthStageShellProps) {
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const copyrightText = localeText(
    localeCode,
    '© 2026 OpenSoha 版权所有，由项目贡献者设计与开发。',
    '© 2026 OpenSoha. Designed and built by project contributors.',
  )

  return (
    <div className="soha-auth-shell">
      <AmbientSkyCanvas variant="login" />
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

const SOHA_MARK_URL = appBrowserPath('/logo.svg')

export function AuthStageBrandMark({ alt = 'Soha' }: { alt?: string }) {
  return (
    <div className="soha-auth-stage-brand">
      <span className="soha-auth-stage-brand-badge">
        <img src={SOHA_MARK_URL} alt={alt} />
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
  return (
    <div className="soha-auth-stage-dual-brand" aria-hidden="true">
      <span className="soha-auth-stage-brand-badge">
        <img src={SOHA_MARK_URL} alt="" />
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
