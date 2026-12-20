import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  Button,
  Card,
  Col,
  Flex,
  Form,
  Input,
  InputNumber,
  message,
  Row,
  Select,
  Space,
  Statistic,
  Tabs,
  Tag,
  Typography,
} from 'antd'
import { AdminTable } from '@/components/admin-table'
import { SplitInspector } from '@/components/split-card-drawer'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import { formatMoneyCents, type AssetContract } from './types'

const { Text } = Typography

const KIND_LABELS: Record<string, string> = {
  purchase: '采购合同',
  lease: '租赁合同',
  maintenance: '维保合同',
  subscription: '软件订阅',
}

export function AssetContractsPage() {
  const [tab, setTab] = useState<'contracts' | 'waste'>('contracts')
  const [offlineDays, setOfflineDays] = useState(30)
  const [createOpen, setCreateOpen] = useState(false)
  const [form] = Form.useForm()
  const mutations = useAssetMutations()
  const contractsQuery = useQuery(assetQueries.contracts())
  const wasteQuery = useQuery({ ...assetQueries.leaseWaste(offlineDays), enabled: tab === 'waste' })
  const waste = wasteQuery.data

  const contractColumns = [
    { title: '合同号', dataIndex: 'contractNo', key: 'contractNo', render: (v: string) => <Text code>{v}</Text> },
    {
      title: '类型',
      dataIndex: 'contractKind',
      key: 'contractKind',
      render: (v: string) => <Tag>{KIND_LABELS[v] ?? v}</Tag>,
    },
    { title: '标题', dataIndex: 'title', key: 'title' },
    { title: '供应商/出租方', dataIndex: 'vendorName', key: 'vendorName' },
    { title: '到期日', dataIndex: 'endDate', key: 'endDate', render: (v?: string) => v || '—' },
    {
      title: '月租金',
      key: 'monthlyAmountCents',
      render: (_: unknown, r: AssetContract) => formatMoneyCents(r.monthlyAmountCents, r.financialRedacted, r.currency),
    },
    {
      title: '总金额',
      key: 'totalAmountCents',
      render: (_: unknown, r: AssetContract) => formatMoneyCents(r.totalAmountCents, r.financialRedacted, r.currency),
    },
  ]

  const wasteColumns = [
    { title: '资产编号', dataIndex: 'assetCode', key: 'assetCode', render: (v: string) => <Text code>{v}</Text> },
    { title: '名称', dataIndex: 'name', key: 'name' },
    { title: '使用人', dataIndex: 'holderUserId', key: 'holderUserId', render: (v?: string) => v || '—' },
    { title: '离线天数', dataIndex: 'offlineDays', key: 'offlineDays' },
    { title: '原因', dataIndex: 'reason', key: 'reason' },
    {
      title: '月浪费租金',
      key: 'monthlyCostCents',
      render: (_: unknown, r: { monthlyCostCents?: number | null }) =>
        formatMoneyCents(r.monthlyCostCents, waste?.financialRedacted),
    },
  ]

  return (
    <Flex vertical gap={12} data-testid="asset-contracts-page">
      <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
        <Tabs
          activeKey={tab}
          onChange={(k) => setTab(k as typeof tab)}
          items={[
            { key: 'contracts', label: '四合一合同台账' },
            { key: 'waste', label: '租赁浪费分析' },
          ]}
        />
        {tab === 'contracts' ? (
          <Button
            type="primary"
            onClick={() => {
              form.resetFields()
              form.setFieldsValue({ contractKind: 'lease', billingCycle: 'monthly', currency: 'CNY', remindDaysBefore: 30 })
              setCreateOpen(true)
            }}
          >
            新建合同
          </Button>
        ) : (
          <Space>
            <Text type="secondary">离线阈值（天）</Text>
            <InputNumber min={7} max={180} value={offlineDays} onChange={(v) => setOfflineDays(v ?? 30)} />
          </Space>
        )}
      </Flex>

      {tab === 'contracts' ? (
        <AdminTable
          rowKey="id"
          columns={contractColumns}
          dataSource={contractsQuery.data ?? []}
          loading={contractsQuery.isLoading}
          onRefresh={() => contractsQuery.refetch()}
        />
      ) : (
        <Flex vertical gap={12}>
          <Row gutter={[12, 12]}>
            <Col xs={12} md={6}>
              <Card size="small"><Statistic title="租入设备总数" value={waste?.totalLeasedAssets ?? 0} /></Card>
            </Col>
            <Col xs={12} md={6}>
              <Card size="small"><Statistic title="闲置/离线数" value={waste?.wastedAssetCount ?? 0} /></Card>
            </Col>
            <Col xs={12} md={6}>
              <Card size="small">
                <Statistic title="月度浪费估算" value={formatMoneyCents(waste?.monthlyWasteCents, waste?.financialRedacted)} />
              </Card>
            </Col>
            <Col xs={12} md={6}>
              <Card size="small">
                <Statistic title="年化浪费估算" value={formatMoneyCents(waste?.annualizedWasteCents, waste?.financialRedacted)} />
              </Card>
            </Col>
          </Row>
          <AdminTable
            rowKey="assetId"
            columns={wasteColumns}
            dataSource={waste?.items ?? []}
            loading={wasteQuery.isLoading}
            onRefresh={() => wasteQuery.refetch()}
          />
        </Flex>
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
          <Form.Item name="contractNo" label="合同编号" rules={[{ required: true }]}><Input /></Form.Item>
          <Form.Item name="contractKind" label="合同类型" rules={[{ required: true }]}>
            <Select options={Object.entries(KIND_LABELS).map(([value, label]) => ({ value, label }))} />
          </Form.Item>
          <Form.Item name="title" label="标题" rules={[{ required: true }]}><Input /></Form.Item>
          <Form.Item name="vendorName" label="供应商/出租方" rules={[{ required: true }]}><Input /></Form.Item>
          <Form.Item name="startDate" label="开始日期"><Input placeholder="YYYY-MM-DD" /></Form.Item>
          <Form.Item name="endDate" label="到期日期"><Input placeholder="YYYY-MM-DD" /></Form.Item>
          <Form.Item name="monthlyAmountCents" label="月金额（分）"><InputNumber style={{ width: '100%' }} /></Form.Item>
          <Form.Item name="totalAmountCents" label="总金额（分）"><InputNumber style={{ width: '100%' }} /></Form.Item>
        </Form>
      </SplitInspector>
    </Flex>
  )
}
