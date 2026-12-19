import { SplitInspector } from '@/components/split-card-drawer'
import { readableQueryData } from '@/utils/query-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import {
  antdSortOrder,
  ComputeListToolbar,
  ComputeMutationFeedback,
  extractTableSort,
} from '@/features/compute'
import { useState } from 'react'
import { App, Space, Typography } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { tableColumnPresets } from '@/utils/table-columns'
import { localeText, useI18n } from '@/i18n'
import { dockerApi } from '../docker-api'
import { dockerQueries } from '../queries'
import { DockerProjectLogsPanel } from '../runtime/logs-panel'
import type { DockerService } from '../docker-types'
import {
  DockerAdminTable,
  formatBytes,
  formatPercent,
  normalizePage,
  operationActionLabel,
  pageTablePagination,
  refreshDocker,
  statusTag,
  type DockerFilterState,
  useDockerOptions,
  useDockerPermissions,
} from '../shared/ui'
import { AnimatedIcon } from '@/components/animated-icon'

const { Text } = Typography

export function ServicesTable({
  embedded = false,
  fixedProjectId,
  logInspectorActive,
  onLogInspectorChange,
}: {
  embedded?: boolean
  fixedProjectId?: string
  logInspectorActive?: boolean
  onLogInspectorChange?: (open: boolean) => void
}) {
  const [filters, setFilters] = useState<DockerFilterState>({
    page: 1,
    pageSize: embedded ? 5 : 15,
    projectId: fixedProjectId,
  })
  const [logService, setLogService] = useState<DockerService | null>(null)
  const showToolbar = !embedded && !fixedProjectId
  const {
    dockerModuleEnabled,
    canStartServices,
    canStopServices,
    canRestartServices,
    canViewServiceLogs,
  } = useDockerPermissions()
  const { hostOptions, projectOptions } = useDockerOptions({ includeServices: false })
  const queryClient = useQueryClient()
  const { message } = App.useApp()
  const { localeCode } = useI18n()
  const servicesQuery = useQuery(dockerQueries.services(filters, dockerModuleEnabled))
  const actionMutation = useMutation({
    mutationFn: ({ id, action }: { id: string; action: string }) =>
      dockerApi.serviceAction(id, action),
    onSuccess: (_response, variables) => {
      message.success(
        localeText(
          localeCode,
          `${operationActionLabel(variables.action, localeCode)}任务已提交`,
          `${operationActionLabel(variables.action, localeCode)} task submitted`,
        ),
      )
      refreshDocker(queryClient)
    },
  })
  const page = normalizePage(
    readableQueryData(servicesQuery),
    filters.page ?? 1,
    filters.pageSize ?? (embedded ? 5 : 15),
  )
  const serviceActions = [
    { action: 'restart', allowed: canRestartServices, icon: <AnimatedIcon name="refresh-cw" /> },
    { action: 'start', allowed: canStartServices, icon: <AnimatedIcon name="play-circle" /> },
    { action: 'stop', allowed: canStopServices, icon: <AnimatedIcon name="power" /> },
  ].filter((item) => item.allowed)
  const columns: ColumnsType<DockerService> = [
    {
      key: 'name',
      title: localeText(localeCode, '服务', 'Service'),
      dataIndex: 'name',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'name'),
      fixed: 'left',
      width: 180,
      render: (value, record) => (
        <Space orientation="vertical" size={0}>
          <Text ellipsis={{ tooltip: true }} strong>
            {value}
          </Text>
          <Text ellipsis={{ tooltip: true }} type="secondary">
            {record.containerId || record.id}
          </Text>
        </Space>
      ),
    },
    {
      key: 'status',
      title: localeText(localeCode, '状态', 'Status'),
      dataIndex: 'status',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'status'),
      width: 110,
      render: (value) => statusTag(value, localeCode),
    },
    {
      key: 'image',
      title: localeText(localeCode, '镜像', 'Image'),
      dataIndex: 'image',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'image'),
      width: 240,
      render: (value) => value || '-',
    },
    {
      key: 'projectId',
      title: localeText(localeCode, '项目', 'Project'),
      dataIndex: 'projectId',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'projectId'),
      width: 180,
      render: (value) => projectOptions.find((item) => item.value === value)?.label || value,
    },
    {
      key: 'hostId',
      title: localeText(localeCode, '主机', 'Host'),
      dataIndex: 'hostId',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'hostId'),
      width: 170,
      render: (value) => hostOptions.find((item) => item.value === value)?.label || value,
    },
    {
      key: 'cpuPercent',
      title: 'CPU',
      dataIndex: 'cpuPercent',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'cpuPercent'),
      width: 90,
      render: formatPercent,
    },
    {
      key: 'memoryBytes',
      title: localeText(localeCode, '内存', 'Memory'),
      dataIndex: 'memoryBytes',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'memoryBytes'),
      width: 110,
      render: formatBytes,
    },
    {
      key: 'network',
      title: localeText(localeCode, '网络', 'Network'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'network'),
      width: 150,
      render: (_value, record) =>
        `${formatBytes(record.networkRxBytes)} / ${formatBytes(record.networkTxBytes)}`,
    },
    {
      key: 'restartCount',
      title: localeText(localeCode, '重启', 'Restarts'),
      dataIndex: 'restartCount',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'restartCount'),
      width: 80,
    },
    {
      ...tableColumnPresets.action,
      key: 'actions',
      title: localeText(localeCode, '操作', 'Actions'),
      render: (_value, record) => (
        <TableRowActionMenu
          targetLabel={record.name}
          items={[
            ...(canViewServiceLogs
              ? [
                  {
                    key: 'logs',
                    icon: <AnimatedIcon name="results" />,
                    label: localeText(localeCode, '查看日志', 'View logs'),
                    onClick: () => {
                      setLogService(record)
                      onLogInspectorChange?.(true)
                    },
                  },
                ]
              : []),
            ...serviceActions.map(({ action, icon }) => ({
              key: action,
              icon,
              label: operationActionLabel(action, localeCode),
              disabled: actionMutation.isPending,
              onClick: () => actionMutation.mutate({ id: record.id, action }),
            })),
          ]}
        />
      ),
    },
  ]
  return (
    <>
      <SplitInspector
        title={localeText(
          localeCode,
          `服务日志 · ${logService?.name ?? ''}`,
          `Service logs · ${logService?.name ?? ''}`,
        )}
        open={logService !== null && (logInspectorActive ?? true)}
        onClose={() => {
          setLogService(null)
          onLogInspectorChange?.(false)
        }}
        width={400}
        defaultWide
        destroyOnHidden
        dataTestId="docker-service-logs-inspector"
      >
        {logService ? (
          <DockerProjectLogsPanel
            enabled={dockerModuleEnabled && canViewServiceLogs}
            projectId={logService.projectId}
            serviceName={logService.name}
            serviceOptions={[{ label: logService.name, value: logService.name }]}
            servicesLoading={false}
            onServiceChange={() => {}}
          />
        ) : null}
      </SplitInspector>
      <ReadFeedback
        query={servicesQuery}
        label={localeText(localeCode, '容器服务', 'Container services')}
      />
      <ComputeMutationFeedback
        operations={[
          {
            label: localeText(localeCode, '容器服务操作', 'Container service operation'),
            mutation: actionMutation,
            target: actionMutation.variables?.id,
            receipt: {
              message: localeText(
                localeCode,
                '服务操作任务已提交，请核对执行结果',
                'Service task submitted; check the execution result',
              ),
              taskId: actionMutation.data?.id,
              domain: 'container_runtime',
            },
          },
        ]}
      />
      <DockerAdminTable
        toolbar={
          showToolbar ? (
            <ComputeListToolbar
              inline
              search={{
                value: filters.search ?? '',
                onChange: (value) =>
                  setFilters((current) => ({ ...current, search: value || undefined, page: 1 })),
                placeholder: localeText(
                  localeCode,
                  '搜索服务、镜像、容器或主机',
                  'Search service, image, or host',
                ),
              }}
            />
          ) : undefined
        }
        empty={
          servicesQuery.isError
            ? localeText(localeCode, '数据读取失败，请先重试', 'Read failed; retry first')
            : undefined
        }
        rowKey="id"
        enableColumnSelection={!embedded}
        loading={servicesQuery.isLoading}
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
        scroll={{ x: 1440 }}
        pagination={pageTablePagination(page, embedded, setFilters)}
        enableDensity={!embedded}
        refreshing={servicesQuery.isFetching}
        showColumnSettings={!embedded}
        showRefresh={!embedded}
        onRefresh={() => servicesQuery.refetch()}
      />
    </>
  )
}
