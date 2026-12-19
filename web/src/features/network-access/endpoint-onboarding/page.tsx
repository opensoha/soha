import { ContextFeedback } from '@/components/context-feedback'
import { AdminTable } from '@/components/admin-table'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { ReadFeedback } from '@/components/request-feedback'
import { BooleanTag, StatusTag } from '@/components/status-tag'
import { ManagementState } from '@/components/management-list'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { accessQueries } from '@/features/access'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { downloadSoftwarePackage, type SoftwarePackage } from '@/features/identity'
import { useI18n } from '@/i18n'
import { downloadBlob } from '@/utils/download'
import { tableColumnPresets } from '@/utils/table-columns'
import type { LocaleCode } from '@/i18n'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { formatDateTime } from '@/utils/time'
import { AnimatedIcon } from '@/components/animated-icon'
import type {
  EndpointOnboardingPolicy,
  EndpointOnboardingRequest,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  App,
  Button,
  Card,
  Collapse,
  Flex,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Tabs,
  Typography,
} from 'antd'
import type { TableColumnsType } from 'antd'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { endpointOnboardingMutations, endpointOnboardingQueries } from './queries'
import { windowsInstallerCommand } from './installer-command'
import { authorizedSoftwareCatalogQuery, buildSoftwareDownloads } from './software-releases'

const { Text } = Typography

type AdminAction = 'approve' | 'reject' | 'revoke' | 'unblock'

const statusLabels: Record<EndpointOnboardingRequest['status'], readonly [string, string]> = {
  pending: ['待审批', 'Pending'],
  approved: ['已批准', 'Approved'],
  issued: ['凭证已签发', 'Issued'],
  enrolled: ['已入网', 'Enrolled'],
  rejected: ['已拒绝', 'Rejected'],
  revoked: ['已撤销', 'Revoked'],
  removed: ['已移除', 'Removed'],
  expired: ['已过期', 'Expired'],
}

function statusLabel(status: EndpointOnboardingRequest['status'], locale: LocaleCode) {
  return statusLabels[status]?.[locale === 'zh_CN' ? 0 : 1] ?? status
}

function actionLabel(action: AdminAction, locale: LocaleCode) {
  const labels: Record<AdminAction, readonly [string, string]> = {
    approve: ['批准', 'Approve'],
    reject: ['拒绝', 'Reject'],
    revoke: ['撤销', 'Revoke'],
    unblock: ['解除阻断', 'Unblock'],
  }
  return labels[action][locale === 'zh_CN' ? 0 : 1]
}

