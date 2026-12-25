import type { ApplicationServiceDirectoryItem } from '@opensoha/contracts/gen/ts/sohaapi'
import { useState, type ReactNode } from 'react'
import { Button, Card, Segmented, Typography } from 'antd'
import './service-cards.css'
import { AnimatedIcon } from '@/components/animated-icon'
import { AdminTable } from '@/components/admin-table'
import { ManagementState } from '@/components/management-list'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { tableColumnPresets } from '@/utils/table-columns'
import type {
  ApplicationRuntimeWorkload,
  DeliveryApplicationBindingSummary,
  WorkflowRun,
} from '../types'
import { WorkflowProgress } from './delivery-progress'
import type { ServiceSlot } from './service-slot-projection'
import { serviceReadiness, serviceWorkflow } from './service-workflow'
import { ServiceSlotBadge } from './workspace-shell'

export type ServiceCard = {
  id: string
  name: string
  kind: string
  service?: ApplicationServiceDirectoryItem
  workloads: ApplicationRuntimeWorkload[]
}

export function ServiceWorkflowCard({
  service,
  environmentId,
  binding,
  workloads,
  runs,
  canView,
  state = 'ready',
  onSelectStage,
}: {
  service?: ApplicationServiceDirectoryItem
  environmentId: string
  binding?: Pick<
    DeliveryApplicationBindingSummary,
    'latestWorkflow' | 'targets' | 'workflowTemplate'
  >
  workloads: ApplicationRuntimeWorkload[]
  runs?: WorkflowRun[]
  canView: boolean
  state?: 'ready' | 'loading' | 'error'
  onSelectStage: (runId: string, stageKey: string) => void
}) {
  const run: WorkflowRun | undefined = serviceWorkflow(
    service,
    environmentId,
    binding,
    workloads,
    runs,
  )
  return (
    <section className="soha-service-workflow" aria-label="当前服务工作流">
      <div className="soha-service-workflow__heading">
        <Typography.Text strong>当前工作流</Typography.Text>
        {canView && state === 'ready' && (run || binding?.workflowTemplate) ? (
          <StatusTag value={run?.status || 'default'} label={run ? undefined : '暂无可归属记录'} />
        ) : null}
      </div>
      {!canView ? (
        <Typography.Text type="secondary">无工作流查看权限</Typography.Text>
      ) : state !== 'ready' ? (
        <Typography.Text type="secondary">
          {state === 'loading' ? '正在读取工作流' : '工作流读取失败，请刷新重试'}
        </Typography.Text>
      ) : binding?.workflowTemplate || run ? (
        <>
          <Typography.Text type="secondary">
            {run?.workflowName || binding?.workflowTemplate?.name}
          </Typography.Text>
          <WorkflowProgress
            binding={{ latestWorkflow: run, workflowTemplate: binding?.workflowTemplate }}
            onSelectStage={onSelectStage}
          />
        </>
      ) : (
        <Typography.Text type="secondary">未配置工作流</Typography.Text>
      )}
    </section>
  )
}

