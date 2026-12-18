import { AmbientSkyCanvas } from '@/components/ambient-sky-canvas'
import { ContextFeedback } from '@/components/context-feedback'
import { ReadFeedback, useInlineApiError } from '@/components/request-feedback'
import {
  API_BASE_URL,
  fetchAuthProviders,
  fetchLoginOptions,
  fetchPermissionSnapshot,
  loginWithPassword,
  restoreAuthSession,
} from '@/features/auth/auth-api'
import {
  publishAuthSessionAvailable,
  subscribeAuthSessionAvailable,
} from '@/features/auth/auth-session-channel'
import { authKeys } from '@/features/auth/keys'
import { normalizeLocalReturnTo, shouldUseDocumentNavigation } from '@/features/auth/return-to'
import { appBrowserPath, appRouterPath } from '@/utils/app-base'
import { findLandingPath } from '@/routes/meta'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { resolveThemeMode } from '@/theme/app-theme'
import {
  applyBrandingSettings,
  defaultBrandingSettings,
  persistBrandingSettings,
  readStoredBrandingSettings,
  resolveBrandingLogos,
} from '@/utils/branding'
import { readableQueryData } from '@/utils/query-feedback'
import {
  CheckOutlined,
  DoubleRightOutlined,
  LockOutlined,
  MoonOutlined,
  SafetyCertificateOutlined,
  SendOutlined,
  SunOutlined,
  ThunderboltFilled,
  UserOutlined,
  WarningOutlined,
  WechatFilled,
} from '@ant-design/icons'
import { useQuery } from '@tanstack/react-query'
import { App, Button, Card, Divider, Form, Input, Spin, Typography } from 'antd'
import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type PointerEvent,
} from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import './login-page.css'

const { Title, Text } = Typography

const LOGIN_COPYRIGHT_TEXT = '© 2026 Soha 版权所有，由项目贡献者设计与开发。'
const LOGIN_SESSION_RESTORE_RETRY_MS = 2_000
const LOGIN_BRANDED_PROVIDER_TYPES = ['feishu', 'dingtalk', 'wecom'] as const

interface LoginFormValues {
  password: string
  username: string
}

function getProviderLabel(type: string, name: string) {
  if (type === 'oidc') {
    return name || 'OIDC'
  }
  if (type === 'feishu') return name || '飞书'
  if (type === 'dingtalk') return name || '钉钉'
  if (type === 'wecom') return name || '企业微信'
  if (type === 'saml') return name || 'SAML'
  return name || type.toUpperCase()
}

function getProviderIcon(type: string, iconUrl?: string) {
  if (iconUrl) {
    return <img src={iconUrl} alt="" className="soha-auth-provider-button__icon-image" />
  }
  if (type === 'feishu') return <SendOutlined className="soha-auth-provider-icon is-feishu" />
  if (type === 'dingtalk') return <ThunderboltFilled className="soha-auth-provider-icon is-dingtalk" />
  if (type === 'wecom') return <WechatFilled className="soha-auth-provider-icon is-wecom" />
  if (type === 'oidc' || type === 'saml') {
    return <SafetyCertificateOutlined />
  }
  return <UserOutlined />
}

function routeLocationPath(
  value:
    | {
        hash?: string
        pathname?: string
        search?: string
      }
    | undefined,
) {
  if (!value?.pathname) {
    return null
  }
  return `${value.pathname}${value.search ?? ''}${value.hash ?? ''}`
}

function providerLoginPath(provider: { id?: string; loginUrl?: string }) {
  if (provider.id) {
    return `${API_BASE_URL}/auth/login/${encodeURIComponent(provider.id)}/start`
  }
  if (provider.loginUrl) {
    return `${API_BASE_URL}${provider.loginUrl}`
  }
  return null
}