function formatBytes(value: number) {
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KiB`
  return `${(value / 1024 / 1024).toFixed(1)} MiB`
}

function OnboardingStatus({ value }: { value: EndpointOnboardingRequest['status'] }) {
  const { localeCode } = useI18n()
  return <StatusTag value={value} label={statusLabel(value, localeCode)} />
}

function PolicyEditor({
  canRead,
  canUpdate,
  canViewTeams,
}: {
  canRead: boolean
  canUpdate: boolean
  canViewTeams: boolean
}) {
  const { t } = useI18n()
  const client = useQueryClient()
  const policy = useQuery(endpointOnboardingQueries.policy(canRead))
  const teams = useQuery(accessQueries.teams(canViewTeams))
  const [form] = Form.useForm<EndpointOnboardingPolicy>()
  const save = useOperationMutation(endpointOnboardingMutations.savePolicy(client), {
    label: ['保存终端入网策略', 'Save endpoint onboarding policy'],
    target: (value) => value.mode,
    receipt: (value) => ({
      message: t('networkAccess.onboarding.policySaved', '终端入网策略已保存。'),
      evidence: `${value.mode} · ${value.maxDevicesPerUser}`,
    }),
  })
  const denied = !canRead || queryAccessDenied(policy)
  useEffect(() => {
    if (policy.data) form.setFieldsValue(policy.data)
  }, [form, policy.data])
  if (denied) return <ManagementState kind="no-permission" />
  return (
    <Card size="small" title={t('networkAccess.onboarding.policy.title', '入网策略')}>
      <ReadFeedback
        canRead={canRead}
        query={policy}
        label={t('networkAccess.onboarding.policy.title', '入网策略')}
      />
      {policy.isLoading && !policy.data ? (
        <ManagementState kind="loading" />
      ) : (
        <>
          {save.feedback}
          <ContextFeedback
            type="info"
            showIcon
            title={t(
              'networkAccess.onboarding.policy.help',
              '自动或审批模式决定用户设备如何进入受管网络；设备限额按用户计算。',
            )}
          />
          <Form
            form={form}
            layout="inline"
            disabled={!canUpdate}
            initialValues={{ mode: 'automatic', maxDevicesPerUser: 5, autoApproveTeamIds: [] }}
            onFinish={(values) =>
              void save.mutateAsync({
                ...values,
                autoApproveTeamIds: [...new Set(values.autoApproveTeamIds ?? [])].sort(),
              })
            }
          >
            <Form.Item
              name="mode"
              label={t('networkAccess.onboarding.policy.mode', '模式')}
              rules={[{ required: true }]}
            >
              <Select
                style={{ minWidth: 180 }}
                options={[
                  {
                    value: 'automatic',
                    label: t('networkAccess.onboarding.mode.automatic', '自动批准'),
                  },
                  {
                    value: 'approval_required',
                    label: t('networkAccess.onboarding.mode.approval', '需要审批'),
                  },
                  { value: 'disabled', label: t('networkAccess.onboarding.mode.disabled', '关闭') },
                ]}
              />
            </Form.Item>
            <Form.Item
              name="maxDevicesPerUser"
              label={t('networkAccess.onboarding.policy.limit', '每用户设备上限')}
              extra={t('networkAccess.onboarding.policy.limitHint', '0 表示不限')}
              rules={[{ required: true }]}
            >
              <InputNumber min={0} max={100} precision={0} />
            </Form.Item>
            <Form.Item
              name="autoApproveTeamIds"
              label={t('networkAccess.onboarding.policy.teams', '自动批准组')}
            >
              <Select
                mode="multiple"
                allowClear
                loading={teams.isLoading}
                disabled={!canUpdate || !canViewTeams}
                style={{ minWidth: 260 }}
                placeholder={
                  canViewTeams
                    ? t('networkAccess.onboarding.policy.chooseTeams', '选择组')
                    : t('networkAccess.onboarding.policy.teamsDenied', '缺少组查看权限')
                }
                options={(readableQueryData(teams) ?? []).map((team) => ({
                  value: team.id,
                  label: team.path || `${team.name} (${team.slug})`,
                }))}
              />
            </Form.Item>
            <Form.Item>
              <Button
                type="primary"
                htmlType="submit"
                disabled={!canUpdate || !policy.data || policy.isError || save.blocked}
              >
                {t('networkAccess.onboarding.policy.save', '保存策略')}
              </Button>
            </Form.Item>
          </Form>
          <ReadFeedback
            canRead={canViewTeams}
            query={teams}
            label={t('networkAccess.onboarding.policy.teams', '自动批准组')}
          />
        </>
      )}
    </Card>
  )
}

function AdminRequests({
  canRead,
  canApprove,
  canRevoke,
}: {
  canRead: boolean
  canApprove: boolean
  canRevoke: boolean
}) {
  const { localeCode, t } = useI18n()
  const { modal } = App.useApp()
  const client = useQueryClient()
  const requests = useQuery(endpointOnboardingQueries.adminRequests(canRead))
  const mutation = useOperationMutation(endpointOnboardingMutations.adminAction(client), {
    label: ['处理终端入网申请', 'Resolve endpoint onboarding request'],
    target: ({ requestID }) => requestID,
    receipt: (data) => ({
      message: t('networkAccess.onboarding.requestUpdated', '申请状态已更新。'),
      evidence: `${statusLabel(data.status, localeCode)} · ${data.id}`,
    }),
  })
  const denied = !canRead || queryAccessDenied(requests)
  const blocked = denied || mutation.blocked
  const columns: TableColumnsType<EndpointOnboardingRequest> = [
    {
      title: t('networkAccess.onboarding.deviceId', '设备 ID'),
      dataIndex: 'deviceId',
      ellipsis: true,
    },
    { title: t('networkAccess.onboarding.userId', '用户 ID'), dataIndex: 'userId', ellipsis: true },
    {
      title: t('networkAccess.onboarding.status', '状态'),
      dataIndex: 'status',
      render: (value) => <OnboardingStatus value={value} />,
    },
    {
      title: t('networkAccess.onboarding.blocked', '阻断'),
      dataIndex: 'blocked',
      render: (value: boolean) => (
        <BooleanTag
          value={value}
          trueLabel={t('networkAccess.onboarding.blockedYes', '已阻断')}
          falseLabel={t('networkAccess.onboarding.blockedNo', '正常')}
          trueColor="error"
        />
      ),
    },
    {
      title: t('networkAccess.onboarding.origin', '服务器来源'),
      dataIndex: 'serverOrigin',
      ellipsis: true,
    },
    {
      title: t('networkAccess.onboarding.runtime', '运行时'),
      dataIndex: 'runtimeId',
      ellipsis: true,
    },
    {
      title: t('networkAccess.onboarding.expiresAt', '有效期至'),
      dataIndex: 'expiresAt',
      render: (value: string) => formatDateTime(value),
    },
    {
      ...tableColumnPresets.action,
      title: t('networkAccess.onboarding.actions', '操作'),
      key: 'actions',
      render: (_, row) => {
        const confirm = (action: AdminAction, label: string, icon: ReactNode, danger = false) => ({
          key: action,
          icon,
          label,
          danger,
          disabled: blocked,
          onClick: () =>
            modal.confirm({
              title: `${actionLabel(action, localeCode)} ${row.deviceId}?`,
              content: t(
                'networkAccess.onboarding.confirmAction',
                '该操作会更新申请状态并写入审计记录；请先确认设备与用户身份。',
              ),
              okText: actionLabel(action, localeCode),
              cancelText: t('common.cancel', '取消'),
              okButtonProps: { danger },
              onOk: () => mutation.mutate({ requestID: row.id, action }),
            }),
        })
        return (
          <TableRowActionMenu
            targetLabel={row.deviceId}
            items={[
              row.status === 'pending' && canApprove
                ? confirm(
                    'approve',
                    t('networkAccess.onboarding.approve', '批准'),
                    <AnimatedIcon name="check" />,
                  )
                : null,
              (row.status === 'pending' || row.status === 'approved') && canRevoke
                ? confirm(
                    'reject',
                    t('networkAccess.onboarding.reject', '拒绝'),
                    <AnimatedIcon name="x" />,
                    true,
                  )
                : null,
              row.status !== 'removed' && canRevoke
                ? confirm(
                    'revoke',
                    t('networkAccess.onboarding.revoke', '撤销'),
                    <AnimatedIcon name="circle-stop" />,
                    true,
                  )
                : null,
              row.blocked && canRevoke
                ? confirm(
                    'unblock',
                    t('networkAccess.onboarding.unblock', '解除阻断'),
                    <AnimatedIcon name="undo-2" />,
                  )
                : null,
            ]}
          />
        )
      },
    },
  ]
  if (denied) return <ManagementState kind="no-permission" />
  return (
    <section aria-label={t('networkAccess.onboarding.requests.title', '入网申请')}>
      {mutation.feedback}
      <AdminTable
        rowKey="id"
        columns={columns}
        dataSource={readableQueryData(requests) ?? []}
        loading={requests.isLoading}
        refreshing={requests.isFetching}
        error={requests.error}
        hasReadData={readableQueryData(requests) !== undefined}
        onRefresh={() => requests.refetch()}
        empty={
          <ManagementState
            kind="empty"
            title={t('networkAccess.onboarding.requests.empty', '暂无入网申请')}
            description={t(
              'networkAccess.onboarding.requests.emptyHint',
              '终端提交入网请求后会显示在这里。',
            )}
          />
        }
        columnLayoutKey="network-access-endpoint-onboarding-requests"
      />
    </section>
  )
}

export function OwnEndpointDevicesSection() {
  const { localeCode, t } = useI18n()
  const { modal } = App.useApp()
  const client = useQueryClient()
  const [keyword, setKeyword] = useState('')
  const devices = useQuery(endpointOnboardingQueries.ownDevices())
  const remove = useOperationMutation(endpointOnboardingMutations.removeOwn(client), {
    label: ['移除本人终端', 'Remove own endpoint'],
    target: (requestID) => requestID,
    receipt: (data) => ({
      message: t('networkAccess.onboarding.ownRemoved', '已移除本人终端。'),
      evidence: statusLabel(data.status, localeCode),
    }),
  })
  const rows = useMemo(() => {
    const source = readableQueryData(devices) ?? []
    const q = keyword.trim().toLowerCase()
    if (!q) return source
    return source.filter((row) =>
      [
        row.deviceId,
        row.status,
        statusLabel(row.status, localeCode),
        row.blocked ? '阻断 blocked' : '正常 ok',
      ]
        .join(' ')
        .toLowerCase()
        .includes(q),
    )
  }, [devices, keyword, localeCode])
  const denied = queryAccessDenied(devices)
  if (denied) return <ManagementState kind="no-permission" />
  const blocked = remove.blocked || devices.isFetching
  const columns: TableColumnsType<EndpointOnboardingRequest> = [
    {
      title: t('networkAccess.onboarding.deviceId', '设备 ID'),
      dataIndex: 'deviceId',
      ellipsis: true,
      sorter: (a, b) => a.deviceId.localeCompare(b.deviceId),
    },
    {
      title: t('networkAccess.onboarding.status', '状态'),
      dataIndex: 'status',
      sorter: (a, b) =>
        statusLabel(a.status, localeCode).localeCompare(statusLabel(b.status, localeCode)),
      render: (value) => <OnboardingStatus value={value} />,
    },
    {
      title: t('networkAccess.onboarding.blocked', '阻断'),
      dataIndex: 'blocked',
      sorter: (a, b) => Number(a.blocked) - Number(b.blocked),
      render: (value: boolean) => <BooleanTag value={value} />,
    },
    {
      title: t('networkAccess.onboarding.createdAt', '申请时间'),
      dataIndex: 'createdAt',
      sorter: (a, b) => a.createdAt.localeCompare(b.createdAt),
      render: (value: string) => formatDateTime(value),
    },
    {
      title: t('networkAccess.onboarding.expiresAt', '有效期至'),
      dataIndex: 'expiresAt',
      sorter: (a, b) => (a.expiresAt ?? '').localeCompare(b.expiresAt ?? ''),
      render: (value: string) => formatDateTime(value),
    },
    {
      ...tableColumnPresets.action,
      title: t('networkAccess.onboarding.actions', '操作'),
      key: 'actions',
      render: (_, row) =>
        !row.blocked && row.status !== 'revoked' && row.status !== 'removed' ? (
          <TableRowActionMenu
            targetLabel={row.deviceId}
            items={[
              {
                key: 'remove',
                icon: <AnimatedIcon name="trash-2" />,
                danger: true,
                label: t('networkAccess.onboarding.remove', '移除'),
                disabled: blocked,
                onClick: () =>
                  modal.confirm({
                    title: t('networkAccess.onboarding.ownRemove', '移除此设备？'),
                    content: t(
                      'networkAccess.onboarding.ownRemoveHint',
                      '仅移除当前账号自己的终端记录；如需恢复需重新入网。',
                    ),
                    okText: t('networkAccess.onboarding.remove', '移除'),
                    cancelText: t('common.cancel', '取消'),
                    okButtonProps: { danger: true },
                    onOk: () => remove.mutate(row.id),
                  }),
              },
            ]}
          />
        ) : null,
    },
  ]
  return (
    <section aria-label={t('networkAccess.onboarding.own.title', '我的设备')}>
      {remove.feedback}
      <AdminTable
        rowKey="id"
        columns={columns}
        dataSource={rows}
        enableDensity
        loading={devices.isLoading}
        refreshing={devices.isFetching}
        error={devices.error}
        hasReadData={readableQueryData(devices) !== undefined}
        shellClassName="soha-management-table-shell"
        onRefresh={() => devices.refetch()}
        toolbar={
          <Input
            allowClear
            aria-label={t('networkAccess.onboarding.own.search', '搜索设备')}
            className="soha-workbench-toolbar__search"
            placeholder={t('networkAccess.onboarding.own.searchPlaceholder', '搜索设备 ID 或状态')}
            prefix={<AnimatedIcon name="search" />}
            value={keyword}
            onChange={(event) => setKeyword(event.target.value)}
          />
        }
        empty={
          <ManagementState
            kind="empty"
            title={t('networkAccess.onboarding.own.empty', '暂无本人终端')}
            description={t(
              'networkAccess.onboarding.own.emptyHint',
              '完成终端入网后会显示在这里。',
            )}
          />
        }
        columnLayoutKey="network-access-endpoint-onboarding-own"
      />
    </section>
  )
}

function OwnDevices() {
  return <OwnEndpointDevicesSection />
}

function BulkInstallCommand({ command }: { command: string | null }) {
  const { t } = useI18n()
  const { message } = App.useApp()
  if (!command) return null
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(command)
      void message.success(t('networkAccess.onboarding.software.copied', '已复制安装命令'))
    } catch {
      void message.error(t('networkAccess.onboarding.software.copyError', '请手动选择并复制命令'))
    }
  }
  return (
    <Collapse
      size="small"
      items={[
        {
          key: 'bulk-install',
          label: t('networkAccess.onboarding.software.bulk', '批量部署'),
          children: (
            <Space orientation="vertical" size={4}>
              <Text type="secondary">
                {t(
                  'networkAccess.onboarding.software.bulkHelp',
                  '在安装包所在目录以管理员权限运行 PowerShell。命令不含密钥。',
                )}
              </Text>
              <Text code style={{ overflowWrap: 'anywhere' }}>
                {command}
              </Text>
              <Button size="small" icon={<AnimatedIcon name="copy" />} onClick={() => void copy()}>
                {t('networkAccess.onboarding.software.copy', '复制命令')}
              </Button>
            </Space>
          ),
        },
      ]}
    />
  )
}

function SoftwareDownloads({ canRead }: { canRead: boolean }) {
  const { t } = useI18n()
  const { message } = App.useApp()
  const download = useMutation({
    mutationFn: async (item: SoftwarePackage) => ({
      blob: await downloadSoftwarePackage(item.id),
      fileName: item.fileName,
    }),
    onSuccess: ({ blob, fileName }) => downloadBlob(fileName, blob),
    onError: (err) => message.error(err.message),
  })
  const catalog = useQuery(authorizedSoftwareCatalogQuery(canRead))
  const denied = !canRead || queryAccessDenied(catalog)
  if (denied) return <ManagementState kind="no-permission" />
  if (catalog.isLoading) return <ManagementState kind="loading" />
  const data = readableQueryData(catalog)
  const model = buildSoftwareDownloads(data?.items ?? [])
  return (
    <section aria-label={t('networkAccess.onboarding.software.title', '软件下载')}>
      <ReadFeedback
        canRead
        query={catalog}
        label={t('networkAccess.onboarding.software.title', '软件下载')}
      />
      {data && !data.complete ? (
        <ContextFeedback
          type="warning"
          title={t(
            'networkAccess.onboarding.software.incomplete',
            '软件目录未加载完整，校验结束前暂停下载安装包。',
          )}
        />
      ) : null}
      {catalog.isError && model.entries.length === 0 ? null : model.entries.length === 0 ? (
        <ManagementState
          kind="empty"
          title={t('networkAccess.onboarding.software.empty', '暂无可用安装包')}
          description={t(
            'networkAccess.onboarding.software.emptyHint',
            '软件库发布安装包后会显示在这里。',
          )}
        />
      ) : (
        <Flex wrap gap="middle">
          {model.entries.map((entry) =>
            entry.kind === 'conflict' ? (
              <Card
                key={entry.key}
                size="small"
                title={entry.fileNames.length ? entry.fileNames[0] : entry.softwareId}
                extra={
                  <Text type="danger">
                    {t('networkAccess.onboarding.software.conflict', 'SHA-256 冲突')}
                  </Text>
                }
                style={{ width: 320 }}
              >
                <Space orientation="vertical" size={4}>
                  <Text>{entry.label}</Text>
                  <Text type="secondary">{entry.fileNames.join(' · ')}</Text>
                  <Text type="secondary">
                    {t(
                      'networkAccess.onboarding.software.conflictHint',
                      '同一软件 ID、版本、平台和架构存在不同的 SHA-256；该格式的下载已停用。',
                    )}
                  </Text>
                  {entry.sha256.map((digest) => (
                    <Text key={digest} type="secondary" ellipsis={{ tooltip: digest }}>
                      SHA-256: {digest}
                    </Text>
                  ))}
                </Space>
              </Card>
            ) : (
              <Card
                key={entry.key}
                size="small"
                title={entry.package.name}
                extra={
                  <Button
                    type="link"
                    size="small"
                    icon={<AnimatedIcon name="download" />}
                    disabled={download.isPending || !data?.complete}
                    onClick={() => download.mutate(entry.package)}
                  >
                    {t('networkAccess.onboarding.software.download', '下载')}
                  </Button>
                }
                style={{ width: 320 }}
              >
                <Space orientation="vertical" size={4}>
                  <Text>
                    {entry.package.fileName} · {entry.package.version}
                  </Text>
                  <Text type="secondary">
                    {entry.package.platform} / {entry.package.arch} ·{' '}
                    {formatBytes(entry.package.sizeBytes)}
                  </Text>
                  {entry.package.description ? (
                    <Text type="secondary">{entry.package.description}</Text>
                  ) : null}
                  <Text type="secondary" ellipsis={{ tooltip: entry.package.sha256 }}>
                    SHA-256: {entry.package.sha256}
                  </Text>
                  <Text type="secondary">
                    {t('networkAccess.onboarding.software.downloadCount', '已下载')}{' '}
                    {entry.package.downloadCount ?? 0}
                  </Text>
                  <BulkInstallCommand
                    command={
                      data?.complete ? windowsInstallerCommand(entry, window.location.origin) : null
                    }
                  />
                </Space>
              </Card>
            ),
          )}
        </Flex>
      )}
    </section>
  )
}

export function OwnEndpointDevicesPage() {
  return (
    <div className="soha-page">
      <OwnDevices />
    </div>
  )
}

export default function EndpointOnboardingPage() {
  const { localeCode, t } = useI18n()
  const permissions = usePermissionSnapshot()
  const snapshot = permissions.data?.data
  const canRead = hasPermission(snapshot, 'network_access.enrollments.view')
  const canUpdatePolicy = hasPermission(snapshot, 'network_access.policy.update')
  const canApprove = hasPermission(snapshot, 'network_access.enrollments.create')
  const canRevoke = hasPermission(snapshot, 'network_access.enrollments.revoke')
  const canViewTeams = hasPermission(snapshot, 'access.groups.view')
  const canDownloadSoftware = hasPermission(snapshot, 'software.package.view')
  if (permissions.isLoading) return <ManagementState kind="loading" />
  if (permissions.isError)
    return (
      <ReadFeedback query={permissions} label={t('networkAccess.onboarding.permissions', '权限')} />
    )
  if (!canRead && !canDownloadSoftware) return <ManagementState kind="no-permission" />
  const text = (zh: string, en: string) => (localeCode === 'zh_CN' ? zh : en)
  return (
    <div className="soha-page">
      <h1 className="endpoint-response-sr-only">
        {t('networkAccess.onboarding.title', '终端入网')}
      </h1>
      <Tabs
        items={[
          ...(canRead
            ? [
                {
                  key: 'admin',
                  label: text('入网审批', 'Onboarding approvals'),
                  children: (
                    <Space orientation="vertical" size="middle" style={{ width: '100%' }}>
                      <PolicyEditor
                        canRead={canRead}
                        canUpdate={canUpdatePolicy}
                        canViewTeams={canViewTeams}
                      />
                      <AdminRequests
                        canRead={canRead}
                        canApprove={canApprove}
                        canRevoke={canRevoke}
                      />
                    </Space>
                  ),
                },
              ]
            : []),
          {
            key: 'own-devices',
            label: text('我的设备', 'My devices'),
            children: <OwnDevices />,
          },
          ...(canDownloadSoftware
            ? [
                {
                  key: 'software',
                  label: text('软件下载', 'Software'),
                  children: <SoftwareDownloads canRead={canDownloadSoftware} />,
                },
              ]
            : []),
        ]}
      />
    </div>
  )
}
