import { useEffect, useRef, useState } from 'react'
import { App, Button, Card, Descriptions, Input, Modal, Space, Typography } from 'antd'
import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { ContextFeedback } from '@/components/context-feedback'
import { MutationFeedback, ReadFeedback } from '@/components/request-feedback'
import { StatusTag } from '@/components/status-tag'
import { writeOutcomeUnknown } from '@/utils/query-feedback'
import { MigrationAssessment, planMigrations } from '../template-migration'
import { PlanReferenceImpact, usePlanReferenceImpact } from '../plan-reference-impact'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import type { DeliveryPlan, DeliveryPlanConfirmResult } from '../types'
import { EnvironmentNotice } from './environment-notice'
import { DELIVERY_ACTION_LABELS } from './detail-workflow-presentation'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'

const { Text } = Typography

export function DeliveryPlanDialog({
  plan: pendingDeliveryPlan,
  onPlanChange,
  onClose,
  canApproveDelivery,
  planProduction,
}: {
  plan: DeliveryPlan
  onPlanChange: (plan: DeliveryPlan) => void
  onClose: () => void
  canApproveDelivery: boolean
  planProduction?: boolean
}) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [confirmedDeliveryPlan, setConfirmedDeliveryPlan] =
    useState<DeliveryPlanConfirmResult | null>(null)
  const confirmDeliveryPlanOptions = deliveryMutations.plans.confirm(queryClient)
  const confirmDeliveryPlanMutation = useMutation({
    ...confirmDeliveryPlanOptions,
    onSuccess: (result, variables, onMutateResult, context) => {
      void confirmDeliveryPlanOptions.onSuccess?.(result, variables, onMutateResult, context)
      onPlanChange(result.plan)
      setConfirmedDeliveryPlan(result.plan.status === 'confirmed' ? result : null)
      message.success(
        result.plan.status === 'waiting_approval'
          ? '交付计划已提交审批'
          : `${DELIVERY_ACTION_LABELS[result.plan.action]}已触发`,
      )
    },
  })
  const approvalOptions = deliveryMutations.plans.approval(queryClient)
  const approvalMutation = useMutation({
    ...approvalOptions,
    onSuccess: (plan, variables, onMutateResult, context) => {
      void approvalOptions.onSuccess?.(plan, variables, onMutateResult, context)
      onPlanChange(plan)
      message.success(
        variables.action === 'approve' ? '交付计划已批准，可再次确认执行' : '交付计划已拒绝',
      )
    },
  })
  const planSubmitting = useRef(false)
  const [migrationComment, setMigrationComment] = useState('')
  const migrations = planMigrations(pendingDeliveryPlan)
  const migrationApprovalRequired = migrations.some((value) => value.requiresApproval)
  const migrationBlocked = migrations.some((value) => value.blocked)
  useEffect(() => setMigrationComment(''), [pendingDeliveryPlan?.id])
  const planLocked =
    confirmDeliveryPlanMutation.isPending ||
    approvalMutation.isPending ||
    writeOutcomeUnknown(confirmDeliveryPlanMutation.error) ||
    writeOutcomeUnknown(approvalMutation.error)
  const planRead = useQuery({
    ...deliveryQueries.plans.detail(pendingDeliveryPlan?.id || ''),
    enabled: false,
  })
  const referenceImpact = usePlanReferenceImpact(pendingDeliveryPlan, true)
  const actOnPlan = async (action: 'confirm' | 'approve' | 'reject') => {
    if (planSubmitting.current || planLocked || !pendingDeliveryPlan) return
    if (action !== 'reject' && (migrationBlocked || referenceImpact.changed)) return
    if (action !== 'confirm' && !canApproveDelivery) return
    planSubmitting.current = true
    try {
      if (action === 'confirm')
        await confirmDeliveryPlanMutation.mutateAsync(pendingDeliveryPlan.id)
      else {
        if (action === 'approve' && migrationApprovalRequired && !migrationComment.trim()) return
        await approvalMutation.mutateAsync({
          id: pendingDeliveryPlan.id,
          action,
          comment: migrationComment.trim() || undefined,
        })
      }
    } catch {
      /* Keep the request and plan visible for reconciliation. */
    } finally {
      planSubmitting.current = false
    }
  }

  const manifestSnapshots = pendingDeliveryPlan?.manifestSnapshots ?? []
  const manifestPreflights = useQueries({
    queries: manifestSnapshots.map((snapshot) =>
      deliveryQueries.executionTasks.detail(snapshot.preflightTaskId, true),
    ),
  })
  const manifestPreflightReady = manifestSnapshots.every((snapshot, index) => {
    const task = manifestPreflights[index]?.data
    const preflight = task?.result?.preflight
    return (
      task?.status === 'completed' &&
      preflight != null &&
      typeof preflight === 'object' &&
      'ready' in preflight &&
      preflight.ready === true &&
      'renderedDigest' in preflight &&
      preflight.renderedDigest === snapshot.renderedDigest
    )
  })
  return (
    <Modal
      width={820}
      title={planProduction ? '生产环境交付计划确认' : '交付计划确认'}
      open
      onCancel={onClose}
      footer={[
        <Button key="close" onClick={onClose}>
          关闭
        </Button>,
        ...(pendingDeliveryPlan?.status === 'waiting_approval' && canApproveDelivery
          ? [
              <Button
                key="reject"
                danger
                disabled={planLocked}
                loading={approvalMutation.isPending}
                onClick={() => void actOnPlan('reject')}
              >
                拒绝
              </Button>,
              <Button
                key="approve"
                type="primary"
                disabled={
                  planLocked ||
                  migrationBlocked ||
                  referenceImpact.changed ||
                  (migrationApprovalRequired && !migrationComment.trim())
                }
                loading={approvalMutation.isPending}
                onClick={() => void actOnPlan('approve')}
              >
                批准
              </Button>,
            ]
          : []),
        <Button
          key="confirm"
          type="primary"
          disabled={
            planLocked ||
            migrationBlocked ||
            referenceImpact.changed ||
            !pendingDeliveryPlan ||
            pendingDeliveryPlan.status !== 'draft' ||
            !manifestPreflightReady
          }
          loading={confirmDeliveryPlanMutation.isPending}
          onClick={() => void actOnPlan('confirm')}
        >
          {planProduction ? '确认执行生产交付' : '确认执行'}
        </Button>,
      ]}
      style={viewportModalStyle}
      styles={operationModalStyles}
    >
      <ReadFeedback query={planRead} label="交付计划" />
      <MutationFeedback
        operations={[
          {
            mutation: confirmDeliveryPlanMutation,
            label: '确认交付计划',
            target: confirmDeliveryPlanMutation.variables,
          },
          {
            mutation: approvalMutation,
            label: approvalMutation.variables?.action === 'reject' ? '拒绝计划' : '批准计划',
            target: approvalMutation.variables?.id,
          },
        ]}
      />
      {pendingDeliveryPlan ? (
        <Button
          loading={planRead.isFetching}
          onClick={async () => {
            const result = await planRead.refetch()
            if (!result.error && result.data) onPlanChange(result.data)
          }}
        >
          刷新计划记录
        </Button>
      ) : null}
      {migrations.map((value, index) => (
        <MigrationAssessment key={index} value={value} />
      ))}
      {migrationApprovalRequired &&
      pendingDeliveryPlan?.status === 'waiting_approval' &&
      canApproveDelivery ? (
        <label>
          迁移审批意见
          <Input.TextArea
            aria-label="迁移审批意见"
            value={migrationComment}
            maxLength={2000}
            disabled={planLocked}
            onChange={(event) => setMigrationComment(event.target.value)}
          />
        </label>
      ) : null}
      {confirmedDeliveryPlan ? (
        <ContextFeedback
          showIcon
          type="success"
          title="计划已确认并触发执行"
          description={
            confirmedDeliveryPlan.result.relatedIds?.executionTaskId ||
            confirmedDeliveryPlan.result.relatedIds?.workflowRunId ||
            confirmedDeliveryPlan.result.relatedIds?.releaseBundleId ||
            '执行请求已提交'
          }
        />
      ) : (
        <ContextFeedback
          showIcon
          type="warning"
          title="确认前不会触发执行"
          description={
            manifestSnapshots.length
              ? '预检只验证资源；预检通过并完成审批、确认后才会应用清单。'
              : '请核对风险、审批要求、目标环境和回滚策略。确认后才会触发现有交付动作 API。'
          }
        />
      )}
      {pendingDeliveryPlan ? (
        <EnvironmentNotice
          isProduction={planProduction}
          name={
            pendingDeliveryPlan.environmentKey ||
            pendingDeliveryPlan.applicationEnvironmentId ||
            '-'
          }
        />
      ) : null}
      {pendingDeliveryPlan ? (
        <Space orientation="vertical" size={12} style={{ width: '100%', marginTop: 12 }}>
          <Descriptions
            bordered
            size="small"
            column={1}
            items={[
              {
                key: 'action',
                label: '动作',
                children: DELIVERY_ACTION_LABELS[pendingDeliveryPlan.action],
              },
              {
                key: 'app',
                label: '应用',
                children: pendingDeliveryPlan.applicationName || pendingDeliveryPlan.applicationId,
              },
              {
                key: 'env',
                label: '环境',
                children:
                  pendingDeliveryPlan.environmentKey ||
                  pendingDeliveryPlan.applicationEnvironmentId,
              },
              {
                key: 'target',
                label: '目标',
                children: pendingDeliveryPlan.targetSummary || '-',
              },
              {
                key: 'ref',
                label: '版本来源',
                children:
                  [pendingDeliveryPlan.refType, pendingDeliveryPlan.refName]
                    .filter(Boolean)
                    .join(' / ') || '-',
              },
              {
                key: 'risk',
                label: '风险',
                children: (
                  <StatusTag
                    value={pendingDeliveryPlan.riskLevel || 'unknown'}
                    label={pendingDeliveryPlan.riskLevel || 'unknown'}
                  />
                ),
              },
              {
                key: 'approval',
                label: '审批',
                children: pendingDeliveryPlan.requiresApproval ? (
                  <StatusTag value="warning" label="需要审批" />
                ) : (
                  <StatusTag value="default" label="无需审批" />
                ),
              },
              {
                key: 'rollback',
                label: '回滚策略',
                children: pendingDeliveryPlan.rollbackStrategy || '-',
              },
            ]}
          />
          {manifestSnapshots.map((snapshot, index) => (
            <Card
              key={snapshot.bindingId}
              size="small"
              title={`资源包 ${snapshot.packageId} · v${snapshot.revision}`}
              extra={
                <StatusTag
                  value={manifestPreflights[index]?.data?.status || 'unknown'}
                  label={manifestPreflights[index]?.isError ? '预检状态获取失败' : undefined}
                />
              }
            >
              <Descriptions
                size="small"
                column={1}
                items={[
                  {
                    key: 'scope',
                    label: '目标',
                    children: `${snapshot.clusterId} / ${snapshot.namespace}`,
                  },
                  {
                    key: 'source',
                    label: 'Commit',
                    children: snapshot.sourceCommit || 'Soha 托管版本',
                  },
                  ...(snapshot.rootResource
                    ? [
                        {
                          key: 'rootControl',
                          label: '根 CR 发布控制',
                          children: `${snapshot.rootResource.kind}/${snapshot.rootResource.name} · UID ${snapshot.rootResource.uid} · generation ${snapshot.rootResource.generation} · Soha 发布 spec，Operator 协调子资源`,
                        },
                      ]
                    : []),
                  { key: 'renderer', label: '渲染器', children: snapshot.rendererVersion },
                  {
                    key: 'input',
                    label: '输入摘要',
                    children: (
                      <Text code copyable>
                        {snapshot.inputDigest}
                      </Text>
                    ),
                  },
                  {
                    key: 'digest',
                    label: '清单摘要',
                    children: (
                      <Text code copyable>
                        {snapshot.renderedDigest}
                      </Text>
                    ),
                  },
                  {
                    key: 'preflight',
                    label: '预检任务',
                    children: (
                      <Link to={`/delivery/execution-tasks/${snapshot.preflightTaskId}`}>
                        {snapshot.preflightTaskId}
                      </Link>
                    ),
                  },
                ]}
              />
              <details>
                <summary>待应用资源（{snapshot.documents.length}）</summary>
                {snapshot.documents.map((document) => (
                  <pre
                    className="soha-json-block"
                    key={`${document.apiVersion}/${document.kind}/${document.namespace}/${document.name}`}
                  >
                    {document.content}
                  </pre>
                ))}
              </details>
              {manifestPreflights[index]?.isError ? (
                <Button onClick={() => void manifestPreflights[index]?.refetch()}>
                  重试预检状态
                </Button>
              ) : null}
            </Card>
          ))}
          <PlanReferenceImpact view={referenceImpact} />
          <Card size="small" title="影响范围">
            <pre className="soha-json-block">
              {JSON.stringify(pendingDeliveryPlan.impact ?? {}, null, 2)}
            </pre>
          </Card>
        </Space>
      ) : null}
    </Modal>
  )
}
