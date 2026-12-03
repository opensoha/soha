import type { components } from '@opensoha/contracts/gen/ts/sohaapi'
import { queryOptions } from '@tanstack/react-query'
import { api } from '@/services/api-client'
import { buildClusterScopedPath } from '../platform-scope-query'
import type { FinOpsKind, FinOpsTarget } from './kinds'
import { workloadFinOpsKeys } from './keys'

export const workloadFinOpsQueries = {
  detail: (kind: FinOpsKind, target: FinOpsTarget, permissionEpoch: number, enabled: boolean) =>
    queryOptions({
      queryKey: workloadFinOpsKeys.detail(kind, target, permissionEpoch, enabled),
      queryFn: async ({ signal }) => {
        const path = buildClusterScopedPath(
          encodeURIComponent(target.clusterId),
          `workloads/${kind}/${encodeURIComponent(target.name)}/finops`,
          target.namespace,
        )
        const { data } = await api.get<components['schemas']['KubernetesWorkloadFinOpsEnvelope']>(
          path,
          { signal },
        )
        if (
          data.kind !== kind ||
          data.name !== target.name ||
          data.namespace !== target.namespace
        ) {
          throw new Error('FinOps result does not match the requested resource')
        }
        return data
      },
      enabled,
      retry: false,
      gcTime: 0,
      staleTime: 0,
      refetchOnWindowFocus: true,
    }),
}
