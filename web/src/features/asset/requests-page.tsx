import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  Button,
  Descriptions,
  Flex,
  Form,
  Input,
  message,
  Select,
  Space,
  Tag,
  Typography,
} from 'antd'
import { Link } from 'react-router-dom'
import { AdminTable } from '@/components/admin-table'
import { SplitInspector } from '@/components/split-card-drawer'
import { assetApi } from './api'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import type { AssetRequest } from './types'

const { Text } = Typography

const REQUEST_KIND_LABELS: Record<string, string> = {
  claim: '领用',
  replace: '以旧换新',
  borrow: '借用',
  return: '退库',
  transfer: '转交',
  repair: '报修',
  scrap: '报废',
  offboarding_return: '离职回收',
}

export function AssetRequestsPage() {
  const [statusFilter, setStatusFilter] = useState<string | undefined>()
  const [selected, setSelected] = useState<AssetRequest | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [fulfillOpen, setFulfillOpen] = useState(false)
  const [createForm] = Form.useForm()
  const [fulfillForm] = Form.useForm()
  const mutations = useAssetMutations()
  const requestsQuery = useQuery(assetQueries.requests({ status: statusFilter }))
  const assetsQuery = useQuery(assetQueries.items({ pageSize: 200 }))

  const columns = [
    { title: '工单号', dataIndex: 'requestNo', key: 'requestNo', render: (v: string) => <Text code>{v}</Text> },
    {
      title: '类型',
      dataIndex: 'requestKind',
      key: 'requestKind',
      render: (v: string) => <Tag>{REQUEST_KIND_LABELS[v] ?? v}</Tag>,
    },
    { title: '状态', dataIndex: 'status', key: 'status', render: (v: string) => <Tag color="blue">{v}</Tag> },
    { title: '审批通道', dataIndex: 'approvalMode', key: 'approvalMode' },
    { title: '目标员工', dataIndex: 'targetUserId', key: 'targetUserId', render: (v?: string) => v || '—' },
    { title: '原因', dataIndex: 'reason', key: 'reason', ellipsis: true },
    {
      title: '操作',
      key: 'actions',
      render: (_: unknown, r: AssetRequest) => (
        <Button type="link" size="small" onClick={() => setSelected(r)}>处理</Button>
      ),
    },
  ]

  return (
    <Flex vertical gap={12} data-testid="asset-requests-page">
      <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
        <Space>
          <Select
            allowClear
            placeholder="筛选状态"
            style={{ width: 180 }}
            value={statusFilter}
            onChange={setStatusFilter}
            options={[
              { value: 'draft', label: '草稿' },
              { value: 'pending_approval', label: '待审批' },
              { value: 'pending_fulfillment', label: '待发放' },
              { value: 'pending_signoff', label: '待签收' },
              { value: 'completed', label: '已完成' },
            ]}
          />
        </Space>
        <Button type="primary" onClick={() => { createForm.resetFields(); setCreateOpen(true) }}>
          新建流转单
        </Button>
      </Flex>

      <AdminTable
        rowKey="id"
        columns={columns}
        dataSource={requestsQuery.data ?? []}
        loading={requestsQuery.isLoading}
        onRefresh={() => requestsQuery.refetch()}
      />

      <SplitInspector
        open={Boolean(selected) && !fulfillOpen}
        title={selected ? `${selected.requestNo} · ${REQUEST_KIND_LABELS[selected.requestKind] ?? selected.requestKind}` : ''}
        onClose={() => setSelected(null)}
      >
        {selected ? (
          <Flex vertical gap={12}>
            <Descriptions size="small" column={1} bordered>
              <Descriptions.Item label="工单状态"><Tag color="blue">{selected.status}</Tag></Descriptions.Item>
              <Descriptions.Item label="审批状态">{selected.approvalStatus} ({selected.approvalMode})</Descriptions.Item>
              <Descriptions.Item label="申请人">{selected.requesterUserId}</Descriptions.Item>
              <Descriptions.Item label="目标员工">{selected.targetUserId || '—'}</Descriptions.Item>
              <Descriptions.Item label="旧资产">{selected.oldAssetId || '—'}</Descriptions.Item>
              <Descriptions.Item label="新资产">{selected.newAssetId || '—'}</Descriptions.Item>
              <Descriptions.Item label="原因">{selected.reason || '—'}</Descriptions.Item>
            </Descriptions>

            <Space wrap>
              {selected.status === 'draft' && (
                <Button type="primary" onClick={async () => {
                  const res = await mutations.submitRequest.mutateAsync(selected.id)
                  setSelected(res)
                  message.success('已提交')
                }}>提交审批</Button>
              )}
              {selected.status === 'pending_approval' && (
                <>
                  <Button type="primary" onClick={async () => {
                    const res = await mutations.approveRequest.mutateAsync({ id: selected.id, decision: 'approve' })
                    setSelected(res)
                    message.success('已批准')
                  }}>批准</Button>
                  <Button danger onClick={async () => {
                    const res = await mutations.approveRequest.mutateAsync({ id: selected.id, decision: 'reject' })
                    setSelected(res)
                    message.success('已驳回')
                  }}>驳回</Button>
                  {selected.approvalMode === 'external' && (
                    <Button onClick={async () => {
                      const res = await mutations.syncApproval.mutateAsync(selected.id)
                      setSelected(res)
                      message.success('已同步外部审批状态')
                    }}>同步外部审批</Button>
                  )}
                </>
              )}
              {(selected.status === 'pending_fulfillment' || selected.status === 'approved') && (
                <Button type="primary" onClick={() => {
                  fulfillForm.setFieldsValue({
                    newAssetId: selected.newAssetId,
                    oldAssetId: selected.oldAssetId,
                    oldAssetNextStatus: 'in_stock',
                  })
                  setFulfillOpen(true)
                }}>发放并发送签收单</Button>
              )}
              {selected.status === 'pending_signoff' && (
                <>
                  <Button onClick={async () => {
                    await mutations.resendSignoff.mutateAsync(selected.id)
                    message.success('已重新推送签收提醒')
                  }}>重发签收提醒</Button>
                  <Link to={`/m/assets/signoff/${selected.id}`}>
                    <Button type="primary">打开 H5 签收页</Button>
                  </Link>
                </>
              )}
              {selected.status === 'completed' && (
                <Button href={assetApi.receiptPdfUrl(selected.id)} target="_blank">下载 PDF 签收单</Button>
              )}
            </Space>
          </Flex>
        ) : null}
      </SplitInspector>

      <SplitInspector
        open={createOpen}
        title="新建流转单"
        onClose={() => setCreateOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setCreateOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.createRequest.isPending}
              onClick={async () => {
                const vals = await createForm.validateFields()
                await mutations.createRequest.mutateAsync({ ...vals, submitImmediately: true })
                message.success('工单已创建并提交')
                setCreateOpen(false)
              }}
            >
              创建并提交
            </Button>
          </Space>
        }
      >
        <Form form={createForm} layout="vertical">
          <Form.Item name="requestKind" label="流转类型" rules={[{ required: true }]}>
            <Select options={Object.entries(REQUEST_KIND_LABELS).map(([value, label]) => ({ value, label }))} />
          </Form.Item>
          <Form.Item name="targetUserId" label="目标员工 User ID"><Input /></Form.Item>
          <Form.Item name="oldAssetId" label="旧资产">
            <Select allowClear showSearch options={(assetsQuery.data?.items ?? []).map((a) => ({ value: a.id, label: `${a.assetCode} ${a.name}` }))} />
          </Form.Item>
          <Form.Item name="newAssetId" label="新资产">
            <Select allowClear showSearch options={(assetsQuery.data?.items ?? []).map((a) => ({ value: a.id, label: `${a.assetCode} ${a.name}` }))} />
          </Form.Item>
          <Form.Item name="reason" label="原因说明"><Input.TextArea rows={3} /></Form.Item>
        </Form>
      </SplitInspector>

      <SplitInspector
        open={fulfillOpen}
        title="发放设备并生成签收单"
        onClose={() => setFulfillOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setFulfillOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.fulfillRequest.isPending}
              onClick={async () => {
                if (!selected) return
                const vals = await fulfillForm.validateFields()
                const res = await mutations.fulfillRequest.mutateAsync({ id: selected.id, body: vals })
                setSelected(res)
                setFulfillOpen(false)
                message.success('已发放，待员工手写签收')
              }}
            >
              确认发放
            </Button>
          </Space>
        }
      >
        <Form form={fulfillForm} layout="vertical">
          <Form.Item name="newAssetId" label="发放新资产">
            <Select allowClear showSearch options={(assetsQuery.data?.items ?? []).map((a) => ({ value: a.id, label: `${a.assetCode} ${a.name}` }))} />
          </Form.Item>
          <Form.Item name="oldAssetId" label="回收旧资产（以旧换新）">
            <Select allowClear showSearch options={(assetsQuery.data?.items ?? []).map((a) => ({ value: a.id, label: `${a.assetCode} ${a.name}` }))} />
          </Form.Item>
          <Form.Item name="oldAssetNextStatus" label="旧资产去向">
            <Select
              options={[
                { value: 'in_stock', label: '退回可用库存' },
                { value: 'in_repair', label: '转入维修' },
                { value: 'disposed', label: '待报废/处置' },
              ]}
            />
          </Form.Item>
        </Form>
      </SplitInspector>
    </Flex>
  )
}
