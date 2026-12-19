import { ContextFeedback } from '@/components/context-feedback'
import { providerPortalMFA, requestPasskeyAssertion } from '@/features/provider-portal'
import { isApiError } from '@/services/api-error'
import { LockOutlined, ReloadOutlined, SafetyCertificateOutlined } from '@ant-design/icons'
import type { MFACredential } from '@opensoha/contracts/gen/ts/sohaapi'
import { Button, Card, Form, Input, Space, Spin, Typography } from 'antd'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { normalizeLocalReturnTo, shouldUseDocumentNavigation } from './return-to'

const { Paragraph, Title } = Typography

export function StepUpPage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const rawReturnTo = searchParams.get('return_to') || searchParams.get('returnTo')
  const safeReturnTo = useMemo(
    () => normalizeLocalReturnTo(rawReturnTo) || '/portal',
    [rawReturnTo],
  )

  const [credentials, setCredentials] = useState<MFACredential[] | null>(null)
  const [mode, setMode] = useState<'totp' | 'recovery_code'>('totp')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [loadFailed, setLoadFailed] = useState<string | null>(null)
  const [loadAttempt, setLoadAttempt] = useState(0)
  const controller = useRef(new AbortController())

  useEffect(() => {
    const current = new AbortController()
    controller.current = current
    void providerPortalMFA.credentials().then(
      (items) => {
        if (current.signal.aborted) return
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
        setLoadFailed(cause instanceof Error ? cause.message : '无法加载安全验证方式，请重试')
      },
    )
    return () => current.abort()
  }, [loadAttempt, navigate])

  const completeNavigation = () => {
    if (shouldUseDocumentNavigation(safeReturnTo)) {
      window.location.assign(safeReturnTo)
      return
    }
    navigate(safeReturnTo, { replace: true })
  }

  const handleCodeSubmit = async ({ code }: { code: string }) => {
    setPending(true)
    setError(null)
    try {
      const result = await providerPortalMFA.stepUp({ method: mode, code: code.trim() })
      if (!result.verified) throw new Error('二次安全验证未通过，请重试')
      completeNavigation()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : '验证码错误或已失效，请重试')
    } finally {
      setPending(false)
    }
  }

  const handlePasskeyStepUp = async () => {
    if (!window.PublicKeyCredential || !navigator.credentials) {
      setError('当前浏览器不支持 Passkey 验证')
      return
    }
    setPending(true)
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
      if (!result.verified) throw new Error('Passkey 验证未通过')
      completeNavigation()
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Passkey 验证未完成，请重试')
    } finally {
      setPending(false)
    }
  }

  const hasTOTP = Boolean(credentials?.some((item) => item.type === 'totp'))
  const hasWebAuthn = Boolean(credentials?.some((item) => item.type === 'webauthn'))
  const hasAnyFactor = Boolean(credentials && credentials.length > 0)

  return (
    <main
      style={{
        minHeight: '100vh',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: 24,
      }}
    >
      <Card style={{ width: '100%', maxWidth: 460 }}>
        <Space orientation="vertical" size={16} style={{ width: '100%' }}>
          <Space size={10}>
            <LockOutlined style={{ fontSize: 22 }} />
            <Title level={4} style={{ margin: 0 }}>
              二次安全验证（MFA Step-Up）
            </Title>
          </Space>
          <Paragraph type="secondary" style={{ margin: 0 }}>
            目标应用要求当前会话完成多因素认证。验证完成后将自动返回原请求。
          </Paragraph>

          {error ? (
            <ContextFeedback showIcon type="error" title="验证未通过" description={error} />
          ) : null}

          {loadFailed ? (
            <Space orientation="vertical" size={12} style={{ width: '100%' }}>
              <ContextFeedback
                showIcon
                type="error"
                title="无法加载安全验证方式"
                description={loadFailed}
              />
              <Button
                icon={<ReloadOutlined />}
                onClick={() => {
                  setCredentials(null)
                  setLoadFailed(null)
                  setLoadAttempt((attempt) => attempt + 1)
                }}
              >
                重试
              </Button>
            </Space>
          ) : credentials === null ? (
            <div style={{ textAlign: 'center', padding: '24px 0' }}>
              <Spin description="正在读取已绑定的验证方式" />
            </div>
          ) : !hasAnyFactor ? (
            <Space orientation="vertical" size={12} style={{ width: '100%' }}>
              <ContextFeedback
                showIcon
                type="warning"
                title="尚未绑定多因素认证方式"
                description="请先前往安全设置绑定认证器（TOTP）或 Passkey，然后再重新访问目标应用。"
              />
              <Button
                type="primary"
                icon={<SafetyCertificateOutlined />}
                onClick={() =>
                  navigate(
                    `/portal/profile?tab=security&return_to=${encodeURIComponent(safeReturnTo)}`,
                  )
                }
              >
                前往绑定多因素认证
              </Button>
            </Space>
          ) : (
            <Space orientation="vertical" size={16} style={{ width: '100%' }}>
              {hasWebAuthn ? (
                <Button
                  block
                  size="large"
                  type={!hasTOTP ? 'primary' : 'default'}
                  disabled={pending || !window.PublicKeyCredential || !navigator.credentials}
                  loading={pending}
                  onClick={() => void handlePasskeyStepUp()}
                >
                  使用 Passkey 验证
                </Button>
              ) : null}

              {hasTOTP || mode === 'recovery_code' ? (
                <Form layout="vertical" onFinish={(values) => void handleCodeSubmit(values)}>
                  <Form.Item
                    label={mode === 'recovery_code' ? '恢复码' : '认证器 6 位动态码'}
                    name="code"
                    rules={[{ required: true, message: '请输入验证码' }]}
                  >
                    <Input
                      autoComplete="one-time-code"
                      disabled={pending}
                      maxLength={mode === 'recovery_code' ? 128 : 12}
                      placeholder={mode === 'recovery_code' ? '输入恢复码' : '例如 123456'}
                    />
                  </Form.Item>
                  <Space style={{ width: '100%', justifyContent: 'space-between' }}>
                    {mode === 'totp' || hasTOTP ? (
                      <Button
                        type="link"
                        style={{ padding: 0 }}
                        disabled={pending}
                        onClick={() =>
                          setMode((prev) => (prev === 'totp' ? 'recovery_code' : 'totp'))
                        }
                      >
                        {mode === 'totp' ? '改用恢复码验证' : '改用认证器验证'}
                      </Button>
                    ) : (
                      <span />
                    )}
                    <Button type="primary" htmlType="submit" loading={pending}>
                      验证并继续
                    </Button>
                  </Space>
                </Form>
              ) : (
                <Button type="link" style={{ padding: 0 }} onClick={() => setMode('recovery_code')}>
                  使用恢复码验证
                </Button>
              )}
            </Space>
          )}
        </Space>
      </Card>
    </main>
  )
}
