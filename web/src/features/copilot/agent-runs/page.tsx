import { ManagementDataPage } from '@/components/management-data-page'
import {
  ManagementKeywordField,
  ManagementQueryActions,
  ManagementState,
} from '@/components/management-list'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { readableQueryData } from '@/utils/query-feedback'
import { useQuery } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { Space } from 'antd'
import { useMemo, useState, type ReactNode } from 'react'
import { workbenchQueries } from '../workbench/queries'
import type { WorkbenchAgentRun } from '../workbench/types'
import { RuntimeAssemblySummary } from '../workbench/components/runtime-profile'

export function AgentRunsPage({ scopeControl }: { scopeControl?: ReactNode } = {}) {
  const [keyword, setKeyword] = useState('')
  const runsQuery = useQuery(workbenchQueries.agentRuns.all())
  const runs = readableQueryData(runsQuery)?.data ?? []
  const filteredRuns = useMemo(() => {
    const normalized = keyword.trim().toLowerCase()
    if (!normalized) return runs
    return runs.filter((run) =>
      [run.id, run.providerId, run.providerKind, run.capabilityId, run.status].some((value) =>
        String(value || '')
          .toLowerCase()
          .includes(normalized),
      ),
    )
  }, [keyword, runs])

  const columns: TableColumnsType<WorkbenchAgentRun> = [
    { title: 'Run ID', dataIndex: 'id', key: 'id', ellipsis: true },
    { title: 'Provider', dataIndex: 'providerId', key: 'providerId', width: 170 },
    { title: '能力', dataIndex: 'capabilityId', key: 'capabilityId', width: 180 },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 120,
      render: (value) => <StatusTag value={String(value)} />,
    },
    {
      title: '运行装配',
      key: 'runtimeAssembly',
      width: 220,
      render: (_value, run) =>
        run.runtimeAssembly || run.output?.runtimeHooks ? (
          <RuntimeAssemblySummary
            assembly={run.runtimeAssembly}
            hookOutcomes={run.output?.runtimeHooks}
            toolExecutions={run.toolExecutions}
          />
        ) : (
          '-'
        ),
    },
    {
      title: 'Skills',
      dataIndex: 'skillIds',
      key: 'skillIds',
      width: 220,
      render: (values: string[] | undefined) =>
        values?.length ? (
          <Space size={4} wrap>
            {values.map((value) => (
              <MetadataTag key={value} label={value} />
            ))}
          </Space>
        ) : (
          '-'
        ),
    },
    {
      title: '创建时间',
      dataIndex: 'createdAt',
      key: 'createdAt',
      width: 190,
      render: (value) => value || '-',
    },
  ]

  return (
    <ManagementDataPage
      query={{
        collapsible: false,
        onFinish: () => void runsQuery.refetch(),
        actions: (
          <ManagementQueryActions
            disabledReset={!keyword}
            loading={runsQuery.isFetching}
            onReset={() => setKeyword('')}
          />
        ),
        children: (
          <>
            {scopeControl}
            <ManagementKeywordField
              placeholder="搜索运行 ID / Provider / 能力 / 状态"
              value={keyword}
              onChange={setKeyword}
            />
          </>
        ),
      }}
      table={{
        title: <span className="soha-table-header-summary">共 {filteredRuns.length} 条</span>,
        columnSettingIconOnly: true,
        columnSettingPlacement: 'header',
        enableDensity: true,
        onRefresh: () => runsQuery.refetch(),
        refreshing: runsQuery.isFetching,
        tableSize: 'small',
        columns,
        dataSource: filteredRuns,
        loading: runsQuery.isLoading,
        error: runsQuery.error,
        hasReadData: runsQuery.data !== undefined,
        onRetry: () => runsQuery.refetch(),
        rowKey: 'id',
        empty: runsQuery.isError ? (
          <ManagementState kind="error" title="Agent 运行记录加载失败" />
        ) : (
          <ManagementState
            title="暂无 Agent 运行记录"
            description="Agent 任务开始执行后会在这里出现。"
          />
        ),
      }}
    />
  )
}
