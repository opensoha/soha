import { lazy, Suspense, useState, type ReactNode } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { Button, Card, Descriptions, Segmented, Space } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementState } from '@/components/management-list'
import { useInlineApiError } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import { deliveryStageLabels, deliveryStatusLabels } from '../batches/model'
import {
  isDeliveryFailureStatus,
  isDeliveryReadyStatus,
  releaseBoardQualitySignal,
} from '../delivery-status'
import { deliveryQueries } from '../queries'
import type {
  DeliveryExecutionHistoryEntry,
  ExecutionTask,
  ReleaseBoardEntry,
} from '../domain-types'
import type { DeliveryBatch } from '../types'
import './overview.css'

const DeliveryStreamView = lazy(() => import('./delivery-stream-view'))
const RuntimeDetailContent = lazy(() =>
  import('../runtime-detail/shared-page').then((module) => ({
    default: module.RuntimeDetailContent,
  })),
)

const ACTIVE_HISTORY_STATUSES = new Set([
  'pending',
  'queued',
  'running',
  'waiting_execution',
  'canceling',
  'waiting_approval',
  'pending_approval',
  'awaiting_approval',
])
const APPROVAL_HISTORY_STATUSES = new Set([
  'waiting_approval',
  'pending_approval',
  'awaiting_approval',
])
const ACTIVE_TASK_STATUSES = new Set(['queued', 'dispatching', 'running'])

type OverviewStepState = 'passed' | 'live' | 'failed' | 'pending'

interface OverviewStep {
  key: string
  label: string
  state: OverviewStepState
}

interface OverviewRecord {
  key: string
  title: string
  description?: string
  stage?: string
  status: string
  statusLabel?: string
  path?: string
  runtimeKind?: 'build' | 'execution_task' | 'workflow'
  runtimeId?: string
  batchSummary?: DeliveryBatch
  steps?: OverviewStep[]
}

type OverviewInspected =
  | { kind: 'record'; record: OverviewRecord }
  | { kind: 'board'; entry: ReleaseBoardEntry }
  | null

function resolveStepState(status?: string): OverviewStepState {
  if (!status) return 'pending'
  if (isDeliveryReadyStatus(status)) return 'passed'
  if (isDeliveryFailureStatus(status)) return 'failed'
  if (status !== 'pending' && status !== 'queued' && ACTIVE_HISTORY_STATUSES.has(status)) {
    return 'live'
  }
  return 'pending'
}

function summarizeBatchSteps(batch: DeliveryBatch): OverviewStep[] {
  const seen = new Map<string, OverviewStep>()
  for (const node of batch.nodes) {
    const label =
      node.stage && node.stage !== 'barrier'
        ? (deliveryStageLabels[node.stage] ?? node.name)
        : node.name
    if (!label) continue
    const nextState = resolveStepState(node.status)
    const prev = seen.get(label)
    if (!prev) {
      seen.set(label, { key: label, label, state: nextState })
    } else if (nextState === 'failed' || (nextState === 'live' && prev.state !== 'failed')) {
      seen.set(label, { key: label, label, state: nextState })
    } else if (nextState === 'passed' && prev.state === 'pending') {
      seen.set(label, { key: label, label, state: nextState })
    }
    if (seen.size >= 6) break
  }
  return [...seen.values()]
}

