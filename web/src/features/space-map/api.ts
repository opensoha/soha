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

export type AssistantVisitQuery = NonNullable<operations['listSpaceMapAssistantVisits']['parameters']['query']>

function encoded(value: string) {
  return encodeURIComponent(value)
}

export const spaceMapApi = {
  listFloors: () =>
    api.get<SpaceMapFloorListEnvelope>('/space-map/floors'),
  floor: (floorId: string) =>
    api.get<SpaceMapFloorEnvelope>(`/space-map/floors/${encoded(floorId)}`),
  saveFloor: (floorId: string, input: SpaceMapFloorInput) =>
    api.put<SpaceMapFloorEnvelope>(
      `/space-map/floors/${encoded(floorId)}`,
      input,
    ),
  importSeatMap: (input: SpaceMapSeatMapImportInput) =>
    api.post<SpaceMapSeatMapImportEnvelope>(
      '/space-map/floors/import-seat-map',
      input,
    ),
  generateAvatar: (input: SpaceMapAvatarGenerateInput) =>
    api.post<SpaceMapAvatarGenerateEnvelope>(
      '/space-map/avatar/generate',
      input,
    ),
  showcase: (floorId: string, seatId: string) =>
    api.get<SpaceMapSeatShowcaseEnvelope>(
      `/space-map/floors/${encoded(floorId)}/seats/${encoded(seatId)}/showcase`,
    ),
  searchPeople: (query: string) => {
    const term = query.trim()
    return api.getEnvelope<SpaceMapPersonListEnvelope>(
      `/space-map/people${term ? `?query=${encoded(term)}` : ''}`,
    )
  },
  assistantVisits: async (input: AssistantVisitQuery, signal: AbortSignal) => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(input)) {
      if (value !== undefined && value !== '') params.set(key, String(value))
    }
    const envelope = await api.get<SpaceMapAssistantVisitEnvelope>(
      `/space-map/assistant-visits?${params}`,
      { signal },
    )
    return envelope.data
  },
  recordActivity: () => api.postVoid('/space-map/activity'),
  locateResource: (resourceKind: SpaceMapResourceKind, resourceId: string) =>
    api.get<SpaceMapResourceLocationEnvelope>(
      `/space-map/resources/${resourceKind}/${encoded(resourceId)}`,
    ),
}
