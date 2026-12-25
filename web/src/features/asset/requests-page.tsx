import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { App, Button, Descriptions, Form, Input, Select, Space } from 'antd'
import { Link, useSearchParams } from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { matchesCompiledSearch, useResourceSearch } from '@/utils/resource-search'
import { tableColumnPresets } from '@/utils/table-columns'
import { assetApi } from './api'
import { AssetAdminTable } from './asset-admin-table'
import { compareText, formatMatchSummary } from './asset-sort'
import {
  APPROVAL_MODE_LABELS,
  APPROVAL_STATUS_LABELS,
  REQUEST_KIND_LABELS,
  REQUEST_STATUS_LABELS,
  labelOf,
  mapAssetStatusTone,
} from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import type { AssetRequest } from './types'
import './asset.css'

export function AssetRequestsPage() {
  const { message } = App.useApp()
  const [searchParams, setSearchParams] = useSearchParams()
  const statusFilter = searchParams.get('status') || 'all'
  const search = useResourceSearch()
  const [selected, setSelected] = useState<AssetRequest | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [fulfillOpen, setFulfillOpen] = useState(false)
  const [assetSearchInput, setAssetSearchInput] = useState('')
  const [assetSearchTerm, setAssetSearchTerm] = useState('')
  const [createForm] = Form.useForm()
  const [fulfillForm] = Form.useForm()
  const mutations = useAssetMutations()
  const requestsQuery = useQuery(
    assetQueries.requests({ status: statusFilter === 'all' ? undefined : statusFilter }),
  )
  useEffect(() => {
    const timer = window.setTimeout(() => setAssetSearchTerm(assetSearchInput.trim()), 250)
    return () => window.clearTimeout(timer)
  }, [assetSearchInput])
  const assetsQuery = useQuery({
    ...assetQueries.items({ pageSize: 50, search: assetSearchTerm || undefined }),
    enabled: createOpen || fulfillOpen,
  })
  const handleDownloadPdf = (requestId: string) => {
    void assetApi.downloadReceiptPdf(requestId).catch((err: unknown) => {
      void message.error(err instanceof Error ? err.message : '下载 PDF 签收单失败')
    })
  }
  const runRequestMutation = async (fn: () => Promise<AssetRequest>, successText: string) => {
    try {
      const res = await fn()
      setSelected(res)
      void message.success(successText)
    } catch (err) {
      void message.error(err instanceof Error ? err.message : '操作失败')
    }
  }

  const setStatusFilter = (nextStatus: string) => {
    const next = new URLSearchParams(searchParams)
    if (nextStatus === 'all') next.delete('status')
    else next.set('status', nextStatus)
    setSearchParams(next, { replace: true })
  }

  const allRequests = useMemo(() => requestsQuery.data ?? [], [requestsQuery.data])
  const filteredRequests = useMemo(
    () =>
      allRequests.filter((r) =>
        matchesCompiledSearch(
          [
            r.requestNo,
            r.requestKind,
            labelOf(REQUEST_KIND_LABELS, r.requestKind),
            r.status,
            labelOf(REQUEST_STATUS_LABELS, r.status),
            r.approvalMode,
            labelOf(APPROVAL_MODE_LABELS, r.approvalMode),
            r.targetUserId,
            r.requesterUserId,
            r.reason,
          ],
          search.compiled,
        ),
      ),
    [allRequests, search.compiled],
  )

  const openFulfill = (req: AssetRequest) => {
    setSelected(req)
    fulfillForm.setFieldsValue({
      newAssetId: req.newAssetId,
      oldAssetId: req.oldAssetId,
      oldAssetNextStatus: 'in_stock',
    })
    setFulfillOpen(true)
  }

  const columns = [
    {
      title: '工单号',
      dataIndex: 'requestNo',
      key: 'requestNo',
      width: 172,
      minWidth: 130,
      sorter: (a: AssetRequest, b: AssetRequest) => compareText(a.requestNo, b.requestNo),
      render: (value: string, record: AssetRequest) => (
        <Button type="link" className="soha-asset-table-link" onClick={() => setSelected(record)}>
          <TableCellText value={value} />
        </Button>
      ),
    },
    {
      title: '类型',
      dataIndex: 'requestKind',
      key: 'requestKind',
      width: 108,
      minWidth: 88,
      sorter: (a: AssetRequest, b: AssetRequest) =>
        compareText(
          labelOf(REQUEST_KIND_LABELS, a.requestKind),
          labelOf(REQUEST_KIND_LABELS, b.requestKind),
        ),
      render: (value: string) => (
        <MetadataTag label={labelOf(REQUEST_KIND_LABELS, value)} tone="blue" />
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 108,
      minWidth: 88,
      sorter: (a: AssetRequest, b: AssetRequest) =>
        compareText(
          labelOf(REQUEST_STATUS_LABELS, a.status),
          labelOf(REQUEST_STATUS_LABELS, b.status),
        ),
      render: (value: string) => (
        <StatusTag value={mapAssetStatusTone(value)} label={labelOf(REQUEST_STATUS_LABELS, value)} />
      ),
    },
    {
      title: '审批通道',
      dataIndex: 'approvalMode',
      key: 'approvalMode',
      width: 136,
      minWidth: 108,
      sorter: (a: AssetRequest, b: AssetRequest) =>
        compareText(
          labelOf(APPROVAL_MODE_LABELS, a.approvalMode),
          labelOf(APPROVAL_MODE_LABELS, b.approvalMode),
        ),
      render: (value: string) => (
        <MetadataTag label={labelOf(APPROVAL_MODE_LABELS, value)} tone="cyan" />
      ),
    },
    {
      title: '目标员工',
      dataIndex: 'targetUserId',
      key: 'targetUserId',
      width: 150,
      minWidth: 108,
      sorter: (a: AssetRequest, b: AssetRequest) => compareText(a.targetUserId, b.targetUserId),
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '原因',
      dataIndex: 'reason',
      key: 'reason',
      width: 240,
      minWidth: 140,
      sorter: (a: AssetRequest, b: AssetRequest) => compareText(a.reason, b.reason),
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      ...tableColumnPresets.action,
      render: (_: unknown, record: AssetRequest) => (
        <TableRowActionMenu
          targetLabel={record.requestNo}
          items={[
            {
              key: 'view',
              icon: <AnimatedIcon name="eye" />,
              label: '查看 / 处理',
              onClick: () => setSelected(record),
            },
            ...(record.status === 'draft'
              ? [
                  {
                    key: 'submit',
                    icon: <AnimatedIcon name="send" />,
                    label: '提交审批',
                    onClick: () =>
                      void runRequestMutation(
                        () => mutations.submitRequest.mutateAsync(record.id),
                        '已提交',
                      ),
                  },
                ]
              : []),
            ...(record.status === 'pending_approval'
              ? [
                  {
                    key: 'approve',
                    icon: <AnimatedIcon name="check" />,
                    label: '批准',
                    onClick: () =>
                      void runRequestMutation(
                        () =>
                          mutations.approveRequest.mutateAsync({
                            id: record.id,
                            decision: 'approve',
                          }),
                        '已批准',
                      ),
                  },
                  {
                    key: 'reject',
                    icon: <AnimatedIcon name="x-circle" />,
                    label: '驳回',
                    danger: true,
                    onClick: () =>
                      void runRequestMutation(
                        () =>
                          mutations.approveRequest.mutateAsync({
                            id: record.id,
                            decision: 'reject',
                          }),
                        '已驳回',
                      ),
                  },
                ]
              : []),
            ...(record.status === 'pending_fulfillment' || record.status === 'approved'
              ? [
                  {
                    key: 'fulfill',
                    icon: <AnimatedIcon name="box" />,
                    label: '发放设备并生成签收单',
                    onClick: () => openFulfill(record),
                  },
                ]
              : []),
            ...(record.status === 'pending_signoff'
              ? [
                  {
                    key: 'resend',
                    icon: <AnimatedIcon name="refresh-cw" />,
                    label: '重发签收提醒',
                    onClick: () =>
                      void runRequestMutation(
                        () => mutations.resendSignoff.mutateAsync(record.id),
                        '已重新推送签收提醒',
                      ),
                  },
                ]
              : []),
            ...(record.status === 'completed'
              ? [
                  {
                    key: 'pdf',
                    icon: <AnimatedIcon name="download" />,
                    label: '下载 PDF 签收单',
                    onClick: () => handleDownloadPdf(record.id),
                  },
                ]
              : []),
          ]}
        />
      ),
    },
  ]

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-requests-page">
      <AssetAdminTable
        tableId="requests"
        rowKey="id"
        columns={columns}
        dataSource={filteredRequests}
        loading={requestsQuery.isLoading}
        error={requestsQuery.error}
        hasReadData={requestsQuery.data !== undefined}
        onRetry={() => void requestsQuery.refetch()}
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
              placeholder: '搜索工单号、类型、员工或原因（支持正则）',
              ariaLabel: '搜索流转工单',
            }}
            segments={{
              'aria-label': '按状态筛选流转单',
              value: statusFilter,
              onChange: (value) => setStatusFilter(String(value)),
              options: [
                { value: 'all', label: '全部' },
                { value: 'pending_approval', label: '待审批' },
                { value: 'pending_fulfillment', label: '待发放' },
                { value: 'pending_signoff', label: '待签收' },
                { value: 'completed', label: '已完成' },
              ],
            }}
          />
        }
        toolbarSummary={formatMatchSummary(filteredRequests.length, allRequests.length, '单')}
        onRefresh={() => void requestsQuery.refetch()}
        refreshing={requestsQuery.isFetching}
        primaryActions={
          <Button
            type="primary"
            icon={<AnimatedIcon name="plus" />}
            onClick={() => {
              createForm.resetFields()
              setCreateOpen(true)
            }}
          >
            新建流转单
          </Button>
        }
        rowClassName={(record: AssetRequest) =>
          selected?.id === record.id ? 'soha-table-row-inspected' : ''
        }
      />

      <SplitInspector
        open={Boolean(selected) && !fulfillOpen}
        width={520}
        title={
          selected
            ? `${selected.requestNo} · ${labelOf(REQUEST_KIND_LABELS, selected.requestKind)}`
            : ''
        }
        onClose={() => setSelected(null)}
      >
        {selected ? (
          <div className="soha-asset-inspector-stack">
            <Descriptions size="small" column={1} bordered>
              <Descriptions.Item label="工单状态">
                <StatusTag
                  value={mapAssetStatusTone(selected.status)}
                  label={labelOf(REQUEST_STATUS_LABELS, selected.status)}
                />
              </Descriptions.Item>
              <Descriptions.Item label="审批状态">
                <Space size={8}>
                  <StatusTag
                    value={mapAssetStatusTone(selected.approvalStatus)}
                    label={labelOf(APPROVAL_STATUS_LABELS, selected.approvalStatus)}
                  />
                  <MetadataTag label={labelOf(APPROVAL_MODE_LABELS, selected.approvalMode)} />
                </Space>
              </Descriptions.Item>
              <Descriptions.Item label="申请人">{selected.requesterUserId}</Descriptions.Item>
              <Descriptions.Item label="目标员工">{selected.targetUserId || '—'}</Descriptions.Item>
              <Descriptions.Item label="旧资产">{selected.oldAssetId || '—'}</Descriptions.Item>
              <Descriptions.Item label="新资产">{selected.newAssetId || '—'}</Descriptions.Item>
              <Descriptions.Item label="原因">{selected.reason || '—'}</Descriptions.Item>
            </Descriptions>

            <Space wrap>
              {selected.status === 'draft' && (
                <Button
                  type="primary"
                  icon={<AnimatedIcon name="send" />}
                  onClick={() =>
                    void runRequestMutation(
                      () => mutations.submitRequest.mutateAsync(selected.id),
                      '已提交',
                    )
                  }
                >
                  提交审批
                </Button>
              )}
              {selected.status === 'pending_approval' && (
                <>
                  <Button
                    type="primary"
                    icon={<AnimatedIcon name="check" />}
                    onClick={() =>
                      void runRequestMutation(
                        () =>
                          mutations.approveRequest.mutateAsync({
                            id: selected.id,
                            decision: 'approve',
                          }),
                        '已批准',
                      )
                    }
                  >
                    批准
                  </Button>
                  <Button
                    danger
                    onClick={() =>
                      void runRequestMutation(
                        () =>
                          mutations.approveRequest.mutateAsync({
                            id: selected.id,
                            decision: 'reject',
                          }),
                        '已驳回',
                      )
                    }
                  >
                    驳回
                  </Button>
                  {selected.approvalMode === 'external' && (
                    <Button
                      icon={<AnimatedIcon name="refresh-cw" />}
                      onClick={() =>
                        void runRequestMutation(
                          () => mutations.syncApproval.mutateAsync(selected.id),
                          '已同步外部审批状态',
                        )
                      }
                    >
                      同步外部审批
                    </Button>
                  )}
                </>
              )}
              {(selected.status === 'pending_fulfillment' || selected.status === 'approved') && (
                <Button type="primary" onClick={() => openFulfill(selected)}>
                  发放并发送签收单
                </Button>
              )}
              {selected.status === 'pending_signoff' && (
                <>
                  <Button
                    onClick={() =>
                      void runRequestMutation(
                        () => mutations.resendSignoff.mutateAsync(selected.id),
                        '已重新推送签收提醒',
                      )
                    }
                  >
                    重发签收提醒
                  </Button>
                  <Link
                    to={
                      selected.signoffTokenPreview
                        ? `/m/assets/signoff/${selected.id}?token=${encodeURIComponent(selected.signoffTokenPreview)}`
                        : `/m/assets/signoff/${selected.id}`
                    }
                  >
                    <Button type="primary">打开 H5 签收页</Button>
                  </Link>
                </>
              )}
              {selected.status === 'completed' && (
                <Button
                  icon={<AnimatedIcon name="download" />}
                  onClick={() => handleDownloadPdf(selected.id)}
                >
                  下载 PDF 签收单
                </Button>
              )}
            </Space>
          </div>
        ) : null}
      </SplitInspector>

      <SplitInspector
        open={createOpen}
        width={480}
        title="新建流转单"
        onClose={() => setCreateOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setCreateOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.createRequest.isPending}
              onClick={async () => {
                try {
                  const vals = await createForm.validateFields()
                  await mutations.createRequest.mutateAsync({ ...vals, submitImmediately: true })
                  void message.success('工单已创建并提交')
                  setCreateOpen(false)
                } catch (err) {
                  if (err && typeof err === 'object' && 'errorFields' in err) return
                  void message.error(err instanceof Error ? err.message : '创建工单失败')
                }
              }}
            >
              创建并提交
            </Button>
          </Space>
        }
      >
        <Form form={createForm} layout="vertical">
          <Form.Item name="requestKind" label="流转类型" rules={[{ required: true }]}>
            <Select
              options={Object.entries(REQUEST_KIND_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="targetUserId" label="目标员工 User ID">
            <Input />
          </Form.Item>
          <Form.Item name="oldAssetId" label="旧资产">
            <Select
              allowClear
              showSearch
              filterOption={false}
              onSearch={setAssetSearchInput}
              loading={assetsQuery.isFetching}
              options={(assetsQuery.data?.items ?? []).map((a) => ({
                value: a.id,
                label: `${a.assetCode} ${a.name}`,
              }))}
            />
          </Form.Item>
          <Form.Item name="newAssetId" label="新资产">
            <Select
              allowClear
              showSearch
              filterOption={false}
              onSearch={setAssetSearchInput}
              loading={assetsQuery.isFetching}
              options={(assetsQuery.data?.items ?? []).map((a) => ({
                value: a.id,
                label: `${a.assetCode} ${a.name}`,
              }))}
            />
          </Form.Item>
          <Form.Item name="reason" label="原因说明">
            <Input.TextArea rows={3} />
          </Form.Item>
        </Form>
      </SplitInspector>

      <SplitInspector
        open={fulfillOpen}
        width={480}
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
                try {
                  const vals = await fulfillForm.validateFields()
                  const res = await mutations.fulfillRequest.mutateAsync({
                    id: selected.id,
                    body: vals,
                  })
                  setSelected(res)
                  setFulfillOpen(false)
                  void message.success('已发放，待员工手写签收')
                } catch (err) {
                  if (err && typeof err === 'object' && 'errorFields' in err) return
                  void message.error(err instanceof Error ? err.message : '发放失败')
                }
              }}
            >
              确认发放
            </Button>
          </Space>
        }
      >
        <Form form={fulfillForm} layout="vertical">
          <Form.Item name="newAssetId" label="发放新资产">
            <Select
              allowClear
              showSearch
              filterOption={false}
              onSearch={setAssetSearchInput}
              loading={assetsQuery.isFetching}
              options={(assetsQuery.data?.items ?? []).map((a) => ({
                value: a.id,
                label: `${a.assetCode} ${a.name}`,
              }))}
            />
          </Form.Item>
          <Form.Item name="oldAssetId" label="回收旧资产（以旧换新）">
            <Select
              allowClear
              showSearch
              filterOption={false}
              onSearch={setAssetSearchInput}
              loading={assetsQuery.isFetching}
              options={(assetsQuery.data?.items ?? []).map((a) => ({
                value: a.id,
                label: `${a.assetCode} ${a.name}`,
              }))}
            />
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
    </div>
  )
}
