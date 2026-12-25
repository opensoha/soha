import { ContextFeedback } from '@/components/context-feedback'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { OperationFeedback, ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { identityRuntimeQueries } from '@/features/identity'
import {
  decodeBase64Url,
  encodeBase64Url,
  providerPortalMFA,
  providerPortalMutations,
  providerPortalQueries,
  requestPasskeyAssertion,
} from '@/features/provider-portal'
import { localeText, useI18n } from '@/i18n'
import { isApiError } from '@/services/api-error'
import { appBrowserPath } from '@/utils/app-base'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import {
  ArrowLeftOutlined,
  KeyOutlined,
  LockOutlined,
  SafetyCertificateOutlined,
} from '@ant-design/icons'
import type {
  MFAEnrollmentChallenge,
  MFARecoveryChallenge,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Empty, Input, Modal, Popconfirm, Space, Spin, Tag, Typography } from 'antd'
import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { normalizeLocalReturnTo, shouldUseDocumentNavigation } from './return-to'

const { Text } = Typography

export interface AccountMfaPanelProps {
  returnTo?: string | null
}

function credentialTypeLabel(type: string, localeCode: 'zh_CN' | 'en_US') {
  if (type === 'totp') return localeText(localeCode, '认证器 (TOTP)', 'Authenticator (TOTP)')
  if (type === 'webauthn' || type === 'passkey') {
    return localeText(localeCode, '通行密钥 (Passkey)', 'Passkey')
  }
  return type
}

export function AccountMfaPanel({ returnTo }: AccountMfaPanelProps) {
  const { localeCode } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const text = (zh: string, en: string) => localeText(localeCode, zh, en)
  const safeReturnTo = returnTo ? normalizeLocalReturnTo(returnTo) : ''

  const runtimeQuery = useQuery(identityRuntimeQueries.capabilities())
  const runtime = readableQueryData(runtimeQuery)
  const mfaAvailable = Boolean(
    runtime?.totp?.available || runtime?.webauthn?.available || runtime?.recoveryCodes?.available,
  )
  const credentialsQuery = useQuery(providerPortalQueries.mfaCredentials(mfaAvailable))

  const readDenied = queryAccessDenied(runtimeQuery) || queryAccessDenied(credentialsQuery)
  const sensitiveGeneration = useRef(0)
  const [totpChallenge, setTOTPChallenge] = useState<MFAEnrollmentChallenge | null>(null)
  const [totpCode, setTOTPCode] = useState('')
  const [stepUpOpen, setStepUpOpen] = useState(false)
  const [stepUpCode, setStepUpCode] = useState('')
  const [recoveryChallenge, setRecoveryChallenge] = useState<MFARecoveryChallenge | null>(null)
  const [recoveryCode, setRecoveryCode] = useState('')
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([])
  const [nativeError, setNativeError] = useState<Error | null>(null)
  const [nativePending, setNativePending] = useState(false)
  const [stepUpSucceeded, setStepUpSucceeded] = useState(false)
  const nativeFence = useRef(false)

  const revokeMutation = useOperationMutation(
    providerPortalMutations.revokeMFACredential(queryClient),
    {
      label: ['撤销 MFA 凭据', 'Revoke MFA credential'],
      target: (id) => id,
    },
  )
  const beginTOTPMutation = useOperationMutation(
    {
      mutationKey: providerPortalMutations.beginTOTPEnrollment().mutationKey,
      gcTime: 0,
      mutationFn: async () => {
        const generation = sensitiveGeneration.current
        const challenge = await providerPortalMFA.beginTOTP()
        if (generation === sensitiveGeneration.current) setTOTPChallenge(challenge)
        return challenge.challengeId
      },
    },
    {
      label: ['创建 TOTP 注册挑战', 'Begin TOTP enrollment'],
      target: () => text('当前账户', 'Current account'),
      receipt: () => ({
        message: text('注册挑战已创建', 'Enrollment challenge created'),
        evidence: text(
          '完成动态码验证后才会正式绑定。',
          'Authenticator is bound after verification.',
        ),
      }),
    },
  )
  const verifyMutation = useOperationMutation(
    { ...providerPortalMutations.verifyMFAChallenge(queryClient), gcTime: 0 },
    {
      label: ['验证 MFA 挑战', 'Verify MFA challenge'],
      target: (v) => v.challengeId,
      receipt: () => ({
        message: text('MFA 验证已通过', 'MFA verification passed'),
        evidence: text('请核对当前已绑定凭据列表。', 'Check your bound credentials below.'),
      }),
    },
  )
  const beginRecoveryMutation = useOperationMutation(
    {
      mutationKey: providerPortalMutations.beginRecoveryChallenge().mutationKey,
      gcTime: 0,
      mutationFn: async () => {
        const generation = sensitiveGeneration.current
        const challenge = await providerPortalMFA.beginRecovery()
        if (generation === sensitiveGeneration.current) setRecoveryChallenge(challenge)
        return challenge.challengeId
      },
    },
    {
      label: ['创建恢复码挑战', 'Begin recovery challenge'],
      target: () => text('当前账户', 'Current account'),
    },
  )
  const beginWebAuthnMutation = useOperationMutation(
    { ...providerPortalMutations.beginWebAuthnEnrollment(), gcTime: 0 },
    {
      label: ['创建 Passkey 注册挑战', 'Begin passkey enrollment'],
      target: () => text('当前账户', 'Current account'),
    },
  )
  const authenticateWebAuthnMutation = useOperationMutation(
    { ...providerPortalMutations.beginWebAuthnAuthentication(), gcTime: 0 },
    {
      label: ['创建 Passkey 验证挑战', 'Begin passkey verification'],
      target: () => text('当前账户', 'Current account'),
    },
  )
  const verifyWebAuthnMutation = useOperationMutation(
    { ...providerPortalMutations.verifyWebAuthnChallenge(queryClient), gcTime: 0 },
    {
      label: ['验证 Passkey 挑战', 'Verify passkey challenge'],
      target: (v) => v.challengeId,
    },
  )
  const stepUpTOTPMutation = useOperationMutation(
    {
      mutationKey: ['provider-portal', 'mfa', 'step-up', 'totp'],
      gcTime: 0,
      mutationFn: async (code: string) => providerPortalMFA.stepUp({ method: 'totp', code }),
      onSuccess: async () => {
        setStepUpSucceeded(true)
        await queryClient.invalidateQueries({
          queryKey: providerPortalQueries.bootstrap().queryKey,
        })
      },
    },
    {
      label: ['验证已有认证器', 'Verify authenticator'],
      target: () => text('当前会话', 'Current session'),
      receipt: () => ({
        message: text('当前会话已完成认证器二次验证', 'Session verified with authenticator'),
        evidence: text(
          '可用于访问要求二次验证的受保护应用。',
          'You can now continue to protected applications.',
        ),
      }),
    },
  )
  const recoveryMutation = useOperationMutation(
    {
      mutationKey: providerPortalMutations.regenerateRecoveryCodes().mutationKey,
      gcTime: 0,
      mutationFn: async () => {
        const generation = sensitiveGeneration.current
        const result = await providerPortalMFA.regenerateRecoveryCodes()
        if (generation === sensitiveGeneration.current) setRecoveryCodes(result.codes)
        return result.codes.length
      },
    },
    {
      label: ['重新生成恢复码', 'Regenerate recovery codes'],
      target: () => text('当前账户', 'Current account'),
      receipt: (count) => ({
        message: text(`已生成 ${count} 个恢复码`, `Generated ${count} recovery codes`),
        evidence: text('敏感值仅本次展示，请妥善保管。', 'Shown once; store them securely.'),
      }),
    },
  )

  const credentials =
    credentialsQuery.isEnabled === false ? undefined : readableQueryData(credentialsQuery)
  const hasAnyCredential = Boolean(credentials?.length)
  const hasTOTPCredential = Boolean(credentials?.some((item) => item.type === 'totp'))
  const denied =
    readDenied ||
    [
      revokeMutation,
      beginTOTPMutation,
      verifyMutation,
      beginRecoveryMutation,
      beginWebAuthnMutation,
      authenticateWebAuthnMutation,
      verifyWebAuthnMutation,
      recoveryMutation,
    ].some(queryAccessDenied)
  const blocked =
    nativePending ||
    denied ||
    [
      revokeMutation,
      beginTOTPMutation,
      verifyMutation,
      beginRecoveryMutation,
      beginWebAuthnMutation,
      authenticateWebAuthnMutation,
      verifyWebAuthnMutation,
      recoveryMutation,
    ].some((m) => m.blocked)

  useEffect(() => {
    if (!denied) return
    sensitiveGeneration.current += 1
    setTOTPChallenge(null)
    setTOTPCode('')
    setStepUpOpen(false)
    setStepUpCode('')
    setRecoveryChallenge(null)
    setRecoveryCode('')
    setRecoveryCodes([])
    setNativeError(null)
  }, [denied])

  useEffect(
    () => () => {
      sensitiveGeneration.current += 1
    },
    [],
  )

  const enrollWebAuthn = async () => {
    if (blocked || nativeFence.current || !window.PublicKeyCredential || !navigator.credentials) {
      return
    }
    const generation = sensitiveGeneration.current
    nativeFence.current = true
    setNativePending(true)
    setNativeError(null)
    try {
      const options = await beginWebAuthnMutation.mutateAsync()
      if (generation !== sensitiveGeneration.current) return
      const credential = (await navigator.credentials.create({
        publicKey: {
          challenge: decodeBase64Url(options.challenge),
          rp: { id: options.rpId, name: options.rpName },
          user: {
            id: decodeBase64Url(options.userId),
            name: options.userName,
            displayName: options.userName,
          },
          pubKeyCredParams: options.algorithms.map((alg) => ({ alg, type: 'public-key' })),
          timeout: options.timeoutMilliseconds,
          excludeCredentials: options.excludeCredentialIds?.map((id) => ({
            id: decodeBase64Url(id),
            type: 'public-key',
          })),
        },
      })) as PublicKeyCredential | null
      if (!credential || generation !== sensitiveGeneration.current) return
      const response = credential.response as AuthenticatorAttestationResponse
      await verifyWebAuthnMutation.mutateAsync({
        challengeId: options.challengeId,
        response: {
          credentialId: credential.id,
          clientDataJSON: encodeBase64Url(response.clientDataJSON),
          attestationObject: encodeBase64Url(response.attestationObject),
        },
      })
      void credentialsQuery.refetch()
    } catch (error) {
      if (!isApiError(error)) {
        setNativeError(
          error instanceof Error
            ? error
            : new Error(text('Passkey 注册失败', 'Passkey registration failed')),
        )
      }
    } finally {
      nativeFence.current = false
      setNativePending(false)
    }
  }

  const authenticateWebAuthn = async () => {
    if (blocked || nativeFence.current || !window.PublicKeyCredential || !navigator.credentials) {
      return
    }
    const generation = sensitiveGeneration.current
    nativeFence.current = true
    setNativePending(true)
    setNativeError(null)
    try {
      const options = await authenticateWebAuthnMutation.mutateAsync({ purpose: 'step_up' })
      if (generation !== sensitiveGeneration.current) return
      const response = await requestPasskeyAssertion(options)
      if (!response || generation !== sensitiveGeneration.current) return
      await verifyWebAuthnMutation.mutateAsync({ challengeId: options.challengeId, response })
      setStepUpSucceeded(true)
    } catch (error) {
      if (!isApiError(error)) {
        setNativeError(
          error instanceof Error
            ? error
            : new Error(text('Passkey 验证失败', 'Passkey verification failed')),
        )
      }
    } finally {
      nativeFence.current = false
      setNativePending(false)
    }
  }

  return (
    <div className="soha-profile-mfa-panel">
      {safeReturnTo ? (
        <ContextFeedback
          showIcon
          type={stepUpSucceeded || hasAnyCredential ? 'success' : 'info'}
          title={
            stepUpSucceeded
              ? text('二次验证已完成', 'Verification completed')
              : text('完成多因素认证后可返回原应用', 'Return after configuring MFA')
          }
          description={text(
            '请先绑定或验证认证器 / Passkey，完成后点击右侧按钮返回之前的页面。',
            'Bind or verify an authenticator or passkey, then return to your previous page.',
          )}
          action={
            <Button
              size="small"
              type="primary"
              icon={<ArrowLeftOutlined />}
              onClick={() => {
                if (shouldUseDocumentNavigation(safeReturnTo)) {
                  window.location.assign(appBrowserPath(safeReturnTo))
                  return
                }
                navigate(safeReturnTo)
              }}
            >
              {text('返回原页面', 'Return')}
            </Button>
          }
        />
      ) : null}

      <ReadFeedback query={runtimeQuery} label={text('MFA 运行能力', 'MFA runtime')} />
      {!readDenied ? (
        <>
          {revokeMutation.feedback}
          {beginTOTPMutation.feedback}
          {beginRecoveryMutation.feedback}
          {beginWebAuthnMutation.feedback}
          {authenticateWebAuthnMutation.feedback}
          {verifyWebAuthnMutation.feedback}
          {recoveryMutation.feedback}
          {!totpChallenge && !recoveryChallenge ? verifyMutation.feedback : null}
          <OperationFeedback
            label={text('浏览器 Passkey 验证', 'Browser passkey verification')}
            pending={nativePending}
            error={nativeError}
            readOnly
          />
        </>
      ) : null}

      {runtimeQuery.isPending ? (
        <Spin size="small" />
      ) : !runtime ? null : !mfaAvailable ? (
        <ContextFeedback
          showIcon
          type="warning"
          title={text('MFA 服务当前不可用', 'MFA runtime unavailable')}
          description={text(
            '当前服务端未启用可用的多因素认证挑战能力。',
            'This server has no usable MFA challenge runtime.',
          )}
        />
      ) : (
        <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
          <div className="soha-profile-mfa-header">
            <Space size={8} wrap>
              <Tag color={hasAnyCredential ? 'success' : 'default'} icon={<LockOutlined />}>
                {hasAnyCredential
                  ? text(
                      `已绑定 ${credentials?.length ?? 0} 个验证方式`,
                      `${credentials?.length ?? 0} bound`,
                    )
                  : text('未启用 MFA', 'MFA not enabled')}
              </Tag>
            </Space>
            <Space wrap size={8}>
              <Button
                size="small"
                disabled={blocked || !runtime?.totp?.available}
                loading={beginTOTPMutation.isPending}
                onClick={() => beginTOTPMutation.mutate(undefined)}
              >
                {text('绑定认证器', 'Add authenticator')}
              </Button>
              {hasTOTPCredential ? (
                <Button
                  size="small"
                  disabled={blocked || !runtime?.totp?.available}
                  icon={<SafetyCertificateOutlined />}
                  loading={stepUpTOTPMutation.isPending}
                  onClick={() => {
                    setStepUpCode('')
                    setStepUpOpen(true)
                  }}
                >
                  {text('验证认证器', 'Verify authenticator')}
                </Button>
              ) : null}
              <Button
                size="small"
                disabled={
                  blocked ||
                  !runtime?.webauthn?.available ||
                  !window.PublicKeyCredential ||
                  !navigator.credentials
                }
                loading={beginWebAuthnMutation.isPending || verifyWebAuthnMutation.isPending}
                onClick={() => void enrollWebAuthn()}
              >
                {text('绑定 Passkey', 'Add passkey')}
              </Button>
              <Button
                size="small"
                disabled={
                  blocked ||
                  !runtime?.webauthn?.available ||
                  !runtime?.stepUp?.available ||
                  !window.PublicKeyCredential ||
                  !navigator.credentials
                }
                loading={authenticateWebAuthnMutation.isPending || verifyWebAuthnMutation.isPending}
                onClick={() => void authenticateWebAuthn()}
              >
                {text('验证 Passkey', 'Verify passkey')}
              </Button>
              <Popconfirm
                title={text('重新生成恢复码？', 'Generate new recovery codes?')}
                description={text(
                  '之前生成的恢复码将立即失效。',
                  'Previously generated recovery codes will stop working.',
                )}
                onConfirm={() => recoveryMutation.mutate(undefined)}
              >
                <Button
                  size="small"
                  disabled={blocked || !runtime?.recoveryCodes?.available}
                  loading={recoveryMutation.isPending}
                >
                  {text('生成恢复码', 'Recovery codes')}
                </Button>
              </Popconfirm>
              <Button
                size="small"
                disabled={blocked || !runtime?.recoveryCodes?.available}
                icon={<KeyOutlined />}
                loading={beginRecoveryMutation.isPending}
                onClick={() => beginRecoveryMutation.mutate(undefined)}
              >
                {text('使用恢复码', 'Use recovery code')}
              </Button>
            </Space>
          </div>

          <ReadFeedback
            query={credentialsQuery}
            label={text('MFA 凭据', 'MFA credentials')}
            canRead={credentialsQuery.isEnabled}
          />
          {credentialsQuery.isLoading ? (
            <Spin size="small" />
          ) : credentialsQuery.isError && !credentials ? null : credentials?.length ? (
            <ul className="soha-profile-mfa-cred-list">
              {credentials.map((credential) => (
                <li key={credential.id} className="soha-profile-mfa-cred-item">
                  <div className="soha-profile-mfa-cred-meta">
                    <Text strong>{credential.displayName}</Text>
                    <Text type="secondary">
                      {`${credentialTypeLabel(credential.type, localeCode)} · ${formatDateTime(credential.lastUsedAt || credential.createdAt)}`}
                    </Text>
                  </div>
                  <Popconfirm
                    title={text('撤销此 MFA 凭据？', 'Revoke this credential?')}
                    onConfirm={() => revokeMutation.mutate(credential.id)}
                  >
                    <Button danger size="small" disabled={blocked}>
                      {text('撤销', 'Revoke')}
                    </Button>
                  </Popconfirm>
                </li>
              ))}
            </ul>
          ) : (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={text('尚未绑定多因素认证凭据', 'No MFA credentials bound')}
            />
          )}
        </Space>
      )}

      <SplitInspector
        ariaLabel={text('绑定认证器', 'Register authenticator')}
        dataTestId="mfa-totp-enroll-inspector"
        destroyOnHidden
        open={!denied && Boolean(totpChallenge)}
        title={text('绑定认证器 (TOTP)', 'Register authenticator')}
        width={420}
        onClose={() => {
          if (blocked) return
          setTOTPChallenge(null)
          setTOTPCode('')
        }}
        footer={
          <Space>
            <Button
              disabled={blocked}
              onClick={() => {
                setTOTPChallenge(null)
                setTOTPCode('')
              }}
            >
              {text('取消', 'Cancel')}
            </Button>
            <Button
              type="primary"
              disabled={blocked || totpCode.trim().length < 6}
              loading={verifyMutation.isPending}
              onClick={() =>
                totpChallenge &&
                verifyMutation.mutate(
                  { challengeId: totpChallenge.challengeId, response: totpCode.trim() },
                  {
                    onSuccess: () => {
                      setTOTPChallenge(null)
                      setTOTPCode('')
                      void credentialsQuery.refetch()
                    },
                  },
                )
              }
            >
              {text('确认绑定', 'Verify & bind')}
            </Button>
          </Space>
        }
      >
        <Space orientation="vertical" size={16} style={{ width: '100%' }}>
          {verifyMutation.feedback}
          <ContextFeedback
            showIcon
            type="info"
            title={text('在认证器应用中扫描或导入以下密钥 URI', 'Import this provisioning URI')}
            description={<Text copyable>{totpChallenge?.provisioningUri}</Text>}
          />
          <div>
            <Text type="secondary" style={{ display: 'block', marginBottom: 8 }}>
              {text('输入认证器显示的 6 位动态码：', 'Enter the 6-digit code:')}
            </Text>
            <Input.OTP disabled={blocked} length={6} value={totpCode} onChange={setTOTPCode} />
          </div>
        </Space>
      </SplitInspector>

      <SplitInspector
        ariaLabel={text('验证已有认证器', 'Verify authenticator')}
        dataTestId="mfa-step-up-inspector"
        destroyOnHidden
        open={stepUpOpen}
        title={text('验证已有认证器（二次验证）', 'Verify authenticator (Step-Up)')}
        width={400}
        onClose={() => {
          setStepUpOpen(false)
          setStepUpCode('')
        }}
        footer={
          <Space>
            <Button
              onClick={() => {
                setStepUpOpen(false)
                setStepUpCode('')
              }}
            >
              {text('取消', 'Cancel')}
            </Button>
            <Button
              type="primary"
              disabled={!stepUpCode.trim()}
              loading={stepUpTOTPMutation.isPending}
              onClick={() =>
                stepUpTOTPMutation.mutate(stepUpCode.trim(), {
                  onSuccess: () => {
                    setStepUpOpen(false)
                    setStepUpCode('')
                  },
                })
              }
            >
              {text('验证', 'Verify')}
            </Button>
          </Space>
        }
      >
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          {stepUpTOTPMutation.feedback}
          <Text type="secondary">
            {text(
              '请输入已绑定认证器应用显示的 6 位动态验证码以升级当前会话。',
              'Enter the 6-digit code from your authenticator app to elevate this session.',
            )}
          </Text>
          <Input
            aria-label={text('认证器 6 位动态码', 'Authenticator 6-digit code')}
            autoComplete="one-time-code"
            maxLength={12}
            placeholder={text('例如 123456', 'e.g. 123456')}
            value={stepUpCode}
            onChange={(event) => setStepUpCode(event.target.value)}
          />
        </Space>
      </SplitInspector>

      <SplitInspector
        ariaLabel={text('使用恢复码', 'Use recovery code')}
        dataTestId="mfa-recovery-verify-inspector"
        destroyOnHidden
        open={!denied && Boolean(recoveryChallenge)}
        title={text('使用恢复码', 'Use recovery code')}
        width={400}
        onClose={() => {
          if (blocked) return
          setRecoveryChallenge(null)
          setRecoveryCode('')
        }}
        footer={
          <Space>
            <Button
              disabled={blocked}
              onClick={() => {
                setRecoveryChallenge(null)
                setRecoveryCode('')
              }}
            >
              {text('取消', 'Cancel')}
            </Button>
            <Button
              type="primary"
              disabled={blocked || recoveryCode.trim().length < 16}
              loading={verifyMutation.isPending}
              onClick={() =>
                recoveryChallenge &&
                verifyMutation.mutate(
                  { challengeId: recoveryChallenge.challengeId, response: recoveryCode.trim() },
                  {
                    onSuccess: () => {
                      setRecoveryChallenge(null)
                      setRecoveryCode('')
                    },
                  },
                )
              }
            >
              {text('验证', 'Verify')}
            </Button>
          </Space>
        }
      >
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          {verifyMutation.feedback}
          <Text type="secondary">
            {text(
              '输入一个未使用的恢复码完成当前会话验证。',
              'Enter an unused recovery code to verify this session.',
            )}
          </Text>
          <Input
            aria-label={text('恢复码', 'Recovery code')}
            disabled={blocked}
            autoComplete="one-time-code"
            maxLength={17}
            placeholder="XXXXXXXX-XXXXXXXX"
            value={recoveryCode}
            onChange={(event) => setRecoveryCode(event.target.value)}
          />
        </Space>
      </SplitInspector>

      <Modal
        styles={operationModalStyles}
        style={viewportModalStyle}
        cancelButtonProps={{ style: { display: 'none' } }}
        destroyOnHidden
        okText={text('我已保存', 'I have saved them')}
        onOk={() => setRecoveryCodes([])}
        onCancel={() => setRecoveryCodes([])}
        open={!denied && recoveryCodes.length > 0}
        title={text('恢复码（仅展示一次）', 'Recovery codes')}
      >
        <ContextFeedback
          showIcon
          type="warning"
          title={text('明文仅展示一次', 'Shown once')}
          description={text(
            '请将这些恢复码妥善保存在安全位置，每个恢复码仅可使用一次。',
            'Store these codes securely. Each code can be used only once.',
          )}
        />
        <ul className="soha-list-panel">
          {recoveryCodes.map((code) => (
            <li key={code} className="soha-list-row">
              <Text code copyable>
                {code}
              </Text>
            </li>
          ))}
        </ul>
      </Modal>
    </div>
  )
}
