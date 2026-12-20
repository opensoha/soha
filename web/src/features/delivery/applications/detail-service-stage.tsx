import { lazy, Suspense, useState } from 'react'
import { App } from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { ManagementState } from '@/components/management-list'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { hasPermission } from '@/features/auth'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import { deliveryKeys } from '../keys'
import type { ApplicationEnvironment, ApplicationServiceComponent, ReleaseTarget } from '../types'
import { serviceReferenceApi } from './service-reference-api'
import { applicationWorkspacePath } from './workspace-navigation'
import { ServiceDirectoryFeedback } from './service-overview-panel'
import type { ApplicationWorkspaceDetailProps } from './workspace-shell'
import type { ManifestLaunch } from './detail-delivery-stage'
import { ServiceReadinessBar } from './service-readiness-bar'
import { ServiceStageHeader } from './service-stage/service-stage-header'
import { ServiceConfigurationTab } from './service-stage/service-configuration-tab'
import {
  OtherWorkloadsBanner,
  ServiceBuildTab,
  ServiceRecordsTab,
  ServiceTestsTab,
} from './service-stage/service-delivery-tabs'
import { ServiceRuntimePanel } from './service-stage/service-runtime-panel'

const ServiceResourceModal = lazy(async () => {
  const module = await import('./service-resource-modal')
  return { default: module.ServiceResourceModal }
})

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
  const canUpdateApplication = hasPermission(permissionSnapshot, 'delivery.application.update')
  const canViewBuilds = hasPermission(permissionSnapshot, 'delivery.applications.view')
  const canTriggerRelease =
    !runtimeForbidden && hasPermission(permissionSnapshot, 'delivery.releases.trigger')
  const workflowReadsEnabled = Boolean(
    application && activeEnvironmentId && canViewWorkflows && serviceWorkflowTab,
  )
  const serviceWorkflowsQuery = useQuery(
    deliveryQueries.batches.list(
      { applicationId, serviceId: focusedServiceId || undefined, limit: 50 },
      { enabled: workflowReadsEnabled },
    ),
  )
  const scopedBatches = workflowReadsEnabled
    ? readableQueryData(serviceWorkflowsQuery)
    : undefined
  const latestBatchForService = scopedBatches?.find((batch) =>
    batch.targets.some(
      (snapshot) =>
        snapshot.target.applicationEnvironmentId === activeEnvironmentId &&
        (!focusedServiceId || snapshot.target.serviceId === focusedServiceId),
    ),
  )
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
    for (const key of ['pod', 'podUid', 'podCluster', 'podNamespace', 'tool', 'container']) {
      next.delete(key)
    }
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
  const openServiceWorkflow = (serviceId: string) =>
    navigate(applicationWorkspacePath(application.id, 'delivery', activeEnvironmentId, serviceId))
  const openWorkflowStage = () => {
    if (latestBatchForService) {
      navigate(`/delivery/batches/${encodeURIComponent(latestBatchForService.id)}`)
      return
    }
    if (serviceWorkflowBinding?.latestWorkflow?.deliveryBatchId) {
      navigate(
        `/delivery/batches/${encodeURIComponent(serviceWorkflowBinding.latestWorkflow.deliveryBatchId)}`,
      )
      return
    }
    navigate(`/delivery/batches?${new URLSearchParams({ applicationId })}`)
  }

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
          <ServiceStageHeader
            applicationId={application.id}
            activeEnvironmentId={activeEnvironmentId}
            activeNavigation={activeNavigation}
            selectionValue={selectionValue}
            serviceName={serviceName}
            currentServiceCard={currentServiceCard}
            selectedStatus={selectedStatus}
            serviceNamespaces={serviceNamespaces}
            focusedSlot={focusedSlot}
            focusedReference={focusedReference}
            sourceEnvId={source?.preview.source.applicationEnvironmentId}
            sourceEnvKey={source?.preview.source.environmentKey}
            sourceQueryError={sourceQuery.error}
            podCount={podCount}
            observedReady={observedPodCount?.ready}
            observedRestarts={observedPodCount?.restarts}
            hasOtherPodSources={hasOtherPodSources}
            runtimeForbidden={runtimeForbidden}
            runtimeActionUnavailable={runtimeActionUnavailable}
            runtimeActionReason={runtimeActionReason}
            runtimeReadable={runtimeReadable}
            runtimeQueryEnabled={runtimeQuery.isEnabled}
            runtimeQueryFetching={runtimeQuery.isFetching}
            selectedWorkloads={selectedWorkloads}
            projectPods={projectPods}
            canUpdateApplication={canUpdateApplication}
            canViewWorkflows={canViewWorkflows}
            canViewBuilds={canViewBuilds}
            canOpenManifestRelease={canOpenManifestRelease}
            hasFocusedService={Boolean(focusedService)}
            isComposeService={isComposeService}
            isArtifactPublishService={isArtifactPublishService}
            isVMService={isVMService}
            normalizedServiceTab={normalizedServiceTab}
            onSelectOverview={() => selectService('all')}
            onSetActiveTab={setActiveTab}
            onOpenServiceTab={openServiceTab}
            onRefresh={refreshCurrentEnvironment}
            onOpenWorkflowRelease={handleOpenWorkflowRelease}
            onOpenManifestRelease={() => handleOpenManifestRelease()}
          />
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
                  ? '跨环境引用'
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
                canOpenManifestRelease
                  ? () => handleOpenManifestRelease()
                  : handleOpenWorkflowRelease
              }
              onOpenTestsTab={() => openServiceTab('tests')}
            />
          ) : null}
          <OtherWorkloadsBanner
            verifiedService={verifiedService}
            selectedNativeImports={selectedNativeImports}
            selectedWorkloads={selectedWorkloads}
          />
          {serviceTab === 'configuration' ? (
            <ServiceConfigurationTab
              applicationId={application.id}
              activeEnvironmentId={activeEnvironmentId}
              selectionValue={selectionValue}
              focusedService={focusedService}
              configuredService={configuredService}
              configuredServiceQuery={configuredServiceQuery}
              focusedRepository={focusedRepository}
              activeRuntimeBinding={activeRuntimeBinding}
              selectedWorkloads={selectedWorkloads}
              selectedNativeImports={selectedNativeImports}
              productionIds={productionIds}
              canUpdateService={canUpdateService}
              canDeleteService={canDeleteService}
              canUpdateApplicationEnvironment={canUpdateApplicationEnvironment}
              canTriggerRelease={canTriggerRelease}
              onEditService={openServiceModal}
              onOpenBindingEdit={openBindingEdit}
              onSetActiveTab={setActiveTab}
              onOpenServiceTab={openServiceTab}
              onOpenManifestRelease={handleOpenManifestRelease}
              onDeleteService={(serviceId) => {
                setFocusedService()
                deleteServiceMutation.mutate({
                  applicationId: applicationId ?? '',
                  serviceId,
                })
              }}
            />
          ) : serviceTab === 'build' ? (
            <ServiceBuildTab
              focusedService={focusedService}
              activeEnvironmentId={activeEnvironmentId}
              serviceWorkflowBinding={serviceWorkflowBinding}
              runtimeTargets={runtimeSummary?.environment.targets}
              workflowHistoryRestricted={workflowHistoryRestricted}
              scopedWorkflows={undefined}
              selectedWorkloads={selectedWorkloads}
              workflowReadState={workflowReadState}
              onSelectStage={openWorkflowStage}
              onOpenWorkflow={() =>
                focusedService
                  ? openServiceWorkflow(focusedService.id)
                  : setActiveTab('delivery', activeEnvironmentId)
              }
            />
          ) : testsTab ? (
            <ServiceTestsTab
              applicationId={application.id}
              activeEnvironmentId={activeEnvironmentId}
              serviceId={focusedService?.id}
            />
          ) : recordsTab ? (
            <ServiceRecordsTab
              runtimeReadable={runtimeReadable}
              selectedManifestDeployments={selectedManifestDeployments}
              selectedWorkloads={selectedWorkloads}
            />
          ) : null}
          <ServiceRuntimePanel
            applicationId={application.id}
            activeEnvironmentId={activeEnvironmentId}
            selectionValue={selectionValue}
            focusedServiceId={focusedServiceId}
            focusedService={focusedService}
            currentServiceCard={currentServiceCard}
            activeRuntimeBinding={activeRuntimeBinding}
            podScope={podScope}
            podView={podView}
            podCount={podCount}
            hasOtherPodSources={hasOtherPodSources}
            runtimeTab={runtimeTab}
            runtimeReadable={runtimeReadable}
            runtimePending={runtimePending}
            runtimeForbidden={runtimeForbidden}
            environmentPending={environmentQuery.isPending}
            observationStatus={workspace.observationStatus}
            verifiedService={verifiedService}
            projectPods={projectPods}
            servicePodsQuery={servicePodsQuery}
            metricRoot={metricRoot}
            manifestTargets={manifestTargets}
            selectedManifestDeployments={selectedManifestDeployments}
            selectedWorkloads={selectedWorkloads}
            selectedPodWorkloads={selectedPodWorkloads}
            selectedNativeImports={selectedNativeImports}
            helmNestedServices={helmNestedServices}
            runtimeRoot={runtimeRoot}
            isComposeService={isComposeService}
            isArtifactPublishService={isArtifactPublishService}
            artifactPublishTargets={artifactPublishTargets}
            isVMService={isVMService}
            canViewDockerRuntime={canViewDockerRuntime}
            canViewVMs={canViewVMs}
            canTriggerRelease={canTriggerRelease}
            focusedReference={focusedReference}
            source={source}
            sourceQuery={sourceQuery}
            onOpenServiceTab={openServiceTab}
            onSetActiveTab={setActiveTab}
            onSetFocusedService={setFocusedService}
            onOpenManifestRelease={handleOpenManifestRelease}
            onOpenChannelHub={() => navigate('/delivery/channels')}
            onPodCount={setObservedPodCount}
          />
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
