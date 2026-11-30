import { queryOptions } from '@tanstack/react-query'
import { providerPortalApi } from './api'
import { providerPortalKeys } from './keys'
import type { PortalInboxParams } from './shared/types'

export const providerPortalQueries = {
  inbox: (params: PortalInboxParams = {}, enabled = true) => {
    const queryKey = providerPortalKeys.inbox(params)
    return queryOptions({
      queryKey,
      queryFn: () => providerPortalApi.listPortalInbox(queryKey[2]),
      enabled,
    })
  },
  inboxSummary: (enabled = true) =>
    queryOptions({
      queryKey: providerPortalKeys.inbox({ limit: 1 }),
      queryFn: () => providerPortalApi.listPortalInbox({ view: 'actionable', limit: 1 }),
      enabled,
      retry: false,
      staleTime: 30_000,
      refetchInterval: (query) =>
        query.state.status === 'success' && query.state.data?.counts ? 60_000 : false,
    }),
  bootstrap: (enabled = true) =>
    queryOptions({
      queryKey: providerPortalKeys.bootstrap(),
      queryFn: providerPortalApi.bootstrap,
      enabled,
    }),
  applications: (enabled = true) =>
    queryOptions({
      queryKey: providerPortalKeys.applications(),
      queryFn: providerPortalApi.applications,
      enabled,
    }),
  application: (applicationId: string, enabled = true) => {
    const normalizedId = applicationId.trim()
    return queryOptions({
      queryKey: providerPortalKeys.application(normalizedId),
      queryFn: () => providerPortalApi.application(normalizedId),
      enabled: enabled && Boolean(normalizedId),
    })
  },
  recent: (limit = 10, enabled = true) =>
    queryOptions({
      queryKey: providerPortalKeys.recent(limit),
      queryFn: () => providerPortalApi.recent(limit),
      enabled,
    }),
  security: (enabled = true) =>
    queryOptions({
      queryKey: providerPortalKeys.security(),
      queryFn: providerPortalApi.security,
      enabled,
    }),
  mfaCredentials: (enabled = true) =>
    queryOptions({
      queryKey: providerPortalKeys.mfaCredentials(),
      queryFn: providerPortalApi.mfaCredentials,
      enabled,
    }),
}
