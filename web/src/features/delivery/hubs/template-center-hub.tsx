import { Suspense, lazy, useMemo, type ReactNode } from 'react'
import { Empty, Spin, Tabs } from 'antd'
import { useSearchParams } from 'react-router-dom'
import { useI18n } from '@/i18n'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'

const BuildTemplatesPage = lazy(() =>
  import('../build-templates/page').then((module) => ({ default: module.BuildTemplatesPage })),
)
const DeploymentTemplatesPage = lazy(() =>
  import('../deployment-templates/page').then((module) => ({
    default: module.DeploymentTemplatesPage,
  })),
)
const WorkflowTemplatesPage = lazy(() =>
  import('../workflow-templates/page').then((module) => ({
    default: module.WorkflowTemplatesPage,
  })),
)
const DeliveryBlueprintsPage = lazy(() =>
  import('../blueprints/page').then((module) => ({ default: module.DeliveryBlueprintsPage })),
)

type TemplateCenterView = 'build' | 'deployment' | 'workflow' | 'blueprint'

interface TemplateTab {
  key: TemplateCenterView
  label: string
  permissionKey: string
  render: () => ReactNode
}

const loadingFallback = (
  <div style={{ padding: 48, textAlign: 'center' }}>
    <Spin />
  </div>
)

export function TemplateCenterHub() {
  const { localeCode } = useI18n()
  const english = localeCode === 'en_US'
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data
  const [searchParams, setSearchParams] = useSearchParams()

  const allTabs = useMemo<TemplateTab[]>(
    () => [
      {
        key: 'build',
        label: english ? 'Build Templates' : '构建模板',
        permissionKey: 'delivery.build-templates.view',
        render: () => <BuildTemplatesPage />,
      },
      {
        key: 'deployment',
        label: english ? 'Deployment Templates' : '部署模板',
        permissionKey: 'delivery.deployment-templates.view',
        render: () => <DeploymentTemplatesPage />,
      },
      {
        key: 'workflow',
        label: english ? 'Workflow Templates' : '流程模板',
        permissionKey: 'delivery.workflow-templates.view',
        render: () => <WorkflowTemplatesPage />,
      },
      {
        key: 'blueprint',
        label: english ? 'Application Blueprints' : '应用蓝图',
        permissionKey: 'delivery.applications.view',
        render: () => <DeliveryBlueprintsPage />,
      },
    ],
    [english],
  )

  const visibleTabs = allTabs.filter((tab) => hasPermission(snapshot, tab.permissionKey))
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
        description={english ? 'No template permissions yet' : '当前没有可访问的模板能力'}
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
