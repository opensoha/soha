import { ReadFeedback, useInlineApiError } from '@/components/request-feedback'
import { PodDetailEvents } from './pod-detail-events'
import { PodContainerSquare, PodDetailOverview } from './pod-detail-overview'
import { PodResourceCell } from './pod-resource-cell'
import { PodDetailStorage } from './pod-detail-storage'
import { PodContainerDetails } from './pod-container-details'
import './pod-detail.css'
import { StatusTag } from '@/components/status-tag'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useAIPageContext } from '@/features/copilot'
import { buildRelatedResourcePath } from '@/features/platform/workloads-model'
import '@/features/platform/workloads/styles.css'
import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { formatRelativeTime } from '@/utils/time'
import { WorkloadDetailHeader } from '../shared/workload-detail-header'
import { WorkloadRefresh, useWorkloadRefresh } from '../shared/workload-refresh'
import { useQuery } from '@tanstack/react-query'
import type { TabsProps } from 'antd'
import { Button, Card, Space, Spin, Tooltip, Typography } from 'antd'
import { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { Link as RouterLink, useParams, useSearchParams } from 'react-router-dom'
import { useWorkloadDetailScope } from '../shared/detail-scope'
import { WorkloadDetailShell } from '../shared/detail-shell'
import { useWorkloadPodSessions, WorkloadPodSessionButtons } from '../shared/pod-session-actions'
import { podQueries } from './queries'
import { usePodDetailDelete } from './use-pod-detail-delete'
import { AnimatedIcon } from '@/components/animated-icon'

const { Text } = Typography

const ResourceMetricsPanel = lazy(async () => {
  const mod = await import('./pod-detail-metrics')
  return { default: mod.PodDetailMetrics }
})

const PodDetailResources = lazy(async () => {
  const mod = await import('./pod-detail-resources')
  return { default: mod.PodDetailResources }
})

export function PodDetailPage() {
  const { localeCode } = useI18n()
  const permissionSnapshotQuery = usePermissionSnapshot()
  const permissionSnapshot = permissionSnapshotQuery.data?.data
  const params = useParams()
  const [searchParams, setSearchParams] = useSearchParams()
  const podName = params.podName as string
  const { clusterId, namespace: detailNamespace } = useWorkloadDetailScope()
  const sessions = useWorkloadPodSessions(clusterId)
  const requestedTab =
    searchParams.get('tab') === 'relationships'
      ? 'related-resources'
      : searchParams.get('tab') || 'overview'
  const activeTabKey = [
    'overview',
    'events',
    'metrics',
    'volumes',
    'related-resources',
    'yaml',
  ].includes(requestedTab)
    ? requestedTab
    : 'overview'
  const parsedRange = Number(searchParams.get('range') || 60)
  const metricsRangeMinutes = [15, 60, 360, 1440].includes(parsedRange) ? parsedRange : 60
  const [expanded, setExpanded] = useState<string[]>([])
  function setActiveTabKey(key: string) {
    setSearchParams((previous) => {
      const next = new URLSearchParams(previous)
      next.set('tab', key)
      return next
    })
  }
  function openContainerTab(key: string, name: string) {
    setSearchParams((previous) => {
      const next = new URLSearchParams(previous)
      next.set('container', name)
      next.set('tab', key)
      return next
    })
  }
  function setMetricsRangeMinutes(value: number) {
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous)
        next.set('range', String(value))
        return next
      },
      { replace: true },
    )
  }
  const detailScope = { clusterId, namespace: detailNamespace }
  const detailRefresh = useWorkloadRefresh()
  const podDetailQuery = useQuery({
    ...podQueries.detail(detailScope, podName),
    refetchInterval: detailRefresh.interval,
    refetchIntervalInBackground: false,
  })
  const visiblePodDetailQueryData = readableQueryData(podDetailQuery)
  const podDetail =
    visiblePodDetailQueryData?.name === podName &&
    visiblePodDetailQueryData.namespace === detailNamespace
      ? visiblePodDetailQueryData
      : undefined
  const podDelete = usePodDetailDelete(podDetail, detailScope)
  const readsContainerConfiguration =
    activeTabKey === 'overview' &&
    expanded.length > 0 &&
    Boolean(visiblePodDetailQueryData) &&
    hasPermission(permissionSnapshot, 'platform.pods.view')
  const containerConfigurationOptions = podQueries.containerConfiguration(detailScope, podName)
  const containerConfigurationQuery = useQuery({
    ...containerConfigurationOptions,
    enabled: Boolean(containerConfigurationOptions.enabled) && readsContainerConfiguration,
    refetchInterval: readsContainerConfiguration ? detailRefresh.interval : false,
    refetchIntervalInBackground: false,
  })
  const containerConfiguration = containerConfigurationQuery.isEnabled
    ? readableQueryData(containerConfigurationQuery)
    : undefined
  const readsMetrics = activeTabKey === 'overview' || activeTabKey === 'metrics'
  const podMetricsQueryOptions = podQueries.metrics(detailScope, podName, metricsRangeMinutes)
  const podMetricsQuery = useQuery({
    ...podMetricsQueryOptions,
    enabled: Boolean(podMetricsQueryOptions.enabled) && readsMetrics,
  })
  const visiblePodMetricsQueryData =
    Boolean(podMetricsQueryOptions.enabled) && readsMetrics
      ? readableQueryData(podMetricsQuery)
      : undefined
  const podEventsQueryOptions = podQueries.events(detailScope, podName)
  const podEventsQuery = useQuery({
    ...podEventsQueryOptions,
    enabled: Boolean(podEventsQueryOptions.enabled) && activeTabKey === 'events',
  })
  const visiblePodEventsQueryData =
    Boolean(podEventsQueryOptions.enabled) && activeTabKey === 'events'
      ? readableQueryData(podEventsQuery)
      : undefined
  useInlineApiError(
    activeTabKey === 'metrics'
      ? podMetricsQuery.error
      : activeTabKey === 'events'
        ? podEventsQuery.error
        : null,
  )

  const containers = podDetail?.containers ?? []
  const requestedContainer = searchParams.get('container')
  const selectedContainer =
    containers.find((item) => item.name === requestedContainer) ??
    containers.find((item) => item.role !== 'init') ??
    containers[0]
  const identity = JSON.stringify([clusterId, detailNamespace, podName, podDetail?.uid])
  useEffect(() => {
    setExpanded([])
  }, [identity])
  useAIPageContext({
    sourceWorkbench: 'platform',
    sourceTitle: `Pod ${podName}`,
    entityKind: 'kubernetes.pod',
    entityName: podName,
    clusterId: clusterId ?? undefined,
    namespace: detailNamespace ?? undefined,
    pod: podName,
    node: podDetail?.nodeName,
    timeRangeMinutes: metricsRangeMinutes,
    pinnedData: {
      phase: podDetail?.phase,
      containers: podDetail?.containers?.length,
      readyContainers: podDetail?.containers?.filter((item) => item.ready).length,
      restarts: podDetail?.containers?.reduce((sum, item) => sum + (item.restartCount || 0), 0),
      activeTab: activeTabKey,
      container: selectedContainer?.name,
    },
    promptHint:
      localeCode === 'zh_CN'
        ? `排查 Pod ${podName} 的状态、容器、事件、日志、指标和节点相关问题。`
        : `Investigate status, containers, events, logs, metrics, and node issues for Pod ${podName}.`,
  })
  const podTimelineEvents = visiblePodEventsQueryData ?? []
  const podVolumes = podDetail?.volumes ?? []
  const podRelatedResources = podDetail?.relatedResources ?? []
  const containerSummary = useMemo(() => {
    const containers = podDetail?.containers ?? []
    return {
      total: containers.length,
      ready: containers.filter((item) => item.ready).length,
      restarts: containers.reduce((sum, item) => sum + (item.restartCount || 0), 0),
    }
  }, [podDetail])

  const nodeLink =
    podDetail?.nodeName &&
    !['-', '—'].includes(podDetail.nodeName) &&
    hasPermission(permissionSnapshot, 'platform.nodes.view') ? (
      <RouterLink
        to={`/cluster-resources/nodes/${encodeURIComponent(podDetail.nodeName)}?clusterId=${encodeURIComponent(clusterId || '')}`}
      >
        {podDetail.nodeName}
      </RouterLink>
    ) : (
      podDetail?.nodeName || '—'
    )
  const namespaceLink = hasPermission(permissionSnapshot, 'platform.namespaces.view') ? (
    <RouterLink
      to={`/cluster-resources/namespaces?clusterId=${encodeURIComponent(clusterId || '')}&namespace=${encodeURIComponent(detailNamespace || '')}`}
    >
      {podDetail?.namespace || detailNamespace}
    </RouterLink>
  ) : (
    podDetail?.namespace || detailNamespace || '—'
  )
  const owner = podRelatedResources.find((item) =>
    [
      'Deployment',
      'StatefulSet',
      'DaemonSet',
      'Job',
      'CronJob',
      'ReplicaSet',
      'ReplicationController',
    ].includes(item.kind),
  )
  const ownerPath = owner ? buildRelatedResourcePath(owner, detailNamespace, clusterId) : null
  const account = podRelatedResources.find(
    (item) => item.kind === 'ServiceAccount' && item.name === podDetail?.serviceAccountName,
  )
  const accountPath = account ? buildRelatedResourcePath(account, detailNamespace, clusterId) : null
  const metricValue = (key: string) => {
    const series = visiblePodMetricsQueryData?.series?.find((item) => item.key === key)
    return series && Number.isFinite(series.latest) ? String(series.latest) : undefined
  }
  const usagePod = {
    name: podName,
    cpu: metricValue('cpu'),
    memory: metricValue('memory'),
    requests: podDetail?.requests,
    limits: podDetail?.limits,
  }
  const runtimeOverview = podDetail ? (
    <PodDetailOverview
      pod={podDetail}
      zh={localeCode === 'zh_CN'}
      expanded={expanded}
      onExpand={setExpanded}
      containerActions={(container) => (
        <WorkloadPodSessionButtons actions={sessions} pods={[podDetail]} container={container} />
      )}
      nodeLink={nodeLink}
      namespaceLink={namespaceLink}
      accountLink={
        accountPath ? (
          <RouterLink to={accountPath}>{account?.name}</RouterLink>
        ) : (
          podDetail.serviceAccountName || '—'
        )
      }
      ownerLink={
        owner ? (
          <Space orientation="vertical">
            <Text type="secondary">{owner.kind}</Text>
            {ownerPath ? <RouterLink to={ownerPath}>{owner.name}</RouterLink> : owner.name}
          </Space>
        ) : null
      }
      onEvents={() => setActiveTabKey('events')}
      containerExtra={
        readsContainerConfiguration && (
          <Tooltip title={localeCode === 'zh_CN' ? '刷新容器详情' : 'Refresh container details'}>
            <Button
              type="text"
              size="small"
              icon={<AnimatedIcon name="refresh-cw" />}
              loading={containerConfigurationQuery.isFetching}
              aria-label={localeCode === 'zh_CN' ? '刷新容器详情' : 'Refresh container details'}
              onClick={() => void containerConfigurationQuery.refetch()}
            />
          </Tooltip>
        )
      }
      containerFeedback={
        <ReadFeedback
          canRead={containerConfigurationQuery.isEnabled}
          query={containerConfigurationQuery}
          label={
            localeCode === 'zh_CN' ? '容器配置与退出记录' : 'Container configuration and state'
          }
        />
      }
      containerDetails={(item) => (
        <PodContainerDetails
          container={item}
          configuration={containerConfiguration?.containers.find(
            (container) => container.name === item.name,
          )}
          loading={containerConfigurationQuery.isPending && containerConfigurationQuery.isEnabled}
          scope={detailScope}
          volumes={podVolumes}
          zh={localeCode === 'zh_CN'}
          canViewReference={(kind) => {
            const permission = (
              {
                ConfigMap: 'platform.configuration.config-maps.view',
                Secret: 'platform.configuration.secrets.view',
                PersistentVolumeClaim: 'platform.storage.persistent-volume-claims.view',
              } as Record<string, string>
            )[kind]
            return Boolean(permission && hasPermission(permissionSnapshot, permission))
          }}
          onViewStorage={() => openContainerTab('volumes', item.name)}
        />
      )}
      metrics={
        <Card
          className="soha-detail-card soha-pod-detail-card"
          title={localeCode === 'zh_CN' ? '资源使用' : 'Resource usage'}
          extra={
            <Button type="link" size="small" onClick={() => setActiveTabKey('metrics')}>
              {localeCode === 'zh_CN' ? '查看趋势' : 'View trends'}
            </Button>
          }
        >
          <ReadFeedback
            canRead={podMetricsQuery.isEnabled}
            query={podMetricsQuery}
            label="Pod 指标"
          />
          {visiblePodMetricsQueryData?.configured === false && (
            <Text type="secondary" className="soha-pod-detail-usage-note">
              {localeCode === 'zh_CN' ? '尚未接入监控' : 'Monitoring is not configured'}
            </Text>
          )}
          <div
            className={`soha-pod-detail-usage${
              visiblePodMetricsQueryData?.configured === false &&
              usagePod.cpu === undefined &&
              usagePod.memory === undefined
                ? ' is-compact'
                : ''
            }`}
          >
            {(['cpu', 'memory'] as const).map((resource) => (
              <div key={resource}>
                <Text>
                  {resource === 'cpu' ? 'CPU' : localeCode === 'zh_CN' ? '内存' : 'Memory'}
                </Text>
                <PodResourceCell pod={usagePod} resource={resource} localeCode={localeCode} />
              </div>
            ))}
          </div>
        </Card>
      }
    />
  ) : null
  const metricsTab: NonNullable<TabsProps['items']>[number] = {
    key: 'metrics',
    label: localeCode === 'zh_CN' ? '指标' : 'Metrics',
    children:
      activeTabKey === 'metrics' ? (
        <Suspense fallback={<Spin size="large" />}>
          <ResourceMetricsPanel
            data={visiblePodMetricsQueryData}
            loading={podMetricsQuery.isLoading}
            refreshing={podMetricsQuery.isFetching}
            rangeMinutes={metricsRangeMinutes}
            onRangeChange={setMetricsRangeMinutes}
            errorMessage={
              podMetricsQuery.error instanceof Error ? podMetricsQuery.error.message : undefined
            }
            resourceRequests={podDetail?.requests}
            resourceLimits={podDetail?.limits}
            onRefresh={() => podMetricsQuery.refetch()}
          />
        </Suspense>
      ) : null,
  }

  const eventsTab: NonNullable<TabsProps['items']>[number] = {
    key: 'events',
    label: localeCode === 'zh_CN' ? '事件' : 'Events',
    children:
      activeTabKey === 'events' ? (
        <PodDetailEvents
          events={podTimelineEvents}
          observedAt={podEventsQuery.dataUpdatedAt || Date.now()}
          loading={podEventsQuery.isLoading}
          error={
            podEventsQuery.isError
              ? podEventsQuery.error instanceof Error
                ? podEventsQuery.error.message
                : String(podEventsQuery.error)
              : undefined
          }
          onRefresh={() => podEventsQuery.refetch()}
        />
      ) : null,
  }
  const volumesTab: NonNullable<TabsProps['items']>[number] = {
    key: 'volumes',
    label: localeCode === 'zh_CN' ? '存储与挂载' : 'Storage and mounts',
    children: (
      <PodDetailStorage
        volumes={podVolumes}
        namespace={detailNamespace}
        clusterId={clusterId}
        zh={localeCode === 'zh_CN'}
      />
    ),
  }

  const relatedResourcesTab: NonNullable<TabsProps['items']>[number] = {
    key: 'related-resources',
    label: localeCode === 'zh_CN' ? '关联资源' : 'Related resources',
    children: podDetail ? (
      <Suspense fallback={<Spin />}>
        <PodDetailResources
          pod={podDetail}
          scope={detailScope}
          active={activeTabKey === 'related-resources'}
        />
      </Suspense>
    ) : null,
  }
  const header = (
    <WorkloadDetailHeader
      kind="Pod"
      name={podName}
      namespace={podDetail?.namespace || detailNamespace}
      namespaceContent={namespaceLink}
      status={<StatusTag value={podDetail?.phase} />}
      backLabel={localeCode === 'zh_CN' ? '返回 Pods' : 'Back to Pods'}
      backTo={`/workloads/pods?clusterId=${encodeURIComponent(clusterId || '')}&namespace=${encodeURIComponent(detailNamespace || '')}`}
      actions={
        <>
          <WorkloadPodSessionButtons
            actions={sessions}
            pods={podDetail ? [podDetail] : []}
            container={selectedContainer}
          />
          <WorkloadRefresh
            resourceLabel="Pod"
            label={localeCode === 'zh_CN' ? '刷新' : 'Refresh'}
            settings={detailRefresh}
            queries={[
              podDetailQuery,
              ...(readsContainerConfiguration ? [containerConfigurationQuery] : []),
              ...(readsMetrics ? [podMetricsQuery] : []),
              ...(activeTabKey === 'events' ? [podEventsQuery] : []),
            ]}
            onRefresh={() => {
              void podDetailQuery.refetch()
              if (readsContainerConfiguration) void containerConfigurationQuery.refetch()
              if (readsMetrics) void podMetricsQuery.refetch()
              if (activeTabKey === 'events') void podEventsQuery.refetch()
            }}
          />
          {podDelete.button}
        </>
      }
      facts={
        <>
          <span className="soha-pod-detail-squares">
            {[...(podDetail?.containers ?? [])]
              .sort((a, b) => Number(b.role === 'init') - Number(a.role === 'init'))
              .map((item) => (
                <PodContainerSquare
                  key={item.name}
                  item={item}
                  onClick={() => {
                    setExpanded([item.name])
                    openContainerTab('overview', item.name)
                  }}
                />
              ))}
          </span>
          <span>
            {localeCode === 'zh_CN' ? '重启' : 'Restarts'} {containerSummary.restarts}
          </span>

          <span>{podDetail?.qosClass || '—'}</span>
          <Text type="secondary">{formatRelativeTime(podDetail?.createdAt)}</Text>
        </>
      }
    />
  )

  return (
    <div className={`soha-pod-detail is-tab-${activeTabKey}`}>
      {podDelete.feedback}
      {podDelete.confirmation}
      <WorkloadDetailShell
        title="Pod"
        resource="pods"
        paramKey="podName"
        header={header}
        hideMetadataOverview
        hideRelationshipsTab
        extraOverview={runtimeOverview}
        extraTabPanes={[eventsTab, metricsTab, volumesTab, relatedResourcesTab]}
        activeTabKey={activeTabKey}
        onTabChange={setActiveTabKey}
      />
    </div>
  )
}
