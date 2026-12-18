import { AnimatedIcon } from '@/components/animated-icon'
import type { TableColumnsType } from 'antd'
import { Button, Space } from 'antd'
import { AdminTable } from '@/components/admin-table'
import {
  ManagementKeywordField,
  ManagementQueryActions,
  ManagementQueryPanel,
  ManagementTableToolbar,
} from '@/components/management-list'
import type { AccessPolicy } from '../types'

export interface GatewayPoliciesSectionProps {
  columns: TableColumnsType<AccessPolicy>
  policies: AccessPolicy[]
  loading: boolean
  fetching?: boolean
  canCreate: boolean
  filter: string
  onFilterChange: (value: string) => void
  onRefresh: () => void
  onCreate: () => void
}

export function GatewayPoliciesSection({
  columns,
  policies,
  loading,
  fetching,
  canCreate,
  filter,
  onFilterChange,
  onRefresh,
  onCreate,
}: GatewayPoliciesSectionProps) {
  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <ManagementQueryPanel
        collapsible={false}
        onFinish={onRefresh}
        actions={
          <ManagementQueryActions
            disabledReset={!filter}
            loading={fetching}
            onReset={() => onFilterChange('')}
          />
        }
      >
        <ManagementKeywordField
          placeholder="搜索策略名称 / 主体 / 工具模式"
          value={filter}
          onChange={onFilterChange}
        />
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
        dataSource={policies}
        loading={loading}
        scroll={{ x: 1080 }}
        headerExtra={
          <ManagementTableToolbar>
            <Button
              type="primary"
              icon={<AnimatedIcon name="plus" />}
              disabled={!canCreate}
              onClick={onCreate}
            >
              新增策略
            </Button>
          </ManagementTableToolbar>
        }
      />
    </Space>
  )
}
