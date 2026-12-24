import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { useInlineApiError } from '@/components/request-feedback'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { localeText } from '@/i18n'
import { ApiError } from '@/services/api-error'
import { usePreferencesStore } from '@/stores/preferences-store'
import { appBrowserPath } from '@/utils/app-base'
import { readableQueryData } from '@/utils/query-feedback'
import { useQuery } from '@tanstack/react-query'
import { Button, Spin } from 'antd'
import { useEffect } from 'react'
import { useParams } from 'react-router-dom'
import { AuthStageBrandMark, AuthStageDualBrandMark, AuthStageShell } from './auth-stage-shell'
import { completeBrowserHandoff, inspectBrowserHandoff } from './browser-handoff-api'
import './browser-handoff-page.css'
import { authKeys } from './keys'
import { applyServerUIPreferences } from './ui-preferences-sync'

const NON_TRANSIENT_STATUSES = [400, 401, 403, 404, 410]

export function BrowserHandoffPage({
  navigate = (destinationUrl: string) => window.location.assign(destinationUrl),
}: {
  navigate?: (destinationUrl: string) => void
}) {
  const { handoffId = '' } = useParams()
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const tr = (zh: string, en: string) => localeText(localeCode, zh, en)

  const errorMessage = (error: unknown) =>
    error instanceof Error && error.message
      ? error.message
      : tr(
          '交接已过期或不可用，请从 Soha Connect 重新打开。',
          'This handoff has expired or is unavailable. Open the app again from Soha Connect.',
        )

  const renderInlineErrorDescription = (err: Error | null, extraNote?: string) => (
    <div>
      <div>{errorMessage(err)}</div>
      {extraNote ? <div>{extraNote}</div> : null}
      {err instanceof ApiError && err.requestId ? (
        <details className="soha-operation-feedback-details">
          <summary>{tr('查看详情', 'View details')}</summary>
          <div>{tr(`请求 ID: ${err.requestId}`, `Request ID: ${err.requestId}`)}</div>
        </details>
      ) : null}
    </div>
  )

  const handoffQuery = useQuery({
    queryKey: authKeys.browserHandoff(handoffId),
    queryFn: () => inspectBrowserHandoff(handoffId),
    enabled: Boolean(handoffId),
    retry: false,
  })
  const completion = useOperationMutation(
    {
      mutationFn: () => completeBrowserHandoff(handoffId),
      onSuccess: ({ destinationUrl }) => {
        navigate(new URL(destinationUrl, window.location.origin).toString())
      },
    },
    {
      label: ['浏览器登录交接', 'Browser login handoff'],
      target: () => tr('当前登录交接', 'current sign-in handoff'),
      notifyOnSuccess: false,
    },
  )
  useInlineApiError(handoffQuery.error)
  useInlineApiError(completion.error)
  const handoff = readableQueryData(handoffQuery)
  const isTransientInspectError =
    !(handoffQuery.error instanceof ApiError) ||
    !NON_TRANSIENT_STATUSES.includes(handoffQuery.error.status)
  const isCompletionExpired = completion.error instanceof ApiError && completion.error.status === 410
  const isCompletionConflict =
    completion.error instanceof ApiError && completion.error.status === 409

  useEffect(() => {
    if (handoff?.uiPreferences) {
      applyServerUIPreferences(handoff.uiPreferences, { replace: true })
    }
  }, [handoff?.uiPreferences])

  return (
    <AuthStageShell ariaLabelledBy="browser-handoff-title">
      {handoff ? (
        <AuthStageDualBrandMark
          appName={handoff.application.name}
          appIconUrl={handoff.application.iconUrl}
        />
      ) : (
        <AuthStageBrandMark />
      )}

      {handoffQuery.isLoading ? (
        <div className="soha-browser-handoff-loading" role="status">
          <Spin />
          <span>{tr('正在检查安全交接…', 'Verifying secure handoff…')}</span>
        </div>
      ) : handoffQuery.isError || !handoff ? (
        <>
          <header className="soha-browser-handoff-heading">
            <h1 id="browser-handoff-title">
              {tr('无法继续登录交接', 'Unable to continue handoff')}
            </h1>
          </header>
          <ContextFeedback
            showIcon
            icon={<AnimatedIcon name="alert-triangle" />}
            type="error"
            title={tr('无法继续', 'Unable to continue')}
            description={renderInlineErrorDescription(handoffQuery.error)}
          />
          <div className="soha-browser-handoff-actions">
            {isTransientInspectError ? (
              <>
                <Button
                  type="primary"
                  size="large"
                  block
                  onClick={() => void handoffQuery.refetch()}
                >
                  {tr('重试', 'Retry')}
                </Button>
                <Button type="text" size="large" block href={appBrowserPath('/')}>
                  {tr('返回首页', 'Back to home')}
                </Button>
              </>
            ) : (
              <Button type="primary" size="large" block href={appBrowserPath('/')}>
                {tr('返回首页', 'Back to home')}
              </Button>
            )}
          </div>
        </>
      ) : (
        <>
          <header className="soha-browser-handoff-heading">
            <h1 id="browser-handoff-title">{tr('在浏览器中继续', 'Continue in browser')}</h1>
            <p>
              {tr(
                '确认后将为浏览器创建独立会话，不会把桌面端凭据交给网页。',
                'Confirm to create an independent browser session without sharing desktop credentials.',
              )}
            </p>
          </header>

          <div className="soha-browser-handoff-binding">
            <div className="soha-browser-handoff-tile">
              <span className="soha-browser-handoff-tile-icon" aria-hidden="true">
                <AnimatedIcon name="identity" />
              </span>
              <span className="soha-browser-handoff-tile-meta">
                <span>{tr('Soha Connect 账号', 'Soha Connect account')}</span>
                <strong>{handoff.accountName}</strong>
              </span>
            </div>
            <div className="soha-browser-handoff-tile">
              <span className="soha-browser-handoff-tile-icon" aria-hidden="true">
                {handoff.application.iconUrl ? (
                  <img src={handoff.application.iconUrl} alt="" />
                ) : (
                  <AnimatedIcon name="layout-grid" />
                )}
              </span>
              <span className="soha-browser-handoff-tile-meta">
                <span>{tr('目标应用 · 来自 Soha Connect', 'Target app · from Soha Connect')}</span>
                <strong>{handoff.application.name}</strong>
              </span>
            </div>
          </div>

          {completion.error ? (
            <ContextFeedback
              showIcon
              icon={
                <AnimatedIcon name={completion.outcomeUnknown ? 'alert-triangle' : 'x-circle'} />
              }
              type={completion.outcomeUnknown ? 'warning' : 'error'}
              title={
                completion.outcomeUnknown
                  ? tr('请求结果尚未确认', 'Request outcome unknown')
                  : isCompletionExpired
                    ? tr('登录交接已失效', 'Sign-in handoff expired')
                    : isCompletionConflict
                      ? tr('浏览器账号冲突', 'Browser account conflict')
                      : tr('无法完成登录交接', 'Unable to complete sign-in handoff')
              }
              description={renderInlineErrorDescription(
                completion.error,
                completion.outcomeUnknown
                  ? tr(
                      '请先核对目标页面是否已登录，不要重复提交。',
                      'Check whether sign-in completed before trying again.',
                    )
                  : undefined,
              )}
            />
          ) : null}

          <div className="soha-browser-handoff-actions">
            <Button
              type="primary"
              size="large"
              block
              loading={completion.isPending}
              disabled={completion.blocked || isCompletionExpired}
              onClick={() => completion.mutate()}
            >
              {tr('继续登录', 'Continue sign-in')}
            </Button>
            <Button type="text" size="large" block href={appBrowserPath('/')}>
              {tr('取消', 'Cancel')}
            </Button>
          </div>
        </>
      )}

      <footer className="soha-browser-handoff-footer">
        {tr('Soha Connect · 浏览器登录交接', 'Soha Connect · Browser Sign-In Handoff')}
      </footer>
    </AuthStageShell>
  )
}
