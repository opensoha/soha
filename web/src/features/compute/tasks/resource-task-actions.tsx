import { useState } from 'react'
import { App, Empty, Modal, Popconfirm, Space, Spin, Typography } from 'antd'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ManagementIconButton } from '@/components/management-list'
import { StatusTag } from '@/components/status-tag'
import { AnimatedIcon } from '@/components/animated-icon'
import { api } from '@/services/api-client'
import { formatDateTime } from '@/utils/time'
import { localeText, useI18n } from '@/i18n'
import { computeKeys } from '../keys'

const { Text } = Typography

export interface ComputeDomainOperationSummary {
  id: string
  domain: 'virtualization' | 'container_runtime'
  status: string
  resources: Array<{ kind: string; id: string }>
  summary?: string
  availableActions: Array<'logs' | 'cancel' | 'retry'>
}

interface OperationLogEntry {
  id?: string
  logLevel?: string
  message: string
  createdAt?: string
}

const ACTIVE_OPERATION_STATUSES = new Set(['queued', 'running', 'pending', 'canceling'])
const RETRYABLE_OPERATION_STATUSES = new Set(['failed', 'timeout', 'canceled'])

/** Map a Docker domain operation into a resource-bound summary for B1 table cells. */
export function fromDockerOperation(op: {
  id: string
  hostId?: string
  projectId?: string
  serviceId?: string
  status?: string
  operationKind?: string
  operationState?: { cancelable?: boolean; retryable?: boolean }
}): ComputeDomainOperationSummary {
  const status = String(op.status || '').toLowerCase()
  const resources: Array<{ kind: string; id: string }> = []
  if (op.hostId) resources.push({ kind: 'runtime_host', id: op.hostId })
  if (op.projectId) resources.push({ kind: 'project', id: op.projectId })
  if (op.serviceId) resources.push({ kind: 'service', id: op.serviceId })

  const availableActions: Array<'logs' | 'cancel' | 'retry'> = ['logs']
  if (op.operationState?.cancelable ?? ACTIVE_OPERATION_STATUSES.has(status)) {
    availableActions.push('cancel')
  }
  if (op.operationState?.retryable ?? RETRYABLE_OPERATION_STATUSES.has(status)) {
    availableActions.push('retry')
  }

  return {
    id: op.id,
    domain: 'container_runtime',
    status: op.status || 'unknown',
    resources,
    summary: op.operationKind,
    availableActions,
  }
}

/** Map a virtualization domain operation into a resource-bound summary for B1 table cells. */
export function fromVirtualizationOperation(op: {
  id: string
  connectionId?: string
  vmId?: string
  status?: string
  message?: string
  allowedActions?: string[]
}): ComputeDomainOperationSummary {
  const status = String(op.status || '').toLowerCase()
  const resources: Array<{ kind: string; id: string }> = []
  if (op.connectionId) resources.push({ kind: 'connection', id: op.connectionId })
  if (op.vmId) resources.push({ kind: 'vm', id: op.vmId })

  const availableActions: Array<'logs' | 'cancel' | 'retry'> = ['logs']
  const allowCancel = op.allowedActions
    ? op.allowedActions.includes('cancel')
    : ACTIVE_OPERATION_STATUSES.has(status)
  const allowRetry = op.allowedActions
    ? op.allowedActions.includes('retry')
    : RETRYABLE_OPERATION_STATUSES.has(status)
  if (allowCancel) availableActions.push('cancel')
  if (allowRetry) availableActions.push('retry')

  return {
    id: op.id,
    domain: 'virtualization',
    status: op.status || 'unknown',
    resources,
    summary: op.message,
    availableActions,
  }
}

/** Return the first matching operation for a normalized resource kind and id. */
export function latestTaskForResource(
  tasks: ComputeDomainOperationSummary[],
  resourceKind: string,
  resourceId: string,
) {
  return tasks.find((task) =>
    task.resources.some((resource) => resource.kind === resourceKind && resource.id === resourceId),
  )
}

function operationBasePath(domain: ComputeDomainOperationSummary['domain'], id: string) {
  const encodedId = encodeURIComponent(id)
  return domain === 'virtualization'
    ? `/virtualization/operations/${encodedId}`
    : `/docker/operations/${encodedId}`
}

