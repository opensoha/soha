import {
  getResourceName,
  getNamespacedResourceKey,
  kubernetesDeleteConfirmation,
  type KubernetesResourceAction,
  useKubernetesResourceActions,
} from '@/features/platform/shared/use-kubernetes-resource-actions'
import { KubernetesResourceTable } from '@/features/platform/shared/kubernetes-resource-table'
import { ManagementDataPage } from '@/components/management-data-page'
import {
  ManagementRefreshButton,
  ManagementState,
  ManagementTableToolbar,
} from '@/components/management-list'
import { ResourceNameLink } from '@/features/platform/shared/resource-table-cells'
import { hasAllowedAction, hasPermission, usePermissionSnapshot } from '@/features/auth'
import { WorkloadRefresh, useWorkloadRefresh } from '../../workloads/shared/workload-refresh'
import { encodeAIContextForElement, useAIPageContext } from '@/features/copilot'
import {
  platformResourceTarget,
  usePlatformMutation,
} from '@/features/platform/shared/use-platform-mutation'
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { toScopeKey } from '@/types'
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
import { readableQueryData } from '@/utils/query-feedback'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { memo, useCallback, useMemo } from 'react'
import { useNavigate } from 'react-router-dom'
import '../styles.css'
import { configurationMutations } from './mutations'
import { configurationQueries } from './queries'
import { configurationTargetFromRecord } from './scope'
import type {
  ConfigurationKind,
  ConfigurationResourceRecord,
  ConfigurationScopeMode,
} from './types'
import { AnimatedIcon } from '@/components/animated-icon'

const EMPTY_ITEMS: never[] = []
const TABLE_SCROLL = { x: 'max-content' } as const

const CONFIGURATION_ENTITY_KINDS: Record<ConfigurationKind, string> = {
  configmaps: 'ConfigMap',
  secrets: 'Secret',
  resourcequotas: 'ResourceQuota',
  limitranges: 'LimitRange',
  hpas: 'HorizontalPodAutoscaler',
  poddisruptionbudgets: 'PodDisruptionBudget',
  priorityclasses: 'PriorityClass',
  runtimeclasses: 'RuntimeClass',
  leases: 'Lease',
  mutatingwebhookconfigurations: 'MutatingWebhookConfiguration',
  validatingwebhookconfigurations: 'ValidatingWebhookConfiguration',
}

export const ConfigurationNameLink = memo(function ConfigurationNameLink({
  kind,
  name,
  namespace,
  includeCluster = false,
}: {
  includeCluster?: boolean
  kind: ConfigurationKind
  name: string
  namespace?: string
}) {
  const navigate = useNavigate()
  const { clusterId } = usePlatformScopeStore()
  const params = new URLSearchParams()
  if (namespace) params.set('namespace', namespace)
  if (includeCluster && clusterId) params.set('clusterId', clusterId)
  const query = params.size ? `?${params}` : ''
  return (
    <ResourceNameLink
      name={name}
      to={`/configuration/${kind}/${encodeURIComponent(name)}${query}`}
      onNavigate={navigate}
    />
  )
})

