import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import type { SpaceMapResourceKind } from '@opensoha/contracts/gen/ts/sohaapi'
import { ApiError } from '@/services/api-error'
import type { AssistantVisitQuery } from './api'
import { spaceMapApi } from './api'
import type { AssistantVisitOwner } from './keys'
import { spaceMapKeys } from './keys'

const activeFloor = (userId: string, enabled: boolean) => Boolean(userId) && enabled

export const spaceMapQueries = {
  assistantVisits: (
    owner: AssistantVisitOwner,
    input: Omit<AssistantVisitQuery, 'cursor'> & Required<Pick<AssistantVisitQuery, 'scope'>>,
  ) => {
    const filters = { ...input, visitorQuery: input.visitorQuery?.trim() || undefined }
    type PageParam = Pick<AssistantVisitQuery, 'from' | 'until' | 'cursor'>
    const firstPage: PageParam = {}
    return infiniteQueryOptions({
      queryKey: spaceMapKeys.assistantVisits(owner, filters),
      queryFn: async ({ signal, pageParam }) => {
        const page = await spaceMapApi.assistantVisits({ ...filters, ...pageParam }, signal)
        if (!page) throw new ApiError(502, 'Assistant visits response is unavailable.')
        const wrongOwner = page.viewerUserId !== owner.userId || page.scope !== filters.scope
        const unauthorizedOrganization = filters.scope === 'organization' && !page.canViewOrganization
        const expectedVisitor = filters.scope === 'self' ? owner.userId : filters.visitorUserId
        const unexpectedVisitor = expectedVisitor &&
          (page.directions.some((item) => item.visitorUserId !== expectedVisitor) ||
            page.records.some((item) => item.visitorUserId !== expectedVisitor))
        if (wrongOwner || unauthorizedOrganization || unexpectedVisitor)
          throw new ApiError(403, 'Assistant visits are unavailable for this scope.')
        if (pageParam.cursor && (page.from !== pageParam.from || page.until !== pageParam.until))
          throw new ApiError(502, 'Assistant visits returned a different paging window.')
        return page
      },
      initialPageParam: firstPage,
      getNextPageParam: (lastPage, [first]) => lastPage.nextCursor
        ? { cursor: lastPage.nextCursor, from: first.from, until: first.until }
        : undefined,
      enabled: Boolean(owner.userId),
      retry: false,
      gcTime: 0,
      refetchOnWindowFocus: true,
    })
  },
  floors: (userId: string, enabled = true) =>
    queryOptions({
      queryKey: spaceMapKeys.floors(userId),
      queryFn: spaceMapApi.listFloors,
      enabled: activeFloor(userId, enabled),
      staleTime: 15_000,
      refetchOnWindowFocus: true,
    }),
  floor: (userId: string, floorId: string, enabled = true) =>
    queryOptions({
      queryKey: spaceMapKeys.floor(userId, floorId),
      queryFn: () => spaceMapApi.floor(floorId),
      enabled: activeFloor(userId, enabled) && Boolean(floorId),
      refetchInterval: 30_000,
      refetchIntervalInBackground: false,
      refetchOnWindowFocus: true,
    }),
  floorForLookup: (userId: string, floorId: string, enabled: boolean) =>
    queryOptions({
      queryKey: spaceMapKeys.floor(userId, floorId),
      queryFn: () => spaceMapApi.floor(floorId),
      enabled: activeFloor(userId, enabled) && Boolean(floorId),
      staleTime: 20_000,
      refetchOnWindowFocus: false,
    }),
  showcase: (userId: string, floorId: string, seatId: string, enabled = true) =>
    queryOptions({
      queryKey: spaceMapKeys.showcase(userId, floorId, seatId),
      queryFn: () => spaceMapApi.showcase(floorId, seatId),
      enabled: activeFloor(userId, enabled) && Boolean(floorId) && Boolean(seatId),
      staleTime: 15_000,
      refetchInterval: 60_000,
      refetchIntervalInBackground: false,
      refetchOnWindowFocus: true,
    }),
  people: (userId: string, query: string, enabled = true) =>
    queryOptions({
      queryKey: spaceMapKeys.people(userId, query.trim()),
      queryFn: () => spaceMapApi.searchPeople(query),
      enabled: activeFloor(userId, enabled),
      staleTime: 30_000,
    }),
  resourceLocation: (
    userId: string,
    resourceKind: SpaceMapResourceKind,
    resourceId: string,
    enabled = true,
  ) =>
    queryOptions({
      queryKey: spaceMapKeys.resource(userId, resourceKind, resourceId),
      queryFn: () => spaceMapApi.locateResource(resourceKind, resourceId),
      enabled: activeFloor(userId, enabled) && Boolean(resourceId),
      retry: false,
      staleTime: 60_000,
    }),
}
