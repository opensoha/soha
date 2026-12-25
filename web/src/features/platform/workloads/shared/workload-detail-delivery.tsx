import { ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { StatusTag } from '@/components/status-tag'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { deliveryQueries } from '@/features/delivery'
import { targetMatchesWorkload } from '@/features/platform/workloads-model'
import { useI18n } from '@/i18n'
import type { ScopeKey } from '@/types'
import { readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import { useQuery } from '@tanstack/react-query'
import { Button, Card, Typography } from 'antd'
import { useEffect, useRef } from 'react'
import { Link } from 'react-router-dom'
import './workload-detail-delivery.css'

export function WorkloadDetailDelivery({
  scope,
  name,
  kind,
  refreshToken = 0,
  sources = [],
}: {
  scope: ScopeKey
  name: string
  kind: 'Deployment' | 'StatefulSet' | 'DaemonSet' | 'Job' | 'CronJob'
  sources?: { kind: string; name: string; namespace: string }[]
  refreshToken?: number
}) {
  const { localeCode } = useI18n()
  const zh = localeCode === 'zh_CN'
  const permissions = readableQueryData(usePermissionSnapshot())?.data
  const canRead = hasPermission(permissions, 'delivery.applications.view')
  const canBatch = canRead && hasPermission(permissions, 'delivery.workflows.view')
  const canTasks = canRead && hasPermission(permissions, 'delivery.execution-tasks.view')
  const canBundles = canRead && hasPermission(permissions, 'delivery.release-bundles.view')
  const bindings = useQuery({ ...deliveryQueries.environments.list(), enabled: canRead })
  const applications = useQuery(deliveryQueries.applications.list(canRead))
  const batches = useQuery(deliveryQueries.batches.list({ limit: 50 }, { enabled: canBatch }))
  const tasks = useQuery(deliveryQueries.executionTasks.list({ limit: 50, enabled: canTasks }))
  const bundles = useQuery(deliveryQueries.releaseBundles.list({ limit: 50, enabled: canBundles }))
  const previousRefresh = useRef(refreshToken)
  const refresh = useRef(() => {})
  refresh.current = () => {
    if (canRead) {
      void bindings.refetch()
      void applications.refetch()
    }
    if (canBatch) void batches.refetch()
    if (canTasks) void tasks.refetch()
    if (canBundles) void bundles.refetch()
  }
  useEffect(() => {
    if (previousRefresh.current !== refreshToken) {
      previousRefresh.current = refreshToken
      refresh.current()
    }
  }, [refreshToken])
  const data = canRead ? readableQueryData(bindings) : undefined
  const identities = [{ kind, name, namespace: scope.namespace || '' }, ...sources]
  const matchingIdentity = (binding: NonNullable<typeof data>[number]) =>
    identities.find((identity) =>
      binding.targets?.some((target) =>
        targetMatchesWorkload(
          target,
          scope.clusterId || '',
          identity.namespace,
          identity.name,
          identity.kind,
        ),
      ),
    )
  const matches = data?.filter((binding) => matchingIdentity(binding))
  const latest = <T extends { createdAt?: string }>(rows?: T[]) =>
    [...(rows || [])].sort(
      (a, b) => (Date.parse(b.createdAt || '') || 0) - (Date.parse(a.createdAt || '') || 0),
    )[0]
  const apps = canRead ? readableQueryData(applications) : undefined
  const batchRows = canBatch ? readableQueryData(batches) : undefined
  const taskRows = canTasks ? readableQueryData(tasks) : undefined
  const bundleRows = canBundles ? readableQueryData(bundles) : undefined
  if (!canRead)
    return (
      <ManagementState
        compact
        kind="no-permission"
        title={zh ? '无权查看交付联动' : 'No permission to view delivery integration'}
      />
    )
  return (
    <div className="soha-workload-delivery">
      <ReadFeedback
        canRead={canRead}
        query={bindings}
        label={zh ? '应用环境绑定' : 'Application environment bindings'}
      />
      <ReadFeedback
        canRead={canRead}
        query={applications}
        label={zh ? '应用目录' : 'Applications'}
      />
      {canBatch && (
        <ReadFeedback canRead query={batches} label={zh ? '交付批次' : 'Delivery batches'} />
      )}
      {canTasks && (
        <ReadFeedback canRead query={tasks} label={zh ? '执行任务' : 'Execution tasks'} />
      )}
      {canBundles && (
        <ReadFeedback canRead query={bundles} label={zh ? '版本包' : 'Release bundles'} />
      )}
      {bindings.isLoading && (
        <ManagementState compact title={zh ? '正在读取交付绑定' : 'Loading delivery bindings'} />
      )}
      {data && !matches?.length && (
        <ManagementState
          compact
          title={
            zh
              ? `当前返回的应用环境中没有绑定此 ${kind}${sources.length ? ` 或所属 ${sources.map((s) => s.kind).join('/')}` : ''}`
              : `No returned application environment is bound to this ${kind}`
          }
        />
      )}
      {matches?.map((binding) => {
        const app = apps?.find((item) => item.id === binding.applicationId)
        const batch = latest(
          batchRows?.filter((item) =>
            item.targets.some((snapshot) => snapshot.target.applicationId === binding.applicationId),
          ),
        )
        const task = latest(
          taskRows?.filter((item) => item.applicationId === binding.applicationId),
        )
        const bundle = latest(
          bundleRows?.filter((item) => item.applicationId === binding.applicationId),
        )
        return (
          <Card
            key={binding.id}
            className="soha-detail-card"
            title={
              <Link to={`/applications/${encodeURIComponent(binding.applicationId)}`}>
                {app?.name || binding.applicationId}
              </Link>
            }
            extra={
              <span>
                {binding.environmentKey || binding.environmentId}{' '}
                <Button
                  type="text"
                  aria-label={zh ? '刷新交付记录' : 'Refresh delivery records'}
                  loading={
                    bindings.isFetching ||
                    applications.isFetching ||
                    batches.isFetching ||
                    tasks.isFetching ||
                    bundles.isFetching
                  }
                  onClick={() => refresh.current()}
                >
                  {zh ? '刷新' : 'Refresh'}
                </Button>
              </span>
            }
          >
            {kind === 'Job' && (
              <Typography.Paragraph type="secondary">
                {zh ? '绑定来源' : 'Binding source'}: {matchingIdentity(binding)?.kind} /{' '}
                {matchingIdentity(binding)?.name}
              </Typography.Paragraph>
            )}
            <div className="soha-workload-delivery-grid">
              {[
                {
                  label: zh ? '最近交付批次' : 'Latest delivery batch',
                  record: batch,
                  path: '/delivery/batches/',
                  allowed: canBatch,
                  loading: batches.isLoading,
                  error: batches.isError,
                },
                {
                  label: zh ? '最近执行任务' : 'Latest execution task',
                  record: task,
                  path: '/delivery/execution-tasks/',
                  allowed: canTasks,
                  loading: tasks.isLoading,
                  error: tasks.isError,
                },
                {
                  label: zh ? '最近版本包' : 'Latest release bundle',
                  record: bundle,
                  path: '/delivery/release-bundles/',
                  allowed: canBundles,
                  loading: bundles.isLoading,
                  error: bundles.isError,
                },
              ]
                .map(({ label, record: item, path, allowed, loading, error }) => {
                  return (
                    <article key={label}>
                      <span>{label}</span>
                      {allowed ? (
                        item ? (
                          <>
                            <Link to={`${path}${encodeURIComponent(item.id)}`}>{item.id}</Link>
                            <StatusTag value={item.status} />
                            <Typography.Text type="secondary">
                              {item.createdAt ? formatDateTime(item.createdAt) : '—'}
                            </Typography.Text>
                          </>
                        ) : (
                          <Typography.Text type="secondary">
                            {loading
                              ? zh
                                ? '正在读取'
                                : 'Loading'
                              : error
                                ? zh
                                  ? '记录读取失败'
                                  : 'Records unavailable'
                                : zh
                                  ? '当前返回数据中暂无记录'
                                  : 'No record in the returned data'}
                          </Typography.Text>
                        )
                      ) : (
                        <Typography.Text type="secondary">
                          {zh ? '无查看权限' : 'No permission to view'}
                        </Typography.Text>
                      )}
                    </article>
                  )
                })}
            </div>
          </Card>
        )
      })}
    </div>
  )
}
