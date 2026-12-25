import { Button, Drawer, Tooltip } from 'antd'
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { createPortal } from 'react-dom'
import { useLocation } from 'react-router-dom'
import { create } from 'zustand'
import { AnimatedIcon } from './animated-icon'
import {
  canDockSplitInspectorInline,
  SHELL_SINGLE_RAIL_MIN_VIEWPORT,
  SHELL_WORKSPACE_PAD_RIGHT,
} from '@/layouts/shell-layout'
import { useI18n } from '@/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'

export interface SplitInspectorRegistration {
  id: string
  sessionGeneration: number | null
  width: number
  wide: boolean
  keepAliveOnPathnameChange?: boolean
  routeDetail?: boolean
  ariaLabel?: string
  dataTestId?: string
}

export interface SplitInspectorProps {
  open: boolean
  title?: ReactNode
  extra?: ReactNode
  footer?: ReactNode
  children?: ReactNode
  width?: number
  defaultWide?: boolean
  keepAliveOnPathnameChange?: boolean
  routeLocationKey?: string
  headerClassName?: string
  bodyClassName?: string
  onOpenFull?: () => void
  fullLabel?: string
  onClose: () => void
  canClose?: () => boolean
  ariaLabel?: string
  dataTestId?: string
  destroyOnHidden?: boolean
}

export interface SplitInspectorContextValue {
  inSplitInspector: boolean
  isWide: boolean
  setWide: (wide: boolean) => void
  toggleWide: () => void
  openFull?: () => void
  requestClose: () => void
}

const DEFAULT_SPLIT_INSPECTOR_CONTEXT: SplitInspectorContextValue = {
  inSplitInspector: false,
  isWide: false,
  setWide: () => {},
  toggleWide: () => {},
  openFull: undefined,
  requestClose: () => {},
}

const SplitInspectorContext = createContext<SplitInspectorContextValue>(
  DEFAULT_SPLIT_INSPECTOR_CONTEXT,
)

export function useSplitInspectorContext() {
  return useContext(SplitInspectorContext)
}

interface SplitCardDrawerState {
  hostMounted: boolean
  portalContainer: HTMLElement | null
  activePortal: SplitInspectorRegistration | null
  workspaceWidth: number | null
  isPhone: boolean
  setHostMounted: (mounted: boolean) => void
  setPortalContainer: (node: HTMLElement | null) => void
  setViewportMetrics: (workspaceWidth: number | null, isPhone: boolean) => void
  registerPortal: (registration: SplitInspectorRegistration) => void
  unregisterPortal: (id: string) => void
  resetSplitCard: () => void
}

export const useSplitCardDrawerStore = create<SplitCardDrawerState>((set, get) => ({
  hostMounted: false,
  portalContainer: null,
  activePortal: null,
  workspaceWidth: null,
  isPhone: false,
  setHostMounted: (hostMounted) => set({ hostMounted }),
  setPortalContainer: (portalContainer) => {
    if (get().portalContainer !== portalContainer) {
      set({ portalContainer })
    }
  },
  setViewportMetrics: (workspaceWidth, isPhone) => {
    if (get().workspaceWidth !== workspaceWidth || get().isPhone !== isPhone) {
      set({ workspaceWidth, isPhone })
    }
  },
  registerPortal: (registration) => set({ activePortal: registration }),
  unregisterPortal: (id) => {
    if (get().activePortal?.id === id) {
      set({ activePortal: null })
    }
  },
  resetSplitCard: () => {
    if (!get().activePortal) return
    set({ activePortal: null })
  },
}))

/**
 * Inline Right-Side Floating Card Inspector Host (Pane 4).
 * Provides a stable DOM slot for declarative `<SplitInspector>` portals
 * so caller React Context and Antd `Form` state stay intact.
 */
