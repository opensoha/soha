import { lazy, Suspense, useCallback, useEffect, useImperativeHandle, useState } from 'react'
import { Select } from 'antd'
import { useSearchParams } from 'react-router-dom'
import { ManagementState } from '@/components/management-list'
import { SplitInspector } from '@/components/split-card-drawer'
import { refreshWorkspaceRuntime } from './service-workspace-model'
import { applicationEnvironmentSearch } from './workspace-navigation'
import {
  ApplicationWorkspaceRoute,
  readWorkspaceRoute,
  type ApplicationWorkspaceDetailProps,
} from './workspace-shell'
import type { SettingsRequest } from './detail-settings-stage'
import type { ManifestLaunch } from './detail-delivery-stage'
import './styles.css'

const ServiceStage = lazy(() =>
  import('./detail-service-stage').then((module) => ({ default: module.ApplicationServiceStage })),
)
const SettingsStage = lazy(() =>
  import('./detail-settings-stage').then((module) => ({
    default: module.ApplicationSettingsStage,
  })),
)
const DeliveryStage = lazy(() =>
  import('./detail-delivery-stage').then((module) => ({
    default: module.ApplicationDeliveryStage,
  })),
)

export function ApplicationDetailPage() {
  return <ApplicationWorkspaceRoute Detail={ApplicationDetailWorkspace} />
}

export function ApplicationDetailWorkspace({
  actions,
  onActionsReady,
  ...props
}: ApplicationWorkspaceDetailProps) {
  const { workspace, refreshEnvironmentReferences } = props
  const [searchParams, setSearchParams] = useSearchParams()
  const { activeTab, settingsKey, launch, serviceEditor } = readWorkspaceRoute(searchParams)
  const [settingsRequest, setSettingsRequest] = useState<SettingsRequest>()
  const [manifestRequest, setManifestRequest] = useState<ManifestLaunch>()
  const [settingsVisited, setSettingsVisited] = useState(false)
  const [deliveryVisited, setDeliveryVisited] = useState(false)
  const visibleSettingsKey = activeTab === 'delivery' && !serviceEditor ? '' : settingsKey
  const showSettings = Boolean(visibleSettingsKey || serviceEditor || settingsRequest)
  const showDelivery = Boolean(activeTab === 'delivery' || launch || manifestRequest)
  const showServiceInspector =
    !workspace.invalidEnvironment && !workspace.serviceOverview && !showSettings && !showDelivery
  const consumeSettingsRequest = useCallback((request: SettingsRequest) => {
    setSettingsRequest((current) => (current === request ? undefined : current))
  }, [])
  const consumeManifestRequest = useCallback((request: ManifestLaunch) => {
    setManifestRequest((current) => (current === request ? undefined : current))
  }, [])

  const setActiveTab = (tab: string, environmentId?: string) => {
    const next =
      environmentId && environmentId !== workspace.activeEnvironmentId
        ? applicationEnvironmentSearch(searchParams, environmentId)
        : new URLSearchParams(searchParams)
    next.set('tab', tab)
    for (const key of ['settings', 'serviceEditor', 'launch', 'buildSourceId']) next.delete(key)
    if (tab !== 'delivery')
      for (const key of ['buildId', 'releaseId', 'workflowRunId']) next.delete(key)
    setSearchParams(next)
  }

  useImperativeHandle(actions, () => ({
    createService: () => setSettingsRequest({ kind: 'service' }),
    createEnvironment: () => setSettingsRequest({ kind: 'environment' }),
    refreshRuntime: () => refreshWorkspaceRuntime(workspace, refreshEnvironmentReferences),
  }))
  useEffect(() => {
    onActionsReady(true)
    return () => onActionsReady(false)
  }, [onActionsReady])
  useEffect(() => {
    if (showSettings) setSettingsVisited(true)
  }, [showSettings])
  useEffect(() => {
    if (showDelivery) setDeliveryVisited(true)
  }, [showDelivery])

  const serviceTitle =
    workspace.currentServiceCard?.name ||
    workspace.focusedService?.name ||
    workspace.selectedWorkloads[0]?.workloadName ||
    ''

  return (
    <>
      <SplitInspector
        open={showServiceInspector}
        width={440}
        defaultWide
        destroyOnHidden
        onClose={() => workspace.selectService('all')}
        ariaLabel={serviceTitle ? `${serviceTitle} 服务详情` : '服务详情'}
        dataTestId="application-service-detail-inspector"
        bodyClassName="is-detail-surface soha-service-inspector-body"
        title={
          <div className="soha-service-inspector-switcher">
            <Select
              size="small"
              aria-label="切换服务"
              value={workspace.selectionValue}
              showSearch={{ optionFilterProp: 'label' }}
              popupMatchSelectWidth={false}
              options={workspace.visibleServiceCards.map((service) => ({
                value: service.id,
                label: service.name,
              }))}
              onChange={(value) => workspace.selectService(value)}
            />
            <span className="soha-service-inspector-switcher__at" aria-hidden="true">
              @
            </span>
            <Select
              size="small"
              aria-label="切换环境"
              value={workspace.activeEnvironmentId || undefined}
              showSearch={{ optionFilterProp: 'label' }}
              popupMatchSelectWidth={false}
              options={workspace.environments.map((env) => ({
                value: env.applicationEnvironmentId,
                label: `${env.environmentName || env.environmentKey || env.environmentId}${env.isProduction ? ' PROD' : ''}`,
              }))}
              onChange={(envId) => setSearchParams(applicationEnvironmentSearch(searchParams, envId))}
            />
          </div>
        }
      >
        {showServiceInspector ? (
          <Suspense fallback={<ManagementState compact kind="loading" title="正在加载服务详情" />}>
            <ServiceStage
              {...props}
              activeTab={activeTab}
              setActiveTab={setActiveTab}
              openServiceModal={(service) => setSettingsRequest({ kind: 'service', service })}
              openBindingEdit={(binding) => setSettingsRequest({ kind: 'environment', binding })}
              onManifestLaunch={setManifestRequest}
            />
          </Suspense>
        ) : null}
      </SplitInspector>
      {showSettings || settingsVisited ? (
        <Suspense
          fallback={
            showSettings ? <ManagementState compact kind="loading" title="正在加载设置" /> : null
          }
        >
          <SettingsStage
            {...props}
            settingsKey={visibleSettingsKey}
            request={settingsRequest}
            consumeRequest={consumeSettingsRequest}
            setActiveTab={setActiveTab}
          />
        </Suspense>
      ) : null}
      {showDelivery || deliveryVisited ? (
        <Suspense
          fallback={
            showDelivery ? <ManagementState compact kind="loading" title="正在加载交付" /> : null
          }
        >
          <DeliveryStage
            {...props}
            activeTab={serviceEditor ? 'services' : activeTab}
            manifestRequest={manifestRequest}
            consumeManifestRequest={consumeManifestRequest}
            setActiveTab={setActiveTab}
          />
        </Suspense>
      ) : null}
    </>
  )
}
