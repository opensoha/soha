import type { CSSProperties, ReactNode } from 'react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Outlet, useLocation, useMatch, useNavigate } from 'react-router-dom'
import { Avatar, Badge, Dropdown, Layout, Modal, Segmented, Slider, Spin, Tooltip } from 'antd'
import { useQuery } from '@tanstack/react-query'
import type { MenuProps } from 'antd'
import { AmbientSkyCanvas } from '@/components/ambient-sky-canvas'
import { AnimatedIcon } from '@/components/animated-icon'
import { HeaderActionButton } from '@/components/header-action-button'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { PlatformScopeTrigger } from '@/components/platform-scope-toolbar'
import { SplitCardDrawerHost } from '@/components/split-card-drawer'
import { AnnouncementBell } from '@/features/announcements/announcement-center'
import { DualRailSidebar, type UnifiedNavLeaf } from './dual-rail-sidebar'
import { logoutAuthSession } from '@/features/auth/auth-api'
import { hasPermission, usePermissionSnapshot } from '@/features/auth/permission-snapshot'
import { deliveryQueries } from '@/features/delivery/queries'
import { normalizeComputeWorkbenchNav } from '@/features/compute/navigation'
import { providerPortalQueries } from '@/features/provider-portal'
import { chatMessageSearchQuery, GlobalAIAssistantProvider } from '@/features/copilot'
import {
  filterMenuByModuleFeatures,
  GLOBAL_ASSISTANT_FEATURE,
  getWorkbenchModuleFeature,
  useModuleStatuses,
} from '@/features/modules'
import { resolveMenuIcon, resolveWorkbenchIcon } from '@/features/system/menu-icons'
import { MENU_WORKBENCH_ORDER } from '@/features/system'
import {
  RealtimeSessionDockProvider,
  RealtimeSessionDockTrigger,
  useRealtimeSessionDock,
  type RealtimeSession,
} from '@/features/platform/session-dock'
import { useI18n } from '@/i18n'
import { useSpaceMapActivityBeacon } from '@/features/space-map/use-space-map-activity'
import {
  canAccessRoute,
  filterSidebarNavByWorkbench,
  filterSidebarNavByWorkspace,
  findFirstAccessiblePathForWorkbench,
  findPreferredWorkspace,
  getAccessibleSidebarNav,
  getAccessibleWorkspaces,
  getAccessibleWorkbenchIds,
  getParentRouteMeta,
  getRouteMeta,
  getRouteScopeMode,
  getRouteWorkbenchId,
  getRouteWorkspace,
  resolveRouteMenuId,
  type WorkbenchId,
} from '@/routes/meta'
import { getNormalizedBranding, useBrandingSettings } from '@/features/settings'
import { createTargets } from '@/features/platform/resource-creation/catalog'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { useAuthStore } from '@/stores/auth-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { getK8sPrimaryAlias, getK8sRouteAliases, scoreCommandMatch } from './k8s-command-aliases'
import {
  SHELL_EDGE_GAP,
  SHELL_K8S_NAV_DEFAULT_WIDTH,
  SHELL_K8S_NAV_MAX_WIDTH,
  SHELL_K8S_NAV_MIN_WIDTH,
  SHELL_MIN_MAIN_WIDTH,
  SHELL_PANE_GAP,
  SHELL_RAIL_WIDTH,
  SHELL_SIDER_PAD_RIGHT,
  SHELL_UNPINNED_EDGE_LEFT,
  SHELL_WORKSPACE_HORIZONTAL_PAD,
  resolveShellLayout,
} from './shell-layout'
import { getAccessibleCommandShortcuts } from './workbench-shortcuts'
import {
  DEFAULT_ACCENT_COLOR,
  DEFAULT_CORNER_RADIUS,
  DEFAULT_DARK_CANVAS_COLOR,
  DEFAULT_LIGHT_CANVAS_COLOR,
  DEFAULT_THEME_COLOR_OVERRIDES,
  getThemePalette,
  resolveDefaultSkyStops,
  resolveThemeMode,
  watchSystemThemeMode,
  type ModeColorKey,
  type ThemeMode,
} from '@/theme/app-theme'
import { resolveBrandingLogos } from '@/utils/branding'
import type { BusinessWorkspaceType, RuntimeMenuNode } from '@/types'

const { Sider, Content } = Layout
const ApplicationNavigation = lazy(async () => {
  const module = await import('@/features/delivery/navigation')
  return { default: module.ApplicationNavigation }
})
const ApplicationIdentity = lazy(async () => {
  const module = await import('@/features/delivery/navigation')
  return { default: module.ApplicationIdentity }
})
const AssistantCompanionOverlay = lazy(async () => {
  const module = await import('@/features/companion')
  return { default: module.AssistantCompanionOverlay }
})
const ResourceCreateCard = lazy(async () => {
  const module =
    await import('@/features/platform/resource-creation/components/resource-create-card')
  return { default: module.ResourceCreateCard }
})

const EMPTY_RECENT_NAV_PATHS: Record<string, string[]> = {}

function readViewportWidth(): number {
  if (typeof window === 'undefined') return 1440
  if (window.innerWidth > 0) return window.innerWidth
  const docWidth = typeof document !== 'undefined' ? document.documentElement.clientWidth : 0
  return docWidth > 0 ? docWidth : 1440
}

interface WorkbenchOption {
  description: string
  icon: ReactNode
  key: WorkbenchId | 'account'
  label: string
}

function buildAIWorkbenchSearch(search: string) {
  const source = new URLSearchParams(search)
  const next = new URLSearchParams()
  ;[
    'session',
    'clusterId',
    'namespace',
    'workload',
    'service',
    'pod',
    'node',
    'alertId',
    'timeRangeMinutes',
    'sourceWorkbench',
    'entityKind',
    'entityName',
  ].forEach((key) => {
    const value = source.get(key)
    if (value) {
      next.set(key, value)
    }
  })
  const suffix = next.toString()
  return suffix ? `?${suffix}` : ''
}

function resolveRuntimeMenuLabel(node: RuntimeMenuNode, localeCode: 'zh_CN' | 'en_US') {
  return localeCode === 'en_US' && node.labelEn ? node.labelEn : node.labelZh
}

function buildItemKeyToPath(sidebarNav: RuntimeMenuNode[]): Record<string, string> {
  const map: Record<string, string> = {}
  const visit = (node: RuntimeMenuNode) => {
    if (!node.children?.length && node.route) {
      map[node.id] = node.route.redirectTo ?? node.route.path
    }
    node.children?.forEach(visit)
  }
  sidebarNav.forEach(visit)
  return map
}

function findMenuIDByRoutePath(sidebarNav: RuntimeMenuNode[], routePath: string) {
  let matched: string | null = null
  const visit = (node: RuntimeMenuNode) => {
    if (matched) return
    if (node.route?.path === routePath || node.path === routePath) {
      matched = node.id
      return
    }
    node.children?.forEach(visit)
  }
  sidebarNav.forEach(visit)
  return matched
}

function collectNodeIDs(sidebarNav: RuntimeMenuNode[]) {
  const ids = new Set<string>()
  const visit = (node: RuntimeMenuNode) => {
    ids.add(node.id)
    node.children?.forEach(visit)
  }
  sidebarNav.forEach(visit)
  return ids
}

function buildWorkbenchOptions(localeCode: 'zh_CN' | 'en_US'): WorkbenchOption[] {
  if (localeCode === 'en_US') {
    return [
      {
        key: 'home',
        label: 'Portal',
        description: 'Application portal and unified workspace entry',
        icon: resolveWorkbenchIcon('home'),
      },
      {
        key: 'space',
        label: 'Space Workbench',
        description: 'Office floors and machine rooms',
        icon: resolveWorkbenchIcon('space'),
      },
      {
        key: 'platform',
        label: 'K8s Workbench',
        description:
          'Operations dashboard for clusters, workloads, network, storage, and runtime resources',
        icon: resolveWorkbenchIcon('platform'),
      },
      {
        key: 'delivery',
        label: 'Continuous Delivery Workbench',
        description: 'Build, test, and release applications',
        icon: resolveWorkbenchIcon('delivery'),
      },
      {
        key: 'monitoring',
        label: 'Observability Workbench',
        description: 'Logs, alerts, routes, notifications, and on-call flows',
        icon: resolveWorkbenchIcon('monitoring'),
      },
      {
        key: 'compute',
        label: 'Compute Resources',
        description: 'Virtualization, runtime hosts, containers, and operation tasks',
        icon: resolveWorkbenchIcon('compute'),
      },
      {
        key: 'ai',
        label: 'AI Workbench',
        description: 'Investigation, automation, tools, and skills',
        icon: resolveWorkbenchIcon('ai'),
      },
      {
        key: 'security',
        label: 'Internal Workbench',
        description: 'Identity providers, applications, and access integrations',
        icon: resolveWorkbenchIcon('security'),
      },
      {
        key: 'settings',
        label: 'Settings Center',
        description: 'Login, branding, monitoring, and AI settings',
        icon: resolveWorkbenchIcon('settings'),
      },
    ]
  }
  return [
    {
      key: 'home',
      label: '门户',
      description: '应用门户与统一工作台入口',
      icon: resolveWorkbenchIcon('home'),
    },
    {
      key: 'space',
      label: '空间工作台',
      description: '办公区楼层和机房',
      icon: resolveWorkbenchIcon('space'),
    },
    {
      key: 'platform',
      label: 'k8s工作台',
      description: '面向运维视角的集群、工作负载、网络、存储与运行资源',
      icon: resolveWorkbenchIcon('platform'),
    },
    {
      key: 'delivery',
      label: '持续交付工作台',
      description: '应用构建、测试与发布',
      icon: resolveWorkbenchIcon('delivery'),
    },
    {
      key: 'monitoring',
      label: '可观测性工作台',
      description: '日志、告警、路由、通知和值班协同',
      icon: resolveWorkbenchIcon('monitoring'),
    },
    {
      key: 'compute',
      label: '计算资源工作台',
      description: '虚拟化、运行时主机、容器管理与任务追踪',
      icon: resolveWorkbenchIcon('compute'),
    },
    {
      key: 'ai',
      label: 'AI工作台',
      description: '调查、自动化、工具与技能',
      icon: resolveWorkbenchIcon('ai'),
    },
    {
      key: 'security',
      label: '内网工作台',
      description: '身份提供商、应用目录与接入集成',
      icon: resolveWorkbenchIcon('security'),
    },
    {
      key: 'settings',
      label: '设置中心',
      description: '登录、品牌、监控与 AI 设置',
      icon: resolveWorkbenchIcon('settings'),
    },
  ]
}

