import { useEffect, useRef, useState } from 'react'
import type { KubernetesResourceStreamEvent } from '@opensoha/contracts/gen/ts/sohaapi'
import { buildSameOriginStreamURL, withStreamTicket } from '@/features/auth'

export type KubernetesResourceStreamStatus =
  | 'idle'
  | 'connecting'
  | 'live'
  | 'reconnecting'
  | 'polling'
  | 'degraded'

interface KubernetesResourceStreamOptions {
  clusterId?: string | null
  namespaces?: string | null
  kinds: string[]
  enabled?: boolean
  fallbackIntervalMs?: number | false
  /** Opt in only when onEvent refreshes the complete collection. */
  eventDebounceMs?: number
  onEvent: (event: KubernetesResourceStreamEvent) => void
  onFallback?: () => void
  onResyncRequired?: () => unknown
}

export function useKubernetesResourceStream({
  clusterId,
  namespaces,
  kinds,
  enabled = true,
  fallbackIntervalMs = 15_000,
  eventDebounceMs = 0,
  onEvent,
  onFallback,
  onResyncRequired,
}: KubernetesResourceStreamOptions) {
  const [status, setStatus] = useState<KubernetesResourceStreamStatus>('idle')
  const [lastEventAt, setLastEventAt] = useState<string>()
  const onEventRef = useRef(onEvent)
  const onFallbackRef = useRef(onFallback)
  const onResyncRequiredRef = useRef(onResyncRequired)
  const statusRef = useRef(status)
  const kindsKey = kinds
    .map((kind) => kind.trim())
    .filter(Boolean)
    .sort()
    .join(',')

  onEventRef.current = onEvent
  onFallbackRef.current = onFallback
  onResyncRequiredRef.current = onResyncRequired
  statusRef.current = status

  useEffect(() => {
    const normalizedClusterId = clusterId?.trim()
    if (!enabled || !normalizedClusterId) {
      setStatus('idle')
      return
    }
    let stopped = false
    let socket: WebSocket | undefined
    let reconnectTimer: ReturnType<typeof setTimeout> | undefined
    let attempt = 0
    let resyncRevision = 0
    let eventTimer: ReturnType<typeof setTimeout> | undefined
    let queuedEvent: KubernetesResourceStreamEvent | undefined
    const clearQueuedEvent = () => {
      if (eventTimer) clearTimeout(eventTimer)
      eventTimer = undefined
      queuedEvent = undefined
    }
    const flushEvent = () => {
      eventTimer = undefined
      const event = queuedEvent
      queuedEvent = undefined
      if (stopped || !event) return
      setLastEventAt(event.observedAt)
      onEventRef.current(event)
    }

    const connect = async () => {
      setStatus(attempt === 0 ? 'connecting' : 'reconnecting')
      try {
        const url = buildSameOriginStreamURL(
          `/api/v1/clusters/${encodeURIComponent(normalizedClusterId)}/resources/stream`,
          'ws',
        )
        if (namespaces?.trim()) url.searchParams.set('namespaces', namespaces.trim())
        if (kindsKey) url.searchParams.set('kinds', kindsKey)
        const ticketedURL = await withStreamTicket(url)
        if (stopped) return
        socket = new WebSocket(ticketedURL)
        socket.onopen = () => {
          if (stopped) return
          attempt = 0
          setStatus('connecting')
        }
        socket.onmessage = (message) => {
          if (stopped) return
          try {
            const event = JSON.parse(String(message.data)) as KubernetesResourceStreamEvent
            if (event.type === 'status') {
              resyncRevision += 1
              setLastEventAt(event.observedAt)
              setStatus(
                event.cacheStatus === 'live'
                  ? 'live'
                  : event.cacheStatus === 'warming'
                    ? 'connecting'
                    : 'degraded',
              )
              return
            }
            if (event.type === 'reset' || event.type === 'error' || event.resyncRequired) {
              const revision = ++resyncRevision
              clearQueuedEvent()
              setLastEventAt(event.observedAt)
              setStatus('degraded')
              const resync = onResyncRequiredRef.current
              if (!resync) {
                onEventRef.current(event)
                return
              }
              const resyncResult = resync()
              void Promise.resolve(resyncResult).then(
                () => {
                  if (stopped || revision !== resyncRevision || event.type === 'error') return
                  if (event.cacheStatus === 'warming') setStatus('connecting')
                  else if (event.cacheStatus !== 'degraded') setStatus('live')
                },
                () => {
                  if (!stopped && revision === resyncRevision) setStatus('degraded')
                },
              )
              return
            }
            queuedEvent = event
            if (eventDebounceMs > 0) {
              if (!eventTimer) eventTimer = setTimeout(flushEvent, eventDebounceMs)
            } else flushEvent()
          } catch {
            resyncRevision += 1
            setStatus('degraded')
          }
        }
        socket.onerror = () => {
          resyncRevision += 1
          if (!stopped) setStatus('degraded')
        }
        socket.onclose = (event) => {
          if (stopped) return
          if (event.code === 4401 || event.code === 4403) {
            stopped = true
            setStatus('degraded')
            return
          }
          resyncRevision += 1
          attempt += 1
          setStatus(attempt > 3 ? 'polling' : 'reconnecting')
          reconnectTimer = setTimeout(connect, Math.min(15_000, 1000 * 2 ** Math.min(attempt, 4)))
        }
      } catch (err) {
        if (stopped) return
        const httpStatus =
          err && typeof err === 'object'
            ? ((err as { status?: number; response?: { status?: number } }).status ??
              (err as { response?: { status?: number } }).response?.status)
            : undefined
        if (httpStatus === 401 || httpStatus === 403) {
          stopped = true
          setStatus('degraded')
          return
        }
        attempt += 1
        setStatus(attempt > 3 ? 'polling' : 'reconnecting')
        reconnectTimer = setTimeout(connect, Math.min(15_000, 1000 * 2 ** Math.min(attempt, 4)))
      }
    }

    const fallbackTimer =
      typeof fallbackIntervalMs === 'number' && fallbackIntervalMs > 0
        ? setInterval(() => {
            if (!document.hidden && statusRef.current !== 'live') onFallbackRef.current?.()
          }, fallbackIntervalMs)
        : undefined
    void connect()
    return () => {
      stopped = true
      if (reconnectTimer) clearTimeout(reconnectTimer)
      if (fallbackTimer) clearInterval(fallbackTimer)
      clearQueuedEvent()
      socket?.close()
    }
  }, [clusterId, enabled, eventDebounceMs, fallbackIntervalMs, kindsKey, namespaces])

  return { status, lastEventAt, live: status === 'live' }
}
