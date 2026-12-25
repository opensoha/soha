import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { useInlineApiError } from '@/components/request-feedback'
import { localeText, type LocaleCode } from '@/i18n'
import { isApiError } from '@/services/api-error'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { resolveThemeMode } from '@/theme/app-theme'
import { writeOutcomeUnknown } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import type { CLIDeviceDecisionRequest } from '@opensoha/contracts/gen/ts/sohaapi'
import { Button, Form, Input, Spin } from 'antd'
import type { FormInstance } from 'antd'
import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { restoreAuthSession } from './auth-api'
import { AuthStageBrandMark, AuthStageShell } from './auth-stage-shell'
import { cliAuthApi, desktopWebAuthApi, type DesktopWebConsentView, type DeviceAuthorizationConfirmation } from './cli-auth-api'
import { captureDeviceHandle, clearDeviceHandle, type DeviceClientID } from './device-handle'
import { DeviceStepUp } from './device-step-up'
import './cli-device-page.css'

type Phase = 'code' | 'confirm' | 'mfa' | 'uncertain' | 'approved' | 'denied' | 'closed' | 'expired'

interface ClientBrandCopy {
  connectTitle: string
  connectDesc: string
  confirmTitle: string
  confirmDesc: string
  missingTitle: string
  missingDesc: string
  approvedDesc: string
  deniedDesc: string
  expiredDesc: string
  lifetimeNote: string
  revokeNote: string
  requestTargetLabel: string
  standardModeLabel: string
  versionLabel: string
  approveButton: string
  disclaimerNote: string
  codeLabel: string
  footer: string
}

