import { AnimatedIcon } from '@/components/animated-icon'
import {
  exchangeOIDCCode,
  fetchPermissionSnapshot,
  logoutAuthSession,
} from '@/features/auth/auth-api'
import { publishAuthSessionAvailable } from '@/features/auth/auth-session-channel'
import { normalizeLocalReturnTo, shouldUseDocumentNavigation } from '@/features/auth/return-to'
import { localeText } from '@/i18n'
import { findLandingPath } from '@/routes/meta'
import { usePreferencesStore } from '@/stores/preferences-store'
import { appBrowserPath, appRouterPath } from '@/utils/app-base'
import { App, Button, Spin } from 'antd'
import { useEffect, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { AuthStageBrandMark, AuthStageShell } from './auth-stage-shell'
import './browser-handoff-page.css'

export function OIDCCallbackPage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const { message } = App.useApp()
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const tr = (zh: string, en: string) => localeText(localeCode, zh, en)
  const [error, setError] = useState<string | null>(null)
  const handledRef = useRef(false)

  useEffect(() => {
    if (handledRef.current) return
    handledRef.current = true

    const currentLocale = usePreferencesStore.getState().localeCode
    const code = searchParams.get('code')
    const errorCode = searchParams.get('error')
    const errorMessage = searchParams.get('error_description') || searchParams.get('message')
    if (errorCode) {
      setError(errorMessage || errorCode)
      return
    }
    if (!code) {
      setError(localeText(currentLocale, '缺少授权码参数', 'Missing authorization code'))
      return
    }

    const returnTo = normalizeLocalReturnTo(searchParams.get('return_to'))
    // Immediately strip the single-use exchange code from the address bar before any async work.
    const cleanedURL = new URL(window.location.href)
    if (appRouterPath(cleanedURL.pathname) === '/login/callback' && cleanedURL.search) {
      cleanedURL.search = ''
      window.history.replaceState({}, document.title, cleanedURL.toString())
    }

    async function exchangeCode(authCode: string) {
      try {
        const authResult = await exchangeOIDCCode(authCode)
        publishAuthSessionAvailable()
        const snapshot = returnTo ? null : await fetchPermissionSnapshot().catch(() => null)
        const nextPath =
          returnTo ??
          findLandingPath(
            snapshot,
            usePreferencesStore.getState().currentWorkspace,
            authResult.user.roles,
          ) ??
          '/'
        message.success(
          localeText(usePreferencesStore.getState().localeCode, '登录成功', 'Signed in'),
        )
        if (shouldUseDocumentNavigation(nextPath)) {
          window.location.assign(appBrowserPath(nextPath))
          return
        }
        navigate(nextPath, { replace: true })
      } catch (err: unknown) {
        setError(
          err instanceof Error && err.message
            ? err.message
            : localeText(
                usePreferencesStore.getState().localeCode,
                'OIDC 登录失败',
                'OIDC sign-in failed',
              ),
        )
      }
    }

    void exchangeCode(code)
  }, [message, navigate, searchParams])

  useEffect(() => {
    return () => {
      const url = new URL(window.location.href)
      if (appRouterPath(url.pathname) === '/login/callback') {
        url.search = ''
        window.history.replaceState({}, document.title, url.toString())
      }
    }
  }, [])

  const handleBackToLogin = async (event: React.MouseEvent<HTMLElement>) => {
    event.preventDefault()
    await logoutAuthSession()
    navigate('/login', { replace: true, state: { skipSessionRestore: true } })
  }

  return (
    <AuthStageShell ariaLabelledBy="oidc-callback-title">
      <AuthStageBrandMark />
      <div className="soha-oidc-callback-status" aria-live="polite">
        {error ? (
          <>
            <span className="soha-oidc-callback-icon" aria-hidden="true">
              <AnimatedIcon name="x-circle" />
            </span>
            <h1 id="oidc-callback-title">{tr('登录失败', 'Sign-in failed')}</h1>
            <p role="alert">{error}</p>
            <Button
              type="primary"
              size="large"
              block
              href={appBrowserPath('/login')}
              onClick={handleBackToLogin}
            >
              {tr('返回登录', 'Back to sign-in')}
            </Button>
          </>
        ) : (
          <>
            <Spin size="large" />
            <h1 id="oidc-callback-title">{tr('正在完成登录…', 'Completing sign-in…')}</h1>
            <p>
              {tr(
                '正在安全校验你的身份凭据并进入控制台。',
                'Securely verifying your identity and redirecting you.',
              )}
            </p>
          </>
        )}
      </div>
      <footer className="soha-browser-handoff-footer">
        {tr('Soha 统一身份认证', 'Soha Identity')}
      </footer>
    </AuthStageShell>
  )
}
