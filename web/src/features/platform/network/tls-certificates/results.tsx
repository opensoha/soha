import { AdminTable } from '@/components/admin-table'
import { ContextFeedback } from '@/components/context-feedback'
import { ManagementRefreshButton, ManagementState } from '@/components/management-list'
import { OverviewChip } from '@/components/overview-visuals'
import { ReadFeedback } from '@/components/request-feedback'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import {
  ClockCircleOutlined,
  ReloadOutlined,
  SafetyCertificateOutlined,
  WarningOutlined,
} from '@ant-design/icons'
import { useQuery } from '@tanstack/react-query'
import { Button, Descriptions, Space, Typography, type TableColumnsType } from 'antd'
import { useCallback, useState, type ReactNode } from 'react'
import type { TLSFilters, TLSItem } from './api'
import {
  CertificateExpiry,
  CertificateManager,
  CertificateSources,
  CertificateState,
  SecretIdentity,
} from './evidence'
import { retryTarget, tlsItemKey, type RetryAttempt, type RetryTarget } from './model'
import { tlsCertificateQuery } from './queries'
import { RetryConfirmation, RetryObservation } from './retry'
import './styles.css'

export const tlsReadPermissions = [
  'platform.network.ingresses.view',
  'platform.network.gateways.view',
] as const
const secretView = 'platform.configuration.secrets.view'
const retryPermission = 'platform.network.certificates.retry'

