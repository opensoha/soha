import { Suspense, lazy } from 'react'
import { Spin, Tabs } from 'antd'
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
const ChannelDistributionView = lazy(() =>
  import('../release-bundles/channel-distribution-view').then((module) => ({
    default: module.ChannelDistributionView,
  })),
)

type ArtifactCenterView = 'bundles' | 'artifacts' | 'channels'

const loadingFallback = (
  <div style={{ padding: 48, textAlign: 'center' }}>
    <Spin />
  </div>
)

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
            <Suspense fallback={loadingFallback}>
              <ChannelDistributionView />
            </Suspense>
          ),
        },
      ]}
    />
  )
}
