import {
  Button,
  Form,
  Input,
  InputNumber,
  Modal,
  Radio,
  Select,
  Space,
  Tooltip,
  Typography,
  type FormInstance,
} from 'antd'
import type { UseMutationResult } from '@tanstack/react-query'
import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { ManagementState } from '@/components/management-list'
import {
  operationModalStyles,
  viewportModalStyle,
  visuallyHiddenModalTitleStyle,
} from '@/components/modal-styles'
import { MutationFeedback } from '@/components/request-feedback'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { queryAccessDenied, writeOutcomeUnknown } from '@/utils/query-feedback'
import type { ApplicationServiceDirectoryItem } from '@opensoha/contracts/gen/ts/sohaapi'
import type {
  ApplicationDeliveryActionKind,
  ApplicationRuntimeWorkload,
  BuildRepositoryBinding,
  BuildSource,
  DeliveryApplication,
  DeliveryApplicationBindingSummary,
  DeliveryPlan,
  DeliveryPlanRequest,
  DeliveryRepository,
  ReleaseTarget,
  WorkflowTemplate,
} from '../../types'
import {
  REF_TYPE_OPTIONS,
  applicationWorkflowDesignPath,
  buildRepositoryRefs,
  deliveryTargetSummary,
  isWritableLocalTarget,
  type DeliveryActionFormValues,
  type WorkflowCreateFormValues,
} from './delivery-helpers'
import { RepositoryRefField } from './repository-ref-field'

const { Text } = Typography

