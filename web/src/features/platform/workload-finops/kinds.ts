import type { components } from '@opensoha/contracts/gen/ts/sohaapi'

export type FinOpsKind = components['schemas']['KubernetesWorkloadFinOpsKind']

export function isFinOpsKind(kind: string): kind is FinOpsKind {
  return kind === 'deployments' || kind === 'statefulsets' || kind === 'daemonsets'
}

export interface FinOpsTarget {
  clusterId: string
  namespace: string
  name: string
}
