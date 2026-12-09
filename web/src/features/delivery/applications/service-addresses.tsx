import { Button, Space, Typography } from 'antd'
import { useQueries, useQuery } from '@tanstack/react-query'
import { ContextFeedback } from '@/components/context-feedback'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import {
  gatewayAPIQueries,
  type GatewayDetail,
  type HTTPRoute,
  type GRPCRoute,
} from '@/features/platform'
import { toScopeKey } from '@/types'
import { deliveryQueries } from '../queries'
import type { ApplicationRuntimeWorkload } from '../types'

const { Text } = Typography

function AddressField({
  label,
  values,
  empty,
  note,
  retry,
}: {
  label: string
  values: string[]
  empty: string
  note?: string
  retry?: () => void
}) {
  const addresses = [...new Set(values.map((value) => value.trim()).filter(Boolean))]
  return (
    <div className="soha-service-address-field">
      <dt>{label}</dt>
      <dd>
        {addresses.length > 1 ? (
          <details className="soha-service-address-values">
            <summary>
              {addresses[0]} <span>+{addresses.length - 1}</span>
            </summary>
            {addresses.map((address) => (
              <Text key={address} copyable>
                {address}
              </Text>
            ))}
          </details>
        ) : addresses.length ? (
          <Text className="soha-service-address-value" copyable>
            {addresses[0]}
          </Text>
        ) : (
          <Text type="secondary">{empty}</Text>
        )}
        {note && addresses.length > 0 ? <Text type="secondary">{note}</Text> : null}
        {retry ? (
          <Button className="soha-service-address-value" size="small" type="link" onClick={retry}>
            重试地址
          </Button>
        ) : null}
      </dd>
    </div>
  )
}

const ADDRESSABLE_WORKLOAD_KINDS = new Set([
  'Deployment',
  'StatefulSet',
  'DaemonSet',
  'CronJob',
  'Job',
  'HelmRelease',
  'CustomResource',
])

export function CrossEnvEndpointHints({
  sourceEnvKey,
  serviceKey,
  hasExposedEndpoints = true,
  multiEndpoint = false,
}: {
  sourceEnvKey?: string
  serviceKey?: string
  hasExposedEndpoints?: boolean
  multiEndpoint?: boolean
}) {
  const envKey = sourceEnvKey?.trim()
  const svcKey = serviceKey?.trim()
  if (!envKey || !svcKey) return null
  if (!hasExposedEndpoints) {
    return (
      <ContextFeedback
        type="info"
        showIcon
        title="跨环境只读端点变量"
        description="当前工作负载未暴露可引用端点，不适用端点变量引用。"
      />
    )
  }
  const prefix = `envRef.${envKey}.${svcKey}`
  const items = [
    { label: '默认端点', expr: `\${{ ${prefix}.endpoint }}` },
    { label: '集群内 Service', expr: `\${{ ${prefix}.service }}` },
    { label: 'Ingress 地址', expr: `\${{ ${prefix}.ingress }}` },
    { label: 'Gateway 地址', expr: `\${{ ${prefix}.gateway }}` },
  ]
  return (
    <ContextFeedback
      type="info"
      showIcon
      title="跨环境只读端点变量"
      description={
        <Space orientation="vertical" size={4} style={{ width: '100%' }}>
          <Text type="secondary">
            仅用于当前环境配置模板与测试只读引用，不授予来源环境写入权限。
          </Text>
          {multiEndpoint ? (
            <Text type="secondary">
              检测到多个端点：存在多域名或多 Service 时请显式指定端点名（如{' '}
              <Text code>{`\${{ ${prefix}.endpoints.<name> }}`}</Text>），避免隐式匹配。
            </Text>
          ) : null}
          {items.map((item) => (
            <div key={item.expr}>
              <Text type="secondary">{item.label}：</Text>
              <Text code copyable>
                {item.expr}
              </Text>
            </div>
          ))}
        </Space>
      }
    />
  )
}