export function TLSResults({
  clusterId,
  filters,
  detail = false,
  emptyActions,
  afterItems,
}: {
  clusterId: string
  filters: TLSFilters
  detail?: boolean
  emptyActions?: ReactNode
  afterItems?: ReactNode
}) {
  const zh = useI18n().localeCode === 'zh_CN'
  const snapshot = readableQueryData(usePermissionSnapshot())?.data
  const allowed = (permission: string) => hasPermission(snapshot, permission)
  const canRead = filters.sourceKind
    ? allowed(tlsReadPermissions[filters.sourceKind === 'Ingress' ? 0 : 1])
    : tlsReadPermissions.some(allowed)
  const canReadSecrets = allowed(secretView)
  const canRetry = allowed(retryPermission) && canReadSecrets
  const visibility = [
    ...tlsReadPermissions,
    secretView,
    retryPermission,
    'platform.network.reference-grants.view',
  ]
    .filter(allowed)
    .join(',')
  const [pending, setPending] = useState<RetryTarget>()
  const [attempts, setAttempts] = useState<
    Record<string, { attempt: RetryAttempt; done: boolean }>
  >({})
  const cursorScope = JSON.stringify([visibility, filters])
  const [paging, setPaging] = useState<{ scope: string; cursors: string[] }>()
  const cursors = paging?.scope === cursorScope ? paging.cursors : []
  const setCursors = (next: string[]) => setPaging({ scope: cursorScope, cursors: next })
  const cursor = cursors.at(-1)
  const query = useQuery({
    ...tlsCertificateQuery(clusterId, { ...filters, cursor }, visibility),
    enabled: Boolean(clusterId) && canRead,
  })
  const data = canRead ? readableQueryData(query) : undefined
  const register = useCallback((attempt: RetryAttempt) => {
    setAttempts((previous) => ({
      ...previous,
      [attempt.target.item.manager.uid]: { attempt, done: false },
    }))
    setPending(undefined)
  }, [])
  const settle = useCallback((attempt: RetryAttempt) => {
    setAttempts((previous) => {
      const uid = attempt.target.item.manager.uid
      if (previous[uid]?.attempt !== attempt || previous[uid].done) return previous
      return { ...previous, [uid]: { attempt, done: true } }
    })
  }, [])

  if (!canRead) return <ManagementState compact={detail} kind="no-permission" />
  if (!clusterId) return <ManagementState compact={detail} kind="select-scope" />

  const showRetry = canRetry && Boolean(data?.certificateLifecycle && !data.degradedReason)
  const latestTarget =
    pending && data?.items.find((item) => tlsItemKey(item) === tlsItemKey(pending.item))
  const canConfirm =
    showRetry &&
    !query.isError &&
    !query.isFetching &&
    Boolean(
      latestTarget?.canRetry &&
      latestTarget.manager?.uid === pending?.item.manager.uid &&
      latestTarget.manager?.resourceVersion === pending?.item.manager.resourceVersion,
    )
  const label = zh ? 'TLS 证书' : 'TLS certificates'
  const refresh = (
    <ManagementRefreshButton
      tooltip={zh ? '刷新 TLS 证书' : 'Refresh TLS certificates'}
      loading={query.isFetching}
      onClick={() => void query.refetch()}
    />
  )
  const retry = (item: TLSItem) => {
    if (!showRetry) return null
    const target = retryTarget(clusterId, item)
    if (!target) return null
    const status = attempts[target.item.manager.uid]
    return (
      <Button
        size="small"
        disabled={query.isError || Boolean(pending) || Boolean(status && !status.done)}
        onClick={() => setPending(target)}
      >
        {zh ? '重试签发' : 'Retry issuance'}
      </Button>
    )
  }
  const sourceList = (item: TLSItem) => (
    <CertificateSources item={item} clusterId={clusterId} permissions={snapshot} linked={!detail} />
  )
  const secretIdentity = (item: TLSItem) => (
    <SecretIdentity item={item} clusterId={clusterId} permissions={snapshot} />
  )
  const summaryUnavailable = (item: TLSItem) =>
    !item.certificate &&
    (item.secretReadable || canReadSecrets
      ? zh
        ? '摘要不可读取'
        : 'Summary unavailable'
      : zh
        ? '无 Secret 摘要权限'
        : 'No Secret summary access')
  const expiry = (item: TLSItem) => (
    <CertificateExpiry item={item} observedAt={data?.observedAt ?? ''} />
  )
  const columns: TableColumnsType<TLSItem> = [
    {
      key: 'sources',
      title: zh ? '引用来源' : 'Sources',
      width: 260,
      render: (_, item) => sourceList(item),
    },
    {
      key: 'secret',
      title: 'TLS Secret',
      width: 195,
      render: (_, item) => (
        <Space size={4} orientation="vertical">
          {secretIdentity(item)}
          {summaryUnavailable(item) && (
            <Typography.Text ellipsis={{ tooltip: true }} type="secondary">
              {summaryUnavailable(item)}
            </Typography.Text>
          )}
        </Space>
      ),
    },
    {
      key: 'manager',
      title: zh ? '管理方' : 'Manager',
      width: 160,
      render: (_, item) => <CertificateManager item={item} />,
    },
    {
      key: 'state',
      title: zh ? '签发状态' : 'Issuance state',
      width: 126,
      render: (_, item) => <CertificateState state={item.state} />,
    },
    {
      key: 'expiry',
      title: zh ? '到期时间' : 'Expires',
      width: 156,
      render: (_, item) => expiry(item),
    },
    {
      key: 'issued',
      title: zh ? '最近签发' : 'Last issued',
      width: 144,
      render: (_, item) => formatDateTime(item.manager?.lastIssuedAt),
    },
    ...(showRetry && data?.items.some((item) => retryTarget(clusterId, item))
      ? [
          {
            ...tableColumnPresets.action,
            key: 'actions',
            title: zh ? '操作' : 'Actions',
            render: (_: unknown, item: TLSItem) => {
              const target = retryTarget(clusterId, item)
              if (!target) return null
              const status = attempts[target.item.manager.uid]
              return (
                <TableRowActionMenu
                  targetLabel={item.secretName}
                  items={[
                    {
                      key: 'retry',
                      icon: <ReloadOutlined aria-hidden="true" />,
                      label: zh ? '重试签发' : 'Retry issuance',
                      disabled:
                        query.isError || Boolean(pending) || Boolean(status && !status.done),
                      onClick: () => setPending(target),
                    },
                  ]}
                />
              )
            },
          },
        ]
      : []),
  ]
  const empty = (
    <ManagementState
      bordered={false}
      compact={detail}
      title={
        detail
          ? zh
            ? '没有 TLS Secret 引用'
            : 'No TLS Secret references'
          : zh
            ? '当前筛选下没有证书引用'
            : 'No certificate references match these filters'
      }
      description={
        data?.partial
          ? zh
            ? '本次观测不完整，请刷新核对。'
            : 'This observation is incomplete. Refresh to check again.'
          : detail
            ? ''
            : zh
              ? '可清除筛选或选择其他命名空间。'
              : 'Clear the filters or select another namespace.'
      }
      actions={emptyActions}
    />
  )

  return (
    <div className="soha-tls-results">
      <ReadFeedback query={query} label={label} />
      {!queryAccessDenied(query) && (
        <>
          {data && !detail && (
            <section
              className="soha-overview-chip-grid"
              aria-label={zh ? '筛选结果汇总' : 'Filtered result summary'}
            >
              <OverviewChip
                label={zh ? '引用的 TLS Secret' : 'Referenced TLS Secrets'}
                value={data.total}
                icon={<SafetyCertificateOutlined />}
              />
              <OverviewChip
                label={zh ? '签发失败' : 'Issuance failures'}
                value={canReadSecrets && data.certificateLifecycle ? data.failed : '—'}
                tone="danger"
                icon={<WarningOutlined />}
              />
              <OverviewChip
                label={zh ? '30 天内到期或已过期' : 'Due within 30 days or expired'}
                value={canReadSecrets ? data.expiring30 : '—'}
                tone="warning"
                icon={<ClockCircleOutlined />}
              />
              <OverviewChip
                label={zh ? '7 天内到期或已过期' : 'Due within 7 days or expired'}
                value={canReadSecrets ? data.expiring7 : '—'}
                tone="warning"
                icon={<ClockCircleOutlined />}
              />
            </section>
          )}
          {data?.degradedReason === 'agent_unsupported' && (
            <ContextFeedback
              type="info"
              title={
                zh
                  ? '当前集群 Agent 不支持 cert-manager 生命周期。可读取的 Secret 摘要仍可查看。'
                  : 'The cluster Agent does not support the cert-manager lifecycle. Readable Secret summaries are still shown.'
              }
            />
          )}
          {data?.degradedReason === 'cert_manager_unavailable' && (
            <ContextFeedback
              type="info"
              title={
                zh
                  ? 'cert-manager 状态不可用。可读取的 Secret 摘要仍可查看。'
                  : 'cert-manager status is unavailable. Readable Secret summaries are still shown.'
              }
            />
          )}
          {data?.partial && (
            <ContextFeedback
              type="warning"
              title={
                zh
                  ? '部分引用或状态无法读取。汇总仅包含已观测结果。'
                  : 'Some references or states could not be read. Totals reflect available observations.'
              }
            />
          )}
          <div className="soha-tls-results__toolbar">
            <Typography.Text type="secondary">
              {data?.observedAt
                ? `${zh ? '集群观测' : 'Cluster observation'} · ${formatDateTime(data.observedAt)}`
                : null}
            </Typography.Text>
            {refresh}
          </div>
          {query.isError && !data && (
            <ManagementState
              compact={detail}
              kind="error"
              description={
                zh
                  ? '暂时无法读取集群证书。请刷新重试。'
                  : 'Could not read cluster certificates. Refresh to try again.'
              }
            />
          )}
          {canReadSecrets &&
            Object.entries(attempts)
              .filter(([, { attempt }]) =>
                allowed(tlsReadPermissions[attempt.target.source.kind === 'Ingress' ? 0 : 1]),
              )
              .map(([uid, { attempt }]) => (
                <RetryObservation
                  key={`${uid}/${attempt.submittedAt}/${visibility}`}
                  attempt={attempt}
                  visibility={visibility}
                  onSettled={settle}
                />
              ))}
          {detail ? (
            <>
              {query.isLoading && <ManagementState compact kind="loading" />}
              {data?.items.length === 0 && !afterItems && empty}
              {data?.items.map((item) => {
                const certificate = item.secretReadable ? item.certificate : undefined
                return (
                  <section
                    aria-label={`${label} ${item.secretName}`}
                    className="soha-tls-details"
                    key={tlsItemKey(item)}
                  >
                    {sourceList(item)}
                    <Descriptions
                      size="small"
                      column={{ xs: 1, sm: 1, md: 2 }}
                      items={[
                        { key: 'secret', label: 'Secret', children: secretIdentity(item) },
                        {
                          key: 'secret-type',
                          label: zh ? 'Secret 类型' : 'Secret type',
                          children: item.secretReadable
                            ? (item.secretType ??
                              certificate?.secretType ??
                              (summaryUnavailable(item) || '—'))
                            : summaryUnavailable(item) || '—',
                        },
                        {
                          key: 'valid-from',
                          label: zh ? '生效时间' : 'Valid from',
                          children: formatDateTime(certificate?.notBefore),
                        },
                        {
                          key: 'expires',
                          label: zh ? '到期时间' : 'Expires',
                          children: expiry(item),
                        },
                        {
                          key: 'self-signed',
                          label: zh ? '自签名' : 'Self-signed',
                          children:
                            certificate?.selfSigned == null
                              ? '—'
                              : certificate.selfSigned
                                ? zh
                                  ? '是'
                                  : 'Yes'
                                : zh
                                  ? '否'
                                  : 'No',
                        },
                        {
                          key: 'manager',
                          label: 'Certificate',
                          children: <CertificateManager item={item} />,
                        },
                        { key: 'ready', label: 'Ready', children: item.manager?.ready ?? '—' },
                        {
                          key: 'issuing',
                          label: 'Issuing',
                          children: item.manager?.issuing ?? '—',
                        },
                        {
                          key: 'renewal',
                          label: zh ? '计划续期' : 'Scheduled renewal',
                          children: formatDateTime(item.manager?.renewalTime),
                        },
                        {
                          key: 'issued',
                          label: zh ? '最近签发' : 'Last issued',
                          children: formatDateTime(item.manager?.lastIssuedAt),
                        },
                        {
                          key: 'state',
                          label: zh ? '签发状态' : 'Issuance state',
                          children: (
                            <Space wrap size={6}>
                              <CertificateState state={item.state} />
                              {item.state === 'failed' && item.manager?.reason}
                              {item.state === 'failed' &&
                                item.manager?.lastFailureTime &&
                                formatDateTime(item.manager.lastFailureTime)}
                            </Space>
                          ),
                        },
                        {
                          key: 'certificate',
                          label: zh ? '证书摘要' : 'Certificate summary',
                          children: certificateStatus(certificate?.status, zh),
                        },
                      ]}
                    />
                    {retry(item)}
                  </section>
                )
              })}
              {data && afterItems}
            </>
          ) : (
            (data || query.isLoading) && (
              <AdminTable
                rowKey={tlsItemKey}
                columns={columns}
                dataSource={data?.items ?? []}
                empty={empty}
                pagination={false}
                loading={query.isLoading}
                scroll={{ x: 'max-content' }}
                tableSize="small"
              />
            )
          )}
          {(data || cursor) && (
            <div
              className="soha-tls-results__toolbar"
              aria-label={zh ? '证书分页' : 'Certificate pages'}
            >
              <Typography.Text type="secondary" aria-live="polite">
                {zh ? `第 ${cursors.length + 1} 页` : `Page ${cursors.length + 1}`}
                {data &&
                  (zh
                    ? ` · 本页 ${data.items.length} / 共 ${data.total} 个 Secret · 共 ${data.totalReferences} 条引用`
                    : ` · ${data.items.length} of ${data.total} Secrets · ${data.totalReferences} references total`)}
              </Typography.Text>
              <Space wrap size={6}>
                <Button
                  size="small"
                  disabled={!cursor}
                  onClick={() => setCursors(cursors.slice(0, -1))}
                >
                  {zh ? '上一页' : 'Previous page'}
                </Button>
                <Button
                  size="small"
                  disabled={!data?.nextCursor || query.isFetching}
                  onClick={() => data?.nextCursor && setCursors([...cursors, data.nextCursor])}
                >
                  {zh ? '下一页' : 'Next page'}
                </Button>
              </Space>
            </div>
          )}
        </>
      )}
      {pending && canRetry && !queryAccessDenied(query) && (
        <RetryConfirmation
          target={pending}
          allowed={canConfirm}
          onClose={() => setPending(undefined)}
          onAttempt={register}
        />
      )}
    </div>
  )
}

function certificateStatus(
  status: NonNullable<TLSItem['certificate']>['status'] | undefined,
  zh: boolean,
) {
  switch (status) {
    case 'available':
      return zh ? '已读取公开证书' : 'Public certificate read'
    case 'missing':
      return zh ? '缺少 tls.crt' : 'Missing tls.crt'
    case 'invalid':
      return zh ? '证书无法解析' : 'Certificate could not be parsed'
    case 'unsupported_type':
      return zh ? '不是 TLS 类型 Secret' : 'Secret is not of TLS type'
    default:
      return '—'
  }
}
