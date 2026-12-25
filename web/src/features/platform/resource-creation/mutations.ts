import { mutationOptions, type QueryClient } from '@tanstack/react-query'
import { clusterResourceKeys } from '../cluster-resources/keys'
import { executeResourceCreate, preflightResourceCreate } from './api'
import { createTargets } from './catalog'
import { resourceCreationKeys } from './keys'
import type { ResourceCreateRequest, ResourceRef } from './types'

interface ResourceCreateVariables {
  readonly clusterId: string
  readonly request: ResourceCreateRequest
}

interface ResourceExecuteVariables extends ResourceCreateVariables {
  readonly idempotencyKey: string
}

const resourcePrefixes = new Map(
  createTargets.map(({ kind, resourceKey }) => [
    kind.toLowerCase(),
    kind === 'Namespace'
      ? clusterResourceKeys.namespaceLists()
      : ['platform', ...resourceKey.split(':'), 'list'],
  ]),
)

export async function invalidateCreatedResourceQueries(
  queryClient: QueryClient,
  refs: ResourceRef[],
) {
  const prefixes = new Map<string, readonly unknown[]>()
  refs.forEach((ref) => {
    const kind = ref.kind.toLowerCase()
    const prefix = resourcePrefixes.get(kind)
    if (prefix) prefixes.set(JSON.stringify(prefix), prefix)
    if (kind === 'namespace') {
      const namespaceOptions = resourceCreationKeys.namespaces(ref.clusterId)
      prefixes.set(JSON.stringify(namespaceOptions), namespaceOptions)
    }
  })
  await Promise.all(
    [...prefixes.values()].map((queryKey) => queryClient.invalidateQueries({ queryKey })),
  )
}

export const resourceCreationMutations = {
  preflight: () =>
    mutationOptions({
      mutationKey: [...resourceCreationKeys.preflights(), 'run'] as const,
      mutationFn: ({ clusterId, request }: ResourceCreateVariables) =>
        preflightResourceCreate(clusterId, request),
    }),
  execute: (queryClient: QueryClient) =>
    mutationOptions({
      mutationKey: resourceCreationKeys.execute(),
      mutationFn: ({ clusterId, request, idempotencyKey }: ResourceExecuteVariables) =>
        executeResourceCreate(clusterId, request, idempotencyKey),
      onSuccess: async (result) => {
        await invalidateCreatedResourceQueries(
          queryClient,
          result.items.flatMap((item) => (item.resourceRef ? [item.resourceRef] : [])),
        )
      },
    }),
}
