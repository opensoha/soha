import { useEffect, useState, type ReactNode } from 'react'
import { AnimatedIcon } from '@/components/animated-icon'
import type { TableColumnsType, TabsProps } from 'antd'
import { Button, DatePicker, Input, Select, Space, Tabs } from 'antd'
import { AdminTable } from '@/components/admin-table'
import { SplitInspector } from '@/components/split-card-drawer'
import {
  ManagementQueryActions,
  ManagementQueryField,
  ManagementQueryPanel,
  ManagementQueryScope,
  ManagementState,
  ManagementTableToolbar,
} from '@/components/management-list'
import type {
  AIClient,
  AuditFilterState,
  GatewayAuditLog,
  GatewayManifest,
  GatewayTabKey,
  GatewayTimeRangeValue,
  LLMCallLog,
  LLMUpstream,
  ModelCallFilterState,
} from '../types'
import {
  auditActionOptions,
  auditResultOptions,
  gatewayTimeRangeQuery,
  relayCacheStatusOptions,
  relayCallStatusOptions,
  relayEndpointOptions,
  relayProviderKindOptions,
  riskLevelOptions,
} from '../types'

const { RangePicker } = DatePicker

export interface GatewayCallLogsSectionProps {
  activeTab: GatewayTabKey
  onTabChange: (tab: GatewayTabKey) => void
  showLogTabs?: boolean
  operationsCapacityTab?: ReactNode
  operationsEvidenceTab?: ReactNode
  columns: TableColumnsType<GatewayAuditLog>
  logs: GatewayAuditLog[]
  loading: boolean
  fetching?: boolean
  filters: AuditFilterState
  clients: AIClient[]
  manifest?: GatewayManifest
  expandedRowRender: (record: GatewayAuditLog) => React.ReactNode
  modelCallColumns: TableColumnsType<LLMCallLog>
  modelCalls: LLMCallLog[]
  modelCallsLoading: boolean
  modelCallsFetching: boolean
  modelCallFilters: ModelCallFilterState
  upstreams: LLMUpstream[]
  canAuditView?: boolean
  canRelayView: boolean
  expandedModelCallRowRender: (record: LLMCallLog) => React.ReactNode
  onModelCallFiltersChange: (filters: ModelCallFilterState) => void
  onRefreshModelCalls: () => void
  onFiltersChange: (filters: AuditFilterState) => void
  onRefresh: () => void
}

