import {
  ResourceNameLink,
  ResourceStatusCell,
} from '@/features/platform/shared/resource-table-cells'
import { WorkloadRefresh, useWorkloadRefresh } from '../shared/workload-refresh'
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
import { formatAgeSeconds, formatRelativeTime } from '@/utils/time'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { cronJobMutations } from './mutations'
import { cronJobQueries } from './queries'
import type { CronJob } from './types'
import { AnimatedIcon } from '@/components/animated-icon'

export function WorkloadsCronJobsPage() {
  const { t, localeCode } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { clusterId } = usePlatformScopeStore()
  const resourceNamespace = useResourceNamespaces('workloads:cronjobs')
  const namespace = resourceNamespace.namespacesParam
  const listRefresh = useWorkloadRefresh()
  const cronJobsQuery = useQuery({
    ...cronJobQueries.list(toScopeKey(clusterId, namespace)),
    refetchInterval: listRefresh.interval,
    refetchIntervalInBackground: false,
  })
  const visibleCronJobsQueryData = readableQueryData(cronJobsQuery)
  const suspendMutation = usePlatformMutation(cronJobMutations.suspend(queryClient), {
    label: ['调整定时任务', 'Change CronJob'],
    target: platformResourceTarget,
  })
  const removeMutation = usePlatformMutation(cronJobMutations.remove(queryClient), {
    label: ['删除资源', 'Delete resource'],
    target: platformResourceTarget,
  })
  const platformWriteBlocked = suspendMutation.blocked || removeMutation.blocked
  const search = useResourceSearch()
  const [editTarget, setEditTarget] = useState<CronJob | null>(null)
  const { densityButton, tableSize } = useWorkloadTableDensity(localeCode)
  const workloadMutationCapability = useClusterCapability('workload.mutations', localeCode)
  const yamlApplyCapability = useClusterCapability('resource.yaml.apply', localeCode)

  const cronJobs = visibleCronJobsQueryData ?? []
  const filteredCronJobs = useMemo(
    () =>
      cronJobs.filter((item) =>
        matchesCompiledSearch(
          [item.name, item.namespace, item.schedule, item.suspend ? 'suspended' : 'active'],
          search.compiled,
        ),
      ),
    [cronJobs, search.compiled],
  )

  useWorkloadListAIContext({
    clusterId,
    itemCount: cronJobs.length,
    kind: 'cronjobs',
    label: 'CronJobs',
    namespace,
    searchKeyword: search.keyword,
  })

  useEffect(() => setEditTarget(null), [clusterId, namespace])
  const {
    feedback: removeMutationFeedback,
    isPending: removeMutationIsPending,
    mutateAsync: removeMutationMutateAsync,
    reset: removeMutationReset,
    variables: removeMutationVariables,
  } = removeMutation
  const {
    feedback: suspendMutationFeedback,
    isPending: suspendMutationIsPending,
    mutateAsync: suspendMutationMutateAsync,
    reset: suspendMutationReset,
    variables: suspendMutationVariables,
  } = suspendMutation
  const actions = useCallback(
    (record: CronJob) => {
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
        ...(hasAllowedAction(record.allowedActions, 'suspend')
          ? [
              {
                key: record.suspend ? 'resume' : 'suspend',
                label: record.suspend
                  ? localeCode === 'zh_CN'
                    ? '恢复'
                    : 'Resume'
                  : localeCode === 'zh_CN'
                    ? '暂停'
                    : 'Suspend',
                icon: record.suspend ? (
                  <AnimatedIcon name="play-circle" />
                ) : (
                  <AnimatedIcon name="pause-circle" />
                ),
                disabled: platformWriteBlocked || workloadMutationCapability.disabled,
                reason: workloadMutationCapability.reason,
                loading:
                  suspendMutationIsPending &&
                  suspendMutationVariables?.scope.clusterId === clusterId &&
                  suspendMutationVariables?.name === record.name &&
                  suspendMutationVariables.scope.namespace === record.namespace,
                feedback: suspendMutationFeedback,
                prepare: () => suspendMutationReset(),
                confirm: {
                  title: record.suspend
                    ? localeCode === 'zh_CN'
                      ? `恢复 ${record.name}？`
                      : `Resume ${record.name}?`
                    : localeCode === 'zh_CN'
                      ? `暂停 ${record.name}？`
                      : `Suspend ${record.name}?`,
                  description: `${record.namespace} / ${record.name}`,
                  okText: localeCode === 'zh_CN' ? '确认' : 'OK',
                },
                run: () => suspendMutationMutateAsync({ ...target, suspend: !record.suspend }),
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
                loading:
                  removeMutationIsPending &&
                  removeMutationVariables?.scope.clusterId === clusterId &&
                  removeMutationVariables?.name === record.name &&
                  removeMutationVariables.scope.namespace === record.namespace,
                feedback: removeMutationFeedback,
                prepare: () => removeMutationReset(),
                confirm: kubernetesDeleteConfirmation(record, localeCode),
                run: () => removeMutationMutateAsync(target),
              },
            ]
          : []),
      ]
    },
    [
      removeMutationFeedback,
      removeMutationIsPending,
      removeMutationMutateAsync,
      removeMutationReset,
      removeMutationVariables,
      suspendMutationFeedback,
      suspendMutationIsPending,
      suspendMutationMutateAsync,
      suspendMutationReset,
      suspendMutationVariables,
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
    resourceKey: 'cronjobs',
    resourceLabel: 'CronJob',
    records: cronJobs,
    getName: getResourceName,
    getKey: getNamespacedResourceKey,
    actions,
  })

  const columns = useMemo<TableColumnsType<CronJob>>(
    () => [
      {
        title: localeCode === 'zh_CN' ? '名称' : 'Name',
        dataIndex: 'name',
        width: 260,
        ellipsis: { showTitle: false },
        render: (name: string, record: CronJob) => (
          <ResourceNameLink
            name={name}
            to={buildWorkloadDetailPath('cronjobs', name, record.namespace, clusterId)}
            onNavigate={navigate}
          />
        ),
      },
      { title: t('common.namespace', 'Namespace'), dataIndex: 'namespace', width: 160 },
      {
        title: localeCode === 'zh_CN' ? '调度计划' : 'Schedule',
        dataIndex: 'schedule',
        width: 180,
      },
      {
        ...tableColumnPresets.status,
        title: localeCode === 'zh_CN' ? '调度状态' : 'Scheduling',
        dataIndex: 'suspend',
        width: 128,
        render: (suspend: boolean) => (
          <ResourceStatusCell
            value={suspend ? 'suspended' : 'enabled'}
            label={
              suspend
                ? localeCode === 'zh_CN'
                  ? '已暂停'
                  : 'Suspended'
                : localeCode === 'zh_CN'
                  ? '调度启用'
                  : 'Scheduling enabled'
            }
          />
        ),
      },
      {
        title: localeCode === 'zh_CN' ? '活跃' : 'Active',
        dataIndex: 'activeJobs',
        width: 88,
      },
      {
        ...tableColumnPresets.datetime,
        title: localeCode === 'zh_CN' ? '上次调度' : 'Last Schedule',
        dataIndex: 'lastScheduleTime',
        width: 140,
        render: (value: string) => (value ? formatRelativeTime(value) : '-'),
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
    (record: CronJob) => workloadRowAIContext('cronjobs', record, clusterId),
    [clusterId],
  )
  const tableEmpty = useMemo(
    () => (
      <WorkloadTableEmpty
        clusterId={clusterId}
        filteredCount={filteredCronJobs.length}
        localeCode={localeCode}
        resourceLabel="CronJobs"
        totalCount={cronJobs.length}
      />
    ),
    [clusterId, filteredCronJobs.length, localeCode, cronJobs.length],
  )

  const visibleColumns = useMemo(
    () =>
      resourceActions.hasActions ? columns : columns.filter((column) => column.key !== 'actions'),
    [columns, resourceActions.hasActions],
  )

  return (
    <ResourceNamespaceProvider value={resourceNamespace.contextValue}>
      <div className="soha-page">
        {resourceActions.isConfirming ? null : suspendMutation.feedback}
        {resourceActions.isConfirming ? null : removeMutation.feedback}

        {resourceActions.confirmation}
        <KubernetesResourceTable
          resourceKey={'cronjobs'}
          resourceLabel={'CronJobs'}
          allRows={cronJobs}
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
                    ? '搜索 CronJob / Namespace / Schedule'
                    : 'Search cron job / namespace / schedule'
                }
              />
            </>
          }
          error={cronJobsQuery.isEnabled === false ? null : cronJobsQuery.error}
          hasReadData={cronJobsQuery.data !== undefined}
          onRetry={cronJobsQuery.isEnabled === false ? undefined : () => cronJobsQuery.refetch()}
          className="soha-cronjobs-table soha-platform-table"
          columnSettingIconOnly
          columnSettingPlacement="header"
          shellClassName="soha-management-table-shell"
          headerExtra={
            <ManagementTableToolbar>
              {densityButton}
              <WorkloadRefresh
                compact
                settings={listRefresh}
                queries={[cronJobsQuery]}
                resourceLabel="CronJobs"
                disabled={!clusterId}
                label={t('common.refresh', 'Refresh')}
                onRefresh={() => cronJobsQuery.refetch()}
              />
            </ManagementTableToolbar>
          }
          columns={visibleColumns}
          dataSource={filteredCronJobs}
          rowKey={getNamespacedResourceKey}
          onRow={rowProps}
          loading={cronJobsQuery.isLoading}
          localSorting
          empty={tableEmpty}
          tableSize={tableSize}
          scroll={{ x: 'max-content' }}
        />
        {editTarget ? (
          <WorkloadQuickEditModal
            kind="cronjobs"
            name={editTarget.name}
            namespace={editTarget.namespace}
            onClose={() => setEditTarget(null)}
          />
        ) : null}
      </div>
    </ResourceNamespaceProvider>
  )
}
