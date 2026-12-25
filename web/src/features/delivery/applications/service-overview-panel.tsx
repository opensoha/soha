import { lazy, Suspense } from 'react'
import { Button } from 'antd'
import { useNavigate } from 'react-router-dom'
import { ManagementState } from '@/components/management-list'
import type { ServiceSlot } from './service-slot-projection'
import { ServiceCards } from './service-cards'
import { applicationWorkspacePath } from './workspace-navigation'
import type { useApplicationServiceWorkspace } from './service-workspace-model'

const ServiceEnvironmentMatrix = lazy(() =>
  import('./service-environment-matrix').then((module) => ({
    default: module.ServiceEnvironmentMatrix,
  })),
)

type Workspace = ReturnType<typeof useApplicationServiceWorkspace>

export function ServiceDirectoryFeedback({ workspace }: { workspace: Workspace }) {
  const { servicesPending, servicesUnavailable, servicesDenied, servicesQuery } = workspace
  if (!servicesPending && !servicesUnavailable) return null

  return (
    <ManagementState
      compact
      bordered={false}
      kind={servicesPending ? 'loading' : servicesDenied ? 'no-permission' : 'error'}
      title={
        servicesPending
          ? '正在加载服务档案'
          : servicesDenied
            ? '无服务档案查看权限'
            : '服务档案加载失败'
      }
      actions={
        servicesUnavailable && !servicesDenied ? (
          <Button onClick={() => void servicesQuery.refetch()}>重试服务档案</Button>
        ) : undefined
      }
    />
  )
}

export function ServiceOverviewPanel({
  workspace,
  serviceSlots,
  slotCounts,
  canConfigure,
  onConfigure,
  onRefreshRuntime,
}: {
  workspace: Workspace
  serviceSlots?: Map<string, ServiceSlot>
  slotCounts?: { local: number; reference: number; unconfigured: number; unknown: number }
  canConfigure: boolean
  onConfigure: (serviceId: string) => void
  onRefreshRuntime: () => void
}) {
  const navigate = useNavigate()
  const {
    application,
    activeEnvironment,
    activeEnvironmentId,
    environments,
    filteredServiceCards,
    services,
    servicesPending,
    servicesUnavailable,
    servicesQuery,
    runtimeQuery,
    selectService,
    selectionValue,
    serviceSearch,
    setServiceSearch,
    serviceStatus,
    visibleServiceCards,
    isMatrixView,
    setMatrixView,
  } = workspace

  return (
    <>
      <ServiceDirectoryFeedback workspace={workspace} />
      {visibleServiceCards.length ? (
        <ServiceCards
          search={serviceSearch}
          onSearchChange={setServiceSearch}
          totalCount={visibleServiceCards.length}
          selectedServiceId={selectionValue}
          serviceSlots={serviceSlots}
          slotCounts={activeEnvironmentId && services.length ? slotCounts : undefined}
          matrixActive={isMatrixView}
          onMatrixActiveChange={setMatrixView}
          refreshing={runtimeQuery.isFetching || servicesQuery.isFetching}
          onRefresh={() => {
            onRefreshRuntime()
            if (servicesQuery.isEnabled) void servicesQuery.refetch()
          }}
          renderMatrix={
            application?.id
              ? () => (
                  <Suspense
                    fallback={<ManagementState compact bordered={false} kind="loading" />}
                  >
                    <ServiceEnvironmentMatrix
                      applicationId={application.id}
                      cards={filteredServiceCards}
                      environments={environments}
                      activeEnvironmentId={activeEnvironmentId}
                      selectedServiceId={selectionValue}
                      onSelectCell={(serviceId, applicationEnvironmentId) => {
                        const target = applicationWorkspacePath(
                          application.id,
                          'services',
                          applicationEnvironmentId,
                          serviceId,
                        )
                        navigate(`${target}&view=matrix`)
                      }}
                    />
                  </Suspense>
                )
              : undefined
          }
          cards={filteredServiceCards}
          statusFor={serviceStatus}
          runtimeReady={Boolean(activeEnvironment && activeEnvironment.status !== 'unavailable')}
          canConfigure={canConfigure}
          onSelect={selectService}
          onConfigure={onConfigure}
        />
      ) : servicesQuery.isSuccess &&
        !services.length &&
        !servicesPending &&
        !servicesUnavailable ? (
        <ManagementState
          compact
          bordered={false}
          kind="not-configured"
          title="暂无服务"
          description="添加服务后，在当前环境中查看运行实例。"
        />
      ) : null}
    </>
  )
}
