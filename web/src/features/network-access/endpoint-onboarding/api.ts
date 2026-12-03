import type {
  EndpointOnboardingPolicy,
  EndpointOnboardingPolicyEnvelope,
  EndpointOnboardingRequest,
  EndpointOnboardingRequestEnvelope,
  EndpointOnboardingRequestListEnvelope,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { api } from '@/services/api-client'

const base = '/network-access/endpoint-onboarding'
const requestPath = (requestID: string) => `${base}/admin/requests/${encodeURIComponent(requestID)}`
const ownRequestPath = (requestID: string) =>
  `${base}/devices/${encodeURIComponent(requestID)}/remove`

export async function getEndpointOnboardingPolicy(): Promise<EndpointOnboardingPolicy> {
  return (await api.get<EndpointOnboardingPolicyEnvelope>(`${base}/policy`)).data
}

export async function updateEndpointOnboardingPolicy(
  input: EndpointOnboardingPolicy,
): Promise<EndpointOnboardingPolicy> {
  return (await api.put<EndpointOnboardingPolicyEnvelope>(`${base}/policy`, input)).data
}

export async function listAdminEndpointOnboardingRequests(): Promise<EndpointOnboardingRequest[]> {
  return (await api.get<EndpointOnboardingRequestListEnvelope>(`${base}/admin/requests?limit=200`))
    .data
}

export async function listOwnEndpointOnboardingDevices(): Promise<EndpointOnboardingRequest[]> {
  return (await api.get<EndpointOnboardingRequestListEnvelope>(`${base}/devices?limit=200`)).data
}

export type EndpointOnboardingAdminAction = 'approve' | 'reject' | 'revoke' | 'unblock'

export async function changeEndpointOnboardingRequest({
  requestID,
  action,
}: {
  requestID: string
  action: EndpointOnboardingAdminAction
}): Promise<EndpointOnboardingRequest> {
  return (await api.post<EndpointOnboardingRequestEnvelope>(`${requestPath(requestID)}/${action}`))
    .data
}

export async function removeOwnEndpointOnboardingDevice(
  requestID: string,
): Promise<EndpointOnboardingRequest> {
  return (await api.post<EndpointOnboardingRequestEnvelope>(ownRequestPath(requestID))).data
}
