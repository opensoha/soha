import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  Button,
  Checkbox,
  Flex,
  Form,
  Input,
  InputNumber,
  message,
  Space,
  Tag,
  Typography,
} from 'antd'
import { AdminTable } from '@/components/admin-table'
import { SplitInspector } from '@/components/split-card-drawer'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import type { AssetAudit, AssetAuditItem } from './types'

const { Text } = Typography

export function AssetAuditsPage() {
  const [selected, setSelected] = useState<AssetAudit | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [qrInput, setQrInput] = useState('')
  const [roomQrInput, setRoomQrInput] = useState('')
  const [rfidInput, setRfidInput] = useState('')
  const [form] = Form.useForm()
  const mutations = useAssetMutations()
  const auditsQuery = useQuery(assetQueries.audits())
  const itemsQuery = useQuery(assetQueries.auditItems(selected?.id ?? ''))

  const auditColumns = [
    { title: '盘点单号', dataIndex: 'auditNo', key: 'auditNo', render: (v: string) => <Text code>{v}</Text> },
    { title: '任务标题', dataIndex: 'title', key: 'title' },
    { title: '状态', dataIndex: 'status', key: 'status', render: (v: string) => <Tag color="blue">{v}</Tag> },
    {
      title: '启用轨道',
      dataIndex: 'enabledTracks',
      key: 'enabledTracks',
      render: (tracks: string[]) => (tracks ?? []).map((t) => <Tag key={t}>{t}</Tag>),
    },
    {
      title: '操作',
      key: 'actions',
      render: (_: unknown, r: AssetAudit) => (
        <Space>
          {r.status === 'draft' && (
            <Button
              size="small"
              type="primary"
              onClick={async () => {
                const updated = await mutations.startAudit.mutateAsync(r.id)
                setSelected(updated)
                message.success('已冻结基准清单并按人聚合推送盘点卡片')
              }}
            >
              启动盘点
            </Button>
          )}
          <Button type="link" size="small" onClick={() => setSelected(r)}>详情</Button>
        </Space>
      ),
    },
  ]

  const itemColumns = [
    { title: '资产编号', dataIndex: 'assetCode', key: 'assetCode', render: (v?: string) => v ? <Text code>{v}</Text> : '—' },
    { title: '名称', dataIndex: 'assetName', key: 'assetName' },
    { title: '轨道', dataIndex: 'auditTrack', key: 'auditTrack' },
    { title: '应持人', dataIndex: 'expectedHolderUserId', key: 'expectedHolderUserId', render: (v?: string) => v || '—' },
    {
      title: '结果',
      dataIndex: 'resultStatus',
      key: 'resultStatus',
      render: (v: string) => (
        <Tag color={v === 'matched' ? 'green' : v === 'moved_during_audit' ? 'purple' : v === 'pending' ? 'default' : 'red'}>
          {v}
        </Tag>
      ),
    },
    {
      title: '差异处置',
      key: 'actions',
      render: (_: unknown, it: AssetAuditItem) =>
        selected && it.resultStatus !== 'matched' ? (
          <Button
            size="small"
            type="link"
            onClick={async () => {
              await mutations.resolveAuditItem.mutateAsync({
                id: selected.id,
                auditItemId: it.id,
                resultStatus: 'matched',
                note: '管理员复核一致',
              })
              message.success('已更新复核结果')
            }}
          >
            复核一致
          </Button>
        ) : null,
    },
  ]

  return (
    <Flex vertical gap={12} data-testid="asset-audits-page">
      <Flex justify="space-between" align="center">
        <Text type="secondary">四轨分流盘点：终端在线自动核销、每人 1 张 IM 卡片自盘、房间清单与 UHF RFID 批量导入。</Text>
        <Button
          type="primary"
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
      </Flex>

      <AdminTable
        rowKey="id"
        columns={auditColumns}
        dataSource={auditsQuery.data ?? []}
        loading={auditsQuery.isLoading}
        onRefresh={() => auditsQuery.refetch()}
      />

      <SplitInspector
        open={Boolean(selected)}
        title={selected ? `${selected.auditNo} · ${selected.title}` : ''}
        width={680}
        onClose={() => setSelected(null)}
        extra={
          selected && selected.status === 'running' ? (
            <Button
              size="small"
              type="primary"
              onClick={async () => {
                const done = await mutations.completeAudit.mutateAsync(selected.id)
                setSelected(done)
                message.success('盘点任务已结项')
              }}
            >
              结束盘点
            </Button>
          ) : null
        }
      >
        {selected ? (
          <Flex vertical gap={12}>
            <Flex gap={8} wrap="wrap">
              <Input
                size="small"
                placeholder="扫码核验 QR"
                style={{ width: 160 }}
                value={qrInput}
                onChange={(e) => setQrInput(e.target.value)}
              />
              <Button
                size="small"
                onClick={async () => {
                  if (!qrInput.trim()) return
                  await mutations.verifyAuditQr.mutateAsync({ id: selected.id, qrCode: qrInput.trim() })
                  setQrInput('')
                  message.success('QR 核验完成')
                }}
              >
                核验 QR
              </Button>
              <Input
                size="small"
                placeholder="房间码批量核验"
                style={{ width: 160 }}
                value={roomQrInput}
                onChange={(e) => setRoomQrInput(e.target.value)}
              />
              <Button
                size="small"
                onClick={async () => {
                  if (!roomQrInput.trim()) return
                  const res = await mutations.verifyAuditRoom.mutateAsync({ id: selected.id, locationQrCode: roomQrInput.trim() })
                  setRoomQrInput('')
                  message.success(`房间核验匹配 ${res.matchedCount} 项`)
                }}
              >
                核验房间
              </Button>
            </Flex>
            <Flex gap={8}>
              <Input.TextArea
                rows={2}
                placeholder="粘贴 UHF RFID EPC 列表（逗号或换行分隔）"
                value={rfidInput}
                onChange={(e) => setRfidInput(e.target.value)}
              />
              <Button
                onClick={async () => {
                  const epcs = rfidInput.split(/[\s,;]+/).map((s) => s.trim()).filter(Boolean)
                  if (epcs.length === 0) return
                  const res = await mutations.importAuditRfid.mutateAsync({ id: selected.id, epcs })
                  setRfidInput('')
                  message.success(`RFID 匹配 ${res.matchedCount} 项，盘盈 ${res.surplusCount} 项`)
                }}
              >
                导入 RFID
              </Button>
            </Flex>
            <AdminTable
              rowKey="id"
              columns={itemColumns}
              dataSource={itemsQuery.data ?? []}
              loading={itemsQuery.isLoading}
              onRefresh={() => itemsQuery.refetch()}
            />
          </Flex>
        ) : null}
      </SplitInspector>

      <SplitInspector
        open={createOpen}
        title="新建盘点任务"
        onClose={() => setCreateOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setCreateOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.createAudit.isPending}
              onClick={async () => {
                const vals = await form.validateFields()
                await mutations.createAudit.mutateAsync(vals)
                message.success('盘点任务已创建')
                setCreateOpen(false)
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
          <Form.Item name="onlineWindowDays" label="终端在线核销窗口（天）">
            <InputNumber min={1} max={90} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item name="enabledTracks" label="盘点轨道">
            <Checkbox.Group
              options={[
                { value: 'terminal_online', label: '终端在线自动核销' },
                { value: 'im_self', label: '员工自助盘点（每人聚合1张卡）' },
                { value: 'room_checklist', label: '公共空间/会议室清单' },
              ]}
            />
          </Form.Item>
        </Form>
      </SplitInspector>
    </Flex>
  )
}
