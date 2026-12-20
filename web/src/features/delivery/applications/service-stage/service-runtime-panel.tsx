import { lazy, Suspense } from 'react'
import { Button, Space, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementState } from '@/components/management-list'
import { queryAccessDenied } from '@/utils/query-feedback'
import type { UseQueryResult } from '@tanstack/react-query'
import type {
  EnvironmentServiceReference,
  ManifestDeployment,
} from '@opensoha/contracts/gen/ts/sohaapi'
import type {
  ApplicationEnvironment,
  ApplicationRuntimeEnvironment,
  ApplicationRuntimeWorkload,
  ApplicationServicePods,
  ReleaseTarget,
} from '../../types'
import type { ServiceCard } from '../service-cards'

const ImportedSourceBrowser = lazy(async () => {
  const module = await import('../imported-source-browser')
  return { default: module.ImportedSourceBrowser }
})
const ServicePodWorkspace = lazy(async () => {
  const module = await import('../../runtime/service-pod-workspace')
  return { default: module.ServicePodWorkspace }
})
const ObservedManifestInventoryWorkbench = lazy(async () => {
  const module = await import('../../manifests/observed-inventory-workbench')
  return { default: module.ObservedManifestInventoryWorkbench }
})
const ReferencedPodSessions = lazy(async () => {
  const module = await import('../referenced-pod-sessions')
  return { default: module.ReferencedPodSessions }
})
const ComposeServicePanel = lazy(async () => {
  const module = await import('../compose-service-panel')
  return { default: module.ComposeServicePanel }
})
const AppChannelServicePanel = lazy(async () => {
  const module = await import('../app-channel-service-panel')
  return { default: module.AppChannelServicePanel }
})
const VMServicePanel = lazy(async () => {
  const module = await import('../vm-service-panel')
  return { default: module.VMServicePanel }
})

const { Text } = Typography

