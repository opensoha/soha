export const K8S_ROUTE_ALIASES: Record<string, readonly string[]> = {
  '/workloads/pods': ['po', 'pod', 'pods'],
  '/workloads/deployments': ['deploy', 'dep', 'deployment', 'deployments'],
  '/workloads/statefulsets': ['sts', 'statefulset', 'statefulsets'],
  '/workloads/daemonsets': ['ds', 'daemonset', 'daemonsets'],
  '/workloads/jobs': ['job', 'jobs'],
  '/workloads/cronjobs': ['cj', 'cronjob', 'cronjobs'],
  '/workloads/replicasets': ['rs', 'replicaset', 'replicasets'],
  '/workloads/replicationcontrollers': ['rc', 'replicationcontroller', 'replicationcontrollers'],
  '/workloads/overview': ['wl', 'workload', 'workloads'],
  '/configuration/configmaps': ['cm', 'configmap', 'configmaps'],
  '/configuration/secrets': ['sec', 'secret', 'secrets'],
  '/configuration/resourcequotas': ['quota', 'rq', 'resourcequota'],
  '/configuration/limitranges': ['limits', 'lr', 'limitrange'],
  '/configuration/hpas': ['hpa', 'horizontalpodautoscaler'],
  '/configuration/poddisruptionbudgets': ['pdb', 'poddisruptionbudget'],
  '/configuration/priorityclasses': ['pc', 'priorityclass'],
  '/configuration/runtimeclasses': ['runtimeclass'],
  '/configuration/leases': ['lease', 'leases'],
  '/configuration/mutatingwebhookconfigurations': ['mwc', 'mutatingwebhook'],
  '/configuration/validatingwebhookconfigurations': ['vwc', 'validatingwebhook'],
  '/network/services': ['svc', 'service', 'services'],
  '/network/ingresses': ['ing', 'ingress', 'ingresses'],
  '/network/ingressclasses': ['ic', 'ingressclass'],
  '/network/endpointslices': ['eps', 'endpointslice'],
  '/network/networkpolicies': ['netpol', 'np', 'networkpolicy'],
  '/network/gateway-api/gateways': ['gtw', 'gw', 'gateway'],
  '/network/gateway-api/gatewayclasses': ['gc', 'gatewayclass'],
  '/network/gateway-api/httproutes': ['httproute', 'hr'],
  '/network/gateway-api/grpcroutes': ['grpcroute'],
  '/network/port-forward': ['pf', 'portforward'],
  '/storage/persistentvolumeclaims': ['pvc', 'persistentvolumeclaim'],
  '/storage/persistentvolumes': ['pv', 'persistentvolume'],
  '/storage/storageclasses': ['sc', 'storageclass'],
  '/cluster-resources/namespaces': ['ns', 'namespace', 'namespaces'],
  '/cluster-resources/nodes': ['no', 'node', 'nodes'],
  '/platform-access-control/serviceaccounts': ['sa', 'serviceaccount'],
  '/platform-access-control/roles': ['role', 'roles'],
  '/platform-access-control/rolebindings': ['rb', 'rolebinding'],
  '/platform-access-control/clusterroles': ['cr', 'clusterrole'],
  '/platform-access-control/clusterrolebindings': ['crb', 'clusterrolebinding'],
  '/extensions': ['crd', 'crds', 'customresourcedefinition'],
  '/helm/releases': ['helm', 'rel', 'release'],
  '/helm/charts': ['chart', 'charts'],
  '/clusters': ['ctx', 'cluster', 'clusters'],
  '/manifests': ['yaml', 'manifest', 'manifests'],
}

export function normalizeCommandQuery(raw: string): string {
  const trimmed = raw.trim().toLowerCase()
  return trimmed.startsWith(':') ? trimmed.slice(1).trim() : trimmed
}

export function getK8sRouteAliases(path: string): readonly string[] {
  const cleanPath = path.split('?')[0] ?? path
  return K8S_ROUTE_ALIASES[cleanPath] ?? []
}

export function getK8sPrimaryAlias(path: string): string | undefined {
  return getK8sRouteAliases(path)[0]
}

export function scoreCommandMatch(
  candidate: {
    label: string
    group?: string
    meta?: string
    aliases?: readonly string[]
  },
  rawQuery: string,
): number {
  const q = normalizeCommandQuery(rawQuery)
  if (!q) return 0

  const aliases = candidate.aliases ?? []
  if (aliases.some((alias) => alias.toLowerCase() === q)) return 0
  if (aliases.some((alias) => alias.toLowerCase().startsWith(q))) return 1

  const label = candidate.label.toLowerCase()
  const leafLabel = label.split('/').pop()?.trim() ?? label
  if (label === q || leafLabel === q || label.startsWith(q) || leafLabel.startsWith(q)) {
    return 2
  }

  if (
    label.includes(q) ||
    aliases.some((alias) => alias.toLowerCase().includes(q)) ||
    (candidate.meta && candidate.meta.toLowerCase().includes(q)) ||
    (candidate.group && candidate.group.toLowerCase().includes(q))
  ) {
    return 3
  }

  return -1
}

export function matchesK8sFilter(label: string, path: string, rawQuery: string): boolean {
  if (!normalizeCommandQuery(rawQuery)) return true
  return (
    scoreCommandMatch(
      {
        label,
        meta: path,
        aliases: getK8sRouteAliases(path),
      },
      rawQuery,
    ) >= 0
  )
}
