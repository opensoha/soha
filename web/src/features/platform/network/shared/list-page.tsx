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
import { hasAllowedAction } from '@/features/auth'
import type { AIPageContext } from '@/features/copilot'
import { encodeAIContextForElement, useAIPageContext } from '@/features/copilot'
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
import { readableQueryData } from '@/utils/query-feedback'
import type { UseQueryResult } from '@tanstack/react-query'
import { useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { useCallback, useMemo } from 'react'
import '../styles.css'
import { networkMutations } from './mutations'
import { networkTargetFromRecord } from './scope'
import type { NetworkKind, NetworkResourceRecord } from './types'
import { AnimatedIcon } from '@/components/animated-icon'

const EMPTY_ITEMS: never[] = []
const TABLE_SCROLL = { x: 'max-content' } as const

const NETWORK_ENTITY_KINDS: Record<NetworkKind, string> = {
  services: 'Service',
  ingresses: 'Ingress',
  gatewayclasses: 'GatewayClass',
  gateways: 'Gateway',
  httproutes: 'HTTPRoute',
  backendtlspolicies: 'BackendTLSPolicy',
  grpcroutes: 'GRPCRoute',
  referencegrants: 'ReferenceGrant',
  endpointslices: 'EndpointSlice',
  ingressclasses: 'IngressClass',
  networkpolicies: 'NetworkPolicy',
}

function defaultRowKey(record: NetworkResourceRecord) {
  return `${record.namespace}/${record.name}`
}

export function NetworkResourceListPage<T extends NetworkResourceRecord>({
  buildAIPageContext,
  columns,
  deletable = true,
  emptyDescription,
  kind,
  noMatchDescription,
  onEdit,
  onRow,
  query,
  rowKey,
  searchPlaceholder,
  searchValues,
  refreshControl,
}: {
  buildAIPageContext: (items: T[], searchKeyword: string) => AIPageContext
  columns: TableColumnsType<T>
  deletable?: boolean
  emptyDescription: { en_US: string; zh_CN: string }
  kind: NetworkKind
  noMatchDescription: { en_US: string; zh_CN: string }
  onEdit?: (record: T) => void
  onRow?: (record: T) => Record<string, string>
  query: UseQueryResult<T[], Error>
  rowKey?: string | ((record: T) => string)
  searchPlaceholder: { en_US: string; zh_CN: string }
  searchValues: (record: T) => Array<string | undefined | null>
  refreshControl?: import('react').ReactNode
}) {
  const { localeCode } = useI18n()
  const { clusterId } = usePlatformScopeStore()
  const scopeMode = ['gatewayclasses', 'ingressclasses'].includes(kind) ? 'cluster' : 'namespace'
  const resourceNamespace = useResourceNamespaces(`network:${kind}`, {
    enabled: scopeMode === 'namespace',
  })
  const queryClient = useQueryClient()
  const search = useResourceSearch()
  const rawItems = readableQueryData(query) ?? EMPTY_ITEMS
  const filteredItems = useMemo(
    () => rawItems.filter((record) => matchesCompiledSearch(searchValues(record), search.compiled)),
    [rawItems, search.compiled, searchValues],
  )
  useAIPageContext(buildAIPageContext(rawItems, search.keyword))
  const removeMutation = usePlatformMutation(networkMutations.remove(kind, queryClient), {
    label: ['删除资源', 'Delete resource'],
    target: platformResourceTarget,
  })
  const platformWriteBlocked = removeMutation.blocked
  const effectiveEmpty = !clusterId
    ? localeCode === 'zh_CN'
      ? '请选择集群'
      : 'Select a cluster'
    : search.compiled.query && !search.compiled.invalid && rawItems.length > 0
      ? noMatchDescription[localeCode]
      : emptyDescription[localeCode]
  const rowProps = useCallback(
    (record: T) => {
      const provided = onRow?.(record) ?? {}
      return {
        ...provided,
        'data-ai-context':
          provided['data-ai-context'] ??
          encodeAIContextForElement({
            sourceWorkbench: 'platform',
            entityKind: NETWORK_ENTITY_KINDS[kind],
            entityName: record.name,
            clusterId: clusterId || undefined,
            namespace: record.namespace || undefined,
            service: kind === 'services' ? record.name : undefined,
          }),
      }
    },
    [clusterId, kind, onRow],
  )

  const {
    isPending: removePending,
    variables: removeVariables,
    reset: resetRemove,
    mutateAsync: removeAsync,
    feedback: removeFeedback,
  } = removeMutation
  const actions = useCallback<(record: T) => KubernetesResourceAction[]>(
    (record) => {
      const target = networkTargetFromRecord(clusterId, record)
      return [
        ...(onEdit && hasAllowedAction(record.allowedActions, 'update')
          ? [
              {
                key: 'edit',
                label: localeCode === 'zh_CN' ? '编辑' : 'Edit',
                icon: <AnimatedIcon name="pencil" />,
                disabled: platformWriteBlocked,
                run: () => onEdit(record),
              },
            ]
          : []),
        ...(deletable && hasAllowedAction(record.allowedActions, 'delete')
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
      deletable,
    ],
  )
  const resourceActions = useKubernetesResourceActions<T>({
    resourceKey: `network:${kind}`,
    resourceLabel: NETWORK_ENTITY_KINDS[kind],
    records: rawItems,
    getName: getResourceName,
    getKey: getNamespacedResourceKey,
    actions,
  })

  const effectiveColumns = useMemo(
    () => (resourceActions.hasActions ? [...columns, resourceActions.column] : columns),
    [columns, resourceActions.hasActions, resourceActions.column],
  )

  const empty = useMemo(
    () => (
      <ManagementState
        bordered={false}
        compact
        description={effectiveEmpty}
        kind={!clusterId ? 'select-scope' : 'empty'}
      />
    ),
    [clusterId, effectiveEmpty],
  )

  return (
    <ResourceNamespaceProvider value={resourceNamespace.contextValue}>
      {resourceActions.confirmation}
      {!resourceActions.isConfirming && removeMutation.feedback}
      <ManagementDataPage
        tableNode={
          <KubernetesResourceTable
            resourceKey={`network:${kind}`}
            resourceLabel={NETWORK_ENTITY_KINDS[kind]}
            allRows={rawItems}
            filterKey={search.filterKey}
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
                  placeholder={searchPlaceholder[localeCode]}
                />
              </>
            }
            scopeMode={scopeMode}
            error={query.isEnabled === false ? null : query.error}
            hasReadData={query.data !== undefined}
            onRetry={query.isEnabled === false ? undefined : () => query.refetch()}
            className={'soha-platform-table'}
            columnSettingIconOnly={true}
            columnSettingPlacement={'header'}
            columns={effectiveColumns}
            dataSource={clusterId ? filteredItems : EMPTY_ITEMS}
            rowKey={rowKey ?? defaultRowKey}
            onRow={rowProps}
            loading={query.isLoading}
            localSorting={true}
            tableSize="small"
            scroll={TABLE_SCROLL}
            headerExtra={
              <ManagementTableToolbar>
                {refreshControl ?? (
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
            empty={empty}
          />
        }
      />
    </ResourceNamespaceProvider>
  )
}
