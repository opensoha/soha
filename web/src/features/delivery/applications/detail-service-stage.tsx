import { lazy, Suspense, useState } from 'react'
import { App, Button, Dropdown, Popconfirm, Space, Tabs, Tooltip, Typography } from 'antd'
import {
  ArrowLeftOutlined,
  ArrowRightOutlined,
  DeleteOutlined,
  DeploymentUnitOutlined,
  DownOutlined,
  MoreOutlined,
  PlayCircleOutlined,
} from '@ant-design/icons'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { ManagementRefreshButton, ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { hasPermission } from '@/features/auth'
import { buildClusterScopedPath } from '@/features/platform'
import { isApiError } from '@/services/api-error'
import { TemplateUpdateEntry } from '../template-updates/entry'
import { DELIVERY_ACTIVE_STATUSES } from '../delivery-status'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import { deliveryKeys } from '../keys'
import type { ApplicationEnvironment, ApplicationServiceComponent, ReleaseTarget } from '../types'
import { ServiceReferenceEntry } from './service-reference-drawer'
import { serviceReferenceApi } from './service-reference-api'
import { ManifestDeploymentState } from './manifest-deployment-state'
import { WorkloadProgress } from './delivery-progress'
import { ServiceWorkflowCard } from './service-cards'
import { applicationWorkspacePath } from './workspace-navigation'
import { serviceKindLabel } from './service-workspace-model'
import { ServiceDirectoryFeedback } from './service-overview-panel'
import { ServiceSlotBadge, type ApplicationWorkspaceDetailProps } from './workspace-shell'
import type { ManifestLaunch } from './detail-delivery-stage'
import { ServiceReadinessBar, ServiceTestsPanel } from './service-readiness-bar'

const ImportedSourceBrowser = lazy(async () => {
  const module = await import('./imported-source-browser')
  return { default: module.ImportedSourceBrowser }
})
const ServiceResourceModal = lazy(async () => {
  const module = await import('./service-resource-modal')
  return { default: module.ServiceResourceModal }
})
const ServiceRuntimeActions = lazy(async () => {
  const module = await import('../runtime/service-pod-workspace')
  return { default: module.ServiceRuntimeActions }
})
const ServicePodWorkspace = lazy(async () => {
  const module = await import('../runtime/service-pod-workspace')
  return { default: module.ServicePodWorkspace }
})

const ObservedManifestInventoryWorkbench = lazy(async () => {
  const module = await import('../manifests/observed-inventory-workbench')
  return { default: module.ObservedManifestInventoryWorkbench }
})
const ReferencedPodSessions = lazy(async () => {
  const module = await import('./referenced-pod-sessions')
  return { default: module.ReferencedPodSessions }
})
const ComposeServicePanel = lazy(async () => {
  const module = await import('./compose-service-panel')
  return { default: module.ComposeServicePanel }
})
const AppChannelServicePanel = lazy(async () => {
  const module = await import('./app-channel-service-panel')
  return { default: module.AppChannelServicePanel }
})
const VMServicePanel = lazy(async () => {
  const module = await import('./vm-service-panel')
  return { default: module.VMServicePanel }
})

const { Text } = Typography
function isWritableLocalTarget(target: ReleaseTarget) {
  return (
    target.enabled &&
    target.executorKind !== 'observe_only' &&
    target.metadata?.ownershipMode !== 'observe_only'
  )
}

export function ApplicationServiceStage({
  applicationId,
  application,
  workspace,
  focusedSlot,
  refreshEnvironmentReferences,
  activeTab,
  setActiveTab,
  openServiceModal,
  openBindingEdit,
  onManifestLaunch,
}: Pick<
  ApplicationWorkspaceDetailProps,
  'applicationId' | 'application' | 'workspace' | 'focusedSlot' | 'refreshEnvironmentReferences'
> & {
  activeTab: 'services' | 'delivery'
  setActiveTab: (tab: string, environmentId?: string) => void
  openServiceModal: (service: ApplicationServiceComponent) => void
  openBindingEdit: (binding: ApplicationEnvironment) => void
  onManifestLaunch: (request: ManifestLaunch) => void
}) {
  const {
    permissionSnapshotQuery,
    environmentQuery,
    activeNavigation,
    serviceData,
    activeEnvironment,
    activeEnvironmentId,
    activeRuntimeBinding,
    activeBindingQuery,
    environments,
    runtimeQuery,
    runtimeSummary,
    runtimePending,
    requestedWorkload,
    focusedServiceId,
    focusedService,
    serviceTab,
    selectedWorkloads,
    canReadPodSummary,
    metricRoot,
    verifiedService,
    projectPods,
    servicePodsQuery,
    currentServiceCard,
    selectionValue,
    nestedServices,
    serviceStatus,
    setFocusedService,
    selectService,
  } = workspace

  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [observedPodCount, setObservedPodCount] = useState<{
    scope: string
    count?: number
    ready?: number
    restarts?: number
  }>()
  const serviceWorkflowTab =
    activeTab === 'services' && Boolean(focusedServiceId) && serviceTab === 'build'
  const permissionSnapshot = readableQueryData(permissionSnapshotQuery)?.data
  const canViewWorkflows = hasPermission(permissionSnapshot, 'delivery.workflows.view')
  const canReadServiceWorkflowTemplate =
    serviceWorkflowTab &&
    canViewWorkflows &&
    hasPermission(permissionSnapshot, 'delivery.releases.view')

  const detailQuery = useQuery(
    deliveryQueries.applications.detail(applicationId, canReadServiceWorkflowTemplate),
  )
  const configuredServiceQuery = useQuery(
    deliveryQueries.applications.service(
      applicationId,
      focusedService?.id ?? '',
      serviceTab === 'configuration',
    ),
  )
  const configuredService = configuredServiceQuery.isEnabled
    ? readableQueryData(configuredServiceQuery)
    : undefined

  const repositoriesQuery = useQuery(
    deliveryQueries.repositories.list(
      { applicationId },
      serviceTab === 'configuration' && Boolean(focusedServiceId),
    ),
  )
  const repositories = readableQueryData(repositoriesQuery) ?? []
  const bindings = detailQuery.isEnabled ? (readableQueryData(detailQuery)?.bindings ?? []) : []
  const runtimeForbidden = workspace.observationStatus === 'forbidden'
  const canUpdateService = hasPermission(permissionSnapshot, 'delivery.application-services.update')
  const canDeleteService = hasPermission(permissionSnapshot, 'delivery.application-services.delete')
  const canUpdateApplicationEnvironment = hasPermission(
    permissionSnapshot,
    'delivery.application-environments.update',
  )
  const canViewBuilds = hasPermission(permissionSnapshot, 'delivery.applications.view')
  const canTriggerRelease =
    !runtimeForbidden && hasPermission(permissionSnapshot, 'delivery.releases.trigger')
  const workflowReadsEnabled = Boolean(
    application && activeEnvironmentId && canViewWorkflows && serviceWorkflowTab,
  )
  const serviceWorkflowsQuery = useQuery({
    ...deliveryQueries.workflows.list(
      { applicationId, applicationEnvironmentId: activeEnvironmentId, limit: 200 },
      { enabled: workflowReadsEnabled },
    ),
    placeholderData: undefined,
    refetchInterval: ({ state }) =>
      state.status === 'success' &&
      state.data?.some((run) => DELIVERY_ACTIVE_STATUSES.has(run.status))
        ? 5_000
        : false,
    retry: false,
    refetchIntervalInBackground: false,
  })
  const scopedWorkflows = workflowReadsEnabled
    ? readableQueryData(serviceWorkflowsQuery)
    : undefined
  const workflowHistoryRestricted = !canViewWorkflows || queryAccessDenied(serviceWorkflowsQuery)
  const productionIds = environments
    .filter((item) => item.isProduction)
    .map((item) => item.environmentId)
  const deleteServiceOptions = deliveryMutations.applications.deleteService(queryClient)
  const deleteServiceMutation = useMutation({
    ...deleteServiceOptions,
    onSuccess: (result, variables, onMutateResult, context) => {
      void deleteServiceOptions.onSuccess?.(result, variables, onMutateResult, context)
      message.success('服务组件已删除')
    },
    onError: (err: Error) => message.error(err.message),
  })
  const focusedReference = focusedSlot?.kind === 'reference' ? focusedSlot.reference : undefined
  const sourceQuery = useQuery({
    queryKey: deliveryKeys.focusedServiceReference(
      activeEnvironmentId,
      focusedServiceId,
      focusedReference?.id,
      focusedReference?.revision,
    ),
    queryFn: () => serviceReferenceApi.active(activeEnvironmentId, focusedServiceId),
    enabled: activeTab === 'services' && Boolean(focusedReference),
    gcTime: 0,
    retry: false,
  })
  const checkedSource = readableQueryData(sourceQuery)
  const source =
    checkedSource &&
    focusedReference &&
    checkedSource.id === focusedReference.id &&
    checkedSource.revision === focusedReference.revision &&
    checkedSource.preview.applicationId === applicationId &&
    checkedSource.preview.serviceId === focusedServiceId &&
    checkedSource.preview.consumer.applicationEnvironmentId === activeEnvironmentId
      ? checkedSource
      : undefined
  const refreshCurrentEnvironment = () => {
    if (runtimeQuery.isEnabled) void runtimeQuery.refetch()
    refreshEnvironmentReferences?.()
    if (sourceQuery.isEnabled) void sourceQuery.refetch()
    if (servicePodsQuery.isEnabled) void servicePodsQuery.refetch()
    if (detailQuery.isEnabled) void detailQuery.refetch()
    if (workflowReadsEnabled) void serviceWorkflowsQuery.refetch()
    if (activeBindingQuery.isEnabled) void activeBindingQuery.refetch()
  }
  const focusedRepository = repositories.find(
    (repository) => repository.id === configuredService?.repositoryId,
  )
  const helmNestedServices = focusedService ? nestedServices.get(focusedService.id) : undefined
  const manifestTargets = (activeEnvironment?.targets ?? []).filter(
    (target) =>
      focusedService &&
      target.enabled &&
      target.executorKind === 'manifest_ssa' &&
      (target.serviceId || target.metadata?.serviceId) === focusedService.id,
  )
  const focusedServiceTargets = (
    activeRuntimeBinding?.targets ??
    activeEnvironment?.targets ??
    []
  ).filter(
    (target) =>
      Boolean(focusedService) &&
      target.enabled &&
      (target.serviceId || target.metadata?.serviceId) === focusedService?.id,
  )
  const isComposeService = focusedServiceTargets.some(
    (target) => target.executorKind === 'docker_compose',
  )
  const artifactPublishTargets = focusedServiceTargets.filter(
    (target) => target.executorKind === 'artifact_publish',
  )
  const isArtifactPublishService = !isComposeService && artifactPublishTargets.length > 0
  const isVMService =
    !isComposeService &&
    !isArtifactPublishService &&
    focusedServiceTargets.some((target) => target.executorKind === 'vm_package')
  const canViewDockerRuntime = hasPermission(permissionSnapshot, 'docker.projects.view')
  const canViewVMs = hasPermission(permissionSnapshot, 'virtualization.vms.view')
  const selectedManifestDeployments = (activeEnvironment?.manifestDeployments ?? []).filter(
    (deployment) => manifestTargets.some((target) => target.configRef === deployment.bindingId),
  )
  const selectedPodWorkloads = selectedWorkloads.filter(
    (item) =>
      item.workloadKind === 'Deployment' &&
      (!item.sourceStatus || ['linked', 'changed'].includes(item.sourceStatus)),
  )
  const selectedNativeImports = selectedWorkloads.some(
    (workload) =>
      workload.sourceStatus &&
      (workload.workloadKind === 'CustomResource' ||
        (activeRuntimeBinding?.targets ?? activeEnvironment?.targets ?? []).some(
          (target) =>
            target.id === workload.targetId && target.metadata?.importSource === 'kubernetes',
        )),
  )
  const openServiceTab = (nextTab: string) => {
    const next = new URLSearchParams(searchParams)
    next.set('tab', 'services')
    next.set('serviceTab', nextTab)
    if (focusedService) next.set('serviceId', focusedService.id)
    next.delete('pod')
    next.delete('podUid')
    next.delete('podCluster')
    next.delete('podNamespace')
    next.delete('tool')
    next.delete('container')
    if (activeEnvironmentId) next.set('applicationEnvironmentId', activeEnvironmentId)
    setSearchParams(next)
  }
  const serviceWorkflowBinding = bindings.find(
    (binding) => binding.applicationEnvironmentId === activeEnvironmentId,
  )
  const workflowReadState = serviceWorkflowsQuery.isError
    ? 'error'
    : workflowReadsEnabled && serviceWorkflowsQuery.isLoading
      ? 'loading'
      : 'ready'
  const openServiceWorkflow = (serviceId: string) => {
    const path = applicationWorkspacePath(
      application.id,
      'delivery',
      activeEnvironmentId,
      serviceId,
    )
    navigate(path)
  }
  const openWorkflowStage = (runId: string, stageKey: string) =>
    navigate(`/workflows/${encodeURIComponent(runId)}?${new URLSearchParams({ stage: stageKey })}`)
  const selectedStatus = serviceStatus(selectedWorkloads, focusedService?.id)
  const serviceName =
    currentServiceCard?.name || focusedService?.name || selectedWorkloads[0]?.workloadName
  const sourceRoots = selectedWorkloads.filter((workload) =>
    ['CustomResource', 'HelmRelease'].includes(workload.workloadKind),
  )
  const runtimeRoot =
    sourceRoots.length === 1
      ? sourceRoots[0]
      : selectedWorkloads.length === 1
        ? selectedWorkloads[0]
        : undefined
  const runtimeTab = ['runtime', 'resources', 'related-resources'].includes(serviceTab)
  const recordsTab = ['records', 'events', 'releases', 'status'].includes(serviceTab)
  const testsTab = serviceTab === 'tests'
  const normalizedServiceTab = runtimeTab ? 'runtime' : recordsTab ? 'records' : serviceTab
  const podView = runtimeTab
    ? 'runtime'
    : serviceTab === 'pods' || serviceTab === 'metrics'
      ? serviceTab
      : 'summary'
  const runtimeReadable = Boolean(activeEnvironment && activeEnvironment.status !== 'unavailable')
  const podScope = JSON.stringify([
    application.id,
    activeEnvironmentId,
    selectionValue,
    verifiedService
      ? 'verified'
      : selectedPodWorkloads
          .map(({ clusterId, namespace, workloadName, applicationEnvironmentId }) => [
            clusterId,
            namespace,
            workloadName,
            applicationEnvironmentId,
          ])
          .sort(),
  ])
  const podCount =
    canReadPodSummary &&
    !runtimeForbidden &&
    (verifiedService
      ? servicePodsQuery.isSuccess && servicePodsQuery.data.status === 'available'
      : runtimeReadable && selectedPodWorkloads.length > 0) &&
    observedPodCount?.scope === podScope
      ? observedPodCount.count
      : undefined
  const hasOtherPodSources =
    !verifiedService &&
    selectedWorkloads.some(
      (workload) =>
        workload.workloadKind !== 'HelmRelease' && !selectedPodWorkloads.includes(workload),
    )
  const serviceNamespaces = [
    ...new Set(
      [
        ...selectedWorkloads.map((item) => item.namespace),
        ...(projectPods && canReadPodSummary && !runtimeForbidden && servicePodsQuery.isSuccess
          ? servicePodsQuery.data.items.map((item) => item.pod.namespace)
          : []),
      ].filter(Boolean),
    ),
  ]
  const runtimeActionUnavailable =
    selectedWorkloads.length > 0 &&
    !selectedWorkloads.some(
      (workload) =>
        workload.workloadKind === 'Deployment' && !workload.source && !workload.sourceStatus,
    )
  const runtimeActionReason = selectedWorkloads.some((workload) => workload.source)
    ? '外部来源关联：变更须经过配置来源、Plan 与发布控制权校验；不会直接修改 Helm 或 Operator 的子资源。'
    : '当前没有支持直接变更的 Deployment；请通过配置来源或对应 K8s 工作台操作。'
  const renderImportedServiceRuntime = (view: 'resources' | 'metrics') => (
    <ImportedSourceBrowser
      key={`${activeEnvironmentId}/${selectionValue}/${view === 'metrics' ? metricRoot : ''}`}
      workloads={selectedWorkloads}
      binding={activeRuntimeBinding}
      presentation="runtime"
      view={view}
      metricRoot={view === 'metrics' ? metricRoot : undefined}
      onOpenPlan={
        canTriggerRelease
          ? (targetId, revision) => handleOpenManifestRelease(targetId, revision)
          : undefined
      }
    />
  )
  const manifestReleaseTarget = (activeEnvironment?.targets ?? []).find(
    (target) =>
      isWritableLocalTarget(target) &&
      target.executorKind === 'manifest_ssa' &&
      (!focusedService || (target.serviceId || target.metadata?.serviceId) === focusedService.id),
  )
  const canOpenManifestRelease = canTriggerRelease && Boolean(manifestReleaseTarget)

  const handleOpenManifestRelease = (targetId = manifestReleaseTarget?.id, revision?: number) => {
    if (!canTriggerRelease || !targetId || !activeEnvironmentId) return
    onManifestLaunch({ bindingId: activeEnvironmentId, targetId, revision })
  }
  const handleOpenWorkflowRelease = () =>
    focusedService
      ? openServiceWorkflow(focusedService.id)
      : setActiveTab('delivery', activeEnvironmentId)

  return (
    <>
      <ServiceDirectoryFeedback workspace={workspace} />
      {!requestedWorkload && serviceData && focusedServiceId && !focusedService ? (
        <ManagementState
          compact
          bordered={false}
          kind="not-found"
          title="所选服务不存在或不可访问"
        />
      ) : currentServiceCard || focusedService || selectedWorkloads.length ? (
        <div className="soha-service-detail" data-service-tab={serviceTab}>
          <header className="soha-service-summary">
            <div className="soha-service-summary__top">
              <div className="soha-service-detail-identity">
                <div className="soha-service-detail-identity__title">
                  <Button
                    type="text"
                    size="small"
                    icon={<ArrowLeftOutlined />}
                    aria-label="返回服务总览"
                    title="返回服务总览"
                    onClick={() => selectService('all')}
                  />
                  <h1>{serviceName || '服务'}</h1>
                  {serviceName ? <Text copyable={{ text: serviceName }} /> : null}
                </div>
                <div className="soha-service-location">
                  {selectedStatus.description ? (
                    <Tooltip title={selectedStatus.description} trigger={['hover', 'focus']}>
                      <span tabIndex={0} aria-label={selectedStatus.description}>
                        <StatusTag value={selectedStatus.tone} label={selectedStatus.label} />
                      </span>
                    </Tooltip>
                  ) : (
                    <StatusTag value={selectedStatus.tone} label={selectedStatus.label} />
                  )}
                  {serviceNamespaces.length === 1 ? (
                    <MetadataTag label={serviceNamespaces[0]} tone="blue" />
                  ) : serviceNamespaces.length > 1 ? (
                    <Tooltip title={serviceNamespaces.join('、')}>
                      <span tabIndex={0}>
                        <MetadataTag label="多个命名空间" tone="blue" />
                      </span>
                    </Tooltip>
                  ) : null}
                  {currentServiceCard?.kind ? (
                    <MetadataTag label={currentServiceCard.kind} />
                  ) : null}
                  <ServiceSlotBadge slot={focusedSlot} />
                  {source ? (
                    <Button
                      size="small"
                      type="link"
                      onClick={() =>
                        setActiveTab('services', source.preview.source.applicationEnvironmentId)
                      }
                    >
                      {`引用自 ${source.preview.source.environmentKey}`}
                    </Button>
                  ) : null}
                  {focusedReference && sourceQuery.isError ? (
                    <MetadataTag
                      label={
                        isApiError(sourceQuery.error) && sourceQuery.error.status === 403
                          ? '无源访问权限'
                          : '来源待核对'
                      }
                      tone="orange"
                    />
                  ) : null}
                  <span className="soha-service-location__stat">
                    就绪{' '}
                    <strong>
                      {podCount !== undefined && !hasOtherPodSources
                        ? `${observedPodCount?.ready ?? '—'}/${podCount}`
                        : '—'}
                    </strong>
                  </span>
                  <span className="soha-service-location__stat">
                    累计重启{' '}
                    <strong>
                      {podCount !== undefined && !hasOtherPodSources
                        ? (observedPodCount?.restarts ?? '—')
                        : '—'}
                    </strong>
                  </span>
                  {activeNavigation?.isProduction ? (
                    <StatusTag value="warning" label="生产环境 PROD" />
                  ) : null}
                </div>
              </div>
              <Space size={8} className="soha-service-actions" wrap>
                <ManagementRefreshButton
                  tooltip="刷新当前环境"
                  disabled={!runtimeQuery.isEnabled}
                  loading={runtimeQuery.isFetching}
                  onClick={refreshCurrentEnvironment}
                />
                {!runtimeForbidden && runtimeActionUnavailable ? (
                  <>
                    <Tooltip title={runtimeActionReason}>
                      <span tabIndex={0} aria-label={runtimeActionReason}>
                        <Button autoInsertSpace={false} disabled>
                          扩缩容
                        </Button>
                      </span>
                    </Tooltip>
                    <Tooltip title={runtimeActionReason}>
                      <span tabIndex={0} aria-label={runtimeActionReason}>
                        <Button autoInsertSpace={false} disabled>
                          重启
                        </Button>
                      </span>
                    </Tooltip>
                  </>
                ) : selectedWorkloads.length > 0 && runtimeReadable && projectPods ? (
                  hasPermission(permissionSnapshot, 'delivery.application.update') ? (
                    <Button onClick={() => openServiceTab('runtime')}>运行操作</Button>
                  ) : null
                ) : selectedWorkloads.length > 0 && runtimeReadable ? (
                  <Suspense fallback={null}>
                    <ServiceRuntimeActions
                      key={`${activeEnvironmentId}/${selectionValue}`}
                      applicationId={application.id}
                      labelTargets={selectedWorkloads.length > 1}
                      workloads={selectedWorkloads.filter((workload) => !workload.source)}
                    />
                  </Suspense>
                ) : null}
                {!runtimeForbidden ? (
                  <Button onClick={() => openServiceTab('configuration')}>更新配置</Button>
                ) : null}
                {!runtimeForbidden &&
                (canViewWorkflows || (canViewBuilds && !canOpenManifestRelease)) ? (
                  <Space.Compact>
                    <Button
                      type="primary"
                      icon={<PlayCircleOutlined />}
                      onClick={handleOpenWorkflowRelease}
                    >
                      发布
                    </Button>
                    {canOpenManifestRelease ? (
                      <Dropdown
                        trigger={['click']}
                        menu={{
                          items: [{ key: 'manifest', label: '发布清单' }],
                          onClick: () => handleOpenManifestRelease(),
                        }}
                      >
                        <Button type="primary" icon={<DownOutlined />} aria-label="更多发布方式" />
                      </Dropdown>
                    ) : null}
                  </Space.Compact>
                ) : canOpenManifestRelease ? (
                  <Button
                    type="primary"
                    icon={<DeploymentUnitOutlined />}
                    onClick={() => handleOpenManifestRelease()}
                  >
                    发布清单
                  </Button>
                ) : null}
                <Dropdown
                  trigger={['click']}
                  menu={{
                    items: [
                      { key: 'related-resources', label: '关联资源' },
                      ...(focusedService ? [{ key: 'resources', label: '资源清单' }] : []),
                    ],
                    onClick: ({ key }) => openServiceTab(key),
                  }}
                >
                  <Button type="text" icon={<MoreOutlined />} aria-label="更多服务操作" />
                </Dropdown>
              </Space>
            </div>
            <Tabs
              className="soha-resource-tabs is-header-only"
              activeKey={normalizedServiceTab}
              onChange={openServiceTab}
              items={[
                {
                  key: 'pods',
                  label: isComposeService ? (
                    '容器'
                  ) : isArtifactPublishService ? (
                    '渠道版本'
                  ) : isVMService ? (
                    '主机实例'
                  ) : (
                    <>
                      Pods
                      {podCount !== undefined && !hasOtherPodSources ? (
                        <>
                          {' '}
                          <span className="soha-service-pod-count">{podCount}</span>
                        </>
                      ) : null}
                    </>
                  ),
                },
                { key: 'metrics', label: '指标' },
                { key: 'runtime', label: '资源关系' },
                { key: 'configuration', label: '配置' },
                { key: 'build', label: '构建' },
                { key: 'tests', label: '测试' },
                { key: 'records', label: '记录' },
              ]}
            />
          </header>
          {focusedService ? (
            <ServiceReadinessBar
              applicationId={application.id}
              applicationEnvironmentId={activeEnvironmentId}
              environmentName={activeNavigation?.environmentName || activeNavigation?.environmentKey}
              environmentCatalog={
                activeNavigation
                  ? {
                      isProduction: activeNavigation.isProduction,
                      requiresApproval: activeNavigation.requiresApproval,
                    }
                  : undefined
              }
              binding={activeRuntimeBinding}
              serviceId={focusedService.id}
              serviceName={serviceName}
              serviceTab={normalizedServiceTab}
              slotLabel={
                focusedReference
                  ? `跨环境引用`
                  : selectedWorkloads.length > 0
                    ? '本地部署'
                    : '未配置'
              }
              workloads={selectedWorkloads}
              canViewTesting={
                canViewWorkflows ||
                hasPermission(permissionSnapshot, 'delivery.release-bundles.view') ||
                hasPermission(permissionSnapshot, 'delivery.execution-tasks.view')
              }
              canRelease={!runtimeForbidden && (canTriggerRelease || canOpenManifestRelease)}
              onTriggerRelease={
                canOpenManifestRelease ? () => handleOpenManifestRelease() : handleOpenWorkflowRelease
              }
              onOpenTestsTab={() => openServiceTab('tests')}
            />
          ) : null}
          {!verifiedService &&
          !selectedNativeImports &&
          selectedWorkloads.some((workload) =>
            ['StatefulSet', 'DaemonSet'].includes(workload.workloadKind),
          ) ? (
            <section className="soha-service-workflow" aria-label="其他运行工作负载">
              <Text strong>其他运行工作负载</Text>
              <Text type="secondary">复用 K8s 工作台查看这些控制器的 Pod、配置和事件。</Text>
              <Space wrap>
                {selectedWorkloads
                  .filter((workload) =>
                    ['StatefulSet', 'DaemonSet'].includes(workload.workloadKind),
                  )
                  .map((workload) => (
                    <Link
                      key={`${workload.clusterId}/${workload.namespace}/${workload.workloadKind}/${workload.workloadName}`}
                      to={buildClusterScopedPath(
                        workload.clusterId,
                        `workloads/${workload.workloadKind === 'StatefulSet' ? 'statefulsets' : 'daemonsets'}/${encodeURIComponent(workload.workloadName)}`,
                        workload.namespace,
                      )}
                    >
                      {workload.workloadKind} / {workload.workloadName}
                    </Link>
                  ))}
              </Space>
            </section>
          ) : null}
          {serviceTab === 'configuration' ? (
            <section className="soha-service-configuration" aria-label="配置与模板">
              <div className="soha-service-section-heading">
                <h2>服务配置</h2>
                <Space wrap>
                  {configuredService && canUpdateService ? (
                    <Button onClick={() => openServiceModal(configuredService)}>
                      编辑服务配置
                    </Button>
                  ) : null}
                  {focusedService && activeEnvironmentId && canUpdateApplicationEnvironment ? (
                    <ServiceReferenceEntry
                      key={`${activeEnvironmentId}/${focusedService.id}`}
                      applicationId={application.id}
                      bindingId={activeEnvironmentId}
                      serviceId={focusedService.id}
                      serviceName={focusedService.name}
                      canEditReference={canUpdateService}
                      onConfigureLocal={openBindingEdit}
                      onOpenSource={(bindingId) => setActiveTab('services', bindingId)}
                    />
                  ) : null}
                  {configuredService?.deploymentTemplate &&
                  !configuredService.deploymentTemplate.detached ? (
                    <TemplateUpdateEntry
                      kind="deployment"
                      templateId={configuredService.deploymentTemplate.templateId}
                      applicationId={application.id}
                      serviceId={configuredService.id}
                      environmentId={activeEnvironmentId}
                    />
                  ) : null}
                  <Button onClick={() => openServiceTab('resources')}>资源清单</Button>
                </Space>
              </div>
              {configuredService ? (
                <dl className="soha-service-summary__facts">
                  <div>
                    <dt>服务 Key</dt>
                    <dd>{configuredService.key}</dd>
                  </div>
                  <div>
                    <dt>状态</dt>
                    <dd>
                      <StatusTag value={configuredService.enabled ? 'enabled' : 'disabled'} />
                    </dd>
                  </div>
                  <div>
                    <dt>类型</dt>
                    <dd>{serviceKindLabel(configuredService.serviceKind)}</dd>
                  </div>
                  <div>
                    <dt>负责人 / 团队</dt>
                    <dd>{configuredService.ownerTeam || '未设置'}</dd>
                  </div>
                  <div>
                    <dt>代码仓库</dt>
                    <dd>
                      {focusedRepository?.path ||
                        configuredService.repositoryPath ||
                        focusedRepository?.name ||
                        configuredService.repositoryId ||
                        '未关联'}
                    </dd>
                  </div>
                  <div>
                    <dt>分支</dt>
                    <dd>
                      {configuredService.defaultBranch ||
                        focusedRepository?.defaultBranch ||
                        '未配置'}
                    </dd>
                  </div>
                </dl>
              ) : null}
              <ReadFeedback query={configuredServiceQuery} label="服务配置" />
              <p>
                <Text type="secondary">
                  更新模板绑定或变量与实际部署分开；发布继续经过原
                  Plan、预检和审批。外部来源保持原控制权。
                </Text>
              </p>
              {selectedNativeImports ? (
                <Suspense fallback={<ManagementState compact kind="loading" />}>
                  <ImportedSourceBrowser
                    key={`${activeEnvironmentId}/${selectionValue}/configuration`}
                    workloads={selectedWorkloads}
                    binding={activeRuntimeBinding}
                    onOpenPlan={
                      canTriggerRelease
                        ? (targetId, revision) => handleOpenManifestRelease(targetId, revision)
                        : undefined
                    }
                  />
                </Suspense>
              ) : null}
              <div className="soha-service-configuration__danger">
                {' '}
                {focusedService && canDeleteService ? (
                  <Popconfirm
                    title={`确认删除服务组件 ${focusedService.name || focusedService.key}？`}
                    description={`${productionIds.length ? '此应用包含生产环境。' : ''}这是应用级服务配置，删除范围不限于当前环境。`}
                    okText="删除服务组件"
                    onConfirm={() => {
                      setFocusedService()
                      deleteServiceMutation.mutate({
                        applicationId: applicationId ?? '',
                        serviceId: focusedService.id,
                      })
                    }}
                  >
                    <Button danger icon={<DeleteOutlined />}>
                      删除
                    </Button>
                  </Popconfirm>
                ) : null}
              </div>
            </section>
          ) : serviceTab === 'build' ? (
            <section className="soha-service-workflow" aria-label="发布与工作流">
              <h2>当前服务交付</h2>
              {focusedService ? (
                <ServiceWorkflowCard
                  service={focusedService}
                  environmentId={activeEnvironmentId}
                  binding={{
                    ...serviceWorkflowBinding,
                    targets: serviceWorkflowBinding?.targets ?? runtimeSummary?.environment.targets,
                  }}
                  runs={workflowHistoryRestricted ? [] : scopedWorkflows}
                  workloads={selectedWorkloads}
                  canView={!workflowHistoryRestricted}
                  state={workflowReadState}
                  onSelectStage={openWorkflowStage}
                />
              ) : null}
              <Text type="secondary">
                构建来源、模板与执行记录复用现有交付工作区；配置采用不代表已发布。
              </Text>
              <Button
                type="primary"
                onClick={() =>
                  focusedService
                    ? openServiceWorkflow(focusedService.id)
                    : setActiveTab('delivery', activeEnvironmentId)
                }
              >
                进入发布与工作流
              </Button>
            </section>
          ) : testsTab ? (
            <section className="soha-service-workflow" aria-label="服务测试">
              <ServiceTestsPanel
                applicationId={application.id}
                applicationEnvironmentId={activeEnvironmentId}
                serviceId={focusedService?.id}
              />
            </section>
          ) : recordsTab ? (
            <section className="soha-service-state" aria-label="交付记录与运行状态">
              {runtimeReadable
                ? selectedManifestDeployments.map((deployment) => (
                    <ManifestDeploymentState key={deployment.id} deployment={deployment} />
                  ))
                : null}
              {runtimeReadable
                ? selectedWorkloads.map((workload) => (
                    <section
                      key={`${workload.clusterId}/${workload.namespace}/${workload.workloadName}`}
                      className="soha-service-state__workload"
                      aria-label={`${workload.workloadName} 副本状态`}
                    >
                      <div className="soha-service-state__heading">
                        <h2>副本状态</h2>
                        <Text type="secondary">
                          {workload.workloadKind} / {workload.workloadName}
                        </Text>
                      </div>
                      <WorkloadProgress workload={workload} />
                    </section>
                  ))
                : null}
            </section>
          ) : null}

          <Suspense fallback={<ManagementState compact kind="loading" title="正在加载清单关系" />}>
            {runtimeTab && runtimeReadable
              ? selectedManifestDeployments.map((deployment) => {
                  const locations = manifestTargets.filter(
                    (target) => target.configRef === deployment.bindingId,
                  )
                  const scope = locations.length === 1 ? locations[0] : undefined
                  return (
                    <ObservedManifestInventoryWorkbench
                      key={deployment.id}
                      deployment={deployment}
                      scope={scope}
                    />
                  )
                })
              : null}
          </Suspense>
          {podView !== 'summary' ||
          (!verifiedService && runtimeReadable && selectedPodWorkloads.length > 0) ? (
            <section
              className="soha-service-pods-panel"
              hidden={podView === 'summary'}
              aria-label={podView === 'metrics' ? '服务指标' : runtimeTab ? '资源关系' : 'Pods'}
            >
              {projectPods && selectedManifestDeployments.length > 0 ? (
                <Button type="link" onClick={() => openServiceTab('events')}>
                  查看状态
                </Button>
              ) : null}
              <Suspense fallback={<ManagementState compact kind="loading" />}>
                {runtimeForbidden ? (
                  <ManagementState
                    compact
                    bordered={false}
                    kind="no-permission"
                    title="无运行态查看权限"
                  />
                ) : isComposeService &&
                  focusedService &&
                  activeEnvironmentId &&
                  podView === 'pods' ? (
                  <ComposeServicePanel
                    applicationId={application.id}
                    applicationEnvironmentId={activeEnvironmentId}
                    serviceId={focusedService.id}
                    canViewDockerRuntime={canViewDockerRuntime}
                  />
                ) : isArtifactPublishService &&
                  focusedService &&
                  activeEnvironmentId &&
                  podView === 'pods' ? (
                  <AppChannelServicePanel
                    applicationId={application.id}
                    applicationEnvironmentId={activeEnvironmentId}
                    serviceId={focusedService.id}
                    targets={artifactPublishTargets}
                    canPublish={canTriggerRelease}
                    onOpenChannelHub={() => navigate('/delivery/release-bundles?view=channels')}
                  />
                ) : isVMService &&
                  focusedService &&
                  activeEnvironmentId &&
                  podView === 'pods' ? (
                  <VMServicePanel
                    applicationId={application.id}
                    applicationEnvironmentId={activeEnvironmentId}
                    serviceId={focusedService.id}
                    canViewVMs={canViewVMs}
                  />
                ) : focusedReference && podView === 'pods' ? (
                  source ? (
                    <ReferencedPodSessions
                      key={`${source.id}/${source.revision}`}
                      reference={source}
                    />
                  ) : (
                    <ManagementState
                      compact
                      bordered={false}
                      kind={
                        sourceQuery.isPending
                          ? 'loading'
                          : queryAccessDenied(sourceQuery)
                            ? 'no-permission'
                            : 'error'
                      }
                      title={
                        sourceQuery.isPending
                          ? '正在核对引用来源'
                          : queryAccessDenied(sourceQuery)
                            ? '无源访问权限'
                            : '无法核对引用来源'
                      }
                      actions={
                        sourceQuery.isPending || queryAccessDenied(sourceQuery) ? undefined : (
                          <Button onClick={() => void sourceQuery.refetch()}>
                            重试核对引用来源
                          </Button>
                        )
                      }
                    />
                  )
                ) : projectPods &&
                  activeEnvironmentId &&
                  (podView === 'pods' || podView === 'metrics') ? (
                  <ServicePodWorkspace
                    key={podScope}
                    applicationId={application.id}
                    workloads={[]}
                    view={podView}
                    projection={servicePodsQuery}
                    onOpenRelations={() => openServiceTab('runtime')}
                    podScope={podScope}
                    onPodCount={setObservedPodCount}
                  />
                ) : !runtimeReadable ? (
                  <ManagementState
                    compact
                    kind={
                      runtimePending || environmentQuery.isPending ? 'loading' : 'not-configured'
                    }
                    title={
                      runtimePending || environmentQuery.isPending
                        ? '待观测'
                        : workspace.observationStatus === 'unconfigured'
                          ? '当前环境未配置'
                          : '暂无可用运行实例'
                    }
                  />
                ) : runtimeTab &&
                  (selectedNativeImports ||
                    selectedPodWorkloads.length > 0 ||
                    helmNestedServices?.length) ? (
                  <section className="soha-service-runtime-overview" aria-label="资源关系概览">
                    <div className="soha-service-section-heading">
                      <h2>资源关系</h2>
                      {focusedService ? (
                        <Button onClick={() => openServiceTab('resources')}>资源清单</Button>
                      ) : null}
                    </div>
                    <div className="soha-service-runtime-overview__resources">
                      <div>
                        <Text type="secondary">{runtimeRoot ? '配置根' : '工作负载'}</Text>
                        <Text strong>
                          {runtimeRoot?.workloadName ?? `${selectedWorkloads.length} 个工作负载`}
                        </Text>
                        <Text type="secondary">
                          {runtimeRoot?.source?.resource.kind ??
                            runtimeRoot?.workloadKind ??
                            currentServiceCard?.kind}
                        </Text>
                      </div>
                      <ArrowRightOutlined aria-hidden="true" />
                      {verifiedService || selectedPodWorkloads.length ? (
                        <button type="button" onClick={() => openServiceTab('pods')}>
                          <Text type="secondary">运行实例</Text>
                          <Text strong>
                            {podCount !== undefined
                              ? `${podCount} 个 ${hasOtherPodSources ? 'Deployment Pod' : 'Pod'}`
                              : 'Pod 待观测'}
                          </Text>
                          <Text type="secondary">查看 Pods</Text>
                        </button>
                      ) : (
                        <div>
                          <Text type="secondary">运行实例</Text>
                          <Text strong>从资源关系详情查看</Text>
                        </div>
                      )}
                    </div>
                    <details key={podScope} className="soha-service-runtime-overview__details">
                      <summary>查看资源关系详情</summary>
                      {selectedNativeImports ? renderImportedServiceRuntime('resources') : null}
                      {helmNestedServices?.length ? (
                        <section aria-label="Helm 工作负载">
                          <Text strong>Helm 工作负载</Text>
                          <Space wrap>
                            {helmNestedServices.map((service) => (
                              <Button
                                key={service.id}
                                type="link"
                                onClick={() => setFocusedService(service.id)}
                              >
                                {service.name}
                              </Button>
                            ))}
                          </Space>
                        </section>
                      ) : null}
                      {selectedPodWorkloads.length > 0 ? (
                        <ServicePodWorkspace
                          key={podScope}
                          showRelationships={!selectedNativeImports}
                          applicationId={application.id}
                          workloads={selectedPodWorkloads}
                          view="runtime"
                          podScope={verifiedService ? undefined : podScope}
                          onPodCount={verifiedService ? undefined : setObservedPodCount}
                        />
                      ) : null}
                    </details>
                  </section>
                ) : runtimeTab &&
                  selectedManifestDeployments.length > 0 ? null : selectedPodWorkloads.length > 0 ||
                  (selectedNativeImports && podView === 'metrics') ? (
                  <>
                    {selectedNativeImports && podView === 'metrics'
                      ? renderImportedServiceRuntime('metrics')
                      : null}
                    {selectedPodWorkloads.length > 0 ? (
                      <ServicePodWorkspace
                        key={podScope}
                        applicationId={application.id}
                        workloads={selectedPodWorkloads}
                        view={podView}
                        deploymentPodsOnly={hasOtherPodSources}
                        podScope={verifiedService ? undefined : podScope}
                        onPodCount={verifiedService ? undefined : setObservedPodCount}
                      />
                    ) : null}
                  </>
                ) : selectedNativeImports && podView === 'pods' ? (
                  <ManagementState
                    compact
                    bordered={false}
                    kind="not-configured"
                    title="此资源的 Pod 关联见资源关系"
                    actions={
                      <Button onClick={() => openServiceTab('runtime')}>查看资源关系</Button>
                    }
                  />
                ) : (
                  <ManagementState
                    compact
                    bordered={false}
                    kind={focusedServiceId && !focusedService ? 'not-found' : 'not-configured'}
                    title={
                      focusedServiceId && !focusedService
                        ? '服务不存在或不可访问'
                        : selectedWorkloads.some((item) => item.sourceStatus === 'forbidden')
                          ? '无资源查看权限'
                          : selectedWorkloads.some(
                                (item) =>
                                  item.sourceStatus === 'linked' &&
                                  item.workloadKind === 'HelmRelease',
                              )
                            ? '此 Helm Release 没有可展示的原生工作负载'
                            : selectedWorkloads.some((item) => item.sourceStatus)
                              ? '运行状态读取失败'
                              : selectedWorkloads.length
                                ? '此服务的其他工作负载见上方 K8s 工作台入口'
                                : selectedManifestDeployments.length
                                  ? '当前资源清单中没有可展示的 Deployment Pods'
                                  : '当前环境尚未部署此服务'
                    }
                    description={
                      selectedManifestDeployments.length
                        ? '在“状态”查看配置应用与资源就绪状态。'
                        : '服务配置仍可查看，可进入工作流安排交付。'
                    }
                    actions={
                      selectedManifestDeployments.length ? (
                        <Button onClick={() => openServiceTab('events')}>查看状态</Button>
                      ) : (
                        <Button onClick={() => setActiveTab('delivery', activeEnvironmentId)}>
                          查看工作流
                        </Button>
                      )
                    }
                  />
                )}
              </Suspense>
            </section>
          ) : null}
          {serviceTab === 'resources' || serviceTab === 'related-resources' ? (
            <Suspense fallback={null}>
              <ServiceResourceModal
                key={`${activeEnvironmentId}/${selectionValue}/${serviceTab}`}
                applicationId={application.id}
                serviceId={focusedService?.id}
                workloads={selectedWorkloads}
                mode={serviceTab}
                onClose={() => openServiceTab('runtime')}
              />
            </Suspense>
          ) : null}
        </div>
      ) : requestedWorkload && runtimeReadable ? (
        <ManagementState
          compact
          bordered={false}
          kind="not-found"
          title="所选工作负载不存在或不可访问"
        />
      ) : null}
    </>
  )
}
