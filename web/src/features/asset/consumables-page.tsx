import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Form, Input, InputNumber, message, Select, Space } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { tableColumnPresets } from '@/utils/table-columns'
import { AssetAdminTable } from './asset-admin-table'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import type { ConsumableStock } from './types'
import './asset.css'

export function AssetConsumablesPage() {
  const [search, setSearch] = useState('')
  const [moveStock, setMoveStock] = useState<ConsumableStock | null>(null)
  const [moveForm] = Form.useForm()
  const mutations = useAssetMutations()
  const consumablesQuery = useQuery(assetQueries.consumables())

  const filteredConsumables = useMemo(() => {
    const list = consumablesQuery.data ?? []
    const kw = search.trim().toLowerCase()
    if (!kw) return list
    return list.filter((it) =>
      [it.assetName, it.warehouseName, it.unit].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [consumablesQuery.data, search])

  const columns = [
    {
      title: '耗材名称',
      dataIndex: 'assetName',
      key: 'assetName',
      width: 240,
      minWidth: 160,
      render: (value?: string) => <TableCellText value={value} />,
    },
    {
      title: '仓库',
      dataIndex: 'warehouseName',
      key: 'warehouseName',
      width: 180,
      minWidth: 120,
      render: (value?: string) => <TableCellText value={value} />,
    },
    {
      title: '当前库存',
      dataIndex: 'quantity',
      key: 'quantity',
      width: 140,
      minWidth: 110,
      render: (value: number, record: ConsumableStock) => (
        <StatusTag
          value={record.lowStock ? 'error' : 'healthy'}
          label={`${value} ${record.unit}`}
        />
      ),
    },
    {
      title: '安全库存',
      dataIndex: 'safetyStock',
      key: 'safetyStock',
      width: 120,
      minWidth: 96,
      render: (value: number) => <TableCellText value={value} />,
    },
    {
      ...tableColumnPresets.action,
      render: (_: unknown, record: ConsumableStock) => (
        <TableRowActionMenu
          targetLabel={record.assetName || record.id}
          items={[
            {
              key: 'move',
              icon: <AnimatedIcon name="arrow-left-right" />,
              label: '登记出入库',
              onClick: () => {
                setMoveStock(record)
                moveForm.resetFields()
                moveForm.setFieldsValue({ movementType: 'out', delta: -1 })
              },
            },
          ]}
        />
      ),
    },
  ]

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-consumables-page">
      <AssetAdminTable
        tableId="consumables"
        rowKey="id"
        columns={columns}
        dataSource={filteredConsumables}
        loading={consumablesQuery.isLoading}
        error={consumablesQuery.error}
        hasReadData={consumablesQuery.data !== undefined}
        onRetry={() => void consumablesQuery.refetch()}
        localSorting
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: '搜索耗材名称或仓库',
              ariaLabel: '搜索耗材库存',
            }}
          />
        }
        toolbarSummary={`共 ${filteredConsumables.length} 项`}
        onRefresh={() => void consumablesQuery.refetch()}
        refreshing={consumablesQuery.isFetching}
        rowClassName={(record: ConsumableStock) =>
          moveStock?.id === record.id ? 'soha-table-row-inspected' : ''
        }
      />

      <SplitInspector
        open={Boolean(moveStock)}
        width={460}
        title={moveStock ? `耗材出入库 · ${moveStock.assetName}` : '出入库'}
        onClose={() => setMoveStock(null)}
        footer={
          <Space>
            <Button onClick={() => setMoveStock(null)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.moveConsumable.isPending}
              onClick={async () => {
                if (!moveStock) return
                const vals = await moveForm.validateFields()
                await mutations.moveConsumable.mutateAsync({ id: moveStock.id, body: vals })
                message.success('库存已更新')
                setMoveStock(null)
              }}
            >
              提交
            </Button>
          </Space>
        }
      >
        <Form form={moveForm} layout="vertical">
          <Form.Item name="movementType" label="类型" rules={[{ required: true }]}>
            <Select
              options={[
                { value: 'in', label: '入库' },
                { value: 'out', label: '领用出库' },
                { value: 'adjust', label: '盘点调整' },
              ]}
            />
          </Form.Item>
          <Form.Item name="delta" label="变更数量（出库填负数）" rules={[{ required: true }]}>
            <InputNumber style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item name="recipientUserId" label="领用人">
            <Input />
          </Form.Item>
          <Form.Item name="reason" label="说明">
            <Input />
          </Form.Item>
        </Form>
      </SplitInspector>
    </div>
  )
}
