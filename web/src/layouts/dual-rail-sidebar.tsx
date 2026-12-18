import { useQuery } from '@tanstack/react-query'
import { Tooltip } from 'antd'
import type { CSSProperties, PointerEvent as ReactPointerEvent, ReactNode } from 'react'
import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { AnimatedIcon } from '@/components/animated-icon'
import { clusterQueries } from '@/features/platform/clusters/queries'
import {
  isComputeWorkbenchMenuGroup,
  normalizeComputeWorkbenchNav,
} from '@/features/compute/navigation'
import { buildPlatformWorkbenchMenu } from '@/features/platform/navigation'
import { providerPortalQueries } from '@/features/provider-portal'
import { resolveMenuIcon } from '@/features/system/menu-icons'
import { resolveMenuSectionLabel } from '@/features/system/menu-schema'
import {
  canAccessRoute,
  filterSidebarNavByWorkbench,
  filterSidebarNavByWorkspace,
  findFirstAccessiblePathForWorkbench,
  getRouteMeta,
  type WorkbenchId,
} from '@/routes/meta'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import type { PermissionSnapshot, RuntimeMenuNode } from '@/types'
import { clusterHealthTone, K8sClusterHub } from './k8s-cluster-hub'
import {
  SHELL_K8S_NAV_DEFAULT_WIDTH,
  SHELL_K8S_NAV_MAX_WIDTH,
  SHELL_K8S_NAV_MIN_WIDTH,
} from './shell-layout'
import {
  canAccessShortcut,
  PORTAL_WORKBENCH_SHORTCUTS,
  SPACE_WORKBENCH_SHORTCUTS,
  type WorkbenchShortcutSpec,
} from './workbench-shortcuts'

export interface DualRailWorkbenchItem {
  key: WorkbenchId | 'account'
  label: string
  description?: string
  icon: ReactNode
}

export interface UnifiedNavLeaf {
  id: string
  label: string
  title?: string
  icon: ReactNode
  path: string
  count?: number
}

export interface UnifiedNavGroup {
  id: string
  title: string
  items: UnifiedNavLeaf[]
}

export interface UnifiedWorkbenchMenuModel {
  directItems: UnifiedNavLeaf[]
  groups: UnifiedNavGroup[]
  bottomItems?: UnifiedNavLeaf[]
}

function resolvePortalTagIcon(tag: string) {
  const normalized = tag.toLowerCase()
  if (normalized.includes('ai') || normalized.includes('模型')) return <AnimatedIcon name="bot" />
  if (normalized.includes('云原生') || normalized.includes('运维') || normalized.includes('prod')) {
    return <AnimatedIcon name="cluster" />
  }
  if (normalized.includes('研发') || normalized.includes('协同') || normalized.includes('build')) {
    return <AnimatedIcon name="git-branch" />
  }
  if (normalized.includes('监控') || normalized.includes('数据'))
    return <AnimatedIcon name="activity" />
  if (normalized.includes('安全') || normalized.includes('治理')) {
    return <AnimatedIcon name="shield" />
  }
  return <AnimatedIcon name="tags" />
}

function collectNodeLeaves(
  nodes: RuntimeMenuNode[] | undefined,
  resolveNodeLabel: (node: RuntimeMenuNode) => string,
  pathSuffix = '',
): UnifiedNavLeaf[] {
  if (!nodes?.length) return []
  const leaves: UnifiedNavLeaf[] = []
  for (const node of nodes) {
    if (node.children?.length) {
      leaves.push(...collectNodeLeaves(node.children, resolveNodeLabel, pathSuffix))
    } else if (node.route) {
      const basePath = node.route.redirectTo ?? node.route.path
      leaves.push({
        id: node.id,
        label: resolveNodeLabel(node),
        icon: resolveMenuIcon(node.iconKey),
        path: `${basePath}${pathSuffix}`,
      })
    }
  }
  return leaves
}

