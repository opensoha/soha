import { Space } from 'antd'
import { analyzeReleaseDagDefinition } from '@/components/release-flow-dag-definition'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import type { ApplicationDeliveryActionKind, WorkflowTemplate } from '../types'

export function renderWorkflowTemplateAnalysisTags(
  template: WorkflowTemplate | undefined,
  requiresApproval?: boolean,
  hasTemplateRef = false,
) {
  if (!template) {
    if (hasTemplateRef) return <StatusTag value="error" label="模板缺失" />
    return <StatusTag value="warning" label="无模板" />
  }
  const analysis = analyzeReleaseDagDefinition(template.definition)
  return (
    <Space wrap>
      <MetadataTag label={`${analysis.nodeCount} 个节点`} />
      <StatusTag
        value={analysis.validationNodeCount > 0 ? 'success' : 'warning'}
        label={analysis.validationNodeCount > 0 ? '有测试节点' : '无测试节点'}
      />
      <StatusTag
        value={analysis.rollbackNodeCount > 0 ? 'success' : 'warning'}
        label={analysis.rollbackNodeCount > 0 ? '有回滚节点' : '无回滚节点'}
      />
      {analysis.approvalNodeCount > 0 || requiresApproval ? (
        <StatusTag value="warning" label="包含审批" />
      ) : (
        <StatusTag value="default" label="无审批" />
      )}
      <StatusTag
        value={analysis.isReleaseDagCompatible ? 'success' : 'error'}
        label={analysis.isReleaseDagCompatible ? 'DAG 正常' : 'DAG 异常'}
      />
    </Space>
  )
}

export const DELIVERY_ACTION_LABELS: Record<ApplicationDeliveryActionKind, string> = {
  build: '构建',
  deploy: '部署',
  build_deploy: '运行工作流',
  workflow: '工作流',
  verify: '测试',
  rollback: '回滚',
}