export function ServiceRuntimePanel({
  applicationId,
  activeEnvironmentId,
  selectionValue,
  focusedServiceId,
  focusedService,
  currentServiceCard,
  activeRuntimeBinding,
  podScope,
  podView,
  podCount,
  hasOtherPodSources,
  runtimeTab,
  runtimeReadable,
  runtimePending,
  runtimeForbidden,
  environmentPending,
  observationStatus,
  verifiedService,
  projectPods,
  servicePodsQuery,
  metricRoot,
  manifestTargets,
  selectedManifestDeployments,
  selectedWorkloads,
  selectedPodWorkloads,
  selectedNativeImports,
  helmNestedServices,
  runtimeRoot,
  isComposeService,
  isArtifactPublishService,
  artifactPublishTargets,
  isVMService,
  canViewDockerRuntime,
  canViewVMs,
  canTriggerRelease,
  focusedReference,
  source,
  sourceQuery,
  onOpenServiceTab,
  onSetActiveTab,
  onSetFocusedService,
  onOpenManifestRelease,
  onOpenChannelHub,
  onPodCount,
}: {
  applicationId: string
  activeEnvironmentId: string
  selectionValue?: string
  focusedServiceId: string
  focusedService?: { id: string }
  currentServiceCard?: ServiceCard
  activeRuntimeBinding?: ApplicationEnvironment | ApplicationRuntimeEnvironment
  podScope: string
  podView: 'pods' | 'metrics' | 'runtime' | 'summary'
  podCount?: number
  hasOtherPodSources: boolean
  runtimeTab: boolean
  runtimeReadable: boolean
  runtimePending: boolean
  runtimeForbidden: boolean
  environmentPending: boolean
  observationStatus?: string
  verifiedService: boolean
  projectPods: boolean
  servicePodsQuery: UseQueryResult<ApplicationServicePods>
  metricRoot?: string | null
  manifestTargets: ReleaseTarget[]
  selectedManifestDeployments: ManifestDeployment[]
  selectedWorkloads: ApplicationRuntimeWorkload[]
  selectedPodWorkloads: ApplicationRuntimeWorkload[]
  selectedNativeImports: boolean
  helmNestedServices?: Array<{ id: string; name: string }>
  runtimeRoot?: ApplicationRuntimeWorkload
  isComposeService: boolean
  isArtifactPublishService: boolean
  artifactPublishTargets: ReleaseTarget[]
  isVMService: boolean
  canViewDockerRuntime: boolean
  canViewVMs: boolean
  canTriggerRelease: boolean
  focusedReference?: unknown
  source?: EnvironmentServiceReference
  sourceQuery: UseQueryResult<EnvironmentServiceReference>
  onOpenServiceTab: (tab: string) => void
  onSetActiveTab: (tab: string, environmentId?: string) => void
  onSetFocusedService: (serviceId: string) => void
  onOpenManifestRelease: (targetId?: string, revision?: number) => void
  onOpenChannelHub: () => void
  onPodCount: (value: { scope: string; count?: number; ready?: number; restarts?: number }) => void
}) {
  const renderImportedServiceRuntime = (view: 'resources' | 'metrics') => (
    <ImportedSourceBrowser
      key={`${activeEnvironmentId}/${selectionValue}/${view === 'metrics' ? metricRoot : ''}`}
      workloads={selectedWorkloads}
      binding={activeRuntimeBinding as ApplicationEnvironment | undefined}
      presentation="runtime"
      view={view}
      metricRoot={view === 'metrics' ? metricRoot : undefined}
      onOpenPlan={canTriggerRelease ? onOpenManifestRelease : undefined}
    />
  )

  return (
    <>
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
            <Button type="link" onClick={() => onOpenServiceTab('events')}>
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
            ) : isComposeService && focusedService && activeEnvironmentId && podView === 'pods' ? (
              <ComposeServicePanel
                applicationId={applicationId}
                applicationEnvironmentId={activeEnvironmentId}
                serviceId={focusedService.id}
                canViewDockerRuntime={canViewDockerRuntime}
              />
            ) : isArtifactPublishService &&
              focusedService &&
              activeEnvironmentId &&
              podView === 'pods' ? (
              <AppChannelServicePanel
                applicationId={applicationId}
                applicationEnvironmentId={activeEnvironmentId}
                serviceId={focusedService.id}
                targets={artifactPublishTargets}
                canPublish={canTriggerRelease}
                onOpenChannelHub={onOpenChannelHub}
              />
            ) : isVMService && focusedService && activeEnvironmentId && podView === 'pods' ? (
              <VMServicePanel
                applicationId={applicationId}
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
                applicationId={applicationId}
                workloads={[]}
                view={podView}
                projection={servicePodsQuery}
                onOpenRelations={() => onOpenServiceTab('runtime')}
                podScope={podScope}
                onPodCount={onPodCount}
              />
            ) : !runtimeReadable ? (
              <ManagementState
                compact
                kind={runtimePending || environmentPending ? 'loading' : 'not-configured'}
                title={
                  runtimePending || environmentPending
                    ? '待观测'
                    : observationStatus === 'unconfigured'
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
                    <Button onClick={() => onOpenServiceTab('resources')}>资源清单</Button>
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
                  <AnimatedIcon name="arrow-right" />
                  {verifiedService || selectedPodWorkloads.length ? (
                    <button type="button" onClick={() => onOpenServiceTab('pods')}>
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
                            onClick={() => onSetFocusedService(service.id)}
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
                      applicationId={applicationId}
                      workloads={selectedPodWorkloads}
                      view="runtime"
                      podScope={verifiedService ? undefined : podScope}
                      onPodCount={verifiedService ? undefined : onPodCount}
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
                    applicationId={applicationId}
                    workloads={selectedPodWorkloads}
                    view={podView}
                    deploymentPodsOnly={hasOtherPodSources}
                    podScope={verifiedService ? undefined : podScope}
                    onPodCount={verifiedService ? undefined : onPodCount}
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
                  <Button onClick={() => onOpenServiceTab('runtime')}>查看资源关系</Button>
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
                    <Button onClick={() => onOpenServiceTab('events')}>查看状态</Button>
                  ) : (
                    <Button onClick={() => onSetActiveTab('delivery', activeEnvironmentId)}>
                      查看工作流
                    </Button>
                  )
                }
              />
            )}
          </Suspense>
        </section>
      ) : null}
    </>
  )
}
