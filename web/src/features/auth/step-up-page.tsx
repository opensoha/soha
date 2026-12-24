import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { useInlineApiError } from '@/components/request-feedback'
import { providerPortalMFA, requestPasskeyAssertion } from '@/features/provider-portal'
import { localeText } from '@/i18n'
import { isApiError } from '@/services/api-error'
import { usePreferencesStore } from '@/stores/preferences-store'
import { appBrowserPath } from '@/utils/app-base'
import type { MFACredential } from '@opensoha/contracts/gen/ts/sohaapi'
import { Button, Form, Input, Spin } from 'antd'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { AuthStageBrandMark, AuthStageShell } from './auth-stage-shell'
import { normalizeLocalReturnTo, shouldUseDocumentNavigation } from './return-to'
import './step-up-page.css'

export function StepUpPage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const tr = (zh: string, en: string) => localeText(localeCode, zh, en)
  const rawReturnTo = searchParams.get('return_to') || searchParams.get('returnTo')
  const safeReturnTo = useMemo(
    () => normalizeLocalReturnTo(rawReturnTo) || '/portal',
    [rawReturnTo],
  )

  const [credentials, setCredentials] = useState<MFACredential[] | null>(null)
  const [mode, setMode] = useState<'totp' | 'recovery_code'>('totp')
  const [pending, setPending] = useState(false)
  const [errorObj, setErrorObj] = useState<Error | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loadFailedObj, setLoadFailedObj] = useState<Error | null>(null)
  const [loadFailed, setLoadFailed] = useState<string | null>(null)
  const [loadAttempt, setLoadAttempt] = useState(0)
  const controller = useRef(new AbortController())
  useInlineApiError(errorObj)
  useInlineApiError(loadFailedObj)

  useEffect(() => {
    const current = new AbortController()
    controller.current = current
    void providerPortalMFA.credentials().then(
      (items) => {
        if (current.signal.aborted) return
        setLoadFailedObj(null)
        setLoadFailed(null)
        setCredentials(items)
        if (!items.some((item) => item.type === 'totp') && items.length > 0) {
          setMode('recovery_code')
        }
      },
      (cause: unknown) => {
        if (current.signal.aborted) return
        if (isApiError(cause) && cause.status === 401) {
          const currentPath = `${window.location.pathname}${window.location.search}`
          navigate(`/login?return_to=${encodeURIComponent(currentPath)}`, { replace: true })
          return
        }
        const message =
          cause instanceof Error
            ? cause.message
            : localeText(
                usePreferencesStore.getState().localeCode,
                '无法加载安全验证方式，请重试',
                'Unable to load verification methods, please try again',
              )
        setLoadFailedObj(cause instanceof Error ? cause : new Error(message))
        setLoadFailed(message)
      },
    )
    return () => current.abort()
  }, [loadAttempt, navigate])

  const completeNavigation = () => {
    if (shouldUseDocumentNavigation(safeReturnTo)) {
      window.location.assign(appBrowserPath(safeReturnTo))
      return
    }
    navigate(safeReturnTo, { replace: true })
  }

  const handleCodeSubmit = async ({ code }: { code: string }) => {
    setPending(true)
    setErrorObj(null)
    setError(null)
    try {
      const result = await providerPortalMFA.stepUp({ method: mode, code: code.trim() })
      if (!result.verified) {
        throw new Error(tr('二次安全验证未通过，请重试', 'MFA verification failed, please try again'))
      }
      completeNavigation()
    } catch (cause) {
      const message =
        cause instanceof Error
          ? cause.message
          : tr('验证码错误或已失效，请重试', 'Invalid or expired code, please try again')
      setErrorObj(cause instanceof Error ? cause : new Error(message))
      setError(message)
    } finally {
      setPending(false)
    }
  }

  const handlePasskeyStepUp = async () => {
    if (!window.PublicKeyCredential || !navigator.credentials) {
      setErrorObj(null)
      setError(tr('当前浏览器不支持 Passkey 验证', 'Passkey is not supported in this browser'))
      return
    }
    setPending(true)
    setErrorObj(null)
    setError(null)
    try {
      const options = await providerPortalMFA.beginPasskey()
      if (controller.current.signal.aborted) return
      const response = await requestPasskeyAssertion(options, controller.current.signal)
      if (!response) return
      const result = await providerPortalMFA.stepUp({
        method: 'webauthn',
        challengeId: options.challengeId,
        webauthn: response,
      })
      if (!result.verified) throw new Error(tr('Passkey 验证未通过', 'Passkey verification failed'))
      completeNavigation()
    } catch (cause) {
      const message =
        cause instanceof Error
          ? cause.message
          : tr('Passkey 验证未完成，请重试', 'Passkey verification incomplete, please try again')
      setErrorObj(cause instanceof Error ? cause : new Error(message))
      setError(message)
    } finally {
      setPending(false)
    }
  }

  const hasTOTP = Boolean(credentials?.some((item) => item.type === 'totp'))
  const hasWebAuthn = Boolean(credentials?.some((item) => item.type === 'webauthn'))
  const hasAnyFactor = Boolean(credentials && credentials.length > 0)

  return (
    <AuthStageShell ariaLabelledBy="step-up-title">
      <AuthStageBrandMark />
      <header className="soha-step-up-heading">
        <h1 id="step-up-title">
          {tr('二次安全验证', 'Additional verification')}
        </h1>
        <p>
          {tr(
            '目标应用要求当前会话完成多因素认证。验证完成后将自动返回原请求。',
            'The target application requires multi-factor authentication. You will be redirected back once verified.',
          )}
        </p>
      </header>

      {error ? (
        <ContextFeedback
          showIcon
          icon={<AnimatedIcon name="x-circle" />}
          type="error"
          title={tr('验证未通过', 'Verification failed')}
          description={error}
        />
      ) : null}

      {loadFailed ? (
        <div className="soha-step-up-actions">
          <ContextFeedback
            showIcon
            icon={<AnimatedIcon name="alert-triangle" />}
            type="error"
            title={tr('无法加载安全验证方式', 'Unable to load verification methods')}
            description={loadFailed}
          />
          <Button
            size="large"
            block
            icon={<AnimatedIcon name="refresh-cw" />}
            onClick={() => {
              setCredentials(null)
              setLoadFailedObj(null)
              setLoadFailed(null)
              setLoadAttempt((attempt) => attempt + 1)
            }}
          >
            {tr('重试', 'Retry')}
          </Button>
        </div>
      ) : credentials === null ? (
        <div className="soha-step-up-loading" role="status">
          <Spin />
          <span>{tr('正在读取已绑定的验证方式…', 'Loading enrolled verification methods…')}</span>
        </div>
      ) : !hasAnyFactor ? (
        <div className="soha-step-up-actions">
          <ContextFeedback
            showIcon
            icon={<AnimatedIcon name="alert-triangle" />}
            type="warning"
            title={tr('尚未绑定多因素认证方式', 'No MFA method enrolled')}
            description={tr(
              '请先前往安全设置绑定认证器（TOTP）或 Passkey，然后再重新访问目标应用。',
              'Set up an authenticator app (TOTP) or Passkey in Security Settings, then try again.',
            )}
          />
          <Button
            type="primary"
            size="large"
            block
            icon={<AnimatedIcon name="shield" />}
            onClick={() =>
              navigate(
                `/portal/profile?tab=security&return_to=${encodeURIComponent(safeReturnTo)}`,
              )
            }
          >
            {tr('前往绑定多因素认证', 'Set up MFA')}
          </Button>
        </div>
      ) : (
        <div className="soha-step-up-actions">
          {hasWebAuthn ? (
            <Button
              block
              size="large"
              type={!hasTOTP ? 'primary' : 'default'}
              disabled={pending || !window.PublicKeyCredential || !navigator.credentials}
              loading={pending}
              onClick={() => void handlePasskeyStepUp()}
            >
              {tr('使用 Passkey 验证', 'Verify with Passkey')}
            </Button>
          ) : null}

          {hasTOTP || mode === 'recovery_code' ? (
            <Form
              layout="vertical"
              className="soha-step-up-form"
              onFinish={(values) => void handleCodeSubmit(values)}
            >
              <Form.Item
                label={
                  mode === 'recovery_code'
                    ? tr('恢复码', 'Recovery code')
                    : tr('认证器 6 位动态码', '6-digit authenticator code')
                }
                name="code"
                rules={[{ required: true, message: tr('请输入验证码', 'Enter the verification code') }]}
              >
                <Input
                  size="large"
                  autoComplete="one-time-code"
                  disabled={pending}
                  maxLength={mode === 'recovery_code' ? 128 : 12}
                  placeholder={
                    mode === 'recovery_code'
                      ? tr('输入恢复码', 'Enter recovery code')
                      : tr('例如 123456', 'e.g. 123456')
                  }
                />
              </Form.Item>
              <div className="soha-step-up-actions">
                <Button type="primary" size="large" block htmlType="submit" loading={pending}>
                  {tr('验证并继续', 'Verify and continue')}
                </Button>
                {mode === 'totp' || hasTOTP ? (
                  <Button
                    type="text"
                    size="large"
                    block
                    className="soha-step-up-switch"
                    disabled={pending}
                    onClick={() =>
                      setMode((prev) => (prev === 'totp' ? 'recovery_code' : 'totp'))
                    }
                  >
                    {mode === 'totp'
                      ? tr('改用恢复码验证', 'Use recovery code instead')
                      : tr('改用认证器验证', 'Use authenticator app instead')}
                  </Button>
                ) : null}
              </div>
            </Form>
          ) : (
            <Button
              type="text"
              size="large"
              block
              className="soha-step-up-switch"
              onClick={() => setMode('recovery_code')}
            >
              {tr('使用恢复码验证', 'Use recovery code')}
            </Button>
          )}
        </div>
      )}

      <footer className="soha-step-up-footer">
        {tr('Soha 安全验证 · MFA Step-Up', 'Soha Security · MFA Step-Up')}
      </footer>
    </AuthStageShell>
  )
}
