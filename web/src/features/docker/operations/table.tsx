import { antdSortOrder, ComputeListToolbar, extractTableSort } from '@/features/compute'
import { SplitInspector } from '@/components/split-card-drawer'
import { useMemo, useState } from 'react'
import { App, Descriptions, Typography } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import { localeText, useI18n } from '@/i18n'
import { dockerApi } from '../docker-api'
import { dockerQueries } from '../queries'
import type { DockerOperation, DockerOperationLog } from '../docker-types'
import {
  DockerAdminTable,
  isAbnormalOperation,
  isPendingOperation,
  normalizePage,
  operationTone,
  pageTablePagination,
  queryData,
  refreshDocker,
  statusTag,
  type DockerFilterState,
  useDockerPermissions,
} from '../shared/ui'
import { AnimatedIcon } from '@/components/animated-icon'

const { Text } = Typography
type OperationPreset = 'all' | 'pending' | 'abnormal' | 'host' | 'project' | 'service'

function operationKindLabel(value: string, localeCode: 'zh_CN' | 'en_US') {
  const labels: Record<string, [string, string]> = {
    host_provision: ['主机构建', 'Host provisioning'],
    project_deploy: ['项目部署', 'Project deployment'],
    service_action: ['服务操作', 'Service action'],
  }
  const label = labels[value]
  return label ? localeText(localeCode, label[0], label[1]) : value
}

function OperationLogDrawer({
  operation,
  logs,
  loading,
  open,
  onClose,
}: {
  operation?: DockerOperation | null
  logs: DockerOperationLog[]
  loading?: boolean
  open: boolean
  onClose: () => void
}) {
  const { localeCode } = useI18n()
  const text = logs.length
    ? logs
        .map(
          (item) =>
            `[${formatDateTime(item.createdAt)}] ${item.logLevel || 'info'} ${item.message}`,
        )
        .join('\n')
    : JSON.stringify(operation?.payload ?? {}, null, 2)
  return (
    <SplitInspector
      title={localeText(localeCode, '操作日志', 'Operation logs')}
      width={400}
      defaultWide
      destroyOnHidden
      dataTestId="docker-operation-logs-inspector"
      open={open}
      onClose={onClose}
    >
      {operation ? (
        <Descriptions size="small" column={2} bordered className="soha-mb-md">
          <Descriptions.Item label={localeText(localeCode, '任务 ID', 'Task ID')}>
            {operation.id}
          </Descriptions.Item>
          <Descriptions.Item label={localeText(localeCode, '状态', 'Status')}>
            {statusTag(operation.status)}
          </Descriptions.Item>
          <Descriptions.Item label={localeText(localeCode, '类型', 'Type')}>
            {operationKindLabel(operation.operationKind ?? '-', localeCode)}
          </Descriptions.Item>
          <Descriptions.Item label={localeText(localeCode, '发起人', 'Requested by')}>
            {operation.requestedBy || '-'}
          </Descriptions.Item>
        </Descriptions>
      ) : null}
      <pre className="soha-code-block" style={{ maxHeight: 560 }}>
        {loading
          ? localeText(localeCode, '日志加载中', 'Loading logs')
          : text || localeText(localeCode, '暂无日志', 'No logs')}
      </pre>
    </SplitInspector>
  )
}