async function validateSessionReference(session: RealtimeSession, localeCode: string) {
  const { validateDeliverySessionReference } =
    await import('@/features/delivery/applications/reference-session')
  await validateDeliverySessionReference(session, localeCode)
}

interface CommandEntry {
  aliasBadge?: string
  aliases?: readonly string[]
  description?: string
  group: string
  icon: ReactNode
  id: string
  label: string
  meta?: string
  onRun: () => void
  path?: string
  searchOnly?: boolean
}

function CommandPaletteModal({
  canSearchChat = false,
  chatOwner,
  currentPath,
  entries,
  localeCode,
  onClose,
  onNavigateChat,
  open,
  recentPaths = [],
}: {
  canSearchChat?: boolean
  chatOwner?: string
  currentPath?: string
  entries: CommandEntry[]
  localeCode: 'zh_CN' | 'en_US'
  onClose: () => void
  onNavigateChat?: (path: string) => void
  open: boolean
  recentPaths?: readonly string[]
}) {
  const [query, setQuery] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useState('')
  const [composing, setComposing] = useState(false)
  const [activeIndex, setActiveIndex] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!open) return
    setQuery('')
    setDebouncedQuery('')
    setActiveIndex(0)
    const timer = window.setTimeout(() => inputRef.current?.focus(), 20)
    return () => window.clearTimeout(timer)
  }, [open])

  useEffect(() => {
    if (!open || !canSearchChat || composing) return
    const trimmed = query.trim()
    if (!trimmed) {
      setDebouncedQuery('')
      return
    }
    const timer = window.setTimeout(() => setDebouncedQuery(trimmed), 250)
    return () => window.clearTimeout(timer)
  }, [canSearchChat, composing, open, query])

  const chatSearchResult = useQuery(
    chatMessageSearchQuery(chatOwner, debouncedQuery, open && canSearchChat),
  )

  const chatEntries = useMemo<CommandEntry[]>(() => {
    if (!canSearchChat || !debouncedQuery || query.trim() !== debouncedQuery || !onNavigateChat)
      return []
    const items = chatSearchResult.data?.data?.items ?? []
    const groupLabel = localeCode === 'zh_CN' ? '历史对话' : 'Chat History'
    return items.slice(0, 6).map((hit) => ({
      id: `chat-hit-${hit.sessionId}-${hit.messageId}`,
      group: groupLabel,
      icon: <AnimatedIcon name="chat" />,
      label: hit.sessionTitle || (localeCode === 'zh_CN' ? '未命名对话' : 'Untitled Chat'),
      description: hit.snippet,
      meta: hit.role === 'user' ? (localeCode === 'zh_CN' ? '你' : 'You') : 'AI',
      onRun: () =>
        onNavigateChat(
          `/ai-workbench/chat?${new URLSearchParams({
            session: hit.sessionId,
            message: hit.messageId,
            q: debouncedQuery,
          })}`,
        ),
    }))
  }, [canSearchChat, chatSearchResult.data, debouncedQuery, localeCode, onNavigateChat, query])

  const filtered = useMemo(() => {
    const q = query.trim()
    if (!q) {
      const recentGroup = localeCode === 'zh_CN' ? '最近访问' : 'Recent'
      const entryByPath = new Map<string, CommandEntry>()
      entries.forEach((item) => {
        if (item.path && !entryByPath.has(item.path)) {
          entryByPath.set(item.path, item)
        }
      })
      const recentEntries: CommandEntry[] = []
      recentPaths.forEach((recentPath) => {
        if (recentPath === currentPath) return
        const found = entryByPath.get(recentPath)
        if (!found) return
        recentEntries.push({
          ...found,
          group: recentGroup,
          id: `recent-${found.id}`,
          searchOnly: false,
        })
      })
      const defaultEntries = entries.filter((item) => !item.searchOnly)
      return [...recentEntries.slice(0, 6), ...defaultEntries]
    }

    const scoredMatches = entries
      .map((item, idx) => ({
        idx,
        item,
        score: scoreCommandMatch(item, q),
      }))
      .filter((entry) => entry.score >= 0)
      .sort((a, b) => a.score - b.score || a.idx - b.idx)
      .map((entry) => entry.item)

    return [...scoredMatches, ...chatEntries]
  }, [chatEntries, currentPath, entries, localeCode, query, recentPaths])

  const groups = useMemo(() => {
    const map = new Map<string, CommandEntry[]>()
    filtered.forEach((item) => {
      const list = map.get(item.group) ?? []
      list.push(item)
      map.set(item.group, list)
    })
    return Array.from(map.entries())
  }, [filtered])

  const safeIndex = Math.min(activeIndex, Math.max(0, filtered.length - 1))
  const chatSearching =
    canSearchChat &&
    Boolean(query.trim()) &&
    (query.trim() !== debouncedQuery || chatSearchResult.isFetching)

  return (
    <Modal
      className="soha-cmdk-modal"
      closable={false}
      destroyOnHidden
      footer={null}
      onCancel={onClose}
      open={open}
      style={{ top: 76 }}
      width={560}
    >
      <div className="soha-cmdk-surface">
        <div className="soha-cmdk-input-row">
          <span className="soha-cmdk-input-icon">
            <AnimatedIcon name="search" />
          </span>
          <input
            ref={inputRef}
            aria-label={
              canSearchChat
                ? localeCode === 'zh_CN'
                  ? '搜索页面、操作或历史对话'
                  : 'Search pages, commands, or chat history'
                : localeCode === 'zh_CN'
                  ? '搜索页面或操作'
                  : 'Search pages or commands'
            }
            className="soha-cmdk-input"
            onChange={(event) => {
              setQuery(event.target.value)
              setActiveIndex(0)
            }}
            onCompositionStart={() => setComposing(true)}
            onCompositionEnd={() => setComposing(false)}
            onKeyDown={(event) => {
              if (event.nativeEvent.isComposing) return
              if (event.key === 'ArrowDown') {
                event.preventDefault()
                setActiveIndex((current) =>
                  filtered.length === 0 ? 0 : (current + 1) % filtered.length,
                )
              } else if (event.key === 'ArrowUp') {
                event.preventDefault()
                setActiveIndex((current) =>
                  filtered.length === 0 ? 0 : (current - 1 + filtered.length) % filtered.length,
                )
              } else if (event.key === 'Enter' && filtered[safeIndex]) {
                event.preventDefault()
                filtered[safeIndex].onRun()
                onClose()
              }
            }}
            placeholder={
              canSearchChat
                ? localeCode === 'zh_CN'
                  ? '搜索页面、命令（如 po / deploy）或历史对话...'
                  : 'Search pages, commands (po / deploy), or chat history...'
                : localeCode === 'zh_CN'
                  ? '输入 K8s 短名（如 po / deploy / svc）、页面或主题...'
                  : 'Type kubectl alias (po / deploy / svc), page, or command...'
            }
            value={query}
          />
          <span className="soha-cmdk-kbd">ESC</span>
        </div>

        <div className="soha-cmdk-list">
          {filtered.length === 0 && !chatSearching ? (
            <div className="soha-cmdk-empty">
              {canSearchChat
                ? localeCode === 'zh_CN'
                  ? '未找到匹配的导航、命令或历史对话'
                  : 'No matching commands or chat messages found'
                : localeCode === 'zh_CN'
                  ? '未找到匹配的导航或命令'
                  : 'No matching commands found'}
            </div>
          ) : (
            <>
              {groups.map(([group, items]) => (
                <div key={group}>
                  <div className="soha-cmdk-group-title">{group}</div>
                  {items.map((item) => {
                    const index = filtered.indexOf(item)
                    const active = index === safeIndex
                    return (
                      <button
                        key={item.id}
                        type="button"
                        className={`soha-cmdk-item ${active ? 'is-active' : ''} ${item.description ? 'has-description' : ''}`}
                        onMouseEnter={() => setActiveIndex(index)}
                        onClick={() => {
                          item.onRun()
                          onClose()
                        }}
                      >
                        <span className="soha-cmdk-item__main">
                          <span className="soha-cmdk-item__icon">{item.icon}</span>
                          <span className="soha-cmdk-item__copy">
                            <span className="soha-cmdk-item__label">{item.label}</span>
                            {item.description ? (
                              <span className="soha-cmdk-item__snippet">{item.description}</span>
                            ) : null}
                          </span>
                        </span>
                        {item.aliasBadge || item.meta ? (
                          <span className="soha-cmdk-item__aside">
                            {item.aliasBadge ? (
                              <kbd className="soha-cmdk-item__alias">{item.aliasBadge}</kbd>
                            ) : null}
                            {item.meta ? (
                              <span className="soha-cmdk-item__meta">{item.meta}</span>
                            ) : null}
                          </span>
                        ) : null}
                      </button>
                    )
                  })}
                </div>
              ))}
              {chatSearching ? (
                <div className="soha-cmdk-searching">
                  <Spin size="small" />
                  <span>
                    {localeCode === 'zh_CN' ? '正在检索历史对话…' : 'Searching chat history…'}
                  </span>
                </div>
              ) : null}
            </>
          )}
        </div>

        <div className="soha-cmdk-footer">
          <span>Soha Command Surface</span>
          <span className="soha-cmdk-footer-hints">
            <span>↑↓ {localeCode === 'zh_CN' ? '选择' : 'Navigate'}</span>
            <span>↵ {localeCode === 'zh_CN' ? '跳转' : 'Open'}</span>
          </span>
        </div>
      </div>
    </Modal>
  )
}

