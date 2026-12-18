import { Suspense, lazy, useMemo, useState } from 'react'
import {
  App,
  Button,
  Empty,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Spin,
  Switch,
  Tabs,
  Tag,
  Typography,
} from 'antd'
import { Link, useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatedIcon } from '@/components/animated-icon'
import { useI18n } from '@/i18n'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { ManagementIconButton } from '@/components/management-list'
import { MutationFeedback } from '@/components/request-feedback'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { DeliveryTable } from '../delivery-table'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import type {
  DeliveryRunnerIdentity,
  DeliveryRunnerIdentityInput,
  DeliverySigningKey,
  DeliverySigningKeyInput,
} from '../types'
import { formatDateTime } from '@/utils/time'
import { tableColumnPresets } from '@/utils/table-columns'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'

const EnvironmentCatalogPage = lazy(() =>
  import('../environments/catalog-page').then((module) => ({
    default: module.EnvironmentCatalogPage,
  })),
)
const RegistriesPage = lazy(() =>
  import('../registries/page').then((module) => ({ default: module.RegistriesPage })),
)

const { Text } = Typography

const loadingFallback = (
  <div style={{ padding: 48, textAlign: 'center' }}>
    <Spin />
  </div>
)

function StorageGuidance({
  english,
  canOpenSettings,
}: {
  english: boolean
  canOpenSettings: boolean
}) {
  return (
    <Empty
      image={Empty.PRESENTED_IMAGE_SIMPLE}
      description={
        <Space orientation="vertical" size={8}>
          <Text>
            {english
              ? 'No artifact storage integration is configured yet.'
              : '当前尚未接入制品对象存储。'}
          </Text>
          <Text type="secondary">
            {english
              ? 'Configure S3-compatible object storage in the system software settings before publishing artifacts.'
              : '发布制品前，请先在系统软件存储设置中配置兼容 S3 的对象存储。'}
          </Text>
        </Space>
      }
    >
      {canOpenSettings ? (
        <Link to="/internal-workbench/software">
          <Button type="primary">{english ? 'Open storage settings' : '前往系统存储设置'}</Button>
        </Link>
      ) : null}
    </Empty>
  )
}

type RunnerIdentityFormValues = {
  agentId: string
  displayName?: string
  trustedLabels?: Array<{ key?: string; value?: string }>
  allowSecretLease?: boolean
  allowedSecretPurposes?: string[]
  enabled?: boolean
  notes?: string
}

type SigningKeyFormValues = DeliverySigningKeyInput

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
    <Modal
      open
      width={720}
      title="登记可信运行器"
      okText="保存运行器"
      cancelText="取消"
      confirmLoading={save.isPending}
      destroyOnHidden
      onOk={() => void submit().catch(() => undefined)}
      onCancel={() => {
        if (!save.isPending) onClose()
      }}
      style={viewportModalStyle}
      styles={operationModalStyles}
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
    </Modal>
  )
}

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
    <Modal
      open
      width={720}
      title="登记 Ed25519 验签公钥"
      okText="登记公钥"
      cancelText="取消"
      confirmLoading={create.isPending}
      destroyOnHidden
      onOk={() => void submit().catch(() => undefined)}
      onCancel={() => {
        if (!create.isPending) onClose()
      }}
      style={viewportModalStyle}
      styles={operationModalStyles}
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
    </Modal>
  )
}

