import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  App,
  Button,
  Card,
  Flex,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
} from 'antd'
import type { TableColumnsType } from 'antd'
import type {
  WorkInvite,
  WorkInviteCreateRequest,
  WorkSeat,
  WorkSeatGrantRequest,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { AdminTable } from '@/components/admin-table'
import { ManagementState } from '@/components/management-list'
import { StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import {
  useCreateWorkInvite,
  useRevokeWorkInvite,
  useRevokeWorkSeat,
  useUpdateWorkSeatSettings,
  useUpsertWorkSeat,
  workGovernanceQueries,
} from './queries'

export function SeatsInvitesTab() {
  const { message } = App.useApp()
  const seatsQuery = useQuery(workGovernanceQueries.seats())
  const invitesQuery = useQuery(workGovernanceQueries.invites())

  const updateSettings = useUpdateWorkSeatSettings()
  const upsertSeat = useUpsertWorkSeat()
  const revokeSeat = useRevokeWorkSeat()
  const createInvite = useCreateWorkInvite()
  const revokeInvite = useRevokeWorkInvite()

  const overview = seatsQuery.data
  const invites = invitesQuery.data ?? []

  const [enforceSeatCheck, setEnforceSeatCheck] = useState(false)
  const [seatLimit, setSeatLimit] = useState(0)
  const [seatModalOpen, setSeatModalOpen] = useState(false)
  const [inviteModalOpen, setInviteModalOpen] = useState(false)

  const [seatForm] = Form.useForm<WorkSeatGrantRequest>()
  const [inviteForm] = Form.useForm<WorkInviteCreateRequest>()

  useEffect(() => {
    if (overview?.settings) {
      setEnforceSeatCheck(overview.settings.enforceSeatCheck)
      setSeatLimit(overview.settings.seatLimit)
    }
  }, [overview?.settings])

  const copyInviteLink = async (invite: WorkInvite) => {
    const server = typeof window !== 'undefined' ? window.location.origin : ''
    const url = server
      ? `sohawork://invite?server=${encodeURIComponent(server)}&code=${encodeURIComponent(invite.code)}`
      : invite.deepLink
    try {
      await navigator.clipboard.writeText(url)
      message.success(`已复制邀请链接：${invite.code}`)
    } catch {
      message.info(url)
    }
  }

  const handleSaveSettings = async () => {
    try {
      await updateSettings.mutateAsync({ enforceSeatCheck, seatLimit })
      message.success('席位准入策略已保存')
    } catch (err) {
      message.error(err instanceof Error ? err.message : '保存失败')
    }
  }

  const handleGrantSeat = async (values: WorkSeatGrantRequest) => {
    try {
      await upsertSeat.mutateAsync(values)
      message.success(`已为用户 ${values.userId} 分配席位`)
      setSeatModalOpen(false)
      seatForm.resetFields()
    } catch (err) {
      message.error(err instanceof Error ? err.message : '分配失败')
    }
  }

  const handleCreateInvite = async (values: WorkInviteCreateRequest) => {
    try {
      const inv = await createInvite.mutateAsync(values)
      message.success(`已生成邀请码：${inv.code}`)
      setInviteModalOpen(false)
      inviteForm.resetFields()
    } catch (err) {
      message.error(err instanceof Error ? err.message : '生成邀请码失败')
    }
  }

  const seatColumns: TableColumnsType<WorkSeat> = [
    {
      title: '成员',
      key: 'user',
      render: (_, row) => (
        <Space orientation="vertical" size={0} style={{ maxWidth: '100%' }}>
          <Typography.Text strong ellipsis={{ tooltip: true }}>
            {row.displayName || row.userId}
          </Typography.Text>
          <Typography.Text type="secondary" ellipsis={{ tooltip: true }} style={{ fontSize: 12 }}>
            {row.userId}
            {row.email ? ` · ${row.email}` : ''}
          </Typography.Text>
        </Space>
      ),
    },
    { title: '组织', dataIndex: 'orgId', key: 'orgId', width: 120 },
    {
      title: '角色',
      dataIndex: 'role',
      key: 'role',
      width: 90,
      render: (val: string) => <Tag color={val === 'admin' ? 'blue' : 'default'}>{val}</Tag>,
    },
    {
      title: '来源',
      dataIndex: 'source',
      key: 'source',
      width: 100,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 100,
      render: (val: string) => (
        <StatusTag
          value={val === 'active' ? 'active' : val === 'revoked' ? 'error' : 'warning'}
          label={val}
        />
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 64,
      render: (_, row) =>
        row.status === 'active' ? (
          <TableRowActionMenu
            targetLabel={row.displayName || row.userId}
            loading={revokeSeat.isPending}
            items={[
              {
                key: 'revoke',
                label: '吊销',
                danger: true,
              },
            ]}
            onSelect={(key) => {
              if (key === 'revoke') {
                void revokeSeat
                  .mutateAsync(row.userId)
                  .then(() => message.success('席位已吊销'))
                  .catch((err: unknown) =>
                    message.error(err instanceof Error ? err.message : '吊销失败'),
                  )
              }
            }}
          />
        ) : null,
    },
  ]

  const inviteColumns: TableColumnsType<WorkInvite> = [
    {
      title: '邀请码',
      dataIndex: 'code',
      key: 'code',
      render: (val: string) => <Typography.Text code>{val}</Typography.Text>,
    },
    { title: '组织', dataIndex: 'orgId', key: 'orgId', width: 120 },
    { title: '角色', dataIndex: 'role', key: 'role', width: 80 },
    {
      title: '使用量',
      key: 'usage',
      width: 100,
      render: (_, row) => `${row.usedCount} / ${row.maxUses}`,
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 100,
      render: (val: string) => (
        <StatusTag
          value={val === 'active' ? 'active' : val === 'exhausted' ? 'warning' : 'error'}
          label={val}
        />
      ),
    },
    { title: '备注', dataIndex: 'note', key: 'note', ellipsis: true },
    {
      title: '操作',
      key: 'actions',
      width: 64,
      render: (_, row) => (
        <TableRowActionMenu
          targetLabel={row.code}
          loading={revokeInvite.isPending}
          items={[
            {
              key: 'copy',
              label: '复制链接',
            },
            ...(row.status === 'active'
              ? [
                  {
                    key: 'revoke',
                    label: '吊销',
                    danger: true,
                  },
                ]
              : []),
          ]}
          onSelect={(key) => {
            if (key === 'copy') {
              void copyInviteLink(row)
            } else if (key === 'revoke') {
              void revokeInvite
                .mutateAsync(row.id)
                .then(() => message.success('邀请码已吊销'))
                .catch((err: unknown) =>
                  message.error(err instanceof Error ? err.message : '吊销失败'),
                )
            }
          }}
        />
      ),
    },
  ]

  const activeSeats = overview?.activeSeats ?? 0
  const limitLabel = overview?.settings.seatLimit ? `${overview.settings.seatLimit}` : '不限'

  return (
    <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
      <Card size="small">
        <Flex gap={16} wrap="wrap" align="center" justify="space-between">
          <Flex gap={16} wrap="wrap" align="center">
            <Space size={8}>
              <Typography.Text>强制席位准入</Typography.Text>
              <Switch
                aria-label="强制席位准入"
                checked={enforceSeatCheck}
                onChange={setEnforceSeatCheck}
              />
            </Space>
            <Space size={8}>
              <Typography.Text>席位上限 (0=不限)</Typography.Text>
              <InputNumber
                aria-label="席位上限"
                min={0}
                max={100000}
                value={seatLimit}
                onChange={(val) => setSeatLimit(typeof val === 'number' ? val : 0)}
              />
            </Space>
            <Button
              type="primary"
              loading={updateSettings.isPending}
              onClick={() => void handleSaveSettings()}
            >
              保存策略
            </Button>
          </Flex>
          <Tag color={enforceSeatCheck ? 'blue' : 'default'}>
            已激活席位 {activeSeats} / {limitLabel}
          </Tag>
        </Flex>
      </Card>

      <Card
        size="small"
        title="成员席位"
        extra={
          <Button type="primary" size="small" onClick={() => setSeatModalOpen(true)}>
            分配席位
          </Button>
        }
      >
        <AdminTable
          rowKey="id"
          tableSize="small"
          columns={seatColumns}
          dataSource={overview?.seats ?? []}
          loading={seatsQuery.isLoading}
          error={seatsQuery.error}
          hasReadData={seatsQuery.isSuccess}
          onRetry={() => void seatsQuery.refetch()}
          empty={
            <ManagementState
              title="暂无成员席位"
              description="开启强制席位准入后，仅已分配席位或持有邀请码的员工可接入 Soha Work。"
            />
          }
        />
      </Card>

      <Card
        size="small"
        title="团队邀请码"
        extra={
          <Button type="primary" size="small" onClick={() => setInviteModalOpen(true)}>
            生成邀请码
          </Button>
        }
      >
        <AdminTable
          rowKey="id"
          tableSize="small"
          columns={inviteColumns}
          dataSource={invites}
          loading={invitesQuery.isLoading}
          error={invitesQuery.error}
          hasReadData={invitesQuery.isSuccess}
          onRetry={() => void invitesQuery.refetch()}
          empty={
            <ManagementState
              title="暂无邀请码"
              description="生成团队邀请码并分享 sohawork:// 链接，成员登录后即可自动激活席位。"
            />
          }
        />
      </Card>

      <Modal
        title="分配 Soha Work 席位"
        open={seatModalOpen}
        onCancel={() => setSeatModalOpen(false)}
        onOk={() => seatForm.submit()}
        confirmLoading={upsertSeat.isPending}
        destroyOnHidden
      >
        <Form
          form={seatForm}
          layout="vertical"
          initialValues={{ orgId: 'default', role: 'member' }}
          onFinish={(values) => void handleGrantSeat(values)}
        >
          <Form.Item name="userId" label="用户 ID" rules={[{ required: true, message: '请输入用户 ID' }]}>
            <Input placeholder="例如：user-123 或工号" />
          </Form.Item>
          <Form.Item name="displayName" label="显示名称">
            <Input placeholder="例如：林小满" />
          </Form.Item>
          <Form.Item name="email" label="邮箱">
            <Input placeholder="name@company.com" />
          </Form.Item>
          <Form.Item name="orgId" label="组织 / 部门">
            <Input placeholder="default" />
          </Form.Item>
          <Form.Item name="role" label="角色">
            <Select
              options={[
                { label: 'member', value: 'member' },
                { label: 'admin', value: 'admin' },
              ]}
            />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title="生成团队邀请码"
        open={inviteModalOpen}
        onCancel={() => setInviteModalOpen(false)}
        onOk={() => inviteForm.submit()}
        confirmLoading={createInvite.isPending}
        destroyOnHidden
      >
        <Form
          form={inviteForm}
          layout="vertical"
          initialValues={{ orgId: 'default', role: 'member', maxUses: 10, expiresInDays: 7 }}
          onFinish={(values) => void handleCreateInvite(values)}
        >
          <Form.Item name="orgId" label="目标组织 / 部门">
            <Input placeholder="default" />
          </Form.Item>
          <Form.Item name="role" label="授予角色">
            <Select
              options={[
                { label: 'member', value: 'member' },
                { label: 'admin', value: 'admin' },
              ]}
            />
          </Form.Item>
          <Form.Item name="maxUses" label="最大可用人数">
            <InputNumber min={1} max={10000} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item name="expiresInDays" label="有效天数">
            <InputNumber min={1} max={365} style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item name="note" label="备注">
            <Input placeholder="例如：销售部门试点批次" />
          </Form.Item>
        </Form>
      </Modal>
    </Space>
  )
}
