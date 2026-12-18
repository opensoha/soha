import { App, Form, Modal, Select, Switch } from 'antd'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { AnimatedIcon } from '@/components/animated-icon'
import { MutationFeedback } from '@/components/request-feedback'
import { deliveryMutations } from '../mutations'
import type {
  ApplicationEnvironment,
  DeliveryEnvironment,
  DeliveryFloorPolicy,
  ReleasePolicy,
} from '../types'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'

export type FloorPolicyFormValues = {
  requirePreflight?: boolean
  requireApproval?: boolean
  requireSignedBundle?: boolean
  requiredTestPlanKeys?: string[]
  requiredTestPlanIds?: string[]
  allowedTestSourceEnvIds?: string[]
}

export function floorPolicyFormValues(policy?: DeliveryFloorPolicy): FloorPolicyFormValues {
  return {
    requirePreflight: Boolean(policy?.requirePreflight),
    requireApproval: Boolean(policy?.requireApproval),
    requireSignedBundle: Boolean(policy?.requireSignedBundle),
    requiredTestPlanKeys: policy?.requiredTestPlanKeys ?? [],
    requiredTestPlanIds: policy?.requiredTestPlanIds ?? [],
    allowedTestSourceEnvIds: policy?.allowedTestSourceEnvIds ?? [],
  }
}

export function floorPolicyFromForm(
  values: FloorPolicyFormValues,
): DeliveryFloorPolicy | undefined {
  const requiredTestPlanKeys = [
    ...new Set(
      (values.requiredTestPlanKeys ?? []).map((item) => item.trim().toLowerCase()).filter(Boolean),
    ),
  ]
  const requiredTestPlanIds = [
    ...new Set((values.requiredTestPlanIds ?? []).map((item) => item.trim()).filter(Boolean)),
  ]
  const allowedTestSourceEnvIds = [
    ...new Set((values.allowedTestSourceEnvIds ?? []).map((item) => item.trim()).filter(Boolean)),
  ]
  const policy: DeliveryFloorPolicy = {
    requirePreflight: Boolean(values.requirePreflight),
    requireApproval: Boolean(values.requireApproval),
    requireSignedBundle: Boolean(values.requireSignedBundle),
    requiredTestPlanKeys,
    requiredTestPlanIds,
    allowedTestSourceEnvIds,
  }
  return policy.requirePreflight ||
    policy.requireApproval ||
    policy.requireSignedBundle ||
    requiredTestPlanKeys.length ||
    requiredTestPlanIds.length ||
    allowedTestSourceEnvIds.length
    ? policy
    : undefined
}

export function mergeFloorPolicies(
  ...policies: Array<DeliveryFloorPolicy | undefined>
): DeliveryFloorPolicy {
  return {
    requirePreflight: policies.some((policy) => policy?.requirePreflight),
    requireApproval: policies.some((policy) => policy?.requireApproval),
    requireSignedBundle: policies.some((policy) => policy?.requireSignedBundle),
    requiredTestPlanKeys: [
      ...new Set(policies.flatMap((policy) => policy?.requiredTestPlanKeys ?? []).filter(Boolean)),
    ],
    requiredTestPlanIds: [
      ...new Set(policies.flatMap((policy) => policy?.requiredTestPlanIds ?? []).filter(Boolean)),
    ],
    allowedTestSourceEnvIds: [
      ...new Set(
        policies.flatMap((policy) => policy?.allowedTestSourceEnvIds ?? []).filter(Boolean),
      ),
    ],
  }
}

export function effectiveEnvironmentFloor({
  floorPolicy,
  bindingPolicy,
  isProduction,
  requiresApproval,
}: {
  floorPolicy?: DeliveryFloorPolicy
  bindingPolicy?: ReleasePolicy
  isProduction?: boolean
  requiresApproval?: boolean
}) {
  const policy = mergeFloorPolicies(floorPolicy, bindingPolicy?.floorPolicy)
  const approvalRequired =
    Boolean(isProduction || requiresApproval || bindingPolicy?.requiresApproval) ||
    Boolean(policy.requireApproval)
  const gates = [
    ...(approvalRequired ? ['人工审批'] : []),
    ...(policy.requirePreflight ? ['预检'] : []),
    ...(policy.requireSignedBundle ? ['签名制品'] : []),
    ...(policy.requiredTestPlanKeys ?? []).map((key) => `测试计划 Key ${key}`),
    ...(policy.requiredTestPlanIds ?? []).map((id) => `测试计划 ${id}`),
  ]
  return {
    active: gates.length > 0,
    policy,
    gates,
  }
}

export function floorPolicySummary(policy?: DeliveryFloorPolicy) {
  const gates = effectiveEnvironmentFloor({ floorPolicy: policy }).gates
  return gates.length ? gates : []
}

