import { ResourceNameLink } from '../shared/resource-table-cells'
import { KubernetesResourceTable } from '../shared/kubernetes-resource-table'
import {
  ManagementState,
  ManagementTableToolbar,
  ManagementRefreshButton,
} from '@/components/management-list'
import { MetadataTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { NodeStateTags } from '../shared/node-state-tags'
import { useAIPageContext } from '@/features/copilot'
import { useKubernetesResourceStream } from '../shared/resource-stream'
import { ResourceStreamStatus } from '../shared/resource-stream-status'
import { ResourceSearchInput } from '@/features/platform/shared/resource-search-input'
import {
  matchesCompiledSearch,
  useResourceSearch,
} from '@/features/platform/shared/resource-search'
import { useWorkloadTableDensity } from '../workloads/shared/list-controls'
import '../styles/base.css'
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { armPlatformSplitDetail } from '@/stores/platform-split-detail-store'
import { readableQueryData } from '@/utils/query-feedback'
import { formatAgeSeconds } from '@/utils/time'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Grid, Space, type TableColumnsType } from 'antd'
import { useCallback, useMemo } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { nodeQueries } from './queries'
import { toClusterScope } from './scope'
import type { ClusterNode } from './types'
import { useNodeActions } from './use-node-actions'
import { useNodeMonitoring } from './use-node-monitoring'
import { NODE_LIST_METRIC_MINUTES, nodeReady, nodeUsage } from './node-list-model'
import { NodeTaints, NodeUsageCell } from './node-cells'
import './nodes-list-page.css'
import './node-detail.css'

