/** @vitest-environment jsdom */

import { MessageChannel } from 'node:worker_threads'
import type { PluginContext } from '@opensoha/plugin-ui-sdk'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { ApiError } from '@/services/api-error'
import { usePreferencesStore } from '@/stores/preferences-store'
import { PluginSandboxFrame } from './plugin-sandbox-frame'

const api = vi.hoisted(() => ({ post: vi.fn(), postWithSignal: vi.fn() }))
vi.mock('@/services/api-client', async () => ({
  api,
  ApiError: (await import('@/services/api-error')).ApiError,
}))

type PluginMessage = {
  type: string
  pluginId: string
  version: string
  protocol: string
  nonce: string
  challenge: string
  context: PluginContext
  code?: string
  ok?: boolean
  result?: unknown
}

const pluginId = 'example.storage'
const version = '1.0.0'
const title = 'Plugin diagnostics'
const sessionPath = '/plugins/example.storage/sandbox/sessions'
const entryPath = (token: string) => `/api/v1${sessionPath}/${token}/assets/index.html`

function sessionResponse(activeVersion: string, token: string) {
  return {
    data: {
      pluginId,
      version: activeVersion,
      entryPath: entryPath(token),
      expiresAt: '2026-12-01T00:05:00Z',
    },
  }
}

let media: EventTarget & { matches: boolean }
let root: Root
let container: HTMLElement
const channels: MessageChannel[] = []
let restorePrefs: ReturnType<typeof usePreferencesStore.getState>

beforeEach(() => {
  api.post.mockResolvedValue(sessionResponse(version, 'first-session-token'))
  restorePrefs = usePreferencesStore.getState()
  usePreferencesStore.setState({
    themeMode: 'system',
    lightCanvas: 'apple',
    lightCanvasColor: '#eef0f2',
    darkCanvasColor: '#111111',
    accentColor: '#336699',
    cornerRadius: 8,
    localeCode: 'en_US',
    paperGrain: true,
  })
  media = Object.assign(new EventTarget(), { matches: false })
  vi.stubGlobal('matchMedia', () => media)
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  container = document.body.appendChild(document.createElement('div'))
  root = createRoot(container)
})

afterEach(async () => {
  await act(async () => root.unmount())
  for (const { port1, port2 } of channels.splice(0)) {
    port1.close()
    port2.close()
  }
  container.remove()
  document.documentElement.style.removeProperty('--soha-test-panel')
  usePreferencesStore.setState(restorePrefs)
  vi.resetAllMocks()
  vi.unstubAllGlobals()
})

async function render(activeVersion = version) {
  await act(async () => {
    root.render(
      <PluginSandboxFrame
        pluginId={pluginId}
        version={activeVersion}
        title={title}
        actions={['storage.probe']}
        connectionId="bound-connection"
      />,
    )
  })
  return container.querySelector('iframe')!
}

async function connect(frame: HTMLIFrameElement) {
  const page = frame.contentWindow!
  if (!frame.sandbox) {
    Object.defineProperty(frame, 'sandbox', {
      value: { length: 1, contains: (value: string) => frame.getAttribute('sandbox') === value },
    })
  }
  const send = vi.spyOn(page, 'postMessage').mockImplementation(() => {})
  await act(async () => frame.dispatchEvent(new Event('load')))
  const discovery = send.mock.calls[0][0] as PluginMessage
  expect(discovery.type).toBe('discover')

  const channel = new MessageChannel()
  channels.push(channel)
  const messages: PluginMessage[] = []
  channel.port2.on('message', (message: PluginMessage) => messages.push(message))
  const id = { pluginId, version: discovery.version, protocol: discovery.protocol }
  const documentNonce = new URLSearchParams(new URL(frame.src).hash.slice(1)).get('sohaDocument')
  window.dispatchEvent(
    Object.assign(new Event('message'), {
      source: page,
      origin: 'null',
      data: {
        ...id,
        type: 'hello',
        challenge: discovery.challenge,
        documentNonce,
        boot: 'a'.repeat(64),
      },
      ports: [channel.port1],
    }),
  )
  await vi.waitFor(() => expect(messages[0]?.type).toBe('init'))
  const invoke = (request: number) =>
    channel.port2.postMessage({
      ...id,
      type: 'invoke',
      nonce: messages[0].nonce,
      request,
      actionId: 'storage.probe',
      payload: { connectionId: 'page-connection' },
    })
  return { messages, invoke }
}

