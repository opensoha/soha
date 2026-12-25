import type { components } from '@opensoha/contracts/gen/ts/sohaapi'

export type FinOpsKind = components['schemas']['KubernetesWorkloadFinOpsKind']

export interface FinOpsTarget {
  clusterId: string
  namespace: string
  name: string
}
