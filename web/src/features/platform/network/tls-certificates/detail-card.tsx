import { useI18n } from '@/i18n'
import { Card, Typography } from 'antd'
import type { ReactNode } from 'react'
import { Link, useLocation } from 'react-router-dom'
import type { TLSSource } from './api'
import { TLSResults } from './results'

export function TLSDetailCard({
  clusterId,
  kind,
  name,
  namespace,
  fallbackReferences,
}: {
  clusterId: string
  kind: TLSSource['kind']
  name: string
  namespace: string
  fallbackReferences?: ReactNode
}) {
  const zh = useI18n().localeCode === 'zh_CN'
  const dashboardSearch = useLocation().state?.tlsDashboardSearch
  return (
    <Card
      className="soha-detail-card"
      title={zh ? 'TLS 证书' : 'TLS certificates'}
      extra={
        typeof dashboardSearch === 'string' && (
          <Link to={{ pathname: '/network/tls-certificates', search: dashboardSearch }}>
            {zh ? '返回 TLS 看板' : 'Back to TLS certificates'}
          </Link>
        )
      }
    >
      <Typography.Paragraph type="secondary">
        {zh
          ? '有效期来自 Secret 中第一张证书。请另行核对证书信任与入口实际提供的证书。'
          : 'Validity dates refer to the first certificate in the Secret. Check certificate trust and the certificate served by the endpoint separately.'}
      </Typography.Paragraph>
      <TLSResults
        key={JSON.stringify([clusterId, kind, namespace, name])}
        clusterId={clusterId}
        filters={{ namespaces: namespace, sourceKind: kind, sourceName: name, limit: 25 }}
        detail
        afterItems={fallbackReferences}
      />
    </Card>
  )
}
