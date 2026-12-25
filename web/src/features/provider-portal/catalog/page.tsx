import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementRefreshButton } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { StatusTag } from '@/components/status-tag'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import type { IdentityApplication } from '@/features/identity'
import { localeText, useI18n } from '@/i18n'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import {
  InfoCircleOutlined,
  LoadingOutlined,
  LockOutlined,
  MoreOutlined,
  StarFilled,
  StarOutlined,
} from '@ant-design/icons'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { InputRef } from 'antd'
import { Button, Dropdown, Empty, Input, Spin, Tag, Typography } from 'antd'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { PortalApplicationInspector } from './application-inspector'
import { providerPortalMutations } from '../mutations'
import '../provider-portal-pages.css'
import { providerPortalQueries } from '../queries'
import { PortalApplicationAvatar, portalStatusLabels } from '../shared/application-ui'
import { useAnnouncementInbox } from '@/features/announcements'
import { PortalMyAssetsCard } from '@/features/asset'
import { portalApplicationSearchText } from '../shared/formatters'
import { PortalOnboardingChecklistCard } from '../onboarding/onboarding-checklist-card'

const { Text } = Typography

function ApplicationCard({
  application,
  canViewDetails,
  favoriteLoading,
  launchLoading,
  blocked,
  onFavoriteToggle,
  onLaunch,
  onViewDetails,
}: {
  application: IdentityApplication
  canViewDetails: boolean
  favoriteLoading: boolean
  launchLoading: boolean
  blocked: boolean
  onFavoriteToggle: (application: IdentityApplication) => void
  onLaunch: (application: IdentityApplication) => void
  onViewDetails: (application: IdentityApplication) => void
}) {
  const { t } = useI18n()
  const status = portalStatusLabels[application.status] ?? portalStatusLabels.draft
  const statusLabel = t(`providerPortal.application.status.${application.status}`, status.label)
  const favoriteLabel = application.favorite
    ? t('providerPortal.home.unfavorite', 'Unfavorite')
    : t('providerPortal.home.favorite', 'Favorite')
  const openLabel = t('providerPortal.home.open', 'Open')
  const isEnabled = application.status === 'enabled'

  return (
    <div
      className={`soha-portal-app-card is-small${application.favorite ? ' is-favorite' : ''}${!isEnabled ? ' is-unavailable' : ''}`}
    >
      <button
        aria-label={`${openLabel} ${application.name}${isEnabled ? '' : `: ${statusLabel}`}`}
        aria-busy={launchLoading}
        className="soha-portal-app-launch"
        disabled={blocked || !isEnabled || launchLoading}
        type="button"
        onClick={() => onLaunch(application)}
      >
        <span className="soha-portal-app-icon">
          <PortalApplicationAvatar application={application} />
          {application.favorite ? (
            <span className="soha-portal-app-fav-badge" aria-hidden="true">
              <StarFilled />
            </span>
          ) : null}
          {launchLoading ? <LoadingOutlined className="soha-portal-app-loading" spin /> : null}
        </span>
        <span className="soha-portal-app-body">
          <Text className="soha-portal-app-title" ellipsis={{ tooltip: application.name }}>
            {application.name}
          </Text>
        </span>
      </button>
      {!isEnabled || application.featured || application.requiresStepUp ? (
        <div className="soha-portal-app-meta">
          {!isEnabled ? <StatusTag value={application.status} label={statusLabel} /> : null}
          {application.requiresStepUp ? (
            <Tag color="gold" icon={<LockOutlined />}>
              {t('providerPortal.home.requiresStepUp', '需要二次验证')}
            </Tag>
          ) : null}
          {application.featured ? (
            <Tag color="blue">{t('providerPortal.home.featured', 'Featured')}</Tag>
          ) : null}
        </div>
      ) : null}
      <Dropdown
        menu={{
          items: [
            {
              key: 'favorite',
              icon: application.favorite ? <StarFilled /> : <StarOutlined />,
              label: favoriteLabel,
              disabled: blocked || favoriteLoading,
            },
            ...(canViewDetails
              ? [
                  {
                    key: 'details',
                    icon: <InfoCircleOutlined />,
                    label: t('providerPortal.home.details', 'Details'),
                  },
                ]
              : []),
          ],
          onClick: ({ key }) => {
            if (key === 'favorite') onFavoriteToggle(application)
            if (key === 'details') onViewDetails(application)
          },
        }}
        placement="bottomRight"
        trigger={['click']}
      >
        <Button
          aria-label={`${t('common.actions', 'Actions')} ${application.name}`}
          className="soha-portal-app-more"
          icon={<MoreOutlined />}
          loading={favoriteLoading}
          size="small"
          type="text"
        />
      </Dropdown>
    </div>
  )
}

