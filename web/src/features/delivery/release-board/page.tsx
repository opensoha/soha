import { useEffect } from 'react'
import { Button, Card, Progress, Space, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery } from '@tanstack/react-query'
import { useLocation, useSearchParams } from 'react-router-dom'
import { ManagementState } from '@/components/management-list'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { ReadFeedback } from '@/components/request-feedback'
import { readableQueryData } from '@/utils/query-feedback'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { formatDateTime } from '@/utils/time'
import { isDeliveryReadyStatus } from '../delivery-status'
import { deliveryQueries } from '../queries'
import { DeliverySplitLink } from '../shared/delivery-split-link'
import type {
  DeliveryBatch,
  DeliveryExecutionHistoryParams,
} from '../types'
import { deliveryStatusLabels } from '../batches/model'
import { HistoryScopeFilters } from './history-scope-filters'
import './styles.css'

const { Text } = Typography
function BatchRunCard({ batch }: { batch: DeliveryBatch }) {
  const { localeCode } = useI18n()
  const english = localeCode === 'en_US'
  const completed = batch.nodes.filter((node) => isDeliveryReadyStatus(node.status)).length
  return (
    <Card className="soha-release-run-card" role="listitem" size="small">
      <div className="soha-release-run-card__header">
        <div className="soha-release-run-card__identity">
          <DeliverySplitLink
            className="soha-release-run-card__link"
            to={`/delivery/batches/${encodeURIComponent(batch.id)}`}
          >
            <Text strong ellipsis title={batch.definition.name}>
              {batch.definition.name}
            </Text>
            <AnimatedIcon name="chevron-right" />
          </DeliverySplitLink>
          <Text type="secondary" ellipsis title={batch.id}>
            {batch.id}
          </Text>
        </div>
        <StatusTag
          value={batch.status === 'partially_completed' ? 'warning' : batch.status}
          label={english ? batch.status : deliveryStatusLabels[batch.status]}
        />
      </div>
      <div className="soha-release-run-card__summary">
        {batch.partialView ? (
          <MetadataTag label={english ? 'Accessible targets only' : '仅显示可见目标'} />
        ) : null}
        <Text>
          {Array.from(
            new Set(
              batch.targets.map((target) => `${target.applicationName} / ${target.serviceName}`),
            ),
          ).join(' · ')}
        </Text>
        <Text type="secondary">
          {english
            ? `${batch.serviceCount} services · ${batch.targetCount} targets · ${batch.buildCount} builds`
            : `${batch.serviceCount} 个服务 · ${batch.targetCount} 个环境目标 · ${batch.buildCount} 次构建`}
        </Text>
      </div>
      <div className="soha-release-run-card__progress">
        <div className="soha-release-run-card__progress-label">
          <Text type="secondary">{english ? 'Completed nodes' : '已完成节点'}</Text>
          <Text>
            {completed}/{batch.nodes.length}
          </Text>
        </div>
        <Progress
          percent={batch.nodes.length ? Math.round((completed / batch.nodes.length) * 100) : 0}
          showInfo={false}
          size="small"
          status={batch.status === 'failed' ? 'exception' : undefined}
        />
        {batch.stopSummary ? <Text type="danger">{batch.stopSummary}</Text> : null}
      </div>
      <div className="soha-release-run-card__footer">
        <Text type="secondary" ellipsis title={batch.createdBy}>
          {batch.createdBy}
        </Text>
        <Text type="secondary">{formatDateTime(batch.updatedAt)}</Text>
      </div>
    </Card>
  )
}

