import type { FinOpsKind, FinOpsTarget } from './kinds'

export const workloadFinOpsKeys = {
  all: ['workload-finops'] as const,
  detail: (
    kind: FinOpsKind,
    target: FinOpsTarget,
    permissionEpoch: number,
    enabled: boolean,
  ) => [...workloadFinOpsKeys.all, kind, target, permissionEpoch, enabled] as const,
}
