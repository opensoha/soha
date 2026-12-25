import { useMemo, useState } from 'react'
import { App, Button, Form, Input, Space, Switch, Tag, Typography } from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatedIcon } from '@/components/animated-icon'
import { MutationFeedback } from '@/components/request-feedback'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import { DeliveryTable } from '../delivery-table'
import { DeliveryFormInspector } from '../shared/delivery-form-inspector'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import type { DeliverySigningKey, DeliverySigningKeyInput } from '../types'

const { Text } = Typography

type SigningKeyFormValues = DeliverySigningKeyInput

function SigningKeyModal({
  canCreateGlobalKey,
  onClose,
}: {
  canCreateGlobalKey: boolean
  onClose: () => void
}) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [form] = Form.useForm<SigningKeyFormValues>()
  const create = useMutation(deliveryMutations.signingKeys.create(queryClient))

  const submit = async () => {
    const values = await form.validateFields()
    await create.mutateAsync({
      ...values,
      keyId: values.keyId.trim(),
      name: values.name.trim(),
      publicKeyPem: values.publicKeyPem.trim(),
      applicationId: values.applicationId?.trim() || undefined,
      algorithm: 'ed25519',
      enabled: values.enabled ?? true,
    })
    message.success('Ed25519 验签公钥已登记')
    onClose()
  }

  return (
    <DeliveryFormInspector
      open
      width={560}
      title="登记 Ed25519 验签公钥"
      submitLabel="登记公钥"
      submitting={create.isPending}
      onSubmit={() => void submit().catch(() => undefined)}
      onClose={onClose}
    >
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        <MutationFeedback
          operations={[
            {
              mutation: create,
              label: '登记 Ed25519 验签公钥',
              receipt: { message: 'Ed25519 验签公钥已登记。' },
            },
          ]}
        />
        <Form form={form} layout="vertical" initialValues={{ algorithm: 'ed25519', enabled: true }}>
          <Form.Item
            name="keyId"
            label="Key ID"
            rules={[{ required: true, message: '请输入密钥 ID' }]}
          >
            <Input placeholder="release-signing-2026" />
          </Form.Item>
          <Form.Item
            name="name"
            label="显示名称"
            rules={[{ required: true, message: '请输入密钥名称' }]}
          >
            <Input placeholder="生产版本包签名公钥" />
          </Form.Item>
          <Form.Item
            name="applicationId"
            label="应用范围"
            rules={
              canCreateGlobalKey
                ? undefined
                : [{ required: true, message: '仅拥有平台集成创建权限时可留空登记全局公钥' }]
            }
            extra={
              canCreateGlobalKey
                ? '留空表示平台级全局验签公钥，填写应用 ID 则仅对该应用生效。'
                : '当前账户仅可登记应用级验签公钥，请指定目标应用 ID。'
            }
          >
            <Input
              placeholder={canCreateGlobalKey ? '留空表示平台级可信公钥' : '请输入应用 ID'}
            />
          </Form.Item>
          <Form.Item name="algorithm" hidden>
            <Input />
          </Form.Item>
          <Form.Item
            name="publicKeyPem"
            label="Ed25519 公钥 PEM"
            rules={[{ required: true, message: '请输入公钥 PEM' }]}
          >
            <Input.TextArea
              rows={8}
              spellCheck={false}
              placeholder="-----BEGIN PUBLIC KEY-----"
              style={{ fontFamily: 'monospace' }}
            />
          </Form.Item>
          <Form.Item name="enabled" label="启用" valuePropName="checked">
            <Switch />
          </Form.Item>
        </Form>
      </Space>
    </DeliveryFormInspector>
  )
}

