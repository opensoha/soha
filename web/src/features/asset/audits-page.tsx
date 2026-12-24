import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  App,
  Button,
  Checkbox,
  Form,
  Input,
  InputNumber,
  Space,
  Typography,
} from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { matchesCompiledSearch, useResourceSearch } from '@/utils/resource-search'
import { tableColumnPresets } from '@/utils/table-columns'
import { AssetAdminTable } from './asset-admin-table'
import { compareNumber, compareText, formatMatchSummary } from './asset-sort'
import {
  AUDIT_RESULT_LABELS,
  AUDIT_STATUS_LABELS,
  AUDIT_TRACK_LABELS,
  labelOf,
  mapAssetStatusTone,
} from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import type { AssetAudit, AssetAuditItem } from './types'
import './asset.css'

const { Text } = Typography

export function AssetAuditsPage() {
  const { message } = App.useApp()
  const [statusFilter, setStatusFilter] = useState('all')
  const search = useResourceSearch()
  const [selected, setSelected] = useState<AssetAudit | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [qrInput, setQrInput] = useState('')
  const [roomQrInput, setRoomQrInput] = useState('')
  const [rfidInput, setRfidInput] = useState('')
  const [form] = Form.useForm()
  const mutations = useAssetMutations()
  const auditsQuery = useQuery(assetQueries.audits())
  const itemsQuery = useQuery(assetQueries.auditItems(selected?.id ?? ''))

  const allAudits = useMemo(() => auditsQuery.data ?? [], [auditsQuery.data])
  const statusScopedAudits = useMemo(
    () =>
      statusFilter === 'all'
        ? allAudits
        : allAudits.filter((audit) => audit.status === statusFilter),
    [allAudits, statusFilter],
  )
  const filteredAudits = useMemo(
    () =>
      statusScopedAudits.filter((audit) =>
        matchesCompiledSearch(
          [
            audit.auditNo,
            audit.title,
            audit.status,
            labelOf(AUDIT_STATUS_LABELS, audit.status),
            ...(audit.enabledTracks ?? []),
            ...(audit.enabledTracks ?? []).map((t) => labelOf(AUDIT_TRACK_LABELS, t)),
            audit.createdBy,
          ],
          search.compiled,
        ),
      ),
    [statusScopedAudits, search.compiled],
  )

  const auditColumns = [
    {
      title: '盘点单号',
      dataIndex: 'auditNo',
      key: 'auditNo',
      width: 172,
      minWidth: 130,
      sorter: (a: AssetAudit, b: AssetAudit) => compareText(a.auditNo, b.auditNo),
      render: (value: string, record: AssetAudit) => (
        <Button type="link" className="soha-asset-table-link" onClick={() => setSelected(record)}>
          <TableCellText value={value} />
        </Button>
      ),
    },
    {
      title: '任务标题',
      dataIndex: 'title',
      key: 'title',
      width: 220,
      minWidth: 140,
      sorter: (a: AssetAudit, b: AssetAudit) => compareText(a.title, b.title),
      render: (value: string) => <TableCellText value={value} />,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 108,
      minWidth: 88,
      sorter: (a: AssetAudit, b: AssetAudit) =>
        compareText(labelOf(AUDIT_STATUS_LABELS, a.status), labelOf(AUDIT_STATUS_LABELS, b.status)),
      render: (value: string) => (
        <StatusTag value={mapAssetStatusTone(value)} label={labelOf(AUDIT_STATUS_LABELS, value)} />
      ),
    },
    {
      title: '启用轨道',
      dataIndex: 'enabledTracks',
      key: 'enabledTracks',
      width: 260,
      minWidth: 180,
      sorter: (a: AssetAudit, b: AssetAudit) =>
        compareText(
          (a.enabledTracks ?? []).map((t) => labelOf(AUDIT_TRACK_LABELS, t)).join(' '),
          (b.enabledTracks ?? []).map((t) => labelOf(AUDIT_TRACK_LABELS, t)).join(' '),
        ),
      render: (tracks: string[]) => (
        <Space size={4} wrap>
          {(tracks ?? []).map((track) => (
            <MetadataTag key={track} label={labelOf(AUDIT_TRACK_LABELS, track)} tone="blue" />
          ))}
        </Space>
      ),
    },
    {
      title: '在线窗口',
      dataIndex: 'onlineWindowDays',
      key: 'onlineWindowDays',
      width: 108,
      minWidth: 88,
      sorter: (a: AssetAudit, b: AssetAudit) =>
        compareNumber(a.onlineWindowDays, b.onlineWindowDays),
      render: (days: number) => <TableCellText value={`${days} 天`} />,
    },
    {
      ...tableColumnPresets.action,
      render: (_: unknown, record: AssetAudit) => (
        <TableRowActionMenu
          targetLabel={record.auditNo}
          items={[
            {
              key: 'view',
              icon: <AnimatedIcon name="eye" />,
              label: '进入核验',
              onClick: () => setSelected(record),
            },
            ...(record.status === 'draft'
              ? [
                  {
                    key: 'start',
                    icon: <AnimatedIcon name="play-circle" />,
                    label: '启动盘点',
                    onClick: async () => {
                      try {
                        const updated = await mutations.startAudit.mutateAsync(record.id)
                        setSelected(updated)
                        void message.success('已冻结基准清单并按人聚合推送盘点卡片')
                      } catch (err) {
                        void message.error(err instanceof Error ? err.message : '启动盘点失败')
                      }
                    },
                  },
                ]
              : []),
            ...(record.status === 'running'
              ? [
                  {
                    key: 'complete',
                    icon: <AnimatedIcon name="check-circle" />,
                    label: '结束盘点',
                    onClick: async () => {
                      try {
                        const done = await mutations.completeAudit.mutateAsync(record.id)
                        setSelected(done)
                        void message.success('盘点任务已结项')
                      } catch (err) {
                        void message.error(err instanceof Error ? err.message : '结项失败')
                      }
                    },
                  },
                ]
              : []),
          ]}
        />
      ),
    },
  ]

  const itemColumns = [
    {
      title: '资产编号',
      dataIndex: 'assetCode',
      key: 'assetCode',
      width: 150,
      sorter: (a: AssetAuditItem, b: AssetAuditItem) => compareText(a.assetCode, b.assetCode),
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '名称',
      dataIndex: 'assetName',
      key: 'assetName',
      sorter: (a: AssetAuditItem, b: AssetAuditItem) => compareText(a.assetName, b.assetName),
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '轨道',
      dataIndex: 'auditTrack',
      key: 'auditTrack',
      width: 110,
      sorter: (a: AssetAuditItem, b: AssetAuditItem) =>
        compareText(
          labelOf(AUDIT_TRACK_LABELS, a.auditTrack),
          labelOf(AUDIT_TRACK_LABELS, b.auditTrack),
        ),
      render: (value: string) => (
        <MetadataTag label={labelOf(AUDIT_TRACK_LABELS, value)} tone="cyan" />
      ),
    },
    {
      title: '应持人',
      dataIndex: 'expectedHolderUserId',
      key: 'expectedHolderUserId',
      width: 120,
      sorter: (a: AssetAuditItem, b: AssetAuditItem) =>
        compareText(a.expectedHolderUserId, b.expectedHolderUserId),
      render: (value?: string) => <TableCellText value={value || '—'} />,
    },
    {
      title: '结果',
      dataIndex: 'resultStatus',
      key: 'resultStatus',
      width: 120,
      sorter: (a: AssetAuditItem, b: AssetAuditItem) =>
        compareText(
          labelOf(AUDIT_RESULT_LABELS, a.resultStatus),
          labelOf(AUDIT_RESULT_LABELS, b.resultStatus),
        ),
      render: (value: string) => (
        <StatusTag value={mapAssetStatusTone(value)} label={labelOf(AUDIT_RESULT_LABELS, value)} />
      ),
    },
    {
      ...tableColumnPresets.action,
      render: (_: unknown, it: AssetAuditItem) =>
        selected && it.resultStatus !== 'matched' ? (
          <TableRowActionMenu
            targetLabel={it.assetCode || it.id}
            items={[
              {
                key: 'match',
                icon: <AnimatedIcon name="check" />,
                label: '复核一致',
                onClick: async () => {
                  try {
                    await mutations.resolveAuditItem.mutateAsync({
                      id: selected.id,
                      auditItemId: it.id,
                      resultStatus: 'matched',
                      note: '管理员复核一致',
                    })
                    void message.success('已更新复核结果')
                  } catch (err) {
                    void message.error(err instanceof Error ? err.message : '复核失败')
                  }
                },
              },
              {
                key: 'missing',
                icon: <AnimatedIcon name="alert-triangle" />,
                label: '标记盘亏',
                danger: true,
                onClick: async () => {
                  try {
                    await mutations.resolveAuditItem.mutateAsync({
                      id: selected.id,
                      auditItemId: it.id,
                      resultStatus: 'missing',
                      note: '管理员复核盘亏',
                    })
                    void message.success('已标记盘亏')
                  } catch (err) {
                    void message.error(err instanceof Error ? err.message : '标记盘亏失败')
                  }
                },
              },
            ]}
          />
        ) : null,
    },
  ]

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-audits-page">
      <AssetAdminTable
        tableId="audits"
        rowKey="id"
        columns={auditColumns}
        dataSource={filteredAudits}
        loading={auditsQuery.isLoading}
        error={auditsQuery.error}
        hasReadData={auditsQuery.data !== undefined}
        onRetry={() => void auditsQuery.refetch()}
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
              placeholder: '搜索盘点单号、任务标题或轨道（支持正则）',
              ariaLabel: '搜索盘点任务',
            }}
            segments={{
              'aria-label': '按状态筛选盘点任务',
              value: statusFilter,
              onChange: (value) => setStatusFilter(String(value)),
              options: [
                { value: 'all', label: '全部' },
                { value: 'draft', label: '草稿' },
                { value: 'running', label: '进行中' },
                { value: 'completed', label: '已完成' },
              ],
            }}
          />
        }
        toolbarSummary={formatMatchSummary(filteredAudits.length, statusScopedAudits.length)}
        onRefresh={() => void auditsQuery.refetch()}
        refreshing={auditsQuery.isFetching}
        primaryActions={
          <Button
            type="primary"
            icon={<AnimatedIcon name="plus" />}
            onClick={() => {
              form.resetFields()
              form.setFieldsValue({
                onlineWindowDays: 14,
                enabledTracks: ['terminal_online', 'im_self', 'room_checklist'],
              })
              setCreateOpen(true)
            }}
          >
            新建盘点任务
          </Button>
        }
        rowClassName={(record: AssetAudit) =>
          selected?.id === record.id ? 'soha-table-row-inspected' : ''
        }
      />

      <SplitInspector
        open={Boolean(selected)}
        title={selected ? `${selected.auditNo} · ${selected.title}` : ''}
        width={560}
        onClose={() => setSelected(null)}
        extra={
          selected ? (
            <Space size={8}>
              {selected.status === 'draft' && (
                <Button
                  type="primary"
                  icon={<AnimatedIcon name="play-circle" />}
                  onClick={async () => {
                    try {
                      const updated = await mutations.startAudit.mutateAsync(selected.id)
                      setSelected(updated)
                      void message.success('已冻结基准清单并按人聚合推送盘点卡片')
                    } catch (err) {
                      void message.error(err instanceof Error ? err.message : '启动盘点失败')
                    }
                  }}
                >
                  启动盘点
                </Button>
              )}
              {selected.status === 'running' && (
                <Button
                  type="primary"
                  icon={<AnimatedIcon name="check-circle" />}
                  onClick={async () => {
                    try {
                      const done = await mutations.completeAudit.mutateAsync(selected.id)
                      setSelected(done)
                      void message.success('盘点任务已结项')
                    } catch (err) {
                      void message.error(err instanceof Error ? err.message : '结项失败')
                    }
                  }}
                >
                  结束盘点
                </Button>
              )}
            </Space>
          ) : null
        }
      >
        {selected ? (
          <div className="soha-asset-inspector-stack">
            <div className="soha-asset-verify-grid">
              <div className="soha-asset-inspector-section">
                <Text strong>QR 扫码核验</Text>
                <div className="soha-asset-inline-form">
                  <Input
                    className="soha-asset-inline-form__grow"
                    placeholder="输入资产二维码编码"
                    value={qrInput}
                    onChange={(e) => setQrInput(e.target.value)}
                  />
                  <Button
                    icon={<AnimatedIcon name="qr-code" />}
                    onClick={async () => {
                      if (!qrInput.trim()) return
                      try {
                        await mutations.verifyAuditQr.mutateAsync({
                          id: selected.id,
                          qrCode: qrInput.trim(),
                        })
                        setQrInput('')
                        void message.success('QR 核验完成')
                      } catch (err) {
                        void message.error(err instanceof Error ? err.message : 'QR 核验失败')
                      }
                    }}
                  >
                    核验 QR
                  </Button>
                </div>
              </div>
              <div className="soha-asset-inspector-section">
                <Text strong>房间码批量核验</Text>
                <div className="soha-asset-inline-form">
                  <Input
                    className="soha-asset-inline-form__grow"
                    placeholder="输入房间/库位二维码"
                    value={roomQrInput}
                    onChange={(e) => setRoomQrInput(e.target.value)}
                  />
                  <Button
                    onClick={async () => {
                      if (!roomQrInput.trim()) return
                      try {
                        const res = await mutations.verifyAuditRoom.mutateAsync({
                          id: selected.id,
                          locationQrCode: roomQrInput.trim(),
                        })
                        setRoomQrInput('')
                        void message.success(`房间核验匹配 ${res.matchedCount} 项`)
                      } catch (err) {
                        void message.error(err instanceof Error ? err.message : '房间核验失败')
                      }
                    }}
                  >
                    核验房间
                  </Button>
                </div>
              </div>
            </div>

            <div className="soha-asset-inspector-section">
              <Text strong>UHF RFID 批量导入</Text>
              <div className="soha-asset-inline-form">
                <Input.TextArea
                  className="soha-asset-inline-form__grow"
                  rows={2}
                  placeholder="粘贴 UHF RFID EPC 列表（逗号或换行分隔）"
                  value={rfidInput}
                  onChange={(e) => setRfidInput(e.target.value)}
                />
                <Button
                  icon={<AnimatedIcon name="upload" />}
                  onClick={async () => {
                    const epcs = rfidInput
                      .split(/[\s,;]+/)
                      .map((s) => s.trim())
                      .filter(Boolean)
                    if (epcs.length === 0) return
                    try {
                      const res = await mutations.importAuditRfid.mutateAsync({
                        id: selected.id,
                        epcs,
                      })
                      setRfidInput('')
                      void message.success(`RFID 匹配 ${res.matchedCount} 项，盘盈 ${res.surplusCount} 项`)
                    } catch (err) {
                      void message.error(err instanceof Error ? err.message : 'RFID 导入失败')
                    }
                  }}
                >
                  导入 RFID
                </Button>
              </div>
            </div>

            <AssetAdminTable
              tableId="audit-items"
              rowKey="id"
              columns={itemColumns}
              dataSource={itemsQuery.data ?? []}
              loading={itemsQuery.isLoading}
              error={itemsQuery.error}
              hasReadData={itemsQuery.data !== undefined}
              onRetry={() => void itemsQuery.refetch()}
              localSorting
              viewportScroll={false}
              enableDensity={false}
              showColumnSettings={false}
              onRefresh={() => void itemsQuery.refetch()}
              refreshing={itemsQuery.isFetching}
            />
          </div>
        ) : null}
      </SplitInspector>

      <SplitInspector
        open={createOpen}
        width={480}
        title="新建盘点任务"
        onClose={() => setCreateOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setCreateOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.createAudit.isPending}
              onClick={async () => {
                try {
                  const vals = await form.validateFields()
                  await mutations.createAudit.mutateAsync(vals)
                  void message.success('盘点任务已创建')
                  setCreateOpen(false)
                } catch (err) {
                  if (err && typeof err === 'object' && 'errorFields' in err) return
                  void message.error(err instanceof Error ? err.message : '创建盘点任务失败')
                }
              }}
            >
              创建
            </Button>
          </Space>
        }
      >
        <Form form={form} layout="vertical">
          <Form.Item name="title" label="任务名称" rules={[{ required: true }]}>
            <Input placeholder="2026 Q4 全员盘点" />
          </Form.Item>
          <Form.Item name="onlineWindowDays" label="终端在线自动核销窗口（天）">
            <InputNumber min={1} max={90} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item name="enabledTracks" label="启用盘点轨道">
            <Checkbox.Group
              options={Object.entries(AUDIT_TRACK_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
        </Form>
      </SplitInspector>
    </div>
  )
}
