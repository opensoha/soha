import { useEffect, useRef } from 'react'
import { App } from 'antd'
import { useLocation, useNavigate } from 'react-router-dom'
import { localeText } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import type { ApiErrorEventDetail } from '@/services/api-error'
import {
  API_ERROR_EVENT,
  API_ERROR_PRESENTED_EVENT,
  apiErrorNotificationKey,
  isApiErrorPresented,
} from '@/services/api-error'
import { getDefaultNotificationPlacement } from '@/utils/notification-placement'

const NOTIFICATION_DEDUP_WINDOW_MS = 8_000
const READ_FALLBACK_DURATION_SEC = 6

type ClusterFailureGroup = {
  clusterId: string
  status: number
  message: string
  items: Map<string, string>
}

function isReadMethod(method?: string) {
  return ['GET', 'HEAD'].includes((method ?? 'GET').toUpperCase())
}

function requestLabel(error: ApiErrorEventDetail) {
  const method = error.method ?? 'GET'
  return error.path ? `${method} ${error.path}` : method
}

function formatErrorDetailLine(
  error: ApiErrorEventDetail,
  localeCode: 'zh_CN' | 'en_US',
) {
  const statusSuffix = error.status > 0 ? ` (${error.status})` : ''
  const requestIdSuffix = error.requestId
    ? ` · ${localeText(localeCode, `请求 ID: ${error.requestId}`, `Request ID: ${error.requestId}`)}`
    : ''
  return `${requestLabel(error)}${statusSuffix}${requestIdSuffix}`
}

