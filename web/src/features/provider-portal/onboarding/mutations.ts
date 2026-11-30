import { mutationOptions, type QueryClient } from '@tanstack/react-query'
import type { PortalOnboardingStateInput } from '@opensoha/contracts/gen/ts/sohaapi'
import { portalOnboardingApi } from './api'
import { portalOnboardingKeys } from './keys'

export const portalOnboardingMutations = {
  updateState: (queryClient: QueryClient) =>
    mutationOptions({
      mutationKey: portalOnboardingKeys.mutation('update-state'),
      mutationFn: (input: PortalOnboardingStateInput) => portalOnboardingApi.updateState(input),
      onSuccess: (checklist) => {
        queryClient.setQueryData(portalOnboardingKeys.detail(), checklist)
      },
    }),
}
