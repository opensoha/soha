import {
  createContext,
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useContext,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import { flushSync } from 'react-dom'
import { useStore } from 'zustand'
import type { DockCard, DockOrder, DockPositions } from './dock-geometry'
import { createSessionDockStore } from './store'
import { Badge, Tooltip } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { HeaderActionButton } from '@/components/header-action-button'
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { DOCK_GAP, RESERVED_RIGHT_RAIL_WIDTH, resolveSessionDockPlacement } from './placement'
import {
  normalizeRealtimeSession,
  sessionReferenceMatchesScope,
  type RealtimeSession,
  type RealtimeSessionInput,
  type RealtimeSessionWorkbench,
} from './types'

const RealtimeSessionDockPanel = lazy(async () => {
  const module = await import('./session-dock-panel')
  return { default: module.RealtimeSessionDockPanel }
})

interface RealtimeSessionDockContextValue {
  workbench: RealtimeSessionWorkbench
  activeClusterId: string | null
  activeSessionKeys: Record<string, string>
  canDockRight: boolean
  closeSession: (sessionId: string) => void
  dockOpen: boolean
  order: DockOrder
  maximizeDock: () => void
  maximized: boolean
  creationMaximized: boolean
  toggleCreationMaximized: () => void
  minimizeDock: () => void
  openSession: (input: RealtimeSessionInput) => void
  sessions: RealtimeSession[]
  setActiveSession: (clusterId: string, sessionId: string) => void
  moveCard: (card: DockCard, order: DockOrder) => void
  toggleDock: () => void
}

const RealtimeSessionDockContext = createContext<RealtimeSessionDockContextValue | null>(null)

export function useRealtimeSessionDock() {
  const context = useContext(RealtimeSessionDockContext)
  if (!context) {
    throw new Error('useRealtimeSessionDock must be used inside RealtimeSessionDockProvider')
  }
  return context
}

interface SessionDockProps {
  children: ReactNode
  visible: boolean
  ownerKey?: string
  workbench: RealtimeSessionWorkbench
  scopeKey?: string
  validateReference?: (session: RealtimeSession, localeCode: string) => Promise<void>
  creation?: ReactNode
  creating?: boolean
}

export function RealtimeSessionDockProvider(props: SessionDockProps) {
  return <SessionDockOwner key={props.ownerKey || 'anonymous'} {...props} />
}

function SessionDockOwner({
  children,
  visible,
  ownerKey,
  workbench,
  scopeKey,
  validateReference,
  creation,
  creating = false,
}: SessionDockProps) {
  const isPilotMock = import.meta.env.VITE_UI_PILOT_MOCK === '1'
  const platformClusterId = usePlatformScopeStore((state) => state.clusterId)
  const effectivePlatformClusterId = platformClusterId ?? (isPilotMock ? 'cluster-a' : null)
  const store = useMemo(
    () => createSessionDockStore(workbench, ownerKey, scopeKey),
    [workbench, ownerKey, scopeKey],
  )
  const { sessions, activeSessionKeys, selectedClusterId } = useStore(store)
  const activeClusterId = workbench === 'platform' ? effectivePlatformClusterId : selectedClusterId
  const setSessions = useCallback(
    (value: RealtimeSession[] | ((current: RealtimeSession[]) => RealtimeSession[])) => {
      store.setState((state) => ({
        sessions: typeof value === 'function' ? value(state.sessions) : value,
      }))
    },
    [store],
  )
  const setActiveSessionKeys = useCallback(
    (value: (current: Record<string, string>) => Record<string, string>) => {
      store.setState((state) => ({ activeSessionKeys: value(state.activeSessionKeys) }))
    },
    [store],
  )
  const [openedScope, setOpenedScope] = useState<string | undefined>()
  const [isOpen, setIsOpen] = useState(false)
  const [expanded, setExpanded] = useState<DockCard | null>(null)
  const [wasCreating, setWasCreating] = useState(creating)
  const creationMaximized = expanded === 'creation'
  const maximized = expanded === 'sessions'
  const dockOpen = isOpen && openedScope === scopeKey && !creationMaximized
  const creationVisible = creating && !maximized
  if (wasCreating !== creating) {
    setWasCreating(creating)
    if (creating || creationMaximized) setExpanded(null)
  }
  const [customPositions, setCustomPositions] = useState<DockPositions>()
  const [first, setFirst] = useState<DockCard>('creation')
  // A maximized peer is still open, so restoring it must preserve the user's order.
  if (creating !== isOpen) {
    const onlyCard = creating ? 'creation' : 'sessions'
    if (first !== onlyCard) setFirst(onlyCard)
  }
  const [layoutMetrics, setLayoutMetrics] = useState(() => {
    const viewportWidth = typeof window !== 'undefined' ? window.innerWidth : 1440
    return {
      viewportWidth,
      workspaceWidth: Math.max(0, viewportWidth - 136),
      inspectorWidth: 0,
    }
  })

  useEffect(() => {
    if (typeof window === 'undefined' || typeof document === 'undefined') return undefined
    const measure = () => {
      const viewportWidth = window.innerWidth
      const workspaceEl = document.querySelector<HTMLElement>('.soha-workspace-body')
      const inspectorEl = document.querySelector<HTMLElement>(
        '.soha-split-card-drawer:not([hidden]):not(.is-closed)',
      )
      const measuredWorkspace = workspaceEl?.clientWidth || 0
      const padLeft = workspaceEl
        ? parseFloat(window.getComputedStyle(workspaceEl).paddingLeft || '0') || 0
        : 0
      const fallbackWorkspace = Math.max(0, viewportWidth - 136)
      const nextWorkspaceWidth =
        measuredWorkspace > 0
          ? Math.max(0, measuredWorkspace - padLeft - DOCK_GAP)
          : fallbackWorkspace
      const nextInspectorWidth = inspectorEl
        ? inspectorEl.offsetWidth || inspectorEl.clientWidth || 400
        : 0
      let leftOffset = DOCK_GAP
      if (workspaceEl) {
        const rect = workspaceEl.getBoundingClientRect()
        if (rect.width > 0 || rect.left > 0) {
          leftOffset = Math.max(DOCK_GAP, Math.round(rect.left + padLeft))
        }
      }
      document.documentElement.style.setProperty(
        '--soha-session-dock-left-offset',
        `${leftOffset}px`,
      )
      setLayoutMetrics((prev) =>
        prev.viewportWidth === viewportWidth &&
        prev.workspaceWidth === nextWorkspaceWidth &&
        prev.inspectorWidth === nextInspectorWidth
          ? prev
          : {
              viewportWidth,
              workspaceWidth: nextWorkspaceWidth,
              inspectorWidth: nextInspectorWidth,
            },
      )
    }
    measure()
    window.addEventListener('resize', measure, { passive: true })
    let resizeObserver: ResizeObserver | undefined
    if (typeof ResizeObserver === 'function') {
      resizeObserver = new ResizeObserver(measure)
      const workspaceEl = document.querySelector('.soha-workspace-body')
      if (workspaceEl) resizeObserver.observe(workspaceEl)
      const siderEl = document.querySelector('.soha-sider')
      if (siderEl) resizeObserver.observe(siderEl)
    }
    let mutationObserver: MutationObserver | undefined
    if (typeof MutationObserver === 'function') {
      mutationObserver = new MutationObserver(measure)
      const workspaceEl = document.querySelector('.soha-workspace-body')
      if (workspaceEl) {
        mutationObserver.observe(workspaceEl, {
          childList: true,
        })
      }
      const inspectorEl = document.querySelector('.soha-split-card-drawer')
      if (inspectorEl) {
        mutationObserver.observe(inspectorEl, {
          attributes: true,
          attributeFilter: ['class', 'hidden', 'style'],
        })
      }
    }
    return () => {
      window.removeEventListener('resize', measure)
      resizeObserver?.disconnect()
      mutationObserver?.disconnect()
      document.documentElement.style.setProperty('--soha-session-dock-left-offset', `${DOCK_GAP}px`)
    }
  }, [creating, dockOpen, visible])

  const placementInfo = useMemo(
    () =>
      resolveSessionDockPlacement({
        viewportWidth: layoutMetrics.viewportWidth,
        workspaceWidth: layoutMetrics.workspaceWidth,
        inspectorWidth: layoutMetrics.inspectorWidth,
        rightRailWidth: RESERVED_RIGHT_RAIL_WIDTH,
        workbench,
        preference: 'auto',
        creating,
      }),
    [creating, layoutMetrics, workbench],
  )

  const order = useMemo<DockOrder>(() => {
    const side = placementInfo.placement
    const positions =
      customPositions && placementInfo.canDockRight
        ? customPositions
        : { creation: side, sessions: side }
    return { positions, first }
  }, [customPositions, first, placementInfo])

  const lifecycleKey = JSON.stringify([workbench, scopeKey, visible])
  const [lifecycle, setLifecycle] = useState(lifecycleKey)
  const [connectRequests, setConnectRequests] = useState<string[]>([])
  const [pageSuspended, setPageSuspended] = useState(false)
  // Reset before committing children: returning to an earlier scope never restores connection intent.
  if (lifecycle !== lifecycleKey) {
    setLifecycle(lifecycleKey)
    setCustomPositions(undefined)
    setConnectRequests([])
    setIsOpen(false)
    setExpanded(null)
  }
  useEffect(() => {
    const suspend = () =>
      flushSync(() => {
        setPageSuspended(true)
        setConnectRequests([])
      })
    const resume = () => setPageSuspended(false)
    window.addEventListener('pagehide', suspend)
    window.addEventListener('pageshow', resume)
    return () => {
      window.removeEventListener('pagehide', suspend)
      window.removeEventListener('pageshow', resume)
    }
  }, [])

  const openSession = useCallback(
    (input: RealtimeSessionInput) => {
      const session = normalizeRealtimeSession(input)
      if (workbench === 'delivery' && !scopeKey) return
      if (!session || (workbench === 'platform' && session.clusterId !== platformClusterId)) return
      if (!sessionReferenceMatchesScope(session.reference, workbench, scopeKey)) return

      setSessions((current) => {
        const existing = current.find((item) => item.id === session.id)
        if (!existing) return [...current, session]
        // The key contains the connection and reference identity. Showing the same session
        // must keep that object stable so the terminal does not reconnect.
        if (existing.streamingDisabledReason === session.streamingDisabledReason) return current
        return current.map((item) => (item === existing ? session : item))
      })
      setActiveSessionKeys((current) => ({ ...current, [session.clusterId]: session.id }))
      if (workbench === 'delivery') store.setState({ selectedClusterId: session.clusterId })
      setConnectRequests((current) =>
        current.includes(session.id) ? current : [...current, session.id],
      )
      setExpanded((active) => (active === 'creation' ? null : active))
      setOpenedScope(scopeKey)
      setIsOpen(true)
    },
    [setSessions, setActiveSessionKeys, store, workbench, platformClusterId, scopeKey],
  )

  const replaceSession = useCallback(
    (sessionId: string, input: RealtimeSessionInput) => {
      const replacement = normalizeRealtimeSession(input)
      if (!replacement || !sessionReferenceMatchesScope(replacement.reference, workbench, scopeKey))
        return

      setConnectRequests((current) => current.map((id) => (id === sessionId ? replacement.id : id)))
      setSessions((current) => {
        const index = current.findIndex((session) => session.id === sessionId)
        if (index < 0) return current
        const next = current.filter(
          (session) => session.id !== sessionId && session.id !== replacement.id,
        )
        next.splice(Math.min(index, next.length), 0, replacement)
        return next
      })
      setActiveSessionKeys((current) => ({
        ...current,
        [replacement.clusterId]: replacement.id,
      }))
    },
    [setSessions, setActiveSessionKeys, workbench, scopeKey],
  )

  const closeSession = useCallback(
    (sessionId: string) => {
      const closing = sessions.find((session) => session.id === sessionId)
      if (!closing) return
      setConnectRequests((current) => current.filter((id) => id !== sessionId))
      const remaining = sessions.filter((session) => session.id !== sessionId)
      setSessions(remaining)
      setActiveSessionKeys((current) => {
        if (current[closing.clusterId] !== sessionId) return current
        const clusterSessions = remaining.filter(
          (session) => session.clusterId === closing.clusterId,
        )
        const replacement = clusterSessions[clusterSessions.length - 1]
        const next = { ...current }
        if (replacement) next[closing.clusterId] = replacement.id
        else delete next[closing.clusterId]
        return next
      })
      if (
        workbench === 'delivery' &&
        activeClusterId === closing.clusterId &&
        !remaining.some((session) => session.clusterId === closing.clusterId)
      ) {
        store.setState({ selectedClusterId: remaining[remaining.length - 1]?.clusterId ?? null })
      }
      if (remaining.length === 0) {
        setIsOpen(false)
        setExpanded(null)
      }
    },
    [sessions, setSessions, setActiveSessionKeys, activeClusterId, store, workbench],
  )

  const setActiveSession = useCallback(
    (clusterId: string, sessionId: string) => {
      if (workbench === 'platform' && clusterId !== effectivePlatformClusterId) return
      if (!sessions.some((session) => session.clusterId === clusterId && session.id === sessionId))
        return
      if (workbench === 'delivery') store.setState({ selectedClusterId: clusterId })
      setActiveSessionKeys((current) => ({ ...current, [clusterId]: sessionId }))
    },
    [setActiveSessionKeys, store, workbench, effectivePlatformClusterId, sessions],
  )

  const toggleDock = useCallback(() => {
    if (workbench === 'delivery' && !scopeKey) return
    setExpanded(null)
    setOpenedScope(scopeKey)
    setIsOpen(!dockOpen)
  }, [dockOpen, scopeKey, workbench])

  const minimizeDock = useCallback(() => {
    setIsOpen(false)
    setExpanded(null)
  }, [])

  const maximizeDock = useCallback(() => {
    setOpenedScope(scopeKey)
    setIsOpen(true)
    setExpanded((active) => (active === 'sessions' ? null : 'sessions'))
  }, [scopeKey])

  const toggleCreationMaximized = useCallback(() => {
    setExpanded((active) => (active === 'creation' ? null : 'creation'))
  }, [])

  const moveCard = useCallback(
    (card: DockCard, next: DockOrder) => {
      setExpanded(null)
      if (creating && isOpen) setFirst(next.first)
      if (!placementInfo.canDockRight) return
      const side = next.positions[card]
      setCustomPositions(
        !customPositions && !(creating && isOpen)
          ? { creation: side, sessions: side }
          : next.positions,
      )
    },
    [creating, isOpen, customPositions, placementInfo.canDockRight],
  )

  const contextValue = useMemo<RealtimeSessionDockContextValue>(
    () => ({
      workbench,
      activeClusterId,
      activeSessionKeys,
      canDockRight: placementInfo.canDockRight,
      closeSession,
      dockOpen,
      order,
      maximizeDock,
      maximized,
      creationMaximized,
      toggleCreationMaximized,
      minimizeDock,
      openSession,
      sessions,
      setActiveSession,
      moveCard,
      toggleDock,
    }),
    [
      workbench,
      activeClusterId,
      activeSessionKeys,
      placementInfo.canDockRight,
      order,
      closeSession,
      dockOpen,
      maximizeDock,
      maximized,
      creationMaximized,
      toggleCreationMaximized,
      minimizeDock,
      openSession,
      sessions,
      setActiveSession,
      moveCard,
      toggleDock,
    ],
  )

  return (
    <RealtimeSessionDockContext.Provider value={contextValue}>
      {children}
      {visible && !pageSuspended && (sessions.length > 0 || dockOpen || creation) ? (
        <Suspense fallback={null}>
          <RealtimeSessionDockPanel
            key={JSON.stringify([workbench, scopeKey])}
            connectRequests={connectRequests}
            groupByCluster={workbench === 'platform'}
            activeClusterId={activeClusterId}
            activeSessionKeys={activeSessionKeys}
            creating={creationVisible}
            sessionsVisible={dockOpen}
            creation={creation}
            workspaceWidth={layoutMetrics.workspaceWidth}
            maxDockWidth={placementInfo.maxDockWidth}
            maximized={expanded !== null}
            sessions={sessions}
            onActiveSessionChange={setActiveSession}
            onCloseSession={closeSession}
            onMaximize={maximizeDock}
            onMinimize={minimizeDock}
            onReplaceSession={replaceSession}
            validateReference={validateReference}
          />
        </Suspense>
      ) : null}
    </RealtimeSessionDockContext.Provider>
  )
}

export function RealtimeSessionDockTrigger({ compact = false }: { compact?: boolean } = {}) {
  const { localeCode } = useI18n()
  const { activeClusterId, dockOpen, sessions, toggleDock, workbench } = useRealtimeSessionDock()
  const sessionCount =
    workbench === 'platform'
      ? sessions.filter((session) => session.clusterId === activeClusterId).length
      : sessions.length
  const label = localeCode === 'zh_CN' ? '实时会话' : 'Live sessions'
  const ariaLabel = sessionCount > 0 ? `${label} (${sessionCount})` : label

  const button = (
    <HeaderActionButton
      ariaLabel={ariaLabel}
      className={[
        'soha-header-realtime-sessions',
        compact ? 'soha-rail-narrow-btn soha-icon-trigger' : '',
        dockOpen ? 'is-dock-open' : '',
      ]
        .filter(Boolean)
        .join(' ')}
      icon={
        <Badge
          count={sessionCount}
          overflowCount={99}
          size="small"
          styles={{
            indicator: {
              backgroundColor: 'var(--soha-primary-active)',
              color: 'var(--soha-text-inverse)',
              fontWeight: 600,
            },
          }}
        >
          <AnimatedIcon name="code" />
        </Badge>
      }
      label={compact ? undefined : label}
      title={compact ? undefined : ariaLabel}
      pressed={dockOpen}
      onClick={toggleDock}
    />
  )

  if (compact) {
    return (
      <Tooltip placement="right" title={ariaLabel}>
        {button}
      </Tooltip>
    )
  }

  return button
}
