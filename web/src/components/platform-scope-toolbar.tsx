import { useEffect, useMemo, useState } from 'react'
import { Popover, Select, Space, Tag, Tooltip, Typography } from 'antd'
import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import { clusterQueries } from '@/features/platform/clusters/queries'
import { namespaceQueries } from '@/features/platform/cluster-resources/queries'
import { toClusterScope } from '@/features/platform/cluster-resources/scope'
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import type { RouteMeta } from '@/types'

const { Text } = Typography

export type ScopeMode = NonNullable<RouteMeta['scopeMode']>

interface PlatformScopeToolbarProps {
  className?: string
  clusterWidth?: number
  embedded?: boolean
  namespaceWidth?: number
  showLabel?: boolean
}

interface GlobalScopeBarProps {
  className?: string
  scopeMode?: ScopeMode
}

interface PlatformScopeTriggerProps {
  className?: string
  compact?: boolean
  scopeMode?: ScopeMode
  syncClusterSearch?: boolean
}

interface ScopeSummaryProps {
  className?: string
  scopeMode?: ScopeMode
}

interface ResourceWorkspaceScopeBarProps {
  className?: string
  scopeMode?: ScopeMode
  sticky?: boolean
}

export function useAutoSelectPlatformCluster(clusters: Array<{ id: string }> | undefined) {
  const clusterId = usePlatformScopeStore((state) => state.clusterId)
  const setClusterId = usePlatformScopeStore((state) => state.setClusterId)

  useEffect(() => {
    if (!clusters) return
    if (clusterId && clusters.some((cluster) => cluster.id === clusterId)) {
      return
    }
    if (clusters.length >= 1) {
      setClusterId(clusters[0].id)
      return
    }
    if (clusterId) {
      setClusterId(null)
    }
  }, [clusterId, clusters, setClusterId])
}

function usePlatformScopeData() {
  const { t } = useI18n()
  const { clusterId, namespace, setClusterId, setNamespace } = usePlatformScopeStore()

  const clustersQuery = useQuery(clusterQueries.list())

  const namespacesQuery = useQuery(namespaceQueries.list(toClusterScope(clusterId)))

  useAutoSelectPlatformCluster(clustersQuery.data)

  useEffect(() => {
    if (!namespacesQuery.data || !clusterId || namespace == null || namespace === '') return
    const namespaces = namespacesQuery.data
    if (namespaces.some((item) => item.name === namespace)) return
    setNamespace(null)
  }, [clusterId, namespace, namespacesQuery.data, setNamespace])

  const clusters = clustersQuery.data ?? []
  const namespaces = namespacesQuery.data ?? []
  const currentCluster = useMemo(
    () => clusters.find((item) => item.id === clusterId) ?? null,
    [clusterId, clusters],
  )

  const scopeLabels = useMemo(
    () => ({
      cluster: currentCluster?.name || t('platformScope.clusterPlaceholder', 'Select cluster'),
      namespace:
        namespace && namespace !== ''
          ? namespace
          : t('platformScope.allNamespaces', 'All namespaces'),
    }),
    [currentCluster?.name, namespace, t],
  )

  return {
    clusterId,
    namespace,
    setClusterId,
    setNamespace,
    clusters,
    clustersLoading: clustersQuery.isLoading,
    namespaces,
    namespacesLoading: namespacesQuery.isLoading,
    currentCluster,
    scopeLabels,
  }
}

function isEditableScopeMode(scopeMode: ScopeMode) {
  return scopeMode === 'cluster' || scopeMode === 'namespace'
}

