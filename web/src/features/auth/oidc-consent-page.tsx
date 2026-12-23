import { ContextFeedback } from '@/components/context-feedback'
import { useInlineApiError } from '@/components/request-feedback'
import { isApiError } from '@/services/api-error'
import { useAuthStore } from '@/stores/auth-store'
import {
  CheckCircleOutlined,
  ExclamationCircleOutlined,
  GlobalOutlined,
  UserOutlined,
} from '@ant-design/icons'
import { Button, Spin, Tag } from 'antd'
import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { restoreAuthSession } from './auth-api'
import { AuthStageBrandMark, AuthStageDualBrandMark, AuthStageShell } from './auth-stage-shell'
import {
  captureOIDCConsentToken,
  clearOIDCConsentToken,
  decideOIDCConsent,
  describeOIDCScope,
  inspectOIDCConsent,
  type OIDCConsentDecisionResult,
  type OIDCConsentView,
} from './oidc-consent-api'
import './oidc-consent-page.css'

function submitFormPost(actionUri: string, fields: Record<string, string>) {
  const form = document.createElement('form')
  form.method = 'POST'
  form.action = actionUri
  form.style.display = 'none'
  Object.entries(fields).forEach(([key, value]) => {
    const input = document.createElement('input')
    input.type = 'hidden'
    input.name = key
    input.value = value
    form.appendChild(input)
  })
  document.body.appendChild(form)
  form.submit()
  form.remove()
}