function RunnerPoolView({
  canCreateSigningKey,
  canCreateGlobalSigningKey,
  canUpdateRunner,
  canDeleteRunner,
  canDeleteGlobalSigningKey,
  canDeleteAppSigningKey,
}: {
  canCreateSigningKey: boolean
  canCreateGlobalSigningKey: boolean
  canUpdateRunner: boolean
  canDeleteRunner: boolean
  canDeleteGlobalSigningKey: boolean
  canDeleteAppSigningKey: boolean
}) {
  const { message, modal } = App.useApp()
  const queryClient = useQueryClient()
  const [runnerModalOpen, setRunnerModalOpen] = useState(false)
  const [signingKeyModalOpen, setSigningKeyModalOpen] = useState(false)
  const runnersQuery = useQuery(deliveryQueries.runnerIdentities.list())
  const signingKeysQuery = useQuery(deliveryQueries.signingKeys.list())
  const removeRunner = useMutation(deliveryMutations.runnerIdentities.delete(queryClient))
  const removeSigningKey = useMutation(deliveryMutations.signingKeys.delete(queryClient))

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
    <Space orientation="vertical" size={24} style={{ width: '100%' }}>
      <Space orientation="vertical" size={8} style={{ width: '100%' }}>
        <Space style={{ width: '100%', justifyContent: 'space-between' }} wrap>
          <Text strong>可信运行器身份</Text>
          {canUpdateRunner ? (
            <Button type="primary" icon={<AnimatedIcon name="plus" />} onClick={() => setRunnerModalOpen(true)}>
              登记运行器
            </Button>
          ) : null}
        </Space>
        <DeliveryTable
          rowKey="id"
          dataSource={runnersQuery.data ?? []}
          loading={runnersQuery.isLoading}
          refreshing={runnersQuery.isFetching}
          onRefresh={() => runnersQuery.refetch()}
          isError={runnersQuery.isError}
          error={runnersQuery.error}
          hasReadData={runnersQuery.data !== undefined}
          errorDescription="暂时无法读取可信运行器身份。"
          onRetry={() => runnersQuery.refetch()}
          columns={[
            {
              title: '运行器',
              key: 'runner',
              width: 240,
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
      </Space>
      <Space orientation="vertical" size={8} style={{ width: '100%' }}>
        <Space style={{ width: '100%', justifyContent: 'space-between' }} wrap>
          <Text strong>Ed25519 验签公钥</Text>
          {canCreateSigningKey ? (
            <Button
              type="primary"
              icon={<AnimatedIcon name="key" />}
              onClick={() => setSigningKeyModalOpen(true)}
            >
              登记验签公钥
            </Button>
          ) : null}
        </Space>
        <DeliveryTable
          rowKey="id"
          dataSource={signingKeysQuery.data ?? []}
          loading={signingKeysQuery.isLoading}
          refreshing={signingKeysQuery.isFetching}
          onRefresh={() => signingKeysQuery.refetch()}
          isError={signingKeysQuery.isError}
          error={signingKeysQuery.error}
          hasReadData={signingKeysQuery.data !== undefined}
          errorDescription="暂时无法读取 Ed25519 验签公钥。"
          onRetry={() => signingKeysQuery.refetch()}
          columns={[
            {
              title: '公钥',
              key: 'key',
              width: 260,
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
      </Space>
      {runnerModalOpen ? <RunnerIdentityModal onClose={() => setRunnerModalOpen(false)} /> : null}
      {signingKeyModalOpen ? (
        <SigningKeyModal
          canCreateGlobalKey={canCreateGlobalSigningKey}
          onClose={() => setSigningKeyModalOpen(false)}
        />
      ) : null}
    </Space>
  )
}

export function InfrastructureHub() {
  const { localeCode } = useI18n()
  const english = localeCode === 'en_US'
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data
  const canViewEnvironments = hasPermission(snapshot, 'delivery.application-environments.view')
  const canViewRegistries = hasPermission(snapshot, 'delivery.registries.view')
  const canViewIntegrations = hasPermission(snapshot, 'settings.system-integrations.view')
  const canCreateGlobalSigningKey = hasPermission(snapshot, 'settings.system-integrations.create')
  const canCreateAppSigningKey = hasPermission(snapshot, 'delivery.application-environments.create')
  const canCreateSigningKey = canCreateGlobalSigningKey || canCreateAppSigningKey
  const canUpdateRunner = hasPermission(snapshot, 'settings.system-integrations.update')
  const canDeleteRunner = hasPermission(snapshot, 'settings.system-integrations.delete')
  const canDeleteGlobalSigningKey = canDeleteRunner
  const canDeleteAppSigningKey = hasPermission(snapshot, 'delivery.application-environments.delete')
  const canOpenStorageSettings = hasPermission(snapshot, 'software.package.view')
  const [searchParams, setSearchParams] = useSearchParams()

  const tabs = useMemo(
    () => [
      {
        key: 'environments' as const,
        label: english ? 'Environments' : '环境目录',
        visible: canViewEnvironments,
        render: () => <EnvironmentCatalogPage />,
      },
      {
        key: 'registries' as const,
        label: english ? 'Registries' : '镜像仓库',
        visible: canViewRegistries,
        render: () => <RegistriesPage />,
      },
      {
        key: 'storage' as const,
        label: english ? 'Artifact Storage' : '制品存储',
        visible: canViewEnvironments || canViewRegistries,
        render: () => (
          <StorageGuidance english={english} canOpenSettings={canOpenStorageSettings} />
        ),
      },
      {
        key: 'runners' as const,
        label: english ? 'Runner Pools' : '运行器池',
        visible: canViewEnvironments || canViewRegistries || canViewIntegrations,
        render: () => (
          <RunnerPoolView
            canCreateSigningKey={canCreateSigningKey}
            canCreateGlobalSigningKey={canCreateGlobalSigningKey}
            canUpdateRunner={canUpdateRunner}
            canDeleteRunner={canDeleteRunner}
            canDeleteGlobalSigningKey={canDeleteGlobalSigningKey}
            canDeleteAppSigningKey={canDeleteAppSigningKey}
          />
        ),
      },
    ],
    [
      canCreateGlobalSigningKey,
      canCreateSigningKey,
      canDeleteAppSigningKey,
      canDeleteGlobalSigningKey,
      canDeleteRunner,
      canOpenStorageSettings,
      canUpdateRunner,
      canViewEnvironments,
      canViewIntegrations,
      canViewRegistries,
      english,
    ],
  )

  const visibleTabs = tabs.filter((tab) => tab.visible)
  const requestedView = searchParams.get('view')?.trim()
  const activeTab =
    visibleTabs.find((tab) => tab.key === requestedView) ?? visibleTabs[0] ?? undefined

  const changeView = (key: string) => {
    const next = new URLSearchParams(searchParams)
    if (visibleTabs[0]?.key === key) {
      next.delete('view')
    } else {
      next.set('view', key)
    }
    setSearchParams(next, { replace: true })
  }

  if (permissionQuery.isLoading) {
    return loadingFallback
  }

  if (!activeTab) {
    return (
      <Empty
        image={Empty.PRESENTED_IMAGE_SIMPLE}
        description={english ? 'No infrastructure permissions yet' : '当前没有可访问的基础设施能力'}
      />
    )
  }

  return (
    <Tabs
      activeKey={activeTab.key}
      className="soha-resource-tabs"
      destroyOnHidden
      onChange={changeView}
      items={visibleTabs.map((tab) => ({
        key: tab.key,
        label: tab.label,
        children: <Suspense fallback={loadingFallback}>{tab.render()}</Suspense>,
      }))}
    />
  )
}
