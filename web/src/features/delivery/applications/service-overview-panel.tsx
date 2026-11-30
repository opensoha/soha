import { Button } from 'antd'
import { ManagementRefreshButton, ManagementState } from '@/components/management-list'
import { ServiceCards } from './service-cards'
import type { useApplicationServiceWorkspace } from './service-workspace-model'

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
  canConfigure,
  onConfigure,
  onRefreshRuntime,
}: {
  workspace: Workspace
  canConfigure: boolean
  onConfigure: (serviceId: string) => void
  onRefreshRuntime: () => void
}) {
  const {
    activeEnvironment,
    filteredServiceCards,
    services,
    servicesPending,
    servicesUnavailable,
    servicesQuery,
    runtimeQuery,
    selectService,
    serviceStatus,
    visibleServiceCards,
  } = workspace

  return (
    <>
      <ServiceDirectoryFeedback workspace={workspace} />
      {visibleServiceCards.length ? (
        <ServiceCards
          refreshAction={
            <ManagementRefreshButton
              aria-label="刷新当前环境"
              tooltip="刷新当前环境"
              loading={runtimeQuery.isFetching || servicesQuery.isFetching}
              onClick={() => {
                onRefreshRuntime()
                if (servicesQuery.isEnabled) void servicesQuery.refetch()
              }}
            />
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
