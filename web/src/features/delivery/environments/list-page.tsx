import { useMemo, useState } from 'react'
import { AnimatedIcon } from '@/components/animated-icon'
import { Button } from 'antd'
import type { TableColumnsType } from 'antd'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { formatDateTime } from '@/utils/time'
import { tableColumnPresets } from '@/utils/table-columns'
import { DeliveryTable } from '../delivery-table'
import { deliveryQueries } from '../queries'
import { summarizeReleaseTargets } from '../release-targets'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import type { ApplicationEnvironment, WorkflowTemplate } from '../types'
import { EnvironmentFloorPolicyModal, EnvironmentFloorPolicyTags } from './floor-policy'

type ColumnProps<T> = TableColumnsType<T>[number]

function applicationEnvironmentLabel(
  binding: Pick<ApplicationEnvironment, 'environmentKey' | 'environmentId'>,
) {
  return binding.environmentKey || binding.environmentId || '-'
}

export function ApplicationEnvironmentsPage() {
  const navigate = useNavigate()
  const permissions = usePermissionSnapshot().data?.data
  const canUpdate = hasPermission(permissions, 'delivery.application-environments.update')
  const [floorBinding, setFloorBinding] = useState<ApplicationEnvironment>()
  const bindingsQuery = useQuery(deliveryQueries.environments.list())
  const catalogQuery = useQuery(deliveryQueries.environmentCatalog.list())
  const appsQuery = useQuery(deliveryQueries.applications.list())
  const appNameMap = useMemo(
    () => Object.fromEntries((appsQuery.data ?? []).map((item) => [item.id, item.name])),
    [appsQuery.data],
  )
  const envMap = useMemo(
    () => Object.fromEntries((catalogQuery.data ?? []).map((item) => [item.id, item])),
    [catalogQuery.data],
  )
  const enterEnvironment = (record: ApplicationEnvironment) =>
    navigate(
      `/applications/${encodeURIComponent(record.applicationId)}?tab=services&applicationEnvironmentId=${encodeURIComponent(record.id)}`,
    )

  const columns: ColumnProps<ApplicationEnvironment>[] = [
    {
      title: '应用',
      dataIndex: 'applicationId',
      render: (value: string, record: ApplicationEnvironment) => (
        <Button
          type="link"
          style={{ padding: 0, height: 'auto', fontWeight: 600 }}
          onClick={() => enterEnvironment(record)}
        >
          {appNameMap[value] || value}
        </Button>
      ),
    },
    {
      title: '环境',
      dataIndex: 'environmentId',
      render: (_: string, record: ApplicationEnvironment) => applicationEnvironmentLabel(record),
    },
    { title: '策略', dataIndex: 'strategyProfileId', render: (value: string) => value || '-' },
    {
      title: '构建来源',
      dataIndex: 'buildPolicy',
      render: (value: ApplicationEnvironment['buildPolicy']) => value?.sourceId || '-',
    },
    {
      title: '动作',
      dataIndex: 'releasePolicy',
      render: (value: ApplicationEnvironment['releasePolicy']) => value?.actionKind || 'deploy',
    },
    {
      title: '发布流程模板',
      dataIndex: 'workflowTemplate',
      render: (_: WorkflowTemplate, record: ApplicationEnvironment) =>
        record.workflowTemplate?.name || record.workflowTemplateId || '-',
    },
    {
      title: '安全下限',
      dataIndex: 'releasePolicy',
      render: (value: ApplicationEnvironment['releasePolicy'], record: ApplicationEnvironment) => (
        <EnvironmentFloorPolicyTags
          bindingPolicy={value}
          environment={envMap[record.environmentId]}
        />
      ),
    },
    {
      title: '目标数',
      dataIndex: 'targets',
      render: (targets: ApplicationEnvironment['targets']) => (
        <span title={summarizeReleaseTargets(targets)}>
          {targets?.length ?? 0} · {summarizeReleaseTargets(targets)}
        </span>
      ),
    },
    {
      ...tableColumnPresets.datetime,
      title: '更新时间',
      dataIndex: 'updatedAt',
      render: (value: string) => formatDateTime(value),
    },
    {
      ...tableColumnPresets.action,
      title: '操作',
      dataIndex: 'id',
      render: (_: unknown, record: ApplicationEnvironment) => (
        <TableRowActionMenu
          targetLabel={`${appNameMap[record.applicationId] || record.applicationId} / ${applicationEnvironmentLabel(record)}`}
          items={[
            {
              key: 'enter',
              label: '进入应用环境',
              icon: <AnimatedIcon name="arrow-right" />,
              onClick: () => enterEnvironment(record),
            },
            ...(canUpdate
              ? [
                  {
                    key: 'floor',
                    label: '配置最低安全下限',
                    icon: <AnimatedIcon name="lock" />,
                    onClick: () => setFloorBinding(record),
                  },
                ]
              : []),
          ]}
        />
      ),
    },
  ]

  return (
    <div className="soha-page">
      <DeliveryTable
        refreshing={bindingsQuery.isFetching}
        onRefresh={() => bindingsQuery.refetch()}
        isError={bindingsQuery.isError}
        error={bindingsQuery.error}
        hasReadData={bindingsQuery.data !== undefined}
        errorDescription="暂时无法读取应用环境。"
        onRetry={() => bindingsQuery.refetch()}
        localSorting
        columns={columns}
        dataSource={bindingsQuery.data ?? []}
        rowKey="id"
        loading={bindingsQuery.isLoading}
      />
      {floorBinding ? (
        <EnvironmentFloorPolicyModal
          binding={floorBinding}
          onClose={() => setFloorBinding(undefined)}
        />
      ) : null}
    </div>
  )
}
