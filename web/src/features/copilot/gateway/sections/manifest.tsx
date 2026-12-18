import { AnimatedIcon } from '@/components/animated-icon'
import { useState } from 'react'
import type { TableColumnsType } from 'antd'
import { Descriptions, Input, Select, Space } from 'antd'
import { AdminTable } from '@/components/admin-table'
import {
  ManagementQueryActions,
  ManagementQueryField,
  ManagementQueryPanel,
  ManagementState,
} from '@/components/management-list'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { tableColumnPresets } from '@/utils/table-columns'
import { GatewayToolInvokeDrawer } from '../tool-invoke-drawer'
import type { AIClient, GatewayManifest, GatewayTool } from '../types'
import { compactList } from '../presentation'

export interface GatewayManifestSectionProps {
  manifest?: GatewayManifest
  loading: boolean
  fetching?: boolean
  clients: AIClient[]
  filters: { aiClientId: string; skillId: string; source: string }
  toolColumns: TableColumnsType<GatewayTool>
  canInvoke: boolean
  onFiltersChange: (filters: { aiClientId: string; skillId: string; source: string }) => void
  onRefresh: () => void
}

export function GatewayManifestSection({
  manifest,
  loading,
  fetching,
  clients,
  filters,
  toolColumns,
  canInvoke,
  onFiltersChange,
  onRefresh,
}: GatewayManifestSectionProps) {
  const clientOptions = clients.map((item) => ({
    label: `${item.name} (${item.id})`,
    value: item.id,
  }))
  const skillOptions =
    manifest?.skills?.map((item) => ({ label: `${item.name} (${item.id})`, value: item.id })) ?? []
  const [selectedTool, setSelectedTool] = useState<GatewayTool>()
  const hasFilters = Boolean(
    filters.aiClientId || filters.skillId || (filters.source && filters.source !== 'console'),
  )
  const columns: TableColumnsType<GatewayTool> = canInvoke
    ? [
        ...toolColumns,
        {
          ...tableColumnPresets.action,
          title: '操作',
          render: (_, tool) => (
            <TableRowActionMenu
              ariaLabel={`更多操作 ${tool.name}`}
              items={[
                {
                  key: 'invoke',
                  label: '调用工具',
                  icon: <AnimatedIcon name="play-circle" />,
                  onClick: () => setSelectedTool(tool),
                },
              ]}
            />
          ),
        },
      ]
    : toolColumns

  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <ManagementQueryPanel
        collapsible={false}
        onFinish={onRefresh}
        actions={
          <ManagementQueryActions
            disabledReset={!hasFilters}
            loading={fetching}
            onReset={() => onFiltersChange({ aiClientId: '', skillId: '', source: 'console' })}
          />
        }
      >
        <ManagementQueryField label="AI 客户端" width={260}>
          <Select
            allowClear
            placeholder="全部客户端"
            options={clientOptions}
            value={filters.aiClientId || undefined}
            onChange={(value) => onFiltersChange({ ...filters, aiClientId: value ?? '' })}
          />
        </ManagementQueryField>
        <ManagementQueryField label="技能" width={260}>
          <Select
            allowClear
            placeholder="全部技能"
            options={skillOptions}
            value={filters.skillId || undefined}
            onChange={(value) => onFiltersChange({ ...filters, skillId: value ?? '' })}
          />
        </ManagementQueryField>
        <ManagementQueryField label="来源" width={180}>
          <Input
            placeholder="输入来源"
            value={filters.source}
            onChange={(event) => onFiltersChange({ ...filters, source: event.target.value })}
          />
        </ManagementQueryField>
      </ManagementQueryPanel>
      {manifest ? (
        <>
          <Descriptions
            size="small"
            column={4}
            bordered
            items={[
              {
                key: 'principal',
                label: '主体',
                children: manifest.principal?.userName || manifest.principal?.userId || '-',
              },
              {
                key: 'roles',
                label: '角色',
                children: compactList(manifest.principal?.roles, 2),
              },
              {
                key: 'permissions',
                label: '权限数',
                children: manifest.permissionKeys.length,
              },
              { key: 'denied', label: '拒绝数', children: manifest.summary.deniedCount },
            ]}
          />
          <AdminTable
            shellClassName="soha-management-table-shell"
            columnSettingIconOnly
            columnSettingPlacement="header"
            enableDensity
            onRefresh={onRefresh}
            refreshing={fetching}
            rowKey="name"
            tableSize="small"
            columns={columns}
            dataSource={manifest.tools}
            loading={loading}
            pagination={{ pageSize: 8 }}
            scroll={{ x: 960 }}
          />
        </>
      ) : (
        <ManagementState
          bordered={false}
          compact
          title="暂无能力清单"
          description="选择 AI 客户端、技能或来源后查看可调用工具清单。"
        />
      )}
      <GatewayToolInvokeDrawer
        tool={selectedTool}
        aiClientId={filters.aiClientId || undefined}
        skillId={filters.skillId || undefined}
        onClose={() => setSelectedTool(undefined)}
      />
    </Space>
  )
}
