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
import type { AIClient } from '../types'

export interface GatewayClientsSectionProps {
  columns: TableColumnsType<AIClient>
  clients: AIClient[]
  loading: boolean
  fetching?: boolean
  canCreate: boolean
  filter: string
  onFilterChange: (value: string) => void
  onRefresh: () => void
  onCreate: () => void
}

export function GatewayClientsSection({
  columns,
  clients,
  loading,
  fetching,
  canCreate,
  filter,
  onFilterChange,
  onRefresh,
  onCreate,
}: GatewayClientsSectionProps) {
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
          placeholder="搜索客户端名称 / ID / 类型"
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
        dataSource={clients}
        loading={loading}
        scroll={{ x: 920 }}
        headerExtra={
          <ManagementTableToolbar>
            <Button
              type="primary"
              icon={<AnimatedIcon name="plus" />}
              disabled={!canCreate}
              onClick={onCreate}
            >
              新增客户端
            </Button>
          </ManagementTableToolbar>
        }
      />
    </Space>
  )
}