export function SplitCardDrawerHost() {
  const { localeCode } = useI18n()
  const { pathname } = useLocation()
  const currentSessionGeneration = useAuthStore((state) => state.sessionGeneration)
  const activePortal = useSplitCardDrawerStore((state) => state.activePortal)
  const resetSplitCard = useSplitCardDrawerStore((state) => state.resetSplitCard)
  const setHostMounted = useSplitCardDrawerStore((state) => state.setHostMounted)
  const setPortalContainer = useSplitCardDrawerStore((state) => state.setPortalContainer)
  const setViewportMetrics = useSplitCardDrawerStore((state) => state.setViewportMetrics)
  const lastScopeRef = useRef({ pathname, sessionGeneration: currentSessionGeneration })
  const asideRef = useRef<HTMLElement | null>(null)
  const portalNodeRef = useRef<HTMLDivElement | null>(null)

  const handlePortalRef = useCallback(
    (node: HTMLDivElement | null) => {
      portalNodeRef.current = node
      setPortalContainer(node)
    },
    [setPortalContainer],
  )

  useEffect(() => {
    setHostMounted(true)
    setPortalContainer(portalNodeRef.current)
    const workspaceEl = asideRef.current?.closest<HTMLElement>('.soha-workspace-body') ?? null
    const syncViewportMetrics = () => {
      const measured = workspaceEl?.clientWidth || 0
      const padLeft = workspaceEl
        ? parseFloat(window.getComputedStyle(workspaceEl).paddingLeft || '0') || 0
        : 0
      const nextWidth =
        measured > 0 ? Math.max(0, measured - padLeft - SHELL_WORKSPACE_PAD_RIGHT) : null
      const nextPhone =
        typeof window !== 'undefined' &&
        window.innerWidth > 0 &&
        window.innerWidth < SHELL_SINGLE_RAIL_MIN_VIEWPORT
      setViewportMetrics(nextWidth, nextPhone)
    }
    syncViewportMetrics()
    if (typeof window !== 'undefined') {
      window.addEventListener('resize', syncViewportMetrics, { passive: true })
    }
    let resizeObserver: ResizeObserver | undefined
    if (typeof ResizeObserver === 'function' && workspaceEl) {
      resizeObserver = new ResizeObserver(syncViewportMetrics)
      resizeObserver.observe(workspaceEl)
    }
    return () => {
      if (typeof window !== 'undefined') {
        window.removeEventListener('resize', syncViewportMetrics)
      }
      resizeObserver?.disconnect()
      setHostMounted(false)
      setPortalContainer(null)
      setViewportMetrics(null, false)
    }
  }, [setHostMounted, setPortalContainer, setViewportMetrics])

  useLayoutEffect(() => {
    const prev = lastScopeRef.current
    const sessionChanged = prev.sessionGeneration !== currentSessionGeneration
    const pathnameChanged = prev.pathname !== pathname
    if (pathnameChanged || sessionChanged) {
      lastScopeRef.current = { pathname, sessionGeneration: currentSessionGeneration }
      if (
        sessionChanged ||
        !useSplitCardDrawerStore.getState().activePortal?.keepAliveOnPathnameChange
      ) {
        resetSplitCard()
      }
    }
  }, [pathname, currentSessionGeneration, resetSplitCard])

  const isVisible =
    activePortal !== null && activePortal.sessionGeneration === currentSessionGeneration
  const isWide = isVisible && activePortal.wide
  const asideStyle =
    isVisible && !activePortal.wide ? { flexBasis: `${activePortal.width}px` } : undefined

  return (
    <aside
      ref={asideRef}
      aria-label={
        isVisible && activePortal.ariaLabel
          ? activePortal.ariaLabel
          : localeCode === 'zh_CN'
            ? '右侧卡片详情面板'
            : 'Right detail card panel'
      }
      className={`soha-split-card-drawer${isVisible ? '' : ' is-closed'}${isWide ? ' is-wide' : ''}${activePortal?.routeDetail ? ' is-route-detail' : ''}`}
      data-testid={isVisible ? activePortal.dataTestId : undefined}
      hidden={!isVisible}
      style={asideStyle}
    >
      <div
        ref={handlePortalRef}
        className="soha-split-card-drawer__portal-host"
        hidden={!isVisible}
      />
    </aside>
  )
}

