import { Suspense, lazy } from 'react'
import { Button, Empty, List, Space, Spin, Tabs, Typography } from 'antd'
import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { ContextFeedback } from '@/components/context-feedback'
import { StatusTag } from '@/components/status-tag'
import { useI18n } from '@/i18n'
import { summarizeReleaseBundleArtifact } from '../delivery-status'
import { deliveryQueries } from '../queries'

const ReleaseBundlesPage = lazy(() =>
  import('../release-bundles/list-page').then((module) => ({ default: module.ReleaseBundlesPage })),
)

const { Text } = Typography

type ArtifactCenterView = 'bundles' | 'artifacts' | 'channels'

const loadingFallback = (
  <div style={{ padding: 48, textAlign: 'center' }}>
    <Spin />
  </div>
)

function ArtifactSummaryView({ english }: { english: boolean }) {
  const bundlesQuery = useQuery(deliveryQueries.releaseBundles.list())
  const bundles = bundlesQuery.data ?? []

  if (bundlesQuery.isLoading) {
    return loadingFallback
  }
  if (bundlesQuery.isError) {
    return (
      <ContextFeedback
        showIcon
        type="error"
        title={english ? 'Unable to read artifact summaries' : '无法读取制品摘要'}
        action={
          <Button size="small" onClick={() => void bundlesQuery.refetch()}>
            {english ? 'Retry' : '重试'}
          </Button>
        }
      />
    )
  }

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <ContextFeedback
        showIcon
        type="info"
        title={
          english
            ? 'Version bundle artifact summary. Non-image artifact filtering is not available yet.'
            : '当前展示版本包制品摘要；非镜像制品筛选尚未接入。'
        }
      />
      <List
        dataSource={bundles}
        locale={{
          emptyText: (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={english ? 'No version bundles yet' : '暂无可展示的版本包制品'}
            />
          ),
        }}
        renderItem={(bundle) => (
          <List.Item key={bundle.id}>
            <Space orientation="vertical" size={2} style={{ width: '100%' }}>
              <Space size={8} wrap>
                <Text strong>{bundle.version}</Text>
                <StatusTag value={bundle.status} />
              </Space>
              <Text type="secondary">
                {bundle.applicationId}
                {bundle.applicationEnvironmentId ? ` · ${bundle.applicationEnvironmentId}` : ''}
              </Text>
              <Text code>{summarizeReleaseBundleArtifact(bundle)}</Text>
            </Space>
          </List.Item>
        )}
      />
    </Space>
  )
}

function ChannelDistributionView({
  english,
  onOpenBundles,
}: {
  english: boolean
  onOpenBundles: () => void
}) {
  return (
    <Empty
      image={Empty.PRESENTED_IMAGE_SIMPLE}
      description={
        <Space orientation="vertical" size={8}>
          <Text>{english ? 'Channel distribution is not connected yet.' : '渠道分发暂未接入。'}</Text>
          <Text type="secondary">
            {english
              ? 'Confirm the artifact summary in version bundles before configuring distribution channels.'
              : '请先在版本包中确认制品摘要，再配置分发渠道。'}
          </Text>
        </Space>
      }
    >
      <Button type="primary" onClick={onOpenBundles}>
        {english ? 'Open version bundles' : '前往版本包'}
      </Button>
    </Empty>
  )
}

export function ArtifactCenterHub() {
  const { localeCode } = useI18n()
  const english = localeCode === 'en_US'
  const [searchParams, setSearchParams] = useSearchParams()
  const requestedView = searchParams.get('view')?.trim()
  const activeView: ArtifactCenterView =
    requestedView === 'artifacts' || requestedView === 'channels' ? requestedView : 'bundles'

  const changeView = (key: string) => {
    const next = new URLSearchParams(searchParams)
    if (key === 'bundles') {
      next.delete('view')
    } else {
      next.set('view', key)
    }
    setSearchParams(next, { replace: true })
  }

  return (
    <Tabs
      activeKey={activeView}
      className="soha-resource-tabs"
      destroyOnHidden
      onChange={changeView}
      items={[
        {
          key: 'bundles',
          label: english ? 'Version Bundles' : '版本包',
          children: (
            <Suspense fallback={loadingFallback}>
              <ReleaseBundlesPage />
            </Suspense>
          ),
        },
        {
          key: 'artifacts',
          label: english ? 'Artifact List' : '制品清单',
          children: <ArtifactSummaryView english={english} />,
        },
        {
          key: 'channels',
          label: english ? 'Channel Distribution' : '渠道分发',
          children: (
            <ChannelDistributionView english={english} onOpenBundles={() => changeView('bundles')} />
          ),
        },
      ]}
    />
  )
}
