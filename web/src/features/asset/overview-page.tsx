import { useQuery } from '@tanstack/react-query'
import { Button, Skeleton, Typography } from 'antd'
import { Link } from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementRefreshButton, ManagementState } from '@/components/management-list'
import {
  OverviewHeroCard,
  OverviewSectionBar,
  type SpatialTelemetryNode,
} from '@/components/overview-visuals'
import { ReadFeedback } from '@/components/request-feedback'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { ANOMALY_KIND_LABELS, labelOf } from './labels'
import { assetQueries } from './queries'
import { formatMoneyCents } from './types'
import './asset.css'

const { Text } = Typography

export function AssetOverviewPage() {
  const overviewQuery = useQuery(assetQueries.overview())
  const anomaliesQuery = useQuery(assetQueries.anomalies())
  const stats = overviewQuery.data
  const anomalies = anomaliesQuery.data ?? []

  if (overviewQuery.isLoading && !stats) {
    return (
      <div className="soha-page soha-overview-page soha-asset-overview-page" data-testid="asset-overview-page">
        <Skeleton active paragraph={{ rows: 8 }} />
      </div>
    )
  }

  const totalAssets = stats?.totalAssets ?? 0
  const inStock = stats?.inStockCount ?? 0
  const assigned = stats?.assignedCount ?? 0
  const borrowed = stats?.borrowedCount ?? 0
  const idle = stats?.idleCount ?? 0
  const inRepair = stats?.inRepairCount ?? 0
  const openAudits = stats?.openAuditCount ?? 0
  const pendingRequests = stats?.pendingRequestCount ?? 0
  const pendingSignoffs = stats?.pendingSignoffCount ?? 0
  const overdueBorrows = stats?.overdueBorrowCount ?? 0
  const expiringWarranties = stats?.expiringWarrantyCount ?? 0
  const expiringLeases = stats?.expiringLeaseCount ?? 0
  const utilizationRatio = totalAssets > 0 ? (assigned + borrowed) / totalAssets : 0

  const telemetryNodes: SpatialTelemetryNode[] = [
    {
      id: 'asset-registry',
      label: `ASSETS · ${totalAssets}`,
      title: '统一资产台账',
      metric: `在库 ${inStock} / 领用 ${assigned} / 借出 ${borrowed}`,
      status: 'primary',
      path: '/assets/fixed',
    },
    {
      id: 'asset-discovery',
      label: `DISCOVERY · ${anomalies.length}`,
      title: '终端发现与对账',
      metric: anomalies.length > 0 ? `${anomalies.length} 项核对异常` : '终端台账一致',
      status: anomalies.length > 0 ? 'warning' : 'healthy',
      path: '/assets/discovery',
    },
    {
      id: 'asset-requests',
      label: `FLOW · ${pendingRequests + pendingSignoffs}`,
      title: '流转与审批中心',
      metric: `待审批 ${pendingRequests} / 待签收 ${pendingSignoffs}`,
      status: pendingRequests + pendingSignoffs > 0 ? 'warning' : 'healthy',
      path: '/assets/requests',
    },
    {
      id: 'asset-audits',
      label: `AUDIT · ${openAudits}`,
      title: '四轨盘点任务',
      metric: openAudits > 0 ? `${openAudits} 项盘点进行中` : '当前无进行中盘点',
      status: openAudits > 0 ? 'primary' : 'healthy',
      path: '/assets/audits',
    },
    {
      id: 'asset-contracts',
      label: `LEASE · ${expiringLeases}`,
      title: '合同与租赁治理',
      metric: `30天到期合同 ${expiringLeases} / 保修 ${expiringWarranties}`,
      status: expiringLeases > 0 || overdueBorrows > 0 ? 'critical' : 'healthy',
      path: '/assets/contracts',
    },
  ]

  const governanceItems = [
    {
      key: 'pending-requests',
      label: '待审批 / 待履行工单',
      count: pendingRequests,
      tone: pendingRequests > 0 ? 'warning' : 'unknown',
      to: '/assets/requests',
    },
    {
      key: 'pending-signoffs',
      label: '待员工手写签收',
      count: pendingSignoffs,
      tone: pendingSignoffs > 0 ? 'online' : 'unknown',
      to: '/assets/requests?status=pending_signoff',
    },
    {
      key: 'overdue-borrows',
      label: '逾期未归还借用',
      count: overdueBorrows,
      tone: overdueBorrows > 0 ? 'error' : 'unknown',
      to: '/assets/requests',
    },
    {
      key: 'expiring-warranty',
      label: '30 天内到期保修',
      count: expiringWarranties,
      tone: expiringWarranties > 0 ? 'warning' : 'unknown',
      to: '/assets/fixed',
    },
    {
      key: 'expiring-lease',
      label: '30 天内到期合同 / 租赁',
      count: expiringLeases,
      tone: expiringLeases > 0 ? 'warning' : 'unknown',
      to: '/assets/contracts',
    },
  ]

  const refreshAll = () => {
    void overviewQuery.refetch()
    void anomaliesQuery.refetch()
  }

  return (
    <div className="soha-page soha-overview-page soha-asset-overview-page" data-testid="asset-overview-page">
      <ReadFeedback query={overviewQuery} label="资产总览" />
      <ReadFeedback query={anomaliesQuery} label="终端核对异常" />
      <div className="soha-overview-bento-top">
        <OverviewHeroCard
          variant="governance"
          eyebrowIcon={<AnimatedIcon name="package" />}
          eyebrowLabel="在册资产总数"
          value={totalAssets}
          valueSuffix="件受管资产"
          detailDrawerTitle="资产治理与财务指标明细"
          extraTopRight={
            <ManagementRefreshButton
              aria-label="刷新资产总览"
              loading={overviewQuery.isFetching || anomaliesQuery.isFetching}
              tooltip="刷新资产总览"
              onClick={refreshAll}
            />
          }
          kpis={[
            {
              key: 'purchase',
              label: '资产原值合计',
              value: formatMoneyCents(stats?.totalPurchaseCents, stats?.financialRedacted),
            },
            {
              key: 'net-value',
              label: '估算净值合计',
              value: formatMoneyCents(stats?.totalNetValueCents, stats?.financialRedacted),
            },
            {
              key: 'lease',
              label: '月度租赁支出',
              value: formatMoneyCents(stats?.monthlyLeaseCents, stats?.financialRedacted),
            },
          ]}
          segments={[
            { key: 'in_stock', label: '在库', value: inStock, tone: 'primary' },
            { key: 'assigned', label: '领用中', value: assigned, tone: 'success' },
            { key: 'borrowed', label: '借出中', value: borrowed, tone: 'primary' },
            { key: 'idle', label: '闲置', value: idle, tone: 'warning' },
            { key: 'in_repair', label: '维修中', value: inRepair, tone: 'danger' },
          ]}
          embeddedPods={[
            {
              key: 'items',
              icon: <AnimatedIcon name="box" />,
              label: '在库 / 领用',
              value: `${inStock} / ${assigned}`,
              helper: `闲置 ${idle} · 维修 ${inRepair}`,
              to: '/assets/fixed',
              ariaLabel: '进入资产台账',
            },
            {
              key: 'requests',
              icon: <AnimatedIcon name="clipboard-list" />,
              label: '待审批与待签收',
              value: pendingRequests + pendingSignoffs,
              helper: `待审批 ${pendingRequests} · 待签收 ${pendingSignoffs}`,
              tone: pendingRequests + pendingSignoffs > 0 ? 'warning' : 'default',
              to: '/assets/requests',
              ariaLabel: '查看流转工单',
            },
            {
              key: 'audits',
              icon: <AnimatedIcon name="qr-code" />,
              label: '进行中盘点',
              value: openAudits,
              helper: openAudits > 0 ? '存在活跃盘点任务' : '当前无活跃任务',
              to: '/assets/audits',
              ariaLabel: '查看盘点任务',
            },
            {
              key: 'contracts',
              icon: <AnimatedIcon name="calendar-clock" />,
              label: '30 天到期合同 / 保修',
              value: expiringLeases + expiringWarranties,
              helper: `合同 ${expiringLeases} · 保修 ${expiringWarranties}`,
              tone: expiringLeases > 0 ? 'warning' : 'default',
              to: '/assets/contracts',
              ariaLabel: '查看合同与租赁',
            },
          ]}
          telemetryNodes={telemetryNodes}
          graphicDeck={[
            {
              key: 'asset-utilization-rings',
              kind: 'rings',
              title: '资产在用与盘点光谱环',
              subtitle: '覆盖实物、IT 终端与租借设备',
              actionLabel: '资产台账',
              actionTo: '/assets/fixed',
              centerValue: `${Math.round(utilizationRatio * 100)}%`,
              centerLabel: '在用率',
              rings: [
                {
                  key: 'assigned',
                  label: '领用中资产',
                  value: assigned,
                  ratio: totalAssets > 0 ? assigned / totalAssets : 0,
                  tone: 'success',
                  to: '/assets/fixed',
                },
                {
                  key: 'in-stock',
                  label: '可用库存',
                  value: inStock,
                  ratio: totalAssets > 0 ? inStock / totalAssets : 0,
                  tone: 'primary',
                  to: '/assets/fixed',
                },
                {
                  key: 'idle',
                  label: '闲置待调拨',
                  value: idle,
                  ratio: totalAssets > 0 ? idle / totalAssets : 0,
                  tone: idle > 0 ? 'warning' : 'neutral',
                  to: '/assets/fixed',
                },
                {
                  key: 'repair',
                  label: '维修中设备',
                  value: inRepair,
                  ratio: totalAssets > 0 ? inRepair / totalAssets : 0,
                  tone: inRepair > 0 ? 'danger' : 'neutral',
                },
              ],
            },
            {
              key: 'asset-state-spectrum',
              kind: 'spectrum',
              title: '资产状态分布频谱',
              subtitle: '按使用与维护维度汇总',
              actionLabel: '流转工单',
              actionTo: '/assets/requests',
              bars: [
                { key: 'assigned', label: '领用中', value: assigned, tone: 'success' },
                { key: 'in-stock', label: '在库', value: inStock, tone: 'primary' },
                { key: 'borrowed', label: '借出中', value: borrowed, tone: 'primary' },
                { key: 'idle', label: '闲置', value: idle, tone: 'warning' },
                { key: 'in-repair', label: '维修中', value: inRepair, tone: 'danger' },
              ],
            },
            {
              key: 'asset-risk-radar',
              kind: 'radar',
              title: '待处理风险与异常雷达',
              subtitle: `${anomalies.length} 项终端核对异常`,
              actionLabel: '发现池',
              actionTo: '/assets/discovery',
              emptyLabel: '当前暂无终端与台账异常',
              blips: anomalies.slice(0, 4).map((item, idx) => {
                const highRisk = item.severity === 'critical' || item.severity === 'high'
                return {
                  key: `${item.kind}-${item.assetId ?? idx}`,
                  label: item.assetCode || labelOf(ANOMALY_KIND_LABELS, item.kind),
                  badge: highRisk ? '高' : '中',
                  tone: highRisk ? ('danger' as const) : ('warning' as const),
                  to: '/assets/discovery',
                }
              }),
            },
          ]}
          ctaLabel="进入资产台账"
          ctaTo="/assets/fixed"
          ctaAriaLabel="进入资产台账"
        >
          <div className="soha-asset-priority-grid">
            <section className="soha-asset-panel">
              <OverviewSectionBar
                title="待处理治理事项"
                extra={
                  <Link to="/assets/requests">
                    <Button type="link">查看工单</Button>
                  </Link>
                }
              />
              <div className="soha-asset-list">
                {governanceItems.map((item) => (
                  <Link key={item.key} to={item.to} className="soha-asset-list-row">
                    <Text>{item.label}</Text>
                    <div className="soha-asset-list-row__meta">
                      <StatusTag value={item.tone} label={String(item.count)} />
                      <AnimatedIcon name="chevron-right" />
                    </div>
                  </Link>
                ))}
              </div>
            </section>

            <section className="soha-asset-panel">
              <OverviewSectionBar
                title="终端核对异常"
                extra={
                  <Link to="/assets/discovery">
                    <Button type="link">去核对</Button>
                  </Link>
                }
              />
              {anomalies.length === 0 ? (
                <ManagementState
                  bordered={false}
                  compact
                  kind="empty"
                  title="暂无核对异常"
                  description="当前 Soha Connect 终端上报信息与资产台账一致。"
                />
              ) : (
                <div className="soha-asset-list">
                  {anomalies.slice(0, 5).map((item, idx) => {
                    const highRisk = item.severity === 'critical' || item.severity === 'high'
                    return (
                      <Link
                        key={`${item.kind}-${item.assetId ?? idx}`}
                        to="/assets/discovery"
                        className="soha-asset-list-row"
                      >
                        <div className="soha-asset-list-row__main">
                          <Text ellipsis>{item.summary}</Text>
                        </div>
                        <div className="soha-asset-list-row__meta">
                          <MetadataTag
                            label={labelOf(ANOMALY_KIND_LABELS, item.kind)}
                            tone={highRisk ? 'orange' : 'gold'}
                          />
                          <StatusTag
                            value={highRisk ? 'error' : 'warning'}
                            label={highRisk ? '高风险' : '待复核'}
                          />
                        </div>
                      </Link>
                    )
                  })}
                </div>
              )}
            </section>
          </div>
        </OverviewHeroCard>
      </div>
    </div>
  )
}
