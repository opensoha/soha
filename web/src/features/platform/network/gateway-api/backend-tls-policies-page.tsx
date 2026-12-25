import { memo, useCallback, useMemo } from 'react'
import { ResourceNameLink } from '@/features/platform/shared/resource-table-cells'
import { ReadFeedback } from '@/components/request-feedback'
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { useResourceNamespaceParam } from '@/features/platform/shared/use-resource-namespaces'
import { toScopeKey } from '@/types'
import { formatAgeSeconds } from '@/utils/time'
import { useQuery } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { useNavigate } from 'react-router-dom'
import { NetworkResourceListPage } from '../shared/list-page'
import { buildGatewayAPIRoutePath } from '../shared/paths'
import { WorkloadRefresh, useWorkloadRefresh } from '../../workloads/shared/workload-refresh'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { readableQueryData } from '@/utils/query-feedback'
import { TableCellText } from '@/components/table-cell-content'
import { gatewayAPIQueries } from './queries'
import type { BackendTLSPolicy } from './types'
import './backend-tls.css'

const ReferenceSummary = memo(function ReferenceSummary({
  values,
}: {
  values?: readonly string[]
}) {
  if (!values?.length) return <span>—</span>
  return (
    <div className="soha-backend-tls-reference-summary">
      {values.slice(0, 2).map((value, index) => (
        <TableCellText key={`${value}/${index}`} value={value} />
      ))}
      {values.length > 2 && (
        <details>
          <summary>+{values.length - 2}</summary>
          {values.slice(2).map((value, index) => (
            <TableCellText key={`${value}/${index}`} value={value} />
          ))}
        </details>
      )}
    </div>
  )
})

export function NetworkBackendTLSPoliciesPage() {
  const { localeCode } = useI18n()
  const { clusterId } = usePlatformScopeStore()
  const namespace = useResourceNamespaceParam('network:backendtlspolicies')
  const navigate = useNavigate(),
    permissions = readableQueryData(usePermissionSnapshot())?.data
  const permitted = (action: string) =>
    hasPermission(permissions, `platform.network.backend-tls-policies.${action}`)
  const canRead = permitted('view'),
    refresh = useWorkloadRefresh()
  const options = gatewayAPIQueries.list<BackendTLSPolicy>(
    'backendtlspolicies',
    toScopeKey(clusterId, namespace),
  )
  const query = useQuery({
    ...options,
    enabled: Boolean(options.enabled) && canRead,
    refetchInterval: refresh.interval,
  })
  const path = useCallback(
    (record: BackendTLSPolicy, tab?: string) =>
      buildGatewayAPIRoutePath('backendtlspolicies', record.name, record.namespace, {
        clusterId: clusterId || '',
        tab,
      }),
    [clusterId],
  )
  const columns = useMemo<TableColumnsType<BackendTLSPolicy>>(
    () => [
      {
        title: localeCode === 'zh_CN' ? '名称' : 'Name',
        dataIndex: 'name',
        width: 260,
        render: (value: string, record) => (
          <ResourceNameLink name={value} to={path(record)} onNavigate={navigate} />
        ),
      },
      {
        title: localeCode === 'zh_CN' ? '命名空间' : 'Namespace',
        dataIndex: 'namespace',
        width: 160,
      },
      {
        title: localeCode === 'zh_CN' ? '应用目标' : 'Targets',
        dataIndex: 'targetRefs',
        width: 280,
        minWidth: 240,
        render: (value?: string[]) => <ReferenceSummary values={value} />,
      },
      {
        title: localeCode === 'zh_CN' ? '校验域名' : 'Hostname',
        dataIndex: 'hostname',
        width: 240,
        minWidth: 180,
        render: (value?: string) => <TableCellText value={value} />,
      },
      {
        title: localeCode === 'zh_CN' ? 'CA 来源' : 'CA source',
        dataIndex: 'caCertificateRefs',
        width: 280,
        minWidth: 240,
        render: (value: string[] | undefined, record) =>
          record.wellKnownCACertificates || <ReferenceSummary values={value} />,
      },
      {
        title: localeCode === 'zh_CN' ? '时长' : 'Age',
        dataIndex: 'ageSeconds',
        width: 104,
        render: (value: number) => formatAgeSeconds(value),
      },
    ],
    [localeCode, navigate, path],
  )
  const searchValues = useCallback(
    (record: BackendTLSPolicy) => [
      record.name,
      record.namespace,
      record.hostname,
      record.wellKnownCACertificates,
      ...(record.targetRefs ?? []),
      ...(record.caCertificateRefs ?? []),
    ],
    [],
  )
  const editRecord = useCallback(
    (record: BackendTLSPolicy) => navigate(path(record, 'yaml')),
    [navigate, path],
  )

  return (
    <>
      <ReadFeedback canRead={canRead} query={query} label="资源记录" />
      {canRead && (
        <NetworkResourceListPage
          buildAIPageContext={(items, searchKeyword) => ({
            sourceWorkbench: 'platform',
            sourceRoute: '/network/gateway-api/backendtlspolicies',
            sourceTitle: 'BackendTLSPolicies',
            entityKind: 'kubernetes.backendtlspolicy.list',
            entityName: 'BackendTLSPolicies',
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
              resourceLabel="BackendTLSPolicies"
              onRefresh={() => query.refetch()}
            />
          }
          emptyDescription={{
            zh_CN: '当前未读取到 BackendTLSPolicy',
            en_US: 'No BackendTLSPolicies returned',
          }}
          kind="backendtlspolicies"
          noMatchDescription={{ zh_CN: '没有匹配的资源', en_US: 'No matching resources' }}
          query={query}
          searchPlaceholder={{
            zh_CN: '搜索 BackendTLSPolicy / namespace / target / hostname',
            en_US: 'Search BackendTLSPolicy / namespace / target / hostname',
          }}
          searchValues={searchValues}
        />
      )}
    </>
  )
}