export function PlatformScopeTrigger({
  className,
  compact = false,
  scopeMode = 'hidden',
  syncClusterSearch = true,
}: PlatformScopeTriggerProps = {}) {
  const { t } = useI18n()
  const [searchParams, setSearchParams] = useSearchParams()
  const {
    clusterId,
    namespace,
    setClusterId,
    setNamespace,
    clusters,
    clustersLoading,
    namespaces,
    namespacesLoading,
    scopeLabels,
  } = usePlatformScopeData()

  const [scopePopoverOpen, setScopePopoverOpen] = useState(false)
  const [scopeTooltipOpen, setScopeTooltipOpen] = useState(false)

  if (!isEditableScopeMode(scopeMode)) {
    return null
  }

  const showNamespaceSelector = scopeMode === 'namespace'

  const scopeInline = (
    <div
      className={[
        'soha-platform-scope-inline',
        showNamespaceSelector ? 'has-namespace' : 'is-cluster-only',
        className,
      ]
        .filter(Boolean)
        .join(' ')}
      role="group"
      aria-label={t('platformScope.scope', 'Resource Scope')}
    >
      {showNamespaceSelector ? (
        <Select
          aria-label={t('platformScope.namespacePlaceholder', 'Select namespace')}
          className="soha-platform-compact-field soha-platform-scope-select is-namespace"
          disabled={!clusterId}
          loading={namespacesLoading}
          options={[
            { value: '', label: t('platformScope.allNamespaces', 'All namespaces') },
            ...namespaces.map((item) => ({
              value: item.name,
              label: item.name,
            })),
          ]}
          placeholder={t('platformScope.namespacePlaceholder', 'Select namespace')}
          popupMatchSelectWidth={220}
          prefix={<AnimatedIcon name="layers" />}
          showSearch={{ optionFilterProp: 'label' }}
          size="small"
          value={namespace ?? ''}
          variant="filled"
          onChange={(value) => {
            setNamespace(typeof value === 'string' ? value : null)
            if (compact) setScopePopoverOpen(false)
          }}
        />
      ) : null}

      <Select
        aria-label={t('platformScope.clusterPlaceholder', 'Select cluster')}
        className="soha-platform-compact-field soha-platform-scope-select is-cluster"
        loading={clustersLoading}
        options={clusters.map((cluster) => ({
          value: cluster.id,
          label: cluster.name,
        }))}
        placeholder={t('platformScope.clusterPlaceholder', 'Select cluster')}
        popupMatchSelectWidth={200}
        prefix={<AnimatedIcon name="cluster" />}
        showSearch={{ optionFilterProp: 'label' }}
        size="small"
        value={clusterId ?? undefined}
        variant="filled"
        onChange={(value) => {
          if (value === clusterId) return
          setClusterId(value)
          if (
            syncClusterSearch &&
            (searchParams.has('clusterId') || searchParams.has('namespace'))
          ) {
            const next = new URLSearchParams(searchParams)
            next.set('clusterId', value)
            next.delete('namespace')
            setSearchParams(next, { replace: true })
          }
          if (compact && !showNamespaceSelector) setScopePopoverOpen(false)
        }}
      />
    </div>
  )

  if (compact) {
    const scopeSummary = showNamespaceSelector
      ? `${scopeLabels.cluster} · ${scopeLabels.namespace}`
      : scopeLabels.cluster
    return (
      <Popover
        open={scopePopoverOpen}
        onOpenChange={(nextOpen) => {
          setScopePopoverOpen(nextOpen)
          if (nextOpen) setScopeTooltipOpen(false)
        }}
        placement="rightTop"
        trigger="click"
        content={<div className="soha-platform-scope-popover">{scopeInline}</div>}
      >
        <Tooltip
          open={scopeTooltipOpen && !scopePopoverOpen}
          onOpenChange={(nextOpen) => setScopeTooltipOpen(scopePopoverOpen ? false : nextOpen)}
          mouseLeaveDelay={0}
          placement="right"
          title={scopeSummary}
        >
          <button
            type="button"
            aria-label={t('platformScope.scope', 'Resource Scope')}
            className="soha-rail-narrow-btn soha-icon-trigger soha-platform-scope-compact-btn"
          >
            <AnimatedIcon name="cluster" />
          </button>
        </Tooltip>
      </Popover>
    )
  }

  return scopeInline
}

export function PlatformScopeToolbar({
  className,
  clusterWidth = 220,
  embedded = false,
  namespaceWidth = 220,
  showLabel = true,
}: PlatformScopeToolbarProps = {}) {
  const { t } = useI18n()
  const { clusterId, namespace, setClusterId, setNamespace, clusters, namespaces } =
    usePlatformScopeData()

  return (
    <div
      className={['soha-scopebar', embedded ? 'is-embedded' : '', className]
        .filter(Boolean)
        .join(' ')}
    >
      {showLabel ? (
        <Text strong style={{ fontSize: 12 }}>
          {t('platformScope.scope', 'Resource Scope')}
        </Text>
      ) : null}
      <Select
        className="soha-platform-compact-field"
        size="small"
        placeholder={t('platformScope.clusterPlaceholder', 'Select cluster')}
        value={clusterId ?? undefined}
        onChange={(value) => setClusterId(typeof value === 'string' ? value : null)}
        style={{ width: clusterWidth }}
        options={clusters.map((cluster) => ({
          value: cluster.id,
          label: cluster.name,
        }))}
        allowClear
      />
      <Select
        className="soha-platform-compact-field"
        size="small"
        placeholder={t('platformScope.namespacePlaceholder', 'Select namespace')}
        value={namespace ?? undefined}
        onChange={(value) => setNamespace(typeof value === 'string' ? value : null)}
        style={{ width: namespaceWidth }}
        options={[
          { value: '', label: t('platformScope.allNamespaces', 'All namespaces') },
          ...namespaces.map((item) => ({
            value: item.name,
            label: item.name,
          })),
        ]}
        disabled={!clusterId}
        allowClear
      />
    </div>
  )
}

