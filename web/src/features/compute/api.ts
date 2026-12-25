import type {
  ComputeActionReceiptEnvelope,
  ComputeDomain,
  ComputeOverviewEnvelope,
  ComputeProviderDiscoverRequest,
  ComputeProviderDomain,
  ComputeProviderInstanceEnvelope,
  ComputeProviderInstanceListEnvelope,
  ComputeProviderReadRequest,
  ComputeResourceActionRequest,
  ComputeResourceKind,
  ComputeResourceRelationListEnvelope,
  ConnectionCheckResultEnvelope,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { api } from '@/services/api-client'

interface ComputeProviderInstanceFilters {
  domain?: ComputeProviderDomain
  providerKey?: string
  cursor?: string
  limit?: number
}

function queryString(filters: object) {
  const params = new URLSearchParams()
  Object.entries(filters).forEach(([key, value]) => {
    if (value !== undefined && value !== '') params.set(key, String(value))
  })
  const query = params.toString()
  return query ? `?${query}` : ''
}

export const computeApi = {
  overview: () => api.getEnvelope<ComputeOverviewEnvelope>('/compute/overview'),
  providerInstances: (filters: ComputeProviderInstanceFilters = {}) =>
    api.getEnvelope<ComputeProviderInstanceListEnvelope>(
      `/compute/provider-instances${queryString(filters)}`,
    ),
  providerInstance: (domain: ComputeProviderDomain, providerKey: string, instanceRef: string) =>
    api.getEnvelope<ComputeProviderInstanceEnvelope>(
      providerInstancePath(domain, providerKey, instanceRef),
    ),
  checkProviderHealth: async (
    domain: ComputeProviderDomain,
    providerKey: string,
    instanceRef: string,
    input: ComputeProviderReadRequest,
  ) => {
    const response = await postIdempotent<ConnectionCheckResultEnvelope>(
      `${providerInstancePath(domain, providerKey, instanceRef)}/health-checks`,
      input,
      'provider-health',
    )
    if (!response.data?.checkedAt || !response.data.status?.trim()) {
      throw new Error('Connection checks require a server upgrade to return synchronous results.')
    }
    return response
  },
  discoverProvider: (
    domain: ComputeProviderDomain,
    providerKey: string,
    instanceRef: string,
    input: ComputeProviderDiscoverRequest,
  ) =>
    postIdempotent<ComputeActionReceiptEnvelope>(
      `${providerInstancePath(domain, providerKey, instanceRef)}/discoveries`,
      input,
      'provider-discovery',
    ),
  resourceRelations: (
    domain: ComputeDomain,
    kind: ComputeResourceKind,
    id: string,
    filters: { cursor?: string; limit?: number } = {},
  ) =>
    api.getEnvelope<ComputeResourceRelationListEnvelope>(
      `${resourcePath(domain, kind, id)}/relations${queryString(filters)}`,
    ),
  executeResourceAction: (
    domain: ComputeDomain,
    kind: ComputeResourceKind,
    id: string,
    action: string,
    input: ComputeResourceActionRequest = {},
  ) =>
    postIdempotent<ComputeActionReceiptEnvelope>(
      `${resourcePath(domain, kind, id)}/actions/${encodeURIComponent(action)}`,
      input,
      'resource-action',
    ),
}

function postIdempotent<T>(path: string, body: unknown, action: string) {
  const random = globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random()}`
  return api.postWithHeaders<T>(path, body, {
    'Idempotency-Key': `compute-${action}-${random}`,
  })
}

function providerInstancePath(
  domain: ComputeProviderDomain,
  providerKey: string,
  instanceRef: string,
) {
  return `/compute/provider-instances/${encodeURIComponent(domain)}/${encodeURIComponent(providerKey)}/${encodeURIComponent(instanceRef)}`
}

function resourcePath(domain: ComputeDomain, kind: ComputeResourceKind, id: string) {
  return `/compute/resources/${encodeURIComponent(domain)}/${encodeURIComponent(kind)}/${encodeURIComponent(id)}`
}

export type { ComputeProviderInstanceFilters }