export function ConfigurationResourceListPage<T extends ConfigurationResourceRecord>({
  columns,
  emptyDescription,
  kind,
  label,
  onEdit,
  scopeMode = 'namespace',
  permissionKey,
  autoRefresh = false,
}: {
  columns: TableColumnsType<T>
  emptyDescription: { en_US: string; zh_CN: string }
  kind: ConfigurationKind
  label: string
  onEdit?: (record: T) => void
  scopeMode?: ConfigurationScopeMode
  permissionKey?: string
  autoRefresh?: boolean
}) {
  const { localeCode } = useI18n()
  const { clusterId } = usePlatformScopeStore()
  const resourceNamespace = useResourceNamespaces(`configuration:${kind}`, {
    enabled: scopeMode === 'namespace',
  })
  const activeNamespacesKey = scopeMode === 'namespace' ? resourceNamespace.namespacesParam : null
  const queryClient = useQueryClient()
  const search = useResourceSearch()
  const scope = toScopeKey(clusterId, activeNamespacesKey)
  const refresh = useWorkloadRefresh()
  const permissions = readableQueryData(usePermissionSnapshot())?.data
  const canRead = !permissionKey || hasPermission(permissions, `${permissionKey}.view`)
  const options = configurationQueries.list<T>(kind, scope)
  const query = useQuery({
    ...options,
    enabled: Boolean(options.enabled) && canRead,
    refetchInterval: autoRefresh ? refresh.interval : false,
  })
  const visibleQueryData = readableQueryData(query)
  const removeMutation = usePlatformMutation(configurationMutations.remove(kind, queryClient), {
    label: ['删除资源', 'Delete resource'],
    target: platformResourceTarget,
  })
  const platformWriteBlocked = removeMutation.blocked
  const rawItems = canRead ? (visibleQueryData ?? EMPTY_ITEMS) : EMPTY_ITEMS
  const filteredItems = useMemo(
    () =>
      rawItems.filter((item) =>
        matchesCompiledSearch([item.name, item.namespace ?? ''], search.compiled),
      ),
    [rawItems, search.compiled],
  )
  const effectiveEmptyDescription = !clusterId
    ? localeCode === 'zh_CN'
      ? '请选择集群'
      : 'Select a cluster'
    : !canRead
      ? localeCode === 'zh_CN'
        ? '没有权限查看配置资源'
        : 'Permission required to view resources'
      : search.compiled.query && !search.compiled.invalid && rawItems.length > 0
        ? localeCode === 'zh_CN'
          ? `没有匹配的 ${label}`
          : `No matching ${label}`
        : emptyDescription[localeCode]
  const entityKind = CONFIGURATION_ENTITY_KINDS[kind]
  useAIPageContext({
    sourceWorkbench: 'platform',
    sourceTitle: label,
    entityKind,
    clusterId: clusterId || undefined,
    namespace: activeNamespacesKey || undefined,
    visibleFilters: { keyword: search.keyword || undefined },
    pinnedData: { itemCount: rawItems.length },
  })
  const searchDimensions = scopeMode === 'namespace' ? '名称 / 命名空间' : '名称'
  const englishSearchDimensions = scopeMode === 'namespace' ? 'name / namespace' : 'name'

  const {
    isPending: removePending,
    variables: removeVariables,
    reset: resetRemove,
    mutateAsync: removeAsync,
    feedback: removeFeedback,
  } = removeMutation
  const actions = useCallback<(record: T) => KubernetesResourceAction[]>(
    (record) => {
      const target = configurationTargetFromRecord(clusterId, record)
      return [
        ...(onEdit &&
        (!permissionKey || hasPermission(permissions, `${permissionKey}.update`)) &&
        hasAllowedAction(record.allowedActions, 'update')
          ? [
              {
                key: 'edit',
                label: localeCode === 'zh_CN' ? '编辑' : 'Edit',
                icon: <AnimatedIcon name="file-pen" />,
                disabled: platformWriteBlocked,
                run: () => onEdit(record),
              },
            ]
          : []),
        ...((!permissionKey || hasPermission(permissions, `${permissionKey}.delete`)) &&
        hasAllowedAction(record.allowedActions, 'delete')
          ? [
              {
                key: 'delete',
                label: localeCode === 'zh_CN' ? '删除' : 'Delete',
                icon: <AnimatedIcon name="trash-2" />,
                danger: true,
                disabled: platformWriteBlocked,
                loading:
                  removePending &&
                  removeVariables?.scope.clusterId === clusterId &&
                  removeVariables?.name === target.name &&
                  removeVariables.scope.namespace === target.scope.namespace,
                confirm: kubernetesDeleteConfirmation(record, localeCode),
                prepare: () => resetRemove(),
                feedback: removeFeedback,
                run: () => removeAsync(target),
              },
            ]
          : []),
      ]
    },
    [
      clusterId,
      localeCode,
      onEdit,
      platformWriteBlocked,
      removePending,
      removeVariables,
      resetRemove,
      removeAsync,
      removeFeedback,
      permissionKey,
      permissions,
    ],
  )
  const resourceActions = useKubernetesResourceActions<T>({
    resourceKey: `configuration:${kind}`,
    scopeKey: JSON.stringify([clusterId, activeNamespacesKey, kind]),
    resourceLabel: entityKind,
    records: rawItems,
    getName: getResourceName,
    getKey: getNamespacedResourceKey,
    actions,
  })

  const effectiveColumns = useMemo(
    () => (resourceActions.hasActions ? [...columns, resourceActions.column] : columns),
    [columns, resourceActions.hasActions, resourceActions.column],
  )

  const rowProps = useCallback(
    (record: T) => ({
      'data-ai-context': encodeAIContextForElement({
        sourceWorkbench: 'platform',
        entityKind,
        entityName: record.name,
        clusterId: clusterId || undefined,
        namespace: record.namespace || undefined,
      }),
    }),
    [clusterId, entityKind],
  )

  const empty = useMemo(
    () => (
      <ManagementState
        bordered={false}
        compact
        description={effectiveEmptyDescription}
        kind={!clusterId ? 'select-scope' : 'empty'}
      />
    ),
    [clusterId, effectiveEmptyDescription],
  )

  return (
    <ResourceNamespaceProvider value={resourceNamespace.contextValue}>
      {resourceActions.confirmation}
      {!resourceActions.isConfirming && removeMutation.feedback}
      <ManagementDataPage
        tableNode={
          <KubernetesResourceTable
            resourceKey={`configuration:${kind}`}
            resourceLabel={label}
            allRows={rawItems}
            filterKey={search.filterKey}
            scopeMode={scopeMode}
            toolbarLeading={
              <>
                {scopeMode === 'namespace' ? (
                  <ResourceNamespaceSelect
                    bare
                    clusterId={clusterId}
                    selectedList={resourceNamespace.selectedList}
                    isAll={resourceNamespace.isAll}
                    namespaces={resourceNamespace.namespaces}
                    namespacesLoading={resourceNamespace.namespacesLoading}
                    onChange={resourceNamespace.setSelection}
                  />
                ) : null}
                <ResourceSearchInput
                  value={search.keyword}
                  onChange={search.setKeyword}
                  regexMode={search.regexMode}
                  onRegexModeChange={search.setRegexMode}
                  invalid={search.compiled.invalid}
                  invalidMessage={search.compiled.error}
                  placeholder={
                    localeCode === 'zh_CN'
                      ? `搜索 ${label} ${searchDimensions}`
                      : `Search ${label} ${englishSearchDimensions}`
                  }
                />
              </>
            }
            error={query.isEnabled === false ? null : query.error}
            hasReadData={query.data !== undefined}
            onRetry={query.isEnabled === false ? undefined : () => query.refetch()}
            className={'soha-platform-table'}
            columnSettingIconOnly={true}
            columnSettingPlacement={'header'}
            headerExtra={
              <ManagementTableToolbar>
                {autoRefresh ? (
                  <WorkloadRefresh
                    compact
                    disabled={!clusterId || !canRead}
                    settings={refresh}
                    queries={[query]}
                    resourceLabel={label}
                    onRefresh={() => query.refetch()}
                  />
                ) : (
                  <ManagementRefreshButton
                    aria-label={localeCode === 'zh_CN' ? '刷新' : 'Refresh'}
                    disabled={!clusterId}
                    loading={query.isFetching}
                    tooltip={localeCode === 'zh_CN' ? '刷新' : 'Refresh'}
                    onClick={() => {
                      if (clusterId) void query.refetch()
                    }}
                  />
                )}
              </ManagementTableToolbar>
            }
            columns={effectiveColumns}
            dataSource={clusterId ? filteredItems : EMPTY_ITEMS}
            rowKey={getNamespacedResourceKey}
            onRow={rowProps}
            loading={query.isLoading}
            localSorting={true}
            empty={empty}
            tableSize="small"
            scroll={TABLE_SCROLL}
          />
        }
      />
    </ResourceNamespaceProvider>
  )
}