export function ScopeSummary({ className, scopeMode = 'passive' }: ScopeSummaryProps = {}) {
  const { t } = useI18n()
  const { scopeLabels } = usePlatformScopeData()

  if (scopeMode === 'hidden') {
    return null
  }

  return (
    <Space size={[6, 6]} wrap className={className}>
      {scopeMode === 'namespace' ? (
        <Tag className="soha-scope-summary-tag">{`${t('common.namespace', 'Namespace')} ${scopeLabels.namespace}`}</Tag>
      ) : null}
      <Tag className="soha-scope-summary-tag">{`${t('common.cluster', 'Cluster')} ${scopeLabels.cluster}`}</Tag>
    </Space>
  )
}

export function ResourceWorkspaceScopeBar({
  className,
  scopeMode = 'hidden',
  sticky = true,
}: ResourceWorkspaceScopeBarProps = {}) {
  const { t } = useI18n()
  const { clusterId, namespace, setClusterId, setNamespace, clusters, namespaces, scopeLabels } =
    usePlatformScopeData()

  if (scopeMode === 'hidden') {
    return null
  }

  const showNamespaceSelector = scopeMode === 'namespace'
  const showClusterSelector = scopeMode === 'cluster' || scopeMode === 'namespace'

  return (
    <div
      className={['soha-page-context-bar', sticky ? 'is-sticky' : '', className]
        .filter(Boolean)
        .join(' ')}
    >
      <div className="soha-page-context-bar__header">
        <Text strong className="soha-page-context-bar__title">
          {t('platformScope.scope', 'Resource Scope')}
        </Text>
        <Text type="secondary" className="soha-page-context-bar__subtitle">
          {scopeMode === 'namespace'
            ? t(
                'platformScope.namespaceHint',
                'Use namespace and cluster as the current resource context',
              )
            : showClusterSelector
              ? t('platformScope.clusterHint', 'Use cluster as the current resource context')
              : t(
                  'platformScope.summaryHint',
                  'Current page uses the selected resource context as a read-only summary',
                )}
        </Text>
      </div>

      {showClusterSelector ? (
        <div className="soha-page-context-bar__controls">
          {showNamespaceSelector ? (
            <Select
              className="soha-platform-compact-field"
              size="small"
              placeholder={t('platformScope.namespacePlaceholder', 'Select namespace')}
              value={namespace ?? undefined}
              onChange={(value) => setNamespace(typeof value === 'string' ? value : null)}
              style={{ width: 220 }}
              options={[
                { value: '', label: t('platformScope.allNamespaces', 'All namespaces') },
                ...namespaces.map((item) => ({
                  value: item.name,
                  label: item.name,
                })),
              ]}
              disabled={!clusterId}
              allowClear
            />
          ) : null}
          <Select
            className="soha-platform-compact-field"
            size="small"
            placeholder={t('platformScope.clusterPlaceholder', 'Select cluster')}
            value={clusterId ?? undefined}
            onChange={(value) => setClusterId(typeof value === 'string' ? value : null)}
            style={{ width: 220 }}
            options={clusters.map((cluster) => ({
              value: cluster.id,
              label: cluster.name,
            }))}
            allowClear
          />
        </div>
      ) : (
        <div className="soha-page-context-bar__summary">
          <Tag className="soha-scope-summary-tag">{`${t('common.cluster', 'Cluster')} ${scopeLabels.cluster}`}</Tag>
          <Tag className="soha-scope-summary-tag">{`${t('common.namespace', 'Namespace')} ${scopeLabels.namespace}`}</Tag>
        </div>
      )}
    </div>
  )
}

export function GlobalScopeBar({ className, scopeMode = 'hidden' }: GlobalScopeBarProps = {}) {
  return <PlatformScopeTrigger className={className} scopeMode={scopeMode} />
}