const CLIENT_BRAND_COPY: Record<LocaleCode, Record<DeviceClientID, ClientBrandCopy>> = {
  zh_CN: {
    'soha-cli': {
      connectTitle: '连接到 Soha CLI',
      connectDesc: '输入终端中显示的六位验证码以继续。',
      confirmTitle: '允许此终端登录？',
      confirmDesc: '请确认这是你刚刚发起登录的终端。',
      missingTitle: '请打开终端中的完整登录地址',
      missingDesc: '返回终端重新运行 soha login，然后打开本次提供的地址。',
      approvedDesc: '回到终端继续完成登录。你现在可以关闭此页面。',
      deniedDesc: '回到终端查看结果。需要登录时，请重新发起请求。',
      expiredDesc: '请回到终端重新发起登录，再打开新的登录地址。',
      lifetimeNote: '登录请求实际有效期以终端为准。',
      revokeNote: '需要撤销登录？前往个人中心的 CLI 会话。',
      requestTargetLabel: '请求登录的终端',
      standardModeLabel: '标准终端会话',
      versionLabel: 'CLI 版本',
      approveButton: '批准此终端登录',
      disclaimerNote: '终端名称由请求方提供。仅批准你本人发起的请求。',
      codeLabel: '终端显示的六位验证码',
      footer: 'Soha CLI · 设备授权',
    },
    'soha-work': {
      connectTitle: '连接到 Soha Work',
      connectDesc: '输入 Soha Work 中显示的六位验证码以继续。',
      confirmTitle: '允许 Soha Work 登录？',
      confirmDesc: '请确认这是你刚刚发起登录的 Soha Work 客户端。',
      missingTitle: '请打开 Soha Work 中的完整登录地址',
      missingDesc: '返回 Soha Work 重新发起登录，然后打开本次提供的地址。',
      approvedDesc: '回到 Soha Work 继续完成登录。你现在可以关闭此页面。',
      deniedDesc: '回到 Soha Work 查看结果。需要登录时，请重新发起请求。',
      expiredDesc: '请回到 Soha Work 重新发起登录，再打开新的登录地址。',
      lifetimeNote: '登录请求实际有效期以客户端为准。',
      revokeNote: '需要撤销登录？前往个人中心的会话管理。',
      requestTargetLabel: '请求登录的客户端',
      standardModeLabel: '标准桌面客户端会话',
      versionLabel: '客户端版本',
      approveButton: '批准 Soha Work 登录',
      disclaimerNote: '客户端名称由请求方提供。仅批准你本人发起的请求。',
      codeLabel: 'Soha Work 显示的六位验证码',
      footer: 'Soha Work · 设备授权',
    },
    'soha-connect': {
      connectTitle: '连接到 Soha Connect',
      connectDesc: '输入 Soha Connect 中显示的六位验证码以继续。',
      confirmTitle: '允许 Soha Connect 登录？',
      confirmDesc: '请确认这是你刚刚发起登录的 Soha Connect 客户端。',
      missingTitle: '请打开 Soha Connect 中的完整登录地址',
      missingDesc: '返回 Soha Connect 重新发起登录，然后打开本次提供的地址。',
      approvedDesc: '正在返回 Soha Connect。如未自动跳转，可关闭此页面。',
      deniedDesc: '已拒绝本次登录请求，可返回 Soha Connect 重新发起。',
      expiredDesc: '请回到 Soha Connect 重新发起登录。',
      lifetimeNote: '登录请求实际有效期以客户端为准。',
      revokeNote: '需要撤销登录？前往个人中心的会话管理。',
      requestTargetLabel: '请求登录的客户端',
      standardModeLabel: '标准桌面客户端会话',
      versionLabel: '客户端版本',
      approveButton: '批准 Soha Connect 登录',
      disclaimerNote: '客户端名称由请求方提供。仅批准你本人发起的请求。',
      codeLabel: 'Soha Connect 显示的六位验证码',
      footer: 'Soha Connect · 登录授权',
    },
  },
  en_US: {
    'soha-cli': {
      connectTitle: 'Connect to Soha CLI',
      connectDesc: 'Enter the 6-digit code displayed in your terminal to continue.',
      confirmTitle: 'Allow this terminal to sign in?',
      confirmDesc: 'Confirm that you just started this sign-in request from your terminal.',
      missingTitle: 'Open the full sign-in URL from your terminal',
      missingDesc: 'Return to your terminal, run soha login again, and open the provided link.',
      approvedDesc: 'Return to your terminal to finish signing in. You can close this tab now.',
      deniedDesc: 'Return to your terminal for details. Start a new request when you are ready.',
      expiredDesc: 'Start a new sign-in request from your terminal and open the new link.',
      lifetimeNote: 'The actual expiration time is governed by your terminal.',
      revokeNote: 'Need to revoke access? Manage CLI sessions in your Profile.',
      requestTargetLabel: 'Requesting terminal',
      standardModeLabel: 'Standard terminal session',
      versionLabel: 'CLI version',
      approveButton: 'Approve terminal sign-in',
      disclaimerNote: 'The terminal name is provided by the requester. Only approve requests you initiated.',
      codeLabel: '6-digit code shown in your terminal',
      footer: 'Soha CLI · Device Authorization',
    },
    'soha-work': {
      connectTitle: 'Connect to Soha Work',
      connectDesc: 'Enter the 6-digit code displayed in Soha Work to continue.',
      confirmTitle: 'Allow Soha Work to sign in?',
      confirmDesc: 'Confirm that you just started this sign-in request from Soha Work.',
      missingTitle: 'Open the full sign-in URL from Soha Work',
      missingDesc: 'Return to Soha Work, start sign-in again, and open the provided link.',
      approvedDesc: 'Return to Soha Work to finish signing in. You can close this tab now.',
      deniedDesc: 'Return to Soha Work for details. Start a new request when you are ready.',
      expiredDesc: 'Return to Soha Work and start a new sign-in request.',
      lifetimeNote: 'The actual expiration time is governed by the client.',
      revokeNote: 'Need to revoke access? Manage sessions in your Profile.',
      requestTargetLabel: 'Requesting client',
      standardModeLabel: 'Standard desktop session',
      versionLabel: 'Client version',
      approveButton: 'Approve Soha Work',
      disclaimerNote: 'The client name is provided by the requester. Only approve requests you initiated.',
      codeLabel: '6-digit code shown in Soha Work',
      footer: 'Soha Work · Device Authorization',
    },
    'soha-connect': {
      connectTitle: 'Connect to Soha Connect',
      connectDesc: 'Enter the 6-digit code displayed in Soha Connect to continue.',
      confirmTitle: 'Allow Soha Connect to sign in?',
      confirmDesc: 'Confirm that you just started this sign-in request from Soha Connect.',
      missingTitle: 'Open the full sign-in URL from Soha Connect',
      missingDesc: 'Return to Soha Connect, start sign-in again, and open the provided link.',
      approvedDesc: 'Returning to Soha Connect. You can close this tab if it does not redirect automatically.',
      deniedDesc: 'This sign-in request was denied. You can start again from Soha Connect.',
      expiredDesc: 'Return to Soha Connect and start a new sign-in request.',
      lifetimeNote: 'The actual expiration time is governed by the client.',
      revokeNote: 'Need to revoke access? Manage sessions in your Profile.',
      requestTargetLabel: 'Requesting client',
      standardModeLabel: 'Standard desktop session',
      versionLabel: 'Client version',
      approveButton: 'Approve Soha Connect',
      disclaimerNote: 'The client name is provided by the requester. Only approve requests you initiated.',
      codeLabel: '6-digit code shown in Soha Connect',
      footer: 'Soha Connect · Sign-In Authorization',
    },
  },
}

const DEFAULT_CALLBACK_THEME_COLORS = {
  light: {
    bg: 'f4f4f4',
    paper: 'ffffff',
    primary: '1677ff',
    ph: '4096ff',
    border: 'e5e5e5',
    ink: '000000',
    text: '444444',
    muted: '666666',
    sky: ['1677ff', '4096ff', '38bdf8'] as const,
  },
  dark: {
    bg: '000000',
    paper: '0a0a0a',
    primary: '1668dc',
    ph: '3c89e8',
    border: '2e2e2e',
    ink: 'ededed',
    text: 'c2cad5',
    muted: 'a0a9b6',
    sky: ['1677ff', '4096ff', '38bdf8'] as const,
  },
}