export function LoginPage() {
  const navigate = useNavigate()
  const location = useLocation()
  const { message } = App.useApp()
  const accessToken = useAuthStore((state) => state.accessToken)
  const isAuthenticated = Boolean(accessToken)
  const navigation = location.state as
    | { from?: { hash?: string; pathname?: string; search?: string }; skipSessionRestore?: boolean }
    | undefined
  const searchParams = new URLSearchParams(location.search)
  const forceReauth = searchParams.get('reauth') === '1'
  const skipSessionRestore = navigation?.skipSessionRestore === true || forceReauth
  const [loginError, setLoginError] = useState<Error | null>(null)
  useInlineApiError(loginError)
  const loginFence = useRef(false)
  const isComposingRef = useRef(false)
  const sliderTrackRef = useRef<HTMLDivElement>(null)
  const sliderDragRef = useRef<{
    pointerId: number
    startX: number
    maxTravel: number
    value: number
  } | null>(null)
  const [loading, setLoading] = useState(false)
  const [providerLoadingKey, setProviderLoadingKey] = useState<string | null>(null)
  const [checkingExistingSession, setCheckingExistingSession] = useState(
    !isAuthenticated && !skipSessionRestore,
  )
  const [sessionRestoreUnavailable, setSessionRestoreUnavailable] = useState(false)
  const [sliderValue, setSliderValue] = useState(0)
  const [sliderVerified, setSliderVerified] = useState(false)
  const themeMode = usePreferencesStore((state) => state.themeMode)
  const setThemeMode = usePreferencesStore((state) => state.setThemeMode)

  const storedBranding = readStoredBrandingSettings()
  const stateReturnTo = normalizeLocalReturnTo(routeLocationPath(navigation?.from))
  const queryReturnTo = normalizeLocalReturnTo(searchParams.get('return_to'))
  const returnTo = queryReturnTo ?? stateReturnTo
  const showSessionRestore = (!forceReauth && isAuthenticated) || checkingExistingSession
  const providersQuery = useQuery({
    queryKey: authKeys.providers(),
    queryFn: fetchAuthProviders,
    enabled: !showSessionRestore,
    staleTime: 60_000,
  })
  const loginOptionsQuery = useQuery({
    queryKey: authKeys.loginOptions(),
    queryFn: fetchLoginOptions,
    enabled: !showSessionRestore,
    retry: false,
    staleTime: 60_000,
  })
  const loadedBranding = readableQueryData(loginOptionsQuery)?.branding
  const branding = loadedBranding ?? storedBranding
  useEffect(() => {
    if (!loadedBranding) return
    applyBrandingSettings(loadedBranding)
    persistBrandingSettings(loadedBranding)
  }, [loadedBranding])
  const thirdPartyProviders = (readableQueryData(providersQuery) ?? []).filter(
    (item) => item.enabled !== false && item.type !== 'password',
  )
  const previewProviderTypes =
    import.meta.env.DEV && searchParams.get('preview-sso') === '1'
      ? LOGIN_BRANDED_PROVIDER_TYPES.filter(
          (type) => !thirdPartyProviders.some((provider) => provider.type === type),
        )
      : []
  const brandName = branding.sidebarTitle || defaultBrandingSettings.sidebarTitle
  const resolvedThemeMode = resolveThemeMode(themeMode)
  const logos = resolveBrandingLogos(branding, resolvedThemeMode)
  const customLogoUrl =
    appRouterPath(logos.collapsedLogoUrl) === appRouterPath(defaultBrandingSettings.collapsedLogoUrl)
      ? ''
      : logos.collapsedLogoUrl
  const showOfficialWordmark = !customLogoUrl && brandName === defaultBrandingSettings.sidebarTitle
  const sliderVerificationEnabled =
    readableQueryData(loginOptionsQuery)?.verification?.sliderEnabled === true
  const localPasswordLoginEnabled =
    readableQueryData(loginOptionsQuery)?.localPasswordLoginEnabled !== false
  const toggleThemeMode = () => {
    setThemeMode(resolvedThemeMode === 'dark' ? 'light' : 'dark')
  }
  const resolvePostLoginPath = useCallback(async (roles: string[], explicitPath?: string) => {
    if (explicitPath && explicitPath !== '/login') {
      return explicitPath
    }
    try {
      const snapshot = await fetchPermissionSnapshot()
      return (
        findLandingPath(snapshot, usePreferencesStore.getState().currentWorkspace, roles) ?? '/'
      )
    } catch {
      return '/'
    }
  }, [])
  const completeLoginNavigation = useCallback(
    (targetPath: string) => {
      if (shouldUseDocumentNavigation(targetPath)) {
        window.location.assign(appBrowserPath(targetPath))
        return
      }
      navigate(targetPath, { replace: true })
    },
    [navigate],
  )

  useEffect(() => {
    if (forceReauth || (skipSessionRestore && !accessToken)) {
      setCheckingExistingSession(false)
      setSessionRestoreUnavailable(false)
      return
    }

    let cancelled = false
    let retryTimer: number | undefined

    const navigateWithCurrentSession = async () => {
      const currentUser = useAuthStore.getState().user
      const nextPath = await resolvePostLoginPath(currentUser?.roles ?? [], returnTo ?? undefined)
      if (!cancelled) {
        completeLoginNavigation(nextPath)
      }
    }

    const restore = async () => {
      if (accessToken) {
        setCheckingExistingSession(false)
        setSessionRestoreUnavailable(false)
        await navigateWithCurrentSession()
        return
      }

      setCheckingExistingSession(true)
      const result = await restoreAuthSession()
      if (cancelled) {
        return
      }

      if (result === 'authenticated') {
        setSessionRestoreUnavailable(false)
        await navigateWithCurrentSession()
        return
      }

      if (result === 'unavailable') {
        setSessionRestoreUnavailable(true)
        retryTimer = window.setTimeout(restore, LOGIN_SESSION_RESTORE_RETRY_MS)
        return
      }

      setSessionRestoreUnavailable(false)
      setCheckingExistingSession(false)
    }

    const unsubscribe = subscribeAuthSessionAvailable(() => {
      if (!useAuthStore.getState().accessToken) {
        if (retryTimer !== undefined) window.clearTimeout(retryTimer)
        void restore()
      }
    })
    void restore()

    return () => {
      cancelled = true
      unsubscribe()
      if (retryTimer !== undefined) {
        window.clearTimeout(retryTimer)
      }
    }
  }, [accessToken, completeLoginNavigation, resolvePostLoginPath, returnTo, skipSessionRestore])

  const sliderDisabled =
    sliderVerified ||
    loading ||
    Boolean(providerLoadingKey) ||
    (!readableQueryData(loginOptionsQuery) &&
      (loginOptionsQuery.isLoading || loginOptionsQuery.isError))

  const resetSliderVerification = () => {
    setSliderValue(0)
    setSliderVerified(false)
  }

  const handleSliderPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (sliderDisabled) return
    const trackWidth = sliderTrackRef.current?.getBoundingClientRect().width || 300
    const maxTravel = Math.max(1, trackWidth - 46)
    sliderDragRef.current = {
      pointerId: event.pointerId,
      startX: event.clientX,
      maxTravel,
      value: sliderValue,
    }
    event.currentTarget.setPointerCapture?.(event.pointerId)
  }

  const handleSliderPointerMove = (event: PointerEvent<HTMLDivElement>) => {
    const drag = sliderDragRef.current
    if (!drag || drag.pointerId !== event.pointerId || sliderDisabled) return
    const nextValue = Math.min(
      100,
      Math.max(0, ((event.clientX - drag.startX) / drag.maxTravel) * 100),
    )
    drag.value = nextValue
    setSliderValue(nextValue)
  }

  const handleSliderPointerEnd = (event: PointerEvent<HTMLDivElement>) => {
    const drag = sliderDragRef.current
    if (!drag || drag.pointerId !== event.pointerId) return
    sliderDragRef.current = null
    if (event.currentTarget.hasPointerCapture?.(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId)
    }
    if (event.type === 'pointerup' && drag.value >= 98) {
      setSliderValue(100)
      setSliderVerified(true)
      return
    }
    resetSliderVerification()
  }

  const handleSliderKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (sliderDisabled) return
    let nextValue: number | null = null
    if (event.key === 'ArrowRight' || event.key === 'ArrowUp') {
      nextValue = Math.min(100, Math.max(0, sliderValue + 20))
    } else if (event.key === 'ArrowLeft' || event.key === 'ArrowDown') {
      nextValue = Math.min(100, Math.max(0, sliderValue - 20))
    } else if (event.key === 'Home') {
      nextValue = 0
    } else if (event.key === 'End') {
      nextValue = 100
    }
    if (nextValue === null) return
    event.preventDefault()
    event.stopPropagation()
    if (nextValue >= 98) {
      setSliderValue(100)
      setSliderVerified(true)
      return
    }
    setSliderValue(nextValue)
  }

  const handleLogin = async (values: LoginFormValues) => {
    if (isComposingRef.current) {
      return
    }
    if (
      loginFence.current ||
      providerLoadingKey ||
      (!readableQueryData(loginOptionsQuery) &&
        (loginOptionsQuery.isLoading || loginOptionsQuery.isError))
    )
      return
    if (sliderVerificationEnabled && !sliderVerified) {
      message.warning('请先完成滑块验证')
      return
    }

    loginFence.current = true
    setLoginError(null)
    setLoading(true)
    try {
      const authResult = await loginWithPassword(values.username, values.password)
      publishAuthSessionAvailable()
      const nextPath = await resolvePostLoginPath(authResult.user.roles, returnTo ?? undefined)
      message.success('登录成功')
      completeLoginNavigation(nextPath)
    } catch (err) {
      if (sliderVerificationEnabled) {
        resetSliderVerification()
      }
      setLoginError(err instanceof Error ? err : new Error('登录失败'))
    } finally {
      loginFence.current = false
      setLoading(false)
    }
  }

  const handleProviderLogin = (provider: {
    id?: string
    type: string
    loginUrl?: string
    name: string
  }) => {
    if (loading || providerLoadingKey) return
    const loginPath = providerLoginPath(provider)
    if (!loginPath) {
      message.warning('当前第三方登录源配置不完整，无法发起登录。')
      return
    }
    const loginURL = new URL(loginPath, window.location.origin)
    if (returnTo) {
      loginURL.searchParams.set('return_to', appBrowserPath(returnTo))
    }
    const target = `${loginURL.pathname}${loginURL.search}`
    setProviderLoadingKey(target)
    window.location.assign(target)
  }

  return (
    <div className="soha-auth-shell">
      <AmbientSkyCanvas variant="login" />
      <Button
        type="text"
        className="soha-auth-theme-toggle"
        icon={resolvedThemeMode === 'dark' ? <SunOutlined /> : <MoonOutlined />}
        aria-label={resolvedThemeMode === 'dark' ? '切换浅色模式' : '切换深色模式'}
        onClick={toggleThemeMode}
      />

      <main className="soha-auth-layout">
        <Card className="soha-auth-panel" variant="borderless" aria-label="登录">
          <div className="soha-auth-panel-inner">
            <header className="soha-auth-panel-header">
              {showOfficialWordmark ? (
                <Title level={1} className="soha-auth-brand-name soha-auth-brand-wordmark">
                  <img src={appBrowserPath('/opensoha-wordmark-blue.svg')} alt="OpenSoha" />
                </Title>
              ) : (
                <>
                  <img
                    src={customLogoUrl || appBrowserPath('/opensoha-mark-blue.svg')}
                    alt=""
                    className="soha-auth-brand-logo-img"
                  />
                  <Title level={1} className="soha-auth-brand-name">
                    {brandName}
                  </Title>
                </>
              )}
              <p className="soha-auth-slogan">{branding.slogan || defaultBrandingSettings.slogan}</p>
            </header>

            {showSessionRestore ? (
              <div className="soha-auth-session-restore" role="status">
                <Spin />
                <Text strong>{isAuthenticated ? '正在进入控制台' : '恢复登录状态'}</Text>
                {!isAuthenticated ? (
                  <Text type="secondary">
                    {sessionRestoreUnavailable
                      ? '后端服务暂时不可用，正在自动重试。'
                      : '正在检查当前浏览器会话。'}
                  </Text>
                ) : null}
              </div>
            ) : (
              <>
                <ReadFeedback query={loginOptionsQuery} label="登录选项" />
                <ReadFeedback query={providersQuery} label="第三方登录" />
                {loginError ? (
                  <ContextFeedback
                    showIcon
                    type="error"
                    title="登录失败"
                    description={loginError.message}
                  />
                ) : null}
                {localPasswordLoginEnabled ? (
                  <Form<LoginFormValues>
                    disabled={
                      loading ||
                      Boolean(providerLoadingKey) ||
                      (!readableQueryData(loginOptionsQuery) &&
                        (loginOptionsQuery.isLoading || loginOptionsQuery.isError))
                    }
                    layout="vertical"
                    onCompositionEnd={() => {
                      isComposingRef.current = false
                    }}
                    onCompositionStart={() => {
                      isComposingRef.current = true
                    }}
                    onFinish={handleLogin}
                    onKeyDown={(event) => {
                      if (
                        event.key === 'Enter' &&
                        (isComposingRef.current || event.nativeEvent.isComposing)
                      ) {
                        event.preventDefault()
                        event.stopPropagation()
                      }
                    }}
                  >
                    <Form.Item<LoginFormValues>
                      name="username"
                      label="用户名"
                      rules={[{ required: true, message: '请输入用户名' }]}
                    >
                      <Input
                        classNames={{ root: 'soha-auth-input' }}
                        prefix={<UserOutlined />}
                        placeholder="请输入用户名"
                        allowClear
                        autoComplete="username"
                        size="middle"
                      />
                    </Form.Item>
                    <Form.Item<LoginFormValues>
                      name="password"
                      label="密码"
                      rules={[{ required: true, message: '请输入密码' }]}
                    >
                      <Input.Password
                        classNames={{ root: 'soha-auth-input' }}
                        prefix={<LockOutlined />}
                        placeholder="请输入密码"
                        autoComplete="current-password"
                        size="middle"
                      />
                    </Form.Item>

                    {sliderVerificationEnabled ? (
                      <Form.Item>
                        <div
                          ref={sliderTrackRef}
                          className={`soha-auth-slider${sliderVerified ? ' is-verified' : ''}${sliderDisabled && !sliderVerified ? ' is-disabled' : ''}`}
                          style={
                            {
                              '--slider-progress': String(sliderVerified ? 1 : sliderValue / 100),
                            } as CSSProperties
                          }
                        >
                          <span aria-live="polite" className="soha-auth-slider-hint">
                            {sliderVerified
                              ? '验证通过'
                              : sliderValue > 0
                                ? `${Math.round(sliderValue)}%`
                                : '向右滑动完成验证'}
                          </span>
                          <div
                            aria-disabled={sliderDisabled}
                            aria-label={sliderVerified ? '验证通过' : '拖动滑块完成验证'}
                            aria-valuemax={100}
                            aria-valuemin={0}
                            aria-valuenow={sliderVerified ? 100 : Math.round(sliderValue)}
                            className="soha-auth-slider-handle"
                            role="slider"
                            tabIndex={sliderDisabled ? -1 : 0}
                            onKeyDown={handleSliderKeyDown}
                            onPointerCancel={handleSliderPointerEnd}
                            onPointerDown={handleSliderPointerDown}
                            onPointerMove={handleSliderPointerMove}
                            onPointerUp={handleSliderPointerEnd}
                          >
                            {sliderVerified ? <CheckOutlined /> : <DoubleRightOutlined />}
                          </div>
                        </div>
                      </Form.Item>
                    ) : null}

                    <Button
                      type="primary"
                      htmlType="submit"
                      loading={loading}
                      block
                      disabled={
                        (sliderVerificationEnabled && !sliderVerified) ||
                        (!readableQueryData(loginOptionsQuery) &&
                          (loginOptionsQuery.isLoading || loginOptionsQuery.isError))
                      }
                      className="soha-auth-submit"
                    >
                      登录控制台
                    </Button>
                  </Form>
                ) : null}

                {thirdPartyProviders.length > 0 || previewProviderTypes.length > 0 ? (
                  <div className="soha-auth-provider-slot">
                    <Divider className="soha-auth-provider-divider">
                      {thirdPartyProviders.length > 0 ? '第三方登录' : '第三方登录（预览）'}
                    </Divider>

                    <div className="soha-auth-provider-list">
                      {thirdPartyProviders.map((provider) => {
                        const providerLabel = getProviderLabel(provider.type, provider.name)
                        const showProviderLabel =
                          Boolean(provider.iconUrl) ||
                          !LOGIN_BRANDED_PROVIDER_TYPES.some((type) => type === provider.type) ||
                          thirdPartyProviders.some(
                            (otherProvider) =>
                              otherProvider !== provider && otherProvider.type === provider.type,
                          )
                        return (
                          <Button
                            key={`${provider.type}-${provider.id ?? provider.name}`}
                            aria-label={providerLabel}
                            title={providerLabel}
                            shape={showProviderLabel ? 'round' : 'circle'}
                            icon={
                              provider.type === 'saml' && !provider.loginUrl ? (
                                <WarningOutlined />
                              ) : (
                                getProviderIcon(provider.type, provider.iconUrl)
                              )
                            }
                            disabled={loading || Boolean(providerLoadingKey)}
                            loading={Boolean(
                              providerLoginPath(provider) &&
                              providerLoadingKey?.startsWith(providerLoginPath(provider) ?? ''),
                            )}
                            onClick={() => handleProviderLogin(provider)}
                            className={
                              showProviderLabel
                                ? 'soha-auth-provider-button'
                                : 'soha-auth-provider-button soha-auth-provider-button--icon-only'
                            }
                          >
                            {showProviderLabel ? providerLabel : null}
                          </Button>
                        )
                      })}
                      {previewProviderTypes.map((type) => {
                        const providerLabel = `${getProviderLabel(type, '')}（未配置）`
                        return (
                          <Button
                            key={type}
                            aria-label={providerLabel}
                            title={providerLabel}
                            shape="circle"
                            icon={getProviderIcon(type)}
                            disabled
                            className="soha-auth-provider-button soha-auth-provider-button--icon-only"
                          />
                        )
                      })}
                    </div>
                  </div>
                ) : null}
              </>
            )}
          </div>
        </Card>
      </main>
      <div className="soha-auth-copyright">{LOGIN_COPYRIGHT_TEXT}</div>
    </div>
  )
}
