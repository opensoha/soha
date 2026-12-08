import { AdminTable } from '@/components/admin-table'
import { scrollableModalBodyStyle, viewportModalStyle } from '@/components/modal-styles'
import { ReadFeedback } from '@/components/request-feedback'
import { useSplitCardDrawerStore } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import {
  createS3StorageIntegration,
  inferS3StoragePreset,
  isValidS3StorageEndpoint,
  PluginStorageConnections,
  s3StorageFormValues,
  systemIntegrationMutations,
  systemIntegrationQueries,
  updateS3StorageIntegration,
  type S3StorageFormValues,
  type S3StoragePreset,
  type SystemIntegration,
  type SystemIntegrationCategory,
} from '@/features/settings'
import { localeText, useI18n } from '@/i18n'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import {
  DeleteOutlined,
  EditOutlined,
  HddOutlined,
  LayoutOutlined,
  PlusOutlined,
  QuestionCircleOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons'
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  App,
  Badge,
  Button,
  Card,
  Descriptions,
  Drawer,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Spin,
  Switch,
  Tooltip,
  Typography,
} from 'antd'
import { Suspense, useEffect, useId, useRef, useState } from 'react'
import { softwarePackageQueries } from '../queries'
import type { SoftwareStorage } from '../types'
const { Text } = Typography
type StorageHealthStatus = 'unknown' | 'healthy' | 'degraded' | 'unhealthy'
const presetOptions: Array<{
  label: string
  value: S3StoragePreset
}> = [
  { label: 'Amazon S3', value: 'aws' },
  { label: 'MinIO', value: 'minio' },
  { label: '阿里云 OSS（S3 兼容）', value: 'oss' },
  { label: '腾讯云 COS（S3 兼容）', value: 'cos' },
  { label: '其他 S3 兼容存储', value: 'custom' },
]
const endpointPlaceholders: Record<S3StoragePreset, string> = {
  aws: 'AWS S3 可留空',
  minio: 'https://minio.example.com',
  oss: 'https://s3.oss-ap-southeast-1.aliyuncs.com',
  cos: 'https://cos.ap-shanghai.myqcloud.com',
  custom: 'https://s3.example.com',
}
const cloudStorageHints = {
  oss: {
    region: '例如 ap-southeast-1',
    endpoint:
      '请填写桶所在地域的 S3 兼容端点。中国大陆地域的部分账号需使用已绑定到桶的 HTTPS 域名。',
    bucket: undefined,
  },
  cos: {
    region: '例如 ap-shanghai',
    endpoint: '请填写与桶所在地域匹配的 S3 兼容端点。',
    bucket: '填写包含 APPID 的完整桶名，例如 my-bucket-1250000000。',
  },
}
export function ObjectStorageConfig({ storage }: { storage?: SoftwareStorage }) {
  const { modal } = App.useApp()
  const queryClient = useQueryClient()
  const { localeCode } = useI18n()
  const drawerOwnerKey = useId()
  const hostMounted = useSplitCardDrawerStore((state) => state.hostMounted)
  const openSplitCard = useSplitCardDrawerStore((state) => state.openSplitCard)
  const resetSplitCard = useSplitCardDrawerStore((state) => state.resetSplitCard)
  const [form] = Form.useForm<S3StorageFormValues>()
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [floatingMode, setFloatingMode] = useState(false)
  const [modalOpen, setModalOpen] = useState(false)
  const [editing, setEditing] = useState<SystemIntegration | null>(null)
  const [testingAfterSave, setTestingAfterSave] = useState(false)
  const preset = Form.useWatch('preset', form) ?? 'minio'
  const bucketEndpoint = Form.useWatch('bucketEndpoint', form) ?? false
  const endpointRequired = preset !== 'aws' || bucketEndpoint
  const cloudHint = preset === 'oss' || preset === 'cos' ? cloudStorageHints[preset] : undefined
  const permissions = usePermissionSnapshot().data?.data
  const canView = hasPermission(permissions, 'settings.system-integrations.view')
  const canCreate = hasPermission(permissions, 'settings.system-integrations.create')
  const canUpdate = hasPermission(permissions, 'settings.system-integrations.update')
  const canDelete = hasPermission(permissions, 'settings.system-integrations.delete')
  const canTest = hasPermission(permissions, 'settings.system-integrations.test')
  const integrationsQuery = useQuery(
    systemIntegrationQueries.list(
      { category: 'storage' as SystemIntegrationCategory, providerType: 's3' },
      canView,
    ),
  )
  const visibleIntegrationsQueryData =
    integrationsQuery.isEnabled === false ? undefined : readableQueryData(integrationsQuery)
  const integrations = visibleIntegrationsQueryData ?? []
  const enabledIntegrations = integrations.filter((item) => item.enabled)
  const healthyIntegrations = enabledIntegrations.filter((item) => item.healthStatus === 'healthy')
  const integrationStorageQueries = useQueries({
    queries: integrations.map((item) => ({
      ...softwarePackageQueries.storage(item.id),
      enabled: canView && drawerOpen,
    })),
  })
  const integrationStorage = new Map(
    integrations.map((item, index) => [
      item.id,
      integrationStorageQueries[index]?.isEnabled === false
        ? undefined
        : readableQueryData(integrationStorageQueries[index]),
    ]),
  )
  const createMutation = useOperationMutation(systemIntegrationMutations.create(queryClient), {
    label: ['创建 对象存储', 'Create object storage'],
    target: (v) => v.name,
  })
  const updateMutation = useOperationMutation(systemIntegrationMutations.update(queryClient), {
    label: ['保存 对象存储', 'Save object storage'],
    target: (v) => v.id,
  })
  const removeMutation = useOperationMutation(systemIntegrationMutations.remove(queryClient), {
    label: ['删除 对象存储', 'Delete object storage'],
    target: (v) => v,
  })
  const testMutation = useOperationMutation(systemIntegrationMutations.test(queryClient), {
    label: ['测试对象存储', 'Test object storage'],
    target: (v) => v,
    readOnly: true,
    resultError: (result) =>
      result.status === 'succeeded'
        ? undefined
        : new Error('对象存储连接测试失败；配置未因此变更。'),
    receipt: () => ({ message: '对象存储连接测试成功', evidence: '此结果仅反映本次连接测试。' }),
  })
  const operationBlocked =
    createMutation.blocked ||
    updateMutation.blocked ||
    removeMutation.blocked ||
    testMutation.blocked ||
    (integrationsQuery.isEnabled !== false && queryAccessDenied(integrationsQuery))
  const saving = createMutation.isPending || updateMutation.isPending
  useEffect(() => {
    if (modalOpen) {
      form.resetFields()
      form.setFieldsValue(s3StorageFormValues(editing ?? undefined))
    }
  }, [editing, form, modalOpen])
  const closeModal = () => {
    setModalOpen(false)
    setEditing(null)
  }
  const finishSave = (saved: SystemIntegration, testAfterSave: boolean) => {
    if (!testAfterSave) {
      closeModal()
      return
    }
    testMutation.mutate(saved.id, {
      onSuccess: () => {
        setTestingAfterSave(false)
        closeModal()
      },
      onError: () => {
        setTestingAfterSave(false)
        closeModal()
      },
    })
  }
  const save = (values: S3StorageFormValues, testAfterSave = false) => {
    if (editing) {
      if (!canUpdate) return
      updateMutation.mutate(
        { id: editing.id, values: updateS3StorageIntegration(editing, values) },
        {
          onSuccess: (saved) => finishSave(saved, testAfterSave),
          onError: () => {
            setTestingAfterSave(false)
          },
        },
      )
      return
    }
    if (!canCreate) return
    createMutation.mutate(createS3StorageIntegration(values), {
      onSuccess: (saved) => finishSave(saved, testAfterSave),
      onError: () => {
        setTestingAfterSave(false)
      },
    })
  }
  const testConnection = (integration: SystemIntegration) => {
    testMutation.mutate(integration.id)
  }
  const isDrawerVisible =
    canView &&
    drawerOpen &&
    !(integrationsQuery.isEnabled !== false && queryAccessDenied(integrationsQuery))
  const useSplitCard = hostMounted && !floatingMode
  const closeDrawerRef = useRef(() => {})
  closeDrawerRef.current = () => {
    if (!operationBlocked) setDrawerOpen(false)
  }
  const operationBlockedRef = useRef(operationBlocked)
  operationBlockedRef.current = operationBlocked

  useEffect(() => {
    if (!drawerOpen) setFloatingMode(false)
  }, [drawerOpen])

  const drawerTitle = (
    <Space size={8}>
      <span>对象存储</span>
      <StorageHealthIndicator
        enabled={enabledIntegrations.length > 0}
        status={aggregateHealthStatus(enabledIntegrations)}
      />
    </Space>
  )

  const drawerBody = (
    <Space orientation="vertical" size={14} style={{ width: '100%' }}>
      <ReadFeedback
        canRead={integrationsQuery.isEnabled && !modalOpen}
        query={integrationsQuery}
        label="对象存储"
      />
      {createMutation.feedback}
      {updateMutation.feedback}
      {removeMutation.feedback}
      {testMutation.feedback}

      {integrationsQuery.isError && !visibleIntegrationsQueryData ? null : (
        <Card
          size="small"
          className="soha-management-panel-card soha-management-panel-card--table"
          title={localeText(localeCode, '软件包存储（S3 兼容）', 'Package storage (S3-compatible)')}
          extra={
            <Button
              type="primary"
              size="small"
              disabled={operationBlocked || !canCreate || integrationsQuery.isError}
              icon={<PlusOutlined />}
              onClick={() => {
                setEditing(null)
                setModalOpen(true)
              }}
            >
              {localeText(localeCode, '新增存储', 'Add S3 connection')}
            </Button>
          }
        >
          <div className="soha-software-object-storage-summary">
            <Descriptions
              column={2}
              items={[
                { key: 'instances', label: '存储实例', children: integrations.length },
                {
                  key: 'enabled',
                  label: '已启用',
                  children: `${enabledIntegrations.length}（${healthyIntegrations.length} 正常）`,
                },
                { key: 'files', label: '文件总数', children: storage?.objectCount ?? '-' },
                {
                  key: 'usage',
                  label: '总已用空间',
                  children: storage ? formatBytes(storage.totalBytes) : '-',
                },
              ]}
              size="small"
            />
          </div>
          <AdminTable
            columns={[
              {
                title: '存储实例',
                key: 'name',
                width: 128,
                render: (_: unknown, item: SystemIntegration) => (
                  <Space size={8}>
                    <StorageHealthIndicator
                      enabled={item.enabled}
                      status={storageHealthStatus(item)}
                    />
                    <Space orientation="vertical" size={0}>
                      <Text ellipsis={{ tooltip: true }} strong>
                        {item.name}
                      </Text>
                      <Text ellipsis={{ tooltip: true }} type="secondary">
                        {presetLabel(inferS3StoragePreset(item))}
                      </Text>
                    </Space>
                  </Space>
                ),
              },
              {
                title: 'Endpoint / Bucket',
                key: 'endpoint',
                render: (_: unknown, item: SystemIntegration) => {
                  const bucket = configurationValue(item, 'bucket')
                  const region = configurationValue(item, 'region')
                  const meta = [bucket, region].filter(Boolean).join(' · ') || '-'
                  return (
                    <Space orientation="vertical" size={0}>
                      <Text ellipsis={{ tooltip: true }}>
                        {configurationValue(item, 'endpoint') || 'AWS 默认 Endpoint'}
                      </Text>
                      <Text ellipsis={{ tooltip: true }} type="secondary">
                        {meta}
                      </Text>
                    </Space>
                  )
                },
              },
              {
                title: '用量',
                key: 'usage',
                width: 88,
                render: (_: unknown, item: SystemIntegration) => {
                  const stats = integrationStorage.get(item.id)
                  const countText =
                    stats?.objectCount === undefined ? '-' : `${stats.objectCount} 个文件`
                  const bytesText =
                    stats?.totalBytes === undefined ? '-' : formatBytes(stats.totalBytes)
                  return (
                    <Space orientation="vertical" size={0}>
                      <Text ellipsis={{ tooltip: true }}>{countText}</Text>
                      <Text ellipsis={{ tooltip: true }} type="secondary">
                        {bytesText}
                      </Text>
                    </Space>
                  )
                },
              },
              {
                title: '状态',
                key: 'enabled',
                width: 72,
                render: (_: unknown, item: SystemIntegration) => (
                  <StatusTag
                    label={item.enabled ? '已启用' : '已停用'}
                    value={item.enabled ? 'enabled' : 'disabled'}
                  />
                ),
              },
              {
                ...tableColumnPresets.action,
                title: '操作',
                key: 'actions',
                render: (_: unknown, item: SystemIntegration) => (
                  <TableRowActionMenu
                    targetLabel={item.name}
                    loading={testMutation.isPending && testMutation.variables === item.id}
                    items={[
                      {
                        key: 'test',
                        icon: <ThunderboltOutlined />,
                        label: `测试 ${item.name} 连接`,
                        disabled: operationBlocked || !canTest || !item.enabled,
                        onClick: () => testConnection(item),
                      },
                      {
                        key: 'edit',
                        icon: <EditOutlined />,
                        label: `编辑 ${item.name}`,
                        disabled: operationBlocked || !canUpdate,
                        onClick: () => {
                          setEditing(item)
                          setModalOpen(true)
                        },
                      },
                      { type: 'divider' },
                      {
                        key: 'delete',
                        icon: <DeleteOutlined />,
                        label: `删除 ${item.name}`,
                        danger: true,
                        disabled: operationBlocked || !canDelete,
                        onClick: () => {
                          modal.confirm({
                            title: `删除对象存储 ${item.name}？`,
                            okText: '删除',
                            cancelText: '取消',
                            okButtonProps: { danger: true },
                            onOk: () => removeMutation.mutateAsync(item.id).catch(() => undefined),
                          })
                        },
                      },
                    ]}
                  />
                ),
              },
            ]}
            dataSource={integrations}
            empty="尚未配置对象存储"
            enableColumnSelection={false}
            loading={integrationsQuery.isLoading}
            pagination={false}
            rowKey="id"
            scroll={{ x: 480 }}
            tableSize="small"
          />
        </Card>
      )}
      {isDrawerVisible && (
        <Card size="small" className="soha-management-panel-card">
          <Suspense fallback={<Spin size="small" />}>
            <PluginStorageConnections
              canView={canView}
              canCreate={canCreate}
              canUpdate={canUpdate}
              canDelete={canDelete}
              canTest={canTest}
            />
          </Suspense>
        </Card>
      )}
    </Space>
  )

  useEffect(() => {
    if (!isDrawerVisible || !useSplitCard) {
      if (useSplitCardDrawerStore.getState().payload?.ownerKey === drawerOwnerKey) {
        resetSplitCard()
      }
      return
    }
    openSplitCard({
      ownerKey: drawerOwnerKey,
      title: drawerTitle,
      body: drawerBody,
      width: 560,
      onSwitchToFloating: () => setFloatingMode(true),
      onClose: () => closeDrawerRef.current(),
      canClose: () => !operationBlockedRef.current,
    })
  })

  useEffect(
    () => () => {
      if (useSplitCardDrawerStore.getState().payload?.ownerKey === drawerOwnerKey) {
        resetSplitCard()
      }
    },
    [drawerOwnerKey, resetSplitCard],
  )

  if (!canView) return null
  return (
    <>
      {!(
        (drawerOpen &&
          !(integrationsQuery.isEnabled !== false && queryAccessDenied(integrationsQuery))) ||
        (modalOpen &&
          !(integrationsQuery.isEnabled !== false && queryAccessDenied(integrationsQuery)))
      ) && (
        <>
          {' '}
          {createMutation.feedback}
          {updateMutation.feedback}
          {removeMutation.feedback}
          {testMutation.feedback}{' '}
        </>
      )}

      <ReadFeedback
        canRead={
          integrationsQuery.isEnabled && (!drawerOpen || queryAccessDenied(integrationsQuery))
        }
        query={integrationsQuery}
        label="对象存储"
      />

      <Button
        autoInsertSpace={false}
        icon={<HddOutlined />}
        loading={integrationsQuery.isLoading}
        onClick={() => setDrawerOpen((current) => !current)}
        disabled={operationBlocked}
      >
        对象存储
      </Button>
      {!useSplitCard && (
        <Drawer
          destroyOnHidden
          loading={integrationsQuery.isLoading}
          open={isDrawerVisible}
          size="min(760px, calc(100vw - 32px))"
          title={drawerTitle}
          extra={
            hostMounted ? (
              <Tooltip title={localeText(localeCode, '切换为右侧独立卡片', 'Dock as right card panel')}>
                <Button
                  type="text"
                  size="small"
                  icon={<LayoutOutlined />}
                  aria-label={localeText(
                    localeCode,
                    '切换为右侧独立卡片',
                    'Dock as right card panel',
                  )}
                  onClick={() => setFloatingMode(false)}
                />
              </Tooltip>
            ) : undefined
          }
          onClose={() => closeDrawerRef.current()}
        >
          {drawerBody}
        </Drawer>
      )}

      <Modal
        closable={!operationBlocked}
        destroyOnHidden
        forceRender
        mask={{ closable: false }}
        open={
          modalOpen &&
          !(integrationsQuery.isEnabled !== false && queryAccessDenied(integrationsQuery))
        }
        style={viewportModalStyle}
        styles={{ body: scrollableModalBodyStyle }}
        width={760}
        zIndex={1100}
        title={
          <Space size={4}>
            <span>{editing ? '编辑对象存储' : '新增对象存储'}</span>
            <Tooltip
              title={
                editing
                  ? '已保存连接的存储位置保持不变；可更新状态、说明和访问凭据。'
                  : 'AWS S3、MinIO、阿里云 OSS 与腾讯云 COS 均通过 S3 兼容协议接入。'
              }
              trigger={['hover', 'focus']}
            >
              <QuestionCircleOutlined aria-label="对象存储配置说明" tabIndex={0} />
            </Tooltip>
          </Space>
        }
        footer={
          <Space className="soha-software-modal-footer">
            <Button disabled={saving || testMutation.isPending} onClick={closeModal}>
              取消
            </Button>
            <Button
              disabled={operationBlocked || !canTest || saving}
              icon={<ThunderboltOutlined />}
              loading={testingAfterSave || testMutation.isPending}
              onClick={() => {
                setTestingAfterSave(true)
                void form
                  .validateFields()
                  .then((values) => save(values, true))
                  .catch(() => setTestingAfterSave(false))
              }}
            >
              保存并测试
            </Button>
            <Button
              disabled={testingAfterSave || testMutation.isPending}
              loading={saving && !testingAfterSave}
              type="primary"
              onClick={() => form.submit()}
            >
              保存
            </Button>
          </Space>
        }
        onCancel={() => {
          if (!operationBlocked) closeModal()
        }}
        cancelButtonProps={{ disabled: operationBlocked }}
        okButtonProps={{ disabled: operationBlocked }}
      >
        <ReadFeedback
          canRead={integrationsQuery.isEnabled}
          query={integrationsQuery}
          label="对象存储"
        />
        {createMutation.feedback}
        {updateMutation.feedback}
        {removeMutation.feedback}
        {testMutation.feedback}

        <Form
          form={form}
          initialValues={s3StorageFormValues(editing ?? undefined)}
          layout="vertical"
          onFinish={(values) => save(values)}
          disabled={operationBlocked}
        >
          <Text className="soha-software-config-section-title" strong>
            连接信息
          </Text>
          <div className="soha-software-form-grid">
            <Form.Item name="preset" label="存储服务" rules={[{ required: true }]}>
              <Select
                disabled={operationBlocked || Boolean(editing)}
                options={presetOptions}
                onChange={(value: S3StoragePreset) => {
                  form.setFieldsValue({
                    pathStyle: !['aws', 'oss', 'cos'].includes(value),
                    bucketEndpoint: false,
                  })
                  if (
                    (value === 'oss' || value === 'cos') &&
                    form.getFieldValue('region') === 'us-east-1'
                  ) {
                    form.setFieldValue('region', '')
                  }
                }}
              />
            </Form.Item>
            <Form.Item name="name" label="连接名称" rules={[{ required: true }]}>
              <Input maxLength={200} />
            </Form.Item>
            <Form.Item
              name="region"
              label="Region"
              extra={!editing && cloudHint?.region}
              rules={[{ required: true }]}
            >
              <Input disabled={operationBlocked || Boolean(editing)} maxLength={128} />
            </Form.Item>
            <Form.Item
              name="endpoint"
              label={
                <Space size={4}>
                  Endpoint
                  <Tooltip title="填写与 Region 匹配的 S3 兼容端点。使用已绑定到桶的自定义域名时，填写该 HTTPS 地址并开启桶专属域名。Amazon S3 可留空。">
                    <QuestionCircleOutlined aria-label="Endpoint 配置说明" tabIndex={0} />
                  </Tooltip>
                </Space>
              }
              extra={!editing && cloudHint?.endpoint}
              validateTrigger="onBlur"
              rules={[
                {
                  required: !editing && endpointRequired,
                  async validator(_, value?: string) {
                    if (!editing && !isValidS3StorageEndpoint(value, endpointRequired)) {
                      throw new Error('请填写该存储服务的有效 HTTP 或 HTTPS Endpoint。')
                    }
                  },
                },
              ]}
            >
              <Input
                disabled={operationBlocked || Boolean(editing)}
                placeholder={
                  bucketEndpoint ? 'https://objects.example.com' : endpointPlaceholders[preset]
                }
              />
            </Form.Item>
            <Form.Item
              name="bucket"
              label="Bucket"
              extra={!editing && cloudHint?.bucket}
              rules={[{ required: true }]}
            >
              <Input disabled={operationBlocked || Boolean(editing)} maxLength={255} />
            </Form.Item>
            <Form.Item name="prefix" label="对象前缀">
              <Input
                disabled={operationBlocked || Boolean(editing)}
                maxLength={512}
                placeholder="可选"
              />
            </Form.Item>
          </div>
          <Text className="soha-software-config-section-title" strong>
            连接选项
          </Text>
          <div className="soha-software-switch-grid">
            <Form.Item name="pathStyle" label="Path-style" valuePropName="checked">
              <Switch disabled={operationBlocked || Boolean(editing) || bucketEndpoint} />
            </Form.Item>
            <Form.Item name="bucketEndpoint" label="桶专属 HTTPS 域名" valuePropName="checked">
              <Switch
                disabled={operationBlocked || Boolean(editing)}
                onChange={(checked) => {
                  if (checked) form.setFieldsValue({ pathStyle: false, insecure: false })
                }}
              />
            </Form.Item>
            <Form.Item name="insecure" label="允许 HTTP（仅内网开发）" valuePropName="checked">
              <Switch disabled={operationBlocked || Boolean(editing) || bucketEndpoint} />
            </Form.Item>
            <Form.Item name="allowPrivate" label="允许私网 Endpoint" valuePropName="checked">
              <Switch disabled={operationBlocked || Boolean(editing)} />
            </Form.Item>
            <Form.Item name="enabled" label="启用" valuePropName="checked">
              <Switch />
            </Form.Item>
          </div>
          <Text className="soha-software-config-section-title" strong>
            访问凭据
          </Text>
          <Form.Item
            name="accessKeyId"
            label={editing ? 'Access Key ID（留空保持不变）' : 'Access Key ID'}
            rules={editing ? undefined : [{ required: true }]}
          >
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Form.Item
            name="secretAccessKey"
            label={editing ? 'Secret Access Key（留空保持不变）' : 'Secret Access Key'}
            rules={editing ? undefined : [{ required: true }]}
          >
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Form.Item name="sessionToken" label="Session Token（可选）">
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Form.Item name="description" label="说明">
            <Input.TextArea maxLength={1000} rows={2} />
          </Form.Item>
        </Form>
      </Modal>
    </>
  )
}
function StorageHealthIndicator({
  enabled,
  status,
}: {
  enabled: boolean
  status?: StorageHealthStatus
}) {
  const label = !enabled
    ? '未启用'
    : status === 'healthy'
      ? '连接正常'
      : status === 'unhealthy'
        ? '连接失败'
        : status === 'degraded'
          ? '连接降级'
          : '等待检测'
  const badgeStatus = !enabled
    ? 'default'
    : status === 'healthy'
      ? 'success'
      : status === 'unhealthy'
        ? 'error'
        : 'warning'
  return (
    <Tooltip title={label}>
      <span aria-label={label} role="status" tabIndex={0}>
        <Badge status={badgeStatus} />
      </span>
    </Tooltip>
  )
}
function aggregateHealthStatus(items: SystemIntegration[]): StorageHealthStatus {
  if (items.some((item) => storageHealthStatus(item) === 'unhealthy')) return 'unhealthy'
  if (items.some((item) => storageHealthStatus(item) === 'degraded')) return 'degraded'
  if (items.length > 0 && items.every((item) => storageHealthStatus(item) === 'healthy')) {
    return 'healthy'
  }
  return 'unknown'
}
function storageHealthStatus(item: SystemIntegration): StorageHealthStatus {
  return item.healthStatus as StorageHealthStatus
}
function presetLabel(preset: S3StoragePreset) {
  return presetOptions.find((option) => option.value === preset)?.label ?? 'S3 兼容存储'
}
function formatBytes(value: number) {
  const units = ['B', 'KiB', 'MiB', 'GiB']
  let size = value
  let index = 0
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024
    index += 1
  }
  return `${size >= 10 || index === 0 ? size.toFixed(0) : size.toFixed(1)} ${units[index]}`
}
function configurationValue(item: SystemIntegration | undefined, key: string) {
  return item?.configuration.find((field) => field.key === key)?.value ?? ''
}
