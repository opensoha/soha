/** @vitest-environment jsdom */
import { act, isValidElement } from 'react'
import { createRoot } from 'react-dom/client'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import {
  ApiError,
  emitApiError,
  claimApiErrorPresentation,
  apiErrorNotificationKey,
} from '@/services/api-error'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { GlobalApiErrorHandler } from './global-api-error-handler'

const notifications = vi.hoisted(() => ({ warning: vi.fn(), error: vi.fn(), destroy: vi.fn() }))
vi.mock('antd', () => ({ App: { useApp: () => ({ notification: notifications }) } }))
let container: HTMLDivElement
let root: ReturnType<typeof createRoot>
let navigateTo: (path: string) => void = () => {}
function descriptionText(description: unknown) {
  return isValidElement(description) ? renderToStaticMarkup(description) : String(description ?? '')
}
function Location() {
  const location = useLocation()
  const navigate = useNavigate()
  navigateTo = navigate
  return <output>{location.pathname}</output>
}
async function mount(path = '/access/roles') {
  await act(async () => {
    root.render(
      <MemoryRouter initialEntries={[path]}>
        <GlobalApiErrorHandler />
        <Location />
      </MemoryRouter>,
    )
  })
}
async function flushNotifications() {
  await act(async () => vi.advanceTimersByTime(40))
}
beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2026-09-20T00:00:00Z'))
  usePreferencesStore.setState({ localeCode: 'zh_CN' })
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('requestAnimationFrame', (callback: FrameRequestCallback) =>
    window.setTimeout(() => callback(performance.now()), 16),
  )
  vi.stubGlobal('cancelAnimationFrame', (frame: number) => window.clearTimeout(frame))
  container = document.createElement('div')
  document.body.appendChild(container)
  root = createRoot(container)
})
afterEach(async () => {
  await act(async () => root.unmount())
  container.remove()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})
it('deduplicates infrastructure feedback while retaining the request ID', async () => {
  await mount()
  const error = new ApiError(503, 'temporarily unavailable', {
    path: '/access/roles',
    method: 'POST',
    requestId: 'req-503',
  })
  await act(async () => {
    emitApiError(error)
    emitApiError(error)
  })
  await flushNotifications()
  expect(notifications.error).toHaveBeenCalledTimes(1)
  expect(notifications.error).toHaveBeenCalledWith(
    expect.objectContaining({ placement: 'topRight' }),
  )
  expect(descriptionText(notifications.error.mock.calls[0]?.[0]?.description)).toContain('req-503')
  await act(async () => {
    vi.advanceTimersByTime(8000)
    emitApiError(error)
  })
  await flushNotifications()
  expect(notifications.error).toHaveBeenCalledTimes(2)
})
it('keeps permission rejection separate from client validation feedback', async () => {
  await mount()
  await act(async () => {
    emitApiError(new ApiError(403, 'denied', { path: '/access/roles' }))
    emitApiError(new ApiError(409, 'name exists', { path: '/access/roles' }))
  })
  await flushNotifications()
  expect(notifications.warning).toHaveBeenCalledTimes(1)
  expect(notifications.error).not.toHaveBeenCalled()
  expect(container.textContent).toBe('/access/roles')
})
it.each(['/access/roles', '/login'])(
  'handles session expiry from %s without losing the login destination',
  async (path) => {
    await mount(path)
    await act(async () => emitApiError(new ApiError(401, 'expired')))
    expect(container.textContent).toBe('/login')
    expect(notifications.warning).toHaveBeenCalledTimes(1)
  },
)

it('hands a displayed request error to inline feedback and restores fallback after all owners leave', async () => {
  await mount()
  const error = new ApiError(503, 'save unavailable', { path: '/records', method: 'PUT' })
  emitApiError(error)
  await flushNotifications()
  expect(notifications.error).toHaveBeenCalledOnce()
  const release = claimApiErrorPresentation(error)!
  const releaseOther = claimApiErrorPresentation(error)!
  expect(notifications.destroy).toHaveBeenCalledWith(apiErrorNotificationKey(error))
  release()
  emitApiError(error)
  expect(notifications.error).toHaveBeenCalledOnce()
  releaseOther()
  emitApiError(error)
  await flushNotifications()
  expect(notifications.error).toHaveBeenCalledTimes(2)
})

