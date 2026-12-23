import { api } from '@/services/api-client'
import type {
  CLIDeviceConfirmation,
  CLIDeviceConfirmationEnvelope,
  CLIDeviceDecisionRequest,
  CLIDeviceAuthorizationStatusEnvelope,
  CLIDeviceInspectRequest,
  CLISessionPageEnvelope,
} from '@opensoha/contracts/gen/ts/sohaapi'

export type DeviceAuthorizationConfirmation = CLIDeviceConfirmation & {
  clientId?: string
}

export interface DesktopWebConsentView {
  attemptId: string
  clientId: 'soha-connect' | 'soha-work' | 'soha-cli'
  deviceName: string
  clientVersion: string
  callbackHost: string
  user: {
    userId: string
    userName: string
    email?: string
  }
  expiresAt: string
  permissionKeys?: string[]
  accessMode?: 'standard' | 'gateway_only'
  governedAI?: {
    mode: 'gateway_only'
    aiClientId: string
    skillId: string
  }
  sessionAbsoluteExpiresIn?: number
}

export interface DesktopWebConsentDecisionResult {
  status: 'approved' | 'denied'
  redirectUrl?: string
}

export const desktopWebAuthApi = {
  inspect: async (consentToken: string, signal: AbortSignal): Promise<DesktopWebConsentView> => {
    const response = await api.postWithSignal<{ data: DesktopWebConsentView }>(
      '/auth/desktop/web/inspect',
      { consentToken },
      signal,
    )
    return response.data
  },
  decide: async (
    input: { consentToken: string; decision: 'approve' | 'deny' },
    signal: AbortSignal,
  ): Promise<DesktopWebConsentDecisionResult> => {
    const response = await api.postWithSignal<{ data: DesktopWebConsentDecisionResult }>(
      '/auth/desktop/web/decision',
      input,
      signal,
    )
    return response.data
  },
}

export const cliAuthApi = {
  inspect: async (
    input: CLIDeviceInspectRequest,
    signal: AbortSignal,
  ): Promise<DeviceAuthorizationConfirmation> => {
    const response = await api.postWithSignal<CLIDeviceConfirmationEnvelope>(
      '/auth/cli/device-authorizations/inspect',
      input,
      signal,
    )
    return response.data as DeviceAuthorizationConfirmation
  },
  decide: async (input: CLIDeviceDecisionRequest, signal: AbortSignal) => {
    const response = await api.postWithSignal<CLIDeviceAuthorizationStatusEnvelope>(
      '/auth/cli/device-authorizations/decision',
      input,
      signal,
    )
    return response.data
  },
  sessions: async (cursor?: string) => {
    const query = new URLSearchParams({ limit: '20' })
    if (cursor) query.set('cursor', cursor)
    const response = await api.get<CLISessionPageEnvelope>(`/auth/cli/sessions?${query}`)
    return response.data
  },
  revokeSession: (id: string) =>
    api.postVoid(`/auth/cli/sessions/${encodeURIComponent(id)}/revoke`),
}