function ResourceCreateTrigger({
  opened,
  expanded,
  onToggle,
}: {
  opened: boolean
  expanded: boolean
  onToggle: () => void
}) {
  const { t } = useI18n()
  const { maximized, maximizeDock } = useRealtimeSessionDock()
  const visible = expanded && !maximized
  const title = t('platform.resourceCreation.createResource', '创建资源')
  return (
    <Tooltip placement="right" title={title}>
      <button
        type="button"
        aria-label={title}
        aria-expanded={visible}
        aria-controls={opened ? 'soha-resource-create' : undefined}
        className={`soha-rail-narrow-btn soha-icon-trigger soha-header-resource-create${visible ? ' is-active' : ''}`}
        onClick={expanded && maximized ? maximizeDock : onToggle}
      >
        <AnimatedIcon name="file-plus" />
      </button>
    </Tooltip>
  )
}

export function AppLayout({ splitDetailOverlay }: { splitDetailOverlay?: ReactNode } = {}) {
  const navigate = useNavigate()
  const location = useLocation()
  const user = useAuthStore((state) => state.user)
  useSpaceMapActivityBeacon()
  const permissionSnapshotQuery = usePermissionSnapshot()
  const brandingQuery = useBrandingSettings()
  const moduleStatusesQuery = useModuleStatuses()
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const setLocaleCode = usePreferencesStore((state) => state.setLocaleCode)
  const themeMode = usePreferencesStore((state) => state.themeMode)
  const setThemeMode = usePreferencesStore((state) => state.setThemeMode)
  const accentColor = usePreferencesStore((state) => state.accentColor ?? DEFAULT_ACCENT_COLOR)
  const setAccentColor = usePreferencesStore((state) => state.setAccentColor)
  const lightCanvasColor = usePreferencesStore(
    (state) => state.lightCanvasColor ?? DEFAULT_LIGHT_CANVAS_COLOR,
  )
  const setLightCanvasColor = usePreferencesStore((state) => state.setLightCanvasColor)
  const darkCanvasColor = usePreferencesStore(
    (state) => state.darkCanvasColor ?? DEFAULT_DARK_CANVAS_COLOR,
  )
  const setDarkCanvasColor = usePreferencesStore((state) => state.setDarkCanvasColor)
  const themeColors = usePreferencesStore(
    (state) => state.themeColors ?? DEFAULT_THEME_COLOR_OVERRIDES,
  )
  const setThemeColorOverride = usePreferencesStore((state) => state.setThemeColorOverride)
  const clearThemeColorOverrides = usePreferencesStore((state) => state.clearThemeColorOverrides)
  const resetAppearanceDefaults = usePreferencesStore((state) => state.resetAppearanceDefaults)
  const cornerRadius = usePreferencesStore((state) => state.cornerRadius ?? DEFAULT_CORNER_RADIUS)
  const setCornerRadius = usePreferencesStore((state) => state.setCornerRadius)
  const recentNavPaths = usePreferencesStore(
    (state) => state.recentNavPaths ?? EMPTY_RECENT_NAV_PATHS,
  )
  const recordRecentNavPath = usePreferencesStore((state) => state.recordRecentNavPath)
  const workbenchRailPinned = usePreferencesStore((state) => state.workbenchRailPinned ?? true)
  const setWorkbenchRailPinned = usePreferencesStore((state) => state.setWorkbenchRailPinned)
  const toggleWorkbenchRailPinned = usePreferencesStore((state) => state.toggleWorkbenchRailPinned)
  const [railPeekOpen, setRailPeekOpen] = useState(false)
  const [k8sNavOpen, setK8sNavOpen] = useState(false)
  const currentUserId = user?.userId ?? 'anonymous'
  const userRecentPaths = useMemo(
    () => recentNavPaths[currentUserId] ?? [],
    [currentUserId, recentNavPaths],
  )
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [viewportWidth, setViewportWidth] = useState(readViewportWidth)

  useEffect(() => {
    if (typeof window === 'undefined') return undefined
    const syncViewportWidth = () => {
      const next = readViewportWidth()
      setViewportWidth((current) => (current === next ? current : next))
    }
    syncViewportWidth()
    window.addEventListener('resize', syncViewportWidth, { passive: true })
    let resizeObserver: ResizeObserver | undefined
    if (typeof ResizeObserver === 'function' && typeof document !== 'undefined') {
      resizeObserver = new ResizeObserver(syncViewportWidth)
      resizeObserver.observe(document.documentElement)
    }
    return () => {
      window.removeEventListener('resize', syncViewportWidth)
      resizeObserver?.disconnect()
    }
  }, [])
  const currentWorkspace = usePreferencesStore((state) => state.currentWorkspace)
  const [resourceCreateOpenedByAction, setResourceCreateOpenedByAction] = useState(false)
  const resourceCreateRequested = useMemo(
    () => new URLSearchParams(location.search).get('createResource') === '1',
    [location.search],
  )
  const [createCollapsed, setCreateCollapsed] = useState(false)
  const createClusterId = usePlatformScopeStore((state) => state.clusterId)
  const sessionGeneration = useAuthStore((state) => state.sessionGeneration)
  const setCurrentWorkspace = usePreferencesStore((state) => state.setCurrentWorkspace)
  const { t } = useI18n()
  const [systemThemeVersion, setSystemThemeVersion] = useState(0)

  const snapshot = permissionSnapshotQuery.data?.data
  const fullSidebarNav = useMemo(
    () => filterMenuByModuleFeatures(getAccessibleSidebarNav(snapshot), moduleStatusesQuery.data),
    [moduleStatusesQuery.data, snapshot],
  )
  const accessibleWorkspaces = useMemo(() => getAccessibleWorkspaces(snapshot), [snapshot])
  const accessibleWorkbenchIds = useMemo(() => getAccessibleWorkbenchIds(snapshot), [snapshot])
  const canOpenPortalInbox =
    accessibleWorkbenchIds.includes('home') &&
    canAccessRoute(getRouteMeta('/portal/inbox'), snapshot)
  const portalInboxSummary = useQuery(providerPortalQueries.inboxSummary(canOpenPortalInbox))
  const portalInboxCount = portalInboxSummary.isError
    ? 0
    : (portalInboxSummary.data?.counts?.totalActionable ?? 0)
  const portalInboxLabel = localeCode === 'zh_CN' ? '待办收件箱' : 'Inbox'
  const portalInboxShortcutLabel =
    portalInboxCount > 0
      ? localeCode === 'zh_CN'
        ? `${portalInboxLabel}，${portalInboxCount} 项待处理`
        : `${portalInboxLabel}, ${portalInboxCount} to review`
      : portalInboxLabel
  const workbenchOptions = useMemo(
    () =>
      buildWorkbenchOptions(localeCode)
        .filter((item) => item.key !== 'account' && accessibleWorkbenchIds.includes(item.key))
        .sort(
          (left, right) =>
            MENU_WORKBENCH_ORDER.findIndex((key) => key === left.key) -
            MENU_WORKBENCH_ORDER.findIndex((key) => key === right.key),
        ),
    [accessibleWorkbenchIds, localeCode],
  )
  const accountWorkbenchOption = useMemo<WorkbenchOption>(
    () => ({
      key: 'account',
      label: t('layout.accountSettings', '个人设置'),
      description: t('layout.accountCenterDescription', '个人中心与账号信息'),
      icon: resolveWorkbenchIcon('account'),
    }),
    [t],
  )
  const accountLeaves = useMemo<UnifiedNavLeaf[]>(
    () => [
      {
        id: '/portal/profile',
        label: t('layout.accountSettings', '个人设置'),
        icon: resolveMenuIcon('user'),
        path: '/portal/profile',
      },
      {
        id: '/account/endpoint-devices',
        label: t(
          'route.account-endpoint-devices.title',
          localeCode === 'en_US' ? 'My Devices' : '我的设备',
        ),
        icon: resolveMenuIcon('desktop'),
        path: '/account/endpoint-devices',
      },
      {
        id: '/about',
        label: t('layout.about', '关于'),
        icon: resolveMenuIcon('info'),
        path: '/about',
      },
    ],
    [t],
  )
  const homePath = useMemo(() => findFirstAccessiblePathForWorkbench('home', snapshot), [snapshot])
  const preferredWorkspace = useMemo(
    () => findPreferredWorkspace(snapshot, currentWorkspace, user?.roles ?? []),
    [snapshot, currentWorkspace, user?.roles],
  )
  const currentMeta = getRouteMeta(location.pathname)
  const isApplicationWorkspace = [
    'application-detail',
    'application-workload-detail',
    'application-workflow-designer',
  ].includes(currentMeta.id)
  const applicationMatch = useMatch('/applications/:applicationId/*')
  const workloadMatch = useMatch(
    '/applications/:applicationId/application-environments/:applicationEnvironmentId/workloads/:workloadName',
  )
  const applicationSearch = new URLSearchParams(location.search)
  const sessionEnvironmentId =
    workloadMatch?.params.applicationEnvironmentId ||
    applicationSearch.get('applicationEnvironmentId') ||
    (currentMeta.id === 'application-workflow-designer' ? applicationSearch.get('bindingId') : '')
  const canReadApplicationSessions =
    isApplicationWorkspace && hasPermission(snapshot, 'delivery.applications.view')
  const applicationId = applicationMatch?.params.applicationId ?? ''
  const sessionEnvironmentQuery = useQuery(
    deliveryQueries.applications.environmentNavigation(applicationId, canReadApplicationSessions),
  )
  const sessionEnvironment = sessionEnvironmentId
    ? sessionEnvironmentQuery.data?.find(
        (environment) => environment.applicationEnvironmentId === sessionEnvironmentId,
      )
    : sessionEnvironmentQuery.data?.[0]
  const deliverySessionScope =
    canReadApplicationSessions &&
    !sessionEnvironmentQuery.isError &&
    applicationMatch?.params.applicationId &&
    sessionEnvironment
      ? JSON.stringify([
          applicationMatch.params.applicationId,
          sessionEnvironment.applicationEnvironmentId,
        ])
      : import.meta.env.VITE_UI_PILOT_MOCK === '1'
        ? JSON.stringify(['pilot-delivery-app', 'prod-shanghai'])
        : undefined
  const isAboutRoute = currentMeta.id === 'about'
  const showAboutInSettings = isAboutRoute && accessibleWorkbenchIds.includes('settings')
  const isAccountUtilityRoute = currentMeta.group === 'account' && !showAboutInSettings
  const currentWorkbenchId = showAboutInSettings ? 'settings' : getRouteWorkbenchId(currentMeta)
  const currentScopeMode = getRouteScopeMode(currentMeta)
  const currentRouteWorkspace = getRouteWorkspace(currentMeta)
  const isSystemWorkspaceRoute = currentRouteWorkspace === 'system'
  const activeWorkspace = useMemo<BusinessWorkspaceType | null>(() => {
    if (
      (currentRouteWorkspace === 'application' || currentRouteWorkspace === 'resource') &&
      accessibleWorkspaces.includes(currentRouteWorkspace)
    ) {
      return currentRouteWorkspace
    }
    return preferredWorkspace
  }, [accessibleWorkspaces, currentRouteWorkspace, preferredWorkspace])
  const activeWorkbenchId = useMemo<WorkbenchId | null>(() => {
    if (currentWorkbenchId && accessibleWorkbenchIds.includes(currentWorkbenchId)) {
      return currentWorkbenchId
    }
    if (activeWorkspace === 'application' && accessibleWorkbenchIds.includes('delivery')) {
      return 'delivery'
    }
    if (activeWorkspace === 'resource') {
      return (
        (['platform', 'compute', 'ai', 'monitoring'] as const).find((item) =>
          accessibleWorkbenchIds.includes(item),
        ) ?? null
      )
    }
    return accessibleWorkbenchIds[0] ?? null
  }, [accessibleWorkbenchIds, activeWorkspace, currentWorkbenchId])
  const businessWorkspaceNav = useMemo(
    () => (activeWorkspace ? filterSidebarNavByWorkspace(fullSidebarNav, activeWorkspace) : []),
    [activeWorkspace, fullSidebarNav],
  )
  const businessNav = useMemo(() => {
    if (!activeWorkbenchId) {
      return businessWorkspaceNav
    }
    const filtered = filterSidebarNavByWorkbench(businessWorkspaceNav, activeWorkbenchId)
    return activeWorkbenchId === 'compute' ? normalizeComputeWorkbenchNav(filtered) : filtered
  }, [activeWorkbenchId, businessWorkspaceNav])
  const systemNav = useMemo(
    () => filterSidebarNavByWorkspace(fullSidebarNav, 'system'),
    [fullSidebarNav],
  )
  const systemWorkbenchNav = useMemo(() => {
    if (!activeWorkbenchId) {
      return systemNav
    }
    return filterSidebarNavByWorkbench(systemNav, activeWorkbenchId)
  }, [activeWorkbenchId, systemNav])
  const primaryNav = useMemo(() => {
    if (isSystemWorkspaceRoute) {
      return systemWorkbenchNav.length > 0 ? systemWorkbenchNav : systemNav
    }
    return businessNav
  }, [businessNav, isSystemWorkspaceRoute, systemNav, systemWorkbenchNav])
  const primaryItemKeyToPath = useMemo(() => {
    const paths = buildItemKeyToPath(primaryNav)
    if (activeWorkbenchId !== 'ai') return paths
    const suffix = buildAIWorkbenchSearch(location.search)
    return Object.fromEntries(Object.entries(paths).map(([key, path]) => [key, `${path}${suffix}`]))
  }, [activeWorkbenchId, location.search, primaryNav])
  const combinedNav = useMemo(() => [...businessNav, ...systemNav], [businessNav, systemNav])
  const combinedItemKeyToPath = useMemo(
    () => ({ ...buildItemKeyToPath(businessNav), ...buildItemKeyToPath(systemNav) }),
    [businessNav, systemNav],
  )
  const businessNodeIDs = useMemo(() => collectNodeIDs(businessNav), [businessNav])
  const systemNodeIDs = useMemo(() => collectNodeIDs(systemNav), [systemNav])
  const resolvedThemeMode = useMemo(
    () => resolveThemeMode(themeMode),
    [themeMode, systemThemeVersion],
  )
  const activeCanvasColor = resolvedThemeMode === 'dark' ? darkCanvasColor : lightCanvasColor
  const activeModeColors = resolvedThemeMode === 'dark' ? themeColors.dark : themeColors.light
  const resolvedPalette = useMemo(
    () => getThemePalette(resolvedThemeMode, accentColor, activeCanvasColor, activeModeColors),
    [accentColor, activeCanvasColor, activeModeColors, resolvedThemeMode],
  )
  const defaultSkyStops = useMemo(
    () => resolveDefaultSkyStops(resolvedThemeMode, accentColor),
    [accentColor, resolvedThemeMode],
  )

  const parentMeta = getParentRouteMeta(currentMeta)
  const currentMenuID = useMemo(() => {
    return (
      findMenuIDByRoutePath(combinedNav, currentMeta.path) ??
      resolveRouteMenuId(currentMeta) ??
      currentMeta.menuId ??
      currentMeta.id
    )
  }, [combinedNav, currentMeta])

  const selectedKeys = useMemo(() => {
    if (activeWorkbenchId === 'ai' && currentMenuID && primaryItemKeyToPath[currentMenuID]) {
      return [currentMenuID]
    }
    if (currentMenuID && combinedItemKeyToPath[currentMenuID]) {
      return [currentMenuID]
    }
    if (!currentMeta.navVisible && parentMeta?.navVisible && combinedItemKeyToPath[parentMeta.id]) {
      return [parentMeta.id]
    }
    return [currentMeta.id]
  }, [
    activeWorkbenchId,
    combinedItemKeyToPath,
    currentMenuID,
    currentMeta,
    parentMeta,
    primaryItemKeyToPath,
  ])

  useEffect(() => {
    if (themeMode !== 'system') return undefined
    return watchSystemThemeMode(() => setSystemThemeVersion((current) => current + 1))
  }, [themeMode])

  useEffect(() => {
    if (!snapshot) {
      return
    }
    if (
      (currentRouteWorkspace === 'application' || currentRouteWorkspace === 'resource') &&
      accessibleWorkspaces.includes(currentRouteWorkspace)
    ) {
      if (currentWorkspace !== currentRouteWorkspace) {
        setCurrentWorkspace(currentRouteWorkspace)
      }
      return
    }
    if (
      (currentWorkspace == null || !accessibleWorkspaces.includes(currentWorkspace)) &&
      preferredWorkspace &&
      currentWorkspace !== preferredWorkspace
    ) {
      setCurrentWorkspace(preferredWorkspace)
    }
  }, [
    accessibleWorkspaces,
    currentRouteWorkspace,
    currentWorkspace,
    preferredWorkspace,
    setCurrentWorkspace,
    snapshot,
  ])

  const currentWorkbenchOption =
    workbenchOptions.find((option) => option.key === activeWorkbenchId) ??
    workbenchOptions[0] ??
    null

  const userDisplayName = user?.userName ?? user?.email ?? 'User'
  const userAvatarFit =
    user?.avatarFit === 'contain' || user?.avatarFit === 'fill' ? user.avatarFit : 'cover'
  const userAvatarStyle = { '--soha-avatar-fit': userAvatarFit } as CSSProperties
  const branding = getNormalizedBranding(brandingQuery.data?.data)
  const logos = resolveBrandingLogos(branding, resolvedThemeMode)
  const collapsedLogo = logos.collapsedLogoUrl || logos.expandedLogoUrl
  const activeLogo = collapsedLogo
  const businessSelectedKeys = selectedKeys.filter((key) => businessNodeIDs.has(key))
  const systemSelectedKeys = selectedKeys.filter((key) => systemNodeIDs.has(key))
  const aiSelectedKeys = selectedKeys.filter((key) => primaryItemKeyToPath[key])
  const primarySelectedKeys =
    activeWorkbenchId === 'ai'
      ? aiSelectedKeys
      : isSystemWorkspaceRoute
        ? systemSelectedKeys
        : businessSelectedKeys
  const resourceHeaderScopeMode =
    (activeWorkbenchId === 'platform' || activeWorkbenchId === 'monitoring') &&
    (currentScopeMode === 'cluster' || currentScopeMode === 'namespace')
      ? currentScopeMode
      : 'hidden'
  const routeOwnsClusterSearch =
    currentMeta.id === 'extensions' || currentMeta.id === 'extensions-group-detail'
  const canCreateGlobalYaml = hasPermission(snapshot, 'platform.resource-creation.use')
  const allowedCreateTargets = useMemo(
    () => createTargets.filter((target) => hasPermission(snapshot, target.permissionKey)),
    [snapshot],
  )
  const showResourceCreateAction =
    currentWorkbenchId === 'platform' && (canCreateGlobalYaml || allowedCreateTargets.length > 0)
  const resourceCreateOpen =
    showResourceCreateAction && (resourceCreateOpenedByAction || resourceCreateRequested)
  const createExpanded = resourceCreateOpen && !createCollapsed
  const collapseCreation = useCallback(() => setCreateCollapsed(true), [])

  useEffect(() => {
    setResourceCreateOpenedByAction(false)
    setCreateCollapsed(false)
  }, [currentWorkbenchId, createClusterId, sessionGeneration])

  function toggleResourceCreate() {
    if (resourceCreateOpen) setCreateCollapsed(!createCollapsed)
    else {
      setResourceCreateOpenedByAction(true)
      setCreateCollapsed(false)
    }
    setRailPeekOpen(false)
    setK8sNavOpen(false)
  }
  const showRealtimeSessionsAction =
    (currentWorkbenchId === 'platform' ||
      (currentWorkbenchId === 'delivery' && Boolean(deliverySessionScope))) &&
    (hasPermission(snapshot, 'platform.pods.logs') || hasPermission(snapshot, 'platform.pods.exec'))
  const globalAssistantEnabled = getWorkbenchModuleFeature(
    moduleStatusesQuery.data,
    'ai',
    GLOBAL_ASSISTANT_FEATURE,
  )
  const [commandOpen, setCommandOpen] = useState(false)

  const k8sNavWidth = usePreferencesStore((state) => state.k8sNavWidth)
  const setK8sNavWidth = usePreferencesStore((state) => state.setK8sNavWidth)
  const resetK8sNavWidth = usePreferencesStore((state) => state.resetK8sNavWidth)
  const [draftK8sNavWidth, setDraftK8sNavWidth] = useState<number | null>(null)
  const effectiveK8sNavWidth = draftK8sNavWidth ?? k8sNavWidth ?? SHELL_K8S_NAV_DEFAULT_WIDTH

  const isK8sMultiPane =
    !isApplicationWorkspace && !isAccountUtilityRoute && activeWorkbenchId === 'platform'
  const isK8sHubOnlyRoute =
    location.pathname === '/clusters' ||
    location.pathname.startsWith('/clusters/') ||
    location.pathname === '/resource-comparison' ||
    location.pathname.startsWith('/resource-comparison/')
  const showK8sNav = isK8sMultiPane && !isK8sHubOnlyRoute
  const shellLayout = useMemo(
    () =>
      resolveShellLayout({
        viewportWidth,
        isK8sWorkbench: isK8sMultiPane,
        showK8sNav,
        userRailPinned: workbenchRailPinned,
        k8sNavWidth: effectiveK8sNavWidth,
      }),
    [effectiveK8sNavWidth, isK8sMultiPane, showK8sNav, viewportWidth, workbenchRailPinned],
  )
  const k8sNavMaxWidth = useMemo(() => {
    if (!shellLayout.k8sNavDocked) {
      return Math.max(
        SHELL_K8S_NAV_MIN_WIDTH,
        Math.min(
          SHELL_K8S_NAV_MAX_WIDTH,
          viewportWidth - shellLayout.k8sNavOverlayLeft - SHELL_EDGE_GAP,
        ),
      )
    }
    const leftChrome =
      (shellLayout.railPinned
        ? SHELL_EDGE_GAP + SHELL_RAIL_WIDTH + SHELL_PANE_GAP
        : SHELL_UNPINNED_EDGE_LEFT) + SHELL_RAIL_WIDTH
    const dockedBudget =
      viewportWidth -
      leftChrome -
      SHELL_PANE_GAP -
      SHELL_SIDER_PAD_RIGHT -
      SHELL_WORKSPACE_HORIZONTAL_PAD -
      SHELL_MIN_MAIN_WIDTH
    return Math.max(SHELL_K8S_NAV_MIN_WIDTH, Math.min(SHELL_K8S_NAV_MAX_WIDTH, dockedBudget))
  }, [
    shellLayout.k8sNavDocked,
    shellLayout.k8sNavOverlayLeft,
    shellLayout.railPinned,
    viewportWidth,
  ])
  const k8sClusterSwitchReturnPath = useMemo(() => {
    if (!showK8sNav || !currentMeta.path.includes(':') || routeOwnsClusterSearch) return undefined
    if (parentMeta?.path && !parentMeta.path.includes(':')) {
      return parentMeta.path
    }
    const stripped = currentMeta.path.replace(/\/:.*$/, '')
    return stripped || '/'
  }, [currentMeta.path, parentMeta, routeOwnsClusterSearch, showK8sNav])
  const showK8sComparison = useMemo(() => {
    const hasMenuNode = (nodes: typeof fullSidebarNav): boolean =>
      nodes.some((node) => node.id === 'resource-comparison' || hasMenuNode(node.children ?? []))
    if (fullSidebarNav.length > 0) {
      return hasMenuNode(fullSidebarNav)
    }
    return Boolean(snapshot && canAccessRoute(getRouteMeta('/resource-comparison'), snapshot))
  }, [fullSidebarNav, snapshot])
  const [immersiveFullscreen, setImmersiveFullscreen] = useState(false)

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        setCommandOpen((current) => !current)
        return
      }
      if (
        (event.metaKey || event.ctrlKey) &&
        event.key.toLowerCase() === 'b' &&
        !isApplicationWorkspace &&
        !immersiveFullscreen &&
        !paletteOpen
      ) {
        event.preventDefault()
        if (shellLayout.railPinned) {
          toggleWorkbenchRailPinned?.()
        } else {
          if (shellLayout.subnavHidden) {
            setK8sNavOpen(false)
          }
          setRailPeekOpen((current) => !current)
        }
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [
    immersiveFullscreen,
    isApplicationWorkspace,
    paletteOpen,
    shellLayout.railPinned,
    shellLayout.subnavHidden,
    toggleWorkbenchRailPinned,
  ])

  useEffect(() => {
    setRailPeekOpen(false)
  }, [shellLayout.subnavHidden])

  useEffect(() => {
    if (shellLayout.railPinned || immersiveFullscreen) {
      setRailPeekOpen(false)
    }
  }, [immersiveFullscreen, shellLayout.railPinned])

  useEffect(() => {
    if (!showK8sNav || shellLayout.k8sNavDocked || immersiveFullscreen) {
      setK8sNavOpen(false)
    }
  }, [immersiveFullscreen, shellLayout.k8sNavDocked, showK8sNav])

  useEffect(() => {
    if ((!railPeekOpen && !k8sNavOpen) || immersiveFullscreen) return undefined
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !commandOpen && !createExpanded && !paletteOpen) {
        event.preventDefault()
        if (k8sNavOpen) {
          setK8sNavOpen(false)
        } else if (railPeekOpen) {
          setRailPeekOpen(false)
        }
      }
    }
    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [commandOpen, immersiveFullscreen, k8sNavOpen, paletteOpen, railPeekOpen, createExpanded])

  const commandEntries = useMemo<CommandEntry[]>(() => {
    const entries: CommandEntry[] = []
    const navGroup = localeCode === 'zh_CN' ? '当前导航' : 'Current Navigation'
    const visitNav = (nodes: RuntimeMenuNode[], prefix = '') => {
      nodes.forEach((node) => {
        const label = resolveRuntimeMenuLabel(node, localeCode)
        const fullLabel = prefix ? `${prefix} / ${label}` : label
        if (!node.children?.length && node.route) {
          const path = node.route.redirectTo ?? node.route.path
          entries.push({
            aliasBadge: getK8sPrimaryAlias(path),
            aliases: getK8sRouteAliases(path),
            group: navGroup,
            icon: resolveMenuIcon(node.iconKey) ?? <AnimatedIcon name="search" />,
            id: `nav-${node.id}`,
            label: fullLabel,
            meta: path,
            onRun: () => navigate(path),
            path,
          })
        }
        if (node.children?.length) {
          visitNav(node.children, label)
        }
      })
    }
    visitNav(primaryNav)

    const seenPaths = new Set(entries.map((entry) => entry.path ?? entry.meta))
    getAccessibleCommandShortcuts(snapshot).forEach((shortcut) => {
      if (seenPaths.has(shortcut.path)) return
      seenPaths.add(shortcut.path)
      entries.push({
        aliasBadge: getK8sPrimaryAlias(shortcut.path),
        aliases: getK8sRouteAliases(shortcut.path),
        group: navGroup,
        icon: resolveMenuIcon(shortcut.iconKey) ?? <AnimatedIcon name="search" />,
        id: `shortcut-${shortcut.id}`,
        label: localeCode === 'en_US' ? shortcut.commandLabelEn : shortcut.commandLabelZh,
        meta: shortcut.path,
        onRun: () => navigate(shortcut.path),
        path: shortcut.path,
      })
    })

    const visitAllNav = (nodes: RuntimeMenuNode[], prefix = '') => {
      nodes.forEach((node) => {
        const label = resolveRuntimeMenuLabel(node, localeCode)
        const fullLabel = prefix ? `${prefix} / ${label}` : label
        if (!node.children?.length && node.route) {
          const path = node.route.redirectTo ?? node.route.path
          if (!seenPaths.has(path)) {
            seenPaths.add(path)
            const aliases = getK8sRouteAliases(path)
            entries.push({
              aliasBadge: getK8sPrimaryAlias(path),
              aliases,
              group:
                aliases.length > 0
                  ? localeCode === 'zh_CN'
                    ? 'K8s 资源'
                    : 'K8s Resources'
                  : localeCode === 'zh_CN'
                    ? '全部导航'
                    : 'All Navigation',
              icon: resolveMenuIcon(node.iconKey) ?? <AnimatedIcon name="search" />,
              id: `all-nav-${node.id}`,
              label: fullLabel,
              meta: path,
              onRun: () => navigate(path),
              path,
              searchOnly: true,
            })
          }
        }
        if (node.children?.length) {
          visitAllNav(node.children, label)
        }
      })
    }
    visitAllNav(fullSidebarNav)

    const wbGroup = localeCode === 'zh_CN' ? '切换工作台' : 'Switch Workbench'
    workbenchOptions.forEach((wb) => {
      entries.push({
        group: wbGroup,
        icon: wb.icon,
        id: `wb-${wb.key}`,
        label: wb.label,
        meta: wb.key,
        onRun: () => {
          if (wb.key === 'account') return
          const targetPath = findFirstAccessiblePathForWorkbench(wb.key, snapshot)
          if (targetPath) navigate(targetPath)
        },
      })
    })

    const prefGroup = localeCode === 'zh_CN' ? '界面偏好' : 'Preferences'
    entries.push({
      group: prefGroup,
      icon: <AnimatedIcon name={resolvedThemeMode === 'dark' ? 'sun' : 'moon'} />,
      id: 'pref-theme',
      label:
        resolvedThemeMode === 'dark'
          ? localeCode === 'zh_CN'
            ? '切换至暖白纸感模式'
            : 'Switch to Warm Cream Mode'
          : localeCode === 'zh_CN'
            ? '切换至苔林夜色模式'
            : 'Switch to Moss Nocturne Mode',
      meta: resolvedThemeMode === 'dark' ? 'Light' : 'Dark',
      onRun: () => setThemeMode(resolvedThemeMode === 'dark' ? 'light' : 'dark'),
    })
    entries.push({
      group: prefGroup,
      icon: <AnimatedIcon name="languages" />,
      id: 'pref-locale',
      label: localeCode === 'zh_CN' ? '切换语言为 English' : 'Switch language to 中文',
      meta: localeCode === 'zh_CN' ? 'EN' : 'ZH',
      onRun: () => setLocaleCode(localeCode === 'zh_CN' ? 'en_US' : 'zh_CN'),
    })
    return entries
  }, [
    fullSidebarNav,
    localeCode,
    navigate,
    primaryNav,
    resolvedThemeMode,
    setLocaleCode,
    setThemeMode,
    snapshot,
    workbenchOptions,
  ])

  useEffect(() => {
    const pathname = location.pathname
    if (!pathname) return
    const match = commandEntries.find((entry) => entry.path === pathname)
    if (!match || userRecentPaths[0] === pathname) return
    recordRecentNavPath?.(currentUserId, pathname)
  }, [commandEntries, currentUserId, location.pathname, recordRecentNavPath, userRecentPaths])

  useEffect(() => {
    if (!immersiveFullscreen) return undefined
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !commandOpen && !createExpanded) {
        event.preventDefault()
        event.stopPropagation()
        setImmersiveFullscreen(false)
      }
    }
    // Capture-phase ensures Esc exits fullscreen before closing open popovers or split inspectors.
    window.addEventListener('keydown', handleKeyDown, true)
    return () => window.removeEventListener('keydown', handleKeyDown, true)
  }, [commandOpen, immersiveFullscreen, createExpanded])

  const paletteTitle = localeCode === 'zh_CN' ? '外观与调色板' : 'Appearance & Palette'

  const userDropdownMenu: MenuProps = {
    items: [
      { key: 'user', label: userDisplayName, disabled: true },
      { type: 'divider' },
      {
        key: 'docs',
        icon: <AnimatedIcon name="circle-help" />,
        label: t('layout.docs', 'Docs'),
      },
      { type: 'divider' },
      {
        key: 'accountSettings',
        icon: resolveMenuIcon('settings'),
        label: t('layout.accountSettings', '个人设置'),
      },
      { type: 'divider' },
      {
        key: 'logout',
        icon: <AnimatedIcon name="log-out" />,
        label: t('layout.logout', 'Sign out'),
      },
    ],
    onClick: ({ key }) => {
      if (key === 'docs') {
        window.open('/docs/', '_blank', 'noopener,noreferrer')
        return
      }
      if (key === 'accountSettings') {
        navigate('/portal/profile')
        return
      }
      if (key === 'logout') {
        void logoutAuthSession().finally(() => navigate('/login'))
      }
    },
  }

  const hasScopeTrigger = resourceHeaderScopeMode !== 'hidden' && !isAccountUtilityRoute

  const dualRailUtils = (
    <>
      {canOpenPortalInbox ? (
        <Tooltip placement="right" title={portalInboxShortcutLabel}>
          <button
            type="button"
            aria-label={portalInboxShortcutLabel}
            aria-current={currentMeta.id === 'provider-portal-inbox' ? 'page' : undefined}
            className="soha-dual-rail__wb-btn is-util soha-icon-trigger"
            onClick={() => navigate('/portal/inbox')}
          >
            <Badge count={portalInboxCount} size="small" aria-hidden="true">
              <AnimatedIcon name="inbox" />
            </Badge>
          </button>
        </Tooltip>
      ) : null}
      <AnnouncementBell compact />
      <Tooltip placement="right" title={paletteTitle}>
        <button
          type="button"
          aria-label={paletteTitle}
          aria-pressed={paletteOpen}
          className="soha-dual-rail__wb-btn is-util soha-icon-trigger soha-header-palette-trigger"
          onClick={() => setPaletteOpen(true)}
        >
          <AnimatedIcon name="palette" />
        </button>
      </Tooltip>
      <Tooltip
        placement="right"
        title={
          !shellLayout.canPinRail
            ? localeCode === 'zh_CN'
              ? '当前窗口宽度不足，请展开窗口后再固定工作台轨'
              : 'Widen window to pin workbench rail'
            : workbenchRailPinned
              ? localeCode === 'zh_CN'
                ? '收起工作台轨 (⌘B)'
                : 'Collapse workbench rail (⌘B)'
              : localeCode === 'zh_CN'
                ? '固定工作台轨到左侧'
                : 'Pin workbench rail'
        }
      >
        <button
          type="button"
          disabled={!shellLayout.canPinRail}
          aria-label={
            !shellLayout.canPinRail
              ? localeCode === 'zh_CN'
                ? '固定工作台轨到左侧'
                : 'Pin workbench rail'
              : workbenchRailPinned
                ? localeCode === 'zh_CN'
                  ? '收起工作台轨'
                  : 'Collapse workbench rail'
                : localeCode === 'zh_CN'
                  ? '固定工作台轨到左侧'
                  : 'Pin workbench rail'
          }
          aria-pressed={!shellLayout.railPinned}
          className="soha-dual-rail__wb-btn is-util soha-icon-trigger soha-rail-pin-btn"
          onClick={() => {
            if (!shellLayout.canPinRail) return
            if (workbenchRailPinned) {
              toggleWorkbenchRailPinned?.()
            } else {
              setWorkbenchRailPinned?.(true)
              setRailPeekOpen(false)
            }
          }}
        >
          <AnimatedIcon name={shellLayout.railPinned ? 'panel-left-close' : 'pin'} />
        </button>
      </Tooltip>
      <Tooltip
        placement="right"
        title={
          localeCode === 'zh_CN'
            ? '沉浸式全屏（同时收起左侧双轨，按 Esc 退出）'
            : 'Immersive fullscreen (hide sidebar, Esc to exit)'
        }
      >
        <button
          type="button"
          aria-label={localeCode === 'zh_CN' ? '沉浸式全屏' : 'Immersive fullscreen'}
          className="soha-dual-rail__wb-btn is-util soha-icon-trigger"
          onClick={() => setImmersiveFullscreen(true)}
        >
          <AnimatedIcon name="maximize" />
        </button>
      </Tooltip>
    </>
  )

  const dualRailSubnavHeader =
    !isApplicationWorkspace &&
    (hasScopeTrigger || showRealtimeSessionsAction || showResourceCreateAction) ? (
      <>
        {hasScopeTrigger ? (
          <PlatformScopeTrigger
            compact
            scopeMode={resourceHeaderScopeMode}
            syncClusterSearch={!routeOwnsClusterSearch}
          />
        ) : null}
        {showRealtimeSessionsAction ? <RealtimeSessionDockTrigger compact /> : null}
        {showResourceCreateAction ? (
          <ResourceCreateTrigger
            opened={resourceCreateOpen}
            expanded={createExpanded}
            onToggle={toggleResourceCreate}
          />
        ) : null}
      </>
    ) : null

  const k8sHubFooterTools =
    isK8sMultiPane && (showRealtimeSessionsAction || showResourceCreateAction) ? (
      <>
        {showRealtimeSessionsAction ? <RealtimeSessionDockTrigger compact /> : null}
        {showResourceCreateAction ? (
          <ResourceCreateTrigger
            opened={resourceCreateOpen}
            expanded={createExpanded}
            onToggle={toggleResourceCreate}
          />
        ) : null}
      </>
    ) : null

  const hasCustomSky = Boolean(
    activeModeColors.sky1 || activeModeColors.sky2 || activeModeColors.sky3,
  )

  const renderColorTile = (tile: {
    key: string
    label: string
    value: string
    customized: boolean
    ariaLabel: string
    onChange: (hex: string) => void
    onReset: () => void
  }) => (
    <div
      key={tile.key}
      className={`soha-palette-color-tile${tile.customized ? ' is-customized' : ''}`}
    >
      <div className="soha-palette-color-tile__top">
        <span className="soha-palette-color-tile__label">{tile.label}</span>
        {tile.customized ? (
          <button
            type="button"
            className="soha-palette-color-tile__reset soha-icon-trigger"
            aria-label={localeCode === 'zh_CN' ? `重置${tile.label}` : `Reset ${tile.label}`}
            title={localeCode === 'zh_CN' ? '恢复默认' : 'Reset'}
            onClick={tile.onReset}
          >
            <AnimatedIcon name="rotate-ccw" />
          </button>
        ) : null}
      </div>
      <label className="soha-palette-color-tile__picker">
        <span className="soha-palette-section__hex">{tile.value}</span>
        <input
          type="color"
          aria-label={tile.ariaLabel}
          className="soha-palette-color-input"
          value={tile.value}
          onChange={(event) => tile.onChange(event.target.value)}
        />
      </label>
    </div>
  )

  const renderOverrideTile = (
    key: ModeColorKey,
    labelZh: string,
    labelEn: string,
    fallbackValue: string,
  ) => {
    const label = localeCode === 'zh_CN' ? labelZh : labelEn
    const customHex = activeModeColors[key]
    return renderColorTile({
      key,
      label,
      value: customHex ?? fallbackValue,
      customized: Boolean(customHex),
      ariaLabel: localeCode === 'zh_CN' ? `自定义${labelZh}` : `Custom ${labelEn}`,
      onChange: (hex) => setThemeColorOverride(resolvedThemeMode, key, hex),
      onReset: () => setThemeColorOverride(resolvedThemeMode, key, undefined),
    })
  }

  const palettePanelContent = (
    <div className="soha-palette-panel">
      <div className="soha-palette-header">
        <div className="soha-palette-header__copy">
          <span className="soha-palette-header__sub">
            {localeCode === 'zh_CN'
              ? '按当前浅/深模式独立保存全部自定义色值'
              : 'All custom colors are saved per light/dark mode'}
          </span>
        </div>
        <button
          type="button"
          className="soha-palette-reset-btn soha-icon-trigger"
          onClick={() => resetAppearanceDefaults()}
          title={localeCode === 'zh_CN' ? '恢复官方默认外观' : 'Reset defaults'}
        >
          <AnimatedIcon name="rotate-ccw" />
          <span>{localeCode === 'zh_CN' ? '默认' : 'Reset'}</span>
        </button>
      </div>

      <div className="soha-palette-section">
        <div className="soha-palette-section__head">
          <span className="soha-palette-section__title">
            {localeCode === 'zh_CN' ? '外观模式' : 'Appearance Mode'}
          </span>
        </div>
        <Segmented<ThemeMode>
          block
          size="small"
          className="soha-palette-segmented"
          value={themeMode}
          onChange={(mode) => setThemeMode(mode)}
          options={[
            {
              label: localeCode === 'zh_CN' ? '浅色' : 'Light',
              value: 'light',
              icon: <AnimatedIcon name="sun" />,
            },
            {
              label: localeCode === 'zh_CN' ? '深色' : 'Dark',
              value: 'dark',
              icon: <AnimatedIcon name="moon" />,
            },
            {
              label: localeCode === 'zh_CN' ? '跟随系统' : 'System',
              value: 'system',
              icon: <AnimatedIcon name="desktop" />,
            },
          ]}
        />
      </div>

      <div className="soha-palette-section is-divider">
        <div className="soha-palette-section__head">
          <span className="soha-palette-section__title">
            {localeCode === 'zh_CN' ? '界面语言' : 'Language'}
          </span>
        </div>
        <Segmented<'zh_CN' | 'en_US'>
          block
          size="small"
          className="soha-palette-segmented"
          value={localeCode}
          onChange={(code) => setLocaleCode(code)}
          options={[
            { label: '简体中文', value: 'zh_CN' },
            { label: 'English', value: 'en_US' },
          ]}
        />
      </div>

      <div className="soha-palette-section is-divider">
        <div className="soha-palette-section__head">
          <span className="soha-palette-section__title">
            {localeCode === 'zh_CN' ? '基础与表面' : 'Base & Surfaces'}
          </span>
        </div>
        <div className="soha-palette-color-grid is-2col">
          {renderColorTile({
            key: 'accent',
            label: localeCode === 'zh_CN' ? '强调色' : 'Accent',
            value: accentColor,
            customized: accentColor.toLowerCase() !== DEFAULT_ACCENT_COLOR,
            ariaLabel: localeCode === 'zh_CN' ? '自定义主色调' : 'Custom accent color',
            onChange: (hex) => setAccentColor(hex),
            onReset: () => setAccentColor(DEFAULT_ACCENT_COLOR),
          })}
          {renderColorTile({
            key: 'canvas',
            label:
              resolvedThemeMode === 'dark'
                ? localeCode === 'zh_CN'
                  ? '深色画布'
                  : 'Dark Canvas'
                : localeCode === 'zh_CN'
                  ? '浅色画布'
                  : 'Light Canvas',
            value: activeCanvasColor,
            customized:
              activeCanvasColor.toLowerCase() !==
              (resolvedThemeMode === 'dark'
                ? DEFAULT_DARK_CANVAS_COLOR
                : DEFAULT_LIGHT_CANVAS_COLOR),
            ariaLabel:
              resolvedThemeMode === 'dark'
                ? localeCode === 'zh_CN'
                  ? '自定义深色画布背景色'
                  : 'Custom dark canvas color'
                : localeCode === 'zh_CN'
                  ? '自定义浅色画布背景色'
                  : 'Custom light canvas color',
            onChange: (hex) =>
              resolvedThemeMode === 'dark' ? setDarkCanvasColor(hex) : setLightCanvasColor(hex),
            onReset: () =>
              resolvedThemeMode === 'dark'
                ? setDarkCanvasColor(DEFAULT_DARK_CANVAS_COLOR)
                : setLightCanvasColor(DEFAULT_LIGHT_CANVAS_COLOR),
          })}
          {renderOverrideTile('surface', '卡片表面', 'Surface', resolvedPalette.colorBgContainer)}
          {renderOverrideTile('border', '边框线条', 'Border', resolvedPalette.colorBorder)}
          {renderOverrideTile('navActive', '导航选中', 'Nav Active', resolvedPalette.navActiveInk)}
        </div>
      </div>

      <div className="soha-palette-section is-divider">
        <div className="soha-palette-section__head">
          <span className="soha-palette-section__title">
            {localeCode === 'zh_CN' ? '文字层级' : 'Typography'}
          </span>
        </div>
        <div className="soha-palette-color-grid is-3col">
          {renderOverrideTile('ink', '标题色', 'Heading', resolvedPalette.colorTextHeading)}
          {renderOverrideTile('text', '正文色', 'Body', resolvedPalette.colorText)}
          {renderOverrideTile('muted', '次要色', 'Muted', resolvedPalette.colorTextSecondary)}
        </div>
      </div>

      <div className="soha-palette-section is-divider">
        <div className="soha-palette-section__head">
          <span className="soha-palette-section__title">
            {localeCode === 'zh_CN' ? '状态语义' : 'Status'}
          </span>
        </div>
        <div className="soha-palette-color-grid is-3col">
          {renderOverrideTile('success', '成功', 'Success', resolvedPalette.colorSuccess)}
          {renderOverrideTile('warning', '警告', 'Warning', resolvedPalette.colorWarning)}
          {renderOverrideTile('danger', '危险', 'Danger', resolvedPalette.colorDanger)}
        </div>
      </div>

      <div className="soha-palette-section is-divider">
        <div className="soha-palette-section__head">
          <span className="soha-palette-section__title">
            {localeCode === 'zh_CN' ? '底层三色流场' : 'Ambient Sky'}
          </span>
          {hasCustomSky ? (
            <button
              type="button"
              className="soha-palette-section__action"
              onClick={() => clearThemeColorOverrides(resolvedThemeMode, ['sky1', 'sky2', 'sky3'])}
            >
              {localeCode === 'zh_CN' ? '恢复跟随主色' : 'Follow accent'}
            </button>
          ) : null}
        </div>
        <div className="soha-palette-color-grid is-3col">
          {renderOverrideTile('sky1', '流场 1', 'Stop 1', defaultSkyStops[0])}
          {renderOverrideTile('sky2', '流场 2', 'Stop 2', defaultSkyStops[1])}
          {renderOverrideTile('sky3', '流场 3', 'Stop 3', defaultSkyStops[2])}
        </div>
      </div>

      <div className="soha-palette-section is-divider">
        <div className="soha-palette-section__head">
          <span className="soha-palette-section__title">
            {localeCode === 'zh_CN' ? '全局圆角 R 角' : 'Corner Radius (R)'}
          </span>
          <span className="soha-palette-section__hex">R = {cornerRadius}px</span>
        </div>
        <Slider
          min={4}
          max={20}
          step={1}
          value={cornerRadius}
          onChange={(val) => setCornerRadius(val)}
          tooltip={{ formatter: (val) => `${val}px` }}
          style={{ margin: '4px 4px 2px' }}
        />
      </div>
    </div>
  )

  const dualRailUserPod = (
    <Dropdown menu={userDropdownMenu} placement="topLeft" trigger={['click']}>
      <Tooltip placement="right" title={userDisplayName}>
        <button type="button" aria-label={userDisplayName} className="soha-dual-rail__user-btn">
          <Avatar
            className="soha-user-avatar soha-dual-rail__avatar"
            size={28}
            src={user?.avatarUrl || undefined}
            style={userAvatarStyle}
          >
            {userDisplayName.charAt(0).toUpperCase()}
          </Avatar>
          <span className="soha-dual-rail__user-dot" aria-hidden="true" />
        </button>
      </Tooltip>
    </Dropdown>
  )

  function closeResourceCreate() {
    setCreateCollapsed(false)
    setResourceCreateOpenedByAction(false)
    if (!resourceCreateRequested) return
    const searchParams = new URLSearchParams(location.search)
    searchParams.delete('createResource')
    const search = searchParams.toString()
    navigate({ pathname: location.pathname, search: search ? `?${search}` : '' }, { replace: true })
  }

  if (permissionSnapshotQuery.isLoading) {
    return (
      <div className="soha-viewport-center">
        <Spin size="large" />
      </div>
    )
  }

  return (
    <GlobalAIAssistantProvider
      enabled={globalAssistantEnabled}
      permissionSnapshot={snapshot}
      renderCompanion={(props) =>
        currentWorkbenchId === 'settings' || currentWorkbenchId === 'ai' ? null : (
          <Suspense fallback={null}>
            <AssistantCompanionOverlay {...props} />
          </Suspense>
        )
      }
    >
      <RealtimeSessionDockProvider
        creating={createExpanded}
        creation={
          resourceCreateOpen ? (
            <Suspense fallback={null}>
              <ResourceCreateCard
                key={`${sessionGeneration}:${createClusterId}`}
                clusterId={createClusterId || ''}
                targets={allowedCreateTargets}
                allowGlobalYaml={canCreateGlobalYaml}
                collapsed={createCollapsed}
                onCollapse={collapseCreation}
                onClose={closeResourceCreate}
              />
            </Suspense>
          ) : null
        }
        ownerKey={user?.userId}
        workbench={currentWorkbenchId === 'delivery' ? 'delivery' : 'platform'}
        scopeKey={currentWorkbenchId === 'delivery' ? deliverySessionScope : undefined}
        validateReference={validateSessionReference}
        visible={currentWorkbenchId === 'platform' || currentWorkbenchId === 'delivery'}
      >
        <Layout
          className={`soha-shell${immersiveFullscreen ? ' is-immersive-fullscreen' : ''}${
            shellLayout.subnavHidden && !isApplicationWorkspace ? ' is-subnav-hidden' : ''
          }${isApplicationWorkspace ? ' is-application-workspace' : ''}`}
          hasSider={!isApplicationWorkspace}
        >
          <AmbientSkyCanvas variant="workspace" />
          {!isApplicationWorkspace && (
            <Sider
              className={`soha-sider is-rail-only${
                !shellLayout.railPinned ? ' is-rail-unpinned' : ''
              }${shellLayout.subnavHidden ? ' is-subnav-hidden' : ''}`}
              style={{ backgroundColor: 'transparent' }}
              width={shellLayout.siderWidth}
            >
              <DualRailSidebar
                railPinned={shellLayout.railPinned}
                railPeekOpen={railPeekOpen}
                railPeekLocked={paletteOpen}
                subnavHidden={shellLayout.subnavHidden}
                k8sMultiPane={isK8sMultiPane}
                k8sNavVisible={showK8sNav}
                k8sNavDocked={shellLayout.k8sNavDocked}
                k8sNavOpen={k8sNavOpen}
                k8sNavWidth={shellLayout.k8sNavWidth}
                k8sNavMaxWidth={k8sNavMaxWidth}
                k8sNavOverlayLeft={shellLayout.k8sNavOverlayLeft}
                k8sHubFooterTools={k8sHubFooterTools}
                k8sClusterSwitchReturnPath={k8sClusterSwitchReturnPath}
                showK8sComparison={showK8sComparison}
                routeOwnsClusterSearch={routeOwnsClusterSearch}
                onRailPeekChange={setRailPeekOpen}
                onK8sNavOpenChange={setK8sNavOpen}
                onK8sNavWidthChange={setDraftK8sNavWidth}
                onK8sNavWidthCommit={(width) => {
                  setDraftK8sNavWidth(null)
                  setK8sNavWidth(width)
                }}
                onK8sNavWidthReset={() => {
                  setDraftK8sNavWidth(null)
                  resetK8sNavWidth()
                }}
                workbenches={
                  isAccountUtilityRoute
                    ? [...workbenchOptions, accountWorkbenchOption]
                    : workbenchOptions
                }
                userPod={dualRailUserPod}
                railUtils={dualRailUtils}
                subnavHeader={isK8sMultiPane ? null : dualRailSubnavHeader}
                activeWorkbenchKey={
                  isAccountUtilityRoute ? 'account' : (currentWorkbenchOption?.key ?? null)
                }
                activeWorkbenchLabel={
                  isAccountUtilityRoute
                    ? accountWorkbenchOption.label
                    : (currentWorkbenchOption?.label ?? 'Soha')
                }
                fullSidebarNav={fullSidebarNav}
                accountLeaves={accountLeaves}
                selectedKeys={
                  isAccountUtilityRoute
                    ? [location.pathname]
                    : showAboutInSettings
                      ? ['settings-about', '/about']
                      : primarySelectedKeys
                }
                currentPathname={location.pathname}
                currentSearch={location.search}
                aiSearchSuffix={buildAIWorkbenchSearch(location.search)}
                localeCode={localeCode}
                snapshot={snapshot}
                portalInboxCount={canOpenPortalInbox ? portalInboxCount : undefined}
                logoUrl={activeLogo}
                brandTitle={branding.sidebarTitle || 'Soha'}
                homePath={homePath ?? '/'}
                onOpenCommand={() => setCommandOpen(true)}
                onNavigate={(path) => navigate(path)}
                resolveNodeLabel={(node) => resolveRuntimeMenuLabel(node, localeCode)}
              />
            </Sider>
          )}

          <Layout
            className="soha-main"
            style={isApplicationWorkspace ? { width: '100%' } : undefined}
          >
            {isApplicationWorkspace ? (
              <header className="soha-application-topbar">
                <div className="soha-application-brand">
                  <button
                    type="button"
                    className="soha-sider-brand"
                    aria-label={localeCode === 'zh_CN' ? '返回首页' : 'Go to overview'}
                    onClick={() => navigate(homePath ?? '/')}
                  >
                    {activeLogo ? (
                      <img
                        className="soha-brand-logo"
                        src={activeLogo}
                        alt={branding.sidebarTitle}
                      />
                    ) : (
                      <div className="soha-brand-mark">S</div>
                    )}
                  </button>
                </div>
                <div className="soha-application-topbar__nav">
                  <Suspense fallback={null}>
                    <ApplicationNavigation />
                    <ApplicationIdentity />
                  </Suspense>
                </div>
                <div className="soha-application-topbar__actions">
                  {showRealtimeSessionsAction ? <RealtimeSessionDockTrigger /> : null}
                  {canOpenPortalInbox ? (
                    <HeaderActionButton
                      ariaLabel={portalInboxShortcutLabel}
                      className="soha-icon-trigger"
                      aria-current={currentMeta.id === 'provider-portal-inbox' ? 'page' : undefined}
                      title={portalInboxShortcutLabel}
                      icon={
                        <Badge count={portalInboxCount} size="small" aria-hidden="true">
                          <AnimatedIcon name="inbox" />
                        </Badge>
                      }
                      onClick={() => navigate('/portal/inbox')}
                    />
                  ) : null}
                  <AnnouncementBell />
                  <HeaderActionButton
                    ariaLabel={paletteTitle}
                    title={paletteTitle}
                    className="soha-header-palette-trigger soha-icon-trigger"
                    icon={<AnimatedIcon name="palette" />}
                    onClick={() => setPaletteOpen(true)}
                  />
                  <HeaderActionButton
                    ariaLabel={localeCode === 'zh_CN' ? '沉浸式全屏' : 'Immersive fullscreen'}
                    className="soha-icon-trigger"
                    title={
                      localeCode === 'zh_CN'
                        ? '沉浸式全屏（同时收起顶栏，按 Esc 退出）'
                        : 'Immersive fullscreen (hide top bar, Esc to exit)'
                    }
                    icon={<AnimatedIcon name="maximize" />}
                    onClick={() => setImmersiveFullscreen(true)}
                  />
                  <Dropdown menu={userDropdownMenu} placement="bottomRight" trigger={['click']}>
                    <HeaderActionButton
                      ariaLabel={userDisplayName}
                      className="soha-user-trigger"
                      iconClassName="soha-user-trigger__avatar"
                      icon={
                        <Avatar
                          className="soha-user-avatar"
                          size="small"
                          src={user?.avatarUrl || undefined}
                          style={userAvatarStyle}
                        >
                          {userDisplayName.charAt(0).toUpperCase()}
                        </Avatar>
                      }
                      label={userDisplayName}
                    />
                  </Dropdown>
                </div>
              </header>
            ) : null}
            <div className="soha-workspace-body">
              <Content className="soha-content" data-workbench={currentWorkbenchId}>
                <div className="soha-content-inner soha-pro-content-host">
                  <Outlet />
                </div>
              </Content>
              {splitDetailOverlay}
              <SplitCardDrawerHost />
              <aside className="soha-right-rail-slot" aria-hidden="true" data-pane="6" hidden />
            </div>
            {immersiveFullscreen ? (
              <button
                type="button"
                aria-label={localeCode === 'zh_CN' ? '退出沉浸式全屏' : 'Exit immersive fullscreen'}
                className="soha-immersive-exit-pill soha-icon-trigger"
                onClick={() => setImmersiveFullscreen(false)}
                title={localeCode === 'zh_CN' ? '退出全屏 (Esc)' : 'Exit fullscreen (Esc)'}
              >
                <AnimatedIcon name="minimize" />
                <span>{localeCode === 'zh_CN' ? '退出全屏 · ESC' : 'Exit · ESC'}</span>
              </button>
            ) : null}
          </Layout>
        </Layout>
        <CommandPaletteModal
          canSearchChat={
            hasPermission(snapshot, 'observe.ai.chat') &&
            canAccessRoute(getRouteMeta('/ai-workbench/chat'), snapshot)
          }
          chatOwner={user?.userId}
          currentPath={location.pathname}
          entries={commandEntries}
          localeCode={localeCode}
          onClose={() => setCommandOpen(false)}
          onNavigateChat={(path) => navigate(path)}
          open={commandOpen}
          recentPaths={userRecentPaths}
        />
        <Modal
          className="soha-palette-modal"
          footer={null}
          open={paletteOpen}
          onCancel={() => setPaletteOpen(false)}
          style={viewportModalStyle}
          styles={operationModalStyles}
          title={paletteTitle}
          width={440}
          destroyOnHidden
        >
          {palettePanelContent}
        </Modal>
      </RealtimeSessionDockProvider>
    </GlobalAIAssistantProvider>
  )
}
