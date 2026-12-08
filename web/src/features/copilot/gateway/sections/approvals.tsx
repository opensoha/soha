import { useState, type ReactNode } from 'react'
import type { TableColumnsType } from 'antd'
import { DatePicker, Input, Select, Space } from 'antd'
import { AdminTable } from '@/components/admin-table'
import {
  ManagementQueryActions,
  ManagementQueryField,
  ManagementQueryPanel,
} from '@/components/management-list'
import type {
  AIClient,
  ApprovalFilterState,
  ApprovalRequest,
  GatewayManifest,
  GatewayTimeRangeValue,
} from '../types'
import {
  approvalRequestStrategyOptions,
  approvalStatusOptions,
  gatewayTimeRangeQuery,
  riskLevelOptions,
} from '../types'

const { RangePicker } = DatePicker

export interface GatewayApprovalsSectionProps {
  columns: TableColumnsType<ApprovalRequest>
  approvals: ApprovalRequest[]
  loading: boolean
  fetching?: boolean
  filters: ApprovalFilterState
  clients: AIClient[]
  manifest?: GatewayManifest
  expandedRowRender: (record: ApprovalRequest) => ReactNode
  onFiltersChange: (filters: ApprovalFilterState) => void
  onRefresh: () => void
}

export function GatewayApprovalsSection({
  columns,
  approvals,
  loading,
  fetching,
  filters,
  clients,
  manifest,
  expandedRowRender,
  onFiltersChange,
  onRefresh,
}: GatewayApprovalsSectionProps) {
  const [rangeResetKey, setRangeResetKey] = useState(0)
  const clientOptions = clients.map((item) => ({
    label: `${item.name} (${item.id})`,
    value: item.id,
  }))
  const toolOptions = manifest?.tools.map((item) => ({ label: item.name, value: item.name })) ?? []
  const hasFilters = Boolean(
    filters.id ||
    filters.status ||
    filters.actor ||
    filters.aiClientId ||
    filters.toolName ||
    filters.riskLevel ||
    filters.strategy ||
    filters.from ||
    filters.to,
  )

  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <ManagementQueryPanel
        onFinish={onRefresh}
        actions={
          <ManagementQueryActions
            disabledReset={!hasFilters}
            loading={fetching}
            onReset={() => {
              setRangeResetKey((value) => value + 1)
              onFiltersChange({
                id: '',
                status: '',
                actor: '',
                aiClientId: '',
                toolName: '',
                riskLevel: '',
                strategy: '',
                from: '',
                to: '',
              })
            }}
          />
        }
      >
        <ManagementQueryField label="请求 ID" width={220}>
          <Input
            allowClear
            placeholder="输入审批请求 ID"
            value={filters.id}
            onChange={(event) =>
              onFiltersChange({
                ...filters,
                id: event.target.value,
                status: event.target.value ? '' : filters.status,
              })
            }
          />
        </ManagementQueryField>
        <ManagementQueryField label="状态" width={150}>
          <Select
            allowClear
            placeholder="全部状态"
            options={approvalStatusOptions}
            value={filters.status || undefined}
            onChange={(value) => onFiltersChange({ ...filters, status: value ?? '' })}
          />
        </ManagementQueryField>
        <ManagementQueryField label="调用方" width={180}>
          <Input
            allowClear
            placeholder="调用者 ID"
            value={filters.actor}
            onChange={(event) => onFiltersChange({ ...filters, actor: event.target.value })}
          />
        </ManagementQueryField>
        <ManagementQueryField label="AI 客户端" width={220}>
          <Select
            allowClear
            placeholder="全部客户端"
            options={clientOptions}
            value={filters.aiClientId || undefined}
            onChange={(value) => onFiltersChange({ ...filters, aiClientId: value ?? '' })}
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
        <ManagementQueryField label="风险等级" width={150}>
          <Select
            allowClear
            placeholder="全部风险"
            options={riskLevelOptions}
            value={filters.riskLevel || undefined}
            onChange={(value) => onFiltersChange({ ...filters, riskLevel: value ?? '' })}
          />
        </ManagementQueryField>
        <ManagementQueryField label="策略" width={190}>
          <Select
            allowClear
            placeholder="全部策略"
            options={approvalRequestStrategyOptions}
            value={filters.strategy || undefined}
            onChange={(value) => onFiltersChange({ ...filters, strategy: value ?? '' })}
          />
        </ManagementQueryField>
        <ManagementQueryField label="时间范围" width={340}>
          <RangePicker
            key={rangeResetKey}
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
      <AdminTable
        shellClassName="soha-management-table-shell"
        columnSettingIconOnly
        columnSettingPlacement="header"
        enableDensity
        onRefresh={onRefresh}
        refreshing={fetching}
        rowKey="id"
        tableSize="small"
        columns={columns}
        dataSource={approvals}
        loading={loading}
        scroll={{ x: 1560 }}
        expandable={{ expandedRowRender }}
      />
    </Space>
  )
}