export function buildUnifiedWorkbenchMenu({
  workbenchKey,
  fullSidebarNav,
  localeCode,
  resolveNodeLabel,
  aiSearchSuffix = '',
  accountLeaves = [],
}: {
  workbenchKey: WorkbenchId | 'account'
  fullSidebarNav: RuntimeMenuNode[]
  localeCode: 'zh_CN' | 'en_US'
  resolveNodeLabel: (node: RuntimeMenuNode) => string
  aiSearchSuffix?: string
  accountLeaves?: UnifiedNavLeaf[]
}): UnifiedWorkbenchMenuModel {
  if (workbenchKey === 'account') {
    return { directItems: accountLeaves, groups: [] }
  }

  const wsNav =
    workbenchKey === 'delivery'
      ? filterSidebarNavByWorkspace(fullSidebarNav, 'application')
      : workbenchKey === 'settings' || workbenchKey === 'home'
        ? filterSidebarNavByWorkspace(fullSidebarNav, 'system')
        : workbenchKey === 'security'
          ? [
              ...filterSidebarNavByWorkspace(fullSidebarNav, 'resource'),
              ...filterSidebarNavByWorkspace(fullSidebarNav, 'system'),
            ]
          : filterSidebarNavByWorkspace(fullSidebarNav, 'resource')
  const rawWbNav = filterSidebarNavByWorkbench(wsNav, workbenchKey)
  if (workbenchKey === 'platform') {
    return buildPlatformWorkbenchMenu(rawWbNav, localeCode, resolveNodeLabel)
  }
  const wbNav = workbenchKey === 'compute' ? normalizeComputeWorkbenchNav(rawWbNav) : rawWbNav
  const suffix = workbenchKey === 'ai' ? aiSearchSuffix : ''

  const directItems: UnifiedNavLeaf[] = []
  const groups: UnifiedNavGroup[] = []
  const sectionMap = new Map<string, UnifiedNavGroup>()

  for (const node of wbNav) {
    if (node.children?.length || isComputeWorkbenchMenuGroup(node.id)) {
      const items = collectNodeLeaves(node.children, resolveNodeLabel, suffix)
      if (items.length > 0) {
        groups.push({
          id: `tree-${node.id}`,
          title: resolveNodeLabel(node),
          items,
        })
      }
      continue
    }

    if (!node.route) continue
    const basePath = node.route.redirectTo ?? node.route.path
    const leaf: UnifiedNavLeaf = {
      id: node.id,
      label: resolveNodeLabel(node),
      icon: resolveMenuIcon(node.iconKey),
      path: `${basePath}${suffix}`,
    }

    const sectionKey = String(node.section || '').trim()
    if (!sectionKey) {
      directItems.push(leaf)
      continue
    }

    let group = sectionMap.get(sectionKey)
    if (!group) {
      group = {
        id: `sec-${sectionKey}`,
        title: resolveMenuSectionLabel(sectionKey, localeCode),
        items: [],
      }
      sectionMap.set(sectionKey, group)
      groups.push(group)
    }
    group.items.push(leaf)
  }

  const bottomItems: UnifiedNavLeaf[] = []
  if (workbenchKey === 'settings') {
    const alreadyHasAbout =
      directItems.some((item) => item.path === '/about' || item.id === 'settings-about') ||
      groups.some((group) =>
        group.items.some((item) => item.path === '/about' || item.id === 'settings-about'),
      )
    if (!alreadyHasAbout) {
      bottomItems.push({
        id: 'settings-about',
        label: localeCode === 'en_US' ? 'About' : '关于',
        icon: resolveMenuIcon('info'),
        path: '/about',
      })
    }
  }

  return {
    directItems,
    groups,
    ...(bottomItems.length > 0 ? { bottomItems } : {}),
  }
}

function isLeafSelected(
  leaf: UnifiedNavLeaf,
  selectedIds: Set<string>,
  currentPathname: string,
  currentSearch = '',
) {
  if (
    leaf.id === 'portal-all' ||
    leaf.id === 'portal-favorites' ||
    leaf.id.startsWith('portal-tag:')
  ) {
    if (currentPathname !== '/portal' && currentPathname !== '/portal/') {
      return leaf.id === 'portal-all' && currentPathname.startsWith('/portal/applications/')
    }
    const params = new URLSearchParams(currentSearch)
    const activeGroup = params.get('group')
    const activeTag = params.get('tag')?.trim()
    if (leaf.id === 'portal-all') return !activeGroup && !activeTag
    if (leaf.id === 'portal-favorites') return activeGroup === 'favorites'
    return activeTag === leaf.id.slice('portal-tag:'.length)
  }

  if (selectedIds.has(leaf.id)) return true
  const cleanLeafPath = leaf.path.split('?')[0]
  if (cleanLeafPath === '/') return currentPathname === '/'
  return currentPathname === cleanLeafPath || currentPathname.startsWith(`${cleanLeafPath}/`)
}

