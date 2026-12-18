import { ContextFeedback } from '@/components/context-feedback'
import { AdminTable } from '@/components/admin-table'
import { ManagementDataPage } from '@/components/management-data-page'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { isApiError } from '@/services/api-error'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import { AnimatedIcon } from '@/components/animated-icon'
import type {
  NetworkVPNProfile,
  NetworkVPNProfileConfig,
  NetworkVPNSelectionPolicyConfig,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { App, Button, Form, Modal, Typography } from 'antd'
import type { TableColumnsType } from 'antd'
import { useEffect, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { TablePane } from './table-pane'
import { formatDateTime } from '@/utils/time'
import './styles.css'
import {
  deleteVPNDocument,
  publishVPNDocument,
  saveVPNDocument,
  vpnDocuments,
  vpnKeys,
  vpnRevisions,
  type VPNDocument,
  type VPNRevision,
} from './vpn-api'
import {
  normalizeVPNProfileValues,
  VPNNameField,
  VPNPolicyFields,
  VPNProfileFields,
  vpnCoexistencePolicyLabel,
  vpnCoexistencePolicyTone,
  vpnInterceptionPreferenceLabel,
  vpnInterceptionPreferenceTone,
  vpnPolicyDefaults,
  vpnProfileDefaults,
  vpnRoutingModeLabel,
  vpnRoutingModeTone,
} from './vpn-fields'

type ProfileField = 'routingMode' | 'coexistencePolicy' | 'interceptionPreference'

function profileField(document: VPNDocument, field: ProfileField): string | undefined {
  const profile = document as NetworkVPNProfile
  return profile[field] ?? profile.configuration[field]
}

function profileSubnetMappings(document: VPNDocument) {
  const profile = document as NetworkVPNProfile
  return profile.subnetMappings ?? profile.configuration.subnetMappings ?? []
}

export default function VPNDocumentsPage() {
  const { modal } = App.useApp()
  const { pathname } = useLocation()
  const kind = pathname.endsWith('selection-policies') ? 'selection-policies' : 'profiles'
  const key = kind === 'profiles' ? 'vpn_profiles' : 'vpn_selection_policies'
  const { localeCode } = useI18n()
  const text = (zh: string, en: string) => (localeCode === 'zh_CN' ? zh : en)
  const permissions = usePermissionSnapshot()
  const can = (permission: string) => hasPermission(permissions.data?.data, permission)
  const allowed = (action: string) => can(`network_access.${key}.${action}`)
  const client = useQueryClient()

  const [editing, setEditing] = useState<VPNDocument | null | undefined>()
  const [history, setHistory] = useState<VPNDocument | null>(null)
  const [form] = Form.useForm<NetworkVPNProfileConfig & NetworkVPNSelectionPolicyConfig>()
  const query = useQuery({
    queryKey: vpnKeys.documents(kind),
    queryFn: () => vpnDocuments(kind),
    enabled: allowed('view'),
  })
  const visibleQueryData = query.isEnabled === false ? undefined : readableQueryData(query)
  const revisions = useQuery({
    queryKey: vpnKeys.revisions(kind, history?.id),
    queryFn: () => vpnRevisions(kind, history!.id),
    enabled: !!history && allowed('view'),
  })
  const visibleRevisionsData =
    revisions.isEnabled === false ? undefined : readableQueryData(revisions)
  const mutation = useOperationMutation(
    {
      mutationFn: (work: { target: string; action: string; run: () => Promise<unknown> }) =>
        work.run(),
      onSuccess: () => {
        setEditing(undefined)
        setHistory(null)
        void client.invalidateQueries({ queryKey: vpnKeys.all })
      },
    },
    {
      label: ['VPN 配置操作', 'VPN configuration operation'],
      target: (v) => v.action + ' / ' + v.target,
      receipt: (_, v) => ({
        message: v.action === '保存草稿' ? '草稿已保存，尚未发布' : v.action + '请求已返回',
        evidence: '请核对已发布修订；终端应用结果以运行记录为准。',
      }),
    },
  )
  const operationBlocked =
    mutation.blocked || (query.isEnabled !== false && queryAccessDenied(query))
  useEffect(() => {
    if ([query.error].some((error) => isApiError(error) && [401, 403].includes(error.status))) {
      setEditing(undefined)
      setHistory(null)
      form.resetFields()
    }
  }, [query.error, form])
  const edit = (item: VPNDocument | null) => {
    if (operationBlocked) return
    form.resetFields()
    if (kind === 'profiles') {
      const profile = item as NetworkVPNProfile | null
      form.setFieldsValue(
        normalizeVPNProfileValues(
          profile
            ? {
                ...profile.configuration,
                routingMode:
                  profile.routingMode ??
                  profile.configuration.routingMode ??
                  vpnProfileDefaults.routingMode,
                coexistencePolicy:
                  profile.coexistencePolicy ??
                  profile.configuration.coexistencePolicy ??
                  vpnProfileDefaults.coexistencePolicy,
                interceptionPreference:
                  profile.interceptionPreference ??
                  profile.configuration.interceptionPreference ??
                  vpnProfileDefaults.interceptionPreference,
                subnetMappings:
                  profile.subnetMappings ?? profile.configuration.subnetMappings ?? [],
              }
            : vpnProfileDefaults,
        ),
      )
    } else {
      form.setFieldsValue(item?.configuration || vpnPolicyDefaults)
    }
    setEditing(item)
  }
  const title =
    kind === 'profiles'
      ? text('VPN 连接方案', 'VPN connection profiles')
      : text('VPN Auto 策略', 'VPN Auto policies')
  const profileSummaryColumns: TableColumnsType<VPNDocument> =
    kind === 'profiles'
      ? [
          {
            title: text('分流模式', 'Split routing'),
            key: 'routingMode',
            render: (_, document) => {
              const value = profileField(document, 'routingMode')
              return (
                <MetadataTag
                  label={vpnRoutingModeLabel(value, localeCode)}
                  tone={vpnRoutingModeTone(value)}
                />
              )
            },
          },
          {
            title: text('共存策略', 'Coexistence'),
            key: 'coexistencePolicy',
            render: (_, document) => {
              const value = profileField(document, 'coexistencePolicy')
              return (
                <MetadataTag
                  label={vpnCoexistencePolicyLabel(value, localeCode)}
                  tone={vpnCoexistencePolicyTone(value)}
                />
              )
            },
          },
          {
            title: text('流量劫持', 'Interception'),
            key: 'interceptionPreference',
            render: (_, document) => {
              const value = profileField(document, 'interceptionPreference')
              return (
                <MetadataTag
                  label={vpnInterceptionPreferenceLabel(value, localeCode)}
                  tone={vpnInterceptionPreferenceTone(value)}
                />
              )
            },
          },
          {
            title: text('1:1 网段映射', '1:1 subnet mappings'),
            key: 'subnetMappings',
            render: (_, document) => {
              const mappings = profileSubnetMappings(document)
              if (!mappings.length) return '—'
              const first = mappings[0]!
              const summary = `${first.realCidr} → ${first.virtualCidr}`
              return (
                <span
                  title={mappings
                    .map((item) => `${item.realCidr} → ${item.virtualCidr}`)
                    .join('\n')}
                >
                  <MetadataTag
                    tone="cyan"
                    label={`${mappings.length}${localeCode === 'zh_CN' ? ' 条' : ''}`}
                  />{' '}
                  {summary}
                  {mappings.length > 1 ? ` +${mappings.length - 1}` : ''}
                </span>
              )
            },
          },
        ]
      : []
  return (
    <ManagementDataPage
      className="soha-network-page"
      tableNode={
        <TablePane<VPNDocument>
          items={visibleQueryData}
          loading={query.isPending && allowed('view')}
          error={query.isEnabled === false ? null : query.error}
          refreshing={query.isFetching}
          onRefresh={() => (query.isEnabled === false ? undefined : query.refetch())}
          searchPlaceholder={text('搜索方案或策略', 'Search profiles or policies')}
          getSearchValues={(d) => [
            d.configuration.name,
            d.id,
            ...(kind === 'profiles'
              ? [
                  profileField(d, 'routingMode'),
                  profileField(d, 'coexistencePolicy'),
                  profileField(d, 'interceptionPreference'),
                  ...profileSubnetMappings(d).flatMap((mapping) => [
                    mapping.realCidr,
                    mapping.virtualCidr,
                  ]),
                ]
              : []),
          ]}
          createAction={
            allowed('create') ? (
              <Button type="primary" onClick={() => edit(null)}>
                {text('新建', 'Create')}
              </Button>
            ) : undefined
          }
          columns={[
            {
              title: text('名称', 'Name'),
              key: 'name',
              render: (_, d) => <Typography.Text strong>{d.configuration.name}</Typography.Text>,
            },
            {
              title: text('修订', 'Revision'),
              key: 'revision',
              render: (_, d) => `r${d.revision}`,
            },
            {
              title: text('发布状态', 'Publication'),
              key: 'published',
              render: (_, d) => (
                <StatusTag
                  value={d.publishedRevision === d.revision ? 'published' : 'draft'}
                  label={
                    d.publishedRevision
                      ? `${text('已发布', 'Published')} r${d.publishedRevision}${d.revision > d.publishedRevision ? ` · ${text('有草稿', 'Draft changes')}` : ''}`
                      : text('未发布', 'Unpublished')
                  }
                />
              ),
            },
            ...profileSummaryColumns,
            {
              ...tableColumnPresets.action,
              title: text('操作', 'Actions'),
              key: 'actions',
              render: (_, d) => (
                <TableRowActionMenu
                  targetLabel={d.configuration.name}
                  items={[
                    ...(allowed('update')
                      ? [
                          {
                            key: 'edit',
                            icon: <AnimatedIcon name="pencil" />,
                            label: text('编辑', 'Edit'),
                            disabled: operationBlocked,
                            onClick: () => edit(d),
                          },
                        ]
                      : []),
                    {
                      key: 'revisions',
                      icon: <AnimatedIcon name="history" />,
                      label: text('修订与回滚', 'Revisions'),
                      onClick: () => setHistory(d),
                    },
                    ...(allowed('publish')
                      ? [
                          {
                            key: 'publish',
                            icon: <AnimatedIcon name="cloud-upload" />,
                            label: text('发布', 'Publish'),
                            disabled:
                              operationBlocked ||
                              mutation.isPending ||
                              d.publishedRevision === d.revision,
                            onClick: () => {
                              modal.confirm({
                                title: text(
                                  '发布此修订？安全范围变更将撤销相关会话。',
                                  'Publish this revision? Security changes revoke affected sessions.',
                                ),
                                onOk: () =>
                                  mutation
                                    .mutateAsync({
                                      target: d.id,
                                      action: '发布',
                                      run: () => publishVPNDocument(kind, d),
                                    })
                                    .catch(() => undefined),
                              })
                            },
                          },
                        ]
                      : []),
                    { type: 'divider' as const },
                    ...(allowed('delete')
                      ? [
                          {
                            key: 'delete',
                            icon: <AnimatedIcon name="trash-2" />,
                            label: text('删除', 'Delete'),
                            danger: true,
                            disabled: operationBlocked || mutation.isPending,
                            onClick: () => {
                              modal.confirm({
                                title: text('删除此配置？', 'Delete this configuration?'),
                                okButtonProps: { danger: true },
                                onOk: () =>
                                  mutation
                                    .mutateAsync({
                                      target: d.id,
                                      action: '删除',
                                      run: () => deleteVPNDocument(kind, d),
                                    })
                                    .catch(() => undefined),
                              })
                            },
                          },
                        ]
                      : []),
                  ]}
                />
              ),
            },
          ]}
        />
      }
    >
      <h1 className="soha-network-sr-only">{title}</h1>
      <Typography.Paragraph type="secondary" className="soha-network-note">
        {text(
          '发布后的修订控制新连接；保存草稿不会直接应用到终端。安全范围变更会撤销受影响会话。',
          'Published revisions govern new connections; drafts are not applied to endpoints. Security scope changes revoke affected sessions.',
        )}
      </Typography.Paragraph>
      {!(
        (editing !== undefined && !(query.isEnabled !== false && queryAccessDenied(query))) ||
        (!!history && !(query.isEnabled !== false && queryAccessDenied(query)))
      ) && <> {mutation.feedback} </>}

      {!allowed('view') && !permissions.isPending ? (
        <ContextFeedback
          type="warning"
          showIcon
          description={text('没有查看此配置的权限', 'You cannot view these configurations')}
        />
      ) : null}
      <Modal
        styles={operationModalStyles}
        style={viewportModalStyle}
        title={title}
        open={editing !== undefined && !(query.isEnabled !== false && queryAccessDenied(query))}
        onCancel={() => {
          if (!operationBlocked) (() => setEditing(undefined))()
        }}
        confirmLoading={mutation.isPending}
        width={680}
        destroyOnHidden
        onOk={() => form.submit()}
        closable={!operationBlocked}
        cancelButtonProps={{ disabled: operationBlocked }}
        okButtonProps={{ disabled: operationBlocked }}
      >
        {mutation.feedback}

        <Form
          form={form}
          layout="vertical"
          preserve={false}
          onFinish={(values) => {
            const configuration = kind === 'profiles' ? normalizeVPNProfileValues(values) : values
            mutation.mutate({
              target: editing?.id || configuration.name,
              action: '保存草稿',
              run: () => saveVPNDocument(kind, editing?.id, editing?.revision || 0, configuration),
            })
          }}
          disabled={operationBlocked}
        >
          <VPNNameField />
          {kind === 'profiles' ? <VPNProfileFields can={can} /> : <VPNPolicyFields />}
        </Form>
      </Modal>
      <SplitInspector
        open={!!history && !(query.isEnabled !== false && queryAccessDenied(query))}
        canClose={() => !operationBlocked}
        onClose={() => setHistory(null)}
        title={text('修订记录', 'Revision history')}
        width={400}
        defaultWide
        dataTestId="network-access-vpn-history-inspector"
        destroyOnHidden
      >
        {mutation.feedback}

        <ReadFeedback canRead={revisions.isEnabled} query={revisions} label="修订记录" />

        <AdminTable
          rowKey="revision"
          loading={revisions.isPending}
          dataSource={visibleRevisionsData || []}
          columns={[
            { title: text('修订', 'Revision'), dataIndex: 'revision' },
            { title: text('操作者', 'Actor'), dataIndex: 'createdBy' },
            { title: text('时间', 'Time'), dataIndex: 'createdAt', render: formatDateTime },
            {
              ...tableColumnPresets.action,
              title: text('操作', 'Action'),
              key: 'actions',
              render: (_: unknown, r: VPNRevision) => (
                <TableRowActionMenu
                  targetLabel={`r${r.revision}`}
                  items={[
                    {
                      key: 'rollback',
                      icon: <AnimatedIcon name="rotate-ccw" />,
                      label: text('回滚为新修订', 'Restore as new revision'),
                      disabled:
                        operationBlocked ||
                        !allowed('publish') ||
                        mutation.isPending ||
                        r.revision === history?.publishedRevision,
                      onClick: () =>
                        history &&
                        mutation.mutate({
                          target: history.id,
                          action: '回滚',
                          run: () => publishVPNDocument(kind, history, r.revision),
                        }),
                    },
                  ]}
                />
              ),
            },
          ]}
          expandable={{
            expandedRowRender: (r: VPNRevision) => (
              <pre>{JSON.stringify(r.configuration, null, 2)}</pre>
            ),
          }}
        />
      </SplitInspector>
    </ManagementDataPage>
  )
}
