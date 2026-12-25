import { useCallback, useMemo } from 'react'
import { ResourceNameLink } from '@/features/platform/shared/resource-table-cells'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { WorkloadRefresh, useWorkloadRefresh } from '../../workloads/shared/workload-refresh'
import { PolicyTypes } from './networkpolicy-panels'
import { ReadFeedback } from '@/components/request-feedback'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { useResourceNamespaceParam } from '@/features/platform/shared/use-resource-namespaces'
import { toScopeKey } from '@/types'
import { formatAgeSeconds } from '@/utils/time'
import { useQuery } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { useNavigate } from 'react-router-dom'
import { NetworkResourceListPage } from '../shared/list-page'
import { networkCoreQueries } from './queries'
import type { NetworkPolicy } from './types'

export function NetworkPoliciesPage() {
  const navigate = useNavigate()
  const { localeCode } = useI18n(),
    zh = localeCode === 'zh_CN'
  const permissions = readableQueryData(usePermissionSnapshot())?.data
  const permitted = (action: string) =>
    hasPermission(permissions, `platform.network.network-policies.${action}`)
  const canRead = permitted('view'),
    refresh = useWorkloadRefresh()
  const { clusterId } = usePlatformScopeStore()
  const namespace = useResourceNamespaceParam('network:networkpolicies')
  const options = networkCoreQueries.list<NetworkPolicy>(
    'networkpolicies',
    toScopeKey(clusterId, namespace),
  )
  const query = useQuery({
    ...options,
    enabled: Boolean(options.enabled) && canRead,
    refetchInterval: refresh.interval,
  })
  const path = useCallback(
    (record: NetworkPolicy, tab?: string) => {
      const params = new URLSearchParams({
        clusterId: clusterId || '',
        namespace: record.namespace,
      })
      if (tab) params.set('tab', tab)
      return `/network/networkpolicies/${encodeURIComponent(record.name)}?${params}`
    },
    [clusterId],
  )
  const columns = useMemo<TableColumnsType<NetworkPolicy>>(
    () => [
      {
        title: zh ? '名称' : 'Name',
        dataIndex: 'name',
        ellipsis: { showTitle: false },
        width: 280,
        render: (value: string, record) => (
          <ResourceNameLink name={value} to={path(record)} onNavigate={navigate} />
        ),
      },
      { title: zh ? '命名空间' : 'Namespace', dataIndex: 'namespace', width: 160 },
      {
        title: zh ? '隔离方向' : 'Policy types',
        dataIndex: 'policyTypes',
        width: 200,
        minWidth: 160,
        render: (value?: string[]) => <PolicyTypes types={value} />,
      },
      { title: zh ? 'Ingress 规则' : 'Ingress rules', dataIndex: 'ingressRules', width: 130 },
      { title: zh ? 'Egress 规则' : 'Egress rules', dataIndex: 'egressRules', width: 130 },
      {
        title: zh ? '时长' : 'Age',
        dataIndex: 'ageSeconds',
        width: 104,
        render: (value: number) => formatAgeSeconds(value),
      },
    ],
    [zh, navigate, path],
  )
  const searchValues = useCallback(
    (record: NetworkPolicy) => [record.name, record.namespace, ...(record.policyTypes ?? [])],
    [],
  )
  const editRecord = useCallback(
    (record: NetworkPolicy) => navigate(path(record, 'yaml')),
    [navigate, path],
  )

  return (
    <>
      <ReadFeedback canRead={canRead} query={query} label="资源记录" />
      {canRead && (
        <NetworkResourceListPage
          buildAIPageContext={(items, searchKeyword) => ({
            sourceWorkbench: 'platform',
            sourceRoute: '/network/networkpolicies',
            sourceTitle: 'NetworkPolicies',
            entityKind: 'kubernetes.networkpolicy.list',
            entityName: 'NetworkPolicies',
            clusterId: clusterId ?? undefined,
            namespace: namespace ?? undefined,
            visibleFilters: { searchKeyword },
            pinnedData: { total: items.length },
          })}
          columns={columns}
          deletable={permitted('delete')}
          onEdit={permitted('update') ? editRecord : undefined}
          refreshControl={
            <WorkloadRefresh
              compact
              disabled={!clusterId}
              settings={refresh}
              queries={[query]}
              resourceLabel="NetworkPolicies"
              onRefresh={() => query.refetch()}
            />
          }
          emptyDescription={{
            zh_CN: '当前范围没有 NetworkPolicy',
            en_US: 'No NetworkPolicies in the current scope',
          }}
          kind="networkpolicies"
          noMatchDescription={{ zh_CN: '没有匹配的资源', en_US: 'No matching resources' }}
          query={query}
          searchPlaceholder={{
            zh_CN: '搜索 NetworkPolicy / namespace / direction',
            en_US: 'Search NetworkPolicy / namespace / direction',
          }}
          searchValues={searchValues}
        />
      )}
    </>
  )
}