function historyRecord(
  entry: DeliveryExecutionHistoryEntry,
  names: Map<string, string>,
): OverviewRecord | undefined {
  const key = entry.kind + '/' + entry.id
  if (entry.batch) {
    const batch = entry.batch
    const completed = batch.nodes.filter((node) => isDeliveryReadyStatus(node.status)).length
    const applications = new Set(batch.targets.map(({ target }) => target.applicationId)).size
    return {
      key,
      title: batch.definition.name,
      description: [
        `${applications} 个应用 / ${batch.serviceCount} 个服务`,
        batch.nodes.length ? `${completed}/${batch.nodes.length} 节点完成` : '',
        batch.partialView ? '仅可见目标' : '',
      ]
        .filter(Boolean)
        .join(' · '),
      stage: [
        ...new Set(
          batch.nodes
            .filter(
              (node) =>
                node.status !== 'pending' &&
                node.status !== 'queued' &&
                ACTIVE_HISTORY_STATUSES.has(node.status),
            )
            .map(({ stage, name }) =>
              stage && stage !== 'barrier' ? (deliveryStageLabels[stage] ?? name) : name,
            )
            .filter(Boolean),
        ),
      ].join(' · '),
      status: batch.status,
      path: `/delivery/batches/${encodeURIComponent(batch.id)}`,
      batchSummary: batch,
      steps: summarizeBatchSteps(batch),
    }
  }
  if (entry.application) {
    const run = entry.application
    const nodes = run.nodeRuns?.length ? run.nodeRuns : run.steps
    const current = nodes.find(
      (node) => node.status !== 'pending' && ACTIVE_HISTORY_STATUSES.has(node.status),
    )
    const application =
      names.get(run.applicationId) ||
      (typeof run.metadata?.applicationName === 'string'
        ? run.metadata.applicationName
        : run.applicationId)
    return {
      key,
      title: run.workflowName,
      description: [application, run.deploymentName].filter(Boolean).join(' · '),
      stage: current?.name,
      status: run.status,
      path: run.deliveryBatchId
        ? `/delivery/batches/${encodeURIComponent(run.deliveryBatchId)}`
        : `/workflows/${encodeURIComponent(run.id)}`,
      runtimeKind: 'workflow',
      runtimeId: run.id,
      steps: nodes.slice(0, 6).map((node, index) => ({
        key: `${node.name}-${index}`,
        label: node.name,
        state: resolveStepState(node.status),
      })),
    }
  }
  if (entry.build) {
    const build = entry.build
    return {
      key,
      title: names.get(build.applicationId) || build.applicationId,
      description: ['构建', build.sourceSystem].filter(Boolean).join(' · '),
      status: build.status,
      path: `/builds/${encodeURIComponent(build.id)}`,
      runtimeKind: 'build',
      runtimeId: build.id,
    }
  }
}

function taskRecord(task: ExecutionTask): OverviewRecord {
  return {
    key: task.id,
    title: task.taskKind,
    description: [task.providerKind, task.targetKind].filter(Boolean).join(' · '),
    status: task.status,
    path: `/delivery/execution-tasks/${encodeURIComponent(task.id)}`,
    runtimeKind: 'execution_task',
    runtimeId: task.id,
  }
}

function recordStatusTagProps(status: string, statusLabel?: string) {
  const waitingForRunner = status === 'waiting_execution'
  return {
    value: waitingForRunner
      ? 'checking'
      : APPROVAL_HISTORY_STATUSES.has(status)
        ? 'warning'
        : status,
    label:
      statusLabel ??
      (waitingForRunner
        ? deliveryStatusLabels.waiting_execution
        : APPROVAL_HISTORY_STATUSES.has(status)
          ? '待审批'
          : undefined),
  }
}

function InlinePipelineSteps({ steps }: { steps?: OverviewStep[] }) {
  if (!steps?.length) return null
  return (
    <div className="soha-delivery-pipe" aria-label="阶段进度">
      {steps.map((step, index) => (
        <span key={step.key} className="soha-delivery-pipe__segment">
          <span className={`soha-delivery-pipe__step is-${step.state}`}>
            <i className="soha-delivery-pipe__dot" aria-hidden="true">
              {step.state === 'passed'
                ? '✓'
                : step.state === 'failed'
                  ? '!'
                  : step.state === 'live'
                    ? '●'
                    : ''}
            </i>
            <span>{step.label}</span>
          </span>
          {index < steps.length - 1 ? (
            <span className="soha-delivery-pipe__conn" aria-hidden="true" />
          ) : null}
        </span>
      ))}
    </div>
  )
}

