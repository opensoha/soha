import { useQuery } from '@tanstack/react-query'
import { Typography } from 'antd'
import { ManagementState } from '@/components/management-list'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { deliveryQueries } from '../queries'
import type { ApplicationEnvironmentNavigation } from '@opensoha/contracts/gen/ts/sohaapi'
import type { ApplicationRuntimeEnvironment } from '../types'
import { environmentRuntimeStatus } from './runtime-status'
import type { ServiceCard } from './service-cards'
import { serviceReadiness } from './service-workflow'

const { Text } = Typography

export function ServiceEnvironmentMatrix({
  applicationId,
  cards,
  environments,
  activeEnvironmentId,
  selectedServiceId,
  onSelectCell,
}: {
  applicationId: string
  cards: ServiceCard[]
  environments: ApplicationEnvironmentNavigation[]
  activeEnvironmentId?: string
  selectedServiceId?: string
  onSelectCell: (serviceId: string, applicationEnvironmentId: string) => void
}) {
  const runtimeQuery = useQuery(deliveryQueries.applications.runtime(applicationId, Boolean(applicationId)))
  const runtime = readableQueryData(runtimeQuery)
  const runtimeEnvsById = new Map<string, ApplicationRuntimeEnvironment>(
    (runtime?.environments ?? []).map((env) => [env.applicationEnvironmentId, env]),
  )

  const columns: ApplicationEnvironmentNavigation[] = environments.length
    ? environments
    : (runtime?.environments ?? []).map((env) => ({
        applicationEnvironmentId: env.applicationEnvironmentId,
        environmentId: env.environmentId,
        environmentKey: env.environmentKey ?? env.environmentId,
        environmentName: env.environmentName ?? env.environmentKey ?? env.environmentId,
        isProduction: false,
        requiresApproval: false,
      }))

  if (runtimeQuery.isPending && !runtime) {
    return <ManagementState compact bordered={false} kind="loading" title="正在加载多环境运行矩阵" />
  }
  if (runtimeQuery.isError && !runtime) {
    return (
      <ManagementState
        compact
        bordered={false}
        kind={queryAccessDenied(runtimeQuery) ? 'no-permission' : 'error'}
        title={queryAccessDenied(runtimeQuery) ? '无运行态查看权限' : '多环境运行矩阵加载失败'}
      />
    )
  }
  if (!columns.length) {
    return (
      <ManagementState
        compact
        bordered={false}
        kind="not-configured"
        title="尚未绑定应用环境"
        description="新增环境绑定后，可在此对比各服务在多环境下的就绪与运行状态。"
      />
    )
  }

  return (
    <div className="soha-service-matrix-wrap" role="region" aria-label="多服务多环境状态矩阵">
      <table className="soha-service-matrix">
        <thead>
          <tr>
            <th scope="col" className="soha-service-matrix__service-col">
              服务
            </th>
            {columns.map((env) => {
              const label = env.environmentName || env.environmentKey || env.environmentId
              const isActive = env.applicationEnvironmentId === activeEnvironmentId
              return (
                <th
                  key={env.applicationEnvironmentId}
                  scope="col"
                  className={isActive ? 'is-active' : undefined}
                >
                  <div className="soha-service-matrix__env-head">
                    <strong>{label}</strong>
                    <div className="soha-service-matrix__env-badges">
                      {env.isProduction ? <StatusTag value="warning" label="PROD" /> : null}
                      {env.requiresApproval ? <MetadataTag label="审批" tone="orange" /> : null}
                    </div>
                  </div>
                </th>
              )
            })}
          </tr>
        </thead>
        <tbody>
          {cards.map((card) => (
            <tr key={card.id}>
              <th scope="row" className="soha-service-matrix__service-col">
                <div className="soha-service-matrix__service-head">
                  <strong>{card.name}</strong>
                  <MetadataTag label={card.kind} />
                </div>
              </th>
              {columns.map((env) => {
                const envRuntime = runtimeEnvsById.get(env.applicationEnvironmentId)
                const envLabel = env.environmentName || env.environmentKey || env.environmentId
                const matchingWorkloads = (envRuntime?.workloads ?? []).filter(
                  (w) =>
                    w.serviceId === card.id ||
                    (card.service?.key && w.serviceKey === card.service.key),
                )
                const matchingManifests = (envRuntime?.manifestDeployments ?? []).filter(
                  (deployment) =>
                    (envRuntime?.targets ?? []).some(
                      (target) =>
                        target.enabled &&
                        target.executorKind === 'manifest_ssa' &&
                        target.configRef === deployment.bindingId &&
                        (target.serviceId === card.id || target.metadata?.serviceId === card.id),
                    ),
                )
                const hasTarget = (envRuntime?.targets ?? []).some(
                  (t) =>
                    t.serviceId === card.id ||
                    t.metadata?.serviceId === card.id ||
                    matchingWorkloads.some(
                      (w) => w.workloadName === t.workloadName && w.namespace === t.namespace,
                    ),
                )
                const isUnavailable = envRuntime?.status === 'unavailable'
                const hasObserved =
                  matchingWorkloads.length > 0 || matchingManifests.length > 0
                const status = !envRuntime
                  ? { tone: 'default', label: '待观测' }
                  : isUnavailable
                    ? { tone: 'default', label: '不可用' }
                    : !hasObserved && !hasTarget
                      ? { tone: 'default', label: '未配置' }
                      : environmentRuntimeStatus({
                          ...envRuntime,
                          workloads: matchingWorkloads,
                          manifestDeployments: matchingManifests,
                        })
                const readiness =
                  envRuntime && !isUnavailable && matchingWorkloads.length > 0
                    ? serviceReadiness(matchingWorkloads)
                    : undefined
                const isSelectedCell =
                  Boolean(selectedServiceId) &&
                  selectedServiceId === card.id &&
                  env.applicationEnvironmentId === activeEnvironmentId
                return (
                  <td key={env.applicationEnvironmentId}>
                    <button
                      type="button"
                      className={`soha-service-matrix__cell${isSelectedCell ? ' is-selected' : ''}`}
                      aria-current={isSelectedCell ? 'true' : undefined}
                      aria-label={`查看 ${card.name} 在 ${envLabel} 的运行状态`}
                      onClick={() => onSelectCell(card.id, env.applicationEnvironmentId)}
                    >
                      <StatusTag value={status.tone} label={status.label} />
                      {readiness ? (
                        <Text type="secondary" className="soha-service-matrix__ready">
                          {`${readiness.ready} / ${readiness.desired}`}
                        </Text>
                      ) : null}
                    </button>
                  </td>
                )
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
