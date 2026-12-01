import type {
  PluginActionInvokeEnvelope,
  PluginActionInvokeRequest,
  PluginSandboxSessionEnvelope,
} from '@opensoha/contracts/gen/ts/sohaapi'
import {
  attachPluginFrame,
  buildHostPluginContext,
  preparePluginFrame,
  type HostOptions,
  type Json,
} from '@opensoha/plugin-ui-sdk'
import { Button } from 'antd'
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { useShallow } from 'zustand/react/shallow'

import { ContextFeedback } from '@/components/context-feedback'
import { localeText } from '@/i18n'
import { ApiError, api } from '@/services/api-client'
import { usePreferencesStore } from '@/stores/preferences-store'
import { resolveThemeMode, watchSystemThemeMode } from '@/theme/app-theme'

import './styles.css'

export interface PluginSandboxFrameProps {
  pluginId: string
  version: string
  title: string
  actions: readonly string[]
  connectionId?: string
}

export function PluginSandboxFrame(props: PluginSandboxFrameProps) {
  return (
    <SandboxPanel
      key={JSON.stringify([props.pluginId, props.version, props.connectionId, props.actions])}
      {...props}
    />
  )
}

function SandboxPanel({ pluginId, title, actions, connectionId }: PluginSandboxFrameProps) {
  const [session, setSession] = useState<
    'loading' | 'error' | { version: string; entry: ReturnType<typeof preparePluginFrame> }
  >('loading')
  const [stale, setStale] = useState(false)
  const [generation, setGeneration] = useState(0)
  const locale = usePreferencesStore((state) => state.localeCode)
  const pluginPath = `/plugins/${encodeURIComponent(pluginId)}`

  useEffect(() => {
    let active = true
    async function createSession() {
      try {
        const { data } = await api.post<PluginSandboxSessionEnvelope>(
          `${pluginPath}/sandbox/sessions`,
          {},
        )
        if (!active) return
        const entryURL = new URL(data.entryPath, window.location.origin)
        if (data.pluginId !== pluginId || entryURL.origin !== window.location.origin) {
          throw new Error('invalid_plugin_sandbox_session')
        }
        setSession({ version: data.version, entry: preparePluginFrame(entryURL) })
      } catch {
        if (active) setSession('error')
      }
    }
    void createSession()
    return () => {
      active = false
    }
  }, [generation, pluginId, pluginPath])

  function reload() {
    setSession('loading')
    setStale(false)
    setGeneration((value) => value + 1)
  }

  return (
    <div className="soha-plugin-sandbox">
      {stale && (
        <ContextFeedback
          type="warning"
          showIcon
          title={localeText(locale, '插件版本已变更', 'Plugin version changed')}
          action={
            <Button size="small" onClick={reload}>
              {localeText(locale, '刷新面板', 'Reload Panel')}
            </Button>
          }
        />
      )}
      {session === 'loading' && (
        <ContextFeedback
          type="info"
          title={localeText(locale, '正在加载插件面板…', 'Loading plugin panel…')}
        />
      )}
      {session === 'error' && (
        <ContextFeedback
          type="error"
          title={localeText(locale, '无法加载插件面板', 'Could not load plugin panel')}
          action={
            <Button size="small" onClick={reload}>
              {localeText(locale, '重试', 'Retry')}
            </Button>
          }
        />
      )}
      {typeof session === 'object' && (
        <SandboxDocument
          pluginId={pluginId}
          pluginPath={pluginPath}
          version={session.version}
          entry={session.entry}
          title={title}
          actions={actions}
          connectionId={connectionId}
          onStale={() => setStale(true)}
        />
      )}
    </div>
  )
}

function getSystemTheme() {
  return resolveThemeMode('system')
}

function SandboxDocument({
  pluginId,
  pluginPath,
  version,
  title,
  actions,
  connectionId,
  entry,
  onStale,
}: PluginSandboxFrameProps & {
  pluginPath: string
  entry: ReturnType<typeof preparePluginFrame>
  onStale: () => void
}) {
  const preferences = usePreferencesStore(
    useShallow(
      ({
        themeMode,
        localeCode,
        accentColor,
        lightCanvas,
        lightCanvasColor,
        darkCanvasColor,
        cornerRadius,
        paperGrain,
      }) => ({
        themeMode,
        localeCode,
        accentColor,
        lightCanvas,
        lightCanvasColor,
        darkCanvasColor,
        cornerRadius,
        paperGrain,
      }),
    ),
  )
  const systemTheme = useSyncExternalStore(watchSystemThemeMode, getSystemTheme)
  const theme = preferences.themeMode === 'system' ? systemTheme : preferences.themeMode
  const activeVersion = useRef<string | undefined>(version)
  const bridge = useRef<ReturnType<typeof attachPluginFrame> | null>(null)
  const attached = useRef(false)

  const readContext = useCallback(
    () =>
      buildHostPluginContext({
        ...preferences,
        theme,
        css: window.getComputedStyle(document.documentElement),
      }),
    [preferences, theme],
  )

  useEffect(() => () => bridge.current?.dispose(), [])

  useEffect(() => {
    const update = () => {
      const channel = bridge.current
      if (!channel) return
      try {
        channel.updateContext(readContext())
      } catch {
        // The SDK closes the channel when the document navigates.
        channel.dispose()
        bridge.current = null
      }
    }
    const observer = new MutationObserver(update)
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['style', 'class', 'data-theme-mode'],
    })
    update()
    return () => observer.disconnect()
  }, [readContext])

  const invoke: HostOptions['invoke'] = async (actionId, payload, call) => {
    if (payload !== null && (typeof payload !== 'object' || Array.isArray(payload))) {
      throw new Error('invalid_payload')
    }
    const request: PluginActionInvokeRequest = {
      actionId,
      version: call.version,
      connectionId:
        connectionId ??
        (typeof payload?.connectionId === 'string' ? payload.connectionId : undefined),
      payload: payload ?? undefined,
    }
    try {
      const { data } = await api.postWithSignal<PluginActionInvokeEnvelope>(
        `${pluginPath}/actions`,
        request,
        call.signal,
      )
      return (data.result ?? null) as Json
    } catch (error) {
      if (error instanceof ApiError && error.code === 'stale_version') {
        activeVersion.current = undefined
        if (!call.signal.aborted) onStale()
        // The SDK checks the active version after resolution and rejects the page's call.
        return null
      }
      throw error
    }
  }

  return (
    <iframe
      className="soha-plugin-sandbox__frame"
      title={title}
      sandbox="allow-scripts"
      referrerPolicy="no-referrer"
      src={entry.url}
      onLoad={(event) => {
        if (attached.current) {
          bridge.current?.dispose()
          bridge.current = null
          return
        }
        attached.current = true
        bridge.current = attachPluginFrame({
          frame: event.currentTarget,
          documentNonce: entry.documentNonce,
          pluginId,
          version,
          context: readContext(),
          actions,
          getActiveVersion: () => activeVersion.current,
          invoke,
        })
      }}
    />
  )
}
