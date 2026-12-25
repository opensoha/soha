import { ContextFeedback } from '@/components/context-feedback'
import { lazy, Suspense, type ReactNode } from 'react'
import { AnimatedIcon } from '@/components/animated-icon'
import type { TableColumnsType, TabsProps } from 'antd'
import { Button, Card, Descriptions, Select, Space, Tabs } from 'antd'
import { AdminTable } from '@/components/admin-table'
import {
  ManagementKeywordField,
  ManagementQueryActions,
  ManagementQueryField,
  ManagementQueryPanel,
  ManagementState,
  ManagementTableToolbar,
} from '@/components/management-list'
import { StatusTag } from '@/components/status-tag'
import type {
  AIClient,
  AccessPolicy,
  ApprovalFilterState,
  ApprovalRequest,
  GatewayManifest,
  GatewayTabKey,
  GovernanceFinding,
  GovernanceHealthCheck,
  GovernanceMetricCount,
  GovernanceRecommendationAction,
  GovernanceRedactionRow,
  GovernanceStatus,
  GovernanceTokenFindingRow,
  SkillBinding,
  ToolGrant,
} from '../types'
import { compactList, formatDateTime } from '../presentation'
import {
  governanceApprovalQueueRows,
  governanceCoverageRows,
  governanceRedactionRows,
  governanceRiskCountTags,
  governanceTokenFindingRows,
  governanceWindowOptions,
} from '../types'

const GatewayPoliciesSection = lazy(() =>
  import('./policies').then((module) => ({ default: module.GatewayPoliciesSection })),
)
const GatewayApprovalsSection = lazy(() =>
  import('./approvals').then((module) => ({ default: module.GatewayApprovalsSection })),
)

export interface GatewayGovernanceSectionProps {
  activeTab: GatewayTabKey
  onTabChange: (tab: GatewayTabKey) => void
  manifestTab?: ReactNode
  canCreateGrants: boolean
  canCreatePolicies: boolean
  canCreateSkills: boolean
  grantColumns: TableColumnsType<ToolGrant>
  grants: ToolGrant[]
  grantsLoading: boolean
  grantsFetching?: boolean
  grantFilter: string
  onGrantFilterChange: (value: string) => void
  onRefreshGrants: () => void
  onCreateGrant: () => void
  policyColumns: TableColumnsType<AccessPolicy>
  policies: AccessPolicy[]
  policiesLoading: boolean
  policiesFetching?: boolean
  policyFilter: string
  onPolicyFilterChange: (value: string) => void
  onRefreshPolicies: () => void
  onCreatePolicy: () => void
  bindingColumns: TableColumnsType<SkillBinding>
  bindings: SkillBinding[]
  bindingsLoading: boolean
  bindingsFetching?: boolean
  bindingFilter: string
  onBindingFilterChange: (value: string) => void
  onRefreshBindings: () => void
  onCreateBinding: () => void
  governanceStatus?: GovernanceStatus
  governanceLoading: boolean
  governanceFetching: boolean
  governanceWindowHours: string
  onGovernanceWindowChange: (value: string) => void
  onRefreshGovernance: () => void
  governanceHealthColumns: TableColumnsType<GovernanceHealthCheck>
  governanceCoverageColumns: TableColumnsType<ReturnType<typeof governanceCoverageRows>[number]>
  governanceFindingColumns: TableColumnsType<GovernanceFinding>
  governanceMetricColumns: TableColumnsType<GovernanceMetricCount>
  governanceRedactionColumns: TableColumnsType<GovernanceRedactionRow>
  governanceQueueColumns: TableColumnsType<ReturnType<typeof governanceApprovalQueueRows>[number]>
  governanceTokenFindingColumns: TableColumnsType<GovernanceTokenFindingRow>
  governanceRecommendationColumns: TableColumnsType<GovernanceRecommendationAction>
  approvalColumns: TableColumnsType<ApprovalRequest>
  approvals: ApprovalRequest[]
  approvalsLoading: boolean
  approvalsFetching?: boolean
  approvalFilters: ApprovalFilterState
  clients: AIClient[]
  manifest?: GatewayManifest
  onApprovalFiltersChange: (filters: ApprovalFilterState) => void
  onRefreshApprovals: () => void
  expandedApprovalRowRender: (record: ApprovalRequest) => React.ReactNode
}