export function SplitInspector({
  open,
  title,
  extra,
  footer,
  children,
  width = 400,
  defaultWide = false,
  keepAliveOnPathnameChange = false,
  routeLocationKey,
  headerClassName,
  bodyClassName,
  onOpenFull,
  fullLabel,
  onClose,
  canClose,
  ariaLabel,
  dataTestId,
  destroyOnHidden = false,
}: SplitInspectorProps) {
  const { localeCode } = useI18n()
  const parentInspector = useSplitInspectorContext()
  const portalId = useId()
  const isActivePortal = useSplitCardDrawerStore((state) => state.activePortal?.id === portalId)
  const currentSessionGeneration = useAuthStore((state) => state.sessionGeneration)
  const drawerPresentation = usePreferencesStore(
    (state) => state.drawerPresentation ?? 'split-card',
  )
  const hostMounted = useSplitCardDrawerStore((state) => state.hostMounted)
  const portalContainer = useSplitCardDrawerStore((state) => state.portalContainer)
  const workspaceWidth = useSplitCardDrawerStore((state) => state.workspaceWidth)
  const isPhone = useSplitCardDrawerStore((state) => state.isPhone)
  const registerPortal = useSplitCardDrawerStore((state) => state.registerPortal)
  const unregisterPortal = useSplitCardDrawerStore((state) => state.unregisterPortal)
  const [wide, setWide] = useState(defaultWide)
  const [openedSessionGeneration, setOpenedSessionGeneration] = useState<number | null>(
    open ? currentSessionGeneration : null,
  )
  const prevOpenRef = useRef(open)
  const [contentContainer, setContentContainer] = useState<HTMLDivElement | null>(null)
  const contentContainerRef = useRef<HTMLDivElement | null>(null)
  const focusedContentRef = useRef<HTMLElement | null>(null)
  const closingPanelRef = useRef<{ panel: HTMLElement; animation: Animation } | null>(null)

  const attachContent = useCallback((slot: HTMLDivElement | null) => {
    if (!slot) return
    const current = contentContainerRef.current
    // Keep the portal target stable so presentation switches cannot remount inspector children.
    const container = current ?? slot.ownerDocument.createElement('div')
    if (!current) {
      container.className = 'soha-split-card-drawer__content'
      container.style.display = 'contents'
      // Drawer can remove its portal and blur the input before React detaches the slot ref.
      container.addEventListener('focusin', (event) => {
        focusedContentRef.current = event.target instanceof HTMLElement ? event.target : null
      })
      container.addEventListener('focusout', (event) => {
        if (event.relatedTarget) focusedContentRef.current = null
      })
      contentContainerRef.current = container
      setContentContainer(container)
    }
    slot.append(container)

    const focused = focusedContentRef.current
    focusedContentRef.current = null
    if (focused) {
      queueMicrotask(() => {
        if (slot.isConnected && slot.contains(focused)) {
          focused.focus({ preventScroll: true })
        }
      })
    }
  }, [])

  useEffect(() => {
    if (open && !prevOpenRef.current) {
      setWide(defaultWide)
      setOpenedSessionGeneration(currentSessionGeneration)
    } else if (!open && prevOpenRef.current) {
      setOpenedSessionGeneration(null)
    }
    prevOpenRef.current = open
  }, [currentSessionGeneration, defaultWide, open])

  const effectiveIsPhone = hostMounted
    ? isPhone
    : typeof window !== 'undefined' &&
      window.innerWidth > 0 &&
      window.innerWidth < SHELL_SINGLE_RAIL_MIN_VIEWPORT
  const canDockInline = canDockSplitInspectorInline(workspaceWidth, width)
  const isSessionActive = open && openedSessionGeneration === currentSessionGeneration
  const useFloatingDrawer =
    parentInspector.inSplitInspector ||
    drawerPresentation === 'floating' ||
    !canDockInline ||
    !hostMounted
  const isDocked = isSessionActive && !useFloatingDrawer
  const routeDetail = routeLocationKey !== undefined

  useEffect(() => {
    if (!isDocked) {
      unregisterPortal(portalId)
      return undefined
    }
    registerPortal({
      id: portalId,
      sessionGeneration: openedSessionGeneration,
      width,
      wide,
      keepAliveOnPathnameChange: Boolean(keepAliveOnPathnameChange),
      routeDetail,
      ariaLabel,
      dataTestId,
    })
    return () => {
      unregisterPortal(portalId)
    }
  }, [
    ariaLabel,
    dataTestId,
    isDocked,
    keepAliveOnPathnameChange,
    openedSessionGeneration,
    portalId,
    registerPortal,
    routeDetail,
    unregisterPortal,
    wide,
    width,
  ])

  useLayoutEffect(
    () => () => {
      const closing = closingPanelRef.current
      if (!closing) return
      closingPanelRef.current = null
      closing.panel.classList.remove('is-detail-closing')
      closing.panel.inert = false
      closing.animation.cancel()
    },
    [isSessionActive, routeLocationKey, useFloatingDrawer],
  )

  const handleRequestClose = useCallback(() => {
    if (canClose?.() === false || closingPanelRef.current) return
    const panel = routeDetail
      ? contentContainerRef.current?.closest<HTMLElement>(
          '.soha-split-card-drawer, .soha-split-card-drawer-floating-root',
        )
      : null
    if (!panel?.isConnected || typeof panel.getAnimations !== 'function') return onClose()

    panel.classList.add('is-detail-closing')
    const animation = panel
      .getAnimations()
      .find((item) => 'animationName' in item && item.animationName === 'sohaSplitCardExit')
    if (!animation) {
      panel.classList.remove('is-detail-closing')
      return onClose()
    }
    const closing = { panel, animation }
    closingPanelRef.current = closing
    panel.inert = true
    const finish = () => {
      if (closingPanelRef.current === closing) onClose()
    }
    void animation.finished.then(finish, finish)
  }, [canClose, onClose, routeDetail])

  useEffect(() => {
    if (!isDocked) return undefined
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented) return
      if (document.querySelector('.soha-shell.is-immersive-fullscreen')) return
      if (
        document.querySelector(
          '.ant-modal-wrap:not([style*="display: none"]), .ant-dropdown:not(.ant-dropdown-hidden), .ant-popover:not(.ant-popover-hidden), .ant-drawer-open',
        )
      ) {
        return
      }
      handleRequestClose()
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [handleRequestClose, isDocked])

  const toggleWide = useCallback(() => setWide((current) => !current), [])
  const inspectorContextValue = useMemo<SplitInspectorContextValue>(
    () => ({
      inSplitInspector: true,
      isWide: wide,
      setWide,
      toggleWide,
      openFull: onOpenFull,
      requestClose: handleRequestClose,
    }),
    [handleRequestClose, onOpenFull, toggleWide, wide],
  )

  if (!isSessionActive) return null

  const wideLabel = wide
    ? localeCode === 'zh_CN'
      ? '恢复默认宽度'
      : 'Restore default width'
    : localeCode === 'zh_CN'
      ? '加宽分栏'
      : 'Widen inspector'
  const resolvedFullLabel =
    fullLabel ?? (localeCode === 'zh_CN' ? '打开完整详情页' : 'Open full details')

  const floatingDrawer = useFloatingDrawer ? (
    <Drawer
      aria-label={ariaLabel}
      className={`soha-split-card-drawer-floating${bodyClassName?.includes('is-detail-surface') ? ' is-detail-surface' : ''}`}
      closable={{ placement: 'end' }}
      rootClassName="soha-split-card-drawer-floating-root"
      destroyOnHidden={destroyOnHidden}
      extra={
        <div className="soha-split-card-drawer__actions">
          {extra}
          {!effectiveIsPhone ? (
            <Tooltip title={wideLabel}>
              <Button
                type="text"
                size="small"
                className="soha-split-card-drawer__mode-btn soha-icon-trigger"
                icon={
                  wide ? <AnimatedIcon name="minimize-2" /> : <AnimatedIcon name="maximize-2" />
                }
                aria-label={wideLabel}
                aria-pressed={wide}
                onClick={toggleWide}
              />
            </Tooltip>
          ) : null}
          {onOpenFull ? (
            <Button
              type="text"
              size="small"
              className="soha-split-card-drawer__full-btn soha-icon-trigger"
              icon={<AnimatedIcon name="maximize" />}
              aria-label={resolvedFullLabel}
              onClick={onOpenFull}
            />
          ) : null}
        </div>
      }
      footer={footer}
      onClose={(event) => {
        if ('key' in event && event.key === 'Escape') event.preventDefault()
        handleRequestClose()
      }}
      open={open}
      placement="right"
      size={effectiveIsPhone ? '100%' : wide ? 'min(92vw, clamp(720px, 56vw, 960px))' : width}
      styles={{
        header: { padding: '14px 16px' },
        body: { padding: bodyClassName?.includes('is-detail-surface') ? '0 16px 16px' : 16 },
        footer: { padding: '12px 16px' },
      }}
      title={title}
    >
      <div
        ref={attachContent}
        className="soha-split-card-drawer__content-slot"
        style={{ display: 'contents' }}
      />
    </Drawer>
  ) : null

  const dockedDrawer =
    isDocked && isActivePortal && portalContainer
      ? createPortal(
          <div className="soha-split-card-drawer__inner">
            <header
              className={['soha-split-card-drawer__header', headerClassName]
                .filter(Boolean)
                .join(' ')}
            >
              <div className="soha-split-card-drawer__title">{title}</div>
              <div className="soha-split-card-drawer__actions">
                {extra}
                <Tooltip title={wideLabel}>
                  <Button
                    type="text"
                    size="small"
                    className="soha-split-card-drawer__mode-btn soha-icon-trigger"
                    icon={
                      wide ? <AnimatedIcon name="minimize-2" /> : <AnimatedIcon name="maximize-2" />
                    }
                    aria-label={wideLabel}
                    aria-pressed={wide}
                    onClick={toggleWide}
                  />
                </Tooltip>
                {onOpenFull ? (
                  <Tooltip title={resolvedFullLabel}>
                    <Button
                      type="text"
                      size="small"
                      className="soha-split-card-drawer__full-btn soha-icon-trigger"
                      icon={<AnimatedIcon name="maximize" />}
                      aria-label={resolvedFullLabel}
                      onClick={onOpenFull}
                    />
                  </Tooltip>
                ) : null}
                <Button
                  type="text"
                  size="small"
                  className="soha-split-card-drawer__close-btn soha-icon-trigger"
                  icon={<AnimatedIcon name="x" />}
                  aria-label={localeCode === 'zh_CN' ? '关闭右侧卡片' : 'Close card drawer'}
                  onClick={handleRequestClose}
                />
              </div>
            </header>
            <div
              ref={attachContent}
              className={['soha-split-card-drawer__body', bodyClassName].filter(Boolean).join(' ')}
            />
            {footer ? <footer className="soha-split-card-drawer__footer">{footer}</footer> : null}
          </div>,
          portalContainer,
        )
      : null

  return (
    <>
      {floatingDrawer}
      {dockedDrawer}
      {contentContainer &&
        createPortal(
          <SplitInspectorContext.Provider value={inspectorContextValue}>
            {children}
          </SplitInspectorContext.Provider>,
          contentContainer,
        )}
    </>
  )
}