function OverviewRecords({
  records,
  active = false,
  actionVariant = 'inspect',
  inspectedKey,
  onInspect,
}: {
  records: OverviewRecord[]
  active?: boolean
  actionVariant?: 'inspect' | 'waiting' | 'recent'
  inspectedKey?: string
  onInspect: (record: OverviewRecord) => void
}) {
  return (
    <div className="soha-delivery-overview-records" data-active={active}>
      {records.map((record) => {
        const { key, title, description, stage, status, statusLabel, path, steps } = record
        const context = [description, active ? undefined : stage].filter(Boolean).join(' · ')
        const tagProps = recordStatusTagProps(status, statusLabel)
        const isChosen = inspectedKey === `record:${key}`
        const mainContent = (
          <>
            <span className="soha-delivery-overview-record-main">
              <strong title={active ? title : undefined}>{title}</strong>
              {context ? <small>{context}</small> : null}
              {active && stage ? (
                <small className="soha-delivery-overview-stage" title={stage}>
                  <span>当前阶段</span> {stage}
                </small>
              ) : null}
            </span>
            <span className="soha-delivery-overview-record__meta">
              <StatusTag value={tagProps.value} label={tagProps.label} />
              {actionVariant === 'waiting' ? (
                <span className="soha-delivery-line__cta">
                  {statusLabel === '阻塞' ? '查看排查' : '去审批'}
                </span>
              ) : null}
            </span>
          </>
        )

        return (
          <article
            key={key}
            className={
              active
                ? `soha-delivery-run-card${isChosen ? ' is-chosen' : ''}`
                : `soha-delivery-line-row${isChosen ? ' is-chosen' : ''}`
            }
          >
            <div className="soha-delivery-overview-row">
              {path ? (
                <Link className="soha-delivery-overview-record" to={path}>
                  {mainContent}
                </Link>
              ) : (
                <div className="soha-delivery-overview-record">{mainContent}</div>
              )}
              <Button
                type="text"
                size="small"
                className="soha-delivery-overview-row__inspect soha-icon-trigger"
                icon={<AnimatedIcon name="panel-right" />}
                aria-label={`速览 ${title}`}
                onClick={() => onInspect(record)}
              />
            </div>
            {active ? <InlinePipelineSteps steps={steps} /> : null}
          </article>
        )
      })}
    </div>
  )
}

function QueryState({
  queries,
  label,
}: {
  queries: Array<Pick<UseQueryResult, 'isLoading' | 'isError' | 'refetch'>>
  label: string
}) {
  const failed = queries.filter((query) => query.isError)
  if (failed.length) {
    return (
      <ManagementState
        bordered={false}
        compact
        kind="error"
        title={label + '加载失败'}
        actions={
          <Button onClick={() => failed.forEach((query) => void query.refetch())}>重试</Button>
        }
      />
    )
  }
  return queries.some((query) => query.isLoading) ? (
    <ManagementState bordered={false} compact kind="loading" />
  ) : null
}

function SectionLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link className="soha-delivery-section-link soha-icon-trigger" to={to}>
      {children} <AnimatedIcon name="arrow-right" />
    </Link>
  )
}

interface StatTile {
  key: string
  label: string
  value: number | string
  helper?: ReactNode
  tone?: 'default' | 'link' | 'warning' | 'success'
  to?: string
}