export function OperationsTable({
  embedded = false,
  initialPreset = 'all' as OperationPreset,
}: {
  embedded?: boolean
  initialPreset?: OperationPreset
}) {
  const [filters, setFilters] = useState<DockerFilterState>({
    page: 1,
    pageSize: embedded ? 6 : 15,
  })
  const [selectedOperation, setSelectedOperation] = useState<DockerOperation | null>(null)
  const { dockerModuleEnabled, canCancelOperations, canRetryOperations } = useDockerPermissions()
  const { localeCode } = useI18n()
  const queryClient = useQueryClient()
  const { message, modal } = App.useApp()
  const presetFilter = useMemo<DockerFilterState>(() => {
    if (initialPreset === 'pending') return { pending: true }
    if (initialPreset === 'abnormal') return { abnormal: true }
    if (initialPreset === 'host') return { operationKind: 'host_provision' }
    if (initialPreset === 'project') return { operationKind: 'project_deploy' }
    if (initialPreset === 'service') return { operationKind: 'service_action' }
    return {}
  }, [initialPreset])
  const queryFilters = { ...filters, ...presetFilter }
  const operationsQuery = useQuery(dockerQueries.operations(queryFilters, dockerModuleEnabled))
  const logsQuery = useQuery(
    dockerQueries.operationLogs(selectedOperation?.id ?? '', dockerModuleEnabled),
  )
  const cancelMutation = useMutation({
    mutationFn: dockerApi.cancelOperation,
    onSuccess: () => {
      message.success(localeText(localeCode, '已请求取消任务', 'Task cancellation requested'))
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
  const page = normalizePage(
    operationsQuery.data,
    filters.page ?? 1,
    filters.pageSize ?? (embedded ? 6 : 15),
  )
  const logs = queryData(logsQuery.data, [])
  const columns: ColumnsType<DockerOperation> = [
    {
      key: 'operationKind',
      title: localeText(localeCode, '任务', 'Task'),
      dataIndex: 'operationKind',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'operationKind'),
      fixed: 'left',
      width: 190,
      render: (value, record) => (
        <button
          type="button"
          className="soha-docker-task-primary-trigger"
          onClick={() => setSelectedOperation(record)}
        >
          <Text strong>{operationKindLabel(value, localeCode)}</Text>
          <Text type="secondary">{record.id}</Text>
        </button>
      ),
    },
    {
      key: 'status',
      title: localeText(localeCode, '状态', 'Status'),
      dataIndex: 'status',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'status'),
      width: 115,
      render: (value) => statusTag(value, localeCode),
    },
    {
      key: 'relatedResource',
      title: localeText(localeCode, '关联对象', 'Related resources'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'relatedResource'),
      width: 240,
      render: (_value, record) =>
        [record.hostId, record.projectId, record.serviceId].filter(Boolean).join(' / ') || '-',
    },
    {
      key: 'requestedBy',
      title: localeText(localeCode, '发起人', 'Requested by'),
      dataIndex: 'requestedBy',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'requestedBy'),
      width: 130,
      render: (value) => value || '-',
    },
    {
      key: 'attemptCount',
      title: localeText(localeCode, '尝试', 'Attempts'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'attemptCount'),
      width: 90,
      render: (_value, record) => `${record.attemptCount ?? 0}/${record.maxRetries ?? 0}`,
    },
    {
      key: 'claimedByWorkerId',
      title: 'Worker',
      dataIndex: 'claimedByWorkerId',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'claimedByWorkerId'),
      width: 150,
      render: (value) => value || '-',
    },
    {
      key: 'startedAt',
      title: localeText(localeCode, '开始', 'Started at'),
      dataIndex: 'startedAt',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'startedAt'),
      width: 155,
      render: formatDateTime,
    },
    {
      key: 'finishedAt',
      title: localeText(localeCode, '结束', 'Finished at'),
      dataIndex: 'finishedAt',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'finishedAt'),
      width: 155,
      render: formatDateTime,
    },
    {
      ...tableColumnPresets.action,
      key: 'actions',
      title: localeText(localeCode, '操作', 'Actions'),
      render: (_value, record) => {
        const canCancel =
          canCancelOperations &&
          (record.operationState?.cancelable ?? isPendingOperation(record.status))
        const canRetry =
          canRetryOperations &&
          (record.operationState?.retryable ?? isAbnormalOperation(record.status))
        return (
          <TableRowActionMenu
            targetLabel={record.id}
            items={[
              {
                key: 'logs',
                icon: <AnimatedIcon name="results" />,
                label: localeText(localeCode, '查看日志', 'View logs'),
                onClick: () => setSelectedOperation(record),
              },
              ...(canRetry
                ? [
                    {
                      key: 'retry',
                      icon: <AnimatedIcon name="refresh-cw" />,
                      label: localeText(localeCode, '重试任务', 'Retry task'),
                      disabled: retryMutation.isPending,
                      onClick: () => retryMutation.mutate(record.id),
                    },
                  ]
                : []),
              { type: 'divider' as const },
              ...(canCancel
                ? [
                    {
                      key: 'cancel',
                      icon: <AnimatedIcon name="power" />,
                      label: localeText(localeCode, '取消任务', 'Cancel task'),
                      danger: true,
                      disabled: cancelMutation.isPending,
                      onClick: () =>
                        modal.confirm({
                          title: localeText(localeCode, '确认取消任务？', 'Cancel this task?'),
                          content: record.id,
                          okButtonProps: { danger: true },
                          onOk: () => cancelMutation.mutateAsync(record.id),
                        }),
                    },
                  ]
                : []),
            ]}
          />
        )
      },
    },
  ]
  return (
    <>
      <DockerAdminTable
        rowKey="id"
        toolbar={
          !embedded ? (
            <ComputeListToolbar
              inline
              search={{
                value: filters.search ?? '',
                onChange: (value) =>
                  setFilters((current) => ({ ...current, search: value || undefined, page: 1 })),
                placeholder: localeText(
                  localeCode,
                  '搜索任务、类型、状态或发起人',
                  'Search task, type, or status',
                ),
              }}
            />
          ) : undefined
        }
        enableColumnSelection={!embedded}
        loading={operationsQuery.isLoading}
        dataSource={page.items}
        columns={columns}
        onChange={(_pagination, _filters, sorter) => {
          const next = extractTableSort(sorter)
          setFilters((current) =>
            current.sortBy === next.sortBy && current.sortOrder === next.sortOrder
              ? current
              : { ...current, sortBy: next.sortBy, sortOrder: next.sortOrder, page: 1 },
          )
        }}
        rowClassName={(record: DockerOperation) => `soha-vrt-row-tone-${operationTone(record)}`}
        scroll={{ x: 1280 }}
        pagination={pageTablePagination(page, embedded, setFilters)}
        title={
          embedded ? (
            <Text strong>
              {initialPreset === 'pending'
                ? localeText(localeCode, '待处理任务', 'Pending tasks')
                : localeText(localeCode, '操作记录', 'Operations')}
            </Text>
          ) : undefined
        }
        enableDensity={!embedded}
        refreshing={operationsQuery.isFetching}
        showColumnSettings={!embedded}
        showRefresh={!embedded}
        onRefresh={() => operationsQuery.refetch()}
      />
      <OperationLogDrawer
        operation={selectedOperation}
        logs={logs}
        loading={logsQuery.isLoading}
        open={Boolean(selectedOperation)}
        onClose={() => setSelectedOperation(null)}
      />
    </>
  )
}