export function ClusterNodesPage() {
  const { t, localeCode } = useI18n()
  const navigate = useNavigate()
  const zh = localeCode === 'zh_CN'
  const pinColumns = Boolean(Grid.useBreakpoint().md)
  const queryClient = useQueryClient()
  const { clusterId } = usePlatformScopeStore()
  const scope = toClusterScope(clusterId)
  const search = useResourceSearch()
  const { tableSize, densityButton } = useWorkloadTableDensity(localeCode)
  const nodeListQuery = nodeQueries.list(scope)
  const nodeStream = useKubernetesResourceStream({
    clusterId,
    kinds: ['Node', 'Pod', 'Event'],
    eventDebounceMs: 250,
    onEvent: () => void queryClient.invalidateQueries({ queryKey: nodeListQuery.queryKey }),
    onFallback: () => {
      if (queryClient.getQueryState(nodeListQuery.queryKey)?.status !== 'error')
        void queryClient.invalidateQueries({ queryKey: nodeListQuery.queryKey })
    },
    onResyncRequired: () => queryClient.invalidateQueries({ queryKey: nodeListQuery.queryKey }),
  })
  const nodesQuery = useQuery(nodeListQuery)
  const nodes = readableQueryData(nodesQuery) ?? []
  const actions = useNodeActions({ scope, nodes })
  const monitoring = useNodeMonitoring(clusterId, undefined, NODE_LIST_METRIC_MINUTES)
  const rows = useMemo(
    () =>
      nodes.filter((node) =>
        matchesCompiledSearch(
          [
            node.name,
            node.internalIp,
            node.status,
            nodeReady(node.status ?? '') ? 'ready' : 'not-ready',
            node.unschedulable ? 'cordoned' : 'schedulable',
            node.version,
            ...(node.roles ?? []),
            ...Object.entries(node.labels ?? {}).map(([k, v]) => `${k}=${v}`),
            ...(node.taints ?? []).map((t) => `${t.key}=${t.value ?? ''}:${t.effect}`),
          ],
          search.compiled,
        ),
      ),
    [nodes, search.compiled],
  )
  const nameCollator = useMemo(
    () => new Intl.Collator(zh ? 'zh-CN' : 'en-US', { numeric: true, sensitivity: 'base' }),
    [zh],
  )
  const detailPath = useCallback(
    (name: string, tab = 'overview') =>
      `/cluster-resources/nodes/${encodeURIComponent(name)}?${new URLSearchParams({ clusterId: clusterId ?? '', tab })}`,
    [clusterId],
  )
  useAIPageContext({
    sourceWorkbench: 'platform',
    sourceTitle: zh ? '集群节点' : 'Cluster nodes',
    entityKind: 'kubernetes.node-list',
    entityName: clusterId || 'nodes',
    clusterId: clusterId ?? undefined,
    node: actions.editingNodeName ?? undefined,
    visibleFilters: { keyword: search.keyword, regexMode: search.regexMode },
    pinnedData: { nodeCount: nodes.length },
  })
  const { column: actionColumn, isDraining } = actions
  const { metrics, canRead: canReadMonitoring, query: monitoringQuery } = monitoring
  const monitoringFailed = monitoringQuery.isError
  const monitoringLoading = monitoringQuery.isLoading
  const columns = useMemo<TableColumnsType<ClusterNode>>(
    () => [
      {
        title: zh ? '名称' : 'Name',
        dataIndex: 'name',
        width: 300,
        fixed: pinColumns ? 'left' : undefined,
        ellipsis: { showTitle: false },
        defaultSortOrder: 'ascend',
        sorter: (a, b) => nameCollator.compare(a.name, b.name),
        render: (name: string) => {
          const targetPath = detailPath(name)
          return (
            <Link
              className="soha-node-name"
              to={targetPath}
              onClick={(event) => armPlatformSplitDetail(targetPath, event)}
            >
              <TableCellText value={name} />
            </Link>
          )
        },
      },
      {
        title: zh ? '状态' : 'Status',
        dataIndex: 'status',
        width: 160,
        minWidth: zh ? 156 : 202,
        render: (_, n) => (
          <NodeStateTags
            status={n.status}
            cordoned={n.unschedulable}
            conditions={n.conditions}
            draining={isDraining(n.name)}
          />
        ),
      },
      {
        title: zh ? '角色' : 'Roles',
        dataIndex: 'roles',
        width: 128,
        minWidth: 92,
        render: (roles: string[]) => (
          <Space size={4} wrap>
            {roles?.length ? roles.map((r) => <MetadataTag key={r} label={r} />) : '—'}
          </Space>
        ),
      },
      {
        title: 'Pods',
        dataIndex: 'podCount',
        width: 68,
        render: (count: number, n) => (
          <ResourceNameLink
            name={String(count)}
            to={detailPath(n.name, 'pods')}
            onNavigate={navigate}
          />
        ),
      },
      ...(
        [
          { kind: 'cpu', key: 'hostCpu', title: 'CPU', width: 180 },
          { kind: 'memory', key: 'hostMemory', title: zh ? '内存' : 'Memory', width: 180 },
          {
            kind: 'tcp',
            key: 'tcpEstablished',
            title: zh ? 'TCP 已建立连接' : 'Established TCP connections',
            width: zh ? 184 : 218,
          },
        ] as const
      ).map(({ kind, key, title, width }) => ({
        key,
        title,
        width,
        className: 'soha-node-trend-column',
        minWidth: !zh && kind === 'tcp' ? width : 158,
        sorter: (a: ClusterNode, b: ClusterNode) =>
          (nodeUsage(metrics, a, kind).value ?? -1) - (nodeUsage(metrics, b, kind).value ?? -1),
        render: (_: unknown, node: ClusterNode) => (
          <NodeUsageCell
            kind={kind}
            usage={nodeUsage(metrics, node, kind)}
            canRead={canReadMonitoring}
            failed={monitoringFailed}
            loading={monitoringLoading}
            showTrend
          />
        ),
      })),
      { title: 'IP', dataIndex: 'internalIp', width: 144, render: (v: string) => v || '—' },
      {
        title: zh ? '版本' : 'Version',
        dataIndex: 'version',
        width: 130,
        render: (v: string) => v || '—',
      },
      {
        title: zh ? '污点' : 'Taints',
        key: 'taints',
        width: 180,
        minWidth: 144,
        render: (_, n) => <NodeTaints taints={n.taints} compact />,
      },
      {
        title: zh ? '时长' : 'Age',
        dataIndex: 'ageSeconds',
        width: 68,
        render: (v: number) => formatAgeSeconds(v),
      },
      actionColumn,
    ],
    [
      zh,
      pinColumns,
      nameCollator,
      detailPath,
      navigate,
      isDraining,
      actionColumn,
      metrics,
      canReadMonitoring,
      monitoringFailed,
      monitoringLoading,
    ],
  )
  return (
    <div className="soha-page soha-cluster-nodes-page">
      {actions.feedback}
      {!clusterId ? (
        <ManagementState
          compact
          kind="select-scope"
          title={t('common.pleaseSelectCluster', '请选择集群')}
        />
      ) : (
        <KubernetesResourceTable
          resourceKey="nodes"
          resourceLabel={t('common.nodes', 'Nodes')}
          allRows={nodes}
          filterKey={search.filterKey}
          scopeMode="cluster"
          toolbarLeading={
            <ResourceSearchInput
              value={search.keyword}
              onChange={search.setKeyword}
              regexMode={search.regexMode}
              onRegexModeChange={search.setRegexMode}
              invalid={search.compiled.invalid}
              invalidMessage={search.compiled.error}
              placeholder={zh ? '搜索名称 / IP / 标签 / 污点' : 'Name / IP / labels / taints'}
            />
          }
          error={nodesQuery.error}
          hasReadData={nodesQuery.data !== undefined}
          onRetry={() => nodesQuery.refetch()}
          columnSettingIconOnly
          columnSettingPlacement="header"
          shellClassName="soha-management-table-shell"
          headerExtra={
            <ManagementTableToolbar>
              <ResourceStreamStatus
                status={nodeStream.status}
                lastEventAt={nodeStream.lastEventAt}
                localeCode={localeCode}
                refreshing={
                  nodesQuery.isFetching || (monitoring.canRead && monitoring.query.isFetching)
                }
                refreshFailed={
                  nodesQuery.isError || (monitoring.canRead && monitoring.query.isError)
                }
              />
              {densityButton}
              <ManagementRefreshButton
                aria-label={zh ? '刷新节点' : 'Refresh nodes'}
                loading={nodesQuery.isFetching}
                tooltip={zh ? '刷新' : 'Refresh'}
                onClick={() =>
                  void Promise.all([
                    nodesQuery.refetch(),
                    ...(monitoring.canRead ? [monitoring.query.refetch()] : []),
                  ])
                }
              />
            </ManagementTableToolbar>
          }
          columns={columns}
          dataSource={rows}
          rowKey="name"
          loading={nodesQuery.isLoading}
          localSorting
          tableSize={tableSize}
          tableLayout="fixed"
          scroll={{ x: zh ? 1860 : 1894 }}
        />
      )}
      {actions.dialogs}
    </div>
  )
}
