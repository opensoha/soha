import { App, Form, Modal, Select, Switch } from 'antd'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { LockOutlined } from '@ant-design/icons'
import { MutationFeedback } from '@/components/request-feedback'
import { deliveryMutations } from '../mutations'
import type {
  ApplicationEnvironment,
  DeliveryEnvironment,
  DeliveryFloorPolicy,
  ReleasePolicy,
} from '../types'

export type FloorPolicyFormValues = {
  requirePreflight?: boolean
  requireApproval?: boolean
  requireSignedBundle?: boolean
  requiredTestPlanIds?: string[]
}

export function floorPolicyFormValues(policy?: DeliveryFloorPolicy): FloorPolicyFormValues {
  return {
    requirePreflight: Boolean(policy?.requirePreflight),
    requireApproval: Boolean(policy?.requireApproval),
    requireSignedBundle: Boolean(policy?.requireSignedBundle),
    requiredTestPlanIds: policy?.requiredTestPlanIds ?? [],
  }
}

export function floorPolicyFromForm(
  values: FloorPolicyFormValues,
): DeliveryFloorPolicy | undefined {
  const requiredTestPlanIds = [
    ...new Set((values.requiredTestPlanIds ?? []).map((item) => item.trim()).filter(Boolean)),
  ]
  const policy: DeliveryFloorPolicy = {
    requirePreflight: Boolean(values.requirePreflight),
    requireApproval: Boolean(values.requireApproval),
    requireSignedBundle: Boolean(values.requireSignedBundle),
    requiredTestPlanIds,
  }
  return policy.requirePreflight ||
    policy.requireApproval ||
    policy.requireSignedBundle ||
    requiredTestPlanIds.length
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
    requiredTestPlanIds: [
      ...new Set(policies.flatMap((policy) => policy?.requiredTestPlanIds ?? []).filter(Boolean)),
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

export function FloorPolicyFields() {
  return (
    <>
      <Form.Item name="requirePreflight" label="必须配置预检" valuePropName="checked">
        <Switch />
      </Form.Item>
      <Form.Item name="requireApproval" label="必须人工审批" valuePropName="checked">
        <Switch />
      </Form.Item>
      <Form.Item name="requireSignedBundle" label="必须校验签名制品" valuePropName="checked">
        <Switch />
      </Form.Item>
      <Form.Item
        name="requiredTestPlanIds"
        label="必过测试计划 ID"
        extra="输入测试计划 ID 后回车，可配置多个。"
      >
        <Select mode="tags" tokenSeparators={[',', '，']} placeholder="输入测试计划 ID" />
      </Form.Item>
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
          <LockOutlined /> 最低安全下限（Floor Policy）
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
        <FloorPolicyFields />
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
      <LockOutlined style={{ marginRight: 4 }} /> {gates.join('、')}
    </span>
  )
}
