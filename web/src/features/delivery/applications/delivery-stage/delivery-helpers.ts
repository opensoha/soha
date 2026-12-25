import { deliveryTargetExecutorLabel } from '../../batches/model'
import { buildSourceRepositoryBindings as buildRepositoryBindings } from '../../service-setup'
import type {
  ApplicationDeliveryActionKind,
  BuildRepositoryRefInput,
  BuildSource,
  DeliveryApplicationBindingSummary,
  DeliveryPlanRequest,
  DeliveryRepository,
  ReleaseTarget,
} from '../../types'
import {
  DELIVERY_ACTION_LABELS,
  renderWorkflowTemplateAnalysisTags,
} from '../detail-workflow-presentation'

export type DeliveryActionFormValues = {
  manifestRevision?: number
  applicationEnvironmentId?: string
  targetId?: string
  buildSourceId?: string
  refType?: 'branch' | 'tag' | 'commit'
  refName?: string
  repositoryRefs?: BuildRepositoryRefInput[]
  imageTag?: string
  releaseName?: string
  containerName?: string
}

export type WorkflowCreateFormValues = {
  name: string
  applicationEnvironmentId: string
  source: 'blank' | 'template'
  templateId?: string
}

export const REF_TYPE_OPTIONS = [
  { value: 'branch', label: 'Branch' },
  { value: 'tag', label: 'Tag' },
  { value: 'commit', label: 'Commit' },
]

export function buildRepositoryRefs(
  source: BuildSource | undefined,
  repositories: DeliveryRepository[],
): BuildRepositoryRefInput[] {
  return buildRepositoryBindings(source).map((binding) => {
    const repository = repositories.find((item) => item.id === binding.repositoryId)
    return {
      repositoryId: binding.repositoryId,
      refType: 'branch',
      refName: binding.defaultBranch || repository?.defaultBranch || 'main',
    }
  })
}

export function applicationWorkflowDesignPath(
  applicationId: string,
  values: {
    applicationEnvironmentId: string
    name?: string
    source?: WorkflowCreateFormValues['source']
    templateId?: string
    templateVersion?: number
  },
) {
  const search = new URLSearchParams({ bindingId: values.applicationEnvironmentId })
  if (values.name) search.set('name', values.name)
  if (values.source) search.set('source', values.source)
  if (values.templateId) search.set('templateId', values.templateId)
  if (values.templateVersion) search.set('templateVersion', String(values.templateVersion))
  return `/applications/${encodeURIComponent(applicationId)}/workflows/design?${search}`
}

export function renderWorkflowTemplateHealth(binding: DeliveryApplicationBindingSummary) {
  return renderWorkflowTemplateAnalysisTags(
    binding.workflowTemplate,
    binding.requiresApproval,
    Boolean(binding.workflowTemplateId),
  )
}

export function deliveryTargetSummary(
  target?: {
    clusterId: string
    namespace: string
    workloadKind: string
    workloadName: string
    containerName?: string
    targetKind?: string
    executorKind?: string
    groupKey?: string
    waveKey?: string
    regionKey?: string
    configRef?: string
  },
  serviceName?: string,
) {
  if (!target) return '-'
  const executorLabel = target.executorKind
    ? deliveryTargetExecutorLabel({
        executorKind: target.executorKind as ReleaseTarget['executorKind'],
      })
    : ''
  const parts = [target.clusterId, target.namespace, target.workloadName].filter(Boolean)
  const location = parts.join(' / ')
  const extra = [target.regionKey, target.groupKey, target.waveKey].filter(Boolean).join('·')
  return [
    serviceName,
    executorLabel && target.executorKind !== 'workload_patch' ? executorLabel : undefined,
    target.workloadKind,
    location,
    target.containerName,
    extra,
  ]
    .filter(Boolean)
    .join(' · ')
}

export function buildDeliveryActionPayload(
  action: ApplicationDeliveryActionKind,
  values: DeliveryActionFormValues,
) {
  const repositoryRefs = values.repositoryRefs?.filter(
    (item) => item.repositoryId && item.refType && item.refName,
  )
  const primaryRepositoryRef = repositoryRefs?.[0]
  return {
    action,
    applicationEnvironmentId: values.applicationEnvironmentId ?? '',
    targetId: values.targetId,
    buildSourceId: values.buildSourceId,
    refType: primaryRepositoryRef?.refType ?? values.refType,
    refName: primaryRepositoryRef?.refName ?? values.refName,
    repositoryRefs: repositoryRefs?.length ? repositoryRefs : undefined,
    imageTag: values.imageTag,
    releaseName: values.releaseName,
    containerName: values.containerName,
  }
}

export function buildDeliveryPlanPayload(
  applicationId: string,
  action: ApplicationDeliveryActionKind,
  values: DeliveryActionFormValues,
): DeliveryPlanRequest {
  if (action === 'deploy') {
    return {
      applicationId,
      action,
      applicationEnvironmentId: values.applicationEnvironmentId ?? '',
      targetId: values.targetId,
      manifestRevision: values.manifestRevision,
      source: 'manual',
    }
  }
  return {
    ...buildDeliveryActionPayload(action, values),
    applicationId,
    source: 'manual',
    reason: `${DELIVERY_ACTION_LABELS[action]} from application runtime page`,
  }
}

export function disabledReason(reasons: Array<string | false | undefined>) {
  return reasons.find(Boolean) || ''
}

export function isWritableLocalTarget(target: ReleaseTarget) {
  return (
    target.enabled &&
    target.executorKind !== 'observe_only' &&
    target.metadata?.ownershipMode !== 'observe_only'
  )
}
