import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import type {
  WorkInviteCreateRequest,
  WorkSeatGrantRequest,
  WorkSeatSettingsUpdateRequest,
  WorkSessionExtractSkillRequest,
  WorkSessionPromoteDatasetRequest,
  WorkSessionTagsUpdateRequest,
} from '@opensoha/contracts/gen/ts/sohaapi'
import {
  workGovernanceApi,
  workGovernanceKeys,
  type WorkSessionFilters,
} from './api'

export const workGovernanceQueries = {
  overview: () =>
    queryOptions({
      queryKey: workGovernanceKeys.overview(),
      queryFn: workGovernanceApi.overview,
    }),
  sessions: (filters: WorkSessionFilters) =>
    queryOptions({
      queryKey: workGovernanceKeys.sessions(filters),
      queryFn: () => workGovernanceApi.sessions(filters),
    }),
  sessionDetail: (sessionId?: string) =>
    queryOptions({
      queryKey: workGovernanceKeys.sessionDetail(sessionId ?? ''),
      queryFn: () => workGovernanceApi.sessionDetail(sessionId!),
      enabled: Boolean(sessionId),
    }),
  catalog: (kind?: string) =>
    queryOptions({
      queryKey: workGovernanceKeys.catalog(kind),
      queryFn: () => workGovernanceApi.catalogAssets(kind),
    }),
  seats: () =>
    queryOptions({
      queryKey: workGovernanceKeys.seats(),
      queryFn: workGovernanceApi.seatsOverview,
    }),
  invites: () =>
    queryOptions({
      queryKey: workGovernanceKeys.invites(),
      queryFn: workGovernanceApi.invites,
    }),
}

export function useUpdateWorkSessionTags() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ sessionId, body }: { sessionId: string; body: WorkSessionTagsUpdateRequest }) =>
      workGovernanceApi.updateTags(sessionId, body),
    onSuccess: (_data, variables) => {
      void queryClient.invalidateQueries({ queryKey: workGovernanceKeys.all })
      void queryClient.invalidateQueries({
        queryKey: workGovernanceKeys.sessionDetail(variables.sessionId),
      })
    },
  })
}

export function useExtractWorkSkill() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ sessionId, body }: { sessionId: string; body: WorkSessionExtractSkillRequest }) =>
      workGovernanceApi.extractSkill(sessionId, body),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: workGovernanceKeys.all })
    },
  })
}

export function usePromoteWorkDataset() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({
      sessionId,
      body,
    }: {
      sessionId: string
      body: WorkSessionPromoteDatasetRequest
    }) => workGovernanceApi.promoteDataset(sessionId, body),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: workGovernanceKeys.all })
    },
  })
}

export function useUpsertWorkSeat() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (body: WorkSeatGrantRequest) => workGovernanceApi.upsertSeat(body),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: workGovernanceKeys.seats() })
    },
  })
}

export function useRevokeWorkSeat() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (userId: string) => workGovernanceApi.revokeSeat(userId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: workGovernanceKeys.seats() })
    },
  })
}

export function useUpdateWorkSeatSettings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (body: WorkSeatSettingsUpdateRequest) => workGovernanceApi.updateSeatSettings(body),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: workGovernanceKeys.seats() })
    },
  })
}

export function useCreateWorkInvite() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (body: WorkInviteCreateRequest) => workGovernanceApi.createInvite(body),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: workGovernanceKeys.invites() })
    },
  })
}

export function useRevokeWorkInvite() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (inviteId: string) => workGovernanceApi.revokeInvite(inviteId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: workGovernanceKeys.invites() })
    },
  })
}
