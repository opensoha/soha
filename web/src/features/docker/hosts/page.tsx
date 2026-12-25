import { readableQueryData } from '@/utils/query-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import {
  antdSortOrder,
  ComputeListToolbar,
  ComputeMutationFeedback,
  ComputeSplitLink,
  extractTableSort,
  useComputeSplitSelection,
} from '@/features/compute'
import { useState } from 'react'
import { App, Button, Space } from 'antd'
import type { ColumnsType } from 'antd/es/table'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { MetadataTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { formatDateTime } from '@/utils/time'
import { tableColumnPresets } from '@/utils/table-columns'
import { localeText, useI18n } from '@/i18n'
import { dockerApi } from '../docker-api'
import { dockerQueries } from '../queries'
import type { DockerHost, DockerQuickCreateHostInput } from '../docker-types'
import { RuntimeHostModal } from './create-page'
import {
  DockerAdminTable,
  architectureTag,
  compactRecord,
  formatBytes,
  normalizePage,
  pageTablePagination,
  refreshDocker,
  statusTag,
  type DockerFilterState,
  useDockerPermissions,
} from '../shared/ui'
import { AnimatedIcon } from '@/components/animated-icon'

interface QuickCreateHostFormValues extends DockerQuickCreateHostInput {
  memoryGiB?: number
  diskGiB?: number
}

export function buildQuickHostPayload(
  values: QuickCreateHostFormValues,
): DockerQuickCreateHostInput {
  return compactRecord({
    ...values,
    memoryBytes: values.memoryGiB ? Math.round(values.memoryGiB * 1024 ** 3) : values.memoryBytes,
    diskBytes: values.diskGiB ? Math.round(values.diskGiB * 1024 ** 3) : values.diskBytes,
    memoryGiB: undefined,
    diskGiB: undefined,
  })
}

function HostsTable({ embedded = false }: { embedded?: boolean }) {
  const [filters, setFilters] = useState<DockerFilterState>({
    page: 1,
    pageSize: embedded ? 5 : 15,
  })
  const [editorOpen, setEditorOpen] = useState(false)
  const [editing, setEditing] = useState<DockerHost | null>(null)
  const { dockerModuleEnabled, canCreateHosts, canUpdateHosts, canDeleteHosts } =
    useDockerPermissions()
  const { isResourceSelected } = useComputeSplitSelection('/compute/runtimes/hosts')
  const queryClient = useQueryClient()
  const { message, modal } = App.useApp()
  const { localeCode } = useI18n()
  const hostsQuery = useQuery(dockerQueries.hosts(filters, dockerModuleEnabled))
  const deleteMutation = useMutation({
    mutationFn: dockerApi.deleteHost,
    onSuccess: () => {
      message.success(localeText(localeCode, '主机已删除', 'Host deleted'))
      refreshDocker(queryClient)
    },
  })
  const page = normalizePage(
    readableQueryData(hostsQuery),
    filters.page ?? 1,
    filters.pageSize ?? (embedded ? 5 : 15),
  )

  const columns: ColumnsType<DockerHost> = [
    {
      key: 'name',
      title: localeText(localeCode, '名称', 'Name'),
      dataIndex: 'name',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'name'),
      fixed: 'left',
      width: 190,
      render: (value, record) => (
        <ComputeSplitLink
          to={`/compute/runtimes/hosts/${encodeURIComponent(record.id)}`}
          label={value || record.id}
        />
      ),
    },
    {
      key: 'status',
      title: localeText(localeCode, '状态', 'Status'),
      dataIndex: 'status',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'status'),
      width: 110,
      render: statusTag,
    },
    {
      key: 'architecture',
      title: localeText(localeCode, '架构', 'Architecture'),
      dataIndex: 'architecture',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'architecture'),
      width: 92,
      render: architectureTag,
    },
    {
      key: 'endpoint',
      title: 'Endpoint',
      dataIndex: 'endpoint',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'endpoint'),
      width: 168,
      render: (value, record) => value || record.ipAddress || '-',
    },
    {
      key: 'carrier',
      title: localeText(localeCode, '承载形态', 'Carrier'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'carrier'),
      width: 180,
      render: (_value, record) =>
        record.vmId ? (
          <Space size={6} wrap>
            <MetadataTag label={localeText(localeCode, 'VM 承载', 'VM-backed')} tone="cyan" />
            <ComputeSplitLink
              to={`/compute/virtualization/vms/${encodeURIComponent(record.vmId)}`}
              label={record.vmName || record.vmId}
            />
          </Space>
        ) : (
          <MetadataTag label={localeText(localeCode, '独立主机', 'Standalone')} tone="blue" />
        ),
    },
    {
      key: 'cpuCoreCount',
      title: localeText(localeCode, '规格', 'Resources'),
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'cpuCoreCount'),
      width: 172,
      render: (_value, record) => {
        const values = [
          record.cpuCoreCount ? (
            <MetadataTag key="cpu" label={`${record.cpuCoreCount} CPU`} tone="purple" />
          ) : null,
          record.memoryBytes ? (
            <MetadataTag key="memory" label={formatBytes(record.memoryBytes)} tone="cyan" />
          ) : null,
          record.diskBytes ? (
            <MetadataTag key="disk" label={formatBytes(record.diskBytes)} tone="gold" />
          ) : null,
        ].filter(Boolean)
        return values.length > 0 ? <Space size={4}>{values}</Space> : '-'
      },
    },
    {
      key: 'lastHeartbeatAt',
      title: localeText(localeCode, '心跳', 'Heartbeat'),
      dataIndex: 'lastHeartbeatAt',
      sorter: true,
      sortOrder: antdSortOrder(filters.sortBy, filters.sortOrder, 'lastHeartbeatAt'),
      width: 146,
      render: formatDateTime,
    },
    {
      ...tableColumnPresets.action,
      key: 'actions',
      title: localeText(localeCode, '操作', 'Actions'),
      render: (_value, record) => (
        <TableRowActionMenu
          targetLabel={record.name}
          items={[
            ...(canUpdateHosts
              ? [
                  {
                    key: 'edit',
                    icon: <AnimatedIcon name="pencil" />,
                    label: localeText(localeCode, '编辑主机', 'Edit host'),
                    onClick: () => {
                      setEditing(record)
                      setEditorOpen(true)
                    },
                  },
                ]
              : []),
            { type: 'divider' as const },
            ...(canDeleteHosts
              ? [
                  {
                    key: 'delete',
                    icon: <AnimatedIcon name="trash-2" />,
                    label: localeText(localeCode, '删除主机', 'Delete host'),
                    danger: true,
                    onClick: () =>
                      modal.confirm({
                        title: localeText(
                          localeCode,
                          '确认删除 Docker 主机？',
                          'Delete this Docker host?',
                        ),
                        content: record.name,
                        okButtonProps: { danger: true },
                        onOk: () => deleteMutation.mutateAsync(record.id),
                      }),
                  },
                ]
              : []),
          ]}
        />
      ),
    },
  ]

  return (
    <>
      <ReadFeedback
        query={hostsQuery}
        label={localeText(localeCode, '运行时主机', 'Runtime hosts')}
      />
      <ComputeMutationFeedback
        operations={[
          {
            label: localeText(localeCode, '删除主机记录', 'Delete host record'),
            mutation: deleteMutation,
            target: deleteMutation.variables,
            receipt: { message: localeText(localeCode, '主机记录已删除', 'Host record deleted') },
          },
        ]}
      />
      <DockerAdminTable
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
                  '搜索主机、IP、架构或载体',
                  'Search host, IP, arch, carrier',
                ),
              }}
            />
          ) : undefined
        }
        toolbarExtra={
          !embedded ? (
            <span className="soha-compute-toolbar__summary">
              {localeText(localeCode, `共 ${page.total} 台`, `${page.total} total`)}
            </span>
          ) : undefined
        }
        primaryActions={
          !embedded && canCreateHosts ? (
            <Button
              type="primary"
              icon={<AnimatedIcon name="plus" />}
              onClick={() => {
                setEditing(null)
                setEditorOpen(true)
              }}
            >
              {localeText(localeCode, '新增主机', 'Add host')}
            </Button>
          ) : null
        }
        empty={
          hostsQuery.isError
            ? localeText(localeCode, '数据读取失败，请先重试', 'Read failed; retry first')
            : undefined
        }
        rowKey="id"
        enableColumnSelection={!embedded}
        loading={hostsQuery.isLoading}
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
        rowClassName={(record: DockerHost) =>
          isResourceSelected(record.id) || (editorOpen && editing?.id === record.id)
            ? 'soha-table-row-inspected'
            : ''
        }
        pagination={pageTablePagination(page, embedded, setFilters)}
        enableDensity={!embedded}
        refreshing={hostsQuery.isFetching}
        showColumnSettings={!embedded}
        showRefresh={!embedded}
        onRefresh={() => void hostsQuery.refetch()}
      />
      <RuntimeHostModal
        editing={editing}
        open={editorOpen}
        onClose={() => {
          setEditorOpen(false)
          setEditing(null)
        }}
      />
    </>
  )
}

export function DockerHostsPage() {
  return (
    <div className="soha-page soha-docker-page">
      <HostsTable />
    </div>
  )
}
