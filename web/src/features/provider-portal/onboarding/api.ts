import { api } from '@/services/api-client'
import type {
  PortalOnboardingEnvelope,
  PortalOnboardingStateInput,
} from '@opensoha/contracts/gen/ts/sohaapi'

const ONBOARDING_PATH = '/portal/onboarding'

export const portalOnboardingApi = {
  checklist: async () => {
    const response = await api.get<PortalOnboardingEnvelope>(ONBOARDING_PATH)
    return response?.data ?? null
  },
  updateState: async (input: PortalOnboardingStateInput) => {
    const response = await api.put<PortalOnboardingEnvelope>(`${ONBOARDING_PATH}/state`, input)
    return response.data
  },
}
