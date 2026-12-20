import { useMemo, useState } from 'react'
import { App, Button, Form, Input, Select, Space, Switch, Tag, Typography } from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementIconButton } from '@/components/management-list'
import { MutationFeedback } from '@/components/request-feedback'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { tableColumnPresets } from '@/utils/table-columns'
import { DeliveryTable } from '../delivery-table'
import { DeliveryFormInspector } from '../shared/delivery-form-inspector'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import type { DeliveryRunnerIdentity, DeliveryRunnerIdentityInput } from '../types'

const { Text } = Typography

type RunnerIdentityFormValues = {
  agentId: string
  displayName?: string
  trustedLabels?: Array<{ key?: string; value?: string }>
  allowSecretLease?: boolean
  allowedSecretPurposes?: string[]
  enabled?: boolean
  notes?: string
}

function RunnerIdentityModal({ onClose }: { onClose: () => void }) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [form] = Form.useForm<RunnerIdentityFormValues>()
  const save = useMutation(deliveryMutations.runnerIdentities.upsert(queryClient))

  const submit = async () => {
    const values = await form.validateFields()
    const trustedLabels = Object.fromEntries(
      (values.trustedLabels ?? []).flatMap((label) => {
        const key = label.key?.trim()
        const value = label.value?.trim()
        return key && value ? [[key, value]] : []
      }),
    )
    const input: DeliveryRunnerIdentityInput = {
      displayName: values.displayName?.trim() || undefined,
      trustedLabels,
      allowSecretLease: Boolean(values.allowSecretLease),
      allowedSecretPurposes: values.allowedSecretPurposes
        ?.map((item) => item.trim())
        .filter(Boolean),
      enabled: values.enabled ?? true,
      notes: values.notes?.trim() || undefined,
    }
    await save.mutateAsync({ agentId: values.agentId.trim(), input })
    message.success('可信运行器身份已保存')
    onClose()
  }

  return (
    <DeliveryFormInspector
      open
      width={560}
      title="登记可信运行器"
      submitLabel="保存运行器"
      submitting={save.isPending}
      onSubmit={() => void submit().catch(() => undefined)}
      onClose={onClose}
    >
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        <MutationFeedback
          operations={[
            {
              mutation: save,
              label: '保存可信运行器身份',
              receipt: { message: '可信运行器身份已保存。' },
            },
          ]}
        />
        <Form
          form={form}
          layout="vertical"
          initialValues={{ enabled: true, allowSecretLease: false, trustedLabels: [] }}
        >
          <Form.Item
            name="agentId"
            label="Agent ID"
            rules={[{ required: true, message: '请输入运行器 Agent ID' }]}
          >
            <Input placeholder="runner-agent-id" />
          </Form.Item>
          <Form.Item name="displayName" label="显示名称">
            <Input placeholder="macOS 签名运行器" />
          </Form.Item>
          <Form.List name="trustedLabels">
            {(fields, { add, remove }) => (
              <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                <Space style={{ width: '100%', justifyContent: 'space-between' }}>
                  <Text strong>可信能力标签</Text>
                  <Button size="small" icon={<AnimatedIcon name="plus" />} onClick={() => add({})}>
                    添加标签
                  </Button>
                </Space>
                {fields.map((field) => (
                  <Space key={field.key} align="start" style={{ width: '100%' }}>
                    <Form.Item
                      name={[field.name, 'key']}
                      rules={[{ required: true, message: '请输入标签键' }]}
                      style={{ marginBottom: 8 }}
                    >
                      <Input placeholder="os" style={{ width: 180 }} />
                    </Form.Item>
                    <Form.Item
                      name={[field.name, 'value']}
                      rules={[{ required: true, message: '请输入标签值' }]}
                      style={{ marginBottom: 8 }}
                    >
                      <Input placeholder="darwin" style={{ width: 220 }} />
                    </Form.Item>
                    <ManagementIconButton
                      aria-label="移除能力标签"
                      danger
                      icon={<AnimatedIcon name="trash-2" />}
                      tooltip="移除能力标签"
                      onClick={() => remove(field.name)}
                    />
                  </Space>
                ))}
              </Space>
            )}
          </Form.List>
          <Form.Item
            name="allowSecretLease"
            label="允许 SecretLease"
            valuePropName="checked"
            extra="仅对管理员登记的可信运行器签发构建签名密钥。"
          >
            <Switch />
          </Form.Item>
          <Form.Item name="allowedSecretPurposes" label="允许的密钥用途">
            <Select
              mode="tags"
              tokenSeparators={[',', '，']}
              placeholder="如 artifact_signing"
            />
          </Form.Item>
          <Form.Item name="notes" label="备注">
            <Input.TextArea rows={3} placeholder="登记来源、责任团队或轮换说明" />
          </Form.Item>
          <Form.Item name="enabled" label="启用" valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Space>
    </DeliveryFormInspector>
  )
}