export function DeliveryOverviewPage() {
  const navigate = useNavigate()
  const [viewMode, setViewMode] = useState<'business' | 'stream'>('business')
  const [inspected, setInspected] = useState<OverviewInspected>(null)

  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data
  const canViewApplications = hasPermission(snapshot, 'delivery.applications.view')
  const canViewServices = hasPermission(snapshot, 'delivery.application-services.view')
  const canViewEnvironments = hasPermission(snapshot, 'delivery.application-environments.view')
  const canViewBoard = hasPermission(snapshot, 'delivery.release-board.view')
  const canViewBundles = hasPermission(snapshot, 'delivery.release-bundles.view')
  const canViewTasks = hasPermission(snapshot, 'delivery.execution-tasks.view')
  const canViewWorkflows = hasPermission(snapshot, 'delivery.workflows.view')
  const canViewHistory = canViewWorkflows || canViewApplications
  const useTaskHistory = !canViewHistory && canViewTasks

  const applications = useQuery(deliveryQueries.applications.list(canViewApplications))
  const visibleApps = canViewApplications ? (readableQueryData(applications) ?? []) : []
  const environments = useQuery(
    deliveryQueries.environments.list(canViewEnvironments && !canViewBoard),
  )
  const board = useQuery(deliveryQueries.releaseBoard.list({ enabled: canViewBoard }))
  const bundles = useQuery(
    deliveryQueries.releaseBundles.list({ enabled: canViewBundles && !canViewApplications }),
  )
  const tasks = useQuery(deliveryQueries.executionTasks.list({ enabled: useTaskHistory }))
  const active = useQuery(
    deliveryQueries.executionHistory({ status: 'running', limit: 6 }, canViewHistory),
  )
  const approval = useQuery(
    deliveryQueries.executionHistory({ status: 'approval', limit: 6 }, canViewWorkflows),
  )
  const recent = useQuery(
    deliveryQueries.executionHistory({ status: 'all', limit: 24 }, canViewHistory),
  )

  useInlineApiError(
    applications.isError ? applications.error : (applications.failureReason ?? null),
  )
  useInlineApiError(
    environments.isError ? environments.error : (environments.failureReason ?? null),
  )
  useInlineApiError(board.isError ? board.error : (board.failureReason ?? null))
  useInlineApiError(bundles.isError ? bundles.error : (bundles.failureReason ?? null))
  useInlineApiError(tasks.isError ? tasks.error : (tasks.failureReason ?? null))
  useInlineApiError(active.isError ? active.error : (active.failureReason ?? null))
  useInlineApiError(approval.isError ? approval.error : (approval.failureReason ?? null))
  useInlineApiError(recent.isError ? recent.error : (recent.failureReason ?? null))

  const names = new Map(visibleApps.map(({ id, name }) => [id, name]))
  const visibleTasks = useTaskHistory ? (readableQueryData(tasks) ?? []) : []
  const activeRecords = canViewHistory
    ? (readableQueryData(active)?.items ?? []).flatMap((entry) => historyRecord(entry, names) ?? [])
    : visibleTasks
        .filter((task) => ACTIVE_TASK_STATUSES.has(task.status))
        .slice(0, 6)
        .map(taskRecord)
  const blocked = canViewBoard
    ? (readableQueryData(board) ?? []).filter(
        (entry) => releaseBoardQualitySignal(entry).value === 'blocked',
      )
    : []
  const waitingRecords: OverviewRecord[] = [
    ...(canViewWorkflows
      ? (readableQueryData(approval)?.items ?? []).flatMap(
          (entry) => historyRecord(entry, names) ?? [],
        )
      : []),
    ...blocked.slice(0, 6).map((entry) => ({
      key: entry.applicationEnvironmentId,
      title: entry.applicationName,
      description: entry.environmentName || entry.environmentKey || entry.environmentId,
      status: 'failed',
      statusLabel: '阻塞',
      path: `/delivery/analysis?applicationEnvironmentId=${encodeURIComponent(entry.applicationEnvironmentId)}`,
    })),
  ]
  const ongoingKeys = new Set([...activeRecords, ...waitingRecords].map(({ key }) => key))
  const recentRecords = canViewHistory
    ? (readableQueryData(recent)?.items ?? [])
        .flatMap((entry) => {
          const record = historyRecord(entry, names)
          return record &&
            !ongoingKeys.has(record.key) &&
            !ACTIVE_HISTORY_STATUSES.has(record.status)
            ? [
                {
                  ...record,
                  description: [record.description, formatDateTime(entry.createdAt)]
                    .filter(Boolean)
                    .join(' · '),
                },
              ]
            : []
        })
        .slice(0, 6)
    : visibleTasks
        .filter(
          (task) =>
            !ACTIVE_TASK_STATUSES.has(task.status) && !APPROVAL_HISTORY_STATUSES.has(task.status),
        )
        .sort((a, b) => (b.updatedAt || b.createdAt).localeCompare(a.updatedAt || a.createdAt))
        .slice(0, 6)
        .map(taskRecord)

  const metricQueries: Array<Pick<UseQueryResult, 'isLoading' | 'isError' | 'refetch'>> = []
  const statTiles: StatTile[] = []

  if (canViewApplications) {
    metricQueries.push(applications)
    const serviceCounts = visibleApps.map((app) => app.serviceCount)
    const totalServices =
      canViewServices &&
      applications.isSuccess &&
      serviceCounts.every((count) => typeof count === 'number')
        ? serviceCounts.reduce((total, count) => total + (count ?? 0), 0)
        : undefined
    statTiles.push({
      key: 'apps',
      label: '应用',
      value: applications.isSuccess ? visibleApps.length : '—',
      helper: canViewServices ? (
        <span className="soha-delivery-stat-sub">
          服务<span>{totalServices ?? '—'}</span>
        </span>
      ) : (
        '当前可见受管应用'
      ),
      to: '/applications',
    })
  }
  if (canViewBoard) {
    metricQueries.push(board)
    const clusters = (board.data ?? []).flatMap((entry) =>
      (entry.targets ?? []).map((target) => target.clusterId).filter(Boolean),
    )
    statTiles.push({
      key: 'clusters',
      label: '发布目标涉及集群',
      value: board.isSuccess ? new Set(clusters).size : '—',
      helper: '发布目标集群分布',
      to: '/release-board',
    })
  }
  if (canViewEnvironments && !canViewBoard) {
    metricQueries.push(environments)
    statTiles.push({
      key: 'environments',
      label: '环境绑定',
      value: environments.isSuccess ? environments.data.length : '—',
      helper: '已配置交付环境',
    })
  }
  if (canViewBundles && !canViewApplications) {
    metricQueries.push(bundles)
    statTiles.push({
      key: 'bundles',
      label: '版本包',
      value: bundles.isSuccess ? bundles.data.length : '—',
      helper: '不可变交付制品',
    })
  }

  const showExecutions = canViewHistory || useTaskHistory
  const showWaiting = canViewWorkflows || canViewBoard
  if (showExecutions) {
    statTiles.push({
      key: 'running',
      label: '正在运行',
      value: activeRecords.length,
      helper: '流水线与批次活动',
      tone: 'link',
      to: canViewHistory ? '/release-board?view=active' : '/delivery/execution-tasks',
    })
  }
  if (showWaiting) {
    statTiles.push({
      key: 'waiting',
      label: '待处理',
      value: waitingRecords.length,
      helper: waitingRecords.length > 0 ? '需审批放行或排查阻塞' : '暂无审批阻塞项',
      tone: waitingRecords.length > 0 ? 'warning' : 'success',
      to: canViewBoard ? '/delivery/analysis' : undefined,
    })
  }

  const state = permissionQuery.isError ? (
    <ManagementState
      kind="error"
      actions={<Button onClick={() => void permissionQuery.refetch()}>重试</Button>}
    />
  ) : permissionQuery.isLoading ? (
    <ManagementState kind="loading" />
  ) : null
  const waitingQueries = [...(canViewWorkflows ? [approval] : []), ...(canViewBoard ? [board] : [])]
  const activeQuery = canViewHistory ? active : tasks
  const recentQuery = canViewHistory ? recent : tasks

  const boardEntries = canViewBoard ? (readableQueryData(board) ?? []) : []

  const inspectedKey =
    inspected?.kind === 'record'
      ? `record:${inspected.record.key}`
      : inspected?.kind === 'board'
        ? `board:${inspected.entry.applicationEnvironmentId}`
        : undefined

  const inspectedTitle =
    inspected?.kind === 'record'
      ? inspected.record.title
      : inspected?.kind === 'board'
        ? `${inspected.entry.applicationName} · ${inspected.entry.environmentName || inspected.entry.environmentKey || inspected.entry.environmentId}`
        : undefined

  const inspectedFullPath =
    inspected?.kind === 'record'
      ? inspected.record.path
      : inspected?.kind === 'board'
        ? `/applications/${encodeURIComponent(inspected.entry.applicationId)}?applicationEnvironmentId=${encodeURIComponent(inspected.entry.applicationEnvironmentId)}`
        : undefined

  return (
    <div className="soha-page soha-delivery-overview-page">
      <h1 className="soha-delivery-overview-heading">持续交付总览</h1>
      <div className="soha-delivery-overview-bar">
        <div className="soha-delivery-overview-bar__left">
          <Segmented
            value={viewMode}
            onChange={(value) => setViewMode(value === 'stream' ? 'stream' : 'business')}
            options={[
              { value: 'business', label: '业务概览' },
              { value: 'stream', label: '流线预览' },
            ]}
          />
        </div>
        <Space size={8} wrap>
          {canViewBoard ? (
            <Link to="/release-board">
              <Button>发布看板</Button>
            </Link>
          ) : canViewTasks ? (
            <Link to="/delivery/execution-tasks">
              <Button>查看执行任务</Button>
            </Link>
          ) : null}
          {canViewApplications ? (
            <Link to="/applications">
              <Button type="primary" icon={<AnimatedIcon name="layout-grid" />}>
                应用中心
              </Button>
            </Link>
          ) : null}
        </Space>
      </div>

      {state ??
        (!showExecutions && !showWaiting && !statTiles.length ? (
          <ManagementState kind="no-permission" />
        ) : (
          <>
            {activeQuery.isError ? <QueryState queries={[activeQuery]} label="运行记录" /> : null}
            {waitingQueries.some((q) => q.isError) ? (
              <QueryState queries={waitingQueries} label="待处理记录" />
            ) : null}
            {metricQueries.some((query) => query.isError) ? (
              <QueryState queries={metricQueries} label="部分统计" />
            ) : null}

            {viewMode === 'stream' ? (
              <Suspense
                fallback={<ManagementState compact kind="loading" title="正在加载流线视图" />}
              >
                <DeliveryStreamView
                  board={boardEntries}
                  canViewBoard={canViewBoard}
                  onInspectBoardEntry={(entry) => setInspected({ kind: 'board', entry })}
                />
              </Suspense>
            ) : (
              <div className="soha-delivery-overview-stack">
                {statTiles.length ? (
                  <div className="soha-delivery-overview-stats" role="list">
                    {statTiles.map((tile) => {
                      const inner = (
                        <>
                          <span className="soha-delivery-stat-tile__label">{tile.label}</span>
                          <strong
                            className={`soha-delivery-stat-tile__value is-${tile.tone ?? 'default'}`}
                          >
                            {tile.value}
                          </strong>
                          {tile.helper ? (
                            <span className="soha-delivery-stat-tile__helper">{tile.helper}</span>
                          ) : null}
                        </>
                      )
                      return tile.to ? (
                        <Link
                          key={tile.key}
                          role="listitem"
                          className="soha-delivery-stat-tile is-link"
                          to={tile.to}
                        >
                          {inner}
                        </Link>
                      ) : (
                        <div key={tile.key} role="listitem" className="soha-delivery-stat-tile">
                          {inner}
                        </div>
                      )
                    })}
                  </div>
                ) : null}

                {showExecutions || showWaiting ? (
                  <div
                    className="soha-delivery-overview-panels"
                    data-paired={showExecutions && showWaiting}
                  >
                    {showExecutions ? (
                      <Card
                        size="small"
                        className="soha-overview-panel-card"
                        title={<h2 className="soha-delivery-overview-panel-heading">正在运行</h2>}
                        extra={
                          <SectionLink
                            to={
                              canViewHistory
                                ? '/release-board?view=active'
                                : '/delivery/execution-tasks'
                            }
                          >
                            查看进行中
                          </SectionLink>
                        }
                      >
                        <QueryState queries={[activeQuery]} label="运行记录" />
                        {activeRecords.length ? (
                          <OverviewRecords
                            records={activeRecords}
                            active
                            inspectedKey={inspectedKey}
                            onInspect={(record) => setInspected({ kind: 'record', record })}
                          />
                        ) : activeQuery.isSuccess ? (
                          <ManagementState
                            bordered={false}
                            compact
                            kind="empty"
                            title="暂无正在运行的记录"
                          />
                        ) : null}
                      </Card>
                    ) : null}
                    {showWaiting ? (
                      <Card
                        size="small"
                        className="soha-overview-panel-card"
                        title={<h2 className="soha-delivery-overview-panel-heading">待处理</h2>}
                        extra={<span className="soha-delivery-overview-scope">审批与阻塞门禁</span>}
                      >
                        <QueryState queries={waitingQueries} label="待处理记录" />
                        {waitingRecords.length ? (
                          <OverviewRecords
                            records={waitingRecords}
                            actionVariant="waiting"
                            inspectedKey={inspectedKey}
                            onInspect={(record) => setInspected({ kind: 'record', record })}
                          />
                        ) : waitingQueries.every((query) => query.isSuccess) ? (
                          <ManagementState
                            bordered={false}
                            compact
                            kind="empty"
                            title="暂无审批或阻塞待处理"
                          />
                        ) : null}
                      </Card>
                    ) : null}
                  </div>
                ) : null}

                {showExecutions ? (
                  <Card
                    size="small"
                    className="soha-overview-panel-card"
                    title={<h2 className="soha-delivery-overview-panel-heading">最近执行</h2>}
                    extra={
                      <SectionLink
                        to={
                          canViewHistory
                            ? '/release-board?view=recent'
                            : '/delivery/execution-tasks'
                        }
                      >
                        查看执行记录
                      </SectionLink>
                    }
                  >
                    <QueryState queries={[recentQuery]} label="执行记录" />
                    {recentRecords.length ? (
                      <OverviewRecords
                        records={recentRecords}
                        actionVariant="recent"
                        inspectedKey={inspectedKey}
                        onInspect={(record) => setInspected({ kind: 'record', record })}
                      />
                    ) : recentQuery.isSuccess ? (
                      <ManagementState
                        bordered={false}
                        compact
                        kind="empty"
                        title="近期记录中暂无已结束的执行"
                      />
                    ) : null}
                  </Card>
                ) : null}
              </div>
            )}
          </>
        ))}

      <SplitInspector
        open={Boolean(inspected)}
        width={440}
        destroyOnHidden
        title={inspectedTitle}
        onOpenFull={inspectedFullPath ? () => navigate(inspectedFullPath) : undefined}
        onClose={() => setInspected(null)}
        dataTestId="delivery-overview-inspector"
      >
        {inspected?.kind === 'record' ? (
          inspected.record.runtimeKind && inspected.record.runtimeId ? (
            <Suspense fallback={<ManagementState compact kind="loading" />}>
              <RuntimeDetailContent
                kind={inspected.record.runtimeKind}
                recordId={inspected.record.runtimeId}
                embedded
              />
            </Suspense>
          ) : inspected.record.batchSummary ? (
            <Space orientation="vertical" size={14} style={{ width: '100%' }}>
              <Descriptions size="small" column={1} bordered>
                <Descriptions.Item label="交付批次">
                  {inspected.record.batchSummary.definition.name}
                </Descriptions.Item>
                <Descriptions.Item label="当前状态">
                  <StatusTag
                    value={
                      recordStatusTagProps(inspected.record.status, inspected.record.statusLabel)
                        .value
                    }
                    label={
                      recordStatusTagProps(inspected.record.status, inspected.record.statusLabel)
                        .label
                    }
                  />
                </Descriptions.Item>
                <Descriptions.Item label="摘要">
                  {inspected.record.description || '—'}
                </Descriptions.Item>
                <Descriptions.Item label="节点数">
                  {inspected.record.batchSummary.nodes.length}
                </Descriptions.Item>
              </Descriptions>
              <InlinePipelineSteps steps={inspected.record.steps} />
            </Space>
          ) : (
            <Descriptions size="small" column={1} bordered>
              <Descriptions.Item label="名称">{inspected.record.title}</Descriptions.Item>
              <Descriptions.Item label="状态">
                <StatusTag
                  value={
                    recordStatusTagProps(inspected.record.status, inspected.record.statusLabel)
                      .value
                  }
                  label={
                    recordStatusTagProps(inspected.record.status, inspected.record.statusLabel)
                      .label
                  }
                />
              </Descriptions.Item>
              <Descriptions.Item label="详情">
                {inspected.record.description || '—'}
              </Descriptions.Item>
            </Descriptions>
          )
        ) : inspected?.kind === 'board' ? (
          <Space orientation="vertical" size={14} style={{ width: '100%' }}>
            <Descriptions size="small" column={1} bordered>
              <Descriptions.Item label="应用">{inspected.entry.applicationName}</Descriptions.Item>
              <Descriptions.Item label="环境">
                {inspected.entry.environmentName ||
                  inspected.entry.environmentKey ||
                  inspected.entry.environmentId}
              </Descriptions.Item>
              <Descriptions.Item label="质量信号">
                <StatusTag
                  value={releaseBoardQualitySignal(inspected.entry).value ?? 'default'}
                  label={releaseBoardQualitySignal(inspected.entry).label}
                />
              </Descriptions.Item>
              <Descriptions.Item label="受管目标数">
                {inspected.entry.targets?.length ?? 0}
              </Descriptions.Item>
              <Descriptions.Item label="最新工作流">
                {inspected.entry.latestWorkflow?.status ?? '—'}
              </Descriptions.Item>
              <Descriptions.Item label="最新执行任务">
                {inspected.entry.latestExecutionTask?.status ?? '—'}
              </Descriptions.Item>
            </Descriptions>
            <Link
              to={`/delivery/analysis?applicationEnvironmentId=${encodeURIComponent(inspected.entry.applicationEnvironmentId)}`}
            >
              <Button block>前往阻塞分析工作台</Button>
            </Link>
          </Space>
        ) : null}
      </SplitInspector>
    </div>
  )
}
