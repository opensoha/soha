import { App, Form, Input, Modal, Select, Space, Typography } from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { MutationFeedback, ReadFeedback } from '@/components/request-feedback'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import type { ReleaseBundle } from '../types'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'

const { Text } = Typography

type PromoteBundleForm = {
  targetApplicationEnvironmentId: string
  version?: string
  reason?: string
}

export function PromoteBundleModal({
  bundle,
  onClose,
}: {
  bundle: ReleaseBundle
  onClose: () => void
}) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [form] = Form.useForm<PromoteBundleForm>()
  const environmentsQuery = useQuery({
    ...deliveryQueries.environments.list(),
    select: (environments) =>
      environments.filter(
        (environment) =>
          environment.applicationId === bundle.applicationId &&
          environment.id !== bundle.applicationEnvironmentId,
      ),
  })
  const promote = useMutation(deliveryMutations.releaseBundles.promote(queryClient))

  const submit = async () => {
    const values = await form.validateFields()
    await promote.mutateAsync({
      id: bundle.id,
      input: {
        targetApplicationEnvironmentId: values.targetApplicationEnvironmentId,
        ...(values.version?.trim() ? { version: values.version.trim() } : {}),
        ...(values.reason?.trim() ? { reason: values.reason.trim() } : {}),
      },
    })
    message.success('同清单版本包已晋级')
    onClose()
  }

  return (
    <Modal
      open
      width={620}
      title={`同清单晋级 · ${bundle.version}`}
      okText="确认晋级"
      cancelText="取消"
      confirmLoading={promote.isPending}
      destroyOnHidden
      onOk={() => void submit().catch(() => undefined)}
      onCancel={() => {
        if (!promote.isPending) onClose()
      }}
      style={viewportModalStyle}
      styles={operationModalStyles}
    >
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        <Space orientation="vertical" size={2} style={{ width: '100%' }}>
          <Text strong>不可变清单</Text>
          <Text
            code
            copyable={{ text: bundle.manifestDigest || bundle.artifactDigest || bundle.id }}
          >
            {bundle.manifestDigest || bundle.artifactDigest || bundle.id}
          </Text>
          <Text type="secondary">目标环境沿用同一清单、构建溯源与验签结论。</Text>
        </Space>
        <MutationFeedback
          operations={[
            {
              mutation: promote,
              label: '同清单晋级',
              target: `${bundle.applicationId}/${bundle.version}`,
              receipt: { message: '同清单版本包已晋级。' },
            },
          ]}
        />
        <ReadFeedback query={environmentsQuery} label="目标应用环境" />
        <Form form={form} layout="vertical">
          <Form.Item
            name="targetApplicationEnvironmentId"
            label="目标应用环境"
            rules={[{ required: true, message: '请选择同应用的目标环境' }]}
          >
            <Select
              showSearch={{ optionFilterProp: 'label' }}
              loading={environmentsQuery.isFetching}
              options={(environmentsQuery.data ?? []).map((environment) => ({
                value: environment.id,
                label:
                  environment.alias ||
                  environment.environmentKey ||
                  environment.environmentId ||
                  environment.id,
              }))}
            />
          </Form.Item>
          <Form.Item name="version" label="目标版本标识">
            <Input placeholder="留空由服务端生成" />
          </Form.Item>
          <Form.Item name="reason" label="晋级原因">
            <Input.TextArea rows={3} placeholder="记录复用的验证结论或发布时间窗口" />
          </Form.Item>
        </Form>
      </Space>
    </Modal>
  )
}