/** Render inline resource operation status with domain-local cancel, retry, and log modal actions. */
export function ResourceTaskActions({
  task,
}: {
  task?: ComputeDomainOperationSummary
  resourceKind: string
  resourceId: string
}) {
  const queryClient = useQueryClient()
  const { localeCode } = useI18n()
  const { message } = App.useApp()
  const [logsOpen, setLogsOpen] = useState(false)
  const [logsLoading, setLogsLoading] = useState(false)
  const [logs, setLogs] = useState<OperationLogEntry[]>([])

  const invalidateOperations = () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: computeKeys.all }),
      queryClient.invalidateQueries({ queryKey: computeKeys.domainOperations('container_runtime') }),
      queryClient.invalidateQueries({ queryKey: computeKeys.domainOperations('virtualization') }),
    ])

  const cancelMutation = useMutation({
    mutationFn: async (current: ComputeDomainOperationSummary) =>
      api.post(`${operationBasePath(current.domain, current.id)}/cancel`),
    onSuccess: invalidateOperations,
  })

  const retryMutation = useMutation({
    mutationFn: async (current: ComputeDomainOperationSummary) =>
      api.post(`${operationBasePath(current.domain, current.id)}/retry`),
    onSuccess: invalidateOperations,
  })

  if (!task) return <Text type="secondary">-</Text>

  const openLogs = async () => {
    setLogsOpen(true)
    setLogsLoading(true)
    try {
      const response = await api.get<{ data?: OperationLogEntry[]; items?: OperationLogEntry[] }>(
        `${operationBasePath(task.domain, task.id)}/logs`,
      )
      setLogs(response.data ?? response.items ?? [])
    } catch {
      setLogs([])
      void message.error(localeText(localeCode, '加载操作日志失败', 'Failed to load operation logs'))
    } finally {
      setLogsLoading(false)
    }
  }

  const mutate = (action: 'cancel' | 'retry') => {
    if (cancelMutation.isPending || retryMutation.isPending) return
    const mutation = action === 'cancel' ? cancelMutation : retryMutation
    mutation.mutate(task, {
      onSuccess: () =>
        void message.success(
          action === 'cancel'
            ? localeText(localeCode, '取消请求已提交', 'Cancellation requested')
            : localeText(localeCode, '重试请求已提交', 'Retry requested'),
        ),
      onError: () =>
        void message.error(
          action === 'cancel'
            ? localeText(localeCode, '取消操作失败', 'Failed to cancel operation')
            : localeText(localeCode, '重试操作失败', 'Failed to retry operation'),
        ),
    })
  }

  return (
    <>
      <span className="soha-resource-task-cell">
        <Space size={4} wrap={false}>
          <StatusTag value={task.status} />
          {task.availableActions.includes('logs') ? (
            <ManagementIconButton
              aria-label={localeText(localeCode, '查看最近任务日志', 'View latest operation logs')}
              size="small"
              tooltip={localeText(localeCode, '查看日志', 'View logs')}
              icon={<AnimatedIcon name="results" />}
              onClick={() => void openLogs()}
            />
          ) : null}
          {task.availableActions.includes('cancel') ? (
            <Popconfirm
              title={localeText(localeCode, '确认取消操作？', 'Cancel this operation?')}
              onConfirm={() => mutate('cancel')}
            >
              <ManagementIconButton
                aria-label={localeText(localeCode, '取消最近任务', 'Cancel latest operation')}
                size="small"
                danger
                tooltip={localeText(localeCode, '取消', 'Cancel')}
                icon={<AnimatedIcon name="circle-stop" />}
                disabled={cancelMutation.isPending || retryMutation.isPending}
                loading={cancelMutation.isPending}
              />
            </Popconfirm>
          ) : null}
          {task.availableActions.includes('retry') ? (
            <Popconfirm
              title={localeText(localeCode, '确认重试操作？', 'Retry this operation?')}
              onConfirm={() => mutate('retry')}
            >
              <ManagementIconButton
                aria-label={localeText(localeCode, '重试最近任务', 'Retry latest operation')}
                size="small"
                tooltip={localeText(localeCode, '重试', 'Retry')}
                icon={<AnimatedIcon name="rotate-cw" />}
                disabled={cancelMutation.isPending || retryMutation.isPending}
                loading={retryMutation.isPending}
              />
            </Popconfirm>
          ) : null}
        </Space>
      </span>
      <Modal
        open={logsOpen}
        title={localeText(localeCode, `操作日志 · ${task.id}`, `Operation logs · ${task.id}`)}
        footer={null}
        width={680}
        destroyOnHidden
        onCancel={() => setLogsOpen(false)}
      >
        <Spin spinning={Boolean(logsLoading)}>
          {logs.length ? (
            <ul className="soha-compute-task-log-list">
              {logs.map((entry, index) => (
                <li key={entry.id ?? String(index)}>
                  <Space orientation="vertical" size={2} style={{ width: '100%' }}>
                    <Space size={8} wrap>
                      {entry.logLevel ? <Text code>{entry.logLevel}</Text> : null}
                      {entry.createdAt ? (
                        <Text type="secondary">{formatDateTime(entry.createdAt)}</Text>
                      ) : null}
                    </Space>
                    <Text>{entry.message}</Text>
                  </Space>
                </li>
              ))}
            </ul>
          ) : (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={localeText(localeCode, '暂无操作日志', 'No operation logs')}
            />
          )}
        </Spin>
      </Modal>
    </>
  )
}