export function ExecutionHistoryPage() {
  const { localeCode } = useI18n()
  const english = localeCode === 'en_US'
  const permissionQuery = usePermissionSnapshot()
  const permissions = permissionQuery.data?.data
  const canView =
    hasPermission(permissions, 'delivery.workflows.view') ||
    hasPermission(permissions, 'delivery.applications.view')
  const [search, setSearch] = useSearchParams()
  const location = useLocation()
  const params: DeliveryExecutionHistoryParams = {
    applicationId: search.get('applicationId') || undefined,
    serviceId: search.get('serviceId') || undefined,
    workflowId: search.get('workflowId') || undefined,
    applicationEnvironmentId: search.get('applicationEnvironmentId') || undefined,
    buildSourceId: search.get('buildSourceId') || undefined,
    status: (search.get('status') || 'all') as DeliveryExecutionHistoryParams['status'],
    search: search.get('search') || undefined,
    cursor: search.get('cursor') || undefined,
    limit: 12,
  }
  const history = useQuery(deliveryQueries.executionHistory(params, canView))
  const historyData = readableQueryData(history)
  const previousCursors: string[] = Array.isArray(location.state?.historyCursors)
    ? location.state.historyCursors
    : []
  useEffect(() => {
    if (!search.has('tab')) return
    setSearch(
      (current) => {
        const next = new URLSearchParams(current)
        next.delete('tab')
        return next
      },
      { replace: true, state: location.state },
    )
  }, [search, setSearch, location.state])
  const updateFilter = (key: string, value: string) =>
    setSearch(
      (current) => {
        const next = new URLSearchParams(current)
        next.delete('cursor')
        if (value && value !== 'all') next.set(key, value)
        else next.delete(key)
        return next
      },
      { replace: true, state: null },
    )
  const movePage = (cursor: string | undefined, cursors: string[]) =>
    setSearch(
      (current) => {
        const next = new URLSearchParams(current)
        if (cursor) next.set('cursor', cursor)
        else next.delete('cursor')
        return next
      },
      { state: { historyCursors: cursors } },
    )
  if (permissionQuery.isLoading) return <ManagementState kind="loading" />
  if (permissionQuery.isError)
    return (
      <ManagementState
        kind="error"
        title={english ? 'Permissions unavailable' : '权限加载失败'}
        actions={
          <Button onClick={() => void permissionQuery.refetch()}>
            {english ? 'Retry' : '重试'}
          </Button>
        }
      />
    )
  if (!canView)
    return (
      <ManagementState
        kind="no-permission"
        title={english ? 'No execution history access' : '无权查看执行记录'}
      />
    )
  const hasActiveFilters = Boolean(
    params.search ||
      (params.status && params.status !== 'all') ||
      params.applicationId ||
      params.serviceId ||
      params.workflowId ||
      params.applicationEnvironmentId ||
      params.buildSourceId,
  )

  return (
    <div className="soha-page soha-release-board">
      <section
        className="soha-release-board__runs"
        aria-label={english ? 'Execution history' : '执行记录'}
      >
        <WorkbenchListToolbar
          search={{
            value: params.search || '',
            onChange: (value) => updateFilter('search', value),
            ariaLabel: english ? 'Search executions' : '搜索执行记录',
            placeholder: english
              ? 'Search app, service, workflow or build'
              : '搜索应用、服务、工作流或构建',
          }}
          segments={{
            'aria-label': english ? 'Filter executions by status' : '按状态筛选执行记录',
            value: params.status || 'all',
            options: [
              { value: 'all', label: english ? 'All' : '全部' },
              { value: 'running', label: english ? 'Running' : '运行中' },
              { value: 'approval', label: english ? 'Approval' : '待审批' },
              { value: 'succeeded', label: english ? 'Succeeded' : '成功' },
              { value: 'failed', label: english ? 'Failed' : '失败' },
              { value: 'canceled', label: english ? 'Canceled' : '已取消' },
            ],
            onChange: (value) => updateFilter('status', String(value)),
          }}
          leadingExtra={<HistoryScopeFilters />}
          onRefresh={() => void history.refetch()}
          refreshing={history.isFetching}
          refreshLabel={english ? 'Refresh executions' : '刷新执行记录'}
          actions={
            hasActiveFilters ? (
              <Button onClick={() => setSearch({}, { replace: true, state: null })}>
                {english ? 'Reset' : '重置'}
              </Button>
            ) : null
          }
        />

        <ReadFeedback query={history} label={english ? 'Execution history' : '执行记录'} />
        {history.isPending ? (
          <ManagementState
            bordered={false}
            kind="loading"
            title={english ? 'Loading executions' : '正在加载执行记录'}
          />
        ) : historyData?.items.length ? (
          <div className="soha-release-board__list" role="list">
            {historyData.items.map((entry) =>
              entry.kind === 'batch' && entry.batch ? (
                <BatchRunCard key={`batch/${entry.id}`} batch={entry.batch} />
              ) : null,
            )}
          </div>
        ) : !history.isError ? (
          <ManagementState
            bordered={false}
            compact
            title={english ? 'No matching executions' : '暂无匹配的执行记录'}
          />
        ) : null}
        {params.cursor || historyData?.nextCursor ? (
          <nav
            className="soha-release-board__pagination"
            aria-label={english ? 'Execution pagination' : '执行记录分页'}
          >
            <Space wrap>
              {params.cursor ? (
                <Button onClick={() => movePage(undefined, [])}>
                  {english ? 'Latest executions' : '最新记录'}
                </Button>
              ) : null}
              {previousCursors.length ? (
                <Button
                  onClick={() =>
                    movePage(
                      previousCursors[previousCursors.length - 1],
                      previousCursors.slice(0, -1),
                    )
                  }
                >
                  {english ? 'Previous' : '上一页'}
                </Button>
              ) : null}
              <Button
                disabled={!historyData?.nextCursor || history.isFetching || history.isError}
                onClick={() =>
                  movePage(historyData?.nextCursor, [...previousCursors, params.cursor || ''])
                }
              >
                {english ? 'Next' : '下一页'}
              </Button>
            </Space>
          </nav>
        ) : null}
      </section>
    </div>
  )
}
