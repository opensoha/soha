import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import {
  App,
  Button,
  Form,
  Input,
  Popover,
  QRCode,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ContextFeedback } from '@/components/context-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import { DeliveryTable } from '../delivery-table'
import { DeliveryFormInspector } from '../shared/delivery-form-inspector'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import type {
  DeliveryChannelPublication,
  DeliveryChannelPublishRequest,
} from '../types'
import {
  channelEffectiveStatusMeta,
  channelExecutionStatusMeta,
  channelKindLabel,
  channelVerificationStatusMeta,
} from './channel-status'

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

  const [search, setSearch] = useState('')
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
      limit: 50,
    }),
  )
  const publications = publicationsQuery.data ?? []
  const filteredPublications = useMemo(() => {
    const normalized = search.trim().toLowerCase()
    if (!normalized) return publications
    return publications.filter((record) =>
      [
        record.channelName,
        record.channelKey,
        record.channelKind,
        channelKindLabel(record.channelKind),
        record.version,
        record.manifestDigest,
        record.executionStatus,
        record.targetEffectiveStatus,
        record.verificationStatus,
      ].some((value) => value?.toLowerCase().includes(normalized)),
    )
  }, [publications, search])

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
      <ReadFeedback query={publicationsQuery} label="渠道分发记录" />

      <DeliveryTable
        rowKey="id"
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: '搜索渠道、版本、摘要或状态',
            }}
          />
        }
        toolbarSummary={`共 ${filteredPublications.length} 条`}
        primaryActions={
          canPublish ? (
            <Button
              type="primary"
              icon={<AnimatedIcon name="cloud-upload" />}
              onClick={() => {
                setPublishError(undefined)
                setPublishOpen(true)
              }}
            >
              发布到渠道
            </Button>
          ) : null
        }
        refreshing={publicationsQuery.isFetching}
        onRefresh={() => void publicationsQuery.refetch()}
        isError={publicationsQuery.isError}
        error={publicationsQuery.error}
        hasReadData={publicationsQuery.data !== undefined}
        onRetry={() => void publicationsQuery.refetch()}
        loading={publicationsQuery.isPending}
        dataSource={filteredPublications}
        pagination={{ pageSize: 15, hideOnSinglePage: true }}
        localSorting
        columns={
          [
            {
              title: '分发渠道',
              key: 'channel',
              sorter: (a, b) =>
                (a.channelName || a.channelKey || a.channelKind).localeCompare(
                  b.channelName || b.channelKey || b.channelKind,
                ),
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
              sorter: (a, b) => (a.version || '').localeCompare(b.version || ''),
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
              sorter: (a, b) =>
                (a.selectedFileDigests?.length ?? 0) - (b.selectedFileDigests?.length ?? 0),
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
              sorter: (a, b) =>
                (a.targetEffectiveStatus || '').localeCompare(b.targetEffectiveStatus || ''),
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
                let safeHref: string | null = null
                const trimmed = shareUrl.trim()
                if (trimmed.startsWith('/') && !trimmed.startsWith('//')) {
                  safeHref = trimmed
                } else {
                  try {
                    const parsed = new URL(trimmed)
                    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
                      safeHref = parsed.toString()
                    }
                  } catch {
                    safeHref = null
                  }
                }
                if (!safeHref) return <Text type="secondary">-</Text>
                return (
                  <Space size={6}>
                    <a href={safeHref} target="_blank" rel="noopener noreferrer">
                      打开链接
                    </a>
                    <Popover
                      title="扫码访问"
                      content={
                        <Space orientation="vertical" size={6} align="center">
                          <QRCode value={safeHref} size={132} />
                          <Text copyable={{ text: safeHref }}>{safeHref}</Text>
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

      <DeliveryFormInspector
        open={publishOpen}
        title="发布不可变版本包到渠道"
        submitLabel="发起渠道分发"
        submitting={publishMutation.isPending}
        onClose={() => {
          setPublishOpen(false)
          setPublishError(undefined)
        }}
        onSubmit={() => void handlePublishSubmit()}
        width={520}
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
      </DeliveryFormInspector>
    </Space>
  )
}
