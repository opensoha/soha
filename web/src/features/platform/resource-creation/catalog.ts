export interface ResourceCreateTarget {
  readonly kind: string
  readonly apiVersion: string
  readonly resourceGroup: string
  readonly scopeMode: 'namespace' | 'cluster'
  readonly path: string
  readonly resourceKey: string
  readonly permissionKey: string
}

type ListCreateTarget = Pick<ResourceCreateTarget, 'kind' | 'apiVersion'> & {
  resource: string
  permission: string
  scopeMode?: ResourceCreateTarget['scopeMode']
}

function listTargets(
  resourceGroup: string,
  listPath: string,
  definitions: readonly ListCreateTarget[],
): ResourceCreateTarget[] {
  return definitions.map(({ resource, permission, scopeMode = 'namespace', ...identity }) => ({
    ...identity,
    resourceGroup,
    scopeMode,
    path: `${listPath}/${resource}`,
    resourceKey: `${resourceGroup}:${resource}`,
    permissionKey: `platform.${permission}.create`,
  }))
}

export const createTargets: readonly ResourceCreateTarget[] = [
  ...listTargets('workloads', '/workloads', [
    { resource: 'pods', kind: 'Pod', apiVersion: 'v1', permission: 'pods' },
    {
      resource: 'deployments',
      kind: 'Deployment',
      apiVersion: 'apps/v1',
      permission: 'deployment',
    },
    {
      resource: 'statefulsets',
      kind: 'StatefulSet',
      apiVersion: 'apps/v1',
      permission: 'workloads.stateful-sets',
    },
    {
      resource: 'daemonsets',
      kind: 'DaemonSet',
      apiVersion: 'apps/v1',
      permission: 'workloads.daemon-sets',
    },
    { resource: 'jobs', kind: 'Job', apiVersion: 'batch/v1', permission: 'workloads.jobs' },
    {
      resource: 'cronjobs',
      kind: 'CronJob',
      apiVersion: 'batch/v1',
      permission: 'workloads.cron-jobs',
    },
  ]),
  ...listTargets('configuration', '/configuration', [
    {
      resource: 'configmaps',
      kind: 'ConfigMap',
      apiVersion: 'v1',
      permission: 'configuration.config-maps',
    },
    { resource: 'secrets', kind: 'Secret', apiVersion: 'v1', permission: 'configuration.secrets' },
    {
      resource: 'resourcequotas',
      kind: 'ResourceQuota',
      apiVersion: 'v1',
      permission: 'configuration.resource-quotas',
    },
    {
      resource: 'limitranges',
      kind: 'LimitRange',
      apiVersion: 'v1',
      permission: 'configuration.limit-ranges',
    },
    {
      resource: 'hpas',
      kind: 'HorizontalPodAutoscaler',
      apiVersion: 'autoscaling/v2',
      permission: 'configuration.horizontal-pod-autoscalers',
    },
    {
      resource: 'poddisruptionbudgets',
      kind: 'PodDisruptionBudget',
      apiVersion: 'policy/v1',
      permission: 'configuration.pod-disruption-budgets',
    },
    {
      resource: 'priorityclasses',
      kind: 'PriorityClass',
      apiVersion: 'scheduling.k8s.io/v1',
      permission: 'configuration.priority-classes',
      scopeMode: 'cluster',
    },
    {
      resource: 'runtimeclasses',
      kind: 'RuntimeClass',
      apiVersion: 'node.k8s.io/v1',
      permission: 'configuration.runtime-classes',
      scopeMode: 'cluster',
    },
    {
      resource: 'leases',
      kind: 'Lease',
      apiVersion: 'coordination.k8s.io/v1',
      permission: 'configuration.leases',
    },
    {
      resource: 'mutatingwebhookconfigurations',
      kind: 'MutatingWebhookConfiguration',
      apiVersion: 'admissionregistration.k8s.io/v1',
      permission: 'configuration.mutating-webhook-configurations',
      scopeMode: 'cluster',
    },
    {
      resource: 'validatingwebhookconfigurations',
      kind: 'ValidatingWebhookConfiguration',
      apiVersion: 'admissionregistration.k8s.io/v1',
      permission: 'configuration.validating-webhook-configurations',
      scopeMode: 'cluster',
    },
  ]),
  ...listTargets('network', '/network', [
    { resource: 'services', kind: 'Service', apiVersion: 'v1', permission: 'network.services' },
    {
      resource: 'ingresses',
      kind: 'Ingress',
      apiVersion: 'networking.k8s.io/v1',
      permission: 'network.ingresses',
    },
  ]),
  ...listTargets('network', '/network/gateway-api', [
    {
      resource: 'gatewayclasses',
      kind: 'GatewayClass',
      apiVersion: 'gateway.networking.k8s.io/v1',
      permission: 'network.gateway-classes',
      scopeMode: 'cluster',
    },
    {
      resource: 'gateways',
      kind: 'Gateway',
      apiVersion: 'gateway.networking.k8s.io/v1',
      permission: 'network.gateways',
    },
    {
      resource: 'httproutes',
      kind: 'HTTPRoute',
      apiVersion: 'gateway.networking.k8s.io/v1',
      permission: 'network.http-routes',
    },
    {
      resource: 'grpcroutes',
      kind: 'GRPCRoute',
      apiVersion: 'gateway.networking.k8s.io/v1',
      permission: 'network.grpc-routes',
    },
  ]),
  ...listTargets('storage', '/storage', [
    {
      resource: 'persistentvolumeclaims',
      kind: 'PersistentVolumeClaim',
      apiVersion: 'v1',
      permission: 'storage.persistent-volume-claims',
    },
    {
      resource: 'persistentvolumes',
      kind: 'PersistentVolume',
      apiVersion: 'v1',
      permission: 'storage.persistent-volumes',
      scopeMode: 'cluster',
    },
    {
      resource: 'storageclasses',
      kind: 'StorageClass',
      apiVersion: 'storage.k8s.io/v1',
      permission: 'storage.storage-classes',
      scopeMode: 'cluster',
    },
  ]),
  ...listTargets('access-control', '/platform-access-control', [
    {
      resource: 'serviceaccounts',
      kind: 'ServiceAccount',
      apiVersion: 'v1',
      permission: 'access-control.service-accounts',
    },
    {
      resource: 'roles',
      kind: 'Role',
      apiVersion: 'rbac.authorization.k8s.io/v1',
      permission: 'access-control.roles',
    },
    {
      resource: 'rolebindings',
      kind: 'RoleBinding',
      apiVersion: 'rbac.authorization.k8s.io/v1',
      permission: 'access-control.role-bindings',
    },
    {
      resource: 'clusterroles',
      kind: 'ClusterRole',
      apiVersion: 'rbac.authorization.k8s.io/v1',
      permission: 'access-control.cluster-roles',
      scopeMode: 'cluster',
    },
    {
      resource: 'clusterrolebindings',
      kind: 'ClusterRoleBinding',
      apiVersion: 'rbac.authorization.k8s.io/v1',
      permission: 'access-control.cluster-role-bindings',
      scopeMode: 'cluster',
    },
  ]),
  {
    kind: 'Namespace',
    apiVersion: 'v1',
    resourceGroup: 'inventory',
    scopeMode: 'cluster',
    path: '/cluster-resources/namespaces',
    resourceKey: 'namespaces',
    permissionKey: 'platform.namespaces.create',
  },
]

export function resolveCreateTarget(pathname: string) {
  const normalized = pathname.replace(/\/+$/, '').toLowerCase()
  return createTargets.find((target) => target.path === normalized)
}