export function DualRailGroupedMenu({
  model,
  selectedIds,
  currentPathname,
  currentSearch = '',
  onNavigate,
  compact = false,
  forceExpandAll = false,
}: {
  model: UnifiedWorkbenchMenuModel
  selectedIds: Set<string>
  currentPathname: string
  currentSearch?: string
  onNavigate: (path: string) => void
  compact?: boolean
  forceExpandAll?: boolean
}) {
  const totalGroupedItems = useMemo(
    () => model.groups.reduce((sum, g) => sum + g.items.length, 0),
    [model.groups],
  )
  const [manualToggles, setManualToggles] = useState<Record<string, boolean>>({})

  const isGroupExpanded = (group: UnifiedNavGroup, index: number) => {
    if (forceExpandAll) {
      return true
    }
    if (group.id in manualToggles) {
      return manualToggles[group.id]
    }
    const containsActive = group.items.some((item) =>
      isLeafSelected(item, selectedIds, currentPathname, currentSearch),
    )
    if (containsActive) return true
    if (totalGroupedItems > 14 && index >= 2) return false
    return true
  }

  return (
    <nav className={`soha-rail-grouped-nav${compact ? ' is-compact' : ''}`}>
      {model.directItems.length > 0 ? (
        <div className="soha-rail-grouped-nav__direct">
          {model.directItems.map((item) => {
            const active = isLeafSelected(item, selectedIds, currentPathname, currentSearch)
            return (
              <button
                key={item.id}
                type="button"
                title={item.title ?? item.label}
                aria-current={
                  active && (item.id.startsWith('portal-') || item.id.startsWith('space-'))
                    ? 'page'
                    : undefined
                }
                className={`soha-rail-nav-item soha-icon-trigger${active ? ' is-active' : ''}`}
                onClick={() => onNavigate(item.path)}
              >
                <span className="soha-rail-nav-item__icon">{item.icon}</span>
                <span className="soha-rail-nav-item__label">{item.label}</span>
                {item.count !== undefined ? (
                  <span className="soha-rail-nav-item__badge">{item.count}</span>
                ) : null}
              </button>
            )
          })}
        </div>
      ) : null}

      {model.groups.map((group, idx) => {
        const expanded = isGroupExpanded(group, idx)
        const hasActiveChild = group.items.some((item) =>
          isLeafSelected(item, selectedIds, currentPathname, currentSearch),
        )
        return (
          <div
            key={group.id}
            className={`soha-rail-group${expanded ? ' is-open' : ' is-folded'}${
              hasActiveChild ? ' has-active' : ''
            }`}
          >
            <button
              type="button"
              aria-expanded={expanded}
              className="soha-rail-group__header"
              onClick={() =>
                setManualToggles((prev) => ({
                  ...prev,
                  [group.id]: !expanded,
                }))
              }
            >
              <AnimatedIcon name="chevron-right" className="soha-rail-group__chevron" />
              <span className="soha-rail-group__title">{group.title}</span>
              <span className="soha-rail-group__count">{group.items.length}</span>
            </button>

            {expanded ? (
              <div className="soha-rail-group__list">
                {group.items.map((item) => {
                  const active = isLeafSelected(item, selectedIds, currentPathname, currentSearch)
                  return (
                    <button
                      key={item.id}
                      type="button"
                      title={item.title ?? item.label}
                      className={`soha-rail-nav-item soha-icon-trigger${active ? ' is-active' : ''}`}
                      onClick={() => onNavigate(item.path)}
                    >
                      <span className="soha-rail-nav-item__icon">{item.icon}</span>
                      <span className="soha-rail-nav-item__label">{item.label}</span>
                      {item.count !== undefined ? (
                        <span className="soha-rail-nav-item__badge">{item.count}</span>
                      ) : null}
                    </button>
                  )
                })}
              </div>
            ) : null}
          </div>
        )
      })}

      {model.bottomItems?.length ? (
        <div className="soha-rail-grouped-nav__bottom">
          {model.bottomItems.map((item) => {
            const active = isLeafSelected(item, selectedIds, currentPathname, currentSearch)
            return (
              <button
                key={item.id}
                type="button"
                title={item.title ?? item.label}
                className={`soha-rail-nav-item soha-icon-trigger${active ? ' is-active' : ''}`}
                onClick={() => onNavigate(item.path)}
              >
                <span className="soha-rail-nav-item__icon">{item.icon}</span>
                <span className="soha-rail-nav-item__label">{item.label}</span>
              </button>
            )
          })}
        </div>
      ) : null}
    </nav>
  )
}

function DualRailNarrowIconMenu({
  model,
  selectedIds,
  currentPathname,
  currentSearch = '',
  onNavigate,
}: {
  model: UnifiedWorkbenchMenuModel
  selectedIds: Set<string>
  currentPathname: string
  currentSearch?: string
  onNavigate: (path: string) => void
}) {
  return (
    <nav className="soha-rail-narrow-nav">
      {model.directItems.map((item) => {
        const active = isLeafSelected(item, selectedIds, currentPathname, currentSearch)
        return (
          <Tooltip key={item.id} placement="right" title={item.label}>
            <button
              type="button"
              aria-label={item.label}
              aria-current={active ? 'page' : undefined}
              className={`soha-rail-narrow-btn soha-icon-trigger${active ? ' is-active' : ''}`}
              onClick={() => onNavigate(item.path)}
            >
              {item.icon}
            </button>
          </Tooltip>
        )
      })}

      {model.groups.map((group, groupIdx) => {
        const showDivider = model.directItems.length > 0 || groupIdx > 0
        return (
          <div key={group.id} className="soha-rail-narrow-group" data-group-title={group.title}>
            {showDivider ? <div className="soha-rail-narrow-divider" title={group.title} /> : null}
            {group.items.map((item) => {
              const active = isLeafSelected(item, selectedIds, currentPathname, currentSearch)
              const tip = `${group.title} · ${item.label}`
              return (
                <Tooltip key={item.id} placement="right" title={tip}>
                  <button
                    type="button"
                    aria-label={tip}
                    aria-current={active ? 'page' : undefined}
                    className={`soha-rail-narrow-btn soha-icon-trigger${active ? ' is-active' : ''}`}
                    onClick={() => onNavigate(item.path)}
                  >
                    {item.icon}
                  </button>
                </Tooltip>
              )
            })}
          </div>
        )
      })}

      {model.bottomItems?.length ? (
        <div className="soha-rail-narrow-group" data-rail-section="bottom">
          {model.directItems.length > 0 || model.groups.length > 0 ? (
            <div className="soha-rail-narrow-divider" />
          ) : null}
          {model.bottomItems.map((item) => {
            const active = isLeafSelected(item, selectedIds, currentPathname, currentSearch)
            return (
              <Tooltip key={item.id} placement="right" title={item.label}>
                <button
                  type="button"
                  aria-label={item.label}
                  aria-current={active ? 'page' : undefined}
                  className={`soha-rail-narrow-btn soha-icon-trigger${active ? ' is-active' : ''}`}
                  onClick={() => onNavigate(item.path)}
                >
                  {item.icon}
                </button>
              </Tooltip>
            )
          })}
        </div>
      ) : null}
    </nav>
  )
}

