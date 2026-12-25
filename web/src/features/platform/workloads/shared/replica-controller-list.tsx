import { WorkloadRefresh, useWorkloadRefresh } from './workload-refresh'
import {
  useKubernetesResourceActions,
  kubernetesDeleteConfirmation,
  getResourceName,
  getNamespacedResourceKey,
} from '@/features/platform/shared/use-kubernetes-resource-actions'
import { KubernetesResourceTable } from '@/features/platform/shared/kubernetes-resource-table'
import { ManagementTableToolbar } from '@/components/management-list'
import { hasAllowedAction } from '@/features/auth'
import { useClusterCapability } from '@/features/platform/cluster-capabilities'
import {
  platformResourceTarget,
  usePlatformMutation,
} from '@/features/platform/shared/use-platform-mutation'
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { ResourceNamespaceSelect } from '@/features/platform/shared/resource-namespace-select'
import { ResourceSearchInput } from '@/features/platform/shared/resource-search-input'
import {
  matchesCompiledSearch,
  useResourceSearch,
} from '@/features/platform/shared/resource-search'
import {
  ResourceNamespaceProvider,
  useResourceNamespaces,
} from '@/features/platform/shared/use-resource-namespaces'
import { toScopeKey } from '@/types'
import { readableQueryData } from '@/utils/query-feedback'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { useCallback, useMemo } from 'react'
import {
  useWorkloadListAIContext,
  useWorkloadTableDensity,
  workloadRowAIContext,
  WorkloadTableEmpty,
} from './list-controls'
import { workloadMutations } from './mutations'
import { workloadQueries } from './queries'
import type { WorkloadKind } from './types'
import { AnimatedIcon } from '@/components/animated-icon'

export interface ReplicaControllerRecord {
  ageSeconds: number
  allowedActions?: string[]
  name: string
  namespace: string
}

