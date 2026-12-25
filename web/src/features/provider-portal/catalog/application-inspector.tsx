import { ContextFeedback } from '@/components/context-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import type { IdentityApplication } from '@/features/identity'
import { useI18n } from '@/i18n'
import { readableQueryData } from '@/utils/query-feedback'
import { LinkOutlined, StarFilled, StarOutlined } from '@ant-design/icons'
import { useQuery } from '@tanstack/react-query'
import { Button, Descriptions, Spin, Tag, Typography } from 'antd'
import { providerPortalQueries } from '../queries'
import {
  PortalApplicationAvatar,
  PortalTagsOrEmpty,
  portalProviderLabels,
  portalStatusLabels,
} from '../shared/application-ui'
import { formatPortalDateTime } from '../shared/formatters'

const { Paragraph, Text } = Typography

export interface PortalApplicationInspectorProps {
  applicationId: string | null
  initialApplication?: IdentityApplication
  canViewDetails: boolean
  blocked: boolean
  favoriteLoading: boolean
  launchLoading: boolean
  onClose: () => void
  onFavoriteToggle: (application: IdentityApplication) => void
  onLaunch: (application: IdentityApplication) => void
  onOpenFull: (applicationId: string) => void
}

export function PortalApplicationInspector({
  applicationId,
  initialApplication,
  canViewDetails,
  blocked,
  favoriteLoading,
  launchLoading,
  onClose,
  onFavoriteToggle,
  onLaunch,
  onOpenFull,
}: PortalApplicationInspectorProps) {
  const { t, localeCode } = useI18n()
  const open = Boolean(applicationId)
  const applicationQuery = useQuery(
    providerPortalQueries.application(applicationId ?? '', open && canViewDetails),
  )
  const application = readableQueryData(applicationQuery) ?? initialApplication

  const status = application
    ? (portalStatusLabels[application.status] ?? portalStatusLabels.draft)
    : portalStatusLabels.draft
  const statusLabel = t(
    `providerPortal.application.status.${application?.status ?? 'draft'}`,
    status.label,
  )
  const providerLabel = application
    ? t(
        `providerPortal.application.provider.${application.providerType}`,
        portalProviderLabels[application.providerType] ?? application.providerType,
      )
    : '-'
  const favoriteLabel = application?.favorite
    ? t('providerPortal.home.unfavorite', 'Unfavorite')
    : t('providerPortal.home.favorite', 'Favorite')

  return (
    <SplitInspector
      ariaLabel={application?.name ?? t('providerPortal.detail.application', 'Application')}
      dataTestId="portal-application-inspector"
      destroyOnHidden
      footer={
        application ? (
          <div className="soha-portal-inspector__footer">
            <Button
              disabled={blocked}
              icon={application.favorite ? <StarFilled /> : <StarOutlined />}
              loading={favoriteLoading}
              onClick={() => onFavoriteToggle(application)}
            >
              {application.favorite
                ? t('providerPortal.detail.favorited', 'Favorited')
                : favoriteLabel}
            </Button>
            <Button
              disabled={blocked || application.status !== 'enabled'}
              icon={<LinkOutlined />}
              loading={launchLoading}
              type="primary"
              onClick={() => onLaunch(application)}
            >
              {t('providerPortal.home.open', 'Open')}
            </Button>
          </div>
        ) : undefined
      }
      open={open}
      title={application?.name ?? t('providerPortal.detail.application', 'Application')}
      width={400}
      onClose={onClose}
      onOpenFull={applicationId ? () => onOpenFull(applicationId) : undefined}
    >
      <div className="soha-portal-inspector">
        {open && canViewDetails ? <ReadFeedback query={applicationQuery} label="门户应用" /> : null}

        {!application && applicationQuery.isLoading ? (
          <div style={{ display: 'flex', justifyContent: 'center', padding: 24 }}>
            <Spin />
          </div>
        ) : application ? (
          <>
            <div className="soha-portal-inspector__identity">
              <span className="soha-portal-app-icon">
                <PortalApplicationAvatar application={application} />
              </span>
              <div className="soha-portal-inspector__copy">
                <Text strong>{application.name}</Text>
                <div className="soha-portal-inspector__tags">
                  <StatusTag value={application.status} label={statusLabel} />
                  <Tag>{providerLabel}</Tag>
                  {application.featured ? (
                    <Tag color="blue">{t('providerPortal.home.featured', 'Featured')}</Tag>
                  ) : null}
                </div>
                <Paragraph style={{ marginBottom: 0 }} type="secondary">
                  {application.description ||
                    t('providerPortal.home.noDescription', 'No description')}
                </Paragraph>
              </div>
            </div>

            <Descriptions
              className="soha-portal-detail-descriptions"
              column={1}
              size="small"
              items={[
                {
                  key: 'slug',
                  label: t('providerPortal.detail.slug', 'Slug'),
                  children: <Text code>{application.slug}</Text>,
                },
                {
                  key: 'status',
                  label: t('common.status', 'Status'),
                  children: <StatusTag value={application.status} label={statusLabel} />,
                },
                {
                  key: 'providerType',
                  label: t('identity.applications.providerType', 'Provider type'),
                  children: providerLabel,
                },
                {
                  key: 'providerId',
                  label: t('identity.applications.providerId', 'Provider ID'),
                  children: application.providerId || '-',
                },
                {
                  key: 'lastLaunchedAt',
                  label: t('providerPortal.detail.lastLaunch', 'Last launch'),
                  children: formatPortalDateTime(application.lastLaunchedAt, localeCode),
                },
                {
                  key: 'updatedAt',
                  label: t('common.updatedAt', 'Updated At'),
                  children: formatPortalDateTime(application.updatedAt, localeCode),
                },
              ]}
            />

            <div className="soha-portal-inspector__section">
              <span className="soha-portal-inspector__section-title">
                {t('identity.applications.launchUrl', 'Launch URL')}
              </span>
              {application.launchUrl ? (
                <div className="soha-portal-url-capsule">
                  <Text className="soha-portal-url" copyable>
                    {application.launchUrl}
                  </Text>
                </div>
              ) : !applicationQuery.isLoading ? (
                <ContextFeedback
                  showIcon
                  type="warning"
                  title={t(
                    'providerPortal.home.launchUrlNotConfigured',
                    'Application launch URL is not configured',
                  )}
                />
              ) : null}
            </div>

            <div className="soha-portal-inspector__section">
              <span className="soha-portal-inspector__section-title">
                {t('providerPortal.home.tags', 'Tags')}
              </span>
              <div className="soha-portal-app-tags">
                <PortalTagsOrEmpty values={application.tags} />
              </div>
            </div>
          </>
        ) : null}
      </div>
    </SplitInspector>
  )
}
