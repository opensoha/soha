import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  Button,
  Card,
  Checkbox,
  Flex,
  Form,
  Input,
  message,
  Modal,
  Select,
  Space,
  Tabs,
  Tag,
  Typography,
} from 'antd'
import { AdminTable } from '@/components/admin-table'
import { SplitInspector } from '@/components/split-card-drawer'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import type {
  CollaborationApprovalRule,
  CollaborationBinding,
  FeishuTemplateSpec,
} from './types'

const { Text } = Typography

export function AssetSettingsPage() {
  const [tab, setTab] = useState<'categories' | 'locations' | 'labels' | 'collab' | 'rules'>('collab')
  const [catOpen, setCatOpen] = useState(false)
  const [locOpen, setLocOpen] = useState(false)
  const [bindingOpen, setBindingOpen] = useState(false)
  const [verifyTarget, setVerifyTarget] = useState<CollaborationBinding | null>(null)
  const [verifyCode, setVerifyCode] = useState('')
  const [catForm] = Form.useForm()
  const [locForm] = Form.useForm()
  const [bindingForm] = Form.useForm()
  const [stockText, setStockText] = useState('')

  const mutations = useAssetMutations()
  const categoriesQuery = useQuery(assetQueries.categories())
  const locationsQuery = useQuery(assetQueries.locations())
  const stockQuery = useQuery(assetQueries.identifierStock())
  const providersQuery = useQuery(assetQueries.providers())
  const templatesQuery = useQuery(assetQueries.feishuTemplates())
  const bindingsQuery = useQuery(assetQueries.bindings())
  const rulesQuery = useQuery(assetQueries.approvalRules())

  const bindings = bindingsQuery.data ?? []
  const providers = providersQuery.data ?? []
  const templates = templatesQuery.data ?? []

  return (
    <Flex vertical gap={12} data-testid="asset-settings-page">
      <Tabs
        activeKey={tab}
        onChange={(k) => setTab(k as typeof tab)}
        items={[
          { key: 'collab', label: '协同与飞书模板' },
          { key: 'rules', label: '审批路由规则' },
          { key: 'categories', label: '资产分类' },
          { key: 'locations', label: '位置与房间码' },
          { key: 'labels', label: '预编码标签库' },
        ]}
      />

      {tab === 'collab' && (
        <Flex vertical gap={12}>
          <Flex justify="space-between" align="center">
            <Text type="secondary">
              默认内置 soha_native；企业飞书可一键复用目录连接凭据，更多 IM 通过插件市场 collaboration.provider 扩展。
            </Text>
            <Button type="primary" onClick={() => { bindingForm.resetFields(); setBindingOpen(true) }}>
              新建协同绑定
            </Button>
          </Flex>
          <AdminTable
            rowKey="id"
            columns={[
              { title: '名称', dataIndex: 'displayName', key: 'displayName' },
              { title: 'Provider', dataIndex: 'providerId', key: 'providerId', render: (v: string) => <Tag>{v}</Tag> },
              { title: '目录连接', dataIndex: 'directoryConnectionId', key: 'directoryConnectionId', render: (v?: string) => v || '—' },
              { title: 'Webhook 路径', dataIndex: 'webhookPath', key: 'webhookPath', render: (v?: string) => v ? <Text code>{v}</Text> : '—' },
              {
                title: '健康状态',
                dataIndex: 'lastHealthStatus',
                key: 'lastHealthStatus',
                render: (v: string) => <Tag color={v === 'healthy' ? 'green' : 'default'}>{v}</Tag>,
              },
              {
                title: '操作',
                key: 'actions',
                render: (_: unknown, b: CollaborationBinding) => (
                  <Space>
                    <Button
                      size="small"
                      type="link"
                      onClick={async () => {
                        const res = await mutations.checkHealth.mutateAsync(b.id)
                        message.info(res.healthy ? `连接正常: ${res.message}` : `异常: ${res.message}`)
                      }}
                    >
                      健康检查
                    </Button>
                    {b.providerId === 'feishu' && (
                      <Button size="small" type="link" onClick={() => { setVerifyTarget(b); setVerifyCode('') }}>
                        校验模板
                      </Button>
                    )}
                    <Button
                      size="small"
                      type="link"
                      danger
                      onClick={() => {
                        Modal.confirm({
                          title: `删除绑定 ${b.displayName}？`,
                          okButtonProps: { danger: true },
                          onOk: () => mutations.deleteBinding.mutateAsync(b.id),
                        })
                      }}
                    >
                      删除
                    </Button>
                  </Space>
                ),
              },
            ]}
            dataSource={bindings}
            loading={bindingsQuery.isLoading}
            onRefresh={() => bindingsQuery.refetch()}
          />

          <Text strong>飞书推荐标准审批模板（T1 / T2 / T3）</Text>
          <Flex gap={12} wrap="wrap">
            {templates.map((tpl: FeishuTemplateSpec) => (
              <Card key={tpl.templateKey} size="small" title={`${tpl.templateKey} · ${tpl.suggestedName}`} style={{ width: 320 }}>
                <Flex vertical gap={4}>
                  <Text type="secondary">适用场景：{(tpl.requestKinds ?? []).join(', ')}</Text>
                  <Text type="secondary">流转建议：{tpl.approvalFlowHint}</Text>
                  <Flex wrap="wrap" gap={4} style={{ marginTop: 6 }}>
                    {(tpl.fields ?? []).map((f) => (
                      <Tag key={f.customId}>{f.customId} ({f.widgetType})</Tag>
                    ))}
                  </Flex>
                </Flex>
              </Card>
            ))}
          </Flex>
        </Flex>
      )}

      {tab === 'rules' && (
        <AdminTable
          rowKey="requestKind"
          columns={[
            { title: '流转类型', dataIndex: 'requestKind', key: 'requestKind', render: (v: string) => <Tag>{v}</Tag> },
            {
              title: '审批通道',
              dataIndex: 'approvalMode',
              key: 'approvalMode',
              render: (v: string, rule: CollaborationApprovalRule) => (
                <Select
                  size="small"
                  style={{ width: 150 }}
                  value={v}
                  options={[
                    { value: 'none', label: '免审批直发' },
                    { value: 'soha_native', label: 'Soha 内置审批' },
                    { value: 'external', label: '外部 IM 审批' },
                  ]}
                  onChange={async (approvalMode) => {
                    await mutations.upsertApprovalRule.mutateAsync({
                      ...rule,
                      approvalMode: approvalMode as CollaborationApprovalRule['approvalMode'],
                    })
                    message.success(`已更新 ${rule.requestKind} 审批规则`)
                  }}
                />
              ),
            },
            {
              title: '绑定通道',
              dataIndex: 'bindingId',
              key: 'bindingId',
              render: (v: string | undefined, rule: CollaborationApprovalRule) => (
                <Select
                  allowClear
                  size="small"
                  style={{ width: 180 }}
                  value={v}
                  options={bindings.map((b) => ({ value: b.id, label: b.displayName }))}
                  onChange={async (bindingId) => {
                    await mutations.upsertApprovalRule.mutateAsync({ ...rule, bindingId })
                    message.success('绑定已更新')
                  }}
                />
              ),
            },
            {
              title: '需要手写签收',
              dataIndex: 'requireSignoff',
              key: 'requireSignoff',
              render: (v: boolean, rule: CollaborationApprovalRule) => (
                <Checkbox
                  checked={v}
                  onChange={async (e) => {
                    await mutations.upsertApprovalRule.mutateAsync({ ...rule, requireSignoff: e.target.checked })
                    message.success('签收策略已更新')
                  }}
                />
              ),
            },
          ]}
          dataSource={rulesQuery.data ?? []}
          loading={rulesQuery.isLoading}
          onRefresh={() => rulesQuery.refetch()}
        />
      )}

      {tab === 'categories' && (
        <Flex vertical gap={12}>
          <Flex justify="flex-end">
            <Button type="primary" onClick={() => { catForm.resetFields(); setCatOpen(true) }}>新建分类</Button>
          </Flex>
          <AdminTable
            rowKey="id"
            columns={[
              { title: '编码', dataIndex: 'code', key: 'code', render: (v: string) => <Text code>{v}</Text> },
              { title: '名称', dataIndex: 'name', key: 'name' },
              { title: '默认追踪', dataIndex: 'defaultTrackingMode', key: 'defaultTrackingMode' },
              { title: '默认盘点轨道', dataIndex: 'defaultAuditTrack', key: 'defaultAuditTrack' },
            ]}
            dataSource={categoriesQuery.data ?? []}
            loading={categoriesQuery.isLoading}
            onRefresh={() => categoriesQuery.refetch()}
          />
        </Flex>
      )}

      {tab === 'locations' && (
        <Flex vertical gap={12}>
          <Flex justify="flex-end">
            <Button type="primary" onClick={() => { locForm.resetFields(); setLocOpen(true) }}>新建位置</Button>
          </Flex>
          <AdminTable
            rowKey="id"
            columns={[
              { title: '编码', dataIndex: 'code', key: 'code', render: (v: string) => <Text code>{v}</Text> },
              { title: '完整路径', dataIndex: 'fullPath', key: 'fullPath' },
              { title: '类型', dataIndex: 'kind', key: 'kind' },
              { title: '房间二维码', dataIndex: 'locationQrCode', key: 'locationQrCode', render: (v?: string) => v ? <Text code>{v}</Text> : '—' },
            ]}
            dataSource={locationsQuery.data ?? []}
            loading={locationsQuery.isLoading}
            onRefresh={() => locationsQuery.refetch()}
          />
        </Flex>
      )}

      {tab === 'labels' && (
        <Flex vertical gap={12}>
          <Flex gap={8}>
            <Input.TextArea
              rows={2}
              placeholder="批量导入预编码标签（每行 format: qrcode,A7K2P9 或 rfid_epc,3008...）"
              value={stockText}
              onChange={(e) => setStockText(e.target.value)}
            />
            <Button
              type="primary"
              onClick={async () => {
                const items = stockText
                  .split('\n')
                  .map((line) => line.trim())
                  .filter(Boolean)
                  .map((line) => {
                    const [kind, value, printedCode] = line.split(',').map((p) => p.trim())
                    return { kind: kind || 'qrcode', value, printedCode }
                  })
                  .filter((i) => i.value)
                if (!items.length) return
                const res = await mutations.importIdentifierStock.mutateAsync({ batchId: `BATCH-${Date.now()}`, items })
                setStockText('')
                message.success(`已导入 ${res.created} 条标签`)
              }}
            >
              导入标签库
            </Button>
          </Flex>
          <AdminTable
            rowKey="id"
            columns={[
              { title: '类型', dataIndex: 'kind', key: 'kind', render: (v: string) => <Tag>{v}</Tag> },
              { title: '编码', dataIndex: 'value', key: 'value', render: (v: string) => <Text code>{v}</Text> },
              { title: '批次', dataIndex: 'batchId', key: 'batchId' },
              { title: '状态', dataIndex: 'status', key: 'status' },
              {
                title: '操作',
                key: 'actions',
                render: (_: unknown, r: { id: string; status: string }) =>
                  r.status !== 'voided' ? (
                    <Button
                      size="small"
                      type="link"
                      danger
                      onClick={() => {
                        Modal.confirm({
                          title: '作废该标签？',
                          okButtonProps: { danger: true },
                          onOk: () => mutations.voidIdentifier.mutateAsync({ id: r.id, reason: 'manual_void' }),
                        })
                      }}
                    >
                      作废
                    </Button>
                  ) : null,
              },
            ]}
            dataSource={stockQuery.data ?? []}
            loading={stockQuery.isLoading}
            onRefresh={() => stockQuery.refetch()}
          />
        </Flex>
      )}

      <SplitInspector
        open={bindingOpen}
        title="新建协同绑定"
        onClose={() => setBindingOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setBindingOpen(false)}>取消</Button>
            <Button
              type="primary"
              loading={mutations.createBinding.isPending}
              onClick={async () => {
                const vals = await bindingForm.validateFields()
                await mutations.createBinding.mutateAsync({ ...vals, enabled: true, config: {} })
                message.success('绑定已创建')
                setBindingOpen(false)
              }}
            >
              保存
            </Button>
          </Space>
        }
      >
        <Form form={bindingForm} layout="vertical">
          <Form.Item name="providerId" label="Provider" rules={[{ required: true }]}>
            <Select options={providers.map((p) => ({ value: p.id, label: `${p.name} (${p.source})` }))} />
          </Form.Item>
          <Form.Item name="displayName" label="显示名称" rules={[{ required: true }]}><Input /></Form.Item>
          <Form.Item name="directoryConnectionId" label="复用目录连接 ID（飞书）"><Input /></Form.Item>
        </Form>
      </SplitInspector>

      <SplitInspector
        open={Boolean(verifyTarget)}
        title={`校验飞书审批模板 · ${verifyTarget?.displayName ?? ''}`}
        onClose={() => setVerifyTarget(null)}
        footer={
          <Space>
            <Button onClick={() => setVerifyTarget(null)}>关闭</Button>
            <Button
              type="primary"
              loading={mutations.verifyTemplate.isPending}
              onClick={async () => {
                if (!verifyTarget || !verifyCode.trim()) return
                const res = await mutations.verifyTemplate.mutateAsync({
                  id: verifyTarget.id,
                  templateCode: verifyCode.trim(),
                  fieldMapping: templates[0]?.defaultFieldMapping ?? {},
                })
                if (res.valid) message.success('模板控件校验通过')
                else message.warning(`缺少控件: ${res.missingWidgets.join(', ')}`)
              }}
            >
              执行校验
            </Button>
          </Space>
        }
      >
        <Form layout="vertical">
          <Form.Item label="飞书审批模板 Code">
            <Input value={verifyCode} onChange={(e) => setVerifyCode(e.target.value)} placeholder="例如: 7C468A54-XXXX" />
          </Form.Item>
        </Form>
      </SplitInspector>

      <SplitInspector
        open={catOpen}
        title="新建资产分类"
        onClose={() => setCatOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setCatOpen(false)}>取消</Button>
            <Button type="primary" onClick={async () => {
              const vals = await catForm.validateFields()
              await mutations.createCategory.mutateAsync({ ...vals, enabled: true })
              message.success('分类已创建')
              setCatOpen(false)
            }}>保存</Button>
          </Space>
        }
      >
        <Form form={catForm} layout="vertical">
          <Form.Item name="code" label="分类编码" rules={[{ required: true }]}><Input /></Form.Item>
          <Form.Item name="name" label="名称" rules={[{ required: true }]}><Input /></Form.Item>
          <Form.Item name="defaultTrackingMode" label="默认追踪" initialValue="serialized">
            <Select options={[{ value: 'serialized', label: '一物一码' }, { value: 'bulk', label: '数量耗材' }, { value: 'license', label: '软件授权' }, { value: 'kit', label: '套装' }]} />
          </Form.Item>
          <Form.Item name="defaultAuditTrack" label="默认盘点轨道" initialValue="im_self">
            <Select options={[{ value: 'terminal_online', label: '终端在线' }, { value: 'im_self', label: '员工自盘' }, { value: 'room_checklist', label: '房间清单' }, { value: 'warehouse_bulk', label: '仓库耗材' }]} />
          </Form.Item>
        </Form>
      </SplitInspector>

      <SplitInspector
        open={locOpen}
        title="新建位置"
        onClose={() => setLocOpen(false)}
        footer={
          <Space>
            <Button onClick={() => setLocOpen(false)}>取消</Button>
            <Button type="primary" onClick={async () => {
              const vals = await locForm.validateFields()
              await mutations.createLocation.mutateAsync({ ...vals, enabled: true })
              message.success('位置已创建')
              setLocOpen(false)
            }}>保存</Button>
          </Space>
        }
      >
        <Form form={locForm} layout="vertical">
          <Form.Item name="code" label="编码" rules={[{ required: true }]}><Input /></Form.Item>
          <Form.Item name="name" label="名称" rules={[{ required: true }]}><Input /></Form.Item>
          <Form.Item name="kind" label="类型" initialValue="room">
            <Select options={[{ value: 'site', label: '园区/办公区' }, { value: 'floor', label: '楼层' }, { value: 'room', label: '房间/会议室' }, { value: 'warehouse', label: '仓库' }, { value: 'rack', label: '机柜' }]} />
          </Form.Item>
          <Form.Item name="fullPath" label="完整路径" rules={[{ required: true }]}><Input placeholder="上海办公室 / 3F / 会议室 A" /></Form.Item>
        </Form>
      </SplitInspector>
    </Flex>
  )
}
