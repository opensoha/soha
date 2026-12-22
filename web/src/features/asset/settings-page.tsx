import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Checkbox, Form, Input, message, Modal, Select, Space, Typography } from 'antd'
import { AdminTable } from '@/components/admin-table'
import { AnimatedIcon } from '@/components/animated-icon'
import { OverviewSectionBar } from '@/components/overview-visuals'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { tableColumnPresets } from '@/utils/table-columns'
import {
  APPROVAL_MODE_LABELS,
  AUDIT_TRACK_LABELS,
  BINDING_HEALTH_LABELS,
  IDENTIFIER_KIND_LABELS,
  IDENTIFIER_STATUS_LABELS,
  LOCATION_KIND_LABELS,
  REQUEST_KIND_LABELS,
  TRACKING_MODE_LABELS,
  labelOf,
  mapAssetStatusTone,
} from './labels'
import { useAssetMutations } from './mutations'
import { assetQueries } from './queries'
import type {
  CollaborationApprovalRule,
  CollaborationBinding,
  FeishuTemplateSpec,
} from './types'
import './asset.css'

const { Text } = Typography

type SettingsTabKey = 'collab' | 'rules' | 'categories' | 'locations' | 'labels'

export function AssetSettingsPage() {
  const [tab, setTab] = useState<SettingsTabKey>('collab')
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

  const refreshActive = () => {
    if (tab === 'collab') {
      void bindingsQuery.refetch()
      void templatesQuery.refetch()
    } else if (tab === 'rules') void rulesQuery.refetch()
    else if (tab === 'categories') void categoriesQuery.refetch()
    else if (tab === 'locations') void locationsQuery.refetch()
    else void stockQuery.refetch()
  }

  const refreshingActive =
    tab === 'collab'
      ? bindingsQuery.isFetching || templatesQuery.isFetching
      : tab === 'rules'
        ? rulesQuery.isFetching
        : tab === 'categories'
          ? categoriesQuery.isFetching
          : tab === 'locations'
            ? locationsQuery.isFetching
            : stockQuery.isFetching

  const primaryAction =
    tab === 'collab' ? (
      <Button
        type="primary"
        icon={<AnimatedIcon name="plus" />}
        onClick={() => {
          bindingForm.resetFields()
          setBindingOpen(true)
        }}
      >
        新建协同绑定
      </Button>
    ) : tab === 'categories' ? (
      <Button
        type="primary"
        icon={<AnimatedIcon name="plus" />}
        onClick={() => {
          catForm.resetFields()
          setCatOpen(true)
        }}
      >
        新建分类
      </Button>
    ) : tab === 'locations' ? (
      <Button
        type="primary"
        icon={<AnimatedIcon name="plus" />}
        onClick={() => {
          locForm.resetFields()
          setLocOpen(true)
        }}
      >
        新建位置
      </Button>
    ) : null

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-settings-page">
      <WorkbenchListToolbar
        segments={{
          'aria-label': '基础设置切换',
          value: tab,
          onChange: (value) => setTab(value as SettingsTabKey),
          options: [
            { value: 'collab', label: '协同与飞书模板' },
            { value: 'rules', label: '审批路由规则' },
            { value: 'categories', label: '资产分类' },
            { value: 'locations', label: '位置与房间码' },
            { value: 'labels', label: '预编码标签库' },
          ],
        }}
        onRefresh={refreshActive}
        refreshing={refreshingActive}
        refreshLabel="刷新配置"
        actions={primaryAction}
      />

      {tab === 'collab' && (
        <>
          <AdminTable
            rowKey="id"
            shellClassName="soha-management-table-shell"
            columnSettingPlacement="header"
            columnSettingIconOnly
            localSorting
            viewportScroll
            columns={[
              {
                title: '名称',
                dataIndex: 'displayName',
                key: 'displayName',
                render: (value: string) => <TableCellText value={value} />,
              },
              {
                title: 'Provider',
                dataIndex: 'providerId',
                key: 'providerId',
                width: 140,
                render: (value: string) => <MetadataTag label={value} tone="blue" />,
              },
              {
                title: '目录连接',
                dataIndex: 'directoryConnectionId',
                key: 'directoryConnectionId',
                width: 180,
                render: (value?: string) => <TableCellText value={value || '—'} />,
              },
              {
                title: 'Webhook 路径',
                dataIndex: 'webhookPath',
                key: 'webhookPath',
                width: 240,
                render: (value?: string) => (value ? <Text code>{value}</Text> : '—'),
              },
              {
                title: '健康状态',
                dataIndex: 'lastHealthStatus',
                key: 'lastHealthStatus',
                width: 120,
                render: (value: string) => (
                  <StatusTag
                    value={mapAssetStatusTone(value)}
                    label={labelOf(BINDING_HEALTH_LABELS, value)}
                  />
                ),
              },
              {
                ...tableColumnPresets.action,
                render: (_: unknown, b: CollaborationBinding) => (
                  <TableRowActionMenu
                    targetLabel={b.displayName}
                    items={[
                      {
                        key: 'health',
                        icon: <AnimatedIcon name="activity" />,
                        label: '健康检查',
                        onClick: async () => {
                          const res = await mutations.checkHealth.mutateAsync(b.id)
                          message.info(
                            res.healthy ? `连接正常: ${res.message}` : `异常: ${res.message}`,
                          )
                        },
                      },
                      ...(b.providerId === 'feishu'
                        ? [
                            {
                              key: 'verify',
                              icon: <AnimatedIcon name="shield-check" />,
                              label: '校验飞书模板',
                              onClick: () => {
                                setVerifyTarget(b)
                                setVerifyCode('')
                              },
                            },
                          ]
                        : []),
                      { type: 'divider' },
                      {
                        key: 'delete',
                        icon: <AnimatedIcon name="trash-2" />,
                        label: '删除绑定',
                        danger: true,
                        onClick: () => {
                          Modal.confirm({
                            title: `删除绑定 ${b.displayName}？`,
                            okButtonProps: { danger: true },
                            onOk: () => mutations.deleteBinding.mutateAsync(b.id),
                          })
                        },
                      },
                    ]}
                  />
                ),
              },
            ]}
            dataSource={bindings}
            loading={bindingsQuery.isLoading}
          />

          <section className="soha-asset-panel">
            <OverviewSectionBar title="飞书推荐标准审批模板（T1 / T2 / T3）" />
            <div className="soha-asset-template-grid">
              {templates.map((tpl: FeishuTemplateSpec) => (
                <div key={tpl.templateKey} className="soha-asset-template-card">
                  <div className="soha-asset-template-card__head">
                    <Text strong>{`${tpl.templateKey} · ${tpl.suggestedName}`}</Text>
                    <MetadataTag label="标准模板" tone="purple" />
                  </div>
                  <Text type="secondary">
                    {`适用场景：${(tpl.requestKinds ?? []).map((k) => labelOf(REQUEST_KIND_LABELS, k)).join('、')}`}
                  </Text>
                  <Text type="secondary">{`流转建议：${tpl.approvalFlowHint}`}</Text>
                  <div className="soha-asset-template-card__tags">
                    {(tpl.fields ?? []).map((f) => (
                      <MetadataTag key={f.customId} label={`${f.customId} (${f.widgetType})`} />
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </section>
        </>
      )}

      {tab === 'rules' && (
        <AdminTable
          rowKey="requestKind"
          shellClassName="soha-management-table-shell"
          columnSettingPlacement="header"
          columnSettingIconOnly
          localSorting
          viewportScroll
          columns={[
            {
              title: '流转类型',
              dataIndex: 'requestKind',
              key: 'requestKind',
              width: 150,
              render: (value: string) => (
                <MetadataTag label={labelOf(REQUEST_KIND_LABELS, value)} tone="blue" />
              ),
            },
            {
              title: '审批通道',
              dataIndex: 'approvalMode',
              key: 'approvalMode',
              width: 200,
              render: (value: string, rule: CollaborationApprovalRule) => (
                <Select
                  style={{ width: 170 }}
                  value={value}
                  options={Object.entries(APPROVAL_MODE_LABELS).map(([k, label]) => ({
                    value: k,
                    label,
                  }))}
                  onChange={async (approvalMode) => {
                    await mutations.upsertApprovalRule.mutateAsync({
                      ...rule,
                      approvalMode: approvalMode as CollaborationApprovalRule['approvalMode'],
                    })
                    message.success(`已更新 ${labelOf(REQUEST_KIND_LABELS, rule.requestKind)} 审批规则`)
                  }}
                />
              ),
            },
            {
              title: '绑定通道',
              dataIndex: 'bindingId',
              key: 'bindingId',
              width: 220,
              render: (value: string | undefined, rule: CollaborationApprovalRule) => (
                <Select
                  allowClear
                  style={{ width: 190 }}
                  value={value}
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
              width: 130,
              render: (value: boolean, rule: CollaborationApprovalRule) => (
                <Checkbox
                  checked={value}
                  onChange={async (e) => {
                    await mutations.upsertApprovalRule.mutateAsync({
                      ...rule,
                      requireSignoff: e.target.checked,
                    })
                    message.success('签收策略已更新')
                  }}
                />
              ),
            },
          ]}
          dataSource={rulesQuery.data ?? []}
          loading={rulesQuery.isLoading}
        />
      )}

      {tab === 'categories' && (
        <AdminTable
          rowKey="id"
          shellClassName="soha-management-table-shell"
          columnSettingPlacement="header"
          columnSettingIconOnly
          localSorting
          viewportScroll
          columns={[
            {
              title: '编码',
              dataIndex: 'code',
              key: 'code',
              width: 160,
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '名称',
              dataIndex: 'name',
              key: 'name',
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '默认追踪',
              dataIndex: 'defaultTrackingMode',
              key: 'defaultTrackingMode',
              width: 140,
              render: (value: string) => (
                <MetadataTag label={labelOf(TRACKING_MODE_LABELS, value)} tone="blue" />
              ),
            },
            {
              title: '默认盘点轨道',
              dataIndex: 'defaultAuditTrack',
              key: 'defaultAuditTrack',
              width: 150,
              render: (value: string) => (
                <MetadataTag label={labelOf(AUDIT_TRACK_LABELS, value)} tone="cyan" />
              ),
            },
          ]}
          dataSource={categoriesQuery.data ?? []}
          loading={categoriesQuery.isLoading}
        />
      )}

      {tab === 'locations' && (
        <AdminTable
          rowKey="id"
          shellClassName="soha-management-table-shell"
          columnSettingPlacement="header"
          columnSettingIconOnly
          localSorting
          viewportScroll
          columns={[
            {
              title: '编码',
              dataIndex: 'code',
              key: 'code',
              width: 160,
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '完整路径',
              dataIndex: 'fullPath',
              key: 'fullPath',
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: '类型',
              dataIndex: 'kind',
              key: 'kind',
              width: 140,
              render: (value: string) => (
                <MetadataTag label={labelOf(LOCATION_KIND_LABELS, value)} tone="purple" />
              ),
            },
            {
              title: '房间二维码',
              dataIndex: 'locationQrCode',
              key: 'locationQrCode',
              width: 180,
              render: (value?: string) => (value ? <Text code>{value}</Text> : '—'),
            },
          ]}
          dataSource={locationsQuery.data ?? []}
          loading={locationsQuery.isLoading}
        />
      )}

      {tab === 'labels' && (
        <>
          <div className="soha-asset-stock-import">
            <Input.TextArea
              className="soha-asset-inline-form__grow"
              rows={2}
              placeholder="批量导入预编码标签（每行 format: qrcode,A7K2P9 或 rfid_epc,3008...）"
              value={stockText}
              onChange={(e) => setStockText(e.target.value)}
            />
            <Button
              type="primary"
              icon={<AnimatedIcon name="upload" />}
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
                const res = await mutations.importIdentifierStock.mutateAsync({
                  batchId: `BATCH-${Date.now()}`,
                  items,
                })
                setStockText('')
                message.success(`已导入 ${res.created} 条标签`)
              }}
            >
              导入标签库
            </Button>
          </div>
          <AdminTable
            rowKey="id"
            shellClassName="soha-management-table-shell"
            columnSettingPlacement="header"
            columnSettingIconOnly
            localSorting
            viewportScroll
            columns={[
              {
                title: '类型',
                dataIndex: 'kind',
                key: 'kind',
                width: 120,
                render: (value: string) => (
                  <MetadataTag label={labelOf(IDENTIFIER_KIND_LABELS, value)} tone="cyan" />
                ),
              },
              {
                title: '编码',
                dataIndex: 'value',
                key: 'value',
                render: (value: string) => <Text code>{value}</Text>,
              },
              {
                title: '批次',
                dataIndex: 'batchId',
                key: 'batchId',
                width: 180,
                render: (value?: string) => <TableCellText value={value || '—'} />,
              },
              {
                title: '状态',
                dataIndex: 'status',
                key: 'status',
                width: 110,
                render: (value: string) => (
                  <StatusTag
                    value={mapAssetStatusTone(value)}
                    label={labelOf(IDENTIFIER_STATUS_LABELS, value)}
                  />
                ),
              },
              {
                ...tableColumnPresets.action,
                render: (_: unknown, r: { id: string; value?: string; status: string }) =>
                  r.status !== 'voided' ? (
                    <TableRowActionMenu
                      targetLabel={r.value || r.id}
                      items={[
                        {
                          key: 'void',
                          icon: <AnimatedIcon name="trash-2" />,
                          label: '作废标签',
                          danger: true,
                          onClick: () => {
                            Modal.confirm({
                              title: '作废该标签？',
                              okButtonProps: { danger: true },
                              onOk: () =>
                                mutations.voidIdentifier.mutateAsync({
                                  id: r.id,
                                  reason: 'manual_void',
                                }),
                            })
                          },
                        },
                      ]}
                    />
                  ) : null,
              },
            ]}
            dataSource={stockQuery.data ?? []}
            loading={stockQuery.isLoading}
          />
        </>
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
            <Select
              options={providers.map((p) => ({ value: p.id, label: `${p.name} (${p.source})` }))}
            />
          </Form.Item>
          <Form.Item name="displayName" label="显示名称" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="directoryConnectionId" label="复用目录连接 ID（飞书）">
            <Input />
          </Form.Item>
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
            <Input
              value={verifyCode}
              onChange={(e) => setVerifyCode(e.target.value)}
              placeholder="例如: 7C468A54-XXXX"
            />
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
            <Button
              type="primary"
              onClick={async () => {
                const vals = await catForm.validateFields()
                await mutations.createCategory.mutateAsync({ ...vals, enabled: true })
                message.success('分类已创建')
                setCatOpen(false)
              }}
            >
              保存
            </Button>
          </Space>
        }
      >
        <Form form={catForm} layout="vertical">
          <Form.Item name="code" label="分类编码" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="name" label="名称" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="defaultTrackingMode" label="默认追踪" initialValue="serialized">
            <Select
              options={Object.entries(TRACKING_MODE_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="defaultAuditTrack" label="默认盘点轨道" initialValue="im_self">
            <Select
              options={Object.entries(AUDIT_TRACK_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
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
            <Button
              type="primary"
              onClick={async () => {
                const vals = await locForm.validateFields()
                await mutations.createLocation.mutateAsync({ ...vals, enabled: true })
                message.success('位置已创建')
                setLocOpen(false)
              }}
            >
              保存
            </Button>
          </Space>
        }
      >
        <Form form={locForm} layout="vertical">
          <Form.Item name="code" label="编码" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="name" label="名称" rules={[{ required: true }]}>
            <Input />
          </Form.Item>
          <Form.Item name="kind" label="类型" initialValue="room">
            <Select
              options={Object.entries(LOCATION_KIND_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="fullPath" label="完整路径" rules={[{ required: true }]}>
            <Input placeholder="上海办公室 / 3F / 会议室 A" />
          </Form.Item>
        </Form>
      </SplitInspector>
    </div>
  )
}