export function DualRailSidebar({
  railPinned = true,
  railPeekOpen = false,
  railPeekLocked = false,
  subnavHidden = false,
  k8sMultiPane = false,
  k8sNavVisible = true,
  k8sNavDocked = true,
  k8sNavOpen = false,
  k8sNavWidth = SHELL_K8S_NAV_DEFAULT_WIDTH,
  k8sNavMaxWidth = SHELL_K8S_NAV_MAX_WIDTH,
  k8sNavOverlayLeft = 72,
  k8sHubFooterTools,
  k8sClusterSwitchReturnPath,
  showK8sComparison = false,
  routeOwnsClusterSearch = false,
  workbenches,
  activeWorkbenchKey,
  activeWorkbenchLabel,
  fullSidebarNav,
  accountLeaves,
  selectedKeys,
  currentPathname,
  currentSearch = '',
  aiSearchSuffix,
  localeCode,
  snapshot,
  portalInboxCount,
  logoUrl,
  brandTitle,
  homePath,
  userPod,
  railUtils,
  subnavHeader,
  onRailPeekChange,
  onK8sNavOpenChange,
  onK8sNavWidthChange,
  onK8sNavWidthCommit,
  onK8sNavWidthReset,
  onOpenCommand,
  onNavigate,
  resolveNodeLabel,
}: {
  railPinned?: boolean
  railPeekOpen?: boolean
  railPeekLocked?: boolean
  subnavHidden?: boolean
  k8sMultiPane?: boolean
  k8sNavVisible?: boolean
  k8sNavDocked?: boolean
  k8sNavOpen?: boolean
  k8sNavWidth?: number
  k8sNavMaxWidth?: number
  k8sNavOverlayLeft?: number
  k8sHubFooterTools?: ReactNode
  k8sClusterSwitchReturnPath?: string
  showK8sComparison?: boolean
  routeOwnsClusterSearch?: boolean
  workbenches: DualRailWorkbenchItem[]
  activeWorkbenchKey: WorkbenchId | 'account' | null
  activeWorkbenchLabel: string
  fullSidebarNav: RuntimeMenuNode[]
  accountLeaves: UnifiedNavLeaf[]
  selectedKeys: string[]
  currentPathname: string
  currentSearch?: string
  aiSearchSuffix: string
  localeCode: 'zh_CN' | 'en_US'
  snapshot: PermissionSnapshot | undefined
  portalInboxCount?: number
  logoUrl?: string
  brandTitle: string
  homePath: string
  userPod?: ReactNode
  railUtils?: ReactNode
  subnavHeader?: ReactNode
  onRailPeekChange?: (open: boolean) => void
  onK8sNavOpenChange?: (open: boolean) => void
  onK8sNavWidthChange?: (width: number) => void
  onK8sNavWidthCommit?: (width: number) => void
  onK8sNavWidthReset?: () => void
  onOpenCommand: () => void
  onNavigate: (path: string) => void
  resolveNodeLabel: (node: RuntimeMenuNode) => string
}) {
  const [k8sNavResizing, setK8sNavResizing] = useState(false)
  const resizeCleanupRef = useRef<(() => void) | null>(null)
  const effectiveK8sNavMaxWidth = Math.max(
    SHELL_K8S_NAV_MIN_WIDTH,
    Math.min(SHELL_K8S_NAV_MAX_WIDTH, Math.floor(k8sNavMaxWidth)),
  )
  const clampResizedWidth = useCallback(
    (width: number) =>
      Math.max(SHELL_K8S_NAV_MIN_WIDTH, Math.min(effectiveK8sNavMaxWidth, Math.round(width))),
    [effectiveK8sNavMaxWidth],
  )
  useEffect(() => () => resizeCleanupRef.current?.(), [])

  const startK8sNavResize = useCallback(
    (event: ReactPointerEvent<HTMLDivElement>) => {
      if (event.button !== 0) return
      event.preventDefault()
      event.stopPropagation()
      resizeCleanupRef.current?.()
      const startX = event.clientX
      const startWidth = k8sNavWidth
      let latestWidth = clampResizedWidth(startWidth)
      setK8sNavResizing(true)
      if (typeof document !== 'undefined') {
        document.body.classList.add('soha-is-resizing-k8s-nav')
      }
      const cleanup = () => {
        window.removeEventListener('pointermove', onPointerMove)
        window.removeEventListener('pointerup', onPointerUp)
        window.removeEventListener('pointercancel', onPointerUp)
        if (typeof document !== 'undefined') {
          document.body.classList.remove('soha-is-resizing-k8s-nav')
        }
        setK8sNavResizing(false)
        resizeCleanupRef.current = null
      }
      const onPointerMove = (moveEvent: PointerEvent) => {
        latestWidth = clampResizedWidth(startWidth + (moveEvent.clientX - startX))
        onK8sNavWidthChange?.(latestWidth)
      }
      const onPointerUp = () => {
        cleanup()
        onK8sNavWidthCommit?.(latestWidth)
      }
      resizeCleanupRef.current = cleanup
      window.addEventListener('pointermove', onPointerMove)
      window.addEventListener('pointerup', onPointerUp)
      window.addEventListener('pointercancel', onPointerUp)
    },
    [clampResizedWidth, k8sNavWidth, onK8sNavWidthChange, onK8sNavWidthCommit],
  )

  const k8sClustersQuery = useQuery(clusterQueries.list(k8sMultiPane))
  const activeClusterId = usePlatformScopeStore((state) => state.clusterId)
  const activeCluster = useMemo(
    () => (k8sClustersQuery.data ?? []).find((cluster) => cluster.id === activeClusterId) ?? null,
    [activeClusterId, k8sClustersQuery.data],
  )
  const closeTimerRef = useRef<number | null>(null)

  const clearCloseTimer = useCallback(() => {
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current)
      closeTimerRef.current = null
    }
  }, [])

  useEffect(() => clearCloseTimer, [clearCloseTimer])

  const openPeek = useCallback(() => {
    clearCloseTimer()
    onRailPeekChange?.(true)
  }, [clearCloseTimer, onRailPeekChange])

  const scheduleClosePeek = useCallback(
    (delay = 220) => {
      clearCloseTimer()
      closeTimerRef.current = window.setTimeout(() => {
        closeTimerRef.current = null
        if (railPeekLocked) return
        if (
          typeof document !== 'undefined' &&
          document.querySelector(
            '.ant-dropdown:not(.ant-dropdown-hidden), .ant-popover:not(.ant-popover-hidden)',
          )
        ) {
          return
        }
        onRailPeekChange?.(false)
      }, delay)
    },
    [clearCloseTimer, onRailPeekChange, railPeekLocked],
  )
  const selectedIds = useMemo(() => new Set(selectedKeys), [selectedKeys])
  const portalBootstrapQuery = useQuery({
    ...providerPortalQueries.bootstrap(),
    enabled: activeWorkbenchKey === 'home',
  })
  const portalApps = portalBootstrapQuery.data?.applications

  const renderShortcutIcon = (icon: WorkbenchShortcutSpec['sidebarIcon']): ReactNode => {
    switch (icon) {
      case 'environment':
        return <AnimatedIcon name="map-pin" />
      case 'hdd':
        return <AnimatedIcon name="server" />
      case 'cluster':
        return <AnimatedIcon name="cluster" />
      case 'robot':
        return <AnimatedIcon name="bot" />
      case 'team':
        return <AnimatedIcon name="users" />
      case 'code':
        return <AnimatedIcon name="code" />
      case 'inbox':
        return <AnimatedIcon name="inbox" />
      case 'safety':
        return <AnimatedIcon name="shield" />
      case 'laptop':
        return <AnimatedIcon name="desktop" />
      case 'user':
        return <AnimatedIcon name="user" />
      case 'sparkles':
        return <AnimatedIcon name="sparkles" />
      default:
        return <AnimatedIcon name="layout-grid" />
    }
  }

  const activeModel = useMemo<UnifiedWorkbenchMenuModel>(() => {
    if (activeWorkbenchKey === 'space') {
      return {
        directItems: SPACE_WORKBENCH_SHORTCUTS.filter((item) =>
          canAccessShortcut(item, snapshot),
        ).map((item) => ({
          id: item.id,
          label: localeCode === 'en_US' ? item.labelEn : item.labelZh,
          icon: renderShortcutIcon(item.sidebarIcon),
          path: item.path,
        })),
        groups: [],
      }
    }

    if (activeWorkbenchKey === 'home') {
      const apps = portalApps ?? []
      const favCount = apps.filter((app) => app.favorite).length
      const tags = Array.from(new Set(apps.flatMap((app) => app.tags?.filter(Boolean) ?? [])))
      const shortcutItems = PORTAL_WORKBENCH_SHORTCUTS.filter((item) => {
        if (item.requireInboxAvailable && portalInboxCount === undefined) {
          return false
        }
        return canAccessShortcut(item, snapshot)
      }).map<UnifiedNavLeaf>((item) => ({
        id: item.id,
        label: localeCode === 'en_US' ? item.labelEn : item.labelZh,
        icon: renderShortcutIcon(item.sidebarIcon),
        path: item.path,
        count: item.id === 'portal-inbox' ? portalInboxCount || undefined : undefined,
      }))
      const topShortcuts = shortcutItems.filter((item) =>
        ['portal-colleague-works', 'portal-my-apps', 'portal-inbox'].includes(item.id),
      )
      const accountShortcuts = shortcutItems.filter(
        (item) => !['portal-colleague-works', 'portal-my-apps', 'portal-inbox'].includes(item.id),
      )
      return {
        directItems: [
          {
            id: 'portal-all',
            label: localeCode === 'en_US' ? 'Enterprise Apps' : '企业应用',
            icon: <AnimatedIcon name="layout-grid" />,
            path: '/portal',
            count: apps.length,
          },
          ...topShortcuts,
          {
            id: 'portal-favorites',
            label: localeCode === 'en_US' ? 'Favorites' : '收藏',
            icon: <AnimatedIcon name="star" />,
            path: '/portal?group=favorites',
            count: favCount,
          },
          ...accountShortcuts,
        ],
        groups:
          tags.length > 0
            ? [
                {
                  id: 'portal-app-groups',
                  title: localeCode === 'en_US' ? 'Application groups' : '应用分组',
                  items: tags.map((tag) => ({
                    id: `portal-tag:${tag}`,
                    label: tag,
                    icon: resolvePortalTagIcon(tag),
                    path: `/portal?tag=${encodeURIComponent(tag)}`,
                    count: apps.filter((app) => app.tags?.includes(tag)).length,
                  })),
                },
              ]
            : [],
      }
    }

    return activeWorkbenchKey
      ? buildUnifiedWorkbenchMenu({
          workbenchKey: activeWorkbenchKey,
          fullSidebarNav,
          localeCode,
          resolveNodeLabel,
          aiSearchSuffix,
          accountLeaves,
        })
      : { directItems: [], groups: [] }
  }, [
    accountLeaves,
    activeWorkbenchKey,
    aiSearchSuffix,
    fullSidebarNav,
    localeCode,
    portalApps,
    portalInboxCount,
    resolveNodeLabel,
    snapshot,
  ])

  const canOpenHeya = Boolean(
    snapshot &&
    Array.isArray(snapshot.permissionKeys) &&
    canAccessRoute(getRouteMeta('/heya'), snapshot),
  )
  const hasHomeWorkbench = workbenches.some((wb) => wb.key === 'home')
  const heyaButton = canOpenHeya ? (
    <Tooltip key="heya-assistant" placement="right" title="Heya">
      <button
        type="button"
        aria-label={localeCode === 'en_US' ? 'Open Heya' : '打开 Heya'}
        className="soha-dual-rail__wb-btn soha-icon-trigger"
        onClick={() => onNavigate('/heya')}
      >
        <img src="/heya-avatar.svg" width={20} height={20} alt="" />
      </button>
    </Tooltip>
  ) : null

  const isRailFloating = !railPinned && (railPeekOpen || railPeekLocked)
  const showBackdrop =
    (subnavHidden && isRailFloating) ||
    (k8sMultiPane && k8sNavVisible && !k8sNavDocked && k8sNavOpen)

  const handleNavigateLeaf = useCallback(
    (path: string) => {
      if (subnavHidden) {
        onRailPeekChange?.(false)
      }
      onNavigate(path)
    },
    [onNavigate, onRailPeekChange, subnavHidden],
  )

  const handleNavigateK8sResource = useCallback(
    (path: string) => {
      if (!k8sNavDocked) {
        onK8sNavOpenChange?.(false)
      }
      if (subnavHidden) {
        onRailPeekChange?.(false)
      }
      onNavigate(path)
    },
    [k8sNavDocked, onK8sNavOpenChange, onNavigate, onRailPeekChange, subnavHidden],
  )

  const k8sNavToggleButton =
    k8sMultiPane && k8sNavVisible && !k8sNavDocked ? (
      <Tooltip
        placement="right"
        title={
          k8sNavOpen
            ? localeCode === 'zh_CN'
              ? '收起 K8s 资源导航'
              : 'Close K8s resource navigation'
            : localeCode === 'zh_CN'
              ? '展开 K8s 资源导航'
              : 'Open K8s resource navigation'
        }
      >
        <button
          type="button"
          aria-label={localeCode === 'zh_CN' ? '资源导航' : 'Resource navigation'}
          aria-expanded={k8sNavOpen}
          aria-pressed={k8sNavOpen}
          className={`soha-rail-narrow-btn soha-icon-trigger soha-k8s-nav-toggle${
            k8sNavOpen ? ' is-active' : ''
          }`}
          onClick={() => {
            const nextOpen = !k8sNavOpen
            if (subnavHidden && nextOpen) {
              onRailPeekChange?.(false)
            }
            onK8sNavOpenChange?.(nextOpen)
          }}
        >
          <AnimatedIcon name={k8sNavOpen ? 'panel-left-close' : 'panel-left-open'} />
        </button>
      </Tooltip>
    ) : null

  return (
    <div className={`soha-dual-rail-shell is-rail-only${subnavHidden ? ' is-subnav-hidden' : ''}`}>
      {showBackdrop ? (
        <div
          className="soha-dual-rail__backdrop"
          aria-hidden="true"
          onClick={() => {
            onRailPeekChange?.(false)
            onK8sNavOpenChange?.(false)
          }}
        />
      ) : null}
      {!railPinned ? (
        <button
          type="button"
          aria-label={localeCode === 'zh_CN' ? '展开工作台轨' : 'Show workbench rail'}
          aria-expanded={isRailFloating}
          className={`soha-dual-rail__left-edge-tab${isRailFloating ? ' is-hidden' : ''}`}
          title={
            subnavHidden
              ? localeCode === 'zh_CN'
                ? '点击或按 ⌘B 展开导航双轨'
                : 'Click or press ⌘B for navigation'
              : localeCode === 'zh_CN'
                ? '悬停或按 ⌘B 切换工作台'
                : 'Hover or press ⌘B to switch workbench'
          }
          onMouseEnter={!subnavHidden ? openPeek : undefined}
          onFocus={!subnavHidden ? openPeek : undefined}
          onClick={() => {
            if (subnavHidden) {
              onK8sNavOpenChange?.(false)
              onRailPeekChange?.(!isRailFloating)
              return
            }
            openPeek()
          }}
        >
          <span className="soha-dual-rail__left-edge-pill" aria-hidden="true" />
        </button>
      ) : null}
      <div
        aria-hidden={!railPinned && !isRailFloating ? true : undefined}
        className={`soha-dual-rail__left-col${!railPinned ? ' is-unpinned' : ''}${
          isRailFloating ? ' is-floating' : ''
        }`}
        onMouseEnter={!railPinned && !subnavHidden ? openPeek : undefined}
        onMouseLeave={!railPinned && !subnavHidden ? () => scheduleClosePeek(220) : undefined}
        onFocusCapture={!railPinned && !subnavHidden ? openPeek : undefined}
      >
        <div className="soha-dual-rail__dock">
          <div className="soha-dual-rail__top">
            <Tooltip
              placement="right"
              title={localeCode === 'zh_CN' ? `${brandTitle} · 返回首页` : `${brandTitle} · Home`}
            >
              <button
                type="button"
                className="soha-dual-rail__brand"
                aria-label={localeCode === 'zh_CN' ? '返回首页' : 'Go to overview'}
                onClick={() => onNavigate(homePath)}
              >
                {logoUrl ? (
                  <img className="soha-dual-rail__logo" src={logoUrl} alt={brandTitle} />
                ) : (
                  <div className="soha-brand-mark">S</div>
                )}
              </button>
            </Tooltip>
          </div>

          <div className="soha-dual-rail__center">
            <div className="soha-dual-rail__search-slot">
              <Tooltip
                placement="right"
                title={localeCode === 'zh_CN' ? '搜索与跳转 (⌘K)' : 'Quick jump (⌘K)'}
              >
                <button
                  type="button"
                  aria-label={localeCode === 'zh_CN' ? '搜索与跳转' : 'Quick jump'}
                  className="soha-dual-rail__wb-btn is-search soha-icon-trigger"
                  onClick={onOpenCommand}
                >
                  <AnimatedIcon name="search" />
                </button>
              </Tooltip>
            </div>
            <div className="soha-dual-rail__search-sep" aria-hidden="true" />
            <div className="soha-dual-rail__wb-list">
              {!hasHomeWorkbench ? heyaButton : null}
              {workbenches.map((wb) => {
                const isActive = activeWorkbenchKey === wb.key
                return (
                  <Fragment key={wb.key}>
                    <Tooltip placement="right" title={wb.label}>
                      <button
                        type="button"
                        aria-label={wb.label}
                        className={`soha-dual-rail__wb-btn soha-icon-trigger${
                          isActive ? ' is-active' : ''
                        }`}
                        onClick={() => {
                          if (!railPinned && !subnavHidden) scheduleClosePeek(120)
                          if (wb.key === 'account') {
                            onNavigate('/portal/profile')
                            return
                          }
                          const targetPath = findFirstAccessiblePathForWorkbench(wb.key, snapshot)
                          if (targetPath) onNavigate(targetPath)
                        }}
                      >
                        {wb.icon}
                      </button>
                    </Tooltip>
                    {wb.key === 'home' ? heyaButton : null}
                  </Fragment>
                )
              })}
            </div>
          </div>

          {railUtils || userPod ? (
            <div className="soha-dual-rail__utils">
              {railUtils}
              {userPod ? <div className="soha-dual-rail__user-pod">{userPod}</div> : null}
            </div>
          ) : (
            <div className="soha-dual-rail__bottom-spacer" aria-hidden="true" />
          )}
        </div>
      </div>

      {k8sMultiPane ? (
        <>
          <K8sClusterHub
            activeWorkbenchLabel={activeWorkbenchLabel}
            ariaHidden={subnavHidden && !isRailFloating}
            className={subnavHidden && isRailFloating ? 'is-floating' : undefined}
            clusterSwitchReturnPath={k8sClusterSwitchReturnPath}
            currentPathname={currentPathname}
            footerTools={
              activeModel.bottomItems?.length ? (
                <>
                  {activeModel.bottomItems.map((item) => {
                    const active = isLeafSelected(item, selectedIds, currentPathname, currentSearch)
                    return (
                      <Tooltip key={item.id} placement="right" title={item.label}>
                        <button
                          type="button"
                          aria-label={item.label}
                          aria-current={active ? 'page' : undefined}
                          className={`soha-rail-narrow-btn soha-icon-trigger${active ? ' is-active' : ''}`}
                          onClick={() => handleNavigateK8sResource(item.path)}
                        >
                          {item.icon}
                        </button>
                      </Tooltip>
                    )
                  })}
                  {k8sHubFooterTools}
                </>
              ) : (
                k8sHubFooterTools
              )
            }
            headerTools={k8sNavToggleButton}
            localeCode={localeCode}
            routeOwnsClusterSearch={routeOwnsClusterSearch}
            showComparison={showK8sComparison}
            onNavigate={handleNavigateLeaf}
          />
          {k8sNavVisible ? (
            <aside
              className={`soha-dual-rail__k8s-nav${!k8sNavDocked ? ' is-overlay' : ''}${
                !k8sNavDocked && k8sNavOpen ? ' is-open' : ''
              }${k8sNavResizing ? ' is-resizing' : ''}`}
              style={
                {
                  '--soha-k8s-nav-width': `${k8sNavWidth}px`,
                  ...(!k8sNavDocked
                    ? { '--soha-k8s-nav-overlay-left': `${k8sNavOverlayLeft}px` }
                    : {}),
                } as CSSProperties
              }
              aria-hidden={!k8sNavDocked && !k8sNavOpen ? true : undefined}
              aria-label={
                localeCode === 'zh_CN' ? 'K8s 资源导航' : 'Kubernetes resource navigation'
              }
            >
              <div className="soha-k8s-nav__head">
                <div className="soha-k8s-nav__title-row">
                  {activeCluster ? (
                    <span
                      className={`soha-k8s-hub__dot is-inline is-${clusterHealthTone(
                        activeCluster.health?.status,
                      )}`}
                      aria-hidden="true"
                    />
                  ) : null}
                  <strong title={activeCluster?.name ?? activeWorkbenchLabel}>
                    {activeCluster?.name ?? activeWorkbenchLabel}
                  </strong>
                  {!k8sNavDocked ? (
                    <button
                      type="button"
                      className="soha-k8s-nav__close soha-icon-trigger"
                      aria-label={
                        localeCode === 'zh_CN' ? '关闭资源导航' : 'Close resource navigation'
                      }
                      onClick={() => onK8sNavOpenChange?.(false)}
                    >
                      <AnimatedIcon name="x" />
                    </button>
                  ) : null}
                </div>
              </div>
              <div className="soha-dual-rail__subbody">
                <DualRailGroupedMenu
                  compact
                  model={{ directItems: activeModel.directItems, groups: activeModel.groups }}
                  selectedIds={selectedIds}
                  currentPathname={currentPathname}
                  currentSearch={currentSearch}
                  onNavigate={handleNavigateK8sResource}
                />
              </div>
              <div
                role="separator"
                aria-orientation="vertical"
                tabIndex={0}
                aria-label={
                  localeCode === 'zh_CN'
                    ? '调整 K8s 资源导航宽度'
                    : 'Resize K8s resource navigation'
                }
                aria-valuemin={SHELL_K8S_NAV_MIN_WIDTH}
                aria-valuemax={effectiveK8sNavMaxWidth}
                aria-valuenow={k8sNavWidth}
                className="soha-k8s-nav__resize-handle"
                onPointerDown={startK8sNavResize}
                onDoubleClick={(event) => {
                  event.preventDefault()
                  onK8sNavWidthReset?.()
                }}
                onKeyDown={(event) => {
                  if (event.key === 'ArrowLeft') {
                    event.preventDefault()
                    onK8sNavWidthCommit?.(clampResizedWidth(k8sNavWidth - 8))
                  } else if (event.key === 'ArrowRight') {
                    event.preventDefault()
                    onK8sNavWidthCommit?.(clampResizedWidth(k8sNavWidth + 8))
                  } else if (event.key === 'Home') {
                    event.preventDefault()
                    onK8sNavWidthReset?.()
                  }
                }}
              />
            </aside>
          ) : null}
        </>
      ) : (
        <div
          className={`soha-dual-rail__subnav is-narrow${
            subnavHidden && isRailFloating ? ' is-floating' : ''
          }`}
          data-workbench-label={activeWorkbenchLabel}
          aria-hidden={subnavHidden && !isRailFloating ? true : undefined}
          aria-label={
            localeCode === 'zh_CN'
              ? `${activeWorkbenchLabel}收窄子菜单`
              : `${activeWorkbenchLabel} narrowed menu`
          }
        >
          {subnavHeader ? (
            <div className="soha-dual-rail__subnav-tools">
              {subnavHeader}
              <div className="soha-rail-narrow-divider" aria-hidden="true" />
            </div>
          ) : null}
          <div className="soha-dual-rail__narrow-body">
            <DualRailNarrowIconMenu
              model={activeModel}
              selectedIds={selectedIds}
              currentPathname={currentPathname}
              currentSearch={currentSearch}
              onNavigate={handleNavigateLeaf}
            />
          </div>
        </div>
      )}
    </div>
  )
}
