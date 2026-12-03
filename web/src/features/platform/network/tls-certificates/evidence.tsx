import { StatusTag } from '@/components/status-tag'
import { hasPermission } from '@/features/auth'
import { useI18n } from '@/i18n'
import { formatDateTime } from '@/utils/time'
import { Space, Typography } from 'antd'
import { Link, useLocation } from 'react-router-dom'
import { certificateValidity } from '../../configuration/secrets'
import { buildGatewayAPIRoutePath } from '../shared/paths'
import { networkResourcePath } from '../shared/resource-links'
import type { TLSItem, TLSSource } from './api'

type Permissions = Parameters<typeof hasPermission>[0]

export function CertificateState({ state }: { state: TLSItem['state'] }) {
  const zh = useI18n().localeCode === 'zh_CN'
  const labels = zh
    ? {
        failed: '签发失败',
        unknown: '状态未知',
        healthy: '正常',
        issuing: '签发中',
        issued: '已签发',
      }
    : {
        failed: 'Issuance failed',
        unknown: 'Unknown',
        healthy: 'Healthy',
        issuing: 'Issuing',
        issued: 'Issued',
      }
  const tone = state === 'issuing' ? 'progressing' : state === 'issued' ? 'success' : state
  return <StatusTag value={tone} label={labels[state]} />
}

export function CertificateExpiry({ item, observedAt }: { item: TLSItem; observedAt: string }) {
  const zh = useI18n().localeCode === 'zh_CN'
  const certificate = item.secretReadable ? item.certificate : undefined
  const validity = certificateValidity(certificate, Date.parse(observedAt) || Date.now())
  if (validity.state === 'unknown') return <>—</>
  const note =
    validity.state === 'expired'
      ? zh
        ? '已过期'
        : 'Expired'
      : validity.state === 'future'
        ? zh
          ? '尚未生效'
          : 'Not yet valid'
        : zh
          ? `剩余 ${validity.days} 天`
          : `${validity.days} days left`

  return (
    <Space size={4} orientation="vertical">
      <Typography.Text type={validity.state === 'expired' ? 'danger' : undefined}>
        {formatDateTime(certificate?.notAfter)}
      </Typography.Text>
      <Typography.Text type={validity.state === 'expired' ? 'danger' : 'secondary'}>
        {note}
      </Typography.Text>
    </Space>
  )
}

export function SecretIdentity({
  item,
  clusterId,
  permissions,
}: {
  item: TLSItem
  clusterId: string
  permissions: Permissions
}) {
  const path =
    item.secretReadable && item.certificate
      ? networkResourcePath(permissions, {
          kind: 'Secret',
          name: item.secretName,
          namespace: item.namespace,
          clusterId,
        })
      : null
  const identity = `${item.namespace}/${item.secretName}`
  return path ? <Link to={path}>{identity}</Link> : <span>{identity}</span>
}

export function CertificateManager({ item }: { item: TLSItem }) {
  const zh = useI18n().localeCode === 'zh_CN'
  if (item.manager)
    return (
      <>
        {item.manager.namespace}/{item.manager.name}
      </>
    )
  if (item.managerStatus === 'unmanaged') return <>{zh ? '未托管' : 'Unmanaged'}</>
  if (item.managerStatus === 'ambiguous')
    return <>{zh ? '多个 Certificate 指向此 Secret' : 'Multiple Certificates target this Secret'}</>
  return <>{zh ? '管理方未知' : 'Manager unknown'}</>
}

function GrantEvidence({
  source,
  targetNamespace,
  clusterId,
  permissions,
}: {
  source: TLSSource
  targetNamespace: string
  clusterId: string
  permissions: Permissions
}) {
  const zh = useI18n().localeCode === 'zh_CN'
  if (source.referenceGrant === 'same_namespace') return null
  const label =
    source.referenceGrant === 'allowed'
      ? zh
        ? 'ReferenceGrant 已允许'
        : 'Allowed by ReferenceGrant'
      : source.referenceGrant === 'denied'
        ? zh
          ? '引用未被 ReferenceGrant 允许'
          : 'ReferenceGrant does not allow this reference'
        : zh
          ? 'ReferenceGrant 授权未知'
          : 'ReferenceGrant authorization unknown'
  const path =
    source.referenceGrantName &&
    hasPermission(permissions, 'platform.network.reference-grants.view')
      ? buildGatewayAPIRoutePath('referencegrants', source.referenceGrantName, targetNamespace, {
          clusterId,
        })
      : undefined
  return (
    <Typography.Text type={source.referenceGrant === 'denied' ? 'danger' : 'secondary'}>
      {label}
      {path && (
        <>
          {' '}
          · <Link to={path}>{source.referenceGrantName}</Link>
        </>
      )}
    </Typography.Text>
  )
}

export function CertificateSources({
  item,
  clusterId,
  permissions,
  linked,
}: {
  item: TLSItem
  clusterId: string
  permissions: Permissions
  linked: boolean
}) {
  const zh = useI18n().localeCode === 'zh_CN'
  const { search } = useLocation()
  return (
    <ul className="soha-tls-sources">
      {item.sources.map((source, index) => {
        const path = linked ? networkResourcePath(permissions, { ...source, clusterId }) : null
        const name = `${source.kind} · ${source.namespace}/${source.name}`
        const detail = [source.listener, ...(source.hosts ?? [])].filter(Boolean).join(' · ')
        return (
          <li
            key={`${source.kind}/${source.namespace}/${source.name}/${source.listener ?? ''}/${index}`}
          >
            {path ? (
              <Link to={path} state={{ tlsDashboardSearch: search }}>
                {name}
              </Link>
            ) : (
              name
            )}
            {detail ? (
              <Typography.Text type="secondary">{detail}</Typography.Text>
            ) : (
              source.kind === 'Ingress' && (
                <Typography.Text type="secondary">
                  {zh ? '未指定主机名' : 'No hostname specified'}
                </Typography.Text>
              )
            )}
            <GrantEvidence
              source={source}
              targetNamespace={item.namespace}
              clusterId={clusterId}
              permissions={permissions}
            />
          </li>
        )
      })}
    </ul>
  )
}
