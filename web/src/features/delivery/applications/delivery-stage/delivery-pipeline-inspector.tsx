import { lazy, Suspense } from 'react'
import { Button, Card, Space, Typography } from 'antd'
import type { UseQueryResult } from '@tanstack/react-query'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementState } from '@/components/management-list'
import { OverviewSectionBar } from '@/components/overview-visuals'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { formatDateTime } from '@/utils/time'
import { DeliveryTable } from '../../delivery-table'
import type {
  ApplicationRuntimeWorkload,
  ApplicationServiceComponent,
  DeliveryApplication,
  DeliveryApplicationBindingSummary,
} from '../../types'
import { WorkflowProgress } from '../delivery-progress'
import { isWritableLocalTarget, renderWorkflowTemplateHealth } from './delivery-helpers'

const ServiceDeliveryForm = lazy(() =>
  import('../service-delivery-form').then((module) => ({ default: module.ServiceDeliveryForm })),
)

const { Text } = Typography

export function DeliveryPipelineInspector({
  open,
  applicationId,
  application,
  focusedService,
  configuredService,
  configuredServiceQuery,
  activeEnvironmentId,
  runtimeForbidden,
  environmentWorkflowExpanded,
  onToggleEnvironmentWorkflow,
  environmentQuery,
  detailLoaded,
  detailQuery,
  workflowBindings,
  configuredWorkflowBindings,
  selectedWorkloads,
  canUpdateApplicationEnvironment,
  canViewWorkflows,
  canTriggerBuild,
  canTriggerWorkflow,
  onClose,
  onOpenWorkflowCreate,
  onOpenWorkflowDesigner,
  onRunWorkflowBinding,
  onNavigate,
}: {
  open: boolean
  applicationId: string
  application: DeliveryApplication
  focusedService?: { id: string; name: string }
  configuredService?: ApplicationServiceComponent
  configuredServiceQuery: UseQueryResult<ApplicationServiceComponent>
  activeEnvironmentId: string
  runtimeForbidden: boolean
  environmentWorkflowExpanded: boolean
  onToggleEnvironmentWorkflow: (open: boolean) => void
  environmentQuery: {
    isPending: boolean
    isError: boolean
    refetch: () => unknown
  }
  detailLoaded: boolean
  detailQuery: {
    isPending: boolean
    isLoading: boolean
    isEnabled: boolean
    isError: boolean
    error: Error | null
    data: unknown
    refetch: () => unknown
  }
  workflowBindings: DeliveryApplicationBindingSummary[]
  configuredWorkflowBindings: DeliveryApplicationBindingSummary[]
  selectedWorkloads: ApplicationRuntimeWorkload[]
  canUpdateApplicationEnvironment: boolean
  canViewWorkflows: boolean
  canTriggerBuild: boolean
  canTriggerWorkflow: boolean
  onClose: () => void
  onOpenWorkflowCreate: () => void
  onOpenWorkflowDesigner: (binding: DeliveryApplicationBindingSummary) => void
  onRunWorkflowBinding: (binding: DeliveryApplicationBindingSummary, targetId?: string) => void
  onNavigate: (path: string) => void
}) {
  const applicationWorkflowOverview = (
    <Card title="最近工作流">
      <DeliveryTable
        rowKey="applicationEnvironmentId"
        pagination={false}
        enableDensity={false}
        showColumnSettings={false}
        loading={detailQuery.isLoading}
        isError={detailQuery.isError}
        error={detailQuery.error}
        hasReadData={detailQuery.data !== undefined}
        onRetry={() => detailQuery.refetch()}
        dataSource={workflowBindings}
        empty={
          <ManagementState
            compact
            bordered={false}
            kind="not-configured"
            title="尚未配置工作流"
            description="应用仍可查看运行状态；需要自动交付时，在工作流中配置构建、部署和验证。"
          />
        }
        columns={[
          {
            title: '工作流',
            key: 'workflow',
            render: (_: unknown, binding: DeliveryApplicationBindingSummary) =>
              binding.workflowTemplate?.name || binding.workflowTemplateName || '未命名工作流',
          },
          {
            title: '环境',
            key: 'environment',
            render: (_: unknown, binding: DeliveryApplicationBindingSummary) =>
              binding.environmentName || binding.environmentKey || binding.environmentId,
          },
          {
            title: '最近结果',
            key: 'status',
            render: (_: unknown, binding: DeliveryApplicationBindingSummary) => (
              <StatusTag
                value={binding.latestWorkflow?.status || 'default'}
                label={binding.latestWorkflow ? undefined : '未运行'}
              />
            ),
          },
          {
            title: '运行时间',
            key: 'time',
            render: (_: unknown, binding: DeliveryApplicationBindingSummary) =>
              formatDateTime(binding.latestWorkflow?.createdAt),
          },
        ]}
      />
    </Card>
  )

  return (
    <SplitInspector
      width={440}
      defaultWide
      destroyOnHidden
      title={
        <div className="soha-settings-drawer-title">
          <strong>构建与更新</strong>
          <Text type="secondary" ellipsis title={focusedService?.name || application.name}>
            {focusedService?.name || application.name}
          </Text>
        </div>
      }
      open={open}
      onClose={onClose}
      dataTestId="delivery-service-delivery-inspector"
    >
      <div className="soha-application-workflow-workspace">
        <ReadFeedback query={configuredServiceQuery} label="服务档案" />
        {configuredService && runtimeForbidden ? (
          <ManagementState compact kind="no-permission" title="无运行态查看权限" />
        ) : configuredService ? (
          <Suspense fallback={<ManagementState compact kind="loading" />}>
            <ServiceDeliveryForm
              key={JSON.stringify([activeEnvironmentId, configuredService.id])}
              service={configuredService}
              applicationEnvironmentId={activeEnvironmentId}
              onClose={onClose}
            />
          </Suspense>
        ) : null}
        {!focusedService ? (
          <details
            className="soha-application-inline-disclosure"
            open={environmentWorkflowExpanded}
            onToggle={(event) => onToggleEnvironmentWorkflow(event.currentTarget.open)}
          >
            <summary>环境工作流</summary>
            <div className="soha-application-runtime-pipeline-grid">
              <div className="soha-application-workflow-list">
                <OverviewSectionBar
                  title="构建与发布工作流"
                  description="编排构建、部署、测试与审批，执行结果按当前环境展示"
                  extra={
                    canUpdateApplicationEnvironment ? (
                      <Button
                        type="primary"
                        icon={<AnimatedIcon name="plus" />}
                        onClick={onOpenWorkflowCreate}
                      >
                        创建工作流
                      </Button>
                    ) : null
                  }
                />
                {environmentQuery.isPending || (!detailLoaded && detailQuery.isPending) ? (
                  <ManagementState compact kind="loading" title="正在读取环境工作流" />
                ) : environmentQuery.isError || (!detailLoaded && detailQuery.isError) ? (
                  <ManagementState
                    compact
                    kind="error"
                    title="环境工作流读取失败"
                    actions={
                      <Button
                        onClick={() => {
                          if (environmentQuery.isError) void environmentQuery.refetch()
                          if (detailQuery.isEnabled && detailQuery.isError)
                            void detailQuery.refetch()
                        }}
                      >
                        重试
                      </Button>
                    }
                  />
                ) : configuredWorkflowBindings.length > 0 ? (
                  <div className="soha-application-long-card-list" role="list">
                    {configuredWorkflowBindings.map((binding) => (
                      <Card
                        className="soha-application-workflow-card"
                        key={binding.applicationEnvironmentId}
                        role="listitem"
                      >
                        <div className="soha-application-runtime-binding-row__head">
                          <div className="soha-application-runtime-binding-row__main">
                            <strong>
                              {binding.workflowTemplate?.name ||
                                binding.workflowTemplateName ||
                                binding.workflowTemplateId}
                            </strong>
                            <Text type="secondary">
                              {`${binding.environmentName || binding.environmentKey || binding.environmentId} · ${binding.workflowTemplate?.key || binding.workflowTemplateId}`}
                            </Text>
                          </div>
                          <Space wrap>
                            <StatusTag
                              value={binding.latestWorkflow?.status || 'default'}
                              label={binding.latestWorkflow ? undefined : '未运行'}
                            />
                            <Button
                              type="primary"
                              icon={<AnimatedIcon name="play-circle" />}
                              disabled={
                                runtimeForbidden ||
                                !binding.workflowTemplate ||
                                !canViewWorkflows ||
                                !canTriggerBuild ||
                                !canTriggerWorkflow
                              }
                              onClick={() => {
                                const target = binding.targets
                                  ?.filter(isWritableLocalTarget)
                                  .find((item) =>
                                    selectedWorkloads.some(
                                      (workload) =>
                                        workload.workloadName === item.workloadName &&
                                        workload.namespace === item.namespace &&
                                        workload.clusterId === item.clusterId,
                                    ),
                                  )
                                onRunWorkflowBinding(binding, target?.id)
                              }}
                            >
                              运行
                            </Button>
                            {canUpdateApplicationEnvironment ? (
                              <Button
                                icon={<AnimatedIcon name="link" />}
                                onClick={() => onOpenWorkflowDesigner(binding)}
                              >
                                设计
                              </Button>
                            ) : null}
                          </Space>
                        </div>
                        <Text type="secondary">
                          最近运行：{formatDateTime(binding.latestWorkflow?.createdAt)}
                        </Text>
                        <WorkflowProgress
                          binding={binding}
                          onSelectStage={
                            canViewWorkflows
                              ? () =>
                                  onNavigate(
                                    binding.latestWorkflow?.deliveryBatchId
                                      ? `/delivery/batches/${encodeURIComponent(binding.latestWorkflow.deliveryBatchId)}`
                                      : `/delivery/batches?${new URLSearchParams({ applicationId: applicationId || '' })}`,
                                  )
                              : undefined
                          }
                        />
                        <details className="soha-application-inline-disclosure">
                          <summary>配置检查</summary>
                          {renderWorkflowTemplateHealth(binding)}
                        </details>
                      </Card>
                    ))}
                  </div>
                ) : (
                  <ManagementState
                    bordered={false}
                    kind="not-configured"
                    title="还没有工作流"
                    description="创建工作流以连接构建、部署与测试；可从预设模板开始。"
                  />
                )}
              </div>
            </div>

            {applicationWorkflowOverview}
          </details>
        ) : null}
      </div>
    </SplitInspector>
  )
}
