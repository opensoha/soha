import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import type {
  ComputeDomain,
  ComputeProviderDomain,
  ComputeResourceKind,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { computeApi, type ComputeProviderInstanceFilters } from './api'
import { computeKeys } from './keys'

export const computeQueries = {
  overview: (enabled = true) =>
    queryOptions({
      queryKey: computeKeys.overview(),
      queryFn: computeApi.overview,
      enabled,
      staleTime: 15_000,
      refetchInterval: (query) => (query.state.status === 'error' ? false : 15_000),
    }),
  providerInstances: (filters: ComputeProviderInstanceFilters = {}, enabled = true) =>
    queryOptions({
      queryKey: computeKeys.providerInstances(filters),
      queryFn: () => computeApi.providerInstances(filters),
      enabled,
      staleTime: 15_000,
      refetchInterval: (query) => (query.state.status === 'error' ? false : 30_000),
    }),
  providerInstance: (
    domain: ComputeProviderDomain,
    providerKey: string,
    instanceRef: string,
    enabled = true,
  ) =>
    queryOptions({
      queryKey: computeKeys.providerInstance(domain, providerKey, instanceRef),
      queryFn: () => computeApi.providerInstance(domain, providerKey, instanceRef),
      select: (response) => response.data,
      enabled: enabled && Boolean(providerKey.trim()) && Boolean(instanceRef.trim()),
    }),
  resourceRelations: (
    domain: ComputeDomain,
    kind: ComputeResourceKind,
    id: string,
    enabled = true,
  ) =>
    infiniteQueryOptions({
      queryKey: computeKeys.resourceRelations(domain, kind, id),
      queryFn: ({ pageParam }) =>
        computeApi.resourceRelations(domain, kind, id, { cursor: pageParam }),
      initialPageParam: undefined as string | undefined,
      getNextPageParam: (response) => response.data.nextCursor || undefined,
      select: ({ pages }) => ({
        ...pages[0].data,
        relations: pages.flatMap((page) => page.data.relations),
        nextCursor: pages[pages.length - 1].data.nextCursor,
      }),
      enabled: enabled && Boolean(id.trim()),
    }),
}
