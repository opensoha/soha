import { Suspense, lazy, useMemo } from 'react'
import { Empty, Spin, Tabs } from 'antd'
import { useSearchParams } from 'react-router-dom'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { useI18n } from '@/i18n'

const ExecutionHistoryPage = lazy(() =>
  import('../release-board/page').then((module) => ({ default: module.ExecutionHistoryPage })),
)
const ReleasesPage = lazy(() =>
  import('../releases/list-page').then((module) => ({ default: module.ReleasesPage })),
)
const DeliveryAnalysisPage = lazy(() =>
  import('../workbench/analysis-page').then((module) => ({ default: module.DeliveryAnalysisPage })),
)

const loadingFallback = (
  <div style={{ padding: 48, textAlign: 'center' }}>
    <Spin />
  </div>
)

export function DeliveryRecordsHub() {
  const { localeCode } = useI18n()
  const english = localeCode === 'en_US'
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data
  const canViewBatches =
    hasPermission(snapshot, 'delivery.workflows.view') ||
    hasPermission(snapshot, 'delivery.applications.view')
  const canViewReleases = hasPermission(snapshot, 'delivery.releases.view')
  const canViewAnalysis =
    hasPermission(snapshot, 'delivery.execution-tasks.view') ||
    hasPermission(snapshot, 'delivery.release-board.view') ||
    hasPermission(snapshot, 'delivery.release-bundles.view')
  const [searchParams, setSearchParams] = useSearchParams()

  const tabs = useMemo(
    () => [
      {
        key: 'batches' as const,
        label: english ? 'Delivery Batches' : '交付批次',
        visible: canViewBatches,
        render: () => <ExecutionHistoryPage />,
      },
      {
        key: 'releases' as const,
        label: english ? 'Release Records' : '发布记录',
        visible: canViewReleases,
        render: () => <ReleasesPage />,
      },
      {
        key: 'analysis' as const,
        label: english ? 'Issue Analysis' : '问题分析',
        visible: canViewAnalysis,
        render: () => <DeliveryAnalysisPage />,
      },
    ],
    [canViewAnalysis, canViewBatches, canViewReleases, english],
  )

  const visibleTabs = tabs.filter((tab) => tab.visible)
  const requestedView = searchParams.get('view')?.trim()
  const activeTab =
    visibleTabs.find((tab) => tab.key === requestedView) ?? visibleTabs[0] ?? undefined

  const changeView = (key: string) => {
    const next = new URLSearchParams(searchParams)
    if (visibleTabs[0]?.key === key) {
      next.delete('view')
    } else {
      next.set('view', key)
    }
    setSearchParams(next, { replace: true })
  }

  if (permissionQuery.isLoading) {
    return loadingFallback
  }

  if (!activeTab) {
    return (
      <Empty
        image={Empty.PRESENTED_IMAGE_SIMPLE}
        description={
          english
            ? 'No delivery record tabs are available for your current permissions.'
            : '当前账号暂无可查看的交付记录标签页。'
        }
      />
    )
  }

  return (
    <Tabs
      activeKey={activeTab.key}
      className="soha-resource-tabs"
      destroyOnHidden
      onChange={changeView}
      items={visibleTabs.map((tab) => ({
        key: tab.key,
        label: tab.label,
        children: <Suspense fallback={loadingFallback}>{tab.render()}</Suspense>,
      }))}
    />
  )
}