export function ServiceAddresses({
  applicationId,
  workload,
  envRefContext,
}: {
  applicationId: string
  workload: ApplicationRuntimeWorkload
  envRefContext?: { sourceEnvKey?: string; serviceKey?: string }
}) {
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data
  const runtimeEnabled =
    hasPermission(snapshot, 'delivery.applications.view') &&
    ADDRESSABLE_WORKLOAD_KINDS.has(workload.workloadKind) &&
    (!workload.sourceStatus || ['linked', 'changed'].includes(workload.sourceStatus))
  // ponytail: one cached runtime read per visible workload; use a batch endpoint for large environments.
  const query = useQuery(
    deliveryQueries.workloads.runtime(
      {
        applicationId,
        applicationEnvironmentId: workload.applicationEnvironmentId,
        workloadName: workload.workloadName,
      },
      runtimeEnabled,
    ),
  )
  const relations = runtimeEnabled ? query.data?.deployment?.relatedResources : undefined
  const routes = (relations ?? []).filter(
    (resource) => resource.kind === 'HTTPRoute' || resource.kind === 'GRPCRoute',
  )
  const routePermissions = routes.map((route) =>
    hasPermission(
      snapshot,
      route.kind === 'HTTPRoute'
        ? 'platform.network.http-routes.view'
        : 'platform.network.grpc-routes.view',
    ),
  )
  const hasDeniedRoutes = routePermissions.some((allowed) => !allowed)
  const canReadGateways = hasPermission(snapshot, 'platform.network.gateways.view')
  const routeQueries = useQueries({
    queries: routes.map((route, index) => {
      const options = gatewayAPIQueries.detail<HTTPRoute | GRPCRoute>(
        route.kind === 'HTTPRoute' ? 'httproutes' : 'grpcroutes',
        toScopeKey(workload.clusterId, route.namespace || workload.namespace),
        route.name,
      )
      return { ...options, enabled: options.enabled && routePermissions[index] && canReadGateways }
    }),
  })
  const readableRouteQueries = routeQueries.filter((_, index) => routePermissions[index])
  const parents = [
    ...new Set(readableRouteQueries.flatMap((route) => route.data?.parentRefs ?? [])),
  ]
    .map((reference) => reference.split('/'))
    .filter((parts) => parts.length === 2 && parts.every(Boolean))
  const gatewayQueries = useQueries({
    queries: parents.map(([namespace, name]) => {
      const options = gatewayAPIQueries.detail<GatewayDetail>(
        'gateways',
        toScopeKey(workload.clusterId, namespace),
        name,
      )
      return { ...options, enabled: options.enabled && canReadGateways }
    }),
  })
  const gatewayError =
    readableRouteQueries.some((result) => result.isError) ||
    gatewayQueries.some((result) => result.isError)
  const gatewayLoading =
    readableRouteQueries.some((result) => result.isPending) ||
    gatewayQueries.some((result) => result.isPending)
  const isRelated = (kind: string, name: string, namespace: string) =>
    (relations ?? []).some(
      (resource) =>
        resource.kind === kind &&
        resource.name === name &&
        (resource.namespace || workload.namespace) === namespace,
    )
  const services = (query.data?.services ?? []).filter((service) =>
    isRelated('Service', service.name, service.namespace),
  )
  const ingresses = (query.data?.ingresses ?? []).filter((ingress) =>
    isRelated('Ingress', ingress.name, ingress.namespace),
  )
  const serviceAddresses = services.flatMap((service) => {
    const entries: string[] = []
    if (service.clusterIp && service.clusterIp.toLowerCase() !== 'none') {
      entries.push(service.clusterIp)
    }
    if (service.name && (service.namespace || workload.namespace)) {
      entries.push(`${service.name}.${service.namespace || workload.namespace}.svc.cluster.local`)
    }
    return entries
  })
  const unavailable = query.isError ? '地址读取失败' : query.isLoading ? '读取中' : undefined
  if (!runtimeEnabled) return null
  return (
    <Space orientation="vertical" size={8} style={{ width: '100%' }}>
      <dl className="soha-service-addresses" aria-label="服务访问地址">
        <AddressField
          label="集群内 · Service"
          values={serviceAddresses}
          empty={
            unavailable ||
            (!relations ? '未返回关联关系' : services.length ? '未返回 ClusterIP' : '未关联')
          }
          note={`ClusterIP / DNS · ${[...new Set(services.flatMap((service) => service.ports ?? []))].join(' · ') || '集群内'}`}
          retry={query.isError ? () => void query.refetch() : undefined}
        />
      <AddressField
        label="Ingress 入口"
        values={ingresses.flatMap((ingress) => [
          ...(ingress.hosts ?? []),
          ...(ingress.address ? ingress.address.split(',').map((value) => value.trim()) : []),
        ])}
        empty={
          unavailable ||
          (!relations ? '未返回关联关系' : ingresses.length ? '未分配地址' : '未关联')
        }
        note="域名 / 控制器地址"
      />
      <AddressField
        label="Gateway 入口"
        values={
          readableRouteQueries.length > 0 && canReadGateways
            ? gatewayQueries.flatMap((gateway) => gateway.data?.addresses ?? [])
            : []
        }
        empty={
          unavailable ||
          (!relations
            ? '未返回关联关系'
            : !routes.length
              ? '未关联'
              : !readableRouteQueries.length || !canReadGateways
                ? '无查看权限'
                : gatewayError
                  ? '地址读取失败'
                  : gatewayLoading
                    ? '读取中'
                    : !parents.length
                      ? hasDeniedRoutes
                        ? '部分路由无查看权限'
                        : '未绑定 Gateway'
                      : '未分配地址')
        }
        note={hasDeniedRoutes ? '部分路由无查看权限' : undefined}
        retry={
          gatewayError && readableRouteQueries.length > 0 && canReadGateways
            ? () => {
                readableRouteQueries.forEach((route) => void route.refetch())
                gatewayQueries.forEach((gateway) => void gateway.refetch())
              }
            : undefined
        }
      />
      </dl>
      {envRefContext ? (
        <CrossEnvEndpointHints
          sourceEnvKey={envRefContext.sourceEnvKey}
          serviceKey={envRefContext.serviceKey}
          hasExposedEndpoints={
            serviceAddresses.length > 0 || ingresses.length > 0 || routes.length > 0
          }
          multiEndpoint={
            services.length > 1 ||
            ingresses.length > 1 ||
            routes.length > 1 ||
            parents.length > 1
          }
        />
      ) : null}
    </Space>
  )
}
