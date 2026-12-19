import { App, Button, Descriptions, Space, Typography } from 'antd'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatedIcon } from '@/components/animated-icon'
import { ReadFeedback } from '@/components/request-feedback'
import { ComputeMutationFeedback } from '@/features/compute'
import { localeText, useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import { dockerApi } from '../docker-api'
import { dockerQueries } from '../queries'
import {
  isAbnormalOperation,
  isPendingOperation,
  queryData,
  refreshDocker,
  statusTag,
  useDockerPermissions,
} from '../shared/ui'

const { Text } = Typography

function operationKindLabel(value: string | undefined, localeCode: 'zh_CN' | 'en_US') {
  const labels: Record<string, [string, string]> = {
    host_provision: ['主机构建', 'Host provisioning'],
    project_deploy: ['项目部署', 'Project deployment'],
    service_action: ['服务操作', 'Service action'],
  }
  const label = value ? labels[value] : undefined
  return label ? localeText(localeCode, label[0], label[1]) : value || '-'
}

export interface DockerOperationLogViewerProps {
  operationId: string
  compact?: boolean
  className?: string
}

/** Reusable inline viewer for Docker domain operation status, cancel/retry, and logs. */
export function DockerOperationLogViewer({
  operationId,
  compact = false,
  className,
}: DockerOperationLogViewerProps) {
  const { localeCode } = useI18n()
  const { message, modal } = App.useApp()
  const queryClient = useQueryClient()
  const { dockerModuleEnabled, canViewOperations, canCancelOperations, canRetryOperations } =
    useDockerPermissions()
  const enabled = dockerModuleEnabled && canViewOperations && Boolean(operationId.trim())

  const operationQuery = useQuery({
    ...dockerQueries.operation(operationId, enabled),
    refetchInterval: (query) => {
      const status = query.state.data?.status
      return status && isPendingOperation(status) ? 3_000 : false
    },
  })
  const operation = readableQueryData(operationQuery)
  const pending = Boolean(operation?.status && isPendingOperation(operation.status))

  const logsQuery = useQuery({
    ...dockerQueries.operationLogs(operationId, enabled),
    refetchInterval: pending ? 3_000 : false,
  })

  const cancelMutation = useMutation({
    mutationFn: dockerApi.cancelOperation,
    onSuccess: () => {
      message.success(localeText(localeCode, '已请求取消操作', 'Cancellation requested'))
      refreshDocker(queryClient)
    },
  })
  const retryMutation = useMutation({
    mutationFn: dockerApi.retryOperation,
    onSuccess: () => {
      message.success(localeText(localeCode, '重试任务已提交', 'Retry task submitted'))
      refreshDocker(queryClient)
    },
  })

  const logs = queryData(readableQueryData(logsQuery), [])
  const logText = logs.length
    ? logs
        .map(
          (item) =>
            `[${formatDateTime(item.createdAt)}] ${item.logLevel || 'info'} ${item.message}`,
        )
        .join('\n')
    : operation?.result && Object.keys(operation.result).length > 0
      ? JSON.stringify(operation.result, null, 2)
      : ''

  const canCancel =
    canCancelOperations && Boolean(operation) && (operation?.operationState?.cancelable ?? pending)
  const canRetry =
    canRetryOperations &&
    Boolean(operation) &&
    (operation?.operationState?.retryable ??
      Boolean(operation && isAbnormalOperation(operation.status)))

  const summaryMessage =
    (typeof operation?.result?.message === 'string' && operation.result.message) ||
    (typeof operation?.result?.error === 'string' && operation.result.error) ||
    undefined

  return (
    <div
      className={['soha-docker-op-log-viewer', className].filter(Boolean).join(' ')}
      data-testid="docker-operation-log-viewer"
    >
      <Space orientation="vertical" size="small" style={{ width: '100%' }}>
        <ReadFeedback
          query={operationQuery}
          label={localeText(localeCode, 'Docker 操作详情', 'Docker operation')}
        />
        <ReadFeedback
          query={logsQuery}
          label={localeText(localeCode, 'Docker 执行日志', 'Docker operation logs')}
        />
        <ComputeMutationFeedback
          operations={[
            {
              label: localeText(localeCode, '取消操作', 'Cancel operation'),
              mutation: cancelMutation,
              target: operationId,
            },
            {
              label: localeText(localeCode, '重试操作', 'Retry operation'),
              mutation: retryMutation,
              target: operationId,
            },
          ]}
        />
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            flexWrap: 'wrap',
            gap: 8,
          }}
        >
          <Space size={6} wrap>
            <Text strong>{operationKindLabel(operation?.operationKind, localeCode)}</Text>
            {operation?.status ? statusTag(operation.status, localeCode) : null}
          </Space>
          <Space size={6} wrap>
            <Button
              size="small"
              icon={<AnimatedIcon name="refresh-cw" />}
              loading={operationQuery.isFetching || logsQuery.isFetching}
              onClick={() => {
                void operationQuery.refetch()
                void logsQuery.refetch()
              }}
            >
              {localeText(localeCode, '刷新', 'Refresh')}
            </Button>
            {canRetry ? (
              <Button
                size="small"
                type="primary"
                loading={retryMutation.isPending}
                onClick={() => retryMutation.mutate(operationId)}
              >
                {localeText(localeCode, '重试', 'Retry')}
              </Button>
            ) : null}
            {canCancel ? (
              <Button
                size="small"
                danger
                loading={cancelMutation.isPending}
                onClick={() =>
                  modal.confirm({
                    title: localeText(localeCode, '确认取消此操作？', 'Cancel this operation?'),
                    content: operationId,
                    okButtonProps: { danger: true },
                    onOk: () => cancelMutation.mutateAsync(operationId),
                  })
                }
              >
                {localeText(localeCode, '取消', 'Cancel')}
              </Button>
            ) : null}
          </Space>
        </div>
        <Descriptions size="small" bordered column={compact ? 1 : 2}>
          <Descriptions.Item label={localeText(localeCode, '操作 ID', 'Operation ID')}>
            <Text code copyable>
              {operationId}
            </Text>
          </Descriptions.Item>
          <Descriptions.Item label={localeText(localeCode, '状态', 'Status')}>
            {operation?.status ? statusTag(operation.status, localeCode) : '-'}
          </Descriptions.Item>
          <Descriptions.Item label={localeText(localeCode, '主机 ID', 'Host ID')}>
            {operation?.hostId || '-'}
          </Descriptions.Item>
          <Descriptions.Item label={localeText(localeCode, '项目 ID', 'Project ID')}>
            {operation?.projectId || '-'}
          </Descriptions.Item>
          <Descriptions.Item label={localeText(localeCode, '开始时间', 'Started at')}>
            {formatDateTime(operation?.startedAt)}
          </Descriptions.Item>
          <Descriptions.Item label={localeText(localeCode, '结束时间', 'Finished at')}>
            {formatDateTime(operation?.finishedAt)}
          </Descriptions.Item>
          {summaryMessage ? (
            <Descriptions.Item
              label={localeText(localeCode, '消息', 'Message')}
              span={compact ? 1 : 2}
            >
              {summaryMessage}
            </Descriptions.Item>
          ) : null}
        </Descriptions>
        <pre className="soha-code-block" style={{ maxHeight: compact ? 260 : 480, margin: 0 }}>
          {logsQuery.isLoading && !logs.length
            ? localeText(localeCode, '日志加载中...', 'Loading logs...')
            : logText || localeText(localeCode, '暂无执行日志', 'No execution logs')}
        </pre>
      </Space>
    </div>
  )
}
