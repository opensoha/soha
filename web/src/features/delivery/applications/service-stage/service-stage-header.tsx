import { lazy, Suspense } from 'react'
import { Button, Dropdown, Space, Tabs, Tooltip, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementRefreshButton } from '@/components/management-list'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { useSplitInspectorContext } from '@/components/split-card-drawer'
import { isApiError } from '@/services/api-error'
import type { ApplicationEnvironmentNavigation } from '@opensoha/contracts/gen/ts/sohaapi'
import type { ApplicationRuntimeWorkload } from '../../types'
import { ServiceSlotBadge, type ApplicationWorkspaceDetailProps } from '../workspace-shell'
import type { ServiceCard } from '../service-cards'

const ServiceRuntimeActions = lazy(async () => {
  const module = await import('../../runtime/service-pod-workspace')
  return { default: module.ServiceRuntimeActions }
})

const { Text } = Typography

export function ServiceStageHeader({
  applicationId,
  activeEnvironmentId,
  activeNavigation,
  selectionValue,
  serviceName,
  currentServiceCard,
  selectedStatus,
  serviceNamespaces,
  focusedSlot,
  focusedReference,
  sourceEnvId,
  sourceEnvKey,
  sourceQueryError,
  podCount,
  observedReady,
  observedRestarts,
  hasOtherPodSources,
  runtimeForbidden,
  runtimeActionUnavailable,
  runtimeActionReason,
  runtimeReadable,
  runtimeQueryEnabled,
  runtimeQueryFetching,
  selectedWorkloads,
  projectPods,
  canUpdateApplication,
  canViewWorkflows,
  canViewBuilds,
  canOpenManifestRelease,
  hasFocusedService,
  isComposeService,
  isArtifactPublishService,
  isVMService,
  normalizedServiceTab,
  onSelectOverview,
  onSetActiveTab,
  onOpenServiceTab,
  onRefresh,
  onOpenWorkflowRelease,
  onOpenManifestRelease,
}: {
  applicationId: string
  activeEnvironmentId: string
  activeNavigation?: ApplicationEnvironmentNavigation
  selectionValue?: string
  serviceName?: string
  currentServiceCard?: ServiceCard
  selectedStatus: { tone: string; label: string; description?: string }
  serviceNamespaces: string[]
  focusedSlot?: ApplicationWorkspaceDetailProps['focusedSlot']
  focusedReference?: unknown
  sourceEnvId?: string
  sourceEnvKey?: string
  sourceQueryError?: unknown
  podCount?: number
  observedReady?: number
  observedRestarts?: number
  hasOtherPodSources: boolean
  runtimeForbidden: boolean
  runtimeActionUnavailable: boolean
  runtimeActionReason: string
  runtimeReadable: boolean
  runtimeQueryEnabled: boolean
  runtimeQueryFetching: boolean
  selectedWorkloads: ApplicationRuntimeWorkload[]
  projectPods: boolean
  canUpdateApplication: boolean
  canViewWorkflows: boolean
  canViewBuilds: boolean
  canOpenManifestRelease: boolean
  hasFocusedService: boolean
  isComposeService: boolean
  isArtifactPublishService: boolean
  isVMService: boolean
  normalizedServiceTab: string
  onSelectOverview: () => void
  onSetActiveTab: (tab: string, environmentId?: string) => void
  onOpenServiceTab: (tab: string) => void
  onRefresh: () => void
  onOpenWorkflowRelease: () => void
  onOpenManifestRelease: () => void
}) {
  const { inSplitInspector } = useSplitInspectorContext()
  return (
    <header className="soha-service-summary">
      <div className="soha-service-summary__top">
        <div className="soha-service-detail-identity">
          <div className="soha-service-detail-identity__title">
            {!inSplitInspector ? (
              <Button
                type="text"
                size="small"
                icon={<AnimatedIcon name="arrow-left" />}
                aria-label="返回服务总览"
                title="返回服务总览"
                onClick={onSelectOverview}
              />
            ) : null}
            <h1>{serviceName || '服务'}</h1>
            {serviceName ? <Text copyable={{ text: serviceName }} /> : null}
          </div>
          <div className="soha-service-location">
            {selectedStatus.description ? (
              <Tooltip title={selectedStatus.description} trigger={['hover', 'focus']}>
                <span tabIndex={0} aria-label={selectedStatus.description}>
                  <StatusTag value={selectedStatus.tone} label={selectedStatus.label} />
                </span>
              </Tooltip>
            ) : (
              <StatusTag value={selectedStatus.tone} label={selectedStatus.label} />
            )}
            {serviceNamespaces.length === 1 ? (
              <MetadataTag label={serviceNamespaces[0]} tone="blue" />
            ) : serviceNamespaces.length > 1 ? (
              <Tooltip title={serviceNamespaces.join('、')}>
                <span tabIndex={0}>
                  <MetadataTag label="多个命名空间" tone="blue" />
                </span>
              </Tooltip>
            ) : null}
            {currentServiceCard?.kind ? <MetadataTag label={currentServiceCard.kind} /> : null}
            <ServiceSlotBadge slot={focusedSlot} />
            {sourceEnvKey ? (
              <Button
                size="small"
                type="link"
                onClick={() => onSetActiveTab('services', sourceEnvId || sourceEnvKey)}
              >
                {`引用自 ${sourceEnvKey}`}
              </Button>
            ) : null}
            {focusedReference && sourceQueryError ? (
              <MetadataTag
                label={
                  isApiError(sourceQueryError) && sourceQueryError.status === 403
                    ? '无源访问权限'
                    : '来源待核对'
                }
                tone="orange"
              />
            ) : null}
            <span className="soha-service-location__stat">
              就绪{' '}
              <strong>
                {podCount !== undefined && !hasOtherPodSources
                  ? `${observedReady ?? '—'}/${podCount}`
                  : '—'}
              </strong>
            </span>
            <span className="soha-service-location__stat">
              累计重启{' '}
              <strong>
                {podCount !== undefined && !hasOtherPodSources
                  ? (observedRestarts ?? '—')
                  : '—'}
              </strong>
            </span>
            {activeNavigation?.isProduction ? (
              <StatusTag value="warning" label="生产环境 PROD" />
            ) : null}
          </div>
        </div>
        <Space size={8} className="soha-service-actions" wrap>
          <ManagementRefreshButton
            tooltip="刷新当前环境"
            disabled={!runtimeQueryEnabled}
            loading={runtimeQueryFetching}
            onClick={onRefresh}
          />
          {!runtimeForbidden && runtimeActionUnavailable ? (
            <>
              <Tooltip title={runtimeActionReason}>
                <span tabIndex={0} aria-label={runtimeActionReason}>
                  <Button autoInsertSpace={false} disabled>
                    扩缩容
                  </Button>
                </span>
              </Tooltip>
              <Tooltip title={runtimeActionReason}>
                <span tabIndex={0} aria-label={runtimeActionReason}>
                  <Button autoInsertSpace={false} disabled>
                    重启
                  </Button>
                </span>
              </Tooltip>
            </>
          ) : selectedWorkloads.length > 0 && runtimeReadable && projectPods ? (
            canUpdateApplication ? (
              <Button onClick={() => onOpenServiceTab('runtime')}>运行操作</Button>
            ) : null
          ) : selectedWorkloads.length > 0 && runtimeReadable ? (
            <Suspense fallback={null}>
              <ServiceRuntimeActions
                key={`${activeEnvironmentId}/${selectionValue ?? ''}`}
                applicationId={applicationId}
                labelTargets={selectedWorkloads.length > 1}
                workloads={selectedWorkloads.filter((workload) => !workload.source)}
              />
            </Suspense>
          ) : null}
          {!runtimeForbidden ? (
            <Button onClick={() => onOpenServiceTab('configuration')}>更新配置</Button>
          ) : null}
          {!runtimeForbidden &&
          (canViewWorkflows || (canViewBuilds && !canOpenManifestRelease)) ? (
            <Space.Compact>
              <Button
                type="primary"
                icon={<AnimatedIcon name="play-circle" />}
                onClick={onOpenWorkflowRelease}
              >
                发布
              </Button>
              {canOpenManifestRelease ? (
                <Dropdown
                  trigger={['click']}
                  menu={{
                    items: [{ key: 'manifest', label: '发布清单' }],
                    onClick: onOpenManifestRelease,
                  }}
                >
                  <Button
                    type="primary"
                    icon={<AnimatedIcon name="chevron-down" />}
                    aria-label="更多发布方式"
                  />
                </Dropdown>
              ) : null}
            </Space.Compact>
          ) : canOpenManifestRelease ? (
            <Button
              type="primary"
              icon={<AnimatedIcon name="blocks" />}
              onClick={onOpenManifestRelease}
            >
              发布清单
            </Button>
          ) : null}
          <Dropdown
            trigger={['click']}
            menu={{
              items: [
                { key: 'related-resources', label: '关联资源' },
                ...(hasFocusedService ? [{ key: 'resources', label: '资源清单' }] : []),
              ],
              onClick: ({ key }) => onOpenServiceTab(key),
            }}
          >
            <Button
              type="text"
              icon={<AnimatedIcon name="more-vertical" />}
              aria-label="更多服务操作"
            />
          </Dropdown>
        </Space>
      </div>
      <Tabs
        className="soha-resource-tabs is-header-only"
        activeKey={normalizedServiceTab}
        onChange={onOpenServiceTab}
        items={[
          {
            key: 'pods',
            label: isComposeService ? (
              '容器'
            ) : isArtifactPublishService ? (
              '渠道版本'
            ) : isVMService ? (
              '主机实例'
            ) : (
              <>
                Pods
                {podCount !== undefined && !hasOtherPodSources ? (
                  <>
                    {' '}
                    <span className="soha-service-pod-count">{podCount}</span>
                  </>
                ) : null}
              </>
            ),
          },
          { key: 'metrics', label: '指标' },
          { key: 'runtime', label: '资源关系' },
          { key: 'configuration', label: '配置' },
          { key: 'build', label: '构建' },
          { key: 'tests', label: '测试' },
          { key: 'records', label: '记录' },
        ]}
      />
    </header>
  )
}
