import type { PortalInboxParams } from './shared/types'

export const providerPortalKeys = {
  all: ['provider-portal'] as const,
  bootstrap: () => [...providerPortalKeys.all, 'bootstrap'] as const,
  applications: () => [...providerPortalKeys.all, 'applications'] as const,
  application: (applicationId: string) =>
    [...providerPortalKeys.applications(), 'detail', applicationId.trim()] as const,
  recent: (limit = 10) => [...providerPortalKeys.all, 'recent', { limit }] as const,
  security: () => [...providerPortalKeys.all, 'security'] as const,
  mfaCredentials: () => [...providerPortalKeys.all, 'mfa-credentials'] as const,
  inboxAll: () => [...providerPortalKeys.all, 'inbox'] as const,
  inbox: (params: PortalInboxParams = {}) =>
    [
      ...providerPortalKeys.inboxAll(),
      { ...params, view: params.view ?? 'actionable', query: params.query?.trim() || undefined },
    ] as const,
}
