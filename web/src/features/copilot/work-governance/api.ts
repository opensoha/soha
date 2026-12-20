import { api } from '@/services/api-client'
import type { ApiResponse } from '@/types'
import type {
  WorkAdminOverview,
  WorkAdminSeatsOverview,
  WorkAdminSessionDetail,
  WorkAdminSessionSummary,
  WorkCatalogAsset,
  WorkExtractionRecord,
  WorkInvite,
  WorkInviteCreateRequest,
  WorkSeat,
  WorkSeatGrantRequest,
  WorkSeatSettings,
  WorkSeatSettingsUpdateRequest,
  WorkSessionExtractSkillRequest,
  WorkSessionPromoteDatasetRequest,
  WorkSessionTagsUpdateRequest,
} from '@opensoha/contracts/gen/ts/sohaapi'

async function unwrap<T>(request: Promise<ApiResponse<T>>): Promise<T> {
  return (await request).data
}

export interface WorkSessionFilters {
  search?: string
  tag?: string
  dlpStatus?: string
  limit?: number
}

export const workGovernanceKeys = {
  all: ['copilot', 'work-governance'] as const,
  overview: () => ['copilot', 'work-governance', 'overview'] as const,
  sessions: (filters: WorkSessionFilters) =>
    ['copilot', 'work-governance', 'sessions', filters] as const,
  sessionDetail: (sessionId: string) =>
    ['copilot', 'work-governance', 'session', sessionId] as const,
  catalog: (kind?: string) =>
    ['copilot', 'work-governance', 'catalog', kind ?? 'all'] as const,
  seats: () => ['copilot', 'work-governance', 'seats'] as const,
  invites: () => ['copilot', 'work-governance', 'invites'] as const,
}

export const workGovernanceApi = {
  overview: () => unwrap(api.get<ApiResponse<WorkAdminOverview>>('/work/admin/overview')),
  sessions: (filters: WorkSessionFilters) => {
    const params = new URLSearchParams()
    if (filters.search?.trim()) params.set('search', filters.search.trim())
    if (filters.tag?.trim()) params.set('tag', filters.tag.trim())
    if (filters.dlpStatus?.trim()) params.set('dlpStatus', filters.dlpStatus.trim())
    if (filters.limit) params.set('limit', String(filters.limit))
    const query = params.toString()
    return unwrap(
      api.get<ApiResponse<WorkAdminSessionSummary[]>>(
        query ? `/work/admin/sessions?${query}` : '/work/admin/sessions',
      ),
    )
  },
  sessionDetail: (sessionId: string) =>
    unwrap(
      api.get<ApiResponse<WorkAdminSessionDetail>>(
        `/work/admin/sessions/${encodeURIComponent(sessionId)}`,
      ),
    ),
  updateTags: (sessionId: string, body: WorkSessionTagsUpdateRequest) =>
    unwrap(
      api.post<ApiResponse<WorkAdminSessionSummary>>(
        `/work/admin/sessions/${encodeURIComponent(sessionId)}/tags`,
        body,
      ),
    ),
  extractSkill: (sessionId: string, body: WorkSessionExtractSkillRequest) =>
    unwrap(
      api.post<ApiResponse<WorkExtractionRecord>>(
        `/work/admin/sessions/${encodeURIComponent(sessionId)}/extract-skill`,
        body,
      ),
    ),
  promoteDataset: (sessionId: string, body: WorkSessionPromoteDatasetRequest) =>
    unwrap(
      api.post<ApiResponse<WorkExtractionRecord>>(
        `/work/admin/sessions/${encodeURIComponent(sessionId)}/promote-dataset`,
        body,
      ),
    ),
  catalogAssets: (kind?: string) => {
    const query = kind?.trim() ? `?kind=${encodeURIComponent(kind.trim())}` : ''
    return unwrap(api.get<ApiResponse<WorkCatalogAsset[]>>(`/work/catalog/assets${query}`))
  },
  seatsOverview: () =>
    unwrap(api.get<ApiResponse<WorkAdminSeatsOverview>>('/work/admin/seats')),
  upsertSeat: (body: WorkSeatGrantRequest) =>
    unwrap(api.post<ApiResponse<WorkSeat>>('/work/admin/seats', body)),
  revokeSeat: (userId: string) =>
    unwrap(api.delete<ApiResponse<WorkSeat>>(`/work/admin/seats/${encodeURIComponent(userId)}`)),
  updateSeatSettings: (body: WorkSeatSettingsUpdateRequest) =>
    unwrap(api.patch<ApiResponse<WorkSeatSettings>>('/work/admin/seats/settings', body)),
  invites: () => unwrap(api.get<ApiResponse<WorkInvite[]>>('/work/admin/invites')),
  createInvite: (body: WorkInviteCreateRequest) =>
    unwrap(api.post<ApiResponse<WorkInvite>>('/work/admin/invites', body)),
  revokeInvite: (inviteId: string) =>
    unwrap(
      api.post<ApiResponse<WorkInvite>>(
        `/work/admin/invites/${encodeURIComponent(inviteId)}/revoke`,
        {},
      ),
    ),
}
