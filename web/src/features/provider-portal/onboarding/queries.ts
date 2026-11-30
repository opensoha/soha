import { queryOptions } from '@tanstack/react-query'
import { portalOnboardingApi } from './api'
import { portalOnboardingKeys } from './keys'

export const portalOnboardingQueries = {
  checklist: (enabled = true) =>
    queryOptions({
      queryKey: portalOnboardingKeys.detail(),
      queryFn: portalOnboardingApi.checklist,
      enabled,
      staleTime: 30_000,
    }),
}
