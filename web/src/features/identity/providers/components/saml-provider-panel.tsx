import { AdminTable } from '@/components/admin-table'
import { StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button, Descriptions, Popconfirm, Select, Space, Typography } from 'antd'
import { useState } from 'react'
import { identityProviderMutations } from '../mutations'
import { identityProviderQueries } from '../queries'
import type { IdentityProvider, IdentitySAMLCertificateInfo } from '../types'
import { AnimatedIcon } from '@/components/animated-icon'

function downloadPEM(filename: string, pem: string) {
  const blob = new Blob([pem], { type: 'application/x-pem-file' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}

export function SAMLProviderPanel({
  canRotate,
  provider,
}: {
  canRotate: boolean
  provider: IdentityProvider
}) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const [overlapSeconds, setOverlapSeconds] = useState(604800)
  const certsQuery = useQuery(identityProviderQueries.samlCertificates(provider.id))
  const certificates = readableQueryData(certsQuery) ?? []
  const stagedCert = certificates.find((item) => item.stage === 'staged')

  const rotateMutation = useOperationMutation(
    identityProviderMutations.rotateSAMLCertificate(queryClient),
    {
      label: ['轮换SAML证书 认证接入', 'Rotate SAML certificate provider'],
      target: (v) => v.providerId,
    },
  )
  const stageMutation = useOperationMutation(
    identityProviderMutations.stageSAMLCertificate(queryClient),
    {
      label: ['预发布 SAML 证书', 'Stage SAML certificate'],
      target: (id) => id,
    },
  )
  const promoteMutation = useOperationMutation(
    identityProviderMutations.promoteSAMLCertificate(queryClient),
    {
      label: ['切换启用预发布证书', 'Promote staged SAML certificate'],
      target: (v) => v.providerId,
    },
  )
  const operationBlocked =
    rotateMutation.blocked || stageMutation.blocked || promoteMutation.blocked
  const config = provider.config ?? {}
  const stringValue = (key: string) => (typeof config[key] === 'string' ? config[key] : '-')
  const listValue = (key: string) =>
    Array.isArray(config[key]) ? (config[key] as unknown[]).join(', ') || '-' : '-'
  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      {rotateMutation.feedback}
      {stageMutation.feedback}
      {promoteMutation.feedback}
      <Descriptions
        bordered
        column={{ xs: 1, md: 2 }}
        items={[
          { key: 'entityId', label: 'Entity ID', children: stringValue('entityId') },
          { key: 'nameId', label: 'NameID', children: stringValue('nameIdFormat') },
          {
            key: 'acs',
            label: 'ACS URLs',
            children: listValue(
              Array.isArray(config.assertionConsumerServiceUrls)
                ? 'assertionConsumerServiceUrls'
                : 'acsUrls',
            ),
            span: { xs: 1, md: 2 },
          },
          { key: 'audience', label: 'Audience', children: stringValue('audience') },
          { key: 'recipient', label: 'Recipient', children: stringValue('recipient') },
          {
            key: 'certificate',
            label: t('identity.providers.samlCertificate', 'SAML 证书'),
            children: (
              <Space wrap>
                <Select
                  disabled={operationBlocked}
                  aria-label={t('identity.providers.samlOverlap', '证书重叠期')}
                  onChange={setOverlapSeconds}
                  options={[
                    { label: t('identity.providers.samlOverlapNone', '不重叠'), value: 0 },
                    { label: t('identity.providers.samlOverlapOneDay', '1 天'), value: 86400 },
                    { label: t('identity.providers.samlOverlapSevenDays', '7 天'), value: 604800 },
                    {
                      label: t('identity.providers.samlOverlapThirtyDays', '30 天'),
                      value: 2592000,
                    },
                  ]}
                  style={{ width: 120 }}
                  value={overlapSeconds}
                />
                <Button
                  disabled={operationBlocked || !canRotate}
                  icon={<AnimatedIcon name="plus" />}
                  loading={stageMutation.isPending}
                  size="small"
                  onClick={() => stageMutation.mutate(provider.id)}
                >
                  预发布新证书
                </Button>
                {stagedCert ? (
                  <Popconfirm
                    cancelText={t('common.cancel', '取消')}
                    disabled={operationBlocked || !canRotate}
                    okText={t('common.confirm', '确认')}
                    onConfirm={() =>
                      promoteMutation.mutate({
                        providerId: provider.id,
                        certificateId: stagedCert.id,
                        overlapSeconds,
                      })
                    }
                    title="确认将预发布证书切换为主签名证书？"
                  >
                    <Button
                      disabled={!canRotate}
                      icon={<AnimatedIcon name="arrow-left-right" />}
                      loading={promoteMutation.isPending}
                      size="small"
                      type="primary"
                    >
                      切换启用预发布证书
                    </Button>
                  </Popconfirm>
                ) : null}
                <Popconfirm
                  cancelText={t('common.cancel', '取消')}
                  disabled={operationBlocked || !canRotate}
                  okButtonProps={{
                    ...{ loading: rotateMutation.isPending },
                    disabled: operationBlocked,
                  }}
                  okText={t('common.confirm', '确认')}
                  onConfirm={() =>
                    rotateMutation.mutate({ providerId: provider.id, input: { overlapSeconds } })
                  }
                  title={t(
                    'identity.providers.samlCertificateRotateConfirm',
                    '确认轮换 SAML 签名证书？',
                  )}
                >
                  <Button
                    disabled={!canRotate}
                    icon={<AnimatedIcon name="shield-check" />}
                    loading={rotateMutation.isPending}
                    size="small"
                  >
                    {t('identity.providers.samlCertificateRotate', '轮换证书')}
                  </Button>
                </Popconfirm>
              </Space>
            ),
            span: { xs: 1, md: 2 },
          },
        ]}
        size="small"
      />
      {certificates.length > 0 ? (
        <AdminTable
          rowKey="id"
          tableSize="small"
          pagination={false}
          enableColumnSelection={false}
          dataSource={certificates}
          columns={[
            {
              title: '阶段',
              dataIndex: 'stage',
              width: 100,
              render: (stage: string) => (
                <StatusTag
                  value={stage === 'active' ? 'success' : stage === 'staged' ? 'info' : 'warning'}
                  label={stage === 'active' ? '主证书' : stage === 'staged' ? '预发布' : '过渡期'}
                />
              ),
            },
            {
              title: 'SHA-256 指纹',
              dataIndex: 'fingerprintSha256',
              render: (fp: string) => (
                <Typography.Text code copyable={{ text: fp }}>
                  {fp}
                </Typography.Text>
              ),
            },
            {
              title: '有效期至',
              dataIndex: 'notAfter',
              width: 180,
              render: (value: string) => formatDateTime(value),
            },
            {
              ...tableColumnPresets.action,
              title: '操作',
              key: 'download',
              render: (_: unknown, record: IdentitySAMLCertificateInfo) => (
                <TableRowActionMenu
                  targetLabel={record.id}
                  items={[
                    {
                      key: 'download-pem',
                      label: '下载 PEM',
                      icon: <AnimatedIcon name="download" />,
                      onClick: () => downloadPEM(`soha-saml-${record.id}.pem`, record.certificatePem),
                    },
                  ]}
                />
              ),
            },
          ]}
        />
      ) : null}
    </Space>
  )
}
