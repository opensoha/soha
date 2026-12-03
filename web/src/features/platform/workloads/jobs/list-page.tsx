import { ResourceComparisonEntry } from '../../resource-comparison/entry'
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
import { ManagementQueryField, ManagementTableToolbar } from '@/components/management-list'
import { hasAllowedAction } from '@/features/auth'
import { useClusterCapability } from '@/features/platform/cluster-capabilities'
import {
  platformResourceTarget,
  usePlatformMutation,
} from '@/features/platform/shared/use-platform-mutation'
import {
  buildWorkloadDetailPath,
  includesSearch,
  normalizeSearchKeyword,
} from '@/features/platform/workloads-model'
import {
  useWorkloadListAIContext,
  useWorkloadTableDensity,
  WorkloadQueryPanel,
  workloadRowAIContext,
  WorkloadSearchInput,
  WorkloadTableEmpty,
} from '@/features/platform/workloads/shared/list-controls'
import '@/features/platform/workloads/styles.css'
import { useI18n } from '@/i18n'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { toScopeKey } from '@/types'
import { readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatAgeSeconds } from '@/utils/time'
import { DeleteOutlined } from '@ant-design/icons'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Select, type TableColumnsType } from 'antd'
import {
  formatJobDuration,
  jobCompletionTarget,
  jobDuration,
  jobState,
  jobStateLabel,
} from './job-detail-model'
import { useCallback, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { WorkloadCreateEntry } from '../shared/create-entry'
import { jobMutations } from './mutations'
import { jobQueries } from './queries'
import type { Job } from './types'

export function WorkloadsJobsPage() {
  const { t, localeCode } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { clusterId, namespace } = usePlatformScopeStore()
  const listRefresh = useWorkloadRefresh()
  const jobsQuery = useQuery({
    ...jobQueries.list(toScopeKey(clusterId, namespace)),
    refetchInterval: listRefresh.interval,
    refetchIntervalInBackground: false,
  })
  const visibleJobsQueryData = readableQueryData(jobsQuery)
  const removeMutation = usePlatformMutation(jobMutations.remove(queryClient), {
    label: ['删除资源', 'Delete resource'],
    target: platformResourceTarget,
  })
  const platformWriteBlocked = removeMutation.blocked
  const [searchKeyword, setSearchKeyword] = useState('')
  const [stateFilter, setStateFilter] = useState('all')
  const { densityButton, tableSize } = useWorkloadTableDensity(localeCode)
  const workloadMutationCapability = useClusterCapability('workload.mutations', localeCode)

  const jobs = visibleJobsQueryData ?? []
  const filteredJobs = useMemo(
    () =>
      jobs.filter(
        (item) =>
          includesSearch(
            [
              item.name,
              item.namespace,
              item.completionMode,
              jobStateLabel(jobState(item), localeCode === 'zh_CN'),
            ],
            normalizeSearchKeyword(searchKeyword),
          ) &&
          (stateFilter === 'all' || jobState(item) === stateFilter),
      ),
    [jobs, searchKeyword, stateFilter, localeCode],
  )

  useWorkloadListAIContext({
    clusterId,
    itemCount: jobs.length,
    kind: 'jobs',
    label: 'Jobs',
    namespace,
    searchKeyword,
  })

  const {
    feedback: removeMutationFeedback,
    isPending: removeMutationIsPending,
    mutateAsync: removeMutationMutateAsync,
    reset: removeMutationReset,
    variables: removeMutationVariables,
  } = removeMutation
  const actions = useCallback(
    (record: Job) => {
      const target = { name: record.name, scope: toScopeKey(clusterId, record.namespace) }
      return [
        ...(hasAllowedAction(record.allowedActions, 'delete')
          ? [
              {
                key: 'delete',
                label: localeCode === 'zh_CN' ? '删除' : 'Delete',
                icon: <DeleteOutlined aria-hidden />,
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
      clusterId,
      localeCode,
      platformWriteBlocked,
      workloadMutationCapability.disabled,
      workloadMutationCapability.reason,
    ],
  )
  const resourceActions = useKubernetesResourceActions({
    resourceKey: 'jobs',
    resourceLabel: 'Job',
    records: jobs,
    getName: getResourceName,
    getKey: getNamespacedResourceKey,
    actions,
  })

  const columns = useMemo<TableColumnsType<Job>>(
    () => [
      {
        title: localeCode === 'zh_CN' ? '名称' : 'Name',
        dataIndex: 'name',
        width: 260,
        ellipsis: { showTitle: false },
        render: (name: string, record: Job) => (
          <ResourceNameLink
            name={name}
            to={buildWorkloadDetailPath('jobs', name, namespace, record.namespace, clusterId)}
            onNavigate={navigate}
          />
        ),
      },
      { title: t('common.namespace', 'Namespace'), dataIndex: 'namespace', width: 160 },
      {
        title: localeCode === 'zh_CN' ? '状态' : 'Status',
        key: 'status',
        width: 130,
        sorter: (a, b) => jobState(a).localeCompare(jobState(b)),
        render: (_, job) => {
          const state = jobState(job)
          return (
            <ResourceStatusCell
              value={
                state === 'running'
                  ? 'progressing'
                  : state === 'failures-recorded'
                    ? 'warning'
                    : state
              }
              label={jobStateLabel(state, localeCode === 'zh_CN')}
            />
          )
        },
      },
      {
        title: localeCode === 'zh_CN' ? '成功 / 目标' : 'Succeeded / target',
        dataIndex: 'completions',
        width: 120,
        render: (_, job) => `${job.succeeded} / ${jobCompletionTarget(job) ?? '—'}`,
      },
      { title: localeCode === 'zh_CN' ? '活跃' : 'Active', dataIndex: 'active', width: 88 },
      {
        title: localeCode === 'zh_CN' ? '失败 Pod' : 'Failed Pods',
        dataIndex: 'failed',
        width: 88,
      },
      {
        title: localeCode === 'zh_CN' ? '模式' : 'Mode',
        dataIndex: 'completionMode',
        width: 140,
        render: (value: string) => value || '-',
      },
      {
        title: localeCode === 'zh_CN' ? '执行耗时' : 'Elapsed',
        key: 'duration',
        width: 112,
        sorter: (a, b) => (jobDuration(a) ?? -1) - (jobDuration(b) ?? -1),
        render: (_, job) => {
          const seconds = jobDuration(job)
          return seconds === undefined ? '—' : formatJobDuration(seconds)
        },
      },
      {
        ...tableColumnPresets.datetime,
        title: localeCode === 'zh_CN' ? '创建时长' : 'Age',
        dataIndex: 'ageSeconds',
        width: 104,
        render: (value: number) => formatAgeSeconds(value),
      },
      resourceActions.column,
    ],
    [localeCode, t, namespace, clusterId, navigate, resourceActions.column],
  )

  const rowProps = useCallback(
    (record: Job) => workloadRowAIContext('jobs', record, clusterId),
    [clusterId],
  )
  const tableEmpty = useMemo(
    () => (
      <WorkloadTableEmpty
        clusterId={clusterId}
        filteredCount={filteredJobs.length}
        localeCode={localeCode}
        resourceLabel="Jobs"
        totalCount={jobs.length}
      />
    ),
    [clusterId, filteredJobs.length, localeCode, jobs.length],
  )

  const visibleColumns = useMemo(
    () =>
      resourceActions.hasActions ? columns : columns.filter((column) => column.key !== 'actions'),
    [columns, resourceActions.hasActions],
  )

  return (
    <div className="soha-page">
      {resourceActions.isConfirming ? null : removeMutation.feedback}

      {resourceActions.confirmation}
      <WorkloadQueryPanel
        hasActiveFilters={Boolean(searchKeyword.trim() || stateFilter !== 'all')}
        localeCode={localeCode}
        onReset={() => {
          setSearchKeyword('')
          setStateFilter('all')
        }}
      >
        <WorkloadSearchInput
          label={localeCode === 'zh_CN' ? '关键词' : 'Keyword'}
          value={searchKeyword}
          onChange={setSearchKeyword}
          placeholder={
            localeCode === 'zh_CN' ? '搜索 Job / Namespace / Mode' : 'Search job / namespace / mode'
          }
        />
        <ManagementQueryField label={localeCode === 'zh_CN' ? '状态' : 'Status'}>
          <Select
            aria-label={localeCode === 'zh_CN' ? 'Job 状态' : 'Job status'}
            value={stateFilter}
            onChange={setStateFilter}
            options={[
              { value: 'all', label: localeCode === 'zh_CN' ? '全部状态' : 'All states' },
              ...(
                [
                  'running',
                  'completed',
                  'failed',
                  'suspended',
                  'failures-recorded',
                  'pending',
                ] as const
              ).map((state) => ({
                value: state,
                label: jobStateLabel(state, localeCode === 'zh_CN'),
              })),
            ]}
          />
        </ManagementQueryField>
      </WorkloadQueryPanel>
      <KubernetesResourceTable
        resourceKey={'jobs'}
        resourceLabel={'Jobs'}
        allRows={jobs}
        filterKey={`${searchKeyword}/${stateFilter}`}
        error={jobsQuery.isEnabled === false ? null : jobsQuery.error}
        hasReadData={jobsQuery.data !== undefined}
        onRetry={jobsQuery.isEnabled === false ? undefined : () => jobsQuery.refetch()}
        className="soha-jobs-table soha-platform-table"
        columnSettingIconOnly
        columnSettingPlacement="header"
        shellClassName="soha-management-table-shell"
        headerExtra={
          <ManagementTableToolbar>
            <WorkloadCreateEntry kind="Job" />
            <ResourceComparisonEntry kind="jobs" />
            {densityButton}
            <WorkloadRefresh
              compact
              settings={listRefresh}
              queries={[jobsQuery]}
              resourceLabel="Jobs"
              disabled={!clusterId}
              label={t('common.refresh', 'Refresh')}
              onRefresh={() => jobsQuery.refetch()}
            />
          </ManagementTableToolbar>
        }
        columns={visibleColumns}
        dataSource={filteredJobs}
        rowKey={getNamespacedResourceKey}
        onRow={rowProps}
        loading={jobsQuery.isLoading}
        localSorting
        empty={tableEmpty}
        tableSize={tableSize}
        scroll={{ x: 'max-content' }}
      />
    </div>
  )
}
