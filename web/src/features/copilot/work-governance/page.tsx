import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  App,
  Button,
  Card,
  Col,
  Descriptions,
  Divider,
  Flex,
  Form,
  Input,
  Modal,
  Row,
  Select,
  Space,
  Statistic,
  Tabs,
  Tag,
  Typography,
} from 'antd'
import type { TableColumnsType } from 'antd'
import type {
  WorkAdminSessionSummary,
  WorkCatalogAsset,
  WorkTeamAdoptionItem,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { AdminTable } from '@/components/admin-table'
import { ManagementRefreshButton, ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { readableQueryData } from '@/utils/query-feedback'
import type { WorkSessionFilters } from './api'
import {
  useExtractWorkSkill,
  usePromoteWorkDataset,
  useUpdateWorkSessionTags,
  workGovernanceQueries,
} from './queries'
import { SeatsInvitesTab } from './SeatsInvitesTab'

const KIND_LABELS: Record<string, string> = {
  assistant: '助手',
  team: '团队',
  skill: '技能',
  http_tool: 'HTTP 工具',
}

const VISIBILITY_LABELS: Record<string, string> = {
  private: '个人',
  department: '部门',
  organization: '全员',
}

export function AIWorkGovernancePage() {
  const { message } = App.useApp()
  const permissionQuery = usePermissionSnapshot()
  const snapshot = readableQueryData(permissionQuery)?.data
  const canExtractSkill = hasPermission(snapshot, 'ai.gateway.skills.create')
  const canPromoteDataset = hasPermission(snapshot, 'ai.evaluations.create')
  const canReadCatalog = hasPermission(snapshot, 'observe.ai.chat')

  const [filters, setFilters] = useState<WorkSessionFilters>({ limit: 50 })
  const [searchDraft, setSearchDraft] = useState('')
  const [tagDraft, setTagDraft] = useState('')
  const [dlpFilter, setDlpFilter] = useState<string>('')
  const [selectedSessionId, setSelectedSessionId] = useState<string | undefined>()
  const [sessionTagsInput, setSessionTagsInput] = useState('')
  const [skillModalOpen, setSkillModalOpen] = useState(false)
  const [datasetModalOpen, setDatasetModalOpen] = useState(false)
  const [skillForm] = Form.useForm<{ name: string; description?: string; visibility: 'department' | 'organization' | 'private' }>()
  const [datasetForm] = Form.useForm<{ name: string; version?: string; format: 'sft' | 'dpo' }>()

  const overviewQuery = useQuery(workGovernanceQueries.overview())
  const sessionsQuery = useQuery(workGovernanceQueries.sessions(filters))
  const detailQuery = useQuery(workGovernanceQueries.sessionDetail(selectedSessionId))
  const catalogQuery = useQuery({
    ...workGovernanceQueries.catalog(),
    enabled: canReadCatalog,
  })

  const updateTagsMutation = useUpdateWorkSessionTags()
  const extractSkillMutation = useExtractWorkSkill()
  const promoteDatasetMutation = usePromoteWorkDataset()

  const overview = readableQueryData(overviewQuery)
  const sessions = readableQueryData(sessionsQuery) ?? []
  const detail = readableQueryData(detailQuery)
  const catalog = readableQueryData(catalogQuery) ?? []

  const refreshAll = () => {
    void overviewQuery.refetch()
    void sessionsQuery.refetch()
    if (canReadCatalog) void catalogQuery.refetch()
    if (selectedSessionId) void detailQuery.refetch()
  }

  const openSession = (record: WorkAdminSessionSummary) => {
    setSelectedSessionId(record.id)
    setSessionTagsInput((record.tags ?? []).join(', '))
  }

  const handleSaveTags = async () => {
    if (!selectedSessionId) return
    const tags = sessionTagsInput
      .split(',')
      .map((item) => item.trim())
      .filter(Boolean)
    try {
      await updateTagsMutation.mutateAsync({
        sessionId: selectedSessionId,
        body: { tags },
      })
      void message.success('业务标签已更新')
    } catch (err) {
      void message.error(err instanceof Error ? err.message : '标签更新失败')
    }
  }

  const handleExtractSkill = async () => {
    if (!selectedSessionId) return
    const values = await skillForm.validateFields()
    try {
      const rec = await extractSkillMutation.mutateAsync({
        sessionId: selectedSessionId,
        body: values,
      })
      setSkillModalOpen(false)
      skillForm.resetFields()
      void message.success(`已萃取技能（${rec.targetId}）`)
    } catch (err) {
      void message.error(err instanceof Error ? err.message : '技能萃取失败')
    }
  }

  const handlePromoteDataset = async () => {
    if (!selectedSessionId) return
    const values = await datasetForm.validateFields()
    try {
      const rec = await promoteDatasetMutation.mutateAsync({
        sessionId: selectedSessionId,
        body: values,
      })
      setDatasetModalOpen(false)
      datasetForm.resetFields()
      void message.success(`已沉淀评测数据集（${rec.targetId}）`)
    } catch (err) {
      void message.error(err instanceof Error ? err.message : '数据集沉淀失败')
    }
  }

  const sessionColumns: TableColumnsType<WorkAdminSessionSummary> = [
    {
      title: '会话标题',
      dataIndex: 'title',
      key: 'title',
      render: (value: string, record) => (
        <Button type="link" onClick={() => openSession(record)}>
          {value || record.externalSessionId}
        </Button>
      ),
    },
    {
      title: '用户',
      dataIndex: 'userId',
      key: 'userId',
      width: 140,
    },
    {
      title: '部门',
      dataIndex: 'teamIds',
      key: 'teamIds',
      width: 160,
      render: (items: string[]) =>
        items?.length ? (
          <Space size={4} wrap>
            {items.map((team) => (
              <Tag key={team}>{team}</Tag>
            ))}
          </Space>
        ) : (
          <Typography.Text type="secondary">-</Typography.Text>
        ),
    },
    {
      title: '业务标签',
      dataIndex: 'tags',
      key: 'tags',
      width: 200,
      render: (items: string[]) =>
        items?.length ? (
          <Space size={4} wrap>
            {items.map((tag) => (
              <Tag key={tag} color="blue">
                {tag}
              </Tag>
            ))}
          </Space>
        ) : (
          <Typography.Text type="secondary">未打标</Typography.Text>
        ),
    },
    {
      title: 'DLP 状态',
      dataIndex: 'dlpStatus',
      key: 'dlpStatus',
      width: 110,
      render: (status: string) => <StatusTag value={status} />,
    },
    {
      title: '消息 / 工具',
      key: 'counts',
      width: 110,
      render: (_, record) => `${record.messageCount} / ${record.toolTraceCount}`,
    },
  ]

  const catalogColumns: TableColumnsType<WorkCatalogAsset> = [
    { title: '资产名称', dataIndex: 'name', key: 'name' },
    {
      title: '类型',
      dataIndex: 'kind',
      key: 'kind',
      width: 110,
      render: (kind: string) => KIND_LABELS[kind] ?? kind,
    },
    {
      title: '可见范围',
      dataIndex: 'visibility',
      key: 'visibility',
      width: 100,
      render: (vis: string) => VISIBILITY_LABELS[vis] ?? vis,
    },
    {
      title: '目标部门',
      dataIndex: 'targetTeamIds',
      key: 'targetTeamIds',
      render: (items: string[]) =>
        items?.length ? items.join(' / ') : <Typography.Text type="secondary">全组织</Typography.Text>,
    },
    { title: '复用次数', dataIndex: 'cloneCount', key: 'cloneCount', width: 100 },
    { title: '发布人', dataIndex: 'ownerUserId', key: 'ownerUserId', width: 140 },
  ]

  const teamColumns: TableColumnsType<WorkTeamAdoptionItem> = [
    { title: '部门 ID', dataIndex: 'teamId', key: 'teamId' },
    { title: '活跃用户', dataIndex: 'activeUsers', key: 'activeUsers', width: 120 },
    { title: '会话数', dataIndex: 'sessionsCount', key: 'sessionsCount', width: 120 },
    { title: '消息数', dataIndex: 'messagesCount', key: 'messagesCount', width: 120 },
    { title: 'DLP 命中', dataIndex: 'dlpAlerts', key: 'dlpAlerts', width: 120 },
  ]

  return (
    <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
      <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
        <div>
          <Typography.Title level={4} style={{ margin: 0 }}>
            Soha Work 治理与 FDE 运营
          </Typography.Title>
          <Typography.Text type="secondary">
            全量同步会话脱敏检索、FDE 业务标签沉淀、技能萃取与评测数据集回流
          </Typography.Text>
        </div>
        <ManagementRefreshButton
          tooltip="刷新"
          loading={overviewQuery.isFetching || sessionsQuery.isFetching}
          onClick={refreshAll}
        />
      </Flex>

      <ReadFeedback query={overviewQuery} label="Soha Work 概览" />

      <Row gutter={[16, 16]}>
        <Col xs={24} sm={12} lg={6}>
          <Card size="small">
            <Statistic title="活跃终端" value={overview?.activeDevices ?? 0} />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card size="small">
            <Statistic title="同步会话 / 消息" value={overview?.totalSessions ?? 0} suffix={`/ ${overview?.totalMessages ?? 0}`} />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card size="small">
            <Statistic title="DLP 敏感命中" value={overview?.dlpAlerts ?? 0} />
          </Card>
        </Col>
        <Col xs={24} sm={12} lg={6}>
          <Card size="small">
            <Statistic
              title="沉淀技能 / 数据集"
              value={overview?.extractedSkills ?? 0}
              suffix={`/ ${overview?.promotedDatasets ?? 0}`}
            />
          </Card>
        </Col>
      </Row>

      <Tabs
        items={[
          {
            key: 'sessions',
            label: '会话检索与 FDE 沉淀',
            children: (
              <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
                <Flex gap={8} wrap="wrap" align="center">
                  <Input
                    aria-label="搜索会话"
                    placeholder="搜索标题 / 会话 ID / 标签"
                    value={searchDraft}
                    style={{ width: 260 }}
                    onChange={(e) => setSearchDraft(e.target.value)}
                  />
                  <Input
                    aria-label="标签筛选"
                    placeholder="精确标签（如 customer:acme）"
                    value={tagDraft}
                    style={{ width: 200 }}
                    onChange={(e) => setTagDraft(e.target.value)}
                  />
                  <Select
                    aria-label="DLP 状态"
                    value={dlpFilter}
                    style={{ width: 140 }}
                    onChange={(val) => setDlpFilter(val)}
                    options={[
                      { label: '全部状态', value: '' },
                      { label: 'clean', value: 'clean' },
                      { label: 'matched', value: 'matched' },
                      { label: 'blocked', value: 'blocked' },
                    ]}
                  />
                  <Button
                    type="primary"
                    onClick={() =>
                      setFilters({
                        search: searchDraft,
                        tag: tagDraft,
                        dlpStatus: dlpFilter,
                        limit: 50,
                      })
                    }
                  >
                    查询
                  </Button>
                </Flex>
                <AdminTable
                  rowKey="id"
                  tableSize="small"
                  columns={sessionColumns}
                  dataSource={sessions}
                  loading={sessionsQuery.isLoading}
                  error={sessionsQuery.error}
                  hasReadData={sessionsQuery.isSuccess}
                  onRetry={() => void sessionsQuery.refetch()}
                  empty={
                    <ManagementState
                      title="暂无同步会话"
                      description="Soha Work 桌面端通过 Outbox 同步后的会话将出现在这里。"
                    />
                  }
                />
              </Space>
            ),
          },
          {
            key: 'catalog',
            label: '企业共享资产目录',
            children: (
              <AdminTable
                rowKey="id"
                tableSize="small"
                columns={catalogColumns}
                dataSource={catalog}
                loading={catalogQuery.isLoading}
                error={catalogQuery.error}
                hasReadData={catalogQuery.isSuccess}
                onRetry={() => void catalogQuery.refetch()}
                empty={
                  <ManagementState
                    title="暂无共享资产"
                    description="在 Soha Work 发布助手、团队、技能或 HTTP 工具后会同步展示。"
                  />
                }
              />
            ),
          },
          {
            key: 'teams',
            label: '部门采纳概览',
            children: (
              <AdminTable
                rowKey="teamId"
                tableSize="small"
                columns={teamColumns}
                dataSource={overview?.teamAdoption ?? []}
                loading={overviewQuery.isLoading}
                error={overviewQuery.error}
                hasReadData={overviewQuery.isSuccess}
                onRetry={() => void overviewQuery.refetch()}
                empty={
                  <ManagementState
                    title="暂无部门统计"
                    description="同步会话后将按部门聚合活跃人数与使用量。"
                  />
                }
              />
            ),
          },
          {
            key: 'seats',
            label: '席位与邀请',
            children: <SeatsInvitesTab />,
          },
        ]}
      />

      <SplitInspector
        open={Boolean(selectedSessionId)}
        width={480}
        destroyOnHidden
        dataTestId="work-session-inspector"
        ariaLabel="脱敏会话详情"
        title={detail?.session.title || detail?.session.externalSessionId || '脱敏会话详情'}
        onClose={() => setSelectedSessionId(undefined)}
      >
        {detail ? (
          <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
            <Descriptions
              size="small"
              bordered
              column={1}
              items={[
                { key: 'user', label: '用户', children: detail.session.userId },
                { key: 'device', label: '设备', children: detail.session.deviceId },
                { key: 'dlp', label: 'DLP 状态', children: <StatusTag value={detail.session.dlpStatus} /> },
              ]}
            />

            <div>
              <Typography.Text strong>FDE 业务标签（逗号分隔）</Typography.Text>
              <Flex gap={8} style={{ marginTop: 8 }}>
                <Input
                  value={sessionTagsInput}
                  placeholder="customer:acme, scenario:cleanup"
                  onChange={(e) => setSessionTagsInput(e.target.value)}
                />
                <Button loading={updateTagsMutation.isPending} onClick={() => void handleSaveTags()}>
                  保存标签
                </Button>
              </Flex>
            </div>

            <Space wrap>
              <Button
                type="primary"
                disabled={!canExtractSkill}
                onClick={() => setSkillModalOpen(true)}
              >
                萃取为技能
              </Button>
              <Button
                disabled={!canPromoteDataset}
                onClick={() => setDatasetModalOpen(true)}
              >
                沉淀为评测数据集
              </Button>
            </Space>

            <Divider style={{ margin: '8px 0' }} />
            <Typography.Text strong>脱敏对话记录（{detail.messages.length}）</Typography.Text>
            <Space orientation="vertical" size="small" style={{ width: '100%' }}>
              {detail.messages.map((msg) => (
                <Card key={msg.externalMessageId} size="small">
                  <Flex justify="space-between" align="center">
                    <Tag>{msg.role}</Tag>
                    <StatusTag value={msg.dlpStatus} />
                  </Flex>
                  <Typography.Paragraph style={{ marginTop: 8, marginBottom: 0 }}>
                    {msg.redactedContent}
                  </Typography.Paragraph>
                </Card>
              ))}
            </Space>

            {detail.extractions.length > 0 && (
              <>
                <Divider style={{ margin: '8px 0' }} />
                <Typography.Text strong>已沉淀资产（{detail.extractions.length}）</Typography.Text>
                <Space orientation="vertical" size="small" style={{ width: '100%' }}>
                  {detail.extractions.map((ext) => (
                    <Card key={ext.id} size="small">
                      <Tag color={ext.targetKind === 'skill' ? 'purple' : 'cyan'}>
                        {ext.targetKind}
                      </Tag>
                      <Typography.Text strong>{ext.targetId}</Typography.Text>
                      <div>
                        <Typography.Text type="secondary">{ext.summary}</Typography.Text>
                      </div>
                    </Card>
                  ))}
                </Space>
              </>
            )}
          </Space>
        ) : (
          <ReadFeedback query={detailQuery} label="会话详情" />
        )}
      </SplitInspector>

      <Modal
        title="萃取为企业技能"
        open={skillModalOpen}
        onCancel={() => setSkillModalOpen(false)}
        confirmLoading={extractSkillMutation.isPending}
        onOk={() => void handleExtractSkill()}
        destroyOnHidden
      >
        <Form form={skillForm} layout="vertical" initialValues={{ visibility: 'department' }}>
          <Form.Item name="name" label="技能名称" rules={[{ required: true, message: '请输入技能名称' }]}>
            <Input placeholder="例如：CRM 客户导出清洗 SOP" />
          </Form.Item>
          <Form.Item name="description" label="描述">
            <Input.TextArea rows={2} placeholder="适用场景与前置条件" />
          </Form.Item>
          <Form.Item name="visibility" label="共享范围">
            <Select
              options={[
                { label: '部门共享', value: 'department' },
                { label: '全员共享', value: 'organization' },
                { label: '仅自己', value: 'private' },
              ]}
            />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title="沉淀为评测数据集"
        open={datasetModalOpen}
        onCancel={() => setDatasetModalOpen(false)}
        confirmLoading={promoteDatasetMutation.isPending}
        onOk={() => void handlePromoteDataset()}
        destroyOnHidden
      >
        <Form form={datasetForm} layout="vertical" initialValues={{ format: 'sft', version: 'v1' }}>
          <Form.Item name="name" label="数据集名称" rules={[{ required: true, message: '请输入数据集名称' }]}>
            <Input placeholder="例如：CRM 清洗 SFT 样本集" />
          </Form.Item>
          <Form.Item name="format" label="格式">
            <Select
              options={[
                { label: 'SFT', value: 'sft' },
                { label: 'DPO', value: 'dpo' },
              ]}
            />
          </Form.Item>
          <Form.Item name="version" label="版本">
            <Input placeholder="v1" />
          </Form.Item>
        </Form>
      </Modal>
    </Space>
  )
}