function normalizeSixHex(raw: string): string | null {
  const cleaned = raw.trim().replace(/^#/, '').toLowerCase()
  return /^[0-9a-f]{6}$/.test(cleaned) ? cleaned : null
}

function decorateLoopbackCallbackUrl(rawUrl: string): string {
  const url = new URL(rawUrl)
  const { themeMode, localeCode, cornerRadius } = usePreferencesStore.getState()
  const resolvedTheme = resolveThemeMode(themeMode)
  url.searchParams.set('theme', resolvedTheme)
  url.searchParams.set('lang', localeCode)

  if (typeof window !== 'undefined' && typeof document !== 'undefined') {
    const style = window.getComputedStyle(document.documentElement)
    const defaults = DEFAULT_CALLBACK_THEME_COLORS[resolvedTheme]
    const hexVars: Array<[string, string, string]> = [
      ['bg', '--soha-bg-wash', defaults.bg],
      ['paper', '--soha-paper', defaults.paper],
      ['primary', '--soha-primary', defaults.primary],
      ['ph', '--soha-primary-hover', defaults.ph],
      ['border', '--soha-border', defaults.border],
      ['ink', '--soha-ink', defaults.ink],
      ['text', '--soha-text', defaults.text],
      ['muted', '--soha-muted', defaults.muted],
    ]
    for (const [param, cssVar, defVal] of hexVars) {
      const hex = normalizeSixHex(style.getPropertyValue(cssVar))
      if (hex && hex !== defVal) url.searchParams.set(param, hex)
    }
    const c1 = normalizeSixHex(style.getPropertyValue('--soha-sky-c1'))
    const c2 = normalizeSixHex(style.getPropertyValue('--soha-sky-c2'))
    const c3 = normalizeSixHex(style.getPropertyValue('--soha-sky-c3'))
    if (
      c1 &&
      c2 &&
      c3 &&
      (c1 !== defaults.sky[0] || c2 !== defaults.sky[1] || c3 !== defaults.sky[2])
    ) {
      url.searchParams.set('sky', `${c1},${c2},${c3}`)
    }
  }
  if (Number.isInteger(cornerRadius) && cornerRadius >= 4 && cornerRadius <= 20 && cornerRadius !== 10) {
    url.searchParams.set('radius', String(cornerRadius))
  }
  return url.toString()
}

function sessionLifetime(seconds: number, localeCode: LocaleCode) {
  const units =
    localeCode === 'en_US'
      ? ([
          [86400, 'day', 'days'],
          [3600, 'hour', 'hours'],
          [60, 'min', 'min'],
          [1, 'sec', 'sec'],
        ] as const)
      : ([
          [86400, '天', '天'],
          [3600, '小时', '小时'],
          [60, '分钟', '分钟'],
          [1, '秒', '秒'],
        ] as const)
  for (const [unit, singular, plural] of units) {
    if (seconds >= unit && seconds % unit === 0) {
      const value = seconds / unit
      return `${value} ${value === 1 ? singular : plural}`
    }
  }
  return '-'
}

export function CLIDevicePage({
  redirect = (url: string) => window.location.assign(url),
}: {
  redirect?: (url: string) => void
} = {}) {
  const navigate = useNavigate()
  const accessToken = useAuthStore((state) => state.accessToken)
  const user = useAuthStore((state) => state.user)
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const tr = (zh: string, en: string) => localeText(localeCode, zh, en)
  const [handle, setHandle] = useState(captureDeviceHandle)
  const [auth, setAuth] = useState<'checking' | 'ready' | 'login' | 'unavailable'>(
    accessToken ? 'ready' : 'checking',
  )
  const [phase, setPhase] = useState<Phase>('code')
  const [code, setCode] = useState('')
  const [confirmation, setConfirmation] = useState<DeviceAuthorizationConfirmation | null>(null)
  const [pkceConsent, setPkceConsent] = useState<DesktopWebConsentView | null>(null)
  const [pkceRetryTick, setPkceRetryTick] = useState(0)
  const [error, setError] = useState<Error | null>(null)
  const [pending, setPending] = useState(false)
  const [now, setNow] = useState(Date.now())
  const decision = useRef<CLIDeviceDecisionRequest | null>(null)
  const request = useRef<AbortController | null>(null)
  const fence = useRef(false)
  const active = useRef(true)
  const [form] = Form.useForm<{ code: string }>()
  const mountedForm = useRef<FormInstance<{ code: string }> | null>(null)
  const isPKCE = handle?.mode === 'pkce'
  useInlineApiError(error)
  useEffect(() => {
    active.current = true
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => {
      active.current = false
      request.current?.abort()
      window.clearInterval(timer)
    }
  }, [])
  useEffect(() => {
    const replaceRequest = () => {
      if (!window.location.hash) return
      request.current?.abort()
      request.current = null
      fence.current = false
      setPending(false)
      setHandle(captureDeviceHandle())
      setConfirmation(null)
      setPkceConsent(null)
      setCode('')
      decision.current = null
      setPhase('code')
      setError(null)
      if (mountedForm.current) form.resetFields()
    }
    window.addEventListener('hashchange', replaceRequest)
    return () => window.removeEventListener('hashchange', replaceRequest)
  }, [form])
  useEffect(() => {
    let disposed = false
    if (accessToken) {
      setAuth('ready')
      return
    }
    request.current?.abort()
    setConfirmation(null)
    setPkceConsent(null)
    decision.current = null
    setPhase('code')
    setAuth('checking')
    void restoreAuthSession().then((status) => {
      if (!disposed)
        setAuth(
          status === 'authenticated'
            ? 'ready'
            : status === 'unauthenticated'
              ? 'login'
              : 'unavailable',
        )
    })
    return () => {
      disposed = true
    }
  }, [accessToken])
  const isAuthenticated = Boolean(accessToken)
  useEffect(() => {
    request.current?.abort()
    setConfirmation(null)
    setPkceConsent(null)
    setCode('')
    decision.current = null
    setPhase('code')
    setError(null)
    if (mountedForm.current) form.resetFields()
  }, [user?.userId, isAuthenticated, form])
  useEffect(() => {
    if (isPKCE && handle && now < handle.expiresAt && auth === 'login') {
      navigate('/login?return_to=%2Fauth%2Fdevice', { replace: true })
    }
  }, [isPKCE, handle, now, auth, navigate])
  useEffect(() => {
    if (
      !isPKCE ||
      !handle ||
      auth !== 'ready' ||
      pkceConsent ||
      phase !== 'code' ||
      now >= handle.expiresAt
    )
      return
    const controller = new AbortController()
    request.current = controller
    setPending(true)
    setError(null)
    void desktopWebAuthApi
      .inspect(handle.value, controller.signal)
      .then((view) => {
        if (controller.signal.aborted || !active.current) return
        setPkceConsent(view)
        setPhase('confirm')
      })
      .catch((cause) => {
        if (controller.signal.aborted || !active.current) return
        const failure =
          cause instanceof Error
            ? cause
            : new Error(localeText(localeCode, '请求未完成，请重试', 'Request failed, please try again'))
        setError(failure)
        if (isApiError(failure) && failure.code === 'interactive_auth_required') {
          setPhase('mfa')
        } else if (isApiError(failure) && failure.code === 'desktop_auth_consent_expired') {
          setPhase('expired')
          clearDeviceHandle()
        } else if (isApiError(failure) && [409, 410].includes(failure.status)) {
          setPhase('closed')
        }
      })
      .finally(() => {
        if (request.current === controller && active.current) setPending(false)
      })
    return () => controller.abort()
  }, [isPKCE, handle?.value, auth, pkceConsent, phase, pkceRetryTick])
  const expired =
    phase === 'expired' ||
    !handle ||
    now >= handle.expiresAt ||
    (confirmation && now >= Date.parse(confirmation.expiresAt)) ||
    (pkceConsent && now >= Date.parse(pkceConsent.expiresAt))
  const confirmationExpired = Boolean(
    confirmation && now >= Date.parse(confirmation.confirmationExpiresAt),
  )
  async function execute(action: (signal: AbortSignal) => Promise<void>) {
    if (fence.current) return
    fence.current = true
    const controller = new AbortController()
    request.current = controller
    setPending(true)
    setError(null)
    try {
      await action(controller.signal)
    } catch (cause) {
      if (!controller.signal.aborted && active.current) {
        const failure =
          cause instanceof Error
            ? cause
            : new Error(tr('请求未完成，请重试', 'Request failed, please try again'))
        setError(failure)
        if (
          isApiError(failure) &&
          (failure.code === 'expired_token' || failure.code === 'desktop_auth_consent_expired')
        ) {
          setPhase('expired')
          setConfirmation(null)
          setPkceConsent(null)
          decision.current = null
          clearDeviceHandle()
        } else if (isApiError(failure) && failure.code === 'interactive_auth_required')
          setPhase('mfa')
        else if (decision.current && writeOutcomeUnknown(failure)) setPhase('uncertain')
        else if (isApiError(failure) && [409, 410].includes(failure.status)) setPhase('closed')
      }
    } finally {
      if (request.current === controller) {
        fence.current = false
        if (active.current) setPending(false)
      }
    }
  }
  const inspect = (value: string) =>
    execute(async (signal) => {
      if (!handle || expired || !/^[0-9]{6}$/.test(value)) return
      const result = await cliAuthApi.inspect(
        { verificationHandle: handle.value, userCode: value },
        signal,
      )
      if (
        signal.aborted ||
        !active.current ||
        useAuthStore.getState().user?.userId !== user?.userId
      )
        return
      setCode(value)
      setConfirmation(result)
      decision.current = null
      setPhase('confirm')
      form.resetFields()
    })
  const submitDecision = (choice?: 'approve' | 'deny') =>
    execute(async (signal) => {
      if (!handle || !confirmation || expired) return
      if (choice)
        decision.current = {
          verificationHandle: handle.value,
          userCode: code,
          confirmationId: confirmation.confirmationId,
          decision: choice,
        }
      const original = decision.current
      if (!original) return
      const result = await cliAuthApi.decide(original, signal)
      if (
        signal.aborted ||
        !active.current ||
        useAuthStore.getState().user?.userId !== user?.userId
      )
        return
      setPhase(
        result.status === 'approved' || result.status === 'issued'
          ? 'approved'
          : result.status === 'denied'
            ? 'denied'
            : 'closed',
      )
      setConfirmation(null)
      setCode('')
      decision.current = null
      clearDeviceHandle()
    })
  const submitPkceDecision = (choice: 'approve' | 'deny') =>
    execute(async (signal) => {
      if (!handle || !pkceConsent || expired) return
      const result = await desktopWebAuthApi.decide(
        { consentToken: handle.value, decision: choice },
        signal,
      )
      if (signal.aborted || !active.current) return
      clearDeviceHandle()
      setPkceConsent(null)
      setPhase(result.status === 'approved' ? 'approved' : 'denied')
      if (result.redirectUrl && result.redirectUrl.startsWith('http://127.0.0.1:')) {
        redirect(decorateLoopbackCallbackUrl(result.redirectUrl))
      }
    })
  const activeClientId: DeviceClientID =
    pkceConsent?.clientId === 'soha-connect' ||
    pkceConsent?.clientId === 'soha-work' ||
    pkceConsent?.clientId === 'soha-cli'
      ? pkceConsent.clientId
      : confirmation?.clientId === 'soha-connect'
        ? 'soha-connect'
        : confirmation?.clientId === 'soha-work'
          ? 'soha-work'
          : confirmation?.clientId === 'soha-cli'
            ? 'soha-cli'
            : handle?.clientId ?? 'soha-cli'
  const copy = CLIENT_BRAND_COPY[localeCode][activeClientId]
  const terminal = ['approved', 'denied', 'closed'].includes(phase)
  const title = !handle
    ? copy.missingTitle
    : terminal
      ? phase === 'approved'
        ? tr('已批准登录', 'Sign-in approved')
        : phase === 'denied'
          ? tr('已拒绝登录', 'Sign-in denied')
          : tr('请求已处理或不可用', 'Request handled or unavailable')
      : expired
        ? tr('登录请求已过期', 'Sign-in request expired')
        : phase === 'mfa'
          ? tr('完成安全验证', 'Security verification required')
          : pkceConsent || confirmation
            ? copy.confirmTitle
            : isPKCE
              ? tr('正在准备授权确认', 'Preparing authorization')
              : copy.connectTitle
  const description = !handle
    ? copy.missingDesc
    : terminal
      ? phase === 'approved'
        ? copy.approvedDesc
        : copy.deniedDesc
      : expired
        ? copy.expiredDesc
        : phase === 'mfa'
          ? tr(
              '验证当前账号后，继续核对你的登录请求。',
              'Verify your current account to continue reviewing this sign-in request.',
            )
          : pkceConsent || confirmation
            ? copy.confirmDesc
            : isPKCE
              ? tr(
                  '正在校验当前 Soha 会话与客户端请求。',
                  'Checking your current Soha session and client request.',
                )
              : copy.connectDesc
  const account =
    pkceConsent?.user.userName ||
    confirmation?.user.userName ||
    user?.displayName ||
    user?.userName ||
    user?.username ||
    tr('已登录用户', 'Signed-in user')
  const instance =
    window.location.origin + window.location.pathname.replace(/\/auth\/device\/?$/, '')
  const stopped = !handle || terminal || expired
  const remainingSeconds = Math.max(
    0,
    Math.ceil(
      (Math.min(
        handle?.expiresAt ?? now,
        confirmation ? Date.parse(confirmation.expiresAt) : Infinity,
        pkceConsent ? Date.parse(pkceConsent.expiresAt) : Infinity,
      ) -
        now) /
        1000,
    ),
  )
  const remainingLabel = tr('授权剩余时间', 'Time remaining')
  const remainingAnnouncement =
    localeCode === 'en_US'
      ? remainingSeconds > 60
        ? `${remainingLabel}, less than ${Math.ceil(remainingSeconds / 60)} min`
        : `${remainingLabel}, less than 1 min`
      : remainingSeconds > 60
        ? `${remainingLabel}，不到 ${Math.ceil(remainingSeconds / 60)} 分钟`
        : `${remainingLabel}，不到 1 分钟`
  return (
    <AuthStageShell ariaLabelledBy="device-title">
      <AuthStageBrandMark alt="Soha" />
      <header className="soha-cli-device-heading" aria-live="polite">
        {stopped ? (
          <div
            className={`soha-cli-device-result ${phase === 'approved' ? 'is-approved' : ''}`}
            aria-hidden="true"
          >
            {phase === 'approved' ? (
              <AnimatedIcon name="check-circle" />
            ) : phase === 'denied' ? (
              <AnimatedIcon name="x-circle" />
            ) : (
              <AnimatedIcon name="alert-triangle" />
            )}
          </div>
        ) : null}
        <h1 id="device-title">{title}</h1>
        <p>{description}</p>
      </header>
      {!stopped && confirmation ? (
        <div className="soha-cli-device-countdown">
          <p className="soha-cli-device-note" role="timer" aria-live="off">
            {localeCode === 'en_US'
              ? `${remainingLabel}: ${Math.floor(remainingSeconds / 60)}m ${String(remainingSeconds % 60).padStart(2, '0')}s`
              : `${remainingLabel}：${Math.floor(remainingSeconds / 60)} 分 ${String(remainingSeconds % 60).padStart(2, '0')} 秒`}
          </p>
          <span
            className="soha-cli-device-sr-only"
            role="status"
            aria-live="polite"
            aria-atomic="true"
          >
            {remainingAnnouncement}
          </span>
        </div>
      ) : !stopped ? (
        <p className="soha-cli-device-note">{copy.lifetimeNote}</p>
      ) : null}
      {stopped ? (
        phase === 'approved' ? (
          <p className="soha-cli-device-note">{copy.revokeNote}</p>
        ) : null
      ) : auth === 'checking' ? (
        <div className="soha-cli-device-loading" role="status">
          <Spin />
          <span>{tr('正在检查网页登录状态', 'Checking browser sign-in status')}</span>
        </div>
      ) : auth === 'login' ? (
        <div className="soha-cli-device-flow">
          <p className="soha-cli-device-note">
            {tr(
              '先登录当前 Soha 实例，也可以使用已配置的第三方账号。',
              'Sign in to this Soha instance first, or continue with a configured identity provider.',
            )}
          </p>
          <Button
            type="primary"
            size="large"
            block
            onClick={() => navigate('/login?return_to=%2Fauth%2Fdevice')}
          >
            {tr('登录并继续', 'Sign in to continue')}
          </Button>
        </div>
      ) : auth === 'unavailable' ? (
        <ContextFeedback
          showIcon
          type="warning"
          title={tr('暂时无法检查登录状态', 'Unable to verify sign-in status')}
          action={<Button onClick={() => window.location.reload()}>{tr('重新检查', 'Retry')}</Button>}
        />
      ) : (
        <>
          <div className="soha-cli-device-account">
            <AnimatedIcon name="identity" />
            <span>
              <span className="soha-cli-device-account-label">{tr('授权账号', 'Account')}</span>
              <strong>{account}</strong>
            </span>
          </div>
          {error ? (
            <ContextFeedback
              showIcon
              type={phase === 'uncertain' ? 'warning' : 'error'}
              title={
                phase === 'uncertain'
                  ? tr('原决定的结果尚未确认', 'Previous decision status is unknown')
                  : tr('请求未完成', 'Request incomplete')
              }
              description={
                phase === 'uncertain'
                  ? tr(
                      '保留了原决定。核对时将再次提交同一决定，服务端只处理一次。',
                      'Your previous decision was preserved. Retrying will resubmit the same decision once.',
                    )
                  : error.message
              }
            />
          ) : null}
          {phase === 'mfa' ? (
            <DeviceStepUp
              onVerified={() => {
                setPhase('code')
                setError(null)
                setConfirmation(null)
                setPkceConsent(null)
                setPkceRetryTick((tick) => tick + 1)
                decision.current = null
              }}
            />
          ) : pkceConsent ? (
            <>
              <div className="soha-cli-device-request">
                {activeClientId === 'soha-work' || activeClientId === 'soha-connect' ? (
                  <AnimatedIcon name="desktop" className="soha-cli-device-terminal" />
                ) : (
                  <AnimatedIcon name="code" className="soha-cli-device-terminal" />
                )}
                <div>
                  <span className="soha-cli-device-account-label">{copy.requestTargetLabel}</span>
                  <strong>{pkceConsent.deviceName}</strong>
                  <span className="soha-cli-device-instance">{instance}</span>
                </div>
              </div>
              {pkceConsent.accessMode === 'gateway_only' && pkceConsent.governedAI ? (
                <ContextFeedback
                  showIcon
                  type="info"
                  title={tr('受控 AI 会话（仅限 AI 网关）', 'Governed AI session (gateway only)')}
                  description={tr(
                    `AI Client: ${pkceConsent.governedAI.aiClientId} · Skill: ${pkceConsent.governedAI.skillId}。此会话仅允许调用 AI 网关能力，无法访问普通平台 REST 接口。`,
                    `AI Client: ${pkceConsent.governedAI.aiClientId} · Skill: ${pkceConsent.governedAI.skillId}. This session is restricted to the AI gateway and cannot call platform REST APIs.`,
                  )}
                />
              ) : null}
              {pkceConsent.sessionAbsoluteExpiresIn ? (
                <p className="soha-cli-device-lifetime">
                  {tr('会话最长有效期', 'Max session lifetime')}{' '}
                  <strong>{sessionLifetime(pkceConsent.sessionAbsoluteExpiresIn, localeCode)}</strong>
                </p>
              ) : null}
              <div className="soha-cli-device-disclosures">
                {pkceConsent.permissionKeys && pkceConsent.permissionKeys.length > 0 ? (
                  <details className="soha-cli-device-details">
                    <summary>
                      {tr(
                        `允许的权限（${pkceConsent.permissionKeys.length}）`,
                        `Allowed permissions (${pkceConsent.permissionKeys.length})`,
                      )}
                    </summary>
                    <ul tabIndex={0} aria-label={tr('完整授权权限', 'Full granted permissions')}>
                      {pkceConsent.permissionKeys.map((key) => (
                        <li key={key}>
                          <code>{key}</code>
                        </li>
                      ))}
                    </ul>
                  </details>
                ) : null}
                <details className="soha-cli-device-details">
                  <summary>{tr('请求详情', 'Request details')}</summary>
                  <dl>
                    <dt>{tr('本机回调', 'Local callback')}</dt>
                    <dd>{pkceConsent.callbackHost}</dd>
                    {activeClientId === 'soha-cli' || pkceConsent.accessMode ? (
                      <>
                        <dt>{tr('访问模式', 'Access mode')}</dt>
                        <dd>
                          {pkceConsent.accessMode === 'gateway_only' && pkceConsent.governedAI
                            ? tr(
                                `仅限 AI 网关 (${pkceConsent.governedAI.aiClientId} / ${pkceConsent.governedAI.skillId})`,
                                `AI gateway only (${pkceConsent.governedAI.aiClientId} / ${pkceConsent.governedAI.skillId})`,
                              )
                            : copy.standardModeLabel}
                        </dd>
                      </>
                    ) : null}
                    <dt>{copy.versionLabel}</dt>
                    <dd>{pkceConsent.clientVersion}</dd>
                    <dt>{tr('请求有效至', 'Expires at')}</dt>
                    <dd>{formatDateTime(pkceConsent.expiresAt)}</dd>
                  </dl>
                </details>
              </div>
              <div className="soha-cli-device-actions">
                <Button
                  type="primary"
                  size="large"
                  block
                  loading={pending}
                  onClick={() => void submitPkceDecision('approve')}
                >
                  {copy.approveButton}
                </Button>
                <Button
                  type="text"
                  size="large"
                  block
                  disabled={pending}
                  onClick={() => void submitPkceDecision('deny')}
                >
                  {tr('拒绝', 'Deny')}
                </Button>
              </div>
              <p className="soha-cli-device-note">{copy.disclaimerNote}</p>
            </>
          ) : isPKCE ? (
            <div className="soha-cli-device-loading" role="status">
              <Spin />
              <span>
                {error
                  ? tr('授权请求暂时不可用', 'Authorization request unavailable')
                  : tr('正在加载授权请求…', 'Loading authorization request…')}
              </span>
            </div>
          ) : confirmation ? (
            <>
              <div className="soha-cli-device-request">
                {activeClientId === 'soha-work' || activeClientId === 'soha-connect' ? (
                  <AnimatedIcon name="desktop" className="soha-cli-device-terminal" />
                ) : (
                  <AnimatedIcon name="code" className="soha-cli-device-terminal" />
                )}
                <div>
                  <span className="soha-cli-device-account-label">{copy.requestTargetLabel}</span>
                  <strong>{confirmation.deviceName}</strong>
                  <span className="soha-cli-device-instance">{instance}</span>
                </div>
              </div>
              {confirmation.accessMode === 'gateway_only' && confirmation.governedAI ? (
                <ContextFeedback
                  showIcon
                  type="info"
                  title={tr('受控 AI 会话（仅限 AI 网关）', 'Governed AI session (gateway only)')}
                  description={tr(
                    `AI Client: ${confirmation.governedAI.aiClientId} · Skill: ${confirmation.governedAI.skillId}。此会话仅允许调用 AI 网关能力，无法访问普通平台 REST 接口。`,
                    `AI Client: ${confirmation.governedAI.aiClientId} · Skill: ${confirmation.governedAI.skillId}. This session is restricted to the AI gateway and cannot call platform REST APIs.`,
                  )}
                />
              ) : null}
              <p className="soha-cli-device-lifetime">
                {tr('会话最长有效期', 'Max session lifetime')}{' '}
                <strong>{sessionLifetime(confirmation.sessionAbsoluteExpiresIn, localeCode)}</strong>
              </p>
              <div className="soha-cli-device-disclosures">
                <details className="soha-cli-device-details">
                  <summary>
                    {tr(
                      `允许的权限（${confirmation.permissionKeys.length}）`,
                      `Allowed permissions (${confirmation.permissionKeys.length})`,
                    )}
                  </summary>
                  <ul tabIndex={0} aria-label={tr('完整授权权限', 'Full granted permissions')}>
                    {confirmation.permissionKeys.map((key) => (
                      <li key={key}>
                        <code>{key}</code>
                      </li>
                    ))}
                  </ul>
                </details>
                <details className="soha-cli-device-details">
                  <summary>{tr('请求详情', 'Request details')}</summary>
                  <dl>
                    <dt>{tr('访问模式', 'Access mode')}</dt>
                    <dd>
                      {confirmation.accessMode === 'gateway_only' && confirmation.governedAI
                        ? tr(
                            `仅限 AI 网关 (${confirmation.governedAI.aiClientId} / ${confirmation.governedAI.skillId})`,
                            `AI gateway only (${confirmation.governedAI.aiClientId} / ${confirmation.governedAI.skillId})`,
                          )
                        : copy.standardModeLabel}
                    </dd>
                    <dt>{copy.versionLabel}</dt>
                    <dd>{confirmation.clientVersion}</dd>
                    <dt>{tr('请求有效至', 'Expires at')}</dt>
                    <dd>{formatDateTime(confirmation.expiresAt)}</dd>
                  </dl>
                </details>
              </div>
              {phase === 'uncertain' ? (
                <Button
                  type="primary"
                  size="large"
                  block
                  loading={pending}
                  onClick={() => void submitDecision()}
                >
                  {tr('核对原决定', 'Retry previous decision')}
                </Button>
              ) : confirmationExpired ? (
                <ContextFeedback
                  showIcon
                  type="warning"
                  title={tr('确认已过期', 'Confirmation expired')}
                  action={
                    <Button
                      disabled={pending}
                      onClick={() => {
                        setConfirmation(null)
                        setPhase('code')
                        setError(null)
                      }}
                    >
                      {tr('重新输入验证码', 'Enter code again')}
                    </Button>
                  }
                />
              ) : (
                <div className="soha-cli-device-actions">
                  <Button
                    type="primary"
                    size="large"
                    block
                    loading={pending}
                    onClick={() => void submitDecision('approve')}
                  >
                    {copy.approveButton}
                  </Button>
                  <Button
                    type="text"
                    size="large"
                    block
                    disabled={pending}
                    onClick={() => void submitDecision('deny')}
                  >
                    {tr('拒绝', 'Deny')}
                  </Button>
                </div>
              )}
              <p className="soha-cli-device-note">{copy.disclaimerNote}</p>
            </>
          ) : (
            <Form
              form={form}
              ref={mountedForm}
              preserve={false}
              layout="vertical"
              className="soha-cli-device-form"
              onFinish={({ code: value }) => void inspect(value)}
            >
              <Form.Item
                name="code"
                label={copy.codeLabel}
                normalize={(value: string) => value.replace(/[ \t\r\n]/g, '')}
                rules={[
                  {
                    pattern: /^[0-9]{6}$/,
                    required: true,
                    message: tr(
                      '请输入六位数字，保留开头的 0',
                      'Enter all 6 digits, including leading zeros',
                    ),
                  },
                ]}
              >
                <Input
                  className="soha-cli-device-code"
                  size="large"
                  inputMode="numeric"
                  autoComplete="off"
                  maxLength={6}
                  onPaste={(event) => {
                    const pasted = event.clipboardData.getData('text').replace(/[ \t\r\n]/g, '')
                    if (/^[0-9]{6}$/.test(pasted)) {
                      event.preventDefault()
                      form.setFieldValue('code', pasted)
                    }
                  }}
                  placeholder="000000"
                  disabled={pending}
                />
              </Form.Item>
              <Button type="primary" size="large" block htmlType="submit" loading={pending}>
                {tr('核对登录请求', 'Verify login request')}
              </Button>
              <p className="soha-cli-device-note">
                {tr(
                  '验证码仅用于核对请求，下一步将由你确认授权。',
                  'This code only verifies the request. You will approve or deny in the next step.',
                )}
              </p>
            </Form>
          )}
        </>
      )}
      <footer className="soha-cli-device-footer">{copy.footer}</footer>
    </AuthStageShell>
  )
}
