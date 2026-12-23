import { ContextFeedback } from '@/components/context-feedback'
import { localeText } from '@/i18n'
import { providerPortalMFA, requestPasskeyAssertion } from '@/features/provider-portal'
import { useInlineApiError } from '@/components/request-feedback'
import { usePreferencesStore } from '@/stores/preferences-store'
import type { MFACredential } from '@opensoha/contracts/gen/ts/sohaapi'
import { Button, Form, Input, Space, Spin, Typography } from 'antd'
import { useEffect, useRef, useState } from 'react'

export function DeviceStepUp({ onVerified }: { onVerified: () => void }) {
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const tr = (zh: string, en: string) => localeText(localeCode, zh, en)
  const [credentials, setCredentials] = useState<MFACredential[] | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const [pending, setPending] = useState(false)
  const [challenge, setChallenge] = useState<{
    id: string
    expiresAt: string
    recovery: boolean
  } | null>(null)
  const controller = useRef(new AbortController())
  const fence = useRef(false)
  useInlineApiError(error)
  useEffect(() => {
    const current = new AbortController()
    controller.current = current
    void providerPortalMFA.credentials().then(
      (items) => {
        if (!current.signal.aborted) setCredentials(items)
      },
      (cause: unknown) => {
        if (!current.signal.aborted)
          setError(
            cause instanceof Error
              ? cause
              : new Error(tr('无法读取验证方式', 'Unable to load verification methods')),
          )
      },
    )
    return () => current.abort()
  }, [])
  async function run(action: () => Promise<void>) {
    if (fence.current) return
    fence.current = true
    setPending(true)
    setError(null)
    try {
      await action()
    } catch (cause) {
      if (!controller.current.signal.aborted)
        setError(
          cause instanceof Error
            ? cause
            : new Error(tr('验证未完成，请重试', 'Verification failed, please try again')),
        )
    } finally {
      fence.current = false
      if (!controller.current.signal.aborted) setPending(false)
    }
  }
  const beginCode = (recovery: boolean) =>
    run(async () => {
      const result = recovery
        ? await providerPortalMFA.beginRecovery()
        : await providerPortalMFA.beginTOTP()
      if ('provisioningUri' in result && result.provisioningUri)
        throw new Error(tr('请使用已注册的验证方式', 'Please use an enrolled verification method'))
      if (!controller.current.signal.aborted)
        setChallenge({ id: result.challengeId, expiresAt: result.expiresAt, recovery })
    })
  const passkey = () =>
    run(async () => {
      const options = await providerPortalMFA.beginPasskey()
      if (controller.current.signal.aborted) return
      const response = await requestPasskeyAssertion(options, controller.current.signal)
      if (!response) return
      const result = await providerPortalMFA.verifyPasskey(options.challengeId, response)
      if (!result.verified)
        throw new Error(tr('Passkey 验证未通过', 'Passkey verification failed'))
      if (!controller.current.signal.aborted) onVerified()
    })
  return (
    <section aria-label={tr('安全验证', 'Security verification')}>
      <Typography.Paragraph>
        {tr(
          '使用已有验证方式完成安全验证，然后重新核对登录请求。',
          'Complete security verification using an enrolled method, then review the sign-in request.',
        )}
      </Typography.Paragraph>
      {error ? (
        <ContextFeedback
          showIcon
          type="error"
          title={tr('验证未完成', 'Verification incomplete')}
          description={error.message}
        />
      ) : null}
      {credentials === null ? (
        <Spin description={tr('正在读取验证方式', 'Loading verification methods')} />
      ) : (
        <Space wrap>
          {credentials.some((item) => item.type === 'totp') ? (
            <Button disabled={pending} onClick={() => void beginCode(false)}>
              {tr('使用认证器', 'Use authenticator')}
            </Button>
          ) : null}
          {credentials.some((item) => item.type === 'webauthn') ? (
            <Button
              disabled={pending || !window.PublicKeyCredential || !navigator.credentials}
              onClick={() => void passkey()}
            >
              {tr('使用 Passkey', 'Use Passkey')}
            </Button>
          ) : null}
          <Button disabled={pending} onClick={() => void beginCode(true)}>
            {tr('使用恢复码', 'Use recovery code')}
          </Button>
        </Space>
      )}
      {challenge ? (
        <Form
          key={challenge.id}
          layout="vertical"
          onFinish={({ response }: { response: string }) =>
            void run(async () => {
              if (Date.parse(challenge.expiresAt) <= Date.now()) {
                setChallenge(null)
                throw new Error(
                  tr(
                    '验证挑战已过期，请重新选择验证方式',
                    'Verification challenge expired; please choose a method again',
                  ),
                )
              }
              const result = await providerPortalMFA.verify(challenge.id, response.trim())
              if (!result.verified) throw new Error(tr('验证未通过', 'Verification failed'))
              if (!controller.current.signal.aborted) {
                setChallenge(null)
                onVerified()
              }
            })
          }
        >
          <Form.Item
            label={
              challenge.recovery
                ? tr('恢复码', 'Recovery code')
                : tr('认证器验证码', 'Authenticator code')
            }
            name="response"
            rules={[{ required: true, message: tr('请输入验证码', 'Enter the verification code') }]}
          >
            <Input autoComplete="off" maxLength={challenge.recovery ? 128 : 6} disabled={pending} />
          </Form.Item>
          <Button type="primary" htmlType="submit" loading={pending}>
            {tr('验证', 'Verify')}
          </Button>
        </Form>
      ) : null}
    </section>
  )
}
