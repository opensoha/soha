import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { SplitInspector } from '@/components/split-card-drawer'
import { ContextFeedback } from '@/components/context-feedback'
import { readableQueryData } from '@/utils/query-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import {
  ComputeListToolbar,
  ComputeMutationFeedback,
  computeSeverityRank,
  matchesComputeSearch,
} from '@/features/compute'
import type { ConnectionCheckResult } from '@opensoha/contracts/gen/ts/sohaapi'
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  App,
  Button,
  Descriptions,
  Modal,
  Popconfirm,
  Space,
  Tabs,
  Tooltip,
  Typography,
} from 'antd'
import type { ColumnsType } from 'antd/es/table'
import type { Key } from 'react'
import { formatDateTime } from '@/utils/time'
import { localeText, useI18n } from '@/i18n'
import { tableColumnPresets } from '@/utils/table-columns'
import { BooleanTag, MetadataTag, StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import {
  virtualizationMutations,
  withVirtualizationMutationSuccess,
} from '@/features/virtualization/mutations'
import { virtualizationQueries } from '@/features/virtualization/queries'
import { useVirtualizationPermissions } from '@/features/virtualization/shared/use-virtualization-permissions'
import { VirtualizationAdminTable } from '@/features/virtualization/shared/ui'
import { TableCellLink, TableCellText } from '@/components/table-cell-content'
import {
  bulkActionSummary,
  clusterRiskScore,
  isAbnormalOperation,
  isSyncOperation,
  latestNonEmptyOperationMessage,
  localTableSummary,
  operationKindLabel,
  operationTime,
  providerLabel,
  riskReasons,
} from '@/features/virtualization/virtualization-model'
import { VirtualizationConnectionStepModal } from './create-page'
import { WorkerPoolsPanel } from './worker-pools'
import { CapacityPolicyPanel } from './capacity-policy'
import '@/features/virtualization/virtualization-workbench.css'
import type {
  VirtualizationCluster,
  VirtualizationConnectionDeleteDependencies,
  VirtualizationOperation,
} from '@/features/virtualization/virtualization-types'
import { AnimatedIcon } from '@/components/animated-icon'

const { Text } = Typography

const tableEllipsis = { showTitle: false } as const

type ClusterInspectorTab = 'overview' | 'worker-pools' | 'capacity' | 'operations'

function statusTag(value?: string) {
  if (!value) return <Text type="secondary">-</Text>
  return <StatusTag value={value} />
}

function tableTooltipText(value: unknown) {
  const text = String(value ?? '').trim() || '-'
  return <TableCellText className="soha-vrt-table-tooltip-text" value={text} />
}

function dependencySampleText(samples?: VirtualizationConnectionDeleteDependencies['vmSamples']) {
  const names = (samples ?? [])
    .map((item) => item.name || item.externalId || item.id)
    .filter(Boolean)
  return names.length > 0 ? names.slice(0, 3).join('、') : '-'
}

function ConnectionDeletePreview({
  dependencies,
}: {
  dependencies: VirtualizationConnectionDeleteDependencies
}) {
  const pendingTaskCount = dependencies.pendingTaskCount ?? 0
  const forceRequired = dependencies.forceRequired === true
  return (
    <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
      {pendingTaskCount > 0 ? (
        <ContextFeedback
          type="warning"
          showIcon
          title="存在未完成任务"
          description="请先取消或等待 queued/running 任务结束后再删除连接。"
        />
      ) : forceRequired ? (
        <ContextFeedback
          type="warning"
          showIcon
          title="仅删除 Soha 中的连接与同步记录"
          description="不会删除 PVE/KubeVirt 中的 VM、镜像、磁盘或其他 Provider 资源。确认后会删除 Soha 连接和本地同步记录，并为历史任务保留连接与 VM 快照。"
        />
      ) : (
        <ContextFeedback
          type="info"
          showIcon
          title="仅删除 Soha 中的连接"
          description="不会删除 PVE/KubeVirt 中的任何 Provider 资源。"
        />
      )}
      <Descriptions size="small" column={2} bordered>
        <Descriptions.Item label="VM">{dependencies.vmCount ?? 0}</Descriptions.Item>
        <Descriptions.Item label="镜像">{dependencies.imageCount ?? 0}</Descriptions.Item>
        <Descriptions.Item label="规格">{dependencies.flavorCount ?? 0}</Descriptions.Item>
        <Descriptions.Item label="历史任务">{dependencies.taskCount ?? 0}</Descriptions.Item>
        <Descriptions.Item label="未完成任务">{pendingTaskCount}</Descriptions.Item>
        <Descriptions.Item label="Docker Host">
          {dependencies.dockerHostCount ?? 0}
        </Descriptions.Item>
        <Descriptions.Item label="VM 样例" span={2}>
          {dependencySampleText(dependencies.vmSamples)}
        </Descriptions.Item>
        <Descriptions.Item label="任务样例" span={2}>
          {dependencySampleText(dependencies.taskSamples)}
        </Descriptions.Item>
      </Descriptions>
    </Space>
  )
}

export function VirtualizationClustersPage() {
  const [inspectedCluster, setInspectedCluster] = useState<{
    id: string
    tab: ClusterInspectorTab
  } | null>(null)
  const [editing, setEditing] = useState<VirtualizationCluster | null>(null)
  const [editorOpen, setEditorOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [selectedClusterRowKeys, setSelectedClusterRowKeys] = useState<React.Key[]>([])
  const [deletePreview, setDeletePreview] = useState<{
    cluster: VirtualizationCluster
    dependencies: VirtualizationConnectionDeleteDependencies
  } | null>(null)
  const {
    virtualizationModuleEnabled,
    canCreateClusters,
    canUpdateClusters,
    canDeleteClusters,
    canTestClusters,
    canSyncClusters,
    canViewVMOperations,
    canViewWorkerPools,
  } = useVirtualizationPermissions()
  const queryClient = useQueryClient()
  const { message, modal } = App.useApp()
  const { localeCode } = useI18n()
  const clustersQuery = useQuery(virtualizationQueries.clusters(virtualizationModuleEnabled))
  const clusterOperationsQuery = useQuery(
    virtualizationQueries.operations(
      {},
      virtualizationModuleEnabled && canViewVMOperations && Boolean(inspectedCluster),
    ),
  )
  const deletePreviewMutation = useMutation(virtualizationMutations.clusterDeleteDependencies())
  const deleteMutation = useMutation({
    ...withVirtualizationMutationSuccess(virtualizationMutations.deleteCluster(queryClient), () => {
      message.success('连接已删除')
      setDeletePreview(null)
    }),
    onError: (error: Error) => void message.error(error.message),
  })
  const testMutation = useMutation(
    withVirtualizationMutationSuccess(
      virtualizationMutations.testCluster(queryClient),
      (result, id) => showTestResults([{ status: 'fulfilled', value: result }], [id]),
    ),
  )
  const syncMutation = useMutation(
    withVirtualizationMutationSuccess(virtualizationMutations.syncCluster(queryClient), () =>
      message.success('同步任务已提交'),
    ),
  )
  const batchSyncMutation = useMutation(
    withVirtualizationMutationSuccess(
      virtualizationMutations.syncClusters(queryClient),
      (_response, ids) => {
        message.success(`已提交 ${ids.length} 个连接的同步任务`)
        setSelectedClusterRowKeys([])
      },
    ),
  )
  const batchTestMutation = useMutation(
    withVirtualizationMutationSuccess(
      virtualizationMutations.testClusters(queryClient),
      (results, ids) => {
        showTestResults(results, ids)
        setSelectedClusterRowKeys([])
      },
    ),
  )

  function showTestResults(results: PromiseSettledResult<ConnectionCheckResult>[], ids: string[]) {
    modal.info({
      title: localeText(localeCode, '连接测试结果', 'Connection test results'),
      icon: null,
      width: 560,
      content: (
        <Space
          orientation="vertical"
          style={{ width: '100%', maxHeight: '55vh', overflowY: 'auto' }}
        >
          {results.map((entry, index) => {
            const result = entry.status === 'fulfilled' ? entry.value : undefined
            const healthy = result?.healthy === true
            const details = result
              ? [result.message, result.reason, result.nextAction].filter(
                  (value): value is string => typeof value === 'string' && value.length > 0,
                )
              : [
                  entry.status === 'rejected' && entry.reason instanceof Error
                    ? entry.reason.message
                    : localeText(localeCode, '请求失败', 'Request failed'),
                ]
            return (
              <ContextFeedback
                key={ids[index]}
                type={healthy ? 'success' : 'error'}
                showIcon
                title={`${clustersQuery.data?.find((item) => item.id === ids[index])?.name || ids[index]} · ${healthy ? localeText(localeCode, '连接正常', 'Connected') : localeText(localeCode, '连接异常', 'Connection failed')}`}
                description={[...new Set(details)].join(' · ') || undefined}
              />
            )
          })}
        </Space>
      ),
    })
  }

  function openInspector(cluster: VirtualizationCluster, tab: ClusterInspectorTab = 'overview') {
    setEditorOpen(false)
    setEditing(null)
    setInspectedCluster({ id: cluster.id, tab })
  }

  function openEditor(record?: VirtualizationCluster) {
    setInspectedCluster(null)
    setEditing(record ?? null)
    setEditorOpen(true)
  }

  const allClusters = readableQueryData(clustersQuery) ?? []
  const activeCluster = useMemo(
    () =>
      inspectedCluster
        ? (allClusters.find((item) => item.id === inspectedCluster.id) ?? null)
        : null,
    [allClusters, inspectedCluster],
  )

  const clusterRows = useMemo(() => {
    return [...allClusters]
      .filter((record) =>
        matchesComputeSearch(search, [
          record.id,
          record.name,
          record.provider,
          providerLabel(record.provider),
          record.endpoint,
          record.region,
          record.kubernetesClusterId,
          record.status,
          record.health,
          record.riskLevel,
          record.enabled !== false ? '启用 enabled' : '禁用 停用 disabled',
          record.lastSyncedAt ? '已同步 synced' : '未同步 never_synced',
          riskReasons(record).length > 0 ? '异常 abnormal risk' : '正常 normal healthy',
          record.description,
          record.config,
          riskReasons(record),
        ]),
      )
      .sort(
        (left, right) =>
          clusterRiskScore(left) - clusterRiskScore(right) || left.name.localeCompare(right.name),
      )
  }, [allClusters, search])

  const clusterOperations = canViewVMOperations
    ? (readableQueryData(clusterOperationsQuery) ?? [])
    : []

  function operationsForConnection(connectionId?: string): VirtualizationOperation[] {
    if (!connectionId) return []
    const items = Array.isArray(clusterOperations) ? clusterOperations : []
    return items.filter((item) => item.connectionId === connectionId)
  }

  const columns: ColumnsType<VirtualizationCluster> = [
    {
      title: localeText(localeCode, '名称', 'Name'),
      dataIndex: 'name',
      sorter: (left, right) => (left.name || '').localeCompare(right.name || ''),
      render: (value: string, record) => (
        <TableCellLink label={value || '-'} onClick={() => openInspector(record, 'overview')} />
      ),
      ellipsis: tableEllipsis,
      width: 168,
    },
    {
      title: localeText(localeCode, '提供方', 'Provider'),
      dataIndex: 'provider',
      sorter: (left, right) => (left.provider || '').localeCompare(right.provider || ''),
      render: (value: string) => (
        <MetadataTag label={providerLabel(value)} tone={value === 'pve' ? 'gold' : 'blue'} />
      ),
      width: 108,
    },
    {
      title: localeText(localeCode, '接入目标', 'Target'),
      sorter: (left, right) => {
        const l =
          left.provider === 'kubevirt' ? left.kubernetesClusterId || '' : left.endpoint || ''
        const r =
          right.provider === 'kubevirt' ? right.kubernetesClusterId || '' : right.endpoint || ''
        return l.localeCompare(r)
      },
      render: (_value, record) =>
        tableTooltipText(
          record.provider === 'kubevirt'
            ? record.kubernetesClusterId || '-'
            : record.endpoint || '-',
        ),
      ellipsis: tableEllipsis,
      width: 196,
    },
    {
      title: localeText(localeCode, '健康', 'Health'),
      dataIndex: 'health',
      sorter: (left, right) =>
        computeSeverityRank(left.health || left.status) -
        computeSeverityRank(right.health || right.status),
      render: (value, record) => statusTag(value || record.status),
      width: 96,
    },
    {
      title: localeText(localeCode, '风险', 'Risk'),
      sorter: (left, right) => clusterRiskScore(left) - clusterRiskScore(right),
      render: (_value, record) => {
        const reasons = riskReasons(record).join(' / ') || localeText(localeCode, '正常', 'Normal')
        const value =
          record.riskLevel ||
          (reasons === localeText(localeCode, '正常', 'Normal') ? 'normal' : 'warning')
        return (
          <Tooltip title={reasons}>
            <span>
              <StatusTag value={value} />
            </span>
          </Tooltip>
        )
      },
      width: 92,
    },
    {
      ...tableColumnPresets.action,
      key: 'actions',
      title: localeText(localeCode, '操作', 'Actions'),
      render: (_value, record) => (
        <TableRowActionMenu
          targetLabel={record.name}
          items={[
            {
              key: 'details',
              icon: <AnimatedIcon name="server" />,
              label: localeText(localeCode, '查看详情', 'Inspect platform'),
              onClick: () => openInspector(record, 'overview'),
            },
            ...(record.provider === 'pve'
              ? [
                  {
                    key: 'capacity',
                    icon: <AnimatedIcon name="network" />,
                    label: localeText(localeCode, '容量与超分', 'Capacity & overcommit'),
                    onClick: () => openInspector(record, 'capacity'),
                  },
                ]
              : []),
            ...(canViewWorkerPools && record.provider === 'pve'
              ? [
                  {
                    key: 'worker-pools',
                    icon: <AnimatedIcon name="network" />,
                    label: localeText(localeCode, '节点池', 'Worker pools'),
                    onClick: () => openInspector(record, 'worker-pools'),
                  },
                ]
              : []),
            ...(canTestClusters
              ? [
                  {
                    key: 'test',
                    icon: <AnimatedIcon name="zap" />,
                    label: localeText(localeCode, '测试连接', 'Test connection'),
                    disabled: batchTestMutation.isPending || testMutation.isPending,
                    onClick: () => testMutation.mutate(record.id),
                  },
                ]
              : []),
            ...(canSyncClusters
              ? [
                  {
                    key: 'sync',
                    icon: <AnimatedIcon name="cloud-sync" />,
                    label: localeText(localeCode, '同步连接', 'Sync connection'),
                    onClick: () => syncMutation.mutate(record.id),
                  },
                ]
              : []),
            ...(canUpdateClusters
              ? [
                  {
                    key: 'edit',
                    icon: <AnimatedIcon name="pencil" />,
                    label: localeText(localeCode, '编辑连接', 'Edit connection'),
                    onClick: () => openEditor(record),
                  },
                ]
              : []),
            { type: 'divider' as const },
            ...(canDeleteClusters
              ? [
                  {
                    key: 'delete',
                    icon: <AnimatedIcon name="trash-2" />,
                    label: localeText(localeCode, '删除连接', 'Delete connection'),
                    danger: true,
                    disabled: deletePreviewMutation.isPending || deleteMutation.isPending,
                    onClick: () =>
                      deletePreviewMutation.mutate(record.id, {
                        onSuccess: (dependencies) =>
                          setDeletePreview({ cluster: record, dependencies }),
                      }),
                  },
                ]
              : []),
          ]}
        />
      ),
    },
  ]

  const deletePendingTaskCount = deletePreview?.dependencies.pendingTaskCount ?? 0
  const deleteForceRequired = deletePreview?.dependencies.forceRequired === true
  const deleteBlocked = deletePendingTaskCount > 0

  const activeOperations = activeCluster ? operationsForConnection(activeCluster.id) : []
  const failedSync = activeOperations.find(
    (item) => isSyncOperation(item) && isAbnormalOperation(item.status),
  )
  const latestAbnormal = activeOperations.find((item) => isAbnormalOperation(item.status))
  const highlightedRowId = inspectedCluster?.id ?? (editorOpen ? editing?.id : undefined)

  return (
    <div className="soha-page soha-virtualization-page">
      <ReadFeedback
        query={clustersQuery}
        label={localeText(localeCode, '集群连接', 'Cluster connections')}
      />
      <ComputeMutationFeedback
        operations={[
          {
            readOnly: true,
            label: localeText(localeCode, '连接检查', 'Connection check'),
            mutation: testMutation,
            target: testMutation.variables,
            receipt: {
              message: localeText(
                localeCode,
                '连接检查结果已返回',
                'Connection check result received',
              ),
            },
          },
          {
            label: localeText(localeCode, '资源同步', 'Resource synchronization'),
            mutation: syncMutation,
            target: syncMutation.variables,
            receipt: {
              message: localeText(
                localeCode,
                '同步任务已提交，请核对任务结果',
                'Sync task submitted; check the task result',
              ),
              taskId: syncMutation.data?.id,
              domain: 'virtualization',
            },
          },
          {
            label: localeText(localeCode, '批量同步', 'Batch synchronization'),
            mutation: batchSyncMutation,
            target: batchSyncMutation.variables?.join(' · '),
            receipt: {
              message: localeText(
                localeCode,
                '批量同步请求已提交',
                'Batch synchronization submitted',
              ),
              taskIds: batchSyncMutation.data?.map((operation) => operation.id),
              domain: 'virtualization',
            },
          },
          {
            readOnly: true,
            label: localeText(localeCode, '批量检查', 'Batch connection check'),
            mutation: batchTestMutation,
            target: batchTestMutation.variables?.join(' · '),
            receipt: {
              message: localeText(localeCode, '批量检查结果已返回', 'Batch check results received'),
            },
          },
          {
            label: localeText(localeCode, '删除连接', 'Delete connection'),
            mutation: deleteMutation,
            target: deleteMutation.variables?.id,
            receipt: {
              message: localeText(localeCode, '连接记录已删除', 'Connection record deleted'),
            },
          },
          {
            readOnly: true,
            label: localeText(localeCode, '删除依赖检查', 'Deletion dependency check'),
            mutation: deletePreviewMutation,
            target: deletePreviewMutation.variables,
          },
        ]}
      />
      {batchSyncMutation.error ? (
        <Typography.Text type="warning">
          {localeText(
            localeCode,
            '批量请求可能已部分提交，请逐连接核对任务后再重试。',
            'Some batch requests may have been submitted; check each connection before retrying.',
          )}
        </Typography.Text>
      ) : null}
      <VirtualizationAdminTable
        localSorting
        toolbar={
          <ComputeListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: localeText(
                localeCode,
                '搜索平台、地址、区域或状态',
                'Search platform, region, status',
              ),
            }}
          />
        }
        toolbarExtra={
          <>
            {selectedClusterRowKeys.length > 0 ? (
              <Space size={6} wrap>
                <Text type="secondary">
                  {localeText(
                    localeCode,
                    `已选 ${selectedClusterRowKeys.length} 项`,
                    `${selectedClusterRowKeys.length} selected`,
                  )}
                </Text>
                {canTestClusters ? (
                  <Popconfirm
                    title={localeText(
                      localeCode,
                      '确认批量测试连接？',
                      'Test selected connections?',
                    )}
                    description={bulkActionSummary(
                      '将测试',
                      clusterRows
                        .filter((record) => selectedClusterRowKeys.includes(record.id))
                        .map((record) => record.name),
                    )}
                    onConfirm={() => batchTestMutation.mutate(selectedClusterRowKeys.map(String))}
                  >
                    <Button loading={batchTestMutation.isPending} disabled={testMutation.isPending}>
                      {localeText(localeCode, '批量测试', 'Test selected')}
                    </Button>
                  </Popconfirm>
                ) : null}
                {canSyncClusters ? (
                  <Popconfirm
                    title={localeText(
                      localeCode,
                      '确认批量同步连接？',
                      'Sync selected connections?',
                    )}
                    description={bulkActionSummary(
                      '将同步',
                      clusterRows
                        .filter((record) => selectedClusterRowKeys.includes(record.id))
                        .map((record) => record.name),
                    )}
                    onConfirm={() => batchSyncMutation.mutate(selectedClusterRowKeys.map(String))}
                  >
                    <Button type="primary" loading={batchSyncMutation.isPending}>
                      {localeText(localeCode, '批量同步', 'Sync selected')}
                    </Button>
                  </Popconfirm>
                ) : null}
                <Button onClick={() => setSelectedClusterRowKeys([])}>
                  {localeText(localeCode, '清空', 'Clear')}
                </Button>
              </Space>
            ) : null}
            <span className="soha-compute-toolbar__summary">
              {localeText(localeCode, `共 ${clusterRows.length} 个`, `${clusterRows.length} total`)}
            </span>
          </>
        }
        showRefresh
        refreshing={clustersQuery.isFetching}
        onRefresh={() => {
          void clustersQuery.refetch()
        }}
        primaryActions={
          canCreateClusters ? (
            <Button type="primary" icon={<AnimatedIcon name="plus" />} onClick={() => openEditor()}>
              {localeText(localeCode, '新增平台', 'Add platform')}
            </Button>
          ) : null
        }
        empty={
          clustersQuery.isError
            ? localeText(localeCode, '数据读取失败，请先重试', 'Read failed; retry first')
            : undefined
        }
        rowKey="id"
        rowClassName={(record: VirtualizationCluster) =>
          highlightedRowId === record.id ? 'soha-table-row-inspected' : ''
        }
        rowSelection={{
          selectedRowKeys: selectedClusterRowKeys,
          onChange: (keys: Key[]) => setSelectedClusterRowKeys(keys),
        }}
        loading={clustersQuery.isLoading}
        dataSource={clusterRows}
        columns={columns}
        paginationSummary={localeText(
          localeCode,
          localTableSummary(clusterRows.length, allClusters.length),
          `${clusterRows.length} of ${allClusters.length}`,
        )}
      />
      <SplitInspector
        open={Boolean(activeCluster) && !editorOpen}
        width={520}
        destroyOnHidden
        dataTestId="virtualization-cluster-inspector"
        title={activeCluster ? activeCluster.name : localeText(localeCode, '平台详情', 'Platform')}
        extra={
          activeCluster ? (
            <Space size={6}>
              {canTestClusters ? (
                <Button
                  size="small"
                  loading={testMutation.isPending}
                  onClick={() => testMutation.mutate(activeCluster.id)}
                >
                  {localeText(localeCode, '测试', 'Test')}
                </Button>
              ) : null}
              {canSyncClusters ? (
                <Button
                  size="small"
                  loading={syncMutation.isPending}
                  onClick={() => syncMutation.mutate(activeCluster.id)}
                >
                  {localeText(localeCode, '同步', 'Sync')}
                </Button>
              ) : null}
              {canUpdateClusters ? (
                <Button
                  size="small"
                  icon={<AnimatedIcon name="pencil" />}
                  onClick={() => openEditor(activeCluster)}
                >
                  {localeText(localeCode, '编辑', 'Edit')}
                </Button>
              ) : null}
            </Space>
          ) : undefined
        }
        onClose={() => setInspectedCluster(null)}
      >
        {activeCluster ? (
          <Tabs
            size="small"
            activeKey={inspectedCluster?.tab ?? 'overview'}
            onChange={(nextTab) =>
              setInspectedCluster({ id: activeCluster.id, tab: nextTab as ClusterInspectorTab })
            }
            items={[
              {
                key: 'overview',
                label: localeText(localeCode, '配置概览', 'Overview'),
                children: (
                  <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
                    <Descriptions size="small" column={1} bordered>
                      <Descriptions.Item label={localeText(localeCode, '提供方', 'Provider')}>
                        <MetadataTag
                          label={providerLabel(activeCluster.provider)}
                          tone={activeCluster.provider === 'pve' ? 'gold' : 'blue'}
                        />
                      </Descriptions.Item>
                      <Descriptions.Item label="Endpoint / Cluster">
                        {activeCluster.provider === 'kubevirt'
                          ? activeCluster.kubernetesClusterId || '-'
                          : activeCluster.endpoint || '-'}
                      </Descriptions.Item>
                      <Descriptions.Item
                        label={localeText(localeCode, '默认命名空间', 'Default namespace')}
                      >
                        {activeCluster.defaultNamespace || '-'}
                      </Descriptions.Item>
                      <Descriptions.Item label={localeText(localeCode, '校验 TLS', 'Verify TLS')}>
                        <BooleanTag
                          value={activeCluster.verifyTls !== false}
                          trueLabel={localeText(localeCode, '开启', 'On')}
                          falseLabel={localeText(localeCode, '关闭', 'Off')}
                        />
                      </Descriptions.Item>
                      <Descriptions.Item label={localeText(localeCode, '最近同步', 'Last sync')}>
                        {formatDateTime(activeCluster.lastSyncedAt)}
                      </Descriptions.Item>
                      <Descriptions.Item label={localeText(localeCode, '区域', 'Region')}>
                        {activeCluster.region || '-'}
                      </Descriptions.Item>
                      <Descriptions.Item label={localeText(localeCode, '风险等级', 'Risk level')}>
                        <StatusTag value={activeCluster.riskLevel || 'normal'} />
                      </Descriptions.Item>
                      <Descriptions.Item label={localeText(localeCode, '凭证', 'Credentials')}>
                        <BooleanTag
                          value={activeCluster.credentialConfigured !== false}
                          trueLabel={localeText(localeCode, '已配置', 'Configured')}
                          falseLabel={localeText(localeCode, '未配置', 'Not configured')}
                          falseColor="error"
                        />
                      </Descriptions.Item>
                      <Descriptions.Item label={localeText(localeCode, '风险说明', 'Risk details')}>
                        {riskReasons(activeCluster).join(' / ') ||
                          localeText(localeCode, '正常', 'Normal')}
                      </Descriptions.Item>
                      {activeCluster.provider === 'kubevirt' ? (
                        <>
                          <Descriptions.Item label="Console Backend">
                            {String(
                              activeCluster.config?.backendUrl || activeCluster.endpoint || '-',
                            )}
                          </Descriptions.Item>
                          <Descriptions.Item label="Prometheus">
                            {String(activeCluster.config?.prometheusUrl || '-')}
                          </Descriptions.Item>
                        </>
                      ) : (
                        <>
                          <Descriptions.Item label="PVE 默认节点">
                            {String(activeCluster.config?.defaultNode || '-')}
                          </Descriptions.Item>
                          <Descriptions.Item label="PVE 默认存储">
                            {String(activeCluster.config?.defaultStorage || '-')}
                          </Descriptions.Item>
                          <Descriptions.Item label="PVE 默认网桥">
                            {String(activeCluster.config?.defaultBridge || '-')}
                          </Descriptions.Item>
                          <Descriptions.Item label="PVE Snippet Storage">
                            {String(
                              activeCluster.config?.defaultSnippetStorage ||
                                activeCluster.config?.snippetStorage ||
                                '-',
                            )}
                          </Descriptions.Item>
                        </>
                      )}
                      <Descriptions.Item label={localeText(localeCode, '描述', 'Description')}>
                        {activeCluster.description || '-'}
                      </Descriptions.Item>
                      <Descriptions.Item
                        label={localeText(localeCode, '最近失败同步', 'Latest failed sync')}
                      >
                        {failedSync
                          ? `${operationKindLabel(failedSync, localeCode)} · ${latestNonEmptyOperationMessage(failedSync)}`
                          : '-'}
                      </Descriptions.Item>
                      <Descriptions.Item
                        label={localeText(localeCode, '最近异常任务', 'Latest abnormal task')}
                      >
                        {latestAbnormal
                          ? `${operationKindLabel(latestAbnormal, localeCode)} · ${latestNonEmptyOperationMessage(latestAbnormal)}`
                          : '-'}
                      </Descriptions.Item>
                    </Descriptions>
                  </Space>
                ),
              },
              ...(activeCluster.provider === 'pve' && canViewWorkerPools
                ? [
                    {
                      key: 'worker-pools',
                      label: localeText(localeCode, '节点池', 'Worker pools'),
                      children: <WorkerPoolsPanel connection={activeCluster} />,
                    },
                  ]
                : []),
              ...(activeCluster.provider === 'pve'
                ? [
                    {
                      key: 'capacity',
                      label: localeText(localeCode, '容量策略', 'Capacity policy'),
                      children: (
                        <CapacityPolicyPanel
                          connection={activeCluster}
                          canUpdate={canUpdateClusters}
                        />
                      ),
                    },
                  ]
                : []),
              {
                key: 'operations',
                label: localeText(localeCode, '同步与任务', 'Sync & operations'),
                children:
                  activeOperations.length === 0 ? (
                    <Text type="secondary">
                      {localeText(localeCode, '暂无近期任务记录', 'No recent operation records')}
                    </Text>
                  ) : (
                    <Space orientation="vertical" size="small" style={{ width: '100%' }}>
                      {activeOperations.slice(0, 20).map((op) => (
                        <ContextFeedback
                          key={op.id}
                          type={
                            isAbnormalOperation(op.status)
                              ? 'error'
                              : op.status === 'completed'
                                ? 'success'
                                : 'info'
                          }
                          title={
                            <Space size={8} wrap>
                              <span>{operationKindLabel(op, localeCode)}</span>
                              {statusTag(op.status)}
                              <Text type="secondary">{formatDateTime(operationTime(op))}</Text>
                            </Space>
                          }
                          description={latestNonEmptyOperationMessage(op) || op.id}
                        />
                      ))}
                    </Space>
                  ),
              },
            ]}
          />
        ) : null}
      </SplitInspector>
      <Modal
        title={
          deletePreview
            ? localeText(
                localeCode,
                `删除连接：${deletePreview.cluster.name}`,
                `Delete connection: ${deletePreview.cluster.name}`,
              )
            : localeText(localeCode, '删除连接', 'Delete connection')
        }
        open={Boolean(deletePreview)}
        okText={
          deleteForceRequired
            ? localeText(localeCode, '确认从 Soha 删除', 'Remove from Soha')
            : localeText(localeCode, '确认删除连接', 'Delete connection')
        }
        cancelText={localeText(localeCode, '取消', 'Cancel')}
        okButtonProps={{ danger: true, disabled: deleteBlocked, loading: deleteMutation.isPending }}
        onOk={() => {
          if (!deletePreview || deleteBlocked) return
          deleteMutation.mutate({ id: deletePreview.cluster.id, force: deleteForceRequired })
        }}
        onCancel={() => setDeletePreview(null)}
        style={viewportModalStyle}
        styles={operationModalStyles}
        destroyOnHidden
      >
        {deletePreview ? (
          <ConnectionDeletePreview dependencies={deletePreview.dependencies} />
        ) : null}
      </Modal>
      <VirtualizationConnectionStepModal
        editing={editing}
        open={editorOpen}
        onClose={() => {
          setEditorOpen(false)
          setEditing(null)
        }}
      />
    </div>
  )
}
