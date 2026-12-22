import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Form, Input, InputNumber, message, Select, Space } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { AssetAdminTable } from './asset-admin-table'
import {
  BILLING_CYCLE_LABELS,
  CONTRACT_KIND_LABELS,
  CONTRACT_STATUS_LABELS,
  labelOf,
  mapAssetStatusTone,
} from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import { formatMoneyCents, type AssetContract } from './types'
import './asset.css'

export function AssetContractsPage() {
  const [search, setSearch] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [form] = Form.useForm()
  const mutations = useAssetMutations()
  const contractsQuery = useQuery(assetQueries.contracts())

  const filteredContracts = useMemo(() => {
    const items = contractsQuery.data ?? []
    const kw = search.trim().toLowerCase()
    if (!kw) return items
    return items.filter((c) =>
      [c.contractNo, c.title, c.vendorName].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [contractsQuery.data, search])

  const columns = [
    {
      title: '合同号',
      dataIndex: 'contractNo',
      key: 'contractNo',
      width: 164,
      minWidth: 120,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '类型',
      dataIndex: 'contractKind',
      key: 'contractKind',
      width: 108,
      minWidth: 88,
      render: (value: string) => (
        <MetadataTag label={labelOf(CONTRACT_KIND_LABELS, value)} tone="blue" />
      ),
    },
    {
      title: '标题',
      dataIndex: 'title',
      key: 'title',
      width: 220,
      minWidth: 140,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '供应商/出租方',
      dataIndex: 'vendorName',
      key: 'vendorName',
      width: 164,
      minWidth: 120,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 100,
      minWidth: 84,
      render: (value: string) => (
        <StatusTag
          value={mapAssetStatusTone(value)}
          label={labelOf(CONTRACT_STATUS_LABELS, value)}
        />
      ),
    },
    {
      title: '到期日',
      dataIndex: 'endDate',
      key: 'endDate',
      width: 124,
      minWidth: 104,
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '月租金',
      key: 'monthlyAmountCents',
      width: 124,
      minWidth: 100,
      render: (_: unknown, record: AssetContract) => (
        <TableCellText
          value={formatMoneyCents(
            record.monthlyAmountCents,
            record.financialRedacted,
            record.currency,
          )}
        />
      ),
    },
    {
      title: '总金额',
      key: 'totalAmountCents',
      width: 124,
      minWidth: 100,
      render: (_: unknown, record: AssetContract) => (
        <TableCellText
          value={formatMoneyCents(
            record.totalAmountCents,
            record.financialRedacted,
            record.currency,
          )}
        />
      ),
    },
  ]

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-contracts-page">
      <AssetAdminTable
        tableId="contracts"
        rowKey="id"
        columns={columns}
        dataSource={filteredContracts}
        loading={contractsQuery.isLoading}
        error={contractsQuery.error}
        hasReadData={contractsQuery.data !== undefined}
        onRetry={() => void contractsQuery.refetch()}
        localSorting
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: '搜索合同号、标题或供应商',
              ariaLabel: '搜索合同',
            }}
          />
        }
        toolbarSummary={`共 ${filteredContracts.length} 项`}
        onRefresh={() => void contractsQuery.refetch()}
        refreshing={contractsQuery.isFetching}
        primaryActions={
          <Button
            type="primary"
            icon={<AnimatedIcon name="plus" />}
            onClick={() => {
              form.resetFields()
              form.setFieldsValue({
                contractKind: 'lease',
                billingCycle: 'monthly',
                currency: 'CNY',
                remindDaysBefore: 30,
              })
              setCreateOpen(true)
            }}
          >
            新建合同
          </Button>
        }
      />

      <SplitInspector
        open={createOpen}
        width={500}
        title="新建合同"
        onClose={() => setCreateOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setCreateOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.createContract.isPending}
              onClick={async () => {
                const vals = await form.validateFields()
                await mutations.createContract.mutateAsync(vals)
                message.success('合同已创建')
                setCreateOpen(false)
              }}
            >
              保存
            </Button>
          </Space>
        }
      >
        <Form form={form} layout="vertical">
          <Form.Item name="contractNo" label="合同编号" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="contractKind" label="合同类型" rules={[{ required: true }]}>
            <Select
              options={Object.entries(CONTRACT_KIND_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="billingCycle" label="结算周期">
            <Select
              options={Object.entries(BILLING_CYCLE_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="title" label="标题" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="vendorName" label="供应商/出租方" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="startDate" label="开始日期">
            <Input placeholder="YYYY-MM-DD" />
          </Form.Item>
          <Form.Item name="endDate" label="到期日期">
            <Input placeholder="YYYY-MM-DD" />
          </Form.Item>
          <Form.Item name="monthlyAmountCents" label="月金额（分）">
            <InputNumber style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item name="totalAmountCents" label="总金额（分）">
            <InputNumber style={{ width: '100%' }} />
          </Form.Item>
        </Form>
      </SplitInspector>
    </div>
  )
}
