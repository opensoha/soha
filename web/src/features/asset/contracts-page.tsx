import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { App, Button, Form, Input, InputNumber, Select, Space } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { matchesCompiledSearch, useResourceSearch } from '@/utils/resource-search'
import { AssetAdminTable } from './asset-admin-table'
import { compareDate, compareMoney, compareText, formatMatchSummary } from './asset-sort'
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
  const { message } = App.useApp()
  const search = useResourceSearch()
  const [createOpen, setCreateOpen] = useState(false)
  const [form] = Form.useForm()
  const mutations = useAssetMutations()
  const contractsQuery = useQuery(assetQueries.contracts())

  const allContracts = useMemo(() => contractsQuery.data ?? [], [contractsQuery.data])
  const filteredContracts = useMemo(
    () =>
      allContracts.filter((c) =>
        matchesCompiledSearch(
          [
            c.contractNo,
            c.contractKind,
            labelOf(CONTRACT_KIND_LABELS, c.contractKind),
            c.title,
            c.vendorName,
            c.status,
            labelOf(CONTRACT_STATUS_LABELS, c.status),
            c.endDate,
          ],
          search.compiled,
        ),
      ),
    [allContracts, search.compiled],
  )

  const columns = [
    {
      title: '合同号',
      dataIndex: 'contractNo',
      key: 'contractNo',
      width: 164,
      minWidth: 120,
      sorter: (a: AssetContract, b: AssetContract) => compareText(a.contractNo, b.contractNo),
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '类型',
      dataIndex: 'contractKind',
      key: 'contractKind',
      width: 108,
      minWidth: 88,
      sorter: (a: AssetContract, b: AssetContract) =>
        compareText(
          labelOf(CONTRACT_KIND_LABELS, a.contractKind),
          labelOf(CONTRACT_KIND_LABELS, b.contractKind),
        ),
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
      sorter: (a: AssetContract, b: AssetContract) => compareText(a.title, b.title),
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '供应商/出租方',
      dataIndex: 'vendorName',
      key: 'vendorName',
      width: 164,
      minWidth: 120,
      sorter: (a: AssetContract, b: AssetContract) => compareText(a.vendorName, b.vendorName),
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 100,
      minWidth: 84,
      sorter: (a: AssetContract, b: AssetContract) =>
        compareText(
          labelOf(CONTRACT_STATUS_LABELS, a.status),
          labelOf(CONTRACT_STATUS_LABELS, b.status),
        ),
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
      sorter: (a: AssetContract, b: AssetContract) => compareDate(a.endDate, b.endDate),
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '月租金',
      dataIndex: 'monthlyAmountCents',
      key: 'monthlyAmountCents',
      width: 124,
      minWidth: 100,
      sorter: (a: AssetContract, b: AssetContract) =>
        compareMoney(
          a.monthlyAmountCents,
          a.financialRedacted,
          b.monthlyAmountCents,
          b.financialRedacted,
        ),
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
      dataIndex: 'totalAmountCents',
      key: 'totalAmountCents',
      width: 124,
      minWidth: 100,
      sorter: (a: AssetContract, b: AssetContract) =>
        compareMoney(
          a.totalAmountCents,
          a.financialRedacted,
          b.totalAmountCents,
          b.financialRedacted,
        ),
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
              value: search.keyword,
              onChange: search.setKeyword,
              allowRegex: true,
              regexMode: search.regexMode,
              onRegexModeChange: search.setRegexMode,
              invalid: search.compiled.invalid,
              invalidMessage: search.compiled.error,
              placeholder: '搜索合同号、类型、标题或供应商（支持正则）',
              ariaLabel: '搜索合同',
            }}
          />
        }
        toolbarSummary={formatMatchSummary(filteredContracts.length, allContracts.length)}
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
                try {
                  const vals = await form.validateFields()
                  await mutations.createContract.mutateAsync(vals)
                  void message.success('合同已创建')
                  setCreateOpen(false)
                } catch (err) {
                  if (err && typeof err === 'object' && 'errorFields' in err) return
                  void message.error(err instanceof Error ? err.message : '创建合同失败')
                }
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
