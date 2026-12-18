import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import {
  App,
  Button,
  Form,
  Input,
  Modal,
  Popover,
  QRCode,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { AdminTable } from '@/components/admin-table'
import { ContextFeedback } from '@/components/context-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import type {
  DeliveryChannelPublication,
  DeliveryChannelPublicationListParams,
  DeliveryChannelPublishRequest,
} from '../types'
import {
  channelEffectiveStatusMeta,
  channelExecutionStatusMeta,
  channelKindLabel,
  channelVerificationStatusMeta,
} from './channel-status'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'

const { Text } = Typography

interface PublishFormValues {
  applicationId: string
  applicationEnvironmentId: string
  targetId?: string
  releaseBundleId: string
  version?: string
  releaseNotes?: string
  selectedFilePaths?: string[]
}

export function ChannelDistributionView() {
  const { message, modal } = App.useApp()
  const queryClient = useQueryClient()
  const permissionSnapshotQuery = usePermissionSnapshot()
  const permissionSnapshot = readableQueryData(permissionSnapshotQuery)?.data
  const canPublish = hasPermission(permissionSnapshot, 'delivery.releases.trigger')

  const [applicationFilter, setApplicationFilter] = useState<string>()
  const [channelKindFilter, setChannelKindFilter] =
    useState<DeliveryChannelPublicationListParams['channelKind']>()
  const [effectiveStatusFilter, setEffectiveStatusFilter] =
    useState<DeliveryChannelPublicationListParams['targetEffectiveStatus']>()
  const [publishOpen, setPublishOpen] = useState(false)
  const [publishError, setPublishError] = useState<string>()
  const [form] = Form.useForm<PublishFormValues>()

  const selectedModalAppId = Form.useWatch('applicationId', form)
  const selectedModalEnvId = Form.useWatch('applicationEnvironmentId', form)
  const selectedModalBundleId = Form.useWatch('releaseBundleId', form)

  const applicationsQuery = useQuery(deliveryQueries.applications.list())
  const applications = applicationsQuery.data ?? []

  const publicationsQuery = useQuery(
    deliveryQueries.channelPublications.list({
      applicationId: applicationFilter,
      channelKind: channelKindFilter,
      targetEffectiveStatus: effectiveStatusFilter,
      limit: 50,
    }),
  )
  const publications = publicationsQuery.data ?? []

  const appDetailQuery = useQuery(
    deliveryQueries.applications.detail(selectedModalAppId ?? '', publishOpen && Boolean(selectedModalAppId)),
  )
  const modalBindings = appDetailQuery.data?.bindings ?? []
  const selectedModalBinding = modalBindings.find(
    (item) => item.applicationEnvironmentId === selectedModalEnvId,
  )
  const channelTargets = useMemo(
    () =>
      (selectedModalBinding?.targets ?? []).filter(
        (target) => target.enabled && target.executorKind === 'artifact_publish',
      ),
    [selectedModalBinding],
  )

  const bundlesQuery = useQuery(
    deliveryQueries.releaseBundles.list({
      applicationId: selectedModalAppId,
      status: 'ready',
      limit: 50,
      enabled: publishOpen && Boolean(selectedModalAppId),
    }),
  )
  const readyBundles = bundlesQuery.data ?? []
  const selectedBundle = readyBundles.find((item) => item.id === selectedModalBundleId)

  const publishBase = deliveryMutations.channelPublications.publish(queryClient)
  const publishMutation = useMutation({
    ...publishBase,
    onSuccess: async (created, variables, onMutateResult, context) => {
      await publishBase.onSuccess?.(created, variables, onMutateResult, context)
      setPublishError(undefined)
      setPublishOpen(false)
      form.resetFields()
      message.success(
        created.targetEffectiveStatus === 'pending_channel_ack'
          ? '已派发至外部渠道，等待渠道确认上架'
          : '渠道分发已完成并对外可见',
      )
    },
    onError: (error) => {
      setPublishError(error instanceof Error ? error.message : '渠道分发失败')
    },
  })

  const reprobeBase = deliveryMutations.channelPublications.reprobe(queryClient)
  const reprobeMutation = useMutation({
    ...reprobeBase,
    onSuccess: async (updated, variables, onMutateResult, context) => {
      await reprobeBase.onSuccess?.(updated, variables, onMutateResult, context)
      message.success(
        updated.targetEffectiveStatus === 'published_visible'
          ? '补查确认渠道已对外可见'
          : '补查完成，渠道仍在等待确认',
      )
    },
    onError: (error) => {
      message.error(error instanceof Error ? error.message : '补查渠道状态失败')
    },
  })

  const withdrawBase = deliveryMutations.channelPublications.withdraw(queryClient)
  const withdrawMutation = useMutation({
    ...withdrawBase,
    onSuccess: async (updated, variables, onMutateResult, context) => {
      await withdrawBase.onSuccess?.(updated, variables, onMutateResult, context)
      message.success('渠道版本已撤回')
    },
    onError: (error) => {
      message.error(error instanceof Error ? error.message : '撤回渠道版本失败')
    },
  })

  const handlePublishSubmit = async () => {
    const values = await form.validateFields()
    const payload: DeliveryChannelPublishRequest = {
      applicationId: values.applicationId,
      applicationEnvironmentId: values.applicationEnvironmentId,
      releaseBundleId: values.releaseBundleId,
      ...(values.targetId ? { targetId: values.targetId } : {}),
      ...(values.version?.trim() ? { version: values.version.trim() } : {}),
      ...(values.releaseNotes?.trim() ? { releaseNotes: values.releaseNotes.trim() } : {}),
      ...(values.selectedFilePaths?.length ? { selectedFilePaths: values.selectedFilePaths } : {}),
    }
    publishMutation.mutate(payload)
  }

  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <Space style={{ justifyContent: 'space-between', width: '100%' }} wrap>
        <Space size={8} wrap>
          <Select
            allowClear
            placeholder="按应用筛选"
            style={{ width: 200 }}
            value={applicationFilter}
            onChange={(value) => setApplicationFilter(value)}
            options={applications.map((app) => ({ label: app.name || app.key, value: app.id }))}
          />
          <Select
            allowClear
            placeholder="渠道类型"
            style={{ width: 170 }}
            value={channelKindFilter}
            onChange={(value) => setChannelKindFilter(value)}
            options={[
              { label: '软件库', value: 'soha_software_library' },
              { label: '对象存储 / 托管', value: 'object_storage_or_apphosting' },
              { label: '受控 Webhook', value: 'controlled_webhook' },
            ]}
          />
          <Select
            allowClear
            placeholder="渠道生效状态"
            style={{ width: 160 }}
            value={effectiveStatusFilter}
            onChange={(value) => setEffectiveStatusFilter(value)}
            options={[
              { label: '等待渠道确认', value: 'pending_channel_ack' },
              { label: '已对外可见', value: 'published_visible' },
              { label: '已撤回', value: 'withdrawn' },
              { label: '分发失败', value: 'failed' },
            ]}
          />
        </Space>
        <Space size={8} wrap>
          <Button
            icon={<AnimatedIcon name="refresh-cw" />}
            loading={publicationsQuery.isFetching}
            onClick={() => void publicationsQuery.refetch()}
          >
            刷新
          </Button>
          {canPublish ? (
            <Button
              type="primary"
              icon={<AnimatedIcon name="cloud-upload" />}
              onClick={() => {
                setPublishError(undefined)
                if (applicationFilter) {
                  form.setFieldValue('applicationId', applicationFilter)
                }
                setPublishOpen(true)
              }}
            >
              发布到渠道
            </Button>
          ) : null}
        </Space>
      </Space>

      <ReadFeedback query={publicationsQuery} label="渠道分发记录" />

      <AdminTable
        rowKey="id"
        tableSize="middle"
        loading={publicationsQuery.isPending}
        dataSource={publications}
        pagination={{ pageSize: 15, hideOnSinglePage: true }}
        columns={
          [
            {
              title: '分发渠道',
              key: 'channel',
              render: (_, record) => (
                <Space orientation="vertical" size={2}>
                  <Text strong ellipsis={{ tooltip: true }}>
                    {record.channelName || record.channelKey || record.channelKind}
                  </Text>
                  <Tag>{channelKindLabel(record.channelKind)}</Tag>
                </Space>
              ),
            },
            {
              title: '版本与清单摘要',
              key: 'version',
              render: (_, record) => (
                <Space orientation="vertical" size={2}>
                  <Text strong ellipsis={{ tooltip: true }}>
                    {record.version || '-'}
                  </Text>
                  {record.manifestDigest ? (
                    <Text
                      code
                      copyable={{ text: record.manifestDigest }}
                      ellipsis={{ tooltip: true }}
                    >
                      {record.manifestDigest.slice(0, 22)}...
                    </Text>
                  ) : (
                    <Text type="secondary">-</Text>
                  )}
                </Space>
              ),
            },
            {
              title: '分发文件',
              key: 'files',
              render: (_, record) => {
                const files = record.selectedFileDigests ?? []
                if (!files.length) return <Text type="secondary">0 个文件</Text>
                return (
                  <Popover
                    title="已冻结分发文件清单"
                    content={
                      <Space orientation="vertical" size={4}>
                        {files.map((file) => (
                          <Space key={`${file.path}:${file.sha256}`} size={6}>
                            <Text>{file.path}</Text>
                            <Text code copyable={{ text: file.sha256 }}>
                              {file.sha256.slice(0, 18)}...
                            </Text>
                          </Space>
                        ))}
                      </Space>
                    }
                  >
                    <Button type="link" size="small">
                      {files.length} 个文件
                    </Button>
                  </Popover>
                )
              },
            },
            {
              title: '三态状态',
              key: 'statuses',
              render: (_, record) => {
                const execution = channelExecutionStatusMeta(record.executionStatus)
                const effective = channelEffectiveStatusMeta(record.targetEffectiveStatus)
                const verification = channelVerificationStatusMeta(record.verificationStatus)
                return (
                  <Space size={4} wrap>
                    <Tag color={execution.color}>{execution.label}</Tag>
                    <Tag color={effective.color}>{effective.label}</Tag>
                    <Tag color={verification.color}>{verification.label}</Tag>
                  </Space>
                )
              },
            },
            {
              title: '分发链接',
              key: 'links',
              render: (_, record) => {
                const shareUrl = record.downloadUrl || record.previewUrl || record.externalUrl
                if (!shareUrl) return <Text type="secondary">-</Text>
                return (
                  <Space size={6}>
                    <a href={shareUrl} target="_blank" rel="noreferrer">
                      打开链接
                    </a>
                    <Popover
                      title="扫码访问"
                      content={
                        <Space orientation="vertical" size={6} align="center">
                          <QRCode value={shareUrl} size={132} />
                          <Text copyable={{ text: shareUrl }}>{shareUrl}</Text>
                        </Space>
                      }
                    >
                      <Button size="small" icon={<AnimatedIcon name="qr-code" />} aria-label="查看分发二维码" />
                    </Popover>
                  </Space>
                )
              },
            },
            {
              title: '更新时间',
              dataIndex: 'updatedAt',
              key: 'updatedAt',
              render: (value: string) => (value ? formatDateTime(value) : '-'),
            },
            {
              title: '操作',
              key: 'actions',
              render: (_, record) => {
                const canReprobe =
                  canPublish &&
                  Boolean(record.probeUrl) &&
                  (record.targetEffectiveStatus === 'pending_channel_ack' ||
                    record.targetEffectiveStatus === 'pending')
                const canWithdraw = canPublish && record.targetEffectiveStatus !== 'withdrawn'
                const label =
                  record.channelName || record.channelKey || record.version || record.id
                return (
                  <TableRowActionMenu
                    targetLabel={label}
                    items={[
                      canReprobe
                        ? {
                            key: 'reprobe',
                            label: '补查渠道状态',
                            icon: <AnimatedIcon name="sync" />,
                            disabled:
                              reprobeMutation.isPending && reprobeMutation.variables === record.id,
                            onClick: () => reprobeMutation.mutate(record.id),
                          }
                        : null,
                      canWithdraw
                        ? {
                            key: 'withdraw',
                            label: '撤回展示',
                            icon: <AnimatedIcon name="rotate-ccw" />,
                            danger: true,
                            disabled:
                              withdrawMutation.isPending &&
                              withdrawMutation.variables?.publicationId === record.id,
                            onClick: () => {
                              modal.confirm({
                                title: '确认撤回该渠道版本的展示？',
                                content: `${label} · ${record.version || ''}`,
                                okText: '确认撤回',
                                okButtonProps: { danger: true },
                                onOk: async () => {
                                  await withdrawMutation.mutateAsync({
                                    publicationId: record.id,
                                    input: { reason: '制品中心撤回展示' },
                                  })
                                },
                              })
                            },
                          }
                        : null,
                    ]}
                  />
                )
              },
            },
          ] satisfies TableColumnsType<DeliveryChannelPublication>
        }
      />

      <Modal
        open={publishOpen}
        title="发布不可变版本包到渠道"
        okText="发起渠道分发"
        confirmLoading={publishMutation.isPending}
        destroyOnHidden
        onCancel={() => {
          setPublishOpen(false)
          setPublishError(undefined)
        }}
        onOk={() => void handlePublishSubmit()}
        style={viewportModalStyle}
        styles={operationModalStyles}
      >
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          {publishError ? <ContextFeedback type="error" showIcon title={publishError} /> : null}
          <Form<PublishFormValues> form={form} layout="vertical">
            <Form.Item
              name="applicationId"
              label="应用"
              rules={[{ required: true, message: '请选择应用' }]}
            >
              <Select
                placeholder="选择应用"
                onChange={() => {
                  form.setFieldsValue({
                    applicationEnvironmentId: undefined,
                    targetId: undefined,
                    releaseBundleId: undefined,
                    selectedFilePaths: undefined,
                  })
                }}
                options={applications.map((app) => ({ label: app.name || app.key, value: app.id }))}
              />
            </Form.Item>
            <Form.Item
              name="applicationEnvironmentId"
              label="目标环境"
              rules={[{ required: true, message: '请选择目标环境' }]}
            >
              <Select
                placeholder="选择环境绑定"
                disabled={!selectedModalAppId}
                onChange={() => form.setFieldValue('targetId', undefined)}
                options={modalBindings.map((binding) => ({
                  label: binding.environmentName || binding.environmentKey || binding.applicationEnvironmentId,
                  value: binding.applicationEnvironmentId,
                }))}
              />
            </Form.Item>
            <Form.Item name="targetId" label="分发渠道目标">
              <Select
                allowClear
                placeholder="选择 artifact_publish 目标（唯一目标时可留空）"
                disabled={!selectedModalEnvId}
                options={channelTargets.map((target) => ({
                  label:
                    target.artifactPublish?.channelName ||
                    target.artifactPublish?.channelKey ||
                    target.workloadName,
                  value: target.id,
                }))}
              />
            </Form.Item>
            <Form.Item
              name="releaseBundleId"
              label="就绪版本包"
              rules={[{ required: true, message: '请选择就绪版本包' }]}
            >
              <Select
                placeholder="选择状态为 ready 的不可变版本包"
                disabled={!selectedModalAppId}
                onChange={() => form.setFieldValue('selectedFilePaths', undefined)}
                options={readyBundles.map((bundle) => ({
                  label: `${bundle.version} (${bundle.artifactKind || 'oci_image'})`,
                  value: bundle.id,
                }))}
              />
            </Form.Item>
            {selectedBundle?.packageFiles?.length ? (
              <Form.Item name="selectedFilePaths" label="按平台筛选文件（留空则按渠道选择器）">
                <Select
                  mode="multiple"
                  allowClear
                  placeholder="可选：显式指定本次发布的文件子集"
                  options={selectedBundle.packageFiles.map((file) => ({
                    label: `${file.path}${file.platform ? ` (${file.platform}/${file.arch || '*'})` : ''}`,
                    value: file.path,
                  }))}
                />
              </Form.Item>
            ) : null}
            <Form.Item name="version" label="渠道展示版本号（可选）">
              <Input placeholder="留空则沿用版本包版本号" />
            </Form.Item>
            <Form.Item name="releaseNotes" label="发行说明（可选）">
              <Input.TextArea rows={3} placeholder="记录面向渠道或终端用户的版本变更说明" />
            </Form.Item>
          </Form>
        </Space>
      </Modal>
    </Space>
  )
}
