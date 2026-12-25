import { Button, Card } from 'antd'
import type { UseQueryResult } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementState } from '@/components/management-list'
import { OverviewMetricCard } from '@/components/overview-visuals'
import { StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import { DeliveryTable } from '../../delivery-table'
import type {
  ApplicationEnvironmentNavigation,
  ApplicationServiceDirectoryItem,
} from '@opensoha/contracts/gen/ts/sohaapi'
import type {
  ApplicationRuntimeDetail,
  ApplicationRuntimeEnvironment,
  DeliveryApplication,
  DeliveryApplicationBindingSummary,
  DeliveryApplicationDetail,
} from '../../types'
import { environmentRuntimeStatus } from '../runtime-status'
import { applicationWorkspacePath } from '../workspace-navigation'
import { summarizeBindingStatus } from './settings-helpers'

export function ApplicationOverviewPanel({
  application,
  showOverview,
  onToggleOverview,
  services,
  servicesQuery,
  environments,
  environmentQuery,
  overviewQuery,
  detail,
  detailQuery,
  bindingSummaryById,
  onSetActiveTab,
}: {
  application: DeliveryApplication
  showOverview: boolean
  onToggleOverview: (open: boolean) => void
  services: ApplicationServiceDirectoryItem[]
  servicesQuery: UseQueryResult<ApplicationServiceDirectoryItem[]>
  environments: ApplicationEnvironmentNavigation[]
  environmentQuery: { isPending: boolean; isError: boolean }
  overviewQuery: UseQueryResult<ApplicationRuntimeDetail>
  detail?: DeliveryApplicationDetail
  detailQuery: UseQueryResult<DeliveryApplicationDetail>
  bindingSummaryById: Record<string, DeliveryApplicationBindingSummary>
  onSetActiveTab: (tab: string, environmentId?: string) => void
}) {
  const overviewRuntime = showOverview ? readableQueryData(overviewQuery) : undefined
  const overviewEnvironments = overviewRuntime?.environments ?? []
  const attentionEnvironments = overviewEnvironments.filter((environment) =>
    ['danger', 'warning'].includes(environmentRuntimeStatus(environment).tone),
  )

  return (
    <details
      className="soha-application-inline-disclosure"
      onToggle={(event) => onToggleOverview(event.currentTarget.open)}
    >
      <summary>查看环境运行概览</summary>
      {showOverview ? (
        <div className="soha-application-overview">
          <div className="soha-overview-metric-grid">
            <OverviewMetricCard
              label="服务"
              value={servicesQuery.isError ? '不可用' : services.length}
              loading={servicesQuery.isLoading}
              helper="应用中的服务定义"
            />
            <OverviewMetricCard
              label="环境"
              value={environmentQuery.isError ? '不可用' : environments.length}
              loading={environmentQuery.isPending}
              helper="可访问的应用环境"
            />
            <OverviewMetricCard
              label="运行需关注"
              value={overviewQuery.isError ? '不可用' : attentionEnvironments.length}
              loading={overviewQuery.isPending}
              tone={attentionEnvironments.length ? 'warning' : 'default'}
              helper="异常或部分就绪的环境"
            />
            <OverviewMetricCard
              label="最新版本包"
              value={detailQuery.isError ? '不可用' : detail?.latestBundle?.version || '—'}
              loading={detailQuery.isLoading}
              helper={
                detail?.latestBundle
                  ? formatDateTime(detail.latestBundle.createdAt)
                  : '尚无版本包记录'
              }
            />
          </div>
          <Card
            title="环境与版本"
            extra={
              <Button type="link" onClick={() => onSetActiveTab('services')}>
                查看环境
              </Button>
            }
          >
            {overviewQuery.isPending ? (
              <ManagementState bordered={false} compact kind="loading" title="正在加载运行态" />
            ) : !overviewRuntime && overviewQuery.isError ? (
              <ManagementState
                bordered={false}
                compact
                kind={queryAccessDenied(overviewQuery) ? 'no-permission' : 'error'}
                title="运行态加载失败"
                description="应用基础信息仍可使用，可重试获取环境与服务状态。"
                actions={
                  queryAccessDenied(overviewQuery) ? undefined : (
                    <Button onClick={() => void overviewQuery.refetch()}>重试运行态</Button>
                  )
                }
              />
            ) : (
              <DeliveryTable
                rowKey="applicationEnvironmentId"
                pagination={false}
                enableDensity={false}
                showColumnSettings={false}
                dataSource={overviewEnvironments}
                empty={
                  <ManagementState
                    compact
                    bordered={false}
                    kind="not-configured"
                    title="暂无应用环境"
                    description="在环境配置中接入测试、预发或生产环境。"
                  />
                }
                columns={[
                  {
                    title: '环境',
                    key: 'name',
                    render: (_: unknown, environment: ApplicationRuntimeEnvironment) => (
                      <Link
                        to={applicationWorkspacePath(
                          application.id,
                          'services',
                          environment.applicationEnvironmentId,
                        )}
                      >
                        {environment.environmentName ||
                          environment.environmentKey ||
                          environment.environmentId}
                      </Link>
                    ),
                  },
                  {
                    title: '运行状态',
                    key: 'health',
                    render: (_: unknown, environment: ApplicationRuntimeEnvironment) => {
                      const status = environmentRuntimeStatus(environment)
                      return <StatusTag value={status.value} label={status.label} />
                    },
                  },
                  {
                    title: '运行实例',
                    key: 'count',
                    render: (_: unknown, environment: ApplicationRuntimeEnvironment) =>
                      environment.status === 'unavailable'
                        ? '不可用'
                        : (environment.workloads ?? []).length,
                  },
                  {
                    title: '最近版本包',
                    key: 'version',
                    render: (_: unknown, environment: ApplicationRuntimeEnvironment) =>
                      bindingSummaryById[environment.applicationEnvironmentId]?.latestBundle
                        ?.version || '—',
                  },
                  {
                    title: '最近交付',
                    key: 'delivery',
                    render: (_: unknown, environment: ApplicationRuntimeEnvironment) => {
                      const binding = bindingSummaryById[environment.applicationEnvironmentId]
                      const status = summarizeBindingStatus(binding)
                      return (
                        <StatusTag
                          value={status}
                          label={status === 'unknown' ? '尚无记录' : undefined}
                        />
                      )
                    },
                  },
                  {
                    ...tableColumnPresets.action,
                    title: '操作',
                    key: 'actions',
                    render: (_: unknown, environment: ApplicationRuntimeEnvironment) => (
                      <TableRowActionMenu
                        targetLabel={
                          environment.environmentName ||
                          environment.environmentKey ||
                          environment.applicationEnvironmentId
                        }
                        items={[
                          {
                            key: 'verify',
                            label: '测试验证',
                            icon: <AnimatedIcon name="arrow-right" />,
                            onClick: () =>
                              onSetActiveTab('verification', environment.applicationEnvironmentId),
                          },
                        ]}
                      />
                    ),
                  },
                ]}
              />
            )}
          </Card>
        </div>
      ) : null}
    </details>
  )
}
