import { AnimatedIcon } from '@/components/animated-icon'
import type { TableColumnsType, TabsProps } from 'antd'
import { Button, Card, Select, Space, Spin, Tabs, Typography } from 'antd'
import type { ReactNode } from 'react'
import { AdminTable } from '@/components/admin-table'
import { MetadataTag } from '@/components/status-tag'
import {
  ManagementKeywordField,
  ManagementQueryActions,
  ManagementQueryField,
  ManagementQueryPanel,
  ManagementRefreshButton,
  ManagementTableToolbar,
} from '@/components/management-list'
import type { GatewayTabKey, LLMCallLog, LLMModelRoute, LLMUpstream } from '../types'
import {
  relayProviderKindOptions,
  relayUpstreamStatusOptions,
  resolveUpstreamHealth,
} from '../types'

const { Text } = Typography

export interface GatewayRelaySectionProps {
  activeTab: GatewayTabKey
  onTabChange: (tab: GatewayTabKey) => void
  onViewCallLogs: () => void
  defaultModelTab?: ReactNode
  metrics: {
    requests: string
    successRate: string
    failure: string
    ttfb: string
    ttft: string
    duration: string
    tokensPerSecond: string
    cacheHit: string
    cacheRead: string
    cacheWrite: string
  }
  ranking: Array<{ key: string; count: number }>
  metricsLoading: boolean
  metricsFetching: boolean
  modelCallsLoading: boolean
  modelCallsFetching: boolean
  onRefreshMetrics: () => void
  recentErrors: LLMCallLog[]
  recentErrorColumns: TableColumnsType<LLMCallLog>
  canRelayView: boolean
  canRelayCreate: boolean
  upstreamColumns: TableColumnsType<LLMUpstream>
  upstreams: LLMUpstream[]
  allUpstreams: LLMUpstream[]
  upstreamsLoading: boolean
  upstreamsFetching: boolean
  upstreamFilter: string
  upstreamProviderFilter: string
  upstreamStatusFilter: string
  onUpstreamFilterChange: (value: string) => void
  onUpstreamProviderFilterChange: (value: string) => void
  onUpstreamStatusFilterChange: (value: string) => void
  onResetUpstreams: () => void
  onRefreshUpstreams: () => void
  onCreateUpstream: () => void
  modelRouteColumns: TableColumnsType<LLMModelRoute>
  modelRoutes: LLMModelRoute[]
  allModelRoutes: LLMModelRoute[]
  modelRoutesLoading: boolean
  modelRoutesFetching: boolean
  modelRouteFilter: string
  modelRouteProviderFilter: string
  modelRouteUpstreamFilter: string
  onModelRouteFilterChange: (value: string) => void
  onModelRouteProviderFilterChange: (value: string) => void
  onModelRouteUpstreamFilterChange: (value: string) => void
  onResetModelRoutes: () => void
  onRefreshModelRoutes: () => void
  onCreateModelRoute: () => void
  expandedErrorRowRender: (record: LLMCallLog) => ReactNode
}

