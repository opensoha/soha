import { Suspense, lazy } from 'react'
import { Button, Empty, Space, Spin, Tabs, Typography } from 'antd'
import { useSearchParams } from 'react-router-dom'
import { useI18n } from '@/i18n'

const ReleaseBundlesPage = lazy(() =>
  import('../release-bundles/list-page').then((module) => ({ default: module.ReleaseBundlesPage })),
)
const ArtifactInventoryView = lazy(() =>
  import('../release-bundles/artifact-inventory-view').then((module) => ({
    default: module.ArtifactInventoryView,
  })),
)

const { Text } = Typography

type ArtifactCenterView = 'bundles' | 'artifacts' | 'channels'

const loadingFallback = (
  <div style={{ padding: 48, textAlign: 'center' }}>
    <Spin />
  </div>
)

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
          <Text>
            {english ? 'Channel distribution is not connected yet.' : '渠道分发暂未接入。'}
          </Text>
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
          children: (
            <Suspense fallback={loadingFallback}>
              <ArtifactInventoryView />
            </Suspense>
          ),
        },
        {
          key: 'channels',
          label: english ? 'Channel Distribution' : '渠道分发',
          children: (
            <ChannelDistributionView
              english={english}
              onOpenBundles={() => changeView('bundles')}
            />
          ),
        },
      ]}
    />
  )
}