export function SohaProviderPortalPage() {
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const { t, localeCode } = useI18n()
  const queryClient = useQueryClient()
  const [query, setQuery] = useState('')
  const [inspectedAppId, setInspectedAppId] = useState<string | null>(null)
  const searchInputRef = useRef<InputRef>(null)

  const bootstrapQuery = useQuery(providerPortalQueries.bootstrap())
  const permissionSnapshotQuery = usePermissionSnapshot()
  const permissionSnapshot = readableQueryData(permissionSnapshotQuery)?.data
  const launchMutation = useOperationMutation(providerPortalMutations.launch(queryClient), {
    label: ['打开应用', 'Open application'],
    target: (v) => v.name,
    resultError: (decision) =>
      decision.launchUrl
        ? undefined
        : new Error(
            t(
              'providerPortal.home.launchUrlNotConfigured',
              'Application launch URL is not configured',
            ),
          ),
    receipt: () => ({
      message: '已收到应用入口',
      evidence: '目标系统是否登录成功由目标系统确认。',
    }),
  })
  const favoriteMutation = useOperationMutation(
    providerPortalMutations.toggleFavorite(queryClient),
    {
      label: ['更新应用收藏', 'Update favorite'],
      target: (v) => v.name,
      receipt: (_, v) => ({ message: v.favorite ? '已取消收藏' : '已收藏' }),
    },
  )
  const announcementQuery = useAnnouncementInbox()

  const openSearch = () => {
    searchInputRef.current?.focus({ cursor: 'end' })
  }

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null
      const inEditable = Boolean(
        target &&
        (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable),
      )

      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'f') {
        event.preventDefault()
        openSearch()
        return
      }

      if (!inEditable && !event.metaKey && !event.ctrlKey && !event.altKey) {
        if (event.key === '/') {
          event.preventDefault()
          openSearch()
        }
      }
    }

    window.addEventListener('keydown', handleKeyDown)
    return () => window.removeEventListener('keydown', handleKeyDown)
  }, [])

  const launchApplication = (application: IdentityApplication) => {
    if (application.requiresStepUp) {
      navigate(`/auth/step-up?return_to=${encodeURIComponent('/portal')}`)
      return
    }
    launchMutation.mutate(application, {
      onSuccess: (decision) => {
        if (decision.launchUrl) window.location.assign(decision.launchUrl)
      },
    })
  }

  const bootstrap = readableQueryData(bootstrapQuery)
  const operationBlocked =
    launchMutation.blocked || favoriteMutation.blocked || queryAccessDenied(bootstrapQuery)
  const canViewApplicationDetails = hasPermission(permissionSnapshot, 'identity.applications.view')
  const applications = bootstrap?.applications ?? []
  const activeInspectedAppId = canViewApplicationDetails ? inspectedAppId : null
  const inspectedInitialApp = applications.find((item) => item.id === activeInspectedAppId)

  const favoritesOnly = searchParams.get('group') === 'favorites'
  const selectedTag = searchParams.get('tag')?.trim() || undefined
  const favoriteCount = useMemo(
    () => applications.filter((application) => application.favorite).length,
    [applications],
  )
  const tagCounts = useMemo(() => {
    const counts = new Map<string, number>()
    for (const application of applications) {
      for (const rawTag of application.tags ?? []) {
        const tag = rawTag?.trim()
        if (!tag) continue
        counts.set(tag, (counts.get(tag) ?? 0) + 1)
      }
    }
    return Array.from(counts.entries())
  }, [applications])

  const selectFilter = (filter: { group?: 'favorites'; tag?: string }) => {
    const next = new URLSearchParams(searchParams)
    next.delete('group')
    next.delete('tag')
    if (filter.group) next.set('group', filter.group)
    if (filter.tag) next.set('tag', filter.tag)
    setSearchParams(next, { replace: true })
  }

  const filteredApplications = useMemo(() => {
    const keyword = query.trim().toLowerCase()
    return applications.filter((application) => {
      if (favoritesOnly && !application.favorite) return false
      if (selectedTag && !application.tags?.includes(selectedTag)) return false
      if (keyword && !portalApplicationSearchText(application).includes(keyword)) return false
      return true
    })
  }, [applications, favoritesOnly, query, selectedTag])

  if (bootstrapQuery.isLoading) {
    return (
      <div className="soha-provider-portal is-loading">
        <Spin size="large" />
      </div>
    )
  }

  const searchLabel = localeText(
    localeCode,
    '搜索应用、标签或协议',
    'Search apps, tags, or protocol',
  )

  return (
    <div className="soha-page soha-provider-portal soha-provider-portal-home is-app-shell">
      <ReadFeedback query={bootstrapQuery} label="应用门户" />
      <ReadFeedback
        query={announcementQuery}
        label="门户公告"
        canRead={announcementQuery.isEnabled}
      />
      {!queryAccessDenied(bootstrapQuery) ? (
        <>
          {launchMutation.feedback}
          {favoriteMutation.feedback}
        </>
      ) : null}

      {!queryAccessDenied(bootstrapQuery) ? <PortalOnboardingChecklistCard /> : null}

      <section className="soha-portal-apps">
        <div
          className="soha-portal-stage-head"
          aria-label={t('providerPortal.home.applications', 'Applications')}
        >
          <div
            className="soha-portal-filter-pills"
            role="tablist"
            aria-label={localeText(localeCode, '应用筛选', 'Application filters')}
          >
            <button
              type="button"
              role="tab"
              aria-selected={!favoritesOnly && !selectedTag}
              className={`soha-portal-filter-pill${!favoritesOnly && !selectedTag ? ' is-active' : ''}`}
              onClick={() => selectFilter({})}
            >
              <span>{t('providerPortal.home.allTags', '全部')}</span>
              <span className="soha-portal-count-pill">{applications.length}</span>
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={favoritesOnly}
              className={`soha-portal-filter-pill${favoritesOnly ? ' is-active' : ''}`}
              onClick={() => selectFilter({ group: 'favorites' })}
            >
              {favoritesOnly ? (
                <StarFilled aria-hidden="true" />
              ) : (
                <StarOutlined aria-hidden="true" />
              )}
              <span>{t('providerPortal.home.favorites', '已收藏')}</span>
              <span className="soha-portal-count-pill">{favoriteCount}</span>
            </button>
            {tagCounts.map(([tag, count]) => (
              <button
                key={tag}
                type="button"
                role="tab"
                aria-selected={selectedTag === tag}
                className={`soha-portal-filter-pill${selectedTag === tag ? ' is-active' : ''}`}
                onClick={() => selectFilter({ tag })}
              >
                <span>{tag}</span>
                <span className="soha-portal-count-pill">{count}</span>
              </button>
            ))}
          </div>

          <div className="soha-portal-stage-head__actions">
            <Input
              ref={searchInputRef}
              allowClear
              aria-label={searchLabel}
              className="soha-portal-catalog-search soha-workbench-toolbar__search"
              placeholder={searchLabel}
              prefix={<AnimatedIcon name="search" />}
              value={query}
              onKeyDown={(event) => {
                if (event.key === 'Escape') {
                  setQuery('')
                  ;(event.currentTarget as HTMLInputElement).blur()
                }
              }}
              onChange={(event) => setQuery(event.target.value)}
            />
            <ManagementRefreshButton
              aria-label={t('providerPortal.home.refresh', '刷新应用门户')}
              loading={bootstrapQuery.isFetching}
              tooltip={t('providerPortal.home.refresh', '刷新应用门户')}
              onClick={() => void bootstrapQuery.refetch()}
            />
          </div>
        </div>

        <div className="soha-portal-catalog-results">
          {bootstrapQuery.isError && !bootstrap ? null : filteredApplications.length ? (
            <div className="soha-portal-app-grid is-small">
              {filteredApplications.map((application) => (
                <ApplicationCard
                  application={application}
                  blocked={operationBlocked}
                  canViewDetails={canViewApplicationDetails}
                  favoriteLoading={
                    favoriteMutation.isPending && favoriteMutation.variables?.id === application.id
                  }
                  key={application.id}
                  launchLoading={
                    launchMutation.isPending && launchMutation.variables?.id === application.id
                  }
                  onFavoriteToggle={(item) => favoriteMutation.mutate(item)}
                  onLaunch={launchApplication}
                  onViewDetails={(item) => setInspectedAppId(item.id)}
                />
              ))}
            </div>
          ) : (
            <div className="soha-portal-empty">
              <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description={
                  favoritesOnly && !query.trim()
                    ? t('providerPortal.home.noFavorites', 'No favorite applications')
                    : t('providerPortal.home.noMatchingApplications', 'No matching applications')
                }
              />
            </div>
          )}
        </div>
      </section>

      <PortalMyAssetsCard />

      <PortalApplicationInspector
        applicationId={activeInspectedAppId}
        blocked={operationBlocked}
        canViewDetails={canViewApplicationDetails}
        favoriteLoading={Boolean(
          activeInspectedAppId &&
          favoriteMutation.isPending &&
          favoriteMutation.variables?.id === activeInspectedAppId,
        )}
        initialApplication={inspectedInitialApp}
        launchLoading={Boolean(
          activeInspectedAppId &&
          launchMutation.isPending &&
          launchMutation.variables?.id === activeInspectedAppId,
        )}
        onClose={() => setInspectedAppId(null)}
        onFavoriteToggle={(item) => favoriteMutation.mutate(item)}
        onLaunch={launchApplication}
        onOpenFull={(id) => {
          setInspectedAppId(null)
          navigate(`/portal/applications/${encodeURIComponent(id)}`)
        }}
      />
    </div>
  )
}