export function DeliverySigningKeysPage() {
  const { message, modal } = App.useApp()
  const queryClient = useQueryClient()
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data
  const canCreateGlobalSigningKey = hasPermission(snapshot, 'settings.system-integrations.create')
  const canCreateAppSigningKey = hasPermission(snapshot, 'delivery.application-environments.create')
  const canCreateSigningKey = canCreateGlobalSigningKey || canCreateAppSigningKey
  const canDeleteGlobalSigningKey = hasPermission(snapshot, 'settings.system-integrations.delete')
  const canDeleteAppSigningKey = hasPermission(snapshot, 'delivery.application-environments.delete')

  const [search, setSearch] = useState('')
  const [signingKeyModalOpen, setSigningKeyModalOpen] = useState(false)
  const signingKeysQuery = useQuery(deliveryQueries.signingKeys.list())
  const filteredSigningKeys = useMemo(() => {
    const rows = signingKeysQuery.data ?? []
    const normalized = search.trim().toLowerCase()
    if (!normalized) return rows
    return rows.filter((key) =>
      [key.name, key.keyId, key.applicationId || '平台级', key.algorithm].some((value) =>
        value?.toLowerCase().includes(normalized),
      ),
    )
  }, [signingKeysQuery.data, search])
  const removeSigningKey = useMutation(deliveryMutations.signingKeys.delete(queryClient))

  const confirmSigningKeyDelete = (key: DeliverySigningKey) => {
    modal.confirm({
      title: `删除验签公钥 ${key.name}？`,
      content: '删除后使用该 Key ID 的历史签名将失去可信验签依据。',
      okText: '删除公钥',
      okButtonProps: { danger: true },
      cancelText: '取消',
      onOk: async () => {
        await removeSigningKey.mutateAsync(key.keyId)
        message.success('Ed25519 验签公钥已删除')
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
              placeholder: '搜索公钥名称、Key ID、范围或算法',
            }}
          />
        }
        toolbarSummary={`共 ${filteredSigningKeys.length} 个`}
        dataSource={filteredSigningKeys}
        loading={signingKeysQuery.isLoading}
        refreshing={signingKeysQuery.isFetching}
        onRefresh={() => signingKeysQuery.refetch()}
        isError={signingKeysQuery.isError}
        error={signingKeysQuery.error}
        hasReadData={signingKeysQuery.data !== undefined}
        errorDescription="暂时无法读取 Ed25519 验签公钥。"
        onRetry={() => signingKeysQuery.refetch()}
        primaryActions={
          canCreateSigningKey ? (
            <Button
              type="primary"
              icon={<AnimatedIcon name="key" />}
              onClick={() => setSigningKeyModalOpen(true)}
            >
              登记验签公钥
            </Button>
          ) : null
        }
        columns={[
          {
            title: '公钥',
            key: 'key',
            width: 260,
            sorter: (a: DeliverySigningKey, b: DeliverySigningKey) =>
              (a.name || a.keyId).localeCompare(b.name || b.keyId),
            render: (_: unknown, key: DeliverySigningKey) => (
              <Space orientation="vertical" size={2}>
                <Text strong ellipsis={{ tooltip: true }}>
                  {key.name}
                </Text>
                <Text code ellipsis={{ tooltip: true }}>
                  {key.keyId}
                </Text>
              </Space>
            ),
          },
          {
            title: '应用范围',
            dataIndex: 'applicationId',
            width: 180,
            render: (value?: string) => value || '平台级',
          },
          {
            title: '算法',
            dataIndex: 'algorithm',
            width: 110,
            render: (value: string) => <Tag color="blue">{value.toUpperCase()}</Tag>,
          },
          {
            title: '公钥材料',
            dataIndex: 'publicKeyPem',
            width: 280,
            render: (value: string) => (
              <Text code copyable={{ text: value }} ellipsis={{ tooltip: true }}>
                {value
                  .replace(/-----[^-]+-----/g, '')
                  .replace(/\s+/g, '')
                  .slice(0, 36)}
              </Text>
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
            ...tableColumnPresets.datetime,
            title: '更新时间',
            dataIndex: 'updatedAt',
            render: (value: string) => formatDateTime(value),
          },
          {
            ...tableColumnPresets.action,
            title: '操作',
            dataIndex: 'id',
            render: (_: string, key: DeliverySigningKey) => {
              const canDeleteKey = key.applicationId
                ? canDeleteAppSigningKey
                : canDeleteGlobalSigningKey
              return canDeleteKey ? (
                <TableRowActionMenu
                  targetLabel={key.name}
                  items={[
                    {
                      key: 'delete',
                      label: '删除验签公钥',
                      danger: true,
                      icon: <AnimatedIcon name="trash-2" />,
                      onClick: () => confirmSigningKeyDelete(key),
                    },
                  ]}
                />
              ) : (
                <Text type="secondary">只读</Text>
              )
            },
          },
        ]}
      />
      {signingKeyModalOpen ? (
        <SigningKeyModal
          canCreateGlobalKey={canCreateGlobalSigningKey}
          onClose={() => setSigningKeyModalOpen(false)}
        />
      ) : null}
    </div>
  )
}
