import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Button, Checkbox, Form, Input, message, Modal, Select, Space, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementRefreshButton, ManagementTableToolbar } from '@/components/management-list'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { tableColumnPresets } from '@/utils/table-columns'
import { AssetAdminTable } from './asset-admin-table'
import {
  APPROVAL_MODE_LABELS,
  BINDING_HEALTH_LABELS,
  REQUEST_KIND_LABELS,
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

type SettingsTabKey = 'collab' | 'rules' | 'templates'

export function AssetSettingsPage() {
  const [tab, setTab] = useState<SettingsTabKey>('collab')
  const [bindingOpen, setBindingOpen] = useState(false)
  const [verifyTarget, setVerifyTarget] = useState<CollaborationBinding | null>(null)
  const [verifyCode, setVerifyCode] = useState('')
  const [bindingForm] = Form.useForm()

  const mutations = useAssetMutations()
  const providersQuery = useQuery(assetQueries.providers())
  const templatesQuery = useQuery(assetQueries.feishuTemplates())
  const bindingsQuery = useQuery(assetQueries.bindings())
  const rulesQuery = useQuery(assetQueries.approvalRules())

  const bindings = bindingsQuery.data ?? []
  const providers = providersQuery.data ?? []
  const templates = templatesQuery.data ?? []
  const rules = rulesQuery.data ?? []

  const sharedToolbar = (
    <WorkbenchListToolbar
      inline
      segments={{
        'aria-label': '协同与审批切换',
        value: tab,
        onChange: (value) => setTab(value as SettingsTabKey),
        options: [
          { value: 'collab', label: '协同绑定' },
          { value: 'rules', label: '审批路由规则' },
          { value: 'templates', label: '飞书标准模板' },
        ],
      }}
    />
  )

  return (
    <div className="soha-page soha-asset-page" data-testid="asset-settings-page">
      {tab === 'collab' ? (
        <AssetAdminTable
          tableId="collab-bindings"
          rowKey="id"
          toolbar={sharedToolbar}
          toolbarSummary={`共 ${bindings.length} 项`}
          onRefresh={() => void bindingsQuery.refetch()}
          refreshing={bindingsQuery.isFetching}
          error={bindingsQuery.error}
          hasReadData={bindingsQuery.data !== undefined}
          onRetry={() => void bindingsQuery.refetch()}
          localSorting
          primaryActions={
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
          }
          columns={[
            {
              title: '名称',
              dataIndex: 'displayName',
              key: 'displayName',
              width: 220,
              minWidth: 140,
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: 'Provider',
              dataIndex: 'providerId',
              key: 'providerId',
              width: 140,
              minWidth: 108,
              render: (value: string) => <MetadataTag label={value} tone="blue" />,
            },
            {
              title: '目录连接',
              dataIndex: 'directoryConnectionId',
              key: 'directoryConnectionId',
              width: 180,
              minWidth: 120,
              render: (value?: string) => <TableCellText value={value || '—'} />,
            },
            {
              title: 'Webhook 路径',
              dataIndex: 'webhookPath',
              key: 'webhookPath',
              width: 220,
              minWidth: 140,
              render: (value?: string) => (value ? <Text code>{value}</Text> : '—'),
            },
            {
              title: '健康状态',
              dataIndex: 'lastHealthStatus',
              key: 'lastHealthStatus',
              width: 120,
              minWidth: 96,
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
      ) : tab === 'rules' ? (
        <AssetAdminTable
          tableId="approval-rules"
          rowKey="requestKind"
          toolbar={sharedToolbar}
          toolbarSummary={`共 ${rules.length} 条`}
          onRefresh={() => void rulesQuery.refetch()}
          refreshing={rulesQuery.isFetching}
          error={rulesQuery.error}
          hasReadData={rulesQuery.data !== undefined}
          onRetry={() => void rulesQuery.refetch()}
          localSorting
          columns={[
            {
              title: '流转类型',
              dataIndex: 'requestKind',
              key: 'requestKind',
              width: 150,
              minWidth: 112,
              render: (value: string) => (
                <MetadataTag label={labelOf(REQUEST_KIND_LABELS, value)} tone="blue" />
              ),
            },
            {
              title: '审批通道',
              dataIndex: 'approvalMode',
              key: 'approvalMode',
              width: 200,
              minWidth: 160,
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
              minWidth: 160,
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
              minWidth: 108,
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
          dataSource={rules}
          loading={rulesQuery.isLoading}
        />
      ) : (
        <div className="soha-admin-table-shell is-panel soha-asset-templates-stage">
          <div className="soha-admin-table-toolbar">
            <div className="soha-admin-table-toolbar-main">{sharedToolbar}</div>
            <div className="soha-admin-table-toolbar-extra">
              <ManagementTableToolbar>
                <span className="soha-asset-toolbar__summary">{`共 ${templates.length} 套`}</span>
                <ManagementRefreshButton
                  aria-label="刷新飞书标准模板"
                  loading={templatesQuery.isFetching}
                  size="small"
                  tooltip="刷新"
                  onClick={() => void templatesQuery.refetch()}
                />
              </ManagementTableToolbar>
            </div>
          </div>
          <div className="soha-asset-templates-body">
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
          </div>
        </div>
      )}

      <SplitInspector
        open={bindingOpen}
        width={480}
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
        width={460}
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
    </div>
  )
}
