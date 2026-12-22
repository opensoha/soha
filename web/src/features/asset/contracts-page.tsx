import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Form, Input, InputNumber, message, Select, Space, Typography } from 'antd'
import { AdminTable } from '@/components/admin-table'
import { AnimatedIcon } from '@/components/animated-icon'
import { OverviewMetricCard } from '@/components/overview-visuals'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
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

const { Text } = Typography

export function AssetContractsPage() {
  const [tab, setTab] = useState<'contracts' | 'waste'>('contracts')
  const [search, setSearch] = useState('')
  const [offlineDays, setOfflineDays] = useState(30)
  const [createOpen, setCreateOpen] = useState(false)
  const [form] = Form.useForm()
  const mutations = useAssetMutations()
  const contractsQuery = useQuery(assetQueries.contracts())
  const wasteQuery = useQuery({ ...assetQueries.leaseWaste(offlineDays), enabled: tab === 'waste' })
  const waste = wasteQuery.data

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

  const filteredWasteItems = useMemo(() => {
    const items = waste?.items ?? []
    const kw = search.trim().toLowerCase()
    if (!kw) return items
    return items.filter((it) =>
      [it.assetCode, it.name, it.holderUserId, it.reason].some((v) =>
        String(v ?? '').toLowerCase().includes(kw),
      ),
    )
  }, [waste?.items, search])

  const contractColumns = [
    {
      title: '合同号',
      dataIndex: 'contractNo',
      key: 'contractNo',
      width: 170,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '类型',
      dataIndex: 'contractKind',
      key: 'contractKind',
      width: 110,
      render: (value: string) => (
        <MetadataTag label={labelOf(CONTRACT_KIND_LABELS, value)} tone="blue" />
      ),
    },
    {
      title: '标题',
      dataIndex: 'title',
      key: 'title',
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '供应商/出租方',
      dataIndex: 'vendorName',
      key: 'vendorName',
      width: 180,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 100,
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
      width: 130,
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '月租金',
      key: 'monthlyAmountCents',
      width: 130,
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
      width: 130,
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

  const wasteColumns = [
    {
      title: '资产编号',
      dataIndex: 'assetCode',
      key: 'assetCode',
      width: 170,
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '名称',
      dataIndex: 'name',
      key: 'name',
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '使用人',
      dataIndex: 'holderUserId',
      key: 'holderUserId',
      width: 140,
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '离线天数',
      dataIndex: 'offlineDays',
      key: 'offlineDays',
      width: 110,
      render: (days: number) => (
        <StatusTag value={days >= offlineDays ? 'warning' : 'unknown'} label={`${days} 天`} />
      ),
    },
    {
      title: '原因',
      dataIndex: 'reason',
      key: 'reason',
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '月浪费租金',
      key: 'monthlyCostCents',
      width: 140,
      render: (_: unknown, record: { monthlyCostCents?: number | null }) => (
        <TableCellText
          value={formatMoneyCents(record.monthlyCostCents, waste?.financialRedacted)}
        />
      ),
    },
  ]

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-contracts-page">
      <WorkbenchListToolbar
        search={{
          value: search,
          onChange: setSearch,
          placeholder:
            tab === 'contracts' ? '搜索合同号、标题或供应商' : '搜索资产编号、名称或使用人',
          ariaLabel: tab === 'contracts' ? '搜索合同' : '搜索闲置租入设备',
        }}
        segments={{
          'aria-label': '合同与租赁视图切换',
          value: tab,
          onChange: (value) => setTab(value as typeof tab),
          options: [
            { value: 'contracts', label: '四合一合同台账' },
            { value: 'waste', label: '租赁浪费分析' },
          ],
        }}
        leadingExtra={
          tab === 'waste' ? (
            <span className="soha-asset-threshold-control">
              <Text type="secondary">离线阈值（天）</Text>
              <InputNumber
                min={7}
                max={180}
                value={offlineDays}
                onChange={(v) => setOfflineDays(v ?? 30)}
              />
            </span>
          ) : null
        }
        summary={`共 ${tab === 'contracts' ? filteredContracts.length : filteredWasteItems.length} 项`}
        onRefresh={() =>
          void (tab === 'contracts' ? contractsQuery.refetch() : wasteQuery.refetch())
        }
        refreshing={tab === 'contracts' ? contractsQuery.isFetching : wasteQuery.isFetching}
        refreshLabel="刷新数据"
        actions={
          tab === 'contracts' ? (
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
          ) : null
        }
      />

      {tab === 'contracts' ? (
        <AdminTable
          rowKey="id"
          columns={contractColumns}
          dataSource={filteredContracts}
          loading={contractsQuery.isLoading}
          localSorting
          shellClassName="soha-management-table-shell"
          columnSettingPlacement="header"
          columnSettingIconOnly
          viewportScroll
        />
      ) : (
        <>
          <div className="soha-overview-metric-grid soha-asset-waste-metrics">
            <OverviewMetricCard
              label="租入设备总数"
              value={waste?.totalLeasedAssets ?? 0}
              icon={<AnimatedIcon name="box" />}
            />
            <OverviewMetricCard
              label="闲置 / 离线数"
              value={waste?.wastedAssetCount ?? 0}
              tone={(waste?.wastedAssetCount ?? 0) > 0 ? 'warning' : 'default'}
              icon={<AnimatedIcon name="alert-triangle" />}
            />
            <OverviewMetricCard
              label="月度浪费估算"
              value={formatMoneyCents(waste?.monthlyWasteCents, waste?.financialRedacted)}
              icon={<AnimatedIcon name="calendar-clock" />}
            />
            <OverviewMetricCard
              label="年化浪费估算"
              value={formatMoneyCents(waste?.annualizedWasteCents, waste?.financialRedacted)}
              tone={(waste?.annualizedWasteCents ?? 0) > 0 ? 'danger' : 'default'}
              icon={<AnimatedIcon name="activity" />}
            />
          </div>
          <AdminTable
            rowKey="assetId"
            columns={wasteColumns}
            dataSource={filteredWasteItems}
            loading={wasteQuery.isLoading}
            localSorting
            shellClassName="soha-management-table-shell"
            columnSettingPlacement="header"
            columnSettingIconOnly
            viewportScroll
          />
        </>
      )}

      <SplitInspector
        open={createOpen}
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