export function environmentFloorPayload(
  binding: ApplicationEnvironment,
  floorPolicy: DeliveryFloorPolicy | undefined,
) {
  return {
    expectedUpdatedAt: binding.updatedAt,
    applicationId: binding.applicationId,
    environmentId: binding.environmentId,
    alias: binding.alias,
    clusterId: binding.clusterId,
    namespace: binding.namespace,
    registryId: binding.registryId,
    strategyProfileId: binding.strategyProfileId,
    promotionPolicyId: binding.promotionPolicyId,
    artifactPolicyId: binding.artifactPolicyId,
    workflowTemplateId: binding.workflowTemplateId,
    workflowTemplateVersion: binding.workflowTemplateVersion,
    buildPolicy: binding.buildPolicy,
    releasePolicy: { ...binding.releasePolicy, floorPolicy },
    resourceSelector: binding.resourceSelector,
  }
}

export function FloorPolicyFields({
  scope = 'application_environment',
  allowDisableExistingSignature: _allowDisableExistingSignature = false,
}: {
  scope?: 'platform_environment' | 'application_environment'
  allowDisableExistingSignature?: boolean
} = {}) {
  return (
    <>
      <Form.Item name="requirePreflight" label="必须配置预检" valuePropName="checked">
        <Switch />
      </Form.Item>
      <Form.Item name="requireApproval" label="必须人工审批" valuePropName="checked">
        <Switch />
      </Form.Item>
      <Form.Item
        name="requireSignedBundle"
        label="必须校验签名制品"
        valuePropName="checked"
        extra="发布晋级前使用已登记的 Ed25519 可信公钥验证版本包签名；未签名、未知密钥或验签失败都会阻止晋级。"
      >
        <Switch />
      </Form.Item>
      <Form.Item
        name="requiredTestPlanKeys"
        label="必过测试计划 Key（跨应用稳定标识）"
        extra="例如 smoke、api-regression；应用环境执行时自动解析并冻结为本应用同名已启用测试计划。"
      >
        <Select
          mode="tags"
          tokenSeparators={[',', '，']}
          placeholder="输入测试计划 Key，如 smoke"
        />
      </Form.Item>
      {scope === 'application_environment' ? (
        <>
          <Form.Item
            name="requiredTestPlanIds"
            label="本应用必过测试计划 ID"
            extra="仅应用环境可绑定具体测试计划 ID，输入后回车可配置多个。"
          >
            <Select mode="tags" tokenSeparators={[',', '，']} placeholder="输入测试计划 ID" />
          </Form.Item>
          <Form.Item
            name="allowedTestSourceEnvIds"
            label="允许的晋级测试来源环境 ID"
            extra="可选：显式允许上游测试环境（如 TestA 绑定 ID）的可晋级记录放行本环境同摘要晋级。"
          >
            <Select mode="tags" tokenSeparators={[',', '，']} placeholder="输入上游应用环境 ID" />
          </Form.Item>
        </>
      ) : null}
    </>
  )
}

export function EnvironmentFloorPolicyModal({
  binding,
  onClose,
}: {
  binding: ApplicationEnvironment
  onClose: () => void
}) {
  const { message } = App.useApp()
  const client = useQueryClient()
  const [form] = Form.useForm<FloorPolicyFormValues>()
  const update = useMutation(deliveryMutations.environments.update(client))
  const save = async () => {
    const values = await form.validateFields()
    await update.mutateAsync({
      id: binding.id,
      payload: environmentFloorPayload(binding, floorPolicyFromForm(values)),
    })
    message.success('环境安全下限已保存')
    onClose()
  }
  return (
    <Modal
      open
      title={
        <span>
          <AnimatedIcon name="lock" /> 最低安全下限（Floor Policy）
        </span>
      }
      width={560}
      okText="保存安全下限"
      cancelText="取消"
      confirmLoading={update.isPending}
      onOk={() => void save().catch(() => undefined)}
      onCancel={() => {
        if (!update.isPending) onClose()
      }}
      destroyOnHidden
      style={viewportModalStyle}
      styles={operationModalStyles}
    >
      <MutationFeedback
        operations={[
          {
            mutation: update,
            label: '保存环境安全下限',
            target: `${binding.applicationId}/${binding.environmentId}`,
            receipt: { message: '环境安全下限已保存。' },
          },
        ]}
      />
      <Form
        form={form}
        layout="vertical"
        initialValues={floorPolicyFormValues(binding.releasePolicy?.floorPolicy)}
      >
        <FloorPolicyFields
          scope="application_environment"
          allowDisableExistingSignature={Boolean(
            binding.releasePolicy?.floorPolicy?.requireSignedBundle,
          )}
        />
      </Form>
    </Modal>
  )
}

export function EnvironmentFloorPolicyTags({
  policy,
  bindingPolicy,
  environment,
}: {
  policy?: DeliveryFloorPolicy
  bindingPolicy?: ReleasePolicy
  environment?: Pick<DeliveryEnvironment, 'floorPolicy' | 'isProduction' | 'requiresApproval'>
}) {
  const gates = effectiveEnvironmentFloor({
    floorPolicy: policy ?? environment?.floorPolicy,
    bindingPolicy,
    isProduction: environment?.isProduction,
    requiresApproval: environment?.requiresApproval,
  }).gates
  if (!gates.length) return <span>-</span>
  return (
    <span aria-label="环境安全下限">
      <AnimatedIcon name="lock" style={{ marginRight: 4 }} /> {gates.join('、')}
    </span>
  )
}