export function DeliveryRunnersPage() {
  const { message, modal } = App.useApp()
  const queryClient = useQueryClient()
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data
  const canUpdateRunner = hasPermission(snapshot, 'settings.system-integrations.update')
  const canDeleteRunner = hasPermission(snapshot, 'settings.system-integrations.delete')

  const [search, setSearch] = useState('')
  const [runnerModalOpen, setRunnerModalOpen] = useState(false)
  const runnersQuery = useQuery(deliveryQueries.runnerIdentities.list())
  const filteredRunners = useMemo(() => {
    const rows = runnersQuery.data ?? []
    const normalized = search.trim().toLowerCase()
    if (!normalized) return rows
    return rows.filter((runner) =>
      [
        runner.displayName,
        runner.agentId,
        ...Object.entries(runner.trustedLabels ?? {}).map(([k, v]) => `${k}=${v}`),
        ...(runner.allowedSecretPurposes ?? []),
      ].some((value) => value?.toLowerCase().includes(normalized)),
    )
  }, [runnersQuery.data, search])
  const removeRunner = useMutation(deliveryMutations.runnerIdentities.delete(queryClient))

  const confirmRunnerDelete = (runner: DeliveryRunnerIdentity) => {
    modal.confirm({
      title: `删除可信运行器 ${runner.displayName || runner.agentId}？`,
      content: '删除后该 Agent 不再被信任运行签名或获取 SecretLease。',
      okText: '删除运行器',
      okButtonProps: { danger: true },
      cancelText: '取消',
      onOk: async () => {
        await removeRunner.mutateAsync(runner.agentId)
        message.success('可信运行器已删除')
      },
    })
  }

  return (
    <div className="soha-page">
      <DeliveryTable
        rowKey="id"
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: '搜索运行器、Agent ID、标签或用途',
            }}
          />
        }
        toolbarSummary={`共 ${filteredRunners.length} 个`}
        dataSource={filteredRunners}
        loading={runnersQuery.isLoading}
        refreshing={runnersQuery.isFetching}
        onRefresh={() => runnersQuery.refetch()}
        isError={runnersQuery.isError}
        error={runnersQuery.error}
        hasReadData={runnersQuery.data !== undefined}
        errorDescription="暂时无法读取可信运行器身份。"
        onRetry={() => runnersQuery.refetch()}
        primaryActions={
          canUpdateRunner ? (
            <Button
              type="primary"
              icon={<AnimatedIcon name="plus" />}
              onClick={() => setRunnerModalOpen(true)}
            >
              登记运行器
            </Button>
          ) : null
        }
        columns={[
          {
            title: '运行器',
            key: 'runner',
            width: 240,
            sorter: (a: DeliveryRunnerIdentity, b: DeliveryRunnerIdentity) =>
              (a.displayName || a.agentId).localeCompare(b.displayName || b.agentId),
            render: (_: unknown, runner: DeliveryRunnerIdentity) => (
              <Space orientation="vertical" size={2}>
                <Text strong ellipsis={{ tooltip: true }}>
                  {runner.displayName || runner.agentId}
                </Text>
                <Text type="secondary" ellipsis={{ tooltip: true }}>
                  {runner.agentId}
                </Text>
              </Space>
            ),
          },
          {
            title: '可信标签',
            dataIndex: 'trustedLabels',
            sorter: (a: DeliveryRunnerIdentity, b: DeliveryRunnerIdentity) =>
              Object.keys(a.trustedLabels ?? {}).length -
              Object.keys(b.trustedLabels ?? {}).length,
            render: (labels: DeliveryRunnerIdentity['trustedLabels']) =>
              Object.entries(labels ?? {}).length ? (
                <Space size={4} wrap>
                  {Object.entries(labels).map(([key, value]) => (
                    <Tag key={key}>{`${key}=${value}`}</Tag>
                  ))}
                </Space>
              ) : (
                '-'
              ),
          },
          {
            title: 'SecretLease',
            dataIndex: 'allowSecretLease',
            width: 130,
            render: (value: boolean) => (
              <Tag color={value ? 'success' : 'default'}>{value ? '允许' : '禁止'}</Tag>
            ),
          },
          {
            title: '用途',
            dataIndex: 'allowedSecretPurposes',
            width: 220,
            sorter: (a: DeliveryRunnerIdentity, b: DeliveryRunnerIdentity) =>
              (a.allowedSecretPurposes?.length ?? 0) - (b.allowedSecretPurposes?.length ?? 0),
            render: (values?: string[]) =>
              values?.length ? (
                <Space size={4} wrap>
                  {values.map((value) => (
                    <Tag key={value}>{value}</Tag>
                  ))}
                </Space>
              ) : (
                '-'
              ),
          },
          {
            title: '状态',
            dataIndex: 'enabled',
            width: 100,
            render: (value: boolean) => (
              <Tag color={value ? 'success' : 'default'}>{value ? '启用' : '停用'}</Tag>
            ),
          },
          {
            ...tableColumnPresets.action,
            title: '操作',
            dataIndex: 'id',
            render: (_: string, runner: DeliveryRunnerIdentity) =>
              canDeleteRunner ? (
                <TableRowActionMenu
                  targetLabel={runner.displayName || runner.agentId}
                  items={[
                    {
                      key: 'delete',
                      label: '删除可信运行器',
                      danger: true,
                      icon: <AnimatedIcon name="trash-2" />,
                      onClick: () => confirmRunnerDelete(runner),
                    },
                  ]}
                />
              ) : (
                <Text type="secondary">只读</Text>
              ),
          },
        ]}
      />
      {runnerModalOpen ? <RunnerIdentityModal onClose={() => setRunnerModalOpen(false)} /> : null}
    </div>
  )
}
