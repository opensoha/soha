import { queryOptions } from '@tanstack/react-query'
import type { ScopeKey } from '@/types'
import { queryAccessDenied } from '@/utils/query-feedback'
import { getConfigurationYAML } from '../configuration/shared/api'
import { listConfigMaps } from '../configuration/configmaps/api'
import { getWorkloadYAML, listWorkloads } from '../workloads/shared/api'
import { comparisonKinds, type ComparisonKind } from './kinds'
import { comparisonKeys } from './keys'
import { ComparisonManifestError, normalizeManifest } from './normalize'

export const comparisonQueries = {
  names: (kind: ComparisonKind, scope: ScopeKey, permissionEpoch: number, enabled: boolean) =>
    queryOptions({
      queryKey: comparisonKeys.names(kind, scope, permissionEpoch),
      queryFn: () =>
        kind === 'configmaps'
          ? listConfigMaps(scope)
          : listWorkloads<{ name: string }>(kind, scope),
      enabled: enabled && Boolean(scope.clusterId && scope.namespace),
      retry: false,
      gcTime: 0,
    }),
  manifest: (
    kind: ComparisonKind,
    scope: ScopeKey,
    name: string,
    readId: readonly [string, number, number, number],
    enabled: boolean,
  ) =>
    queryOptions<ReturnType<typeof normalizeManifest>>({
      queryKey: comparisonKeys.manifest(kind, scope, name, readId, enabled),
      enabled: enabled && Boolean(scope.clusterId && scope.namespace && name),
      gcTime: 0,
      staleTime: 0,
      retry: false,
      refetchOnWindowFocus: 'always' as const,
      refetchInterval: (query) => (query.state.status === 'success' ? 30_000 : false),
      queryFn: async ({ client, queryKey, signal }) => {
        try {
          const view =
            kind === 'configmaps'
              ? await getConfigurationYAML(kind, { scope, name }, { signal })
              : await getWorkloadYAML(kind, scope, name, { signal })
          signal.throwIfAborted()
          const expected = comparisonKinds[kind]
          const namespace = scope.namespace
          if (
            !namespace ||
            view.kind !== expected.kind ||
            view.name !== name ||
            view.namespace !== namespace
          ) {
            throw new ComparisonManifestError('wrongIdentity')
          }
          return normalizeManifest(view.content, { ...expected, namespace, name })
        } catch (error) {
          if (error instanceof Error && queryAccessDenied({ error })) {
            // A refetch error normally retains the last successful data in React Query.
            client
              .getQueryCache()
              .find({ queryKey })
              ?.setState({ data: undefined, dataUpdatedAt: 0 })
          }
          throw error
        }
      },
    }),
}
