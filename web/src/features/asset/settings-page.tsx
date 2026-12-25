import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { App, Button, Checkbox, Form, Input, Modal, Select, Space, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementRefreshButton, ManagementTableToolbar } from '@/components/management-list'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableCellText } from '@/components/table-cell-content'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { matchesCompiledSearch, useResourceSearch } from '@/utils/resource-search'
import { tableColumnPresets } from '@/utils/table-columns'
import { AssetAdminTable } from './asset-admin-table'
import { compareBoolean, compareText, formatMatchSummary } from './asset-sort'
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
  const { message } = App.useApp()
  const [tab, setTab] = useState<SettingsTabKey>('collab')
  const search = useResourceSearch()
  const [bindingOpen, setBindingOpen] = useState(false)
  const [verifyTarget, setVerifyTarget] = useState<CollaborationBinding | null>(null)
  const [verifyCode, setVerifyCode] = useState('')
  const [bindingForm] = Form.useForm()

  const mutations = useAssetMutations()
  const providersQuery = useQuery(assetQueries.providers())
  const templatesQuery = useQuery(assetQueries.feishuTemplates())
  const bindingsQuery = useQuery(assetQueries.bindings())
  const rulesQuery = useQuery(assetQueries.approvalRules())

  const bindings = useMemo(() => bindingsQuery.data ?? [], [bindingsQuery.data])
  const providers = providersQuery.data ?? []
  const templates = useMemo(() => templatesQuery.data ?? [], [templatesQuery.data])
  const rules = useMemo(() => rulesQuery.data ?? [], [rulesQuery.data])

  const bindingNameById = useMemo(
    () => new Map(bindings.map((b) => [b.id, b.displayName])),
    [bindings],
  )

  const filteredBindings = useMemo(
    () =>
      bindings.filter((b) =>
        matchesCompiledSearch(
          [
            b.displayName,
            b.providerId,
            b.directoryConnectionId,
            b.webhookPath,
            b.lastHealthStatus,
            labelOf(BINDING_HEALTH_LABELS, b.lastHealthStatus),
          ],
          search.compiled,
        ),
      ),
    [bindings, search.compiled],
  )

  const filteredRules = useMemo(
    () =>
      rules.filter((r) =>
        matchesCompiledSearch(
          [
            r.requestKind,
            labelOf(REQUEST_KIND_LABELS, r.requestKind),
            r.approvalMode,
            labelOf(APPROVAL_MODE_LABELS, r.approvalMode),
            r.bindingId,
            r.bindingId ? bindingNameById.get(r.bindingId) : '',
            r.requireSignoff ? '需要手写签收' : '免手写签收',
          ],
          search.compiled,
        ),
      ),
    [rules, bindingNameById, search.compiled],
  )

  const filteredTemplates = useMemo(
    () =>
      templates.filter((tpl) =>
        matchesCompiledSearch(
          [
            tpl.templateKey,
            tpl.suggestedName,
            tpl.approvalFlowHint,
            ...(tpl.requestKinds ?? []).map((k) => labelOf(REQUEST_KIND_LABELS, k)),
            ...(tpl.fields ?? []).map((f) => `${f.customId} ${f.label} ${f.widgetType}`),
          ],
          search.compiled,
        ),
      ),
    [templates, search.compiled],
  )

  const searchPlaceholder =
    tab === 'collab'
      ? '搜索绑定名称、Provider 或状态（支持正则）'
      : tab === 'rules'
        ? '搜索流转类型、审批通道或绑定（支持正则）'
        : '搜索模板编号、名称或字段（支持正则）'

  const sharedToolbar = (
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
        placeholder: searchPlaceholder,
        ariaLabel: '搜索协同与审批配置',
      }}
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
          toolbarSummary={formatMatchSummary(filteredBindings.length, bindings.length)}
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
              sorter: (a: CollaborationBinding, b: CollaborationBinding) =>
                compareText(a.displayName, b.displayName),
              render: (value: string) => <TableCellText value={value} />,
            },
            {
              title: 'Provider',
              dataIndex: 'providerId',
              key: 'providerId',
              width: 140,
              minWidth: 108,
              sorter: (a: CollaborationBinding, b: CollaborationBinding) =>
                compareText(a.providerId, b.providerId),
              render: (value: string) => <MetadataTag label={value} tone="blue" />,
            },
            {
              title: '目录连接',
              dataIndex: 'directoryConnectionId',
              key: 'directoryConnectionId',
              width: 180,
              minWidth: 120,
              sorter: (a: CollaborationBinding, b: CollaborationBinding) =>
                compareText(a.directoryConnectionId, b.directoryConnectionId),
              render: (value?: string) => <TableCellText value={value || '—'} />,
            },
            {
              title: 'Webhook 路径',
              dataIndex: 'webhookPath',
              key: 'webhookPath',
              width: 220,
              minWidth: 140,
              sorter: (a: CollaborationBinding, b: CollaborationBinding) =>
                compareText(a.webhookPath, b.webhookPath),
              render: (value?: string) => (value ? <Text code>{value}</Text> : '—'),
            },
            {
              title: '健康状态',
              dataIndex: 'lastHealthStatus',
              key: 'lastHealthStatus',
              width: 120,
              minWidth: 96,
              sorter: (a: CollaborationBinding, b: CollaborationBinding) =>
                compareText(
                  labelOf(BINDING_HEALTH_LABELS, a.lastHealthStatus),
                  labelOf(BINDING_HEALTH_LABELS, b.lastHealthStatus),
                ),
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
                        try {
                          const res = await mutations.checkHealth.mutateAsync(b.id)
                          void message.info(
                            res.healthy ? `连接正常: ${res.message}` : `异常: ${res.message}`,
                          )
                        } catch (err) {
                          void message.error(err instanceof Error ? err.message : '健康检查失败')
                        }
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
          dataSource={filteredBindings}
          loading={bindingsQuery.isLoading}
        />
      ) : tab === 'rules' ? (
        <AssetAdminTable
          tableId="approval-rules"
          rowKey="requestKind"
          toolbar={sharedToolbar}
          toolbarSummary={formatMatchSummary(filteredRules.length, rules.length, '条')}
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
              sorter: (a: CollaborationApprovalRule, b: CollaborationApprovalRule) =>
                compareText(
                  labelOf(REQUEST_KIND_LABELS, a.requestKind),
                  labelOf(REQUEST_KIND_LABELS, b.requestKind),
                ),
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
              sorter: (a: CollaborationApprovalRule, b: CollaborationApprovalRule) =>
                compareText(
                  labelOf(APPROVAL_MODE_LABELS, a.approvalMode),
                  labelOf(APPROVAL_MODE_LABELS, b.approvalMode),
                ),
              render: (value: string, rule: CollaborationApprovalRule) => (
                <Select
                  style={{ width: 170 }}
                  value={value}
                  options={Object.entries(APPROVAL_MODE_LABELS).map(([k, label]) => ({
                    value: k,
                    label,
                  }))}
                  onChange={async (approvalMode) => {
                    try {
                      await mutations.upsertApprovalRule.mutateAsync({
                        ...rule,
                        approvalMode: approvalMode as CollaborationApprovalRule['approvalMode'],
                      })
                      void message.success(`已更新 ${labelOf(REQUEST_KIND_LABELS, rule.requestKind)} 审批规则`)
                    } catch (err) {
                      void message.error(err instanceof Error ? err.message : '更新审批规则失败')
                    }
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
              sorter: (a: CollaborationApprovalRule, b: CollaborationApprovalRule) =>
                compareText(
                  a.bindingId ? bindingNameById.get(a.bindingId) ?? a.bindingId : '',
                  b.bindingId ? bindingNameById.get(b.bindingId) ?? b.bindingId : '',
                ),
              render: (value: string | undefined, rule: CollaborationApprovalRule) => (
                <Select
                  allowClear
                  style={{ width: 190 }}
                  value={value}
                  options={bindings.map((b) => ({ value: b.id, label: b.displayName }))}
                  onChange={async (bindingId) => {
                    try {
                      await mutations.upsertApprovalRule.mutateAsync({ ...rule, bindingId })
                      void message.success('绑定已更新')
                    } catch (err) {
                      void message.error(err instanceof Error ? err.message : '更新绑定失败')
                    }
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
              sorter: (a: CollaborationApprovalRule, b: CollaborationApprovalRule) =>
                compareBoolean(a.requireSignoff, b.requireSignoff),
              render: (value: boolean, rule: CollaborationApprovalRule) => (
                <Checkbox
                  checked={value}
                  onChange={async (e) => {
                    try {
                      await mutations.upsertApprovalRule.mutateAsync({
                        ...rule,
                        requireSignoff: e.target.checked,
                      })
                      void message.success('签收策略已更新')
                    } catch (err) {
                      void message.error(err instanceof Error ? err.message : '更新签收策略失败')
                    }
                  }}
                />
              ),
            },
          ]}
          dataSource={filteredRules}
          loading={rulesQuery.isLoading}
        />
      ) : (
        <div className="soha-admin-table-shell is-panel soha-asset-templates-stage">
          <div className="soha-admin-table-toolbar">
            <div className="soha-admin-table-toolbar-main">{sharedToolbar}</div>
            <div className="soha-admin-table-toolbar-extra">
              <ManagementTableToolbar>
                <span className="soha-asset-toolbar__summary">
                  {formatMatchSummary(filteredTemplates.length, templates.length, '套')}
                </span>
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
              {filteredTemplates.map((tpl: FeishuTemplateSpec) => (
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
                try {
                  const vals = await bindingForm.validateFields()
                  await mutations.createBinding.mutateAsync({ ...vals, enabled: true, config: {} })
                  void message.success('绑定已创建')
                  setBindingOpen(false)
                } catch (err) {
                  if (err && typeof err === 'object' && 'errorFields' in err) return
                  void message.error(err instanceof Error ? err.message : '创建绑定失败')
                }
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
                try {
                  const res = await mutations.verifyTemplate.mutateAsync({
                    id: verifyTarget.id,
                    templateCode: verifyCode.trim(),
                    fieldMapping: templates[0]?.defaultFieldMapping ?? {},
                  })
                  if (res.valid) void message.success('模板控件校验通过')
                  else void message.warning(`缺少控件: ${res.missingWidgets.join(', ')}`)
                } catch (err) {
                  void message.error(err instanceof Error ? err.message : '模板校验失败')
                }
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
