import type {
  SpaceMapAssistantVisitEnvelope,
  SpaceMapAvatarGenerateEnvelope,
  SpaceMapAvatarGenerateInput,
  SpaceMapFloorEnvelope,
  SpaceMapFloorInput,
  SpaceMapFloorListEnvelope,
  SpaceMapPersonListEnvelope,
  SpaceMapResourceKind,
  SpaceMapResourceLocationEnvelope,
  SpaceMapSeatMapImportEnvelope,
  SpaceMapSeatMapImportInput,
  SpaceMapSeatShowcaseEnvelope,
  operations,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { api } from '@/services/api-client'
import type { ApiResponse } from '@/types'

export type AssistantVisitQuery = NonNullable<operations['listSpaceMapAssistantVisits']['parameters']['query']>

async function unwrap<T>(request: Promise<ApiResponse<T>>): Promise<T> {
  return (await request).data
}

function encoded(value: string) {
  return encodeURIComponent(value)
}

export const spaceMapApi = {
  listFloors: () =>
    unwrap(api.get<ApiResponse<SpaceMapFloorListEnvelope>>('/space-map/floors')),
  floor: (floorId: string) =>
    unwrap(api.get<ApiResponse<SpaceMapFloorEnvelope>>(`/space-map/floors/${encoded(floorId)}`)),
  saveFloor: (floorId: string, input: SpaceMapFloorInput) =>
    unwrap(
      api.put<ApiResponse<SpaceMapFloorEnvelope>>(
        `/space-map/floors/${encoded(floorId)}`,
        input,
      ),
    ),
  importSeatMap: (input: SpaceMapSeatMapImportInput) =>
    unwrap(
      api.post<ApiResponse<SpaceMapSeatMapImportEnvelope>>(
        '/space-map/floors/import-seat-map',
        input,
      ),
    ),
  generateAvatar: (input: SpaceMapAvatarGenerateInput) =>
    unwrap(
      api.post<ApiResponse<SpaceMapAvatarGenerateEnvelope>>(
        '/space-map/avatar/generate',
        input,
      ),
    ),
  showcase: (floorId: string, seatId: string) =>
    unwrap(
      api.get<ApiResponse<SpaceMapSeatShowcaseEnvelope>>(
        `/space-map/floors/${encoded(floorId)}/seats/${encoded(seatId)}/showcase`,
      ),
    ),
  searchPeople: (query: string) => {
    const term = query.trim()
    return unwrap(
      api.get<ApiResponse<SpaceMapPersonListEnvelope>>(
        `/space-map/people${term ? `?query=${encoded(term)}` : ''}`,
      ),
    )
  },
  assistantVisits: (input: AssistantVisitQuery, signal: AbortSignal) => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(input)) {
      if (value !== undefined && value !== '') params.set(key, String(value))
    }
    return unwrap(api.get<SpaceMapAssistantVisitEnvelope>(`/space-map/assistant-visits?${params}`, { signal }))
  },
  recordActivity: () => api.postVoid('/space-map/activity'),
  locateResource: (resourceKind: SpaceMapResourceKind, resourceId: string) =>
    unwrap(
      api.get<ApiResponse<SpaceMapResourceLocationEnvelope>>(
        `/space-map/resources/${resourceKind}/${encoded(resourceId)}`,
      ),
    ),
}
