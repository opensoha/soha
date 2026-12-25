import { useKubernetesResourceActions } from '@/features/platform/shared/use-kubernetes-resource-actions'
import { KubernetesResourceTable } from '@/features/platform/shared/kubernetes-resource-table'
import { ManagementState, ManagementTableToolbar } from '@/components/management-list'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import '@/features/platform/extensions/styles.css'
import {
  WorkloadRefresh,
  useWorkloadRefresh,
} from '@/features/platform/workloads/shared/workload-refresh'
import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { useQuery } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { Button, Space, Tag, Typography } from 'antd'
import { useCallback, useMemo, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { ResourceSearchInput } from '@/features/platform/shared/resource-search-input'
import {
  compileResourceSearch,
  matchesCompiledSearch,
} from '@/features/platform/shared/resource-search'
import { DeleteCRDDefinitionModal } from './delete-definition-modal'
import { buildCRDApiGroupDetailPath } from './paths'
import { crdQueries } from './queries'
import type { CRDApiGroupSummary } from './types'
import { groupCRDsByApi } from './utils'
import { useCRDClusterScope } from './use-cluster-scope'
import { AnimatedIcon } from '@/components/animated-icon'
const { Text } = Typography

const groupKey = (record: CRDApiGroupSummary) => record.group

export function CRDPage() {
  const { t, localeCode } = useI18n()
  const navigate = useNavigate()
  const permissionSnapshot = usePermissionSnapshot().data?.data
  const canDelete = hasPermission(permissionSnapshot, 'platform.extensions.crds.delete')
  const [deleteTarget, setDeleteTarget] = useState<{ clusterId: string; group: string } | null>(
    null,
  )
  const [params, setParams] = useSearchParams()
  const { clusterId, scopeReady } = useCRDClusterScope(params, setParams)
  const searchKeyword = params.get('q') ?? ''
  const setSearchKeyword = (keyword: string) =>
    setParams(
      (current) => {
        const next = new URLSearchParams(current)
        if (keyword) next.set('q', keyword)
        else next.delete('q')
        next.delete('page')
        next.delete('pageSize')
        return next
      },
      { replace: true },
    )
  const [regexMode, setRegexMode] = useState(false)
  const compiledSearch = useMemo(
    () => compileResourceSearch(searchKeyword, regexMode),
    [searchKeyword, regexMode],
  )
  const catalogRefresh = useWorkloadRefresh()
  const catalogQuery = useQuery({
    ...crdQueries.catalog(clusterId),
    enabled: Boolean(clusterId) && scopeReady,
    refetchInterval: (query) => {
      const interval = catalogRefresh.interval(query)
      if (interval === false) return false
      return query.state.data?.some((item) => item.deletingAt) ? 3000 : interval
    },
    refetchIntervalInBackground: false,
  })
  const visibleCatalogQueryData = readableQueryData(catalogQuery)
  const apiGroups = useMemo(
    () => groupCRDsByApi(visibleCatalogQueryData ?? []),
    [visibleCatalogQueryData],
  )
  const filteredApiGroups = useMemo(
    () =>
      apiGroups.filter((item) =>
        matchesCompiledSearch(
          [item.group, ...item.crdNames, ...item.kindNames, ...item.versions],
          compiledSearch,
        ),
      ),
    [apiGroups, compiledSearch],
  )
  const groupPath = useCallback(
    (group: string) =>
      `${buildCRDApiGroupDetailPath(group)}?${new URLSearchParams({ ...(clusterId ? { clusterId } : {}), ...(searchKeyword ? { q: searchKeyword } : {}) })}`,
    [clusterId, searchKeyword],
  )
  const openGroup = useCallback(
    (group: string) => navigate(groupPath(group)),
    [navigate, groupPath],
  )

  const groupActions = useCallback(
    (record: CRDApiGroupSummary) => {
      const hasDeletableDefinition = record.crds.some(
        (item) => item.uid && !item.deletingAt && item.allowedActions?.includes('delete'),
      )
      return canDelete
        ? [
            {
              key: 'delete-definition',
              label: localeCode === 'zh_CN' ? '删除 CRD 定义' : 'Delete CRD definition',
              icon: <AnimatedIcon name="trash-2" />,
              danger: true,
              disabled: !clusterId || !hasDeletableDefinition,
              reason: hasDeletableDefinition
                ? ''
                : localeCode === 'zh_CN'
                  ? '需要删除授权和包含 UID 的最新目录；Agent 需启用 platform.crds.delete'
                  : 'Requires deletion access and a current catalog with UIDs; enable platform.crds.delete on the agent',
              run: () => {
                if (clusterId) setDeleteTarget({ clusterId, group: record.group })
              },
            },
          ]
        : []
    },
    [canDelete, clusterId, localeCode],
  )
  const resourceActions = useKubernetesResourceActions<CRDApiGroupSummary>({
    resourceKey: 'crds',
    resourceLabel: 'API Group',
    records: apiGroups,
    scopeKey: clusterId ?? '',
    getName: groupKey,
    getKey: groupKey,
    actions: groupActions,
  })

  const columns = useMemo<TableColumnsType<CRDApiGroupSummary>>(
    () => [
      {
        title: t('page.extensions.crd.apiGroupColumn', 'API Group'),
        dataIndex: 'group',
        width: 220,
        render: (_value, record) => (
          <Button
            type="link"
            className="soha-crd-group-link"
            onClick={(event) => {
              event.stopPropagation()
              openGroup(record.group)
            }}
          >
            <span className="soha-crd-group-card">
              <code className="soha-crd-group-card__value" title={record.group}>
                {record.group}
              </code>
            </span>
          </Button>
        ),
      },
      {
        title: t('page.extensions.crd.crdNameColumn', 'CRD Names'),
        key: 'crdNames',
        width: 360,
        render: (_value, record) => (
          <div className="soha-crd-name-chip-list">
            {record.crdNames.slice(0, 2).map((value) => (
              <code key={value} className="soha-crd-name-chip">
                {value}
              </code>
            ))}
            {record.crdNames.length > 2 ? (
              <code className="soha-crd-name-chip is-summary">
                {`+${record.crdNames.length - 2} ${localeCode === 'zh_CN' ? '个 CRD' : 'more CRDs'}`}
              </code>
            ) : null}
          </div>
        ),
      },
      {
        title: t('page.extensions.crd.kindCountColumn', 'Kind Count'),
        key: 'kindCount',
        width: 120,
        minWidth: 100,
        render: (_value, record) => (
          <Text>{localeCode === 'zh_CN' ? `${record.crdCount} 个` : record.crdCount}</Text>
        ),
      },
      {
        title: t('page.extensions.crd.kindPreviewColumn', 'Served kinds'),
        key: 'kinds',
        width: 360,
        render: (_value, record) => (
          <Space size={[4, 4]} wrap>
            {record.kindNames.slice(0, 6).map((value) => (
              <Tag key={value}>{value}</Tag>
            ))}
            {record.kindNames.length > 6 ? <Tag>{`+${record.kindNames.length - 6}`}</Tag> : null}
          </Space>
        ),
      },
      {
        title: t('page.extensions.crd.versionsColumn', 'Versions'),
        key: 'versions',
        width: 240,
        render: (_value, record) => record.versions.map((value) => <Tag key={value}>{value}</Tag>),
      },
      {
        title: t('page.extensions.crd.scopeColumn', 'Scope mix'),
        key: 'scope',
        width: 220,
        minWidth: 120,
        render: (_value, record) => (
          <Space size={[4, 4]} wrap>
            {record.namespacedCount ? (
              <Tag color="gold">Namespaced {record.namespacedCount}</Tag>
            ) : null}
            {record.clusterCount ? <Tag color="blue">Cluster {record.clusterCount}</Tag> : null}
          </Space>
        ),
      },
    ],
    [t, localeCode, openGroup],
  )

  const displayedColumns = useMemo(
    () => (resourceActions.hasActions ? [...columns, resourceActions.column] : columns),
    [columns, resourceActions.hasActions, resourceActions.column],
  )
  const onRow = useCallback(
    (record: CRDApiGroupSummary) => ({
      onClick: () => openGroup(record.group),
      style: { cursor: 'pointer' },
    }),
    [openGroup],
  )
  const empty = useMemo(
    () => (
      <ManagementState
        bordered={false}
        compact
        kind={!clusterId ? 'select-scope' : catalogQuery.isError ? 'error' : 'empty'}
        title={
          !clusterId
            ? t('platformScope.clusterPlaceholder', 'Select cluster')
            : catalogQuery.isError
              ? localeCode === 'zh_CN'
                ? 'CRD 目录加载失败'
                : 'Failed to load the CRD catalog'
              : t('page.extensions.crd.empty', 'No CRDs in the current cluster.')
        }
      />
    ),
    [clusterId, catalogQuery.isError, localeCode, t],
  )

  return (
    <div className="soha-page">
      <KubernetesResourceTable
        resourceKey={'crds'}
        resourceLabel={'API Groups'}
        allRows={apiGroups}
        filterKey={JSON.stringify([compiledSearch.query, compiledSearch.regexMode])}
        scopeMode={'cluster'}
        toolbarLeading={
          <ResourceSearchInput
            value={searchKeyword}
            onChange={setSearchKeyword}
            regexMode={regexMode}
            onRegexModeChange={setRegexMode}
            invalid={compiledSearch.invalid}
            invalidMessage={compiledSearch.error}
            placeholder={
              localeCode === 'zh_CN'
                ? '搜索 API Group / CRD / Kind / Version'
                : 'Search API group / CRD / kind / version'
            }
          />
        }
        error={catalogQuery.isEnabled === false ? null : catalogQuery.error}
        hasReadData={catalogQuery.data !== undefined}
        onRetry={catalogQuery.isEnabled === false ? undefined : () => catalogQuery.refetch()}
        className="soha-platform-table"
        columnSettingIconOnly
        columnSettingPlacement="header"
        shellClassName="soha-management-table-shell"
        columns={displayedColumns}
        dataSource={clusterId ? filteredApiGroups : []}
        rowKey="group"
        loading={catalogQuery.isLoading}
        localSorting
        tableSize="small"
        scroll={{ x: 'max-content' }}
        onRow={onRow}
        headerExtra={
          <ManagementTableToolbar>
            <WorkloadRefresh
              compact
              settings={catalogRefresh}
              queries={[catalogQuery]}
              resourceLabel="CRD"
              disabled={!clusterId}
              label={t('common.refresh', 'Refresh')}
              onRefresh={() => clusterId && void catalogQuery.refetch()}
            />
          </ManagementTableToolbar>
        }
        empty={empty}
      />
      {deleteTarget && deleteTarget.clusterId === clusterId ? (
        <DeleteCRDDefinitionModal
          key={`${deleteTarget.clusterId}/${deleteTarget.group}`}
          clusterId={deleteTarget.clusterId}
          definitions={apiGroups.find((item) => item.group === deleteTarget.group)?.crds ?? []}
          onClose={() => setDeleteTarget(null)}
        />
      ) : null}
    </div>
  )
}