export function ReplicaControllerListPage<T extends ReplicaControllerRecord>({
  columns,
  kind,
  label,
}: {
  columns: TableColumnsType<T>
  kind: Extract<WorkloadKind, 'replicasets' | 'replicationcontrollers'>
  label: string
}) {
  const { localeCode } = useI18n()
  const { clusterId } = usePlatformScopeStore()
  const resourceNamespace = useResourceNamespaces(`workloads:${kind}`)
  const scope = toScopeKey(clusterId, resourceNamespace.namespacesParam)
  const queryClient = useQueryClient()
  const listRefresh = useWorkloadRefresh()
  const listQuery = useQuery({
    ...workloadQueries.list<T>(kind, scope),
    refetchInterval: listRefresh.interval,
    refetchIntervalInBackground: false,
  })
  const visibleListQueryData = readableQueryData(listQuery)
  const removeMutation = usePlatformMutation(workloadMutations.remove(kind, queryClient), {
    label: ['删除资源', 'Delete resource'],
    target: platformResourceTarget,
  })
  const platformWriteBlocked = removeMutation.blocked
  const capability = useClusterCapability('workload.mutations', localeCode)
  const search = useResourceSearch()
  const { densityButton, tableSize } = useWorkloadTableDensity(localeCode)
  const records = visibleListQueryData ?? []
  const filteredRecords = useMemo(
    () =>
      records.filter((record) =>
        matchesCompiledSearch([record.name, record.namespace], search.compiled),
      ),
    [records, search.compiled],
  )
  useWorkloadListAIContext({
    clusterId,
    itemCount: records.length,
    kind,
    label,
    namespace: resourceNamespace.namespacesParam,
    searchKeyword: search.keyword,
  })
  const {
    feedback: removeMutationFeedback,
    isPending: removeMutationIsPending,
    mutateAsync: removeMutationMutateAsync,
    reset: removeMutationReset,
    variables: removeMutationVariables,
  } = removeMutation
  const actions = useCallback(
    (record: T) =>
      hasAllowedAction(record.allowedActions, 'delete')
        ? [
            {
              key: 'delete',
              label: localeCode === 'zh_CN' ? '删除' : 'Delete',
              icon: <AnimatedIcon name="trash-2" />,
              danger: true,
              disabled: platformWriteBlocked || capability.disabled,
              reason: capability.reason,
              loading:
                removeMutationIsPending &&
                removeMutationVariables?.scope.clusterId === clusterId &&
                removeMutationVariables?.name === record.name &&
                removeMutationVariables.scope.namespace === record.namespace,
              prepare: () => removeMutationReset(),
              feedback: removeMutationFeedback,
              confirm: kubernetesDeleteConfirmation(record, localeCode),
              run: () =>
                removeMutationMutateAsync({
                  name: record.name,
                  scope: toScopeKey(clusterId, record.namespace),
                }),
            },
          ]
        : [],
    [
      removeMutationFeedback,
      removeMutationIsPending,
      removeMutationMutateAsync,
      removeMutationReset,
      removeMutationVariables,
      clusterId,
      localeCode,
      platformWriteBlocked,
      capability.disabled,
      capability.reason,
    ],
  )
  const resourceActions = useKubernetesResourceActions({
    resourceKey: kind,
    resourceLabel: label,
    records,
    getName: getResourceName,
    getKey: getNamespacedResourceKey,
    actions,
  })

  const rowProps = useCallback(
    (record: T) => workloadRowAIContext(kind, record, clusterId),
    [clusterId, kind],
  )
  const tableEmpty = useMemo(
    () => (
      <WorkloadTableEmpty
        clusterId={clusterId}
        filteredCount={filteredRecords.length}
        localeCode={localeCode}
        resourceLabel={label}
        totalCount={records.length}
      />
    ),
    [clusterId, filteredRecords.length, localeCode, records.length, label],
  )

  const visibleColumns = useMemo(
    () => (resourceActions.hasActions ? [...columns, resourceActions.column] : columns),
    [columns, resourceActions.column, resourceActions.hasActions],
  )

  return (
    <ResourceNamespaceProvider value={resourceNamespace.contextValue}>
      <div className="soha-page">
        {resourceActions.isConfirming ? null : removeMutation.feedback}
        {resourceActions.confirmation}

        <KubernetesResourceTable
          resourceKey={kind}
          resourceLabel={label}
          allRows={records}
          filterKey={search.filterKey}
          toolbarLeading={
            <>
              <ResourceNamespaceSelect
                bare
                clusterId={clusterId}
                selectedList={resourceNamespace.selectedList}
                isAll={resourceNamespace.isAll}
                namespaces={resourceNamespace.namespaces}
                namespacesLoading={resourceNamespace.namespacesLoading}
                onChange={resourceNamespace.setSelection}
              />
              <ResourceSearchInput
                value={search.keyword}
                onChange={search.setKeyword}
                regexMode={search.regexMode}
                onRegexModeChange={search.setRegexMode}
                invalid={search.compiled.invalid}
                invalidMessage={search.compiled.error}
                placeholder={
                  localeCode === 'zh_CN'
                    ? `搜索 ${label} / Namespace`
                    : `Search ${label} / namespace`
                }
              />
            </>
          }
          error={listQuery.isEnabled === false ? null : listQuery.error}
          hasReadData={listQuery.data !== undefined}
          onRetry={listQuery.isEnabled === false ? undefined : () => listQuery.refetch()}
          className="soha-workload-replica-table soha-platform-table"
          columnSettingIconOnly
          columnSettingPlacement="header"
          shellClassName="soha-management-table-shell"
          columns={visibleColumns}
          dataSource={clusterId ? filteredRecords : []}
          rowKey={getNamespacedResourceKey}
          onRow={rowProps}
          loading={listQuery.isLoading}
          localSorting
          empty={tableEmpty}
          tableSize={tableSize}
          scroll={{ x: 'max-content' }}
          headerExtra={
            <ManagementTableToolbar>
              {densityButton}
              <WorkloadRefresh
                compact
                settings={listRefresh}
                queries={[listQuery]}
                resourceLabel={label}
                disabled={!clusterId}
                label={localeCode === 'zh_CN' ? '刷新' : 'Refresh'}
                onRefresh={() => listQuery.refetch()}
              />
            </ManagementTableToolbar>
          }
        />
      </div>
    </ResourceNamespaceProvider>
  )
}
