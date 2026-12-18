import { ResourceNameLink } from '@/features/platform/shared/resource-table-cells'
import { WorkloadRefresh, useWorkloadRefresh } from '../shared/workload-refresh'
import {
  useKubernetesResourceActions,
  kubernetesDeleteConfirmation,
  getResourceName,
  getNamespacedResourceKey,
} from '@/features/platform/shared/use-kubernetes-resource-actions'
import { KubernetesResourceTable } from '@/features/platform/shared/kubernetes-resource-table'
import { ManagementTableToolbar } from '@/components/management-list'
import { TableCellText } from '@/components/table-cell-content'
import { hasAllowedAction } from '@/features/auth'
import { useClusterCapability } from '@/features/platform/cluster-capabilities'
import {
  platformResourceTarget,
  usePlatformMutation,
} from '@/features/platform/shared/use-platform-mutation'
import { buildWorkloadDetailPath } from '@/features/platform/workloads-model'
import {
  useWorkloadListAIContext,
  useWorkloadTableDensity,
  workloadRowAIContext,
  WorkloadTableEmpty,
} from '@/features/platform/workloads/shared/list-controls'
import { WorkloadQuickEditModal } from '@/features/platform/workloads/shared/workload-quick-edit-modal'
import '@/features/platform/workloads/styles.css'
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
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { toScopeKey } from '@/types'
import { readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatAgeSeconds } from '@/utils/time'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { InputNumber, Modal, Typography } from 'antd'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { statefulSetMutations } from './mutations'
import { statefulSetQueries } from './queries'
import type { ScaleStatefulSetVariables, StatefulSet, StatefulSetTarget } from './types'
import { AnimatedIcon } from '@/components/animated-icon'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'

const { Text } = Typography
function isTargetMutationPending<T extends StatefulSetTarget>(
  mutation: { isPending: boolean; variables?: T },
  name: string,
  namespace: string,
  clusterId: string | null,
) {
  return (
    mutation.isPending &&
    mutation.variables?.scope.clusterId === clusterId &&
    mutation.variables?.name === name &&
    mutation.variables.scope.namespace === namespace
  )
}

