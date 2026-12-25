import type {
  ApplicationServiceDirectoryItem,
  ManifestDeployment,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { Button, Space, Typography } from 'antd'
import { Link } from 'react-router-dom'
import { buildClusterScopedPath } from '@/features/platform'
import type {
  ApplicationRuntimeWorkload,
  DeliveryApplicationBindingSummary,
  ReleaseTarget,
  WorkflowRun,
} from '../../types'
import { WorkloadProgress } from '../delivery-progress'
import { ManifestDeploymentState } from '../manifest-deployment-state'
import { ServiceWorkflowCard } from '../service-cards'
import { ServiceTestsPanel } from '../service-readiness-bar'

const { Text } = Typography

export function OtherWorkloadsBanner({
  verifiedService,
  selectedNativeImports,
  selectedWorkloads,
}: {
  verifiedService: boolean
  selectedNativeImports: boolean
  selectedWorkloads: ApplicationRuntimeWorkload[]
}) {
  if (
    verifiedService ||
    selectedNativeImports ||
    !selectedWorkloads.some((workload) =>
      ['StatefulSet', 'DaemonSet'].includes(workload.workloadKind),
    )
  ) {
    return null
  }
  return (
    <section className="soha-service-workflow" aria-label="其他运行工作负载">
      <Text strong>其他运行工作负载</Text>
      <Text type="secondary">复用 K8s 工作台查看这些控制器的 Pod、配置和事件。</Text>
      <Space wrap>
        {selectedWorkloads
          .filter((workload) => ['StatefulSet', 'DaemonSet'].includes(workload.workloadKind))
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
  )
}

export function ServiceBuildTab({
  focusedService,
  activeEnvironmentId,
  serviceWorkflowBinding,
  runtimeTargets,
  workflowHistoryRestricted,
  scopedWorkflows,
  selectedWorkloads,
  workflowReadState,
  onSelectStage,
  onOpenWorkflow,
}: {
  focusedService?: ApplicationServiceDirectoryItem
  activeEnvironmentId: string
  serviceWorkflowBinding?: DeliveryApplicationBindingSummary
  runtimeTargets?: ReleaseTarget[]
  workflowHistoryRestricted: boolean
  scopedWorkflows?: WorkflowRun[]
  selectedWorkloads: ApplicationRuntimeWorkload[]
  workflowReadState: 'ready' | 'loading' | 'error'
  onSelectStage: () => void
  onOpenWorkflow: () => void
}) {
  return (
    <section className="soha-service-workflow" aria-label="发布与工作流">
      <h2>当前服务交付</h2>
      {focusedService ? (
        <ServiceWorkflowCard
          service={focusedService}
          environmentId={activeEnvironmentId}
          binding={{
            ...serviceWorkflowBinding,
            targets: serviceWorkflowBinding?.targets ?? runtimeTargets,
          }}
          runs={workflowHistoryRestricted ? [] : scopedWorkflows}
          workloads={selectedWorkloads}
          canView={!workflowHistoryRestricted}
          state={workflowReadState}
          onSelectStage={onSelectStage}
        />
      ) : null}
      <Text type="secondary">
        构建来源、模板与执行记录复用现有交付工作区；配置采用不代表已发布。
      </Text>
      <Button type="primary" onClick={onOpenWorkflow}>
        进入发布与工作流
      </Button>
    </section>
  )
}

export function ServiceTestsTab({
  applicationId,
  activeEnvironmentId,
  serviceId,
}: {
  applicationId: string
  activeEnvironmentId: string
  serviceId?: string
}) {
  return (
    <section className="soha-service-workflow" aria-label="服务测试">
      <ServiceTestsPanel
        applicationId={applicationId}
        applicationEnvironmentId={activeEnvironmentId}
        serviceId={serviceId}
      />
    </section>
  )
}

export function ServiceRecordsTab({
  runtimeReadable,
  selectedManifestDeployments,
  selectedWorkloads,
}: {
  runtimeReadable: boolean
  selectedManifestDeployments: ManifestDeployment[]
  selectedWorkloads: ApplicationRuntimeWorkload[]
}) {
  return (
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
  )
}
