import { mutationOptions, queryOptions, type QueryClient } from '@tanstack/react-query'
import {
  changeEndpointOnboardingRequest,
  getEndpointOnboardingPolicy,
  listAdminEndpointOnboardingRequests,
  listOwnEndpointOnboardingDevices,
  removeOwnEndpointOnboardingDevice,
  updateEndpointOnboardingPolicy,
} from './api'

export const endpointOnboardingKeys = {
  all: ['network-access', 'endpoint-onboarding'] as const,
  policy: () => [...endpointOnboardingKeys.all, 'policy'] as const,
  adminRequests: () => [...endpointOnboardingKeys.all, 'admin-requests'] as const,
  ownDevices: () => [...endpointOnboardingKeys.all, 'own-devices'] as const,
}

export const endpointOnboardingQueries = {
  policy: (enabled = true) =>
    queryOptions({
      queryKey: endpointOnboardingKeys.policy(),
      queryFn: getEndpointOnboardingPolicy,
      enabled,
    }),
  adminRequests: (enabled = true) =>
    queryOptions({
      queryKey: endpointOnboardingKeys.adminRequests(),
      queryFn: listAdminEndpointOnboardingRequests,
      enabled,
    }),
  ownDevices: (enabled = true) =>
    queryOptions({
      queryKey: endpointOnboardingKeys.ownDevices(),
      queryFn: listOwnEndpointOnboardingDevices,
      enabled,
    }),
}

const invalidate = (client: QueryClient) =>
  client.invalidateQueries({ queryKey: endpointOnboardingKeys.all })

export const endpointOnboardingMutations = {
  savePolicy: (client: QueryClient) =>
    mutationOptions({
      mutationKey: [...endpointOnboardingKeys.all, 'policy-save'],
      mutationFn: updateEndpointOnboardingPolicy,
      onSuccess: () => invalidate(client),
    }),
  adminAction: (client: QueryClient) =>
    mutationOptions({
      mutationKey: [...endpointOnboardingKeys.all, 'admin-action'],
      mutationFn: changeEndpointOnboardingRequest,
      onSuccess: () => invalidate(client),
    }),
  removeOwn: (client: QueryClient) =>
    mutationOptions({
      mutationKey: [...endpointOnboardingKeys.all, 'own-remove'],
      mutationFn: removeOwnEndpointOnboardingDevice,
      onSuccess: () => invalidate(client),
    }),
}
