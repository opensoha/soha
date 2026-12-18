import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import {
  App,
  Button,
  Card,
  Descriptions,
  Form,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { AdminTable } from '@/components/admin-table'
import { ContextFeedback } from '@/components/context-feedback'
import { ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { formatDateTime } from '@/utils/time'
import { deliveryMutations } from '../mutations'
import { deliveryQueries } from '../queries'
import type {
  DeliveryVMDeployRequest,
  DeliveryVMDeployment,
  DeliveryVMHostExecution,
  DeliveryVMRuntimeHost,
} from '../types'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'

const { Text } = Typography

function vmTransportMeta(mode?: string): { color: string; label: string } {
  switch (mode) {
    case 'ssh_relay':
      return { color: 'geekblue', label: 'SSH 中转 (ssh_relay)' }
    case 'vm_agent':
      return { color: 'cyan', label: '常驻 Agent (vm_agent)' }
    case 'auto':
      return { color: 'blue', label: '自动冻结 (auto)' }
    case 'unavailable':
    default:
      return { color: 'error', label: '通道不可用' }
  }
}

function vmEffectiveStatusMeta(status?: string): { color: string; label: string } {
  switch (status) {
    case 'switched':
      return { color: 'success', label: '已切换' }
    case 'unknown':
      return { color: 'warning', label: '结果未知' }
    case 'unchanged':
    default:
      return { color: 'default', label: '仍在旧版' }
  }
}

function vmDeploymentStatusMeta(status?: DeliveryVMDeployment['status']): {
  color: string
  label: string
} {
  switch (status) {
    case 'completed':
      return { color: 'success', label: '已完成' }
    case 'partial_success':
      return { color: 'warning', label: '部分成功' }
    case 'running':
      return { color: 'processing', label: '执行中' }
    case 'cancel_requested':
      return { color: 'warning', label: '已请求取消' }
    case 'canceled':
      return { color: 'default', label: '已取消' }
    case 'unknown':
      return { color: 'warning', label: '结果未知' }
    case 'failed':
      return { color: 'error', label: '失败' }
    case 'queued':
    default:
      return { color: 'default', label: '排队中' }
  }
}

function vmVerificationStatusMeta(status?: string): { color: string; label: string } {
  switch (status) {
    case 'passed':
      return { color: 'success', label: '探针通过' }
    case 'failed':
      return { color: 'error', label: '探针失败' }
    case 'unknown':
      return { color: 'warning', label: '探针未知' }
    case 'pending':
    default:
      return { color: 'default', label: '待核验' }
  }
}

interface VMDeployFormValues {
  releaseBundleId: string
  artifactFilePath?: string
  waveSize?: number
  stopOnWaveFailure?: boolean
}

interface HostRowItem {
  vmId: string
  vmName: string
  hostAddress?: string
  waveIndex: number
  groupKey?: string
  transportMode: string
  agentId?: string
  executionStatus?: string
  targetEffectiveStatus: string
  verificationStatus?: string
  observedReleaseDigest?: string
  activeLockKey?: string
  errorMessage?: string
  allowedActions: string[]
}

function buildHostRows(
  runtimeHosts: DeliveryVMRuntimeHost[],
  latestDeployment?: DeliveryVMDeployment,
): HostRowItem[] {
  const execByVM = new Map<string, DeliveryVMHostExecution>()
  for (const exec of latestDeployment?.hosts ?? []) {
    execByVM.set(exec.vmId, exec)
  }
  const seen = new Set<string>()
  const rows: HostRowItem[] = []
  for (const host of runtimeHosts) {
    seen.add(host.vmId)
    const exec = execByVM.get(host.vmId)
    rows.push({
      vmId: host.vmId,
      vmName: exec?.vmName || host.vmName || host.vmId,
      hostAddress: exec?.hostAddress || host.hostAddress,
      waveIndex: exec?.waveIndex ?? host.waveIndex ?? 0,
      groupKey: exec?.groupKey || host.groupKey,
      transportMode: exec?.frozenTransportMode || host.resolvedTransportMode,
      agentId: exec?.agentId || host.agentId,
      executionStatus: exec?.executionStatus,
      targetEffectiveStatus:
        exec?.targetEffectiveStatus || host.targetEffectiveStatus || 'unchanged',
      verificationStatus: exec?.verificationStatus || host.verificationStatus,
      observedReleaseDigest: exec?.observedReleaseDigest || host.observedReleaseDigest,
      activeLockKey: host.activeLockKey,
      errorMessage: exec?.errorMessage,
      allowedActions: exec?.allowedActions ?? [],
    })
  }
  for (const exec of latestDeployment?.hosts ?? []) {
    if (seen.has(exec.vmId)) continue
    rows.push({
      vmId: exec.vmId,
      vmName: exec.vmName || exec.vmId,
      hostAddress: exec.hostAddress,
      waveIndex: exec.waveIndex,
      groupKey: exec.groupKey,
      transportMode: exec.frozenTransportMode,
      agentId: exec.agentId,
      executionStatus: exec.executionStatus,
      targetEffectiveStatus: exec.targetEffectiveStatus,
      verificationStatus: exec.verificationStatus,
      observedReleaseDigest: exec.observedReleaseDigest,
      errorMessage: exec.errorMessage,
      allowedActions: exec.allowedActions ?? [],
    })
  }
  return rows
}

export function VMServicePanel({
  applicationId,
  applicationEnvironmentId,
  serviceId,
  canViewVMs = true,
}: {
  applicationId: string
  applicationEnvironmentId: string
  serviceId: string
  canViewVMs?: boolean
}) {
  const { message, modal } = App.useApp()
  const queryClient = useQueryClient()
  const [deployOpen, setDeployOpen] = useState(false)
  const [deployError, setDeployError] = useState<string>()
  const [form] = Form.useForm<VMDeployFormValues>()

  const runtimeQuery = useQuery({
    ...deliveryQueries.workloads.vmRuntime(
      applicationId,
      applicationEnvironmentId,
      serviceId,
      canViewVMs,
    ),
    refetchInterval: ({ state }) => {
      const latest = state.data?.latestDeployment
      if (!latest) return false
      const activeDeployment =
        latest.status === 'queued' ||
        latest.status === 'running' ||
        latest.status === 'cancel_requested'
      const activeHost = latest.hosts?.some(
        (host) =>
          host.executionStatus === 'queued' ||
          host.executionStatus === 'running' ||
          host.executionStatus === 'cancel_requested',
      )
      return activeDeployment || activeHost ? 5_000 : false
    },
    refetchIntervalInBackground: false,
  })

  const bundlesQuery = useQuery(
    deliveryQueries.releaseBundles.list({
      applicationId,
      status: 'ready',
      limit: 50,
      enabled: deployOpen && Boolean(applicationId),
    }),
  )
  const readyBundles = bundlesQuery.data ?? []
  const selectedBundleId = Form.useWatch('releaseBundleId', form)
  const selectedBundle = readyBundles.find((item) => item.id === selectedBundleId)

  const createBase = deliveryMutations.vmDeployments.create(queryClient)
  const createMutation = useMutation({
    ...createBase,
    onSuccess: async (created, variables, onMutateResult, context) => {
      await createBase.onSuccess?.(created, variables, onMutateResult, context)
      setDeployError(undefined)
      setDeployOpen(false)
      form.resetFields()
      const meta = vmDeploymentStatusMeta(created.status)
      message.success(`VM 发版已创建（状态：${meta.label}）`)
    },
    onError: (error) => {
      setDeployError(error instanceof Error ? error.message : '发起 VM 发版失败')
    },
  })

  const reprobeBase = deliveryMutations.vmDeployments.reprobe(queryClient)
  const reprobeMutation = useMutation({
    ...reprobeBase,
    onSuccess: async (updated, variables, onMutateResult, context) => {
      await reprobeBase.onSuccess?.(updated, variables, onMutateResult, context)
      message.success('已提交未知主机补查请求')
    },
    onError: (error) => message.error(error instanceof Error ? error.message : '补查主机状态失败'),
  })

  const retryFailedBase = deliveryMutations.vmDeployments.retryFailed(queryClient)
  const retryFailedMutation = useMutation({
    ...retryFailedBase,
    onSuccess: async (created, variables, onMutateResult, context) => {
      await retryFailedBase.onSuccess?.(created, variables, onMutateResult, context)
      message.success('已为失败/未切换主机创建重试任务')
    },
    onError: (error) => message.error(error instanceof Error ? error.message : '重试失败主机失败'),
  })

  const rollbackBase = deliveryMutations.vmDeployments.rollback(queryClient)
  const rollbackMutation = useMutation({
    ...rollbackBase,
    onSuccess: async (created, variables, onMutateResult, context) => {
      await rollbackBase.onSuccess?.(created, variables, onMutateResult, context)
      message.success('已为已切换主机创建回滚发版')
    },
    onError: (error) => message.error(error instanceof Error ? error.message : '创建回滚发版失败'),
  })

  const cancelBase = deliveryMutations.vmDeployments.cancel(queryClient)
  const cancelMutation = useMutation({
    ...cancelBase,
    onSuccess: async (updated, variables, onMutateResult, context) => {
      await cancelBase.onSuccess?.(updated, variables, onMutateResult, context)
      message.success('已提交取消请求')
    },
    onError: (error) => message.error(error instanceof Error ? error.message : '取消 VM 发版失败'),
  })

  if (!canViewVMs) {
    return (
      <ManagementState
        compact
        bordered={false}
        kind="no-permission"
        title="无虚拟机运行态查看权限"
      />
    )
  }

  const runtime = runtimeQuery.data
  const latestDeployment = runtime?.latestDeployment
  const recoveryActions = latestDeployment?.allowedRecoveryActions ?? []
  const hostRows = runtime ? buildHostRows(runtime.hosts, latestDeployment) : []
  const transportMeta = vmTransportMeta(runtime?.transportMode)
  const deploymentStatusMeta = vmDeploymentStatusMeta(latestDeployment?.status)

  const handleDeploySubmit = async () => {
    if (!runtime) return
    const values = await form.validateFields()
    const payload: DeliveryVMDeployRequest = {
      applicationId,
      applicationEnvironmentId,
      serviceId,
      targetId: runtime.targetId,
      releaseBundleId: values.releaseBundleId,
      expectedCommandRevision: runtime.commandRevision,
      ...(values.artifactFilePath ? { artifactFilePath: values.artifactFilePath } : {}),
      ...(values.waveSize !== undefined ? { waveSize: values.waveSize } : {}),
      ...(values.stopOnWaveFailure !== undefined
        ? { stopOnWaveFailure: values.stopOnWaveFailure }
        : {}),
    }
    createMutation.mutate(payload)
  }

  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <ReadFeedback query={runtimeQuery} label="虚拟机运行态" />
      {runtimeQuery.isPending && !runtime ? (
        <ManagementState compact kind="loading" title="正在读取虚拟机主机实例与双通道状态" />
      ) : null}

      {runtime ? (
        <>
          <Card
            size="small"
            title={
              <Space size={8} wrap>
                <Text strong>虚拟机目标配置</Text>
                <Tag color={transportMeta.color}>{transportMeta.label}</Tag>
                <Tag>命令修订 r{runtime.commandRevision}</Tag>
                {runtime.canEditCommands ? (
                  <Tag color="blue">已授权编辑远程命令</Tag>
                ) : (
                  <Tag>远程命令只读</Tag>
                )}
              </Space>
            }
            extra={
              <Space size={8} wrap>
                <Button
                  size="small"
                  icon={<AnimatedIcon name="refresh-cw" />}
                  loading={runtimeQuery.isFetching}
                  onClick={() => void runtimeQuery.refetch()}
                >
                  刷新主机
                </Button>
                {runtime.canDeploy ? (
                  <Button
                    size="small"
                    type="primary"
                    icon={<AnimatedIcon name="play-circle" />}
                    onClick={() => {
                      setDeployError(undefined)
                      setDeployOpen(true)
                    }}
                  >
                    发起 VM 发版
                  </Button>
                ) : null}
              </Space>
            }
          >
            <Descriptions
              size="small"
              column={3}
              items={[
                { key: 'deployDir', label: '受控部署目录', children: <Text code>{runtime.deployDir}</Text> },
                { key: 'hostCount', label: '目标主机数', children: `${runtime.hosts.length} 台` },
                {
                  key: 'cmdDigest',
                  label: '命令修订摘要',
                  children: runtime.commandRevisionDigest ? (
                    <Text code ellipsis={{ tooltip: true }}>
                      {runtime.commandRevisionDigest.slice(0, 22)}...
                    </Text>
                  ) : (
                    '-'
                  ),
                },
              ]}
            />
            {runtime.sanitizedCommandPreview?.length ? (
              <Space orientation="vertical" size={4} style={{ marginTop: 8, width: '100%' }}>
                <Text type="secondary">脱敏远程命令预览</Text>
                {runtime.sanitizedCommandPreview.map((item) => (
                  <Space key={item.field} size={6} wrap>
                    <Tag>{item.field}</Tag>
                    <Text code ellipsis={{ tooltip: true }}>
                      {item.sanitizedPreview}
                    </Text>
                  </Space>
                ))}
              </Space>
            ) : null}
          </Card>

          {latestDeployment ? (
            <Card
              size="small"
              title={
                <Space size={8} wrap>
                  <Text strong>最近 VM 发版</Text>
                  <Tag color={deploymentStatusMeta.color}>{deploymentStatusMeta.label}</Tag>
                  <Tag color="success">已切换 {latestDeployment.summary.switchedCount}</Tag>
                  <Tag>仍在旧版 {latestDeployment.summary.unchangedCount}</Tag>
                  {latestDeployment.summary.unknownCount > 0 ? (
                    <Tag color="warning">结果未知 {latestDeployment.summary.unknownCount}</Tag>
                  ) : null}
                  {latestDeployment.summary.failedCount > 0 ? (
                    <Tag color="error">失败 {latestDeployment.summary.failedCount}</Tag>
                  ) : null}
                  <Tag color="blue">探针通过 {latestDeployment.summary.verifiedCount}</Tag>
                </Space>
              }
              extra={
                runtime.canDeploy ? (
                  <Space size={6} wrap>
                    {recoveryActions.includes('reprobe') ? (
                      <Button
                        size="small"
                        icon={<AnimatedIcon name="sync" />}
                        loading={reprobeMutation.isPending}
                        onClick={() =>
                          reprobeMutation.mutate({ deploymentId: latestDeployment.id })
                        }
                      >
                        补查未知主机
                      </Button>
                    ) : null}
                    {recoveryActions.includes('retry_failed_hosts') ? (
                      <Button
                        size="small"
                        type="primary"
                        icon={<AnimatedIcon name="rotate-cw" />}
                        loading={retryFailedMutation.isPending}
                        onClick={() =>
                          retryFailedMutation.mutate({
                            deploymentId: latestDeployment.id,
                            input: { expectedCommandRevision: runtime.commandRevision },
                          })
                        }
                      >
                        仅重试失败主机
                      </Button>
                    ) : null}
                    {recoveryActions.includes('create_rollback_plan') ? (
                      <Button
                        size="small"
                        danger
                        icon={<AnimatedIcon name="rotate-ccw" />}
                        loading={rollbackMutation.isPending}
                        onClick={() => {
                          modal.confirm({
                            title: '为已切换主机创建回滚发版？',
                            content: `仅回滚已切换的 ${latestDeployment.summary.switchedCount} 台主机，未切换主机保持不变。`,
                            okText: '确认创建回滚',
                            okButtonProps: { danger: true },
                            onOk: async () => {
                              await rollbackMutation.mutateAsync({
                                deploymentId: latestDeployment.id,
                                input: { reason: '部分成功止损回滚已切换主机' },
                              })
                            },
                          })
                        }}
                      >
                        为已切换主机创建回滚
                      </Button>
                    ) : null}
                    {recoveryActions.includes('cancel') ? (
                      <Button
                        size="small"
                        danger
                        icon={<AnimatedIcon name="circle-stop" />}
                        loading={cancelMutation.isPending}
                        onClick={() =>
                          cancelMutation.mutate({
                            deploymentId: latestDeployment.id,
                            input: { reason: '人工请求取消' },
                          })
                        }
                      >
                        请求取消
                      </Button>
                    ) : null}
                  </Space>
                ) : null
              }
            >
              <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                {latestDeployment.status === 'partial_success' ? (
                  <ContextFeedback
                    type="warning"
                    showIcon
                    title="当前批次处于部分成功状态：已按分波次策略自动止损。请先补查结果未知主机，再按需仅重试失败主机或仅回滚已切换主机。"
                  />
                ) : null}
                {latestDeployment.status === 'cancel_requested' ? (
                  <ContextFeedback
                    type="info"
                    showIcon
                    title="已向远端发送取消请求（cancel_requested）；若主机失联将自动收敛为结果未知，请通过补查确认最终软链状态。"
                  />
                ) : null}
                {latestDeployment.errorMessage ? (
                  <ContextFeedback type="error" showIcon title={latestDeployment.errorMessage} />
                ) : null}
                <Descriptions
                  size="small"
                  column={3}
                  items={[
                    { key: 'bundle', label: '版本包 ID', children: latestDeployment.releaseBundleId },
                    { key: 'artifact', label: '制品路径', children: latestDeployment.artifactPath || '-' },
                    {
                      key: 'updated',
                      label: '更新时间',
                      children: formatDateTime(latestDeployment.updatedAt),
                    },
                  ]}
                />
              </Space>
            </Card>
          ) : null}

          <AdminTable
            rowKey="vmId"
            tableSize="middle"
            dataSource={hostRows}
            pagination={{ pageSize: 20, hideOnSinglePage: true }}
            columns={
              [
                {
                  title: '虚拟机主机',
                  key: 'host',
                  render: (_, record) => (
                    <Space orientation="vertical" size={2}>
                      <Text strong ellipsis={{ tooltip: true }}>
                        {record.vmName}
                      </Text>
                      <Text type="secondary" ellipsis={{ tooltip: true }}>
                        {record.hostAddress || record.vmId}
                      </Text>
                    </Space>
                  ),
                },
                {
                  title: '波次',
                  key: 'wave',
                  render: (_, record) => (
                    <Space size={4} wrap>
                      <Tag>Wave {record.waveIndex + 1}</Tag>
                      {record.groupKey ? <Tag>{record.groupKey}</Tag> : null}
                    </Space>
                  ),
                },
                {
                  title: '冻结传输通道',
                  key: 'transport',
                  render: (_, record) => {
                    const meta = vmTransportMeta(record.transportMode)
                    return (
                      <Space orientation="vertical" size={2}>
                        <Tag color={meta.color}>{meta.label}</Tag>
                        {record.agentId ? (
                          <Text type="secondary" ellipsis={{ tooltip: true }}>
                            Agent: {record.agentId}
                          </Text>
                        ) : null}
                      </Space>
                    )
                  },
                },
                {
                  title: '三态状态',
                  key: 'statuses',
                  render: (_, record) => {
                    const eff = vmEffectiveStatusMeta(record.targetEffectiveStatus)
                    const ver = vmVerificationStatusMeta(record.verificationStatus)
                    return (
                      <Space size={4} wrap>
                        <Tag color={eff.color}>{eff.label}</Tag>
                        <Tag color={ver.color}>{ver.label}</Tag>
                        {record.activeLockKey ? <Tag color="processing">部署锁持有</Tag> : null}
                      </Space>
                    )
                  },
                },
                {
                  title: '观测版本摘要',
                  key: 'digest',
                  render: (_, record) =>
                    record.observedReleaseDigest ? (
                      <Text
                        code
                        copyable={{ text: record.observedReleaseDigest }}
                        ellipsis={{ tooltip: true }}
                      >
                        {record.observedReleaseDigest.slice(0, 22)}...
                      </Text>
                    ) : (
                      <Text type="secondary">-</Text>
                    ),
                },
                {
                  title: '操作',
                  key: 'actions',
                  render: (_, record) => (
                    <TableRowActionMenu
                      targetLabel={record.vmName}
                      items={[
                        runtime.canDeploy &&
                        latestDeployment &&
                        record.allowedActions.includes('reprobe')
                          ? {
                              key: 'reprobe',
                              label: '补查该主机',
                              icon: <AnimatedIcon name="sync" />,
                              onClick: () =>
                                reprobeMutation.mutate({
                                  deploymentId: latestDeployment.id,
                                  input: { vmIds: [record.vmId] },
                                }),
                            }
                          : null,
                        runtime.canDeploy &&
                        latestDeployment &&
                        record.allowedActions.includes('retry')
                          ? {
                              key: 'retry',
                              label: '重试该主机',
                              icon: <AnimatedIcon name="rotate-cw" />,
                              onClick: () =>
                                retryFailedMutation.mutate({
                                  deploymentId: latestDeployment.id,
                                  input: {
                                    vmIds: [record.vmId],
                                    expectedCommandRevision: runtime.commandRevision,
                                  },
                                }),
                            }
                          : null,
                        runtime.canDeploy &&
                        latestDeployment &&
                        record.allowedActions.includes('rollback')
                          ? {
                              key: 'rollback',
                              label: '回滚该主机',
                              icon: <AnimatedIcon name="rotate-ccw" />,
                              danger: true,
                              onClick: () =>
                                rollbackMutation.mutate({
                                  deploymentId: latestDeployment.id,
                                  input: { vmIds: [record.vmId], reason: '单主机定向回滚' },
                                }),
                            }
                          : null,
                      ]}
                    />
                  ),
                },
              ] satisfies TableColumnsType<HostRowItem>
            }
          />
        </>
      ) : null}

      <Modal
        open={deployOpen}
        title="发起虚拟机原子发版"
        okText="冻结通道并下发"
        confirmLoading={createMutation.isPending}
        destroyOnHidden
        onCancel={() => {
          setDeployOpen(false)
          setDeployError(undefined)
        }}
        onOk={() => void handleDeploySubmit()}
        style={viewportModalStyle}
        styles={operationModalStyles}
      >
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          {deployError ? <ContextFeedback type="error" showIcon title={deployError} /> : null}
          {runtime ? (
            <ContextFeedback
              type="info"
              showIcon
              title={`本次发版将按命令修订 r${runtime.commandRevision} 冻结逐主机通道（ssh_relay / vm_agent），切换软链前强校验制品 SHA-256。`}
            />
          ) : null}
          <Form<VMDeployFormValues>
            form={form}
            layout="vertical"
            initialValues={{ stopOnWaveFailure: true, waveSize: 0 }}
          >
            <Form.Item
              name="releaseBundleId"
              label="就绪版本包"
              rules={[{ required: true, message: '请选择就绪版本包' }]}
            >
              <Select
                placeholder="选择状态为 ready 的文件/安装包版本包"
                onChange={() => form.setFieldValue('artifactFilePath', undefined)}
                options={readyBundles.map((bundle) => ({
                  label: `${bundle.version} (${bundle.artifactKind || 'file_artifact'})`,
                  value: bundle.id,
                }))}
              />
            </Form.Item>
            {selectedBundle?.packageFiles?.length ? (
              <Form.Item name="artifactFilePath" label="指定制品文件（可选）">
                <Select
                  allowClear
                  placeholder="留空则沿用目标配置或唯一文件"
                  options={selectedBundle.packageFiles.map((file) => ({
                    label: `${file.path}${file.arch ? ` (${file.platform || 'linux'}/${file.arch})` : ''}`,
                    value: file.path,
                  }))}
                />
              </Form.Item>
            ) : null}
            <Form.Item name="waveSize" label="分波次主机数（0 表示单波全量）">
              <InputNumber min={0} max={100} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="stopOnWaveFailure" label="波次失败自动止损" valuePropName="checked">
              <Switch />
            </Form.Item>
          </Form>
        </Space>
      </Modal>
    </Space>
  )
}
