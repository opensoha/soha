import { useQuery } from '@tanstack/react-query'
import { Tooltip } from 'antd'
import type { ReactNode } from 'react'
import { useSearchParams } from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import { useAutoSelectPlatformCluster } from '@/components/platform-scope-toolbar'
import { clusterQueries } from '@/features/platform/clusters/queries'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'

export function clusterMonogram(name: string): string {
  const clean = name.trim()
  if (!clean) return 'K8'
  const parts = clean.split(/[-_.\s/]+/).filter(Boolean)
  if (parts.length >= 2) {
    return `${parts[0][0] ?? ''}${parts[1][0] ?? ''}`.toUpperCase()
  }
  return clean.slice(0, 2).toUpperCase()
}

export function clusterHealthTone(status?: string): 'healthy' | 'unhealthy' | 'degraded' {
  const normalized = status?.trim().toLowerCase() ?? ''
  if (
    normalized === 'healthy' ||
    normalized === 'ready' ||
    normalized === 'connected' ||
    normalized === 'running' ||
    normalized === 'active'
  ) {
    return 'healthy'
  }
  if (
    normalized === 'unhealthy' ||
    normalized === 'error' ||
    normalized === 'failed' ||
    normalized === 'disconnected' ||
    normalized === 'offline'
  ) {
    return 'unhealthy'
  }
  return 'degraded'
}