export function WorkloadsStatefulSetsPage() {
  const { t, localeCode } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { clusterId } = usePlatformScopeStore()
  const resourceNamespace = useResourceNamespaces('workloads:statefulsets')
  const namespace = resourceNamespace.namespacesParam
  const listScope = toScopeKey(clusterId, namespace)
  const listRefresh = useWorkloadRefresh()
  const statefulSetsQuery = useQuery({
    ...statefulSetQueries.list(listScope),
    refetchInterval: listRefresh.interval,
    refetchIntervalInBackground: false,
  })
  const visibleStatefulSetsQueryData = readableQueryData(statefulSetsQuery)
  const restartMutation = usePlatformMutation(statefulSetMutations.restart(queryClient), {
    label: ['重启工作负载', 'Restart workload'],
    target: platformResourceTarget,
  })
  const scaleMutation = usePlatformMutation(statefulSetMutations.scale(queryClient), {
    label: ['调整副本数', 'Scale workload'],
    target: platformResourceTarget,
  })
  const deleteMutation = usePlatformMutation(statefulSetMutations.remove(queryClient), {
    label: ['删除资源', 'Delete resource'],
    target: platformResourceTarget,
  })
  const platformWriteBlocked =
    restartMutation.blocked || scaleMutation.blocked || deleteMutation.blocked
  const [scaleTarget, setScaleTarget] = useState<ScaleStatefulSetVariables | null>(null)
  const [editTarget, setEditTarget] = useState<StatefulSet | null>(null)
  const search = useResourceSearch()
  const { densityButton, tableSize } = useWorkloadTableDensity(localeCode)
  const workloadMutationCapability = useClusterCapability('workload.mutations', localeCode)
  const yamlApplyCapability = useClusterCapability('resource.yaml.apply', localeCode)

  const statefulSets = visibleStatefulSetsQueryData ?? []
  const filteredStatefulSets = useMemo(
    () =>
      statefulSets.filter((item) =>
        matchesCompiledSearch([item.name, item.namespace, item.serviceName], search.compiled),
      ),
    [search.compiled, statefulSets],
  )

  useWorkloadListAIContext({
    clusterId,
    itemCount: statefulSets.length,
    kind: 'statefulsets',
    label: 'StatefulSets',
    namespace,
    searchKeyword: search.keyword,
  })

  useEffect(() => {
    setEditTarget(null)
    setScaleTarget(null)
  }, [clusterId, namespace])
  const {
    feedback: deleteMutationFeedback,
    mutateAsync: deleteMutationMutateAsync,
    reset: deleteMutationReset,
    isPending: deleteMutationIsPending,
    variables: deleteMutationVariables,
  } = deleteMutation
  const {
    mutateAsync: restartMutationMutateAsync,
    isPending: restartMutationIsPending,
    variables: restartMutationVariables,
  } = restartMutation
  const actions = useCallback(
    (record: StatefulSet) => {
      const target = { name: record.name, scope: toScopeKey(clusterId, record.namespace) }
      return [
        ...(hasAllowedAction(record.allowedActions, 'update')
          ? [
              {
                key: 'update',
                label: localeCode === 'zh_CN' ? '编辑' : 'Edit',
                icon: <AnimatedIcon name="file-pen" />,
                disabled: platformWriteBlocked || yamlApplyCapability.disabled,
                reason: yamlApplyCapability.reason,
                run: () => setEditTarget(record),
              },
            ]
          : []),
        ...(hasAllowedAction(record.allowedActions, 'restart')
          ? [
              {
                key: 'restart',
                label: localeCode === 'zh_CN' ? '重启' : 'Restart',
                icon: <AnimatedIcon name="refresh-cw" />,
                disabled: platformWriteBlocked || workloadMutationCapability.disabled,
                reason: workloadMutationCapability.reason,
                loading: isTargetMutationPending(
                  { isPending: restartMutationIsPending, variables: restartMutationVariables },
                  record.name,
                  record.namespace,
                  clusterId,
                ),
                run: () => restartMutationMutateAsync(target),
              },
            ]
          : []),
        ...(hasAllowedAction(record.allowedActions, 'scale')
          ? [
              {
                key: 'scale',
                label: localeCode === 'zh_CN' ? '扩缩' : 'Scale',
                icon: <AnimatedIcon name="pencil" />,
                disabled: platformWriteBlocked || workloadMutationCapability.disabled,
                reason: workloadMutationCapability.reason,
                run: () => setScaleTarget({ ...target, replicas: record.desiredReplicas }),
              },
            ]
          : []),
        ...(hasAllowedAction(record.allowedActions, 'delete')
          ? [
              {
                key: 'delete',
                label: localeCode === 'zh_CN' ? '删除' : 'Delete',
                icon: <AnimatedIcon name="trash-2" />,
                danger: true,
                disabled: platformWriteBlocked || workloadMutationCapability.disabled,
                reason: workloadMutationCapability.reason,
                loading: isTargetMutationPending(
                  { isPending: deleteMutationIsPending, variables: deleteMutationVariables },
                  record.name,
                  record.namespace,
                  clusterId,
                ),
                prepare: () => deleteMutationReset(),
                feedback: deleteMutationFeedback,
                confirm: kubernetesDeleteConfirmation(record, localeCode),
                run: () => deleteMutationMutateAsync(target),
              },
            ]
          : []),
      ]
    },
    [
      deleteMutationFeedback,
      deleteMutationMutateAsync,
      deleteMutationReset,
      restartMutationMutateAsync,
      restartMutationIsPending,
      restartMutationVariables,
      deleteMutationIsPending,
      deleteMutationVariables,
      clusterId,
      localeCode,
      platformWriteBlocked,
      workloadMutationCapability.disabled,
      workloadMutationCapability.reason,
      yamlApplyCapability.disabled,
      yamlApplyCapability.reason,
    ],
  )
  const resourceActions = useKubernetesResourceActions({
    resourceKey: 'statefulsets',
    resourceLabel: 'StatefulSet',
    records: statefulSets,
    getName: getResourceName,
    getKey: getNamespacedResourceKey,
    actions,
  })

  const columns = useMemo<TableColumnsType<StatefulSet>>(
    () => [
      {
        title: localeCode === 'zh_CN' ? '名称' : 'Name',
        dataIndex: 'name',
        width: 260,
        ellipsis: { showTitle: false },
        render: (name: string, record) => (
          <ResourceNameLink
            name={name}
            to={buildWorkloadDetailPath('statefulsets', name, record.namespace, clusterId)}
            onNavigate={navigate}
          />
        ),
      },
      { title: t('common.namespace', 'Namespace'), dataIndex: 'namespace', width: 160 },
      {
        title: localeCode === 'zh_CN' ? '就绪' : 'Ready',
        dataIndex: 'readyReplicas',
        width: 96,
        render: (_value: number, record) => `${record.readyReplicas}/${record.desiredReplicas}`,
      },
      {
        title: 'Service',
        dataIndex: 'serviceName',
        width: 180,
        ellipsis: { showTitle: false },
        render: (value: string) => <TableCellText value={value} />,
      },
      {
        title: localeCode === 'zh_CN' ? '当前' : 'Current',
        dataIndex: 'currentReplicas',
        width: 96,
      },
      {
        ...tableColumnPresets.datetime,
        title: localeCode === 'zh_CN' ? '时长' : 'Age',
        dataIndex: 'ageSeconds',
        width: 104,
        render: (value: number) => formatAgeSeconds(value),
      },
      resourceActions.column,
    ],
    [localeCode, t, clusterId, navigate, resourceActions.column],
  )

  const rowProps = useCallback(
    (record: StatefulSet) => workloadRowAIContext('statefulsets', record, clusterId),
    [clusterId],
  )
  const tableEmpty = useMemo(
    () => (
      <WorkloadTableEmpty
        clusterId={clusterId}
        filteredCount={filteredStatefulSets.length}
        localeCode={localeCode}
        resourceLabel="StatefulSets"
        totalCount={statefulSets.length}
      />
    ),
    [clusterId, filteredStatefulSets.length, localeCode, statefulSets.length],
  )

  const visibleColumns = useMemo(
    () =>
      resourceActions.hasActions ? columns : columns.filter((column) => column.key !== 'actions'),
    [columns, resourceActions.hasActions],
  )

  return (
    <ResourceNamespaceProvider value={resourceNamespace.contextValue}>
      <div className="soha-page">
        {restartMutation.feedback}
        {scaleMutation.feedback}
        {resourceActions.isConfirming ? null : deleteMutation.feedback}

        {resourceActions.confirmation}
        <KubernetesResourceTable
          resourceKey={'statefulsets'}
          resourceLabel={'StatefulSets'}
          allRows={statefulSets}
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
                    ? '搜索 StatefulSet / Namespace / Service'
                    : 'Search stateful set / namespace / service'
                }
              />
            </>
          }
          error={statefulSetsQuery.isEnabled === false ? null : statefulSetsQuery.error}
          hasReadData={statefulSetsQuery.data !== undefined}
          onRetry={
            statefulSetsQuery.isEnabled === false ? undefined : () => statefulSetsQuery.refetch()
          }
          className="soha-statefulsets-table soha-platform-table"
          columnSettingIconOnly
          columnSettingPlacement="header"
          shellClassName="soha-management-table-shell"
          headerExtra={
            <ManagementTableToolbar>
              {densityButton}
              <WorkloadRefresh
                compact
                settings={listRefresh}
                queries={[statefulSetsQuery]}
                resourceLabel="StatefulSets"
                disabled={!clusterId}
                label={t('common.refresh', 'Refresh')}
                onRefresh={() => statefulSetsQuery.refetch()}
              />
            </ManagementTableToolbar>
          }
          columns={visibleColumns}
          dataSource={filteredStatefulSets}
          rowKey={getNamespacedResourceKey}
          onRow={rowProps}
          loading={statefulSetsQuery.isLoading}
          localSorting
          empty={tableEmpty}
          tableSize={tableSize}
          scroll={{ x: 'max-content' }}
        />
        <Modal
          okButtonProps={{
            disabled:
              platformWriteBlocked ||
              workloadMutationCapability.disabled ||
              !statefulSets.some(
                (item) =>
                  item.name === scaleTarget?.name &&
                  item.namespace === scaleTarget?.scope.namespace &&
                  hasAllowedAction(item.allowedActions, 'scale'),
              ),
          }}
          title={localeCode === 'zh_CN' ? 'StatefulSet 扩缩容' : 'Scale StatefulSet'}
          open={Boolean(scaleTarget)}
          onOk={() => {
            if (
              !scaleTarget ||
              scaleTarget.scope.clusterId !== clusterId ||
              platformWriteBlocked ||
              workloadMutationCapability.disabled ||
              !statefulSets.some(
                (item) =>
                  item.name === scaleTarget.name &&
                  item.namespace === scaleTarget.scope.namespace &&
                  hasAllowedAction(item.allowedActions, 'scale'),
              )
            )
              return
            scaleMutation.mutate(scaleTarget, {
              onSuccess: () => {
                setScaleTarget(null)
              },
            })
          }}
          onCancel={() => {
            if (!platformWriteBlocked) (() => setScaleTarget(null))?.()
          }}
          confirmLoading={scaleMutation.isPending}
          style={viewportModalStyle}
          styles={operationModalStyles}
        >
          {restartMutation.feedback}
          {scaleMutation.feedback}
          {deleteMutation.feedback}

          <div className="soha-inline-row">
            <Text>{localeCode === 'zh_CN' ? '副本数:' : 'Replicas:'}</Text>
            <InputNumber
              value={scaleTarget?.replicas ?? 1}
              min={0}
              onChange={(value) =>
                scaleTarget && setScaleTarget({ ...scaleTarget, replicas: Number(value) || 0 })
              }
            />
          </div>
        </Modal>
        {editTarget ? (
          <WorkloadQuickEditModal
            kind="statefulsets"
            name={editTarget.name}
            namespace={editTarget.namespace}
            onClose={() => setEditTarget(null)}
          />
        ) : null}
      </div>
    </ResourceNamespaceProvider>
  )
}