it('does not let inline feedback suppress authentication or an unrelated request', async () => {
  await mount()
  const error = new ApiError(403, 'denied', { path: '/records/first' })
  const release = claimApiErrorPresentation(error)!
  try {
    await act(async () => {
      emitApiError(error)
      emitApiError(new ApiError(403, 'denied', { path: '/records/second' }))
      expect(claimApiErrorPresentation(new ApiError(401, 'expired'))).toBeUndefined()
    })
    await flushNotifications()
    await act(async () => emitApiError(new ApiError(401, 'expired')))
    expect(notifications.warning).toHaveBeenCalledTimes(2)
    expect(container.textContent).toBe('/login')
  } finally {
    release()
  }
})

it('cancels queued fallback when inline feedback claims the query result', async () => {
  await mount()
  const error = new ApiError(503, 'read unavailable', { path: '/records' })
  emitApiError(error)
  const release = claimApiErrorPresentation(error)!
  try {
    await flushNotifications()
    expect(notifications.error).not.toHaveBeenCalled()
  } finally {
    release()
  }
})

it('keeps temporary sign-in recovery failure separate from session expiry', async () => {
  await mount('/portal')
  await act(async () =>
    emitApiError(
      new ApiError(503, '登录状态暂时无法恢复，请稍后重试。', {
        code: 'auth_refresh_unavailable',
        method: 'POST',
        path: '/portal/applications/app/launch',
        requestId: 'req-rejected',
        requestOutcome: 'rejected',
      }),
    ),
  )
  await flushNotifications()
  expect(container.textContent).toBe('/portal')
  expect(notifications.error).not.toHaveBeenCalled()
  expect(notifications.warning).toHaveBeenCalledWith(
    expect.objectContaining({
      title: '登录状态暂时无法恢复',
      duration: 0,
    }),
  )
  expect(descriptionText(notifications.warning.mock.lastCall?.[0]?.description)).toContain(
    'req-rejected',
  )
})

it('does not claim a lost response proves the request never reached the server', async () => {
  await mount()
  await act(async () =>
    emitApiError(new ApiError(0, 'connection lost', { method: 'POST', path: '/records' })),
  )
  await flushNotifications()
  expect(notifications.error).toHaveBeenCalledWith(
    expect.objectContaining({
      duration: 0,
    }),
  )
  expect(descriptionText(notifications.error.mock.lastCall?.[0]?.description)).toContain(
    '未能获取服务响应',
  )
})

it('coalesces multiple cluster read failures into one notice and destroys when all are claimed', async () => {
  await mount('/')
  const first = new ApiError(500, '服务器内部错误', {
    method: 'GET',
    path: '/clusters/study-k3s/configuration/validatingwebhookconfigurations',
    requestId: 'req-1',
  })
  const second = new ApiError(500, '服务器内部错误', {
    method: 'GET',
    path: '/clusters/study-k3s/configuration/hpas',
    requestId: 'req-2',
  })
  await act(async () => {
    emitApiError(first)
    emitApiError(second)
  })
  await flushNotifications()
  expect(notifications.error).toHaveBeenLastCalledWith(
    expect.objectContaining({
      key: 'api-cluster-error:study-k3s',
      title: '集群 study-k3s 暂不可达',
      duration: 6,
    }),
  )
  const desc = descriptionText(notifications.error.mock.lastCall?.[0]?.description)
  expect(desc).toContain('已合并 2 项集群读取失败')
  expect(desc).toContain('req-1')
  expect(desc).toContain('req-2')

  const releaseFirst = claimApiErrorPresentation(first)!
  expect(notifications.destroy).not.toHaveBeenCalledWith('api-cluster-error:study-k3s')
  const releaseSecond = claimApiErrorPresentation(second)!
  expect(notifications.destroy).toHaveBeenCalledWith('api-cluster-error:study-k3s')
  releaseFirst()
  releaseSecond()
})