export function DeliveryActionModals({
  applicationId,
  application,
  activeEnvironmentId,
  bindings,
  configuredWorkflowBindings,
  services,
  runtimeWorkloads,
  repositories,
  workflowTemplatesFetching,
  reusableWorkflowTemplates,
  workflowCreateModalVisible,
  workflowCreateForm,
  workflowCreateSource,
  selectedWorkflowCreateBinding,
  onCloseWorkflowCreate,
  onNavigate,
  deliveryActionModalVisible,
  deliveryActionLabel,
  deliveryActionKind,
  deliveryForm,
  deliveryActionPending,
  manifestLaunch,
  detailQuery,
  createDeliveryPlanMutation,
  deliveryUnknown,
  manifestDelivery,
  deliveryTargets,
  selectedDeliveryBinding,
  selectedDeliveryTarget,
  selectedBuildSource,
  selectedBuildRepositoryBindings,
  serviceBuildSourceOptions,
  skippedReferences,
  effectiveImageTag,
  validationNodeCount,
  deliveryTargetCapabilityReason,
  buildDeployDisabledReason,
  populateDeliveryBinding,
  onCloseDeliveryAction,
  onTriggerDeliveryAction,
}: {
  applicationId: string
  application: DeliveryApplication
  activeEnvironmentId: string
  bindings: DeliveryApplicationBindingSummary[]
  configuredWorkflowBindings: DeliveryApplicationBindingSummary[]
  services: ApplicationServiceDirectoryItem[]
  runtimeWorkloads: ApplicationRuntimeWorkload[]
  repositories: DeliveryRepository[]
  workflowTemplatesFetching: boolean
  reusableWorkflowTemplates: WorkflowTemplate[]
  workflowCreateModalVisible: boolean
  workflowCreateForm: FormInstance<WorkflowCreateFormValues>
  workflowCreateSource?: WorkflowCreateFormValues['source']
  selectedWorkflowCreateBinding?: DeliveryApplicationBindingSummary
  onCloseWorkflowCreate: () => void
  onNavigate: (path: string) => void
  deliveryActionModalVisible: boolean
  deliveryActionLabel: string
  deliveryActionKind: 'build' | 'build_deploy' | 'deploy'
  deliveryForm: FormInstance<DeliveryActionFormValues>
  deliveryActionPending: boolean
  manifestLaunch?: {
    applicationId: string
    bindingId: string
    targetId: string
    revision?: number
  }
  detailQuery: {
    isError: boolean
    error: Error | null
    refetch: () => unknown
  }
  createDeliveryPlanMutation: UseMutationResult<DeliveryPlan, Error, DeliveryPlanRequest>
  deliveryUnknown: boolean
  manifestDelivery: boolean
  deliveryTargets: ReleaseTarget[]
  selectedDeliveryBinding?: DeliveryApplicationBindingSummary
  selectedDeliveryTarget?: ReleaseTarget
  selectedBuildSource?: BuildSource
  selectedBuildRepositoryBindings: BuildRepositoryBinding[]
  serviceBuildSourceOptions: Array<{ value: string; label: string }>
  skippedReferences: number
  effectiveImageTag: string
  validationNodeCount: number
  deliveryTargetCapabilityReason: string
  buildDeployDisabledReason: string
  populateDeliveryBinding: (bindingId?: string, sourceId?: string) => void
  onCloseDeliveryAction: () => void
  onTriggerDeliveryAction: (action: ApplicationDeliveryActionKind) => Promise<void>
}) {
  return (
    <>
      <Modal
        forceRender
        title="创建工作流"
        style={viewportModalStyle}
        styles={{
          ...operationModalStyles,
          header: { minHeight: 32 },
          title: visuallyHiddenModalTitleStyle,
        }}
        okText="创建工作流"
        open={workflowCreateModalVisible}
        width={600}
        onCancel={onCloseWorkflowCreate}
        onOk={() => workflowCreateForm.submit()}
      >
        <Form
          form={workflowCreateForm}
          layout="vertical"
          onFinish={(values) => {
            if (!applicationId) return
            onCloseWorkflowCreate()
            onNavigate(
              applicationWorkflowDesignPath(applicationId, {
                applicationEnvironmentId: values.applicationEnvironmentId,
                name: values.name.trim(),
                source: values.source,
                templateId: values.source === 'template' ? values.templateId : undefined,
                templateVersion:
                  values.source === 'template'
                    ? reusableWorkflowTemplates.find((item) => item.id === values.templateId)
                        ?.publishedVersion
                    : undefined,
              }),
            )
          }}
        >
          <Form.Item
            name="name"
            label="工作流名称"
            rules={[{ required: true, whitespace: true, message: '请输入工作流名称' }]}
          >
            <Input maxLength={80} placeholder="例如：测试环境发布" />
          </Form.Item>
          <Form.Item
            name="applicationEnvironmentId"
            label="运行环境"
            rules={[{ required: true, message: '请选择运行环境' }]}
          >
            <Select
              options={bindings.map((binding) => ({
                value: binding.applicationEnvironmentId,
                label: `${binding.environmentName || binding.environmentKey || binding.environmentId}${binding.workflowTemplateId ? ' · 已有工作流' : ''}`,
              }))}
              placeholder="选择工作流所属环境"
            />
          </Form.Item>
          {selectedWorkflowCreateBinding?.workflowTemplateId ? (
            <ContextFeedback
              showIcon
              type="warning"
              title="该环境已有工作流"
              description="保存新设计后会替换该环境当前绑定的工作流；原全局模板不会被修改。"
            />
          ) : null}
          <Form.Item name="source" label="创建方式" rules={[{ required: true }]}>
            <Radio.Group className="soha-application-workflow-source-options">
              <Radio value="blank">
                <span className="soha-application-workflow-source-option__copy">
                  <Text strong>空白画布</Text>
                  <Text type="secondary">自行添加构建、部署、测试与审批节点。</Text>
                </span>
              </Radio>
              <Radio value="template">
                <span className="soha-application-workflow-source-option__copy">
                  <Text strong>从模板开始</Text>
                  <Text type="secondary">复制平台模板作为起点，创建后可独立编辑。</Text>
                </span>
              </Radio>
            </Radio.Group>
          </Form.Item>
          {workflowCreateSource === 'template' ? (
            <Form.Item
              name="templateId"
              label="起始模板"
              rules={[{ required: true, message: '请选择起始模板' }]}
            >
              <Select
                loading={workflowTemplatesFetching}
                options={reusableWorkflowTemplates.map((template) => ({
                  value: template.id,
                  label: `${template.name} · v${template.publishedVersion}`,
                }))}
                placeholder="选择模板创建工作流"
              />
            </Form.Item>
          ) : (
            <Text type="secondary">创建后在空白画布中自行添加构建、部署、测试与审批流程。</Text>
          )}
        </Form>
      </Modal>
      <Modal
        title={deliveryActionLabel}
        open={deliveryActionModalVisible}
        width={960}
        zIndex={1100}
        forceRender
        footer={null}
        onCancel={onCloseDeliveryAction}
        style={viewportModalStyle}
        styles={operationModalStyles}
      >
        <MutationFeedback
          operations={[
            {
              mutation: createDeliveryPlanMutation,
              label: '生成交付计划',
              target: createDeliveryPlanMutation.variables?.applicationId,
            },
          ]}
        />
        {deliveryActionModalVisible && manifestLaunch ? (
          <ManagementState
            compact
            bordered={false}
            kind={
              queryAccessDenied(detailQuery)
                ? 'no-permission'
                : detailQuery.isError
                  ? 'error'
                  : 'loading'
            }
            title={
              queryAccessDenied(detailQuery)
                ? '无发布配置查看权限'
                : detailQuery.isError
                  ? '发布配置加载失败'
                  : '正在加载发布配置'
            }
            actions={
              detailQuery.isError && !queryAccessDenied(detailQuery) ? (
                <Button onClick={() => void detailQuery.refetch()}>重试读取发布配置</Button>
              ) : undefined
            }
          />
        ) : null}
        {writeOutcomeUnknown(createDeliveryPlanMutation.error) ? (
          <ContextFeedback
            type="warning"
            showIcon
            title="未收到计划标识，当前无法直接重读该计划"
            description="请先核对审计记录中的请求 ID；确认结果前暂停再次生成计划。生成计划本身不会启动交付。"
          />
        ) : null}
        <Form
          form={deliveryForm}
          layout="vertical"
          size="middle"
          className="soha-application-delivery-actions__form"
          disabled={deliveryActionPending || Boolean(manifestLaunch)}
        >
          <div className="soha-application-delivery-actions__grid">
            <Form.Item
              name="applicationEnvironmentId"
              label="环境"
              hidden={deliveryActionKind === 'build' && !bindings.length}
              rules={
                deliveryActionKind === 'build' ? [] : [{ required: true, message: '请选择环境' }]
              }
            >
              <Select
                options={(manifestDelivery
                  ? bindings.filter((binding) =>
                      binding.targets?.some(
                        (target) =>
                          isWritableLocalTarget(target) && target.executorKind === 'manifest_ssa',
                      ),
                    )
                  : deliveryActionKind === 'build'
                    ? bindings.filter(
                        (binding) => binding.applicationEnvironmentId === activeEnvironmentId,
                      )
                    : configuredWorkflowBindings
                ).map((binding) => ({
                  value: binding.applicationEnvironmentId,
                  label: binding.environmentName || binding.environmentKey || binding.environmentId,
                }))}
                onChange={(id) => {
                  populateDeliveryBinding(id)
                  if (manifestDelivery)
                    deliveryForm.setFieldValue(
                      'targetId',
                      bindings
                        .find((binding) => binding.applicationEnvironmentId === id)
                        ?.targets?.find(
                          (target) =>
                            isWritableLocalTarget(target) && target.executorKind === 'manifest_ssa',
                        )?.id,
                    )
                }}
              />
            </Form.Item>
            <Form.Item
              name="targetId"
              label={manifestDelivery ? '资源包目标' : '服务 / Workload'}
              extra={
                skippedReferences
                  ? `已跳过 ${skippedReferences} 个跨环境引用服务。请前往源环境发布。`
                  : '这里只列出当前环境可发布的本地目标。'
              }
              hidden={deliveryActionKind === 'build'}
              rules={manifestDelivery ? [{ required: true, message: '请选择资源包目标' }] : []}
            >
              <Select
                allowClear
                placeholder="选择服务或 Workload"
                onChange={() => deliveryForm.setFieldValue('manifestRevision', undefined)}
                options={deliveryTargets.map((target) => {
                  const workload =
                    selectedDeliveryBinding?.applicationEnvironmentId === activeEnvironmentId
                      ? runtimeWorkloads.find(
                          (item) =>
                            item.workloadName === target.workloadName &&
                            item.namespace === target.namespace &&
                            item.clusterId === target.clusterId,
                        )
                      : undefined
                  const service = services.find(
                    (item) =>
                      item.id ===
                        (target.serviceId || target.metadata?.serviceId || workload?.serviceId) ||
                      item.key === workload?.serviceKey,
                  )
                  return {
                    value: target.id,
                    label:
                      target.executorKind === 'manifest_ssa'
                        ? String(target.metadata?.manifestPackageName || target.workloadName)
                        : deliveryTargetSummary(target, service?.name),
                  }
                })}
              />
            </Form.Item>
            {manifestDelivery ? (
              <Form.Item
                name="manifestRevision"
                label="资源包版本"
                tooltip="留空使用最新已发布版本；选择旧版本将重新预检并创建新的交付计划。"
              >
                <InputNumber
                  min={1}
                  precision={0}
                  placeholder="最新已发布版本"
                  style={{ width: '100%' }}
                />
              </Form.Item>
            ) : (
              <>
                <Form.Item name="buildSourceId" label="构建定义">
                  <Select
                    allowClear
                    options={serviceBuildSourceOptions}
                    onChange={(sourceId) => {
                      const source = application.buildSources?.find((item) => item.id === sourceId)
                      const repositoryRefs = buildRepositoryRefs(source, repositories)
                      const primaryRepositoryRef = repositoryRefs[0]
                      deliveryForm.setFieldsValue({
                        repositoryRefs,
                        refType: primaryRepositoryRef?.refType ?? 'branch',
                        refName: primaryRepositoryRef?.refName ?? 'main',
                        imageTag: source?.defaultTag || application.defaultTag,
                      })
                    }}
                  />
                </Form.Item>
                {selectedBuildRepositoryBindings.length > 0 ? (
                  <div className="soha-application-delivery-repository-refs">
                    <div className="soha-application-delivery-repository-refs__head">
                      <Text strong>运行版本</Text>
                      <Text type="secondary">
                        {`${selectedBuildRepositoryBindings.length} 个源码仓库`}
                      </Text>
                    </div>
                    {selectedBuildRepositoryBindings.map((binding, index) => (
                      <RepositoryRefField
                        key={binding.repositoryId}
                        form={deliveryForm}
                        index={index}
                        binding={binding}
                        repository={repositories.find((item) => item.id === binding.repositoryId)}
                      />
                    ))}
                  </div>
                ) : (
                  <>
                    <Form.Item name="refType" label="版本类型">
                      <Select options={REF_TYPE_OPTIONS} />
                    </Form.Item>
                    <Form.Item name="refName" label="分支 / Tag / Commit">
                      <Input placeholder="main" />
                    </Form.Item>
                  </>
                )}
                <Form.Item name="imageTag" label="镜像 Tag">
                  <Input
                    placeholder={
                      selectedBuildSource?.defaultTag || application.defaultTag || '必填'
                    }
                  />
                </Form.Item>
                <Form.Item
                  name="releaseName"
                  label="发布名称"
                  hidden={deliveryActionKind === 'build'}
                >
                  <Input
                    placeholder={
                      effectiveImageTag ||
                      selectedDeliveryBinding?.applicationEnvironmentId ||
                      'release'
                    }
                  />
                </Form.Item>
                <Form.Item
                  name="containerName"
                  label="容器"
                  hidden={deliveryActionKind === 'build'}
                >
                  <Input placeholder={selectedDeliveryTarget?.containerName || '默认容器'} />
                </Form.Item>
              </>
            )}
          </div>
          <div className="soha-application-delivery-actions__footer">
            <div className="soha-application-delivery-actions__summary">
              {deliveryActionKind !== 'build' && deliveryTargetCapabilityReason ? (
                <ContextFeedback
                  showIcon
                  type="warning"
                  title="当前目标集群限制交付写入"
                  description={deliveryTargetCapabilityReason}
                />
              ) : null}
              {deliveryActionKind === 'build' ? (
                <Text type="secondary">只构建产物，镜像 Tag：{effectiveImageTag || '未设置'}</Text>
              ) : manifestDelivery ? (
                <Text type="secondary">使用资源包中已固定的镜像与环境配置。</Text>
              ) : (
                <Space wrap>
                  <MetadataTag
                    label={
                      selectedDeliveryBinding?.workflowTemplateName ||
                      selectedDeliveryBinding?.workflowTemplate?.name ||
                      '未绑定工作流'
                    }
                  />
                  <MetadataTag
                    label={`${selectedDeliveryBinding?.targetCount ?? 0} 个 Workload 目标`}
                  />
                  <MetadataTag label={`${validationNodeCount} 个测试节点`} />
                  {effectiveImageTag ? (
                    <MetadataTag label={`镜像 Tag ${effectiveImageTag}`} />
                  ) : (
                    <StatusTag value="warning" label="缺少镜像 Tag" />
                  )}
                </Space>
              )}
            </div>
            <Space>
              <Button onClick={onCloseDeliveryAction}>取消</Button>
              <Tooltip title={buildDeployDisabledReason || '按工作流模板执行'}>
                <Button
                  type="primary"
                  icon={<AnimatedIcon name="play-circle" />}
                  disabled={
                    Boolean(manifestLaunch) || deliveryUnknown || !!buildDeployDisabledReason
                  }
                  loading={deliveryActionPending}
                  onClick={() => void onTriggerDeliveryAction(deliveryActionKind)}
                >
                  {deliveryActionLabel}
                </Button>
              </Tooltip>
            </Space>
          </div>
        </Form>
      </Modal>
    </>
  )
}