export function GatewayGovernanceSection(props: GatewayGovernanceSectionProps) {
  const status = props.governanceStatus

  const items: NonNullable<TabsProps['items']> = [
    ...(props.manifestTab
      ? [
          {
            key: 'manifest',
            label: '能力清单',
            children: props.manifestTab,
          },
        ]
      : []),
    {
      key: 'grants',
      label: '工具授权',
      children: (
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          <ManagementQueryPanel
            collapsible={false}
            onFinish={props.onRefreshGrants}
            actions={
              <ManagementQueryActions
                disabledReset={!props.grantFilter}
                loading={props.grantsFetching}
                onReset={() => props.onGrantFilterChange('')}
              />
            }
          >
            <ManagementKeywordField
              placeholder="搜索主体 / 客户端 / 工具名称"
              value={props.grantFilter}
              onChange={props.onGrantFilterChange}
            />
          </ManagementQueryPanel>
          <AdminTable
            shellClassName="soha-management-table-shell"
            columnSettingIconOnly
            columnSettingPlacement="header"
            enableDensity
            onRefresh={props.onRefreshGrants}
            refreshing={props.grantsFetching}
            rowKey="id"
            tableSize="small"
            columns={props.grantColumns}
            dataSource={props.grants}
            loading={props.grantsLoading}
            scroll={{ x: 1000 }}
            headerExtra={
              <ManagementTableToolbar>
                <Button
                  type="primary"
                  icon={<AnimatedIcon name="plus" />}
                  disabled={!props.canCreateGrants}
                  onClick={props.onCreateGrant}
                >
                  新增授权
                </Button>
              </ManagementTableToolbar>
            }
          />
        </Space>
      ),
    },
    {
      key: 'policies',
      label: '访问策略',
      children: (
        <Suspense fallback={null}>
          <GatewayPoliciesSection
            columns={props.policyColumns}
            policies={props.policies}
            loading={props.policiesLoading}
            fetching={props.policiesFetching}
            canCreate={props.canCreatePolicies}
            filter={props.policyFilter}
            onFilterChange={props.onPolicyFilterChange}
            onRefresh={props.onRefreshPolicies}
            onCreate={props.onCreatePolicy}
          />
        </Suspense>
      ),
    },
    {
      key: 'bindings',
      label: '技能绑定',
      children: (
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          <ManagementQueryPanel
            collapsible={false}
            onFinish={props.onRefreshBindings}
            actions={
              <ManagementQueryActions
                disabledReset={!props.bindingFilter}
                loading={props.bindingsFetching}
                onReset={() => props.onBindingFilterChange('')}
              />
            }
          >
            <ManagementKeywordField
              placeholder="搜索主体 / 技能 / 客户端"
              value={props.bindingFilter}
              onChange={props.onBindingFilterChange}
            />
          </ManagementQueryPanel>
          <AdminTable
            shellClassName="soha-management-table-shell"
            columnSettingIconOnly
            columnSettingPlacement="header"
            enableDensity
            onRefresh={props.onRefreshBindings}
            refreshing={props.bindingsFetching}
            rowKey="id"
            tableSize="small"
            columns={props.bindingColumns}
            dataSource={props.bindings}
            loading={props.bindingsLoading}
            scroll={{ x: 920 }}
            headerExtra={
              <ManagementTableToolbar>
                <Button
                  type="primary"
                  icon={<AnimatedIcon name="plus" />}
                  disabled={!props.canCreateSkills}
                  onClick={props.onCreateBinding}
                >
                  新增绑定
                </Button>
              </ManagementTableToolbar>
            }
          />
        </Space>
      ),
    },
    {
      key: 'governance',
      label: '治理状态',
      children: (
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          <ManagementQueryPanel
            collapsible={false}
            onFinish={props.onRefreshGovernance}
            actions={
              <ManagementQueryActions
                disabledReset={props.governanceWindowHours === '24'}
                loading={props.governanceFetching}
                onReset={() => props.onGovernanceWindowChange('24')}
              />
            }
          >
            <ManagementQueryField label="时间窗口" width={160}>
              <Select
                options={governanceWindowOptions}
                value={props.governanceWindowHours}
                onChange={(value) => props.onGovernanceWindowChange(String(value))}
              />
            </ManagementQueryField>
          </ManagementQueryPanel>
          {status ? (
            <>
              <Descriptions
                size="small"
                column={4}
                bordered
                items={[
                  {
                    key: 'status',
                    label: '健康状态',
                    children: <StatusTag value={status.health.status} />,
                  },
                  {
                    key: 'message',
                    label: '状态说明',
                    span: 2,
                    children: status.health.message || '-',
                  },
                  { key: 'window', label: '统计窗口', children: `${status.windowHours}h` },
                  {
                    key: 'generatedAt',
                    label: '生成时间',
                    children: formatDateTime(status.generatedAt),
                  },
                  { key: 'calls', label: '调用总数', children: status.metrics.totalCalls },
                  { key: 'success', label: '成功数', children: status.metrics.successCount },
                  { key: 'deny', label: '拒绝数', children: status.metrics.denyCount },
                  { key: 'failure', label: '失败数', children: status.metrics.failureCount },
                  {
                    key: 'pending',
                    label: '待审批',
                    children: status.approvals.pending,
                  },
                  {
                    key: 'approvalSla',
                    label: '审批 SLA',
                    children: `${status.approvals.overdue} 逾期 / ${status.approvals.dueSoon} 临期 / ${status.approvals.stalePending} 滞留`,
                  },
                  {
                    key: 'tokens',
                    label: '活跃密钥',
                    children: `${status.tokens.personalAccessTokens.active + status.tokens.serviceAccountTokens.active} / ${status.tokens.personalAccessTokens.total + status.tokens.serviceAccountTokens.total}`,
                  },
                  {
                    key: 'clients',
                    label: 'AI 客户端',
                    children: `${status.clients.active} 活跃 / ${status.clients.total} 总计`,
                  },
                ]}
              />
              <Descriptions
                size="small"
                column={4}
                bordered
                items={[
                  {
                    key: 'expiring',
                    label: '密钥到期',
                    children: `${status.tokens.expiredActive?.length ?? 0} 已过期 / ${status.tokens.expiringSoon?.length ?? 0} 即将过期`,
                  },
                  {
                    key: 'stale',
                    label: '密钥活跃度',
                    children: `${status.tokens.stale?.length ?? 0} 长期未用 / ${status.tokens.neverUsed?.length ?? 0} 从未使用`,
                  },
                  {
                    key: 'lastUsed',
                    label: '使用追踪',
                    children: <StatusTag value={status.tokens.lastUsedTrackingState} />,
                  },
                  {
                    key: 'clientApproval',
                    label: '客户端注册审批',
                    children: <StatusTag value={status.clients.registrationApproval} />,
                  },
                  {
                    key: 'riskCounts',
                    label: '风险分布',
                    span: 2,
                    children: compactList(governanceRiskCountTags(status.metrics.riskCounts), 4),
                  },
                  {
                    key: 'oldestPending',
                    label: '最早待审批',
                    children: status.approvals.oldestPendingRequestId
                      ? `${status.approvals.oldestPendingRequestId} / ${status.approvals.oldestPendingHours ?? 0}h`
                      : '-',
                  },
                  {
                    key: 'nextDue',
                    label: '最近截止',
                    children: status.approvals.nextDueRequestId
                      ? `${status.approvals.nextDueRequestId} / ${formatDateTime(status.approvals.nextDueAt)}`
                      : '-',
                  },
                  {
                    key: 'redactionHits',
                    label: '脱敏命中',
                    children: `${status.redaction?.totalMatches ?? 0} 次 / ${status.redaction?.auditsWithRedaction ?? 0} 条日志`,
                  },
                  {
                    key: 'redactionTargets',
                    label: '脱敏目标',
                    children: `${status.redaction?.inputAudits ?? 0} 输入 / ${status.redaction?.outputAudits ?? 0} 输出`,
                  },
                ]}
              />
              {status.recommendationActions?.length ? (
                <Card
                  size="small"
                  className="soha-management-panel-card soha-management-panel-card--table"
                  title={`推荐操作（${status.recommendationActions.length}）`}
                >
                  <AdminTable
                    enableColumnSelection={false}
                    rowKey={(record) =>
                      `${record.type}:${record.action}:${record.targetKind || ''}:${record.targetId || ''}`
                    }
                    tableSize="small"
                    columns={props.governanceRecommendationColumns}
                    dataSource={status.recommendationActions}
                    pagination={{ pageSize: 6 }}
                    scroll={{ x: 1120 }}
                  />
                </Card>
              ) : status.recommendations?.length ? (
                <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                  {status.recommendations.map((item) => (
                    <ContextFeedback key={item} type="warning" showIcon title={item} />
                  ))}
                </Space>
              ) : (
                <ContextFeedback type="success" showIcon title="AI Gateway 治理控制运行正常" />
              )}
              <Card
                size="small"
                className="soha-management-panel-card soha-management-panel-card--table"
                title={`健康检查（${status.health.checks?.length ?? 0}）`}
              >
                <AdminTable
                  enableColumnSelection={false}
                  rowKey="name"
                  tableSize="small"
                  columns={props.governanceHealthColumns}
                  dataSource={status.health.checks ?? []}
                  loading={props.governanceLoading}
                  pagination={false}
                  scroll={{ x: 860 }}
                />
              </Card>
              <div className="soha-gateway-models-grid">
                <Card
                  size="small"
                  className="soha-management-panel-card soha-management-panel-card--table"
                  title="策略覆盖"
                >
                  <AdminTable
                    enableColumnSelection={false}
                    rowKey="key"
                    tableSize="small"
                    columns={props.governanceCoverageColumns}
                    dataSource={governanceCoverageRows(status.policyCoverage)}
                    pagination={false}
                    scroll={{ x: 760 }}
                  />
                </Card>
                <Card
                  size="small"
                  className="soha-management-panel-card soha-management-panel-card--table"
                  title="脱敏命中"
                >
                  <AdminTable
                    enableColumnSelection={false}
                    rowKey="key"
                    tableSize="small"
                    columns={props.governanceRedactionColumns}
                    dataSource={governanceRedactionRows(status.redaction)}
                    pagination={false}
                    scroll={{ x: 820 }}
                  />
                </Card>
              </div>
              <Card
                size="small"
                className="soha-management-panel-card soha-management-panel-card--table"
                title="凭证风险"
              >
                <AdminTable
                  enableColumnSelection={false}
                  rowKey="key"
                  tableSize="small"
                  columns={props.governanceTokenFindingColumns}
                  dataSource={governanceTokenFindingRows(status.tokens)}
                  pagination={{ pageSize: 6 }}
                  scroll={{ x: 1160 }}
                />
              </Card>
              <Card
                size="small"
                className="soha-management-panel-card soha-management-panel-card--table"
                title="审批队列"
              >
                <AdminTable
                  enableColumnSelection={false}
                  rowKey="key"
                  tableSize="small"
                  columns={props.governanceQueueColumns}
                  dataSource={governanceApprovalQueueRows(status.approvals, status.clients)}
                  pagination={false}
                  scroll={{ x: 720 }}
                />
              </Card>
              <div className="soha-gateway-governance-grid">
                <Card
                  size="small"
                  className="soha-management-panel-card soha-management-panel-card--table"
                  title="高频工具"
                >
                  <AdminTable
                    enableColumnSelection={false}
                    rowKey="key"
                    tableSize="small"
                    columns={props.governanceMetricColumns}
                    dataSource={status.metrics.topTools ?? []}
                    pagination={false}
                  />
                </Card>
                <Card
                  size="small"
                  className="soha-management-panel-card soha-management-panel-card--table"
                  title="高频客户端"
                >
                  <AdminTable
                    enableColumnSelection={false}
                    rowKey="key"
                    tableSize="small"
                    columns={props.governanceMetricColumns}
                    dataSource={status.metrics.topAiClients ?? []}
                    pagination={false}
                  />
                </Card>
                <Card
                  size="small"
                  className="soha-management-panel-card soha-management-panel-card--table"
                  title="高频调用方"
                >
                  <AdminTable
                    enableColumnSelection={false}
                    rowKey="key"
                    tableSize="small"
                    columns={props.governanceMetricColumns}
                    dataSource={status.metrics.topActors ?? []}
                    pagination={false}
                  />
                </Card>
              </div>
              <Card
                size="small"
                className="soha-management-panel-card soha-management-panel-card--table"
                title={`异常记录（${status.anomalies?.length ?? 0}）`}
              >
                <AdminTable
                  enableColumnSelection={false}
                  rowKey={(record) =>
                    `${record.type}:${record.policyId || record.grantId || record.approvalRequestId || record.actorId || record.aiClientId || record.toolName || record.summary}`
                  }
                  tableSize="small"
                  columns={props.governanceFindingColumns}
                  dataSource={status.anomalies ?? []}
                  pagination={{ pageSize: 8 }}
                  scroll={{ x: 1180 }}
                />
              </Card>
            </>
          ) : (
            <Card
              size="small"
              className="soha-management-panel-card soha-management-panel-card--table"
              title="健康检查"
            >
              <AdminTable
                enableColumnSelection={false}
                rowKey="name"
                tableSize="small"
                columns={props.governanceHealthColumns}
                dataSource={[]}
                loading={props.governanceLoading}
                pagination={false}
                empty={
                  <ManagementState
                    bordered={false}
                    compact
                    title="暂无治理状态"
                    description="治理状态生成后会展示健康检查和建议动作。"
                  />
                }
              />
            </Card>
          )}
        </Space>
      ),
    },
    {
      key: 'approvals',
      label: '审批中心',
      children: (
        <Suspense fallback={null}>
          <GatewayApprovalsSection
            columns={props.approvalColumns}
            approvals={props.approvals}
            loading={props.approvalsLoading}
            fetching={props.approvalsFetching}
            filters={props.approvalFilters}
            clients={props.clients}
            manifest={props.manifest}
            expandedRowRender={props.expandedApprovalRowRender}
            onFiltersChange={props.onApprovalFiltersChange}
            onRefresh={props.onRefreshApprovals}
          />
        </Suspense>
      ),
    },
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