function extractClusterId(path?: string): string | null {
  const cleanPath = (path ?? '').split('?')[0]
  const match = cleanPath.match(/^\/clusters\/([^/]+)\//)
  if (!match || match[1] === 'capabilities') return null
  try {
    return decodeURIComponent(match[1])
  } catch {
    return match[1]
  }
}

function renderCompactDescription(
  summary: string,
  details: string[],
  localeCode: 'zh_CN' | 'en_US',
) {
  if (details.length === 0) return summary
  return (
    <div>
      <div>{summary}</div>
      <details className="soha-operation-feedback-details">
        <summary>{localeText(localeCode, '查看详情', 'View details')}</summary>
        {details.map((line, index) => (
          <div key={index}>{line}</div>
        ))}
      </details>
    </div>
  )
}

export function GlobalApiErrorHandler() {
  const { notification } = App.useApp()
  const navigate = useNavigate()
  const location = useLocation()
  const locationRef = useRef(location)
  locationRef.current = location
  const navigateRef = useRef(navigate)
  navigateRef.current = navigate
  const sessionGeneration = useAuthStore((state) => state.sessionGeneration)
  const previousScope = useRef({ pathname: location.pathname, sessionGeneration })
  const lastShownAt = useRef(new Map<string, { at: number; read: boolean }>())
  const queuedFramesRef = useRef(new Map<string, { frame: number; read: boolean }>())
  const activeNoticesRef = useRef(new Map<string, boolean>())
  const clusterFailuresRef = useRef(new Map<string, ClusterFailureGroup>())
  const keyToClusterKeyRef = useRef(new Map<string, string>())

  useEffect(() => {
    const sessionChanged = previousScope.current.sessionGeneration !== sessionGeneration
    if (!sessionChanged && previousScope.current.pathname === location.pathname) return
    previousScope.current = { pathname: location.pathname, sessionGeneration }
    for (const [key, { frame, read }] of queuedFramesRef.current) {
      if (!sessionChanged && !read) continue
      window.cancelAnimationFrame(frame)
      queuedFramesRef.current.delete(key)
    }
    for (const [key, read] of activeNoticesRef.current) {
      if (!sessionChanged && !read) continue
      notification.destroy(key)
      activeNoticesRef.current.delete(key)
    }
    clusterFailuresRef.current.clear()
    keyToClusterKeyRef.current.clear()
    for (const [key, shown] of lastShownAt.current) {
      if (sessionChanged || shown.read || Date.now() - shown.at >= NOTIFICATION_DEDUP_WINDOW_MS) {
        lastShownAt.current.delete(key)
      }
    }
  }, [location.pathname, notification, sessionGeneration])

  useEffect(() => {
    const queuedFrames = queuedFramesRef.current
    const activeNotices = activeNoticesRef.current
    const clusterFailures = clusterFailuresRef.current
    const keyToClusterKey = keyToClusterKeyRef.current

    const showClusterError = (clusterKey: string, group: ClusterFailureGroup) => {
      const localeCode = usePreferencesStore.getState().localeCode
      const count = group.items.size
      const placement = getDefaultNotificationPlacement()
      const summary =
        count > 1
          ? localeText(
              localeCode,
              `已合并 ${count} 项集群读取失败`,
              `Combined ${count} cluster read failures`,
            )
          : group.status === 0
            ? localeText(localeCode, '未能获取服务响应', 'Unable to reach the service')
            : group.message
      notification.error({
        key: clusterKey,
        className: 'soha-api-error-notification',
        placement,
        title: localeText(
          localeCode,
          `集群 ${group.clusterId} 暂不可达`,
          `Cluster ${group.clusterId} is unreachable`,
        ),
        duration: READ_FALLBACK_DURATION_SEC,
        description: renderCompactDescription(summary, [...group.items.values()], localeCode),
      })
    }

    const showApiError = (error: ApiErrorEventDetail) => {
      if (isApiErrorPresented(error)) return

      const key = apiErrorNotificationKey(error)
      const now = Date.now()
      const last = lastShownAt.current.get(key)
      if (last && now - last.at < NOTIFICATION_DEDUP_WINDOW_MS) {
        return
      }
      const read = error.kind !== 'auth' && isReadMethod(error.method)
      lastShownAt.current.set(key, { at: now, read })

      const localeCode = usePreferencesStore.getState().localeCode
      const placement = getDefaultNotificationPlacement()
      const detailLine = formatErrorDetailLine(error, localeCode)

      if (error.kind === 'auth') {
        const currentLocation = locationRef.current
        notification.warning({
          key: 'api-auth-expired',
          className: 'soha-api-error-notification',
          placement,
          title: localeText(localeCode, '登录状态已失效', 'Sign-in session expired'),
          description: renderCompactDescription(
            localeText(localeCode, '请重新登录后继续操作。', 'Sign in again to continue.'),
            [detailLine],
            localeCode,
          ),
        })
        if (!currentLocation.pathname.startsWith('/login')) {
          navigateRef.current('/login', { replace: true, state: { from: currentLocation } })
        }
        return
      }

      if (error.code === 'auth_refresh_unavailable') {
        activeNotices.set(key, read)
        notification.warning({
          key,
          className: 'soha-api-error-notification',
          placement,
          title: localeText(
            localeCode,
            '登录状态暂时无法恢复',
            'Sign-in recovery is temporarily unavailable',
          ),
          description: renderCompactDescription(error.message, [detailLine], localeCode),
          duration: 0,
          onClose: () => activeNotices.delete(key),
        })
        return
      }

      if ((error.kind === 'server' || error.kind === 'network') && read) {
        const clusterId = extractClusterId(error.path)
        if (clusterId) {
          const clusterKey = `api-cluster-error:${clusterId}`
          let group = clusterFailures.get(clusterKey)
          if (!group) {
            group = {
              clusterId,
              status: error.status,
              message: error.message,
              items: new Map(),
            }
            clusterFailures.set(clusterKey, group)
          }
          group.status = error.status
          group.message = error.message
          group.items.set(key, detailLine)
          keyToClusterKey.set(key, clusterKey)
          activeNotices.set(clusterKey, true)
          showClusterError(clusterKey, group)
          return
        }
      }

      const duration = read ? READ_FALLBACK_DURATION_SEC : 0

      if (error.kind === 'forbidden') {
        activeNotices.set(key, read)
        notification.warning({
          key,
          className: 'soha-api-error-notification',
          placement,
          title: localeText(localeCode, '没有权限访问该资源', 'Access denied'),
          duration,
          onClose: () => activeNotices.delete(key),
          description: renderCompactDescription(
            localeText(localeCode, '该请求被服务端拒绝。', 'The server rejected this request.'),
            [detailLine],
            localeCode,
          ),
        })
        return
      }

      if (error.kind === 'server') {
        activeNotices.set(key, read)
        notification.error({
          key,
          className: 'soha-api-error-notification',
          placement,
          title: localeText(localeCode, '服务端处理失败', 'Server request failed'),
          duration,
          onClose: () => activeNotices.delete(key),
          description: renderCompactDescription(
            localeText(
              localeCode,
              `${error.message}（${error.status}）`,
              `${error.message} (${error.status})`,
            ),
            [detailLine],
            localeCode,
          ),
        })
        return
      }

      if (error.kind === 'network') {
        activeNotices.set(key, read)
        notification.error({
          key,
          className: 'soha-api-error-notification',
          placement,
          title: localeText(localeCode, '无法连接 API 服务', 'Unable to connect to API'),
          duration,
          onClose: () => activeNotices.delete(key),
          description: renderCompactDescription(
            localeText(
              localeCode,
              '未能获取服务响应，请检查连接。',
              'No response received. Check your connection and try again.',
            ),
            [detailLine],
            localeCode,
          ),
        })
      }
    }

    const handleApiError = (event: Event) => {
      const error = (event as CustomEvent<ApiErrorEventDetail>).detail
      if (!error || isApiErrorPresented(error)) return
      if (error.kind === 'auth') return showApiError(error)
      const key = apiErrorNotificationKey(error)
      if (queuedFrames.has(key)) return
      const queued = { frame: 0, read: isReadMethod(error.method) }
      // Let the query result commit before choosing a fallback notification.
      queued.frame = window.requestAnimationFrame(() => {
        queued.frame = window.requestAnimationFrame(() => {
          queuedFrames.delete(key)
          showApiError(error)
        })
      })
      queuedFrames.set(key, queued)
    }

    const handleInlinePresentation = (event: Event) => {
      const key = (event as CustomEvent<string>).detail
      const queued = queuedFrames.get(key)
      if (queued) window.cancelAnimationFrame(queued.frame)
      queuedFrames.delete(key)
      lastShownAt.current.delete(key)

      const clusterKey = keyToClusterKey.get(key)
      if (clusterKey) {
        keyToClusterKey.delete(key)
        const group = clusterFailures.get(clusterKey)
        if (group) {
          group.items.delete(key)
          if (group.items.size === 0) {
            clusterFailures.delete(clusterKey)
            activeNotices.delete(clusterKey)
            notification.destroy(clusterKey)
          } else {
            showClusterError(clusterKey, group)
          }
        }
        return
      }

      activeNotices.delete(key)
      notification.destroy(key)
    }
    window.addEventListener(API_ERROR_EVENT, handleApiError)
    window.addEventListener(API_ERROR_PRESENTED_EVENT, handleInlinePresentation)
    return () => {
      window.removeEventListener(API_ERROR_EVENT, handleApiError)
      window.removeEventListener(API_ERROR_PRESENTED_EVENT, handleInlinePresentation)
      queuedFrames.forEach(({ frame }) => window.cancelAnimationFrame(frame))
      queuedFrames.clear()
    }
  }, [notification])

  return null
}