export function GatewayRelaySection(props: GatewayRelaySectionProps) {
  const upstreamOptions = props.allUpstreams.map((item) => ({
    label: `${item.name} (${item.id})`,
    value: item.id,
  }))

  const upstreamHealthStates = props.allUpstreams.map(resolveUpstreamHealth)
  const upstreamHealthyCount = upstreamHealthStates.filter(
    (item) => item.category === 'healthy',
  ).length
  const upstreamUntestedCount = upstreamHealthStates.filter(
    (item) => item.category === 'untested',
  ).length
  const upstreamDisabledCount = upstreamHealthStates.filter(
    (item) => item.category === 'disabled',
  ).length
  const upstreamIssueCount = upstreamHealthStates.filter(
    (item) => item.category === 'issue',
  ).length

  const routeEnabledCount = props.allModelRoutes.filter((item) => item.enabled).length
  const routeDisabledCount = props.allModelRoutes.length - routeEnabledCount

  const rankingTotal = props.ranking.reduce((sum, item) => sum + item.count, 0)
  const rankingMax = props.ranking.reduce((max, item) => Math.max(max, item.count), 0)
  const hasUpstreamFilters = Boolean(
    props.upstreamFilter || props.upstreamProviderFilter || props.upstreamStatusFilter,
  )
  const hasRouteFilters = Boolean(
    props.modelRouteFilter || props.modelRouteProviderFilter || props.modelRouteUpstreamFilter,
  )

  const items: NonNullable<TabsProps['items']> = [
    ...(props.canRelayView
      ? [
          {
            key: 'relay',
            label: '概览与监控',
            children: (
              <div className="soha-gateway-relay-view">
                <div className="soha-gateway-kpi-grid">
                  <div className="soha-gateway-kpi-card">
                    <span className="soha-gateway-kpi-card__label">今日请求</span>
                    <strong className="soha-gateway-kpi-card__value">
                      {props.metrics.requests}
                    </strong>
                    <span className="soha-gateway-kpi-card__meta">
                      成功率 {props.metrics.successRate} · 失败 {props.metrics.failure}
                    </span>
                  </div>
                  <div className="soha-gateway-kpi-card">
                    <span className="soha-gateway-kpi-card__label">平均耗时</span>
                    <strong className="soha-gateway-kpi-card__value">
                      {props.metrics.duration}
                    </strong>
                    <span className="soha-gateway-kpi-card__meta">
                      TTFB {props.metrics.ttfb} · TTFT {props.metrics.ttft}
                    </span>
                  </div>
                  <div className="soha-gateway-kpi-card">
                    <span className="soha-gateway-kpi-card__label">生成吞吐</span>
                    <strong className="soha-gateway-kpi-card__value">
                      {props.metrics.tokensPerSecond}
                    </strong>
                    <span className="soha-gateway-kpi-card__meta">tokens / sec 平均速率</span>
                  </div>
                  <div className="soha-gateway-kpi-card">
                    <span className="soha-gateway-kpi-card__label">Prompt 缓存</span>
                    <strong className="soha-gateway-kpi-card__value">
                      {props.metrics.cacheHit}
                    </strong>
                    <span className="soha-gateway-kpi-card__meta">
                      读 {props.metrics.cacheRead} · 写 {props.metrics.cacheWrite} tokens
                    </span>
                  </div>
                </div>

                <section className="soha-gateway-ranking-card" aria-label="模型调用排行">
                  <div className="soha-gateway-ranking-card__head">
                    <Text strong>模型调用排行</Text>
                    <Space size={8} wrap>
                      <Button
                        size="small"
                        type="link"
                        onClick={() => props.onTabChange('upstreams')}
                      >
                        上游 {props.allUpstreams.length}
                      </Button>
                      <Button
                        size="small"
                        type="link"
                        onClick={() => props.onTabChange('model-routes')}
                      >
                        路由 {routeEnabledCount}/{props.allModelRoutes.length}
                      </Button>
                      <ManagementRefreshButton
                        aria-label="刷新模型监控"
                        size="small"
                        tooltip="刷新监控数据"
                        loading={props.metricsFetching || props.modelCallsFetching}
                        onClick={props.onRefreshMetrics}
                      />
                    </Space>
                  </div>
                  {props.metricsLoading ? (
                    <div className="soha-gateway-ranking-card__empty">
                      <Spin size="small" />
                    </div>
                  ) : props.ranking.length === 0 ? (
                    <div className="soha-gateway-ranking-card__empty">
                      <Text type="secondary">今日暂无模型调用记录</Text>
                    </div>
                  ) : (
                    <div className="soha-gateway-ranking-list">
                      {props.ranking.slice(0, 8).map((item, index) => {
                        const widthPct =
                          rankingMax > 0 ? Math.max(6, (item.count / rankingMax) * 100) : 0
                        const sharePct =
                          rankingTotal > 0
                            ? `${Math.round((item.count / rankingTotal) * 100)}%`
                            : '0%'
                        return (
                          <div className="soha-gateway-ranking-row" key={item.key}>
                            <span className="soha-gateway-ranking-row__rank">{index + 1}</span>
                            <MetadataTag label={item.key} />
                            <div className="soha-gateway-ranking-row__track" aria-hidden="true">
                              <span
                                className="soha-gateway-ranking-row__fill"
                                style={{ width: `${widthPct}%` }}
                              />
                            </div>
                            <span className="soha-gateway-ranking-row__count">
                              {item.count.toLocaleString()} 次 · {sharePct}
                            </span>
                          </div>
                        )
                      })}
                    </div>
                  )}
                </section>

                <Card
                  size="small"
                  className="soha-management-panel-card soha-management-panel-card--table"
                  title={`最近异常调用（${props.recentErrors.length}）`}
                  extra={
                    <Space size={4}>
                      <ManagementRefreshButton
                        aria-label="刷新最近异常调用"
                        size="small"
                        tooltip="刷新异常调用"
                        loading={props.metricsFetching || props.modelCallsFetching}
                        onClick={props.onRefreshMetrics}
                      />
                      <Button
                        size="small"
                        type="link"
                        icon={<AnimatedIcon name="arrow-right" />}
                        iconPlacement="end"
                        onClick={props.onViewCallLogs}
                      >
                        全部调用日志
                      </Button>
                    </Space>
                  }
                >
                  <AdminTable
                    enableColumnSelection={false}
                    rowKey="id"
                    tableSize="small"
                    columns={props.recentErrorColumns}
                    dataSource={props.recentErrors}
                    loading={props.metricsLoading || props.modelCallsLoading}
                    pagination={false}
                    scroll={{ x: 900 }}
                    expandable={{ expandedRowRender: props.expandedErrorRowRender }}
                  />
                </Card>
              </div>
            ),
          },
          {
            key: 'upstreams',
            label: '上游服务',
            children: (
              <div className="soha-gateway-flat-section">
                <ManagementQueryPanel
                  collapsible={false}
                  onFinish={props.onRefreshUpstreams}
                  actions={
                    <ManagementQueryActions
                      disabledReset={!hasUpstreamFilters}
                      loading={props.upstreamsFetching}
                      onReset={props.onResetUpstreams}
                    />
                  }
                >
                  <ManagementKeywordField
                    placeholder="搜索上游名称 / ID / 模型"
                    value={props.upstreamFilter}
                    onChange={props.onUpstreamFilterChange}
                  />
                  <ManagementQueryField label="协议类型" width={180}>
                    <Select
                      allowClear
                      aria-label="按协议类型筛选上游"
                      placeholder="全部协议"
                      options={relayProviderKindOptions}
                      value={props.upstreamProviderFilter || undefined}
                      onChange={(value) => props.onUpstreamProviderFilterChange(value ?? '')}
                    />
                  </ManagementQueryField>
                  <ManagementQueryField label="状态" width={150}>
                    <Select
                      allowClear
                      aria-label="按状态筛选上游"
                      placeholder="全部状态"
                      options={relayUpstreamStatusOptions}
                      value={props.upstreamStatusFilter || undefined}
                      onChange={(value) => props.onUpstreamStatusFilterChange(value ?? '')}
                    />
                  </ManagementQueryField>
                </ManagementQueryPanel>
                <AdminTable
                  shellClassName="soha-management-table-shell"
                  columnSettingIconOnly
                  columnSettingPlacement="header"
                  enableDensity
                  onRefresh={props.onRefreshUpstreams}
                  refreshing={props.upstreamsFetching}
                  rowKey="id"
                  tableSize="small"
                  title={
                    <span className="soha-table-header-summary">
                      共 {props.allUpstreams.length} · 正常 {upstreamHealthyCount}
                      {upstreamUntestedCount > 0 ? ` · 未检测 ${upstreamUntestedCount}` : ''} ·
                      异常/降级 {upstreamIssueCount} · 已停用 {upstreamDisabledCount}
                    </span>
                  }
                  columns={props.upstreamColumns}
                  dataSource={props.upstreams}
                  loading={props.upstreamsLoading}
                  scroll={{ x: 1360 }}
                  headerExtra={
                    <ManagementTableToolbar>
                      <Button
                        type="primary"
                        icon={<AnimatedIcon name="plus" />}
                        disabled={!props.canRelayCreate}
                        onClick={props.onCreateUpstream}
                      >
                        新增上游
                      </Button>
                    </ManagementTableToolbar>
                  }
                />
              </div>
            ),
          },
          {
            key: 'model-routes',
            label: '模型路由',
            children: (
              <div className="soha-gateway-flat-section">
                <ManagementQueryPanel
                  collapsible={false}
                  onFinish={props.onRefreshModelRoutes}
                  actions={
                    <ManagementQueryActions
                      disabledReset={!hasRouteFilters}
                      loading={props.modelRoutesFetching}
                      onReset={props.onResetModelRoutes}
                    />
                  }
                >
                  <ManagementKeywordField
                    placeholder="搜索对外模型 / 上游模型"
                    value={props.modelRouteFilter}
                    onChange={props.onModelRouteFilterChange}
                  />
                  <ManagementQueryField label="协议类型" width={180}>
                    <Select
                      allowClear
                      aria-label="按协议类型筛选路由"
                      placeholder="全部协议"
                      options={relayProviderKindOptions}
                      value={props.modelRouteProviderFilter || undefined}
                      onChange={(value) => props.onModelRouteProviderFilterChange(value ?? '')}
                    />
                  </ManagementQueryField>
                  <ManagementQueryField label="目标上游" width={220}>
                    <Select
                      allowClear
                      showSearch={{ optionFilterProp: 'label' }}
                      aria-label="按目标上游筛选路由"
                      placeholder="全部上游"
                      options={upstreamOptions}
                      value={props.modelRouteUpstreamFilter || undefined}
                      onChange={(value) => props.onModelRouteUpstreamFilterChange(value ?? '')}
                    />
                  </ManagementQueryField>
                </ManagementQueryPanel>
                <AdminTable
                  shellClassName="soha-management-table-shell"
                  columnSettingIconOnly
                  columnSettingPlacement="header"
                  enableDensity
                  onRefresh={props.onRefreshModelRoutes}
                  refreshing={props.modelRoutesFetching}
                  rowKey="id"
                  tableSize="small"
                  title={
                    <span className="soha-table-header-summary">
                      共 {props.allModelRoutes.length} · 已启用 {routeEnabledCount} · 已停用{' '}
                      {routeDisabledCount}
                    </span>
                  }
                  columns={props.modelRouteColumns}
                  dataSource={props.modelRoutes}
                  loading={props.modelRoutesLoading}
                  scroll={{ x: 1280 }}
                  headerExtra={
                    <ManagementTableToolbar>
                      <Button
                        type="primary"
                        icon={<AnimatedIcon name="plus" />}
                        disabled={!props.canRelayCreate}
                        onClick={props.onCreateModelRoute}
                      >
                        新增路由
                      </Button>
                    </ManagementTableToolbar>
                  }
                />
              </div>
            ),
          },
        ]
      : []),
    ...(props.defaultModelTab
      ? [
          {
            key: 'default-model',
            label: '默认模型',
            children: props.defaultModelTab,
          },
        ]
      : []),
  ]

  return (
    <Tabs
      activeKey={props.activeTab}
      className="soha-resource-tabs"
      onChange={(key) => props.onTabChange(key as GatewayTabKey)}
      destroyOnHidden
      items={items}
    />
  )
}