describe('PluginSandboxFrame', () => {
  it('updates the open document on palette, CSS, system theme and locale changes', async () => {
    document.documentElement.style.setProperty('--soha-test-panel', '#ffffff')
    const frame = await render()
    expect(frame.title).toBe(title)
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts')
    expect(frame.referrerPolicy || frame.getAttribute('referrerpolicy')).toBe('no-referrer')
    expect(api.post).toHaveBeenCalledWith(sessionPath, {})
    expect(new URL(frame.src).pathname).toBe(entryPath('first-session-token'))
    const { messages } = await connect(frame)
    expect(messages[0].context).toMatchObject({
      theme: 'light',
      locale: 'en-US',
      tokens: { '--soha-test-panel': '#ffffff' },
      palette: {
        accentColor: '#336699',
        canvasPreset: 'apple',
        canvasColor: '#eef0f2',
        cornerRadius: 8,
        paperGrain: true,
      },
    })

    await act(async () => {
      usePreferencesStore.setState({
        accentColor: '#993366',
        localeCode: 'zh_CN',
        cornerRadius: 12,
        paperGrain: false,
      })
      document.documentElement.style.setProperty('--soha-test-panel', '#000000')
      media.matches = true
      media.dispatchEvent(new Event('change'))
    })
    await vi.waitFor(() =>
      expect(messages.at(-1)?.context).toMatchObject({
        theme: 'dark',
        locale: 'zh-CN',
        tokens: { '--soha-test-panel': '#000000' },
        palette: {
          accentColor: '#993366',
          canvasColor: '#111111',
          cornerRadius: 12,
          paperGrain: false,
        },
      }),
    )

    await act(async () =>
      usePreferencesStore.setState({
        themeMode: 'light',
        lightCanvas: 'mist',
        lightCanvasColor: '#f0e8ee',
      }),
    )
    await vi.waitFor(() =>
      expect(messages.at(-1)?.context).toMatchObject({
        theme: 'light',
        palette: { canvasPreset: 'mist', canvasColor: '#f0e8ee' },
      }),
    )
    expect(container.querySelector('iframe')).toBe(frame)
    expect(api.post).toHaveBeenCalledTimes(1)
  })

  it('waits for the session, shows errors, and retries session creation', async () => {
    let rejectSession!: (error: Error) => void
    api.post.mockReturnValueOnce(
      new Promise((_, reject) => {
        rejectSession = reject
      }),
    )
    await render()
    expect(container.textContent).toContain('Loading plugin panel')
    expect(container.querySelector('iframe')).toBeNull()

    await act(async () => rejectSession(new ApiError(503, 'Service unavailable')))
    expect(container.textContent).toContain('Could not load plugin panel')
    expect(container.querySelector('iframe')).toBeNull()
    expect(container.querySelector('button')?.textContent).toBe('Retry')

    await act(async () => container.querySelector('button')!.click())
    expect(api.post).toHaveBeenCalledTimes(2)
    expect(container.querySelector('iframe')).toBeTruthy()
  })

  it('creates a fresh session when the supplied version changes', async () => {
    const frame = await render()
    api.post.mockResolvedValueOnce(sessionResponse('2.0.0', 'updated-session-token'))
    const replacement = await render('2.0.0')
    expect(api.post).toHaveBeenCalledTimes(2)
    expect(replacement).not.toBe(frame)
    expect(new URL(replacement.src).pathname).toBe(entryPath('updated-session-token'))
  })

  it('forwards the bound action and returns stale_version over the SDK before reloading', async () => {
    api.postWithSignal.mockResolvedValueOnce({ data: { result: { runtimeReady: true } } })
    api.postWithSignal.mockRejectedValueOnce(
      new ApiError(409, 'Conflict', { code: 'stale_version' }),
    )
    const frame = await render()
    const { messages, invoke } = await connect(frame)
    invoke(1)
    await vi.waitFor(() =>
      expect(messages.at(-1)).toMatchObject({
        type: 'reply',
        ok: true,
        result: { runtimeReady: true },
      }),
    )
    expect(api.postWithSignal).toHaveBeenCalledWith(
      '/plugins/example.storage/actions',
      {
        actionId: 'storage.probe',
        connectionId: 'bound-connection',
        version,
        payload: { connectionId: 'page-connection' },
      },
      expect.any(AbortSignal),
    )

    await act(async () => {
      invoke(2)
      await vi.waitFor(() =>
        expect(messages.at(-1)).toMatchObject({ type: 'reply', ok: false, code: 'stale_version' }),
      )
    })
    expect(container.querySelector('[role="alert"]')?.textContent).toContain(
      'Plugin version changed',
    )

    invoke(3)
    await vi.waitFor(() =>
      expect(messages.filter((message) => message.code === 'stale_version')).toHaveLength(2),
    )
    expect(api.postWithSignal).toHaveBeenCalledTimes(2)

    api.post.mockResolvedValueOnce(sessionResponse('2.0.0', 'reloaded-session-token'))
    await act(async () => container.querySelector('button')!.click())
    expect(api.post).toHaveBeenCalledTimes(2)
    expect(api.post).toHaveBeenLastCalledWith(sessionPath, {})
    expect(container.querySelector('[role="alert"]')).toBeNull()
    const replacement = container.querySelector('iframe')!
    expect(replacement).not.toBe(frame)
    expect(new URL(replacement.src).pathname).toBe(entryPath('reloaded-session-token'))
    const { messages: replacementMessages } = await connect(replacement)
    expect(replacementMessages[0].version).toBe('2.0.0')
  })

  it('forwards another 409 code without treating it as a stale version', async () => {
    api.postWithSignal.mockRejectedValueOnce(
      new ApiError(409, 'Conflict', { code: 'plugin_not_enabled' }),
    )
    api.postWithSignal.mockResolvedValueOnce({ data: { result: { runtimeReady: true } } })
    const frame = await render()
    const { messages, invoke } = await connect(frame)

    invoke(1)
    await vi.waitFor(() =>
      expect(messages.at(-1)).toMatchObject({
        type: 'reply',
        ok: false,
        code: 'plugin_not_enabled',
      }),
    )
    expect(container.querySelector('[role="alert"]')).toBeNull()

    invoke(2)
    await vi.waitFor(() =>
      expect(messages.at(-1)).toMatchObject({
        type: 'reply',
        ok: true,
        result: { runtimeReady: true },
      }),
    )
    expect(api.postWithSignal).toHaveBeenCalledTimes(2)
    expect(container.querySelector('[role="alert"]')).toBeNull()
  })
})