export function OIDCConsentPage({
  redirect = (url: string) => window.location.assign(url),
  formPost = submitFormPost,
}: {
  redirect?: (url: string) => void
  formPost?: (actionUri: string, fields: Record<string, string>) => void
} = {}) {
  const navigate = useNavigate()
  const accessToken = useAuthStore((state) => state.accessToken)
  const [token] = useState(captureOIDCConsentToken)
  const [auth, setAuth] = useState<'checking' | 'ready' | 'login' | 'unavailable'>(
    accessToken ? 'ready' : 'checking',
  )
  const [consent, setConsent] = useState<OIDCConsentView | null>(null)
  const [loading, setLoading] = useState(false)
  const [submitting, setSubmitting] = useState<'approve' | 'deny' | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const [done, setDone] = useState<'approved' | 'denied' | null>(null)
  const activeRef = useRef(true)
  useInlineApiError(error)

  useEffect(() => {
    activeRef.current = true
    return () => {
      activeRef.current = false
    }
  }, [])

  useEffect(() => {
    let cancelled = false
    if (accessToken) {
      setAuth('ready')
      return
    }
    setAuth('checking')
    void restoreAuthSession().then((status) => {
      if (cancelled) return
      setAuth(
        status === 'authenticated'
          ? 'ready'
          : status === 'unauthenticated'
            ? 'login'
            : 'unavailable',
      )
    })
    return () => {
      cancelled = true
    }
  }, [accessToken])

  useEffect(() => {
    if (token && Date.now() < token.expiresAt && auth === 'login') {
      navigate('/login?return_to=%2Foauth2%2Fconsent', { replace: true })
    }
  }, [token, auth, navigate])

  useEffect(() => {
    if (!token || auth !== 'ready' || consent || done || Date.now() >= token.expiresAt) return
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    void inspectOIDCConsent(token.value, controller.signal)
      .then((view) => {
        if (controller.signal.aborted || !activeRef.current) return
        setConsent(view)
      })
      .catch((cause) => {
        if (controller.signal.aborted || !activeRef.current) return
        const failure = cause instanceof Error ? cause : new Error('无法读取授权请求')
        setError(failure)
        if (isApiError(failure) && [401, 409, 410].includes(failure.status)) {
          clearOIDCConsentToken()
        }
      })
      .finally(() => {
        if (activeRef.current && !controller.signal.aborted) {
          setLoading(false)
        }
      })
    return () => controller.abort()
  }, [token, auth, consent, done])

  const completeDecision = (result: OIDCConsentDecisionResult) => {
    clearOIDCConsentToken()
    setDone(result.status)
    if (result.responseMode === 'form_post' && result.actionUri && result.formFields) {
      formPost(result.actionUri, result.formFields)
      return
    }
    if (result.redirectUrl) {
      redirect(result.redirectUrl)
    }
  }

  const handleDecision = async (decision: 'approve' | 'deny') => {
    if (!token || submitting) return
    setSubmitting(decision)
    setError(null)
    try {
      const result = await decideOIDCConsent({ consentToken: token.value, decision })
      if (!activeRef.current) return
      completeDecision(result)
    } catch (cause) {
      if (!activeRef.current) return
      const failure = cause instanceof Error ? cause : new Error('提交授权决定失败，请重试')
      setError(failure)
      if (isApiError(failure) && [401, 409, 410].includes(failure.status)) {
        clearOIDCConsentToken()
      }
    } finally {
      if (activeRef.current) {
        setSubmitting(null)
      }
    }
  }

  const previousScopes = new Set(consent?.previouslyGrantedScopes ?? [])
  const hasPreviousGrant = previousScopes.size > 0
  const expired = Boolean(!token || Date.now() >= token.expiresAt)

  return (
    <AuthStageShell ariaLabelledBy="oidc-consent-title">
      {consent ? (
        <AuthStageDualBrandMark
          appName={consent.applicationName}
          appIconUrl={consent.applicationIconUrl}
        />
      ) : (
        <AuthStageBrandMark />
      )}

      {done ? (
        <header className="soha-oidc-consent-heading" aria-live="polite">
          <h1 id="oidc-consent-title">{done === 'approved' ? '授权已确认' : '已拒绝授权'}</h1>
          <p>
            {done === 'approved'
              ? '正在返回目标应用，如未自动跳转请关闭此页面后重试。'
              : '正在返回目标应用并告知本次请求已取消。'}
          </p>
        </header>
      ) : expired ? (
        <>
          <header className="soha-oidc-consent-heading">
            <h1 id="oidc-consent-title">授权请求已过期或无效</h1>
            <p>请返回目标应用重新发起 Soha 登录授权。</p>
          </header>
          <Button block onClick={() => navigate('/', { replace: true })}>
            返回首页
          </Button>
        </>
      ) : auth === 'checking' || loading ? (
        <div className="soha-oidc-consent-loading" role="status">
          <Spin />
          <span>正在核验授权请求…</span>
        </div>
      ) : auth === 'unavailable' ? (
        <ContextFeedback
          showIcon
          type="warning"
          title="暂时无法检查登录状态"
          action={<Button onClick={() => window.location.reload()}>重新检查</Button>}
        />
      ) : !consent ? (
        <ContextFeedback
          showIcon
          icon={<ExclamationCircleOutlined />}
          type="error"
          title="无法继续授权"
          description={error?.message || '授权请求不可用，请返回目标应用重新发起。'}
        />
      ) : (
        <>
          <header className="soha-oidc-consent-heading">
            <h1 id="oidc-consent-title">允许 {consent.applicationName} 访问你的 Soha 账号？</h1>
            {consent.applicationDescription ? <p>{consent.applicationDescription}</p> : null}
            <div className="soha-oidc-consent-host">
              <GlobalOutlined aria-hidden="true" />
              <span>授权后将跳转至 {consent.redirectHost}</span>
            </div>
          </header>

          {error ? (
            <ContextFeedback showIcon type="error" title="授权未完成" description={error.message} />
          ) : null}

          <div className="soha-oidc-consent-account">
            <div className="soha-oidc-consent-account-main">
              <span className="soha-oidc-consent-account-icon" aria-hidden="true">
                <UserOutlined />
              </span>
              <span className="soha-oidc-consent-account-meta">
                <strong>{consent.user.displayName || consent.user.userName}</strong>
                <span>{consent.user.email || consent.user.userName}</span>
              </span>
            </div>
          </div>

          <div className="soha-oidc-consent-scopes">
            <div className="soha-oidc-consent-scopes-title">该应用申请获取以下信息与权限：</div>
            <ul className="soha-oidc-consent-scope-list">
              {consent.requestedScopes.map((scope) => {
                const meta = describeOIDCScope(scope)
                const isNewScope = hasPreviousGrant && !previousScopes.has(scope)
                return (
                  <li key={scope} className="soha-oidc-consent-scope-item">
                    <CheckCircleOutlined className="soha-oidc-consent-scope-check" aria-hidden="true" />
                    <span className="soha-oidc-consent-scope-text">
                      <span className="soha-oidc-consent-scope-label">
                        <span>{meta.label}</span>
                        <code>{scope}</code>
                        {isNewScope ? <Tag color="blue">新增</Tag> : null}
                      </span>
                      <span className="soha-oidc-consent-scope-desc">{meta.description}</span>
                    </span>
                  </li>
                )
              })}
            </ul>
          </div>

          <div className="soha-oidc-consent-actions">
            <Button
              type="primary"
              size="large"
              block
              loading={submitting === 'approve'}
              disabled={Boolean(submitting)}
              onClick={() => void handleDecision('approve')}
            >
              允许授权
            </Button>
            <Button
              type="text"
              size="large"
              block
              loading={submitting === 'deny'}
              disabled={Boolean(submitting)}
              onClick={() => void handleDecision('deny')}
            >
              拒绝
            </Button>
          </div>

          <p className="soha-oidc-consent-note">
            授权后可随时在「个人设置 · 登录会话 · 已授权应用」中撤销。
          </p>
        </>
      )}

      <footer className="soha-oidc-consent-footer">Soha 统一身份认证 · OAuth 2.0 / OIDC</footer>
    </AuthStageShell>
  )
}