export function GatewayCallLogsSection({
  columns,
  activeTab,
  onTabChange,
  showLogTabs = true,
  operationsCapacityTab,
  operationsEvidenceTab,
  logs,
  loading,
  fetching,
  filters,
  clients: _clients,
  manifest,
  expandedRowRender,
  modelCallColumns,
  modelCalls,
  modelCallsLoading,
  modelCallsFetching,
  modelCallFilters,
  upstreams,
  canAuditView = true,
  canRelayView,
  expandedModelCallRowRender,
  onModelCallFiltersChange,
  onRefreshModelCalls,
  onFiltersChange,
  onRefresh,
}: GatewayCallLogsSectionProps) {
  const [modelRangeResetKey, setModelRangeResetKey] = useState(0)
  const [auditRangeResetKey, setAuditRangeResetKey] = useState(0)
  const [lastLogTab, setLastLogTab] = useState<'model-calls' | 'audit'>(() =>
    activeTab === 'audit' ? 'audit' : 'model-calls',
  )
  useEffect(() => {
    if (activeTab === 'model-calls' || activeTab === 'audit') {
      setLastLogTab(activeTab)
    }
  }, [activeTab])

  const toolOptions = manifest?.tools.map((item) => ({ label: item.name, value: item.name })) ?? []
  const upstreamOptions = upstreams.map((item) => ({
    label: `${item.name} (${item.id})`,
    value: item.id,
  }))
  const hasModelCallFilters = Boolean(
    modelCallFilters.actor ||
    modelCallFilters.tokenId ||
    modelCallFilters.publicModel ||
    modelCallFilters.upstreamId ||
    modelCallFilters.providerKind ||
    modelCallFilters.status ||
    modelCallFilters.endpoint ||
    modelCallFilters.cacheStatus ||
    modelCallFilters.from ||
    modelCallFilters.to,
  )
  const hasAuditFilters = Boolean(
    filters.actor ||
    filters.aiClientId ||
    filters.toolName ||
    filters.action ||
    filters.riskLevel ||
    filters.result ||
    filters.from ||
    filters.to,
  )

  const operationsItems: NonNullable<TabsProps['items']> = [
    ...(operationsCapacityTab
      ? [
          {
            key: 'operations',
            label: '容量与 SLO',
            children: operationsCapacityTab,
          },
        ]
      : []),
    ...(operationsEvidenceTab
      ? [
          {
            key: 'operations-evidence',
            label: '运维证据',
            children: operationsEvidenceTab,
          },
        ]
      : []),
  ]
  const hasOperations = operationsItems.length > 0
  const isOpsTab = activeTab === 'operations' || activeTab === 'operations-evidence'
  const opsDrawerOpen = showLogTabs && hasOperations && isOpsTab
  const activeOpsKey: GatewayTabKey =
    activeTab === 'operations-evidence' && operationsEvidenceTab
      ? 'operations-evidence'
      : operationsCapacityTab
        ? 'operations'
        : 'operations-evidence'

  if (!showLogTabs) {
    if (operationsItems.length === 1) {
      return <>{operationsItems[0].children}</>
    }
    return (
      <Tabs
        activeKey={activeOpsKey}
        className="soha-resource-tabs"
        onChange={(key) => onTabChange(key as GatewayTabKey)}
        destroyOnHidden
        items={operationsItems}
      />
    )
  }

  const currentLogTab: 'model-calls' | 'audit' =
    activeTab === 'model-calls' || activeTab === 'audit' ? activeTab : lastLogTab

  const logTypeScope = (
    <ManagementQueryScope
      label="日志类型"
      value={currentLogTab}
      onChange={(value) => onTabChange(String(value) as GatewayTabKey)}
      options={[
        { value: 'model-calls', label: '模型调用' },
        { value: 'audit', label: '工具调用' },
      ]}
    />
  )

  const operationsToolbar = hasOperations ? (
    <ManagementTableToolbar>
      <Button
        icon={<AnimatedIcon name="gauge" />}
        onClick={() => onTabChange(operationsCapacityTab ? 'operations' : 'operations-evidence')}
      >
        容量与运维
      </Button>
    </ManagementTableToolbar>
  ) : undefined

  return (
    <>
      {currentLogTab === 'model-calls' ? (
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          <ManagementQueryPanel
            onFinish={onRefreshModelCalls}
            actions={
              <ManagementQueryActions
                disabledReset={!hasModelCallFilters}
                loading={modelCallsFetching}
                onReset={() => {
                  setModelRangeResetKey((value) => value + 1)
                  onModelCallFiltersChange({
                    actor: '',
                    tokenId: '',
                    publicModel: '',
                    upstreamId: '',
                    providerKind: '',
                    status: '',
                    endpoint: '',
                    cacheStatus: '',
                    from: '',
                    to: '',
                  })
                }}
              />
            }
          >
            {logTypeScope}
            <ManagementQueryField label="调用方" width={180}>
              <Input
                allowClear
                placeholder="调用者 ID"
                value={modelCallFilters.actor}
                onChange={(event) =>
                  onModelCallFiltersChange({
                    ...modelCallFilters,
                    actor: event.target.value,
                  })
                }
              />
            </ManagementQueryField>
            <ManagementQueryField label="密钥 ID" width={180}>
              <Input
                allowClear
                placeholder="Token ID"
                value={modelCallFilters.tokenId}
                onChange={(event) =>
                  onModelCallFiltersChange({
                    ...modelCallFilters,
                    tokenId: event.target.value,
                  })
                }
              />
            </ManagementQueryField>
            <ManagementQueryField label="对外模型" width={200}>
              <Input
                allowClear
                placeholder="模型名称"
                value={modelCallFilters.publicModel}
                onChange={(event) =>
                  onModelCallFiltersChange({
                    ...modelCallFilters,
                    publicModel: event.target.value,
                  })
                }
              />
            </ManagementQueryField>
            <ManagementQueryField label="目标上游" width={240}>
              <Select
                allowClear
                showSearch={{ optionFilterProp: 'label' }}
                placeholder="全部上游"
                options={upstreamOptions}
                value={modelCallFilters.upstreamId || undefined}
                onChange={(value) =>
                  onModelCallFiltersChange({
                    ...modelCallFilters,
                    upstreamId: value ?? '',
                  })
                }
              />
            </ManagementQueryField>
            <ManagementQueryField label="协议类型" width={170}>
              <Select
                allowClear
                placeholder="全部协议"
                options={relayProviderKindOptions}
                value={modelCallFilters.providerKind || undefined}
                onChange={(value) =>
                  onModelCallFiltersChange({
                    ...modelCallFilters,
                    providerKind: value ?? '',
                  })
                }
              />
            </ManagementQueryField>
            <ManagementQueryField label="接口协议" width={190}>
              <Select
                allowClear
                placeholder="全部接口"
                options={relayEndpointOptions}
                value={modelCallFilters.endpoint || undefined}
                onChange={(value) =>
                  onModelCallFiltersChange({
                    ...modelCallFilters,
                    endpoint: value ?? '',
                  })
                }
              />
            </ManagementQueryField>
            <ManagementQueryField label="状态" width={170}>
              <Select
                allowClear
                placeholder="全部状态"
                options={relayCallStatusOptions}
                value={modelCallFilters.status || undefined}
                onChange={(value) =>
                  onModelCallFiltersChange({
                    ...modelCallFilters,
                    status: value ?? '',
                  })
                }
              />
            </ManagementQueryField>
            <ManagementQueryField label="缓存状态" width={170}>
              <Select
                allowClear
                placeholder="全部缓存状态"
                options={relayCacheStatusOptions}
                value={modelCallFilters.cacheStatus || undefined}
                onChange={(value) =>
                  onModelCallFiltersChange({
                    ...modelCallFilters,
                    cacheStatus: value ?? '',
                  })
                }
              />
            </ManagementQueryField>
            <ManagementQueryField label="时间范围" width={340}>
              <RangePicker
                key={modelRangeResetKey}
                showTime
                allowClear
                style={{ width: '100%' }}
                placeholder={['开始时间', '结束时间']}
                onChange={(value) =>
                  onModelCallFiltersChange({
                    ...modelCallFilters,
                    ...gatewayTimeRangeQuery(value as GatewayTimeRangeValue),
                  })
                }
              />
            </ManagementQueryField>
          </ManagementQueryPanel>
          {canRelayView ? (
            <AdminTable
              title={<span className="soha-table-header-summary">共 {modelCalls.length} 条</span>}
              headerExtra={operationsToolbar}
              shellClassName="soha-management-table-shell"
              columnSettingIconOnly
              columnSettingPlacement="header"
              enableDensity
              onRefresh={onRefreshModelCalls}
              refreshing={modelCallsFetching}
              rowKey="id"
              tableSize="small"
              columns={modelCallColumns}
              dataSource={modelCalls}
              loading={modelCallsLoading}
              scroll={{ x: 1420 }}
              expandable={{ expandedRowRender: expandedModelCallRowRender }}
            />
          ) : (
            <ManagementState
              bordered={false}
              compact
              kind="no-permission"
              description="当前账号没有查看模型调用日志的权限。"
            />
          )}
        </Space>
      ) : (
        <Space orientation="vertical" size={12} style={{ width: '100%' }}>
          <ManagementQueryPanel
            onFinish={onRefresh}
            actions={
              <ManagementQueryActions
                disabledReset={!hasAuditFilters}
                loading={fetching}
                onReset={() => {
                  setAuditRangeResetKey((value) => value + 1)
                  onFiltersChange({
                    actor: '',
                    aiClientId: '',
                    toolName: '',
                    action: '',
                    riskLevel: '',
                    result: '',
                    from: '',
                    to: '',
                  })
                }}
              />
            }
          >
            {logTypeScope}
            <ManagementQueryField label="调用方" width={190}>
              <Input
                allowClear
                placeholder="调用者 ID"
                value={filters.actor}
                onChange={(event) => onFiltersChange({ ...filters, actor: event.target.value })}
              />
            </ManagementQueryField>
            <ManagementQueryField label="工具" width={260}>
              <Select
                allowClear
                placeholder="全部工具"
                options={toolOptions}
                value={filters.toolName || undefined}
                onChange={(value) => onFiltersChange({ ...filters, toolName: value ?? '' })}
              />
            </ManagementQueryField>
            <ManagementQueryField label="动作" width={180}>
              <Select
                allowClear
                placeholder="全部动作"
                options={auditActionOptions}
                value={filters.action || undefined}
                onChange={(value) => onFiltersChange({ ...filters, action: value ?? '' })}
              />
            </ManagementQueryField>
            <ManagementQueryField label="风险等级" width={150}>
              <Select
                allowClear
                placeholder="全部风险"
                options={riskLevelOptions}
                value={filters.riskLevel || undefined}
                onChange={(value) => onFiltersChange({ ...filters, riskLevel: value ?? '' })}
              />
            </ManagementQueryField>
            <ManagementQueryField label="结果" width={190}>
              <Select
                allowClear
                placeholder="全部结果"
                options={auditResultOptions}
                value={filters.result || undefined}
                onChange={(value) => onFiltersChange({ ...filters, result: value ?? '' })}
              />
            </ManagementQueryField>
            <ManagementQueryField label="时间范围" width={340}>
              <RangePicker
                key={auditRangeResetKey}
                showTime
                allowClear
                style={{ width: '100%' }}
                placeholder={['开始时间', '结束时间']}
                onChange={(value) =>
                  onFiltersChange({
                    ...filters,
                    ...gatewayTimeRangeQuery(value as GatewayTimeRangeValue),
                  })
                }
              />
            </ManagementQueryField>
          </ManagementQueryPanel>
          {canAuditView ? (
            <AdminTable
              title={<span className="soha-table-header-summary">共 {logs.length} 条</span>}
              headerExtra={operationsToolbar}
              shellClassName="soha-management-table-shell"
              columnSettingIconOnly
              columnSettingPlacement="header"
              enableDensity
              onRefresh={onRefresh}
              refreshing={fetching}
              rowKey="id"
              tableSize="small"
              columns={columns}
              dataSource={logs}
              loading={loading}
              scroll={{ x: 1220 }}
              expandable={{ expandedRowRender }}
            />
          ) : (
            <ManagementState
              bordered={false}
              compact
              kind="no-permission"
              description="当前账号没有查看工具调用审计日志的权限。"
            />
          )}
        </Space>
      )}
      {hasOperations ? (
        <SplitInspector
          title="容量与运维"
          width={400}
          defaultWide
          dataTestId="copilot-gateway-operations-inspector"
          ariaLabel="容量与运维"
          open={opsDrawerOpen}
          onClose={() => onTabChange(lastLogTab)}
          destroyOnHidden
        >
          {operationsItems.length === 1 ? (
            operationsItems[0].children
          ) : (
            <Tabs
              activeKey={activeOpsKey}
              className="soha-resource-tabs"
              onChange={(key) => onTabChange(key as GatewayTabKey)}
              destroyOnHidden
              items={operationsItems}
            />
          )}
        </SplitInspector>
      ) : null}
    </>
  )
}