it('clears previous read fallback notices on route change while preserving auth expiry', async () => {
  await mount('/')
  const error = new ApiError(500, '服务器内部错误', {
    method: 'GET',
    path: '/delivery/execution-history?status=approval&limit=12',
  })
  await act(async () => {
    emitApiError(error)
  })
  await flushNotifications()
  const noticeKey = notifications.error.mock.lastCall?.[0]?.key
  expect(noticeKey).toBe(apiErrorNotificationKey(error))
  notifications.destroy.mockClear()

  await act(async () => {
    navigateTo('/release-board')
  })
  expect(notifications.destroy).toHaveBeenCalledWith(noticeKey)

  notifications.destroy.mockClear()
  await act(async () => emitApiError(new ApiError(401, 'expired')))
  expect(container.textContent).toBe('/login')
  expect(notifications.destroy).not.toHaveBeenCalledWith('api-auth-expired')
})

it('uses auto-dismiss duration for GET 500 reads and persistent duration for POST writes', async () => {
  await mount('/release-board')
  await act(async () => {
    emitApiError(
      new ApiError(500, 'Internal Server Error', {
        method: 'GET',
        path: '/delivery/execution-history?status=approval&limit=12',
      }),
    )
    emitApiError(
      new ApiError(500, 'Save failed', {
        method: 'POST',
        path: '/delivery/workflows',
      }),
    )
  })
  await flushNotifications()
  expect(notifications.error).toHaveBeenNthCalledWith(1, expect.objectContaining({ duration: 6 }))
  expect(notifications.error).toHaveBeenNthCalledWith(2, expect.objectContaining({ duration: 0 }))
})

it('preserves both displayed and queued write failures across navigation', async () => {
  await mount('/release-board')
  const displayedWrite = new ApiError(503, 'Save failed', {
    method: 'PUT',
    path: '/delivery/workflows/workflow',
    requestId: 'req-displayed-write',
  })
  emitApiError(displayedWrite)
  await flushNotifications()

  emitApiError(new ApiError(503, 'Read failed', { path: '/delivery/workflows' }))
  const queuedWrite = new ApiError(0, 'Connection lost', {
    method: 'POST',
    path: '/delivery/workflows',
    requestId: 'req-queued-write',
  })
  emitApiError(queuedWrite)
  await act(async () => navigateTo('/applications'))
  emitApiError(displayedWrite)
  await flushNotifications()

  expect(notifications.destroy).not.toHaveBeenCalled()
  expect(notifications.error).toHaveBeenCalledTimes(2)
  expect(notifications.error).toHaveBeenLastCalledWith(
    expect.objectContaining({ key: apiErrorNotificationKey(queuedWrite), duration: 0 }),
  )
  expect(descriptionText(notifications.error.mock.lastCall?.[0]?.description)).toContain(
    'req-queued-write',
  )
})

it('discards write diagnostics when the authenticated session changes', async () => {
  await mount()
  const displayed = new ApiError(503, 'Save failed', { method: 'PUT', path: '/records/1' })
  emitApiError(displayed)
  await flushNotifications()

  emitApiError(new ApiError(503, 'Delete failed', { method: 'DELETE', path: '/records/2' }))
  await act(async () => {
    useAuthStore.setState(({ sessionGeneration }) => ({ sessionGeneration: sessionGeneration + 1 }))
  })
  await flushNotifications()

  expect(notifications.destroy).toHaveBeenCalledWith(apiErrorNotificationKey(displayed))
  expect(notifications.error).toHaveBeenCalledOnce()
})

it('localizes global error notifications when localeCode is en_US', async () => {
  const prevLocale = usePreferencesStore.getState().localeCode
  usePreferencesStore.setState({ localeCode: 'en_US' })
  try {
    await mount()
    await act(async () => {
      emitApiError(
        new ApiError(500, 'Boom', {
          path: '/access/roles',
          method: 'POST',
          requestId: 'req-en-500',
        }),
      )
    })
    await flushNotifications()
    expect(notifications.error).toHaveBeenLastCalledWith(
      expect.objectContaining({
        placement: 'topRight',
        title: 'Server request failed',
      }),
    )
    const desc = descriptionText(notifications.error.mock.lastCall?.[0]?.description)
    expect(desc).toContain('Boom (500)')
    expect(desc).toContain('View details')
    expect(desc).toContain('Request ID: req-en-500')
  } finally {
    usePreferencesStore.setState({ localeCode: prevLocale })
  }
})
