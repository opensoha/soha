import { Space, Typography } from 'antd'
import { deliveryTargetExecutorLabel } from '../../batches/model'
import type {
  ApplicationEnvironment,
  BuildSource,
  DeliveryApplicationBindingSummary,
  DeliveryRepository,
  ReleaseTarget,
  WorkflowTemplate,
} from '../../types'
import { renderWorkflowTemplateAnalysisTags } from '../detail-workflow-presentation'

const { Text } = Typography

export type RepositoryFormValues = {
  id?: string
  name: string
  provider: DeliveryRepository['provider']
  protocol: 'https' | 'ssh'
  url: string
  path: string
  sourceConnectionId?: string
  providerRepositoryId?: string
  gitlabProjectId?: string
  credentialRef?: string
  defaultBranch: string
}

export type BuildSourceFormValues = Omit<BuildSource, 'id'> & { id?: string }

export function repositoryProviderLabel(provider: string) {
  switch (provider) {
    case 'gitlab':
      return 'GitLab'
    case 'github':
      return 'GitHub'
    case 'gitea':
      return 'Gitea'
    case 'git':
      return 'Git'
    default:
      return provider
  }
}

export function summarizeBindingStatus(binding?: DeliveryApplicationBindingSummary | null) {
  return (
    binding?.latestRelease?.status ||
    binding?.latestWorkflow?.status ||
    binding?.latestBuild?.status ||
    binding?.latestExecutionTask?.status ||
    binding?.latestBundle?.status ||
    'unknown'
  )
}

export function renderEnvironmentBindingWorkflowHealth(
  record: ApplicationEnvironment,
  summary: DeliveryApplicationBindingSummary | undefined,
  workflowTemplateMap: Record<string, WorkflowTemplate>,
) {
  const workflowTemplateId = summary?.workflowTemplateId || record.workflowTemplateId || ''
  const template = summary?.workflowTemplate ?? workflowTemplateMap[workflowTemplateId]
  const requiresApproval = summary?.requiresApproval ?? record.releasePolicy?.requiresApproval
  return renderWorkflowTemplateAnalysisTags(template, requiresApproval, Boolean(workflowTemplateId))
}

export function renderBindingTargets(targets?: ApplicationEnvironment['targets']) {
  if (!targets?.length) return '-'
  return (
    <Space orientation="vertical" size={2}>
      {targets.slice(0, 2).map((target, index) => {
        const executorLabel = target.executorKind
          ? deliveryTargetExecutorLabel({
              executorKind: target.executorKind as ReleaseTarget['executorKind'],
            })
          : ''
        const prefix =
          executorLabel && target.executorKind !== 'workload_patch' ? `[${executorLabel}] ` : ''
        return (
          <Text key={`${target.clusterId}-${target.namespace}-${target.workloadName}-${index}`}>
            {`${prefix}${[target.clusterId, target.namespace, target.workloadName].filter(Boolean).join(' / ')}`}
          </Text>
        )
      })}
      {targets.length > 2 ? <Text type="secondary">{`+${targets.length - 2}`}</Text> : null}
    </Space>
  )
}

export function renderSelectorLabels(selector?: ApplicationEnvironment['resourceSelector']) {
  const labels = Object.entries(selector?.matchLabels ?? {})
  if (!labels.length) return '-'
  return labels.map(([key, value]) => `${key}=${value}`).join(', ')
}