export function K8sClusterHub({
  activeWorkbenchLabel,
  className,
  clusterSwitchReturnPath,
  currentPathname,
  footerTools,
  headerTools,
  localeCode,
  routeOwnsClusterSearch = false,
  showComparison = false,
  ariaHidden,
  onMouseEnter,
  onMouseLeave,
  onNavigate,
}: {
  activeWorkbenchLabel: string
  className?: string
  clusterSwitchReturnPath?: string
  currentPathname: string
  footerTools?: ReactNode
  headerTools?: ReactNode
  localeCode: 'zh_CN' | 'en_US'
  routeOwnsClusterSearch?: boolean
  showComparison?: boolean
  ariaHidden?: boolean
  onMouseEnter?: () => void
  onMouseLeave?: () => void
  onNavigate: (path: string) => void
}) {
  const [searchParams, setSearchParams] = useSearchParams()
  const clusterId = usePlatformScopeStore((state) => state.clusterId)
  const setClusterId = usePlatformScopeStore((state) => state.setClusterId)
  const clustersQuery = useQuery(clusterQueries.list())
  const clusters = clustersQuery.data ?? []
  useAutoSelectPlatformCluster(clustersQuery.data)

  const isHubOnlyRoute =
    currentPathname === '/clusters' ||
    currentPathname.startsWith('/clusters/') ||
    currentPathname === '/resource-comparison' ||
    currentPathname.startsWith('/resource-comparison/')

  const handleSelectCluster = (nextClusterId: string) => {
    if (isHubOnlyRoute) {
      if (nextClusterId !== clusterId) {
        setClusterId(nextClusterId)
      }
      onNavigate('/')
      return
    }
    if (nextClusterId === clusterId) return
    setClusterId(nextClusterId)
    if (clusterSwitchReturnPath) {
      onNavigate(clusterSwitchReturnPath)
      return
    }
    if (
      !routeOwnsClusterSearch &&
      (searchParams.has('clusterId') ||
        searchParams.has('namespace') ||
        searchParams.has('namespaces'))
    ) {
      const next = new URLSearchParams(searchParams)
      next.set('clusterId', nextClusterId)
      next.delete('namespace')
      next.delete('namespaces')
      setSearchParams(next, { replace: true })
    }
  }

  return (
    <div
      className={`soha-dual-rail__subnav is-narrow is-k8s-hub${className ? ` ${className}` : ''}`}
      data-workbench-label={activeWorkbenchLabel}
      aria-label={localeCode === 'zh_CN' ? '集群切换轨道' : 'Cluster switcher rail'}
      aria-hidden={ariaHidden || undefined}
      onMouseEnter={onMouseEnter}
      onMouseLeave={onMouseLeave}
    >
      {headerTools ? (
        <div className="soha-dual-rail__subnav-tools">
          {headerTools}
          <div className="soha-rail-narrow-divider" aria-hidden="true" />
        </div>
      ) : null}
      <div className="soha-dual-rail__narrow-body">
        <div
          className="soha-k8s-hub__list"
          role="list"
          aria-label={localeCode === 'zh_CN' ? '集群列表' : 'Clusters'}
        >
          {clusters.map((cluster) => {
            const active = !isHubOnlyRoute && cluster.id === clusterId
            const tone = clusterHealthTone(cluster.health?.status)
            const statusText =
              cluster.health?.status || (localeCode === 'zh_CN' ? '未知' : 'Unknown')
            const metaLine = [cluster.environment, cluster.region, cluster.version]
              .filter(Boolean)
              .join(' · ')
            const tip = (
              <div className="soha-k8s-hub__tip">
                <div className="soha-k8s-hub__tip-name">{cluster.name || cluster.id}</div>
                <div className="soha-k8s-hub__tip-meta">
                  {statusText}
                  {metaLine ? ` · ${metaLine}` : ''}
                </div>
              </div>
            )
            return (
              <Tooltip key={cluster.id} placement="right" title={tip}>
                <button
                  type="button"
                  role="listitem"
                  aria-label={
                    localeCode === 'zh_CN'
                      ? `切换集群 ${cluster.name || cluster.id}`
                      : `Switch cluster ${cluster.name || cluster.id}`
                  }
                  aria-pressed={active}
                  className={`soha-k8s-hub__tile${active ? ' is-active' : ''}`}
                  onClick={() => handleSelectCluster(cluster.id)}
                >
                  <span className="soha-k8s-hub__mono">
                    {clusterMonogram(cluster.name || cluster.id)}
                  </span>
                  <span className={`soha-k8s-hub__dot is-${tone}`} aria-hidden="true" />
                </button>
              </Tooltip>
            )
          })}
        </div>

        {clusters.length > 0 ? <div className="soha-rail-narrow-divider" /> : null}

        <div className="soha-rail-narrow-group">
          <Tooltip
            placement="right"
            title={localeCode === 'zh_CN' ? '集群管理' : 'Cluster Management'}
          >
            <button
              type="button"
              aria-label={localeCode === 'zh_CN' ? '集群管理' : 'Cluster Management'}
              aria-current={
                currentPathname === '/clusters' || currentPathname.startsWith('/clusters/')
                  ? 'page'
                  : undefined
              }
              className={`soha-rail-narrow-btn soha-icon-trigger${
                currentPathname === '/clusters' || currentPathname.startsWith('/clusters/')
                  ? ' is-active'
                  : ''
              }`}
              onClick={() => onNavigate('/clusters')}
            >
              <AnimatedIcon name="globe" />
            </button>
          </Tooltip>
          {showComparison ? (
            <Tooltip
              placement="right"
              title={localeCode === 'zh_CN' ? '差异对比' : 'Resource Comparison'}
            >
              <button
                type="button"
                aria-label={localeCode === 'zh_CN' ? '差异对比' : 'Resource Comparison'}
                aria-current={
                  currentPathname === '/resource-comparison' ||
                  currentPathname.startsWith('/resource-comparison/')
                    ? 'page'
                    : undefined
                }
                className={`soha-rail-narrow-btn soha-icon-trigger${
                  currentPathname === '/resource-comparison' ||
                  currentPathname.startsWith('/resource-comparison/')
                    ? ' is-active'
                    : ''
                }`}
                onClick={() => onNavigate('/resource-comparison')}
              >
                <AnimatedIcon name="diff" />
              </button>
            </Tooltip>
          ) : null}
        </div>
      </div>

      {footerTools ? (
        <div className="soha-dual-rail__subnav-tools is-bottom">
          <div className="soha-rail-narrow-divider" aria-hidden="true" />
          {footerTools}
        </div>
      ) : null}
    </div>
  )
}