export function ServiceCards({
  cards,
  statusFor,
  runtimeReady,
  canConfigure,
  onSelect,
  onConfigure,
  refreshAction,
  renderMatrix,
  search,
  onSearchChange,
  totalCount,
  selectedServiceId,
  serviceSlots,
  slotCounts,
  matrixActive = false,
  onMatrixActiveChange,
  refreshing = false,
  onRefresh,
}: {
  refreshAction?: ReactNode
  renderMatrix?: () => ReactNode
  search?: string
  onSearchChange?: (value: string) => void
  totalCount?: number
  selectedServiceId?: string
  serviceSlots?: Map<string, ServiceSlot>
  slotCounts?: { local: number; reference: number; unconfigured: number; unknown: number }
  matrixActive?: boolean
  onMatrixActiveChange?: (active: boolean) => void
  refreshing?: boolean
  onRefresh?: () => void
  cards: ServiceCard[]
  statusFor: (
    items: ApplicationRuntimeWorkload[],
    serviceId?: string,
  ) => { tone: string; label: string }
  runtimeReady: boolean
  canConfigure: boolean
  onSelect: (id: string) => void
  onConfigure: (id: string) => void
}) {
  const [localLayout, setLocalLayout] = useState<string>('cards')
  const isControlledMatrix = onMatrixActiveChange !== undefined
  const layout = isControlledMatrix
    ? matrixActive
      ? 'matrix'
      : localLayout === 'matrix'
        ? 'cards'
        : localLayout
    : localLayout
  const handleLayoutChange = (next: string) => {
    if (next === 'matrix') {
      onMatrixActiveChange?.(true)
      setLocalLayout('matrix')
    } else {
      onMatrixActiveChange?.(false)
      setLocalLayout(next)
    }
  }
  const items = cards.map((card) => ({
    card,
    slot: serviceSlots?.get(card.id),
    status: statusFor(card.workloads, card.service?.id),
    readiness: runtimeReady ? serviceReadiness(card.workloads) : undefined,
  }))
  const identity = (card: ServiceCard) => (
    <button
      type="button"
      className="soha-service-card__identity"
      title={card.name}
      onClick={(event) => {
        event.stopPropagation()
        onSelect(card.id)
      }}
    >
      <AnimatedIcon name="blocks" />
      <strong>{card.name}</strong>
    </button>
  )
  const buildAction = (card: ServiceCard) =>
    card.service && canConfigure ? (
      <Button
        size="small"
        onClick={(event) => {
          event.stopPropagation()
          onConfigure(card.id)
        }}
      >
        构建与更新
      </Button>
    ) : null
  type Item = (typeof items)[number]
  const columns = [
    { key: 'service', title: '服务', render: (_: unknown, { card }: Item) => identity(card) },
    {
      key: 'type',
      title: '类型',
      render: (_: unknown, { card, slot }: Item) => (
        <span className="soha-service-card__tags">
          <MetadataTag label={card.kind} />
          <ServiceSlotBadge slot={slot} />
        </span>
      ),
    },
    {
      key: 'status',
      title: '运行状态',
      render: (_: unknown, { status }: Item) => (
        <StatusTag value={status.tone} label={status.label} />
      ),
    },
    {
      key: 'ready',
      title: '实例就绪',
      render: (_: unknown, { readiness }: Item) =>
        readiness ? `${readiness.ready} / ${readiness.desired}` : '待观测',
    },
    {
      ...tableColumnPresets.action,
      key: 'actions',
      title: '操作',
      render: (_: unknown, { card }: Item) => (
        <TableRowActionMenu
          targetLabel={card.name}
          items={[
            card.service && canConfigure
              ? {
                  key: 'configure',
                  label: '构建与更新',
                  icon: <AnimatedIcon name="rocket" />,
                  onClick: () => onConfigure(card.id),
                }
              : null,
          ]}
        />
      ),
    },
  ]
  const viewSwitch = (
    <Segmented
      aria-label="服务显示方式"
      value={layout}
      onChange={handleLayoutChange}
      options={[
        { label: '卡片', value: 'cards' },
        { label: '列表', value: 'list' },
        ...(renderMatrix ? [{ label: '矩阵', value: 'matrix' }] : []),
      ]}
    />
  )
  const slotSummary = slotCounts ? (
    <Typography.Text type="secondary" className="soha-service-slot-summary" aria-label="当前环境服务目标统计">
      本地 {slotCounts.local} · 引用 {slotCounts.reference} · 未配置 {slotCounts.unconfigured}
      {slotCounts.unknown ? ` · 待核对 ${slotCounts.unknown}` : ''}
    </Typography.Text>
  ) : null
  const displayTotal = totalCount ?? cards.length
  return (
    <section className="soha-service-overview-grid" aria-label="服务总览">
      {onSearchChange ? (
        <WorkbenchListToolbar
          className="soha-service-catalog__toolbar"
          search={{
            value: search ?? '',
            onChange: onSearchChange,
            placeholder: '搜索服务名称或类型',
            ariaLabel: '搜索服务',
          }}
          summary={
            <span className="soha-service-catalog__summary" id="service-catalog-heading">
              <Typography.Text type="secondary">
                {cards.length === displayTotal ? `${cards.length} 个服务` : `${cards.length} / ${displayTotal}`}
              </Typography.Text>
              {slotSummary}
            </span>
          }
          onRefresh={onRefresh}
          refreshing={refreshing}
          refreshLabel="刷新当前环境"
          actions={
            <>
              {viewSwitch}
              {!onRefresh ? refreshAction : null}
            </>
          }
        />
      ) : (
        <div className="soha-service-catalog__toolbar">
          <strong id="service-catalog-heading">
            服务清单 <Typography.Text type="secondary">{cards.length} 个服务</Typography.Text>
          </strong>
          <div className="soha-service-catalog__actions">
            {viewSwitch}
            {refreshAction}
          </div>
        </div>
      )}
      <div
        className="soha-service-catalog__scroll"
        role="region"
        aria-labelledby="service-catalog-heading"
        tabIndex={cards.length ? 0 : undefined}
      >
        {!cards.length ? (
          <ManagementState
            compact
            kind="empty"
            title="没有匹配的服务"
            description="调整名称或服务类型关键词。"
          />
        ) : layout === 'cards' ? (
          <div className="soha-service-card-grid" role="list" aria-label="服务卡片">
            {items.map(({ card, slot, status, readiness }) => {
              const selected = Boolean(selectedServiceId && selectedServiceId === card.id)
              return (
                <Card
                  key={card.id}
                  className={`soha-service-card soha-service-card--compact${selected ? ' is-selected' : ''}`}
                  classNames={{ body: 'soha-service-card__body' }}
                  role="listitem"
                  aria-label={`服务 ${card.name}`}
                  aria-current={selected ? 'true' : undefined}
                  onClick={() => onSelect(card.id)}
                >
                  <div className="soha-service-card__heading">
                    {identity(card)}
                    <StatusTag value={status.tone} label={status.label} />
                  </div>
                  <div className="soha-service-card__tags">
                    <MetadataTag label={card.kind} />
                    <ServiceSlotBadge slot={slot} />
                  </div>
                  <div className="soha-service-catalog__footer">
                    <span>
                      <small>实例就绪</small>
                      <strong>
                        {readiness ? `${readiness.ready} / ${readiness.desired}` : '待观测'}
                      </strong>
                    </span>
                    {buildAction(card)}
                  </div>
                </Card>
              )
            })}
          </div>
        ) : layout === 'matrix' && renderMatrix ? (
          renderMatrix()
        ) : (
          <AdminTable
            columns={columns}
            dataSource={items}
            rowKey={(item: Item) => item.card.id}
            pagination={false}
            enableColumnSelection={false}
            rowClassName={(item: Item) =>
              selectedServiceId && selectedServiceId === item.card.id ? 'is-selected' : ''
            }
            onRow={(item: Item) => ({
              onClick: () => onSelect(item.card.id),
              style: { cursor: 'pointer' },
            })}
            scroll={{ x: 620 }}
          />
        )}
      </div>
    </section>
  )
}
