import type { WorkloadKind } from '../workloads/shared/types'

export type ComparisonKind = WorkloadKind | 'configmaps'

export const comparisonKinds: Record<
  ComparisonKind,
  { kind: string; apiVersion: string; permission: string }
> = {
  deployments: {
    kind: 'Deployment',
    apiVersion: 'apps/v1',
    permission: 'platform.deployment.view',
  },
  pods: { kind: 'Pod', apiVersion: 'v1', permission: 'platform.pods.view' },
  replicasets: {
    kind: 'ReplicaSet',
    apiVersion: 'apps/v1',
    permission: 'platform.workloads.replica-sets.view',
  },
  replicationcontrollers: {
    kind: 'ReplicationController',
    apiVersion: 'v1',
    permission: 'platform.workloads.replication-controllers.view',
  },
  statefulsets: {
    kind: 'StatefulSet',
    apiVersion: 'apps/v1',
    permission: 'platform.workloads.stateful-sets.view',
  },
  daemonsets: {
    kind: 'DaemonSet',
    apiVersion: 'apps/v1',
    permission: 'platform.workloads.daemon-sets.view',
  },
  jobs: { kind: 'Job', apiVersion: 'batch/v1', permission: 'platform.workloads.jobs.view' },
  cronjobs: {
    kind: 'CronJob',
    apiVersion: 'batch/v1',
    permission: 'platform.workloads.cron-jobs.view',
  },
  configmaps: {
    kind: 'ConfigMap',
    apiVersion: 'v1',
    permission: 'platform.configuration.config-maps.view',
  },
}

export function isComparisonKind(value: string | null | undefined): value is ComparisonKind {
  return Boolean(value && Object.hasOwn(comparisonKinds, value))
}

export const comparisonViewPermissions = Object.values(comparisonKinds).map(
  (item) => item.permission,
)

export function comparisonKindFromName(kind: string) {
  return (Object.keys(comparisonKinds) as ComparisonKind[]).find(
    (id) => comparisonKinds[id].kind === kind,
  )
}

export interface ComparisonTarget {
  clusterId?: string | null
  namespace?: string | null
  name: string
}

export function buildResourceComparisonPath(kind: ComparisonKind, target?: ComparisonTarget) {
  const params = new URLSearchParams({ kind })
  if (target?.clusterId) params.set('clusterId', target.clusterId)
  if (target?.namespace) params.set('namespace', target.namespace)
  if (target?.name) params.set('name', target.name)
  return `/resource-comparison?${params.toString()}`
}
