import { api } from '@/services/api-client'
import type { ApiResponse } from '@/types'
import type {
  CLIAuthOptionsEnvelope,
  CreatedPersonalAccessToken,
  CreatedServiceAccountToken,
  CredentialAccessMode,
  GovernedAITokenBinding,
  TokenRotationInput,
} from '@opensoha/contracts/gen/ts/sohaapi'

type CreatedCredential = CreatedPersonalAccessToken | CreatedServiceAccountToken
type CredentialRecord = CreatedCredential['token']

// Only failures before the mint/rotate POST starts may carry this marker.
// A lost POST response must retain its durable recovery request.
export class CredentialRequestNotSentError extends Error {
  readonly cause: unknown
  constructor(cause: unknown) {
    super(cause instanceof Error ? cause.message : 'Key request preflight failed')
    this.name = 'CredentialRequestNotSentError'
    this.cause = cause
  }
}

function normalizeGovernedBinding(value: unknown): GovernedAITokenBinding | undefined {
  if (value === undefined || value === null) return undefined
  if (
    typeof value !== 'object' ||
    !('aiClientId' in value) ||
    typeof value.aiClientId !== 'string' ||
    !value.aiClientId.trim() ||
    !('skillId' in value) ||
    typeof value.skillId !== 'string' ||
    !value.skillId.trim() ||
    ('mode' in value && value.mode !== undefined && value.mode !== '' && value.mode !== 'gateway_only') ||
    Object.keys(value).some((key) => !['mode', 'aiClientId', 'skillId'].includes(key))
  ) {
    throw new Error('Invalid governed AI credential binding')
  }
  return {
    mode: 'gateway_only',
    aiClientId: value.aiClientId.trim(),
    skillId: value.skillId.trim(),
  }
}

function bindingFromCredentialInput(payload: object): GovernedAITokenBinding | undefined {
  if ('metadata' in payload && payload.metadata && typeof payload.metadata === 'object' && 'governedAI' in payload.metadata) {
    throw new Error('metadata.governedAI is no longer supported; use top-level accessMode and governedAI')
  }
  const accessMode =
    'accessMode' in payload && typeof payload.accessMode === 'string'
      ? (payload.accessMode.trim() as CredentialAccessMode | '')
      : ''
  const binding = normalizeGovernedBinding('governedAI' in payload ? payload.governedAI : undefined)
  if (accessMode === 'standard' && binding) {
    throw new Error('Standard credentials must not specify governedAI binding')
  }
  if (accessMode === 'gateway_only' && !binding) {
    throw new Error('gateway_only credentials require governedAI binding')
  }
  if (accessMode && accessMode !== 'standard' && accessMode !== 'gateway_only') {
    throw new Error(`Invalid credential accessMode: ${accessMode}`)
  }
  return binding
}

function bindingFromRecord(record: Pick<CredentialRecord, 'accessMode' | 'governedAI'>): GovernedAITokenBinding | undefined {
  const mode = record.accessMode ?? 'standard'
  const binding = normalizeGovernedBinding(record.governedAI)
  if (mode === 'gateway_only') {
    if (!binding) throw new Error('Invalid governed AI credential binding')
    return binding
  }
  if (mode === 'standard' && binding) {
    throw new Error('Invalid governed AI credential binding')
  }
  return undefined
}

async function postCredential<T extends CreatedCredential>(
  path: string,
  payload: object | undefined,
  binding: GovernedAITokenBinding | undefined,
  serviceAccount: boolean,
): Promise<ApiResponse<T>> {
  try {
    if (binding) {
      const options = await api.get<CLIAuthOptionsEnvelope>('/auth/cli/options')
      if (options.data.supportsGovernedAI !== true) {
        throw new Error(
          'governed_ai_unsupported: upgrade the server before creating or rotating this Key',
        )
      }
    }
  } catch (cause) {
    throw new CredentialRequestNotSentError(cause)
  }
  const response = await api.post<ApiResponse<T>>(path, payload)
  if (!binding) return response
  const result = response.data
  const prefix = serviceAccount ? 'soha_sat_' : 'soha_pat_'
  let valid = false
  try {
    const actual = bindingFromRecord(result.token)
    valid =
      result.token.accessMode === 'gateway_only' &&
      actual?.aiClientId === binding.aiClientId &&
      actual?.skillId === binding.skillId &&
      typeof result.value === 'string' &&
      result.value.startsWith(prefix) &&
      typeof result.token.tokenPrefix === 'string' &&
      result.token.tokenPrefix.startsWith(prefix) &&
      result.value.startsWith(result.token.tokenPrefix) &&
      !!result.token.id
  } catch {
    /* Invalid binding is handled by the same revocation path. */
  }
  if (valid) return response
  let cleanup = 'revocation_unconfirmed'
  if (result?.token?.id) {
    try {
      const resource = serviceAccount ? 'service-account-tokens' : 'personal-access-tokens'
      await api.post(`/ai-gateway/${resource}/${encodeURIComponent(result.token.id)}/revoke`)
      cleanup = 'revoked'
    } catch {
      /* The caller must review the credential when cleanup is uncertain. */
    }
  }
  // Never return the one-time value of an unexpectedly unbound credential.
  throw new Error(
    `governed_credential_response_invalid: ${cleanup}; review Key ${result?.token?.id ?? 'unknown'}`,
  )
}

export function createGatewayCredential<T extends CreatedCredential>(
  path: string,
  payload: object,
  serviceAccount = false,
) {
  let binding: GovernedAITokenBinding | undefined
  try {
    binding = bindingFromCredentialInput(payload)
  } catch (cause) {
    return Promise.reject(new CredentialRequestNotSentError(cause))
  }
  return postCredential<T>(path, payload, binding, serviceAccount)
}

export async function rotateGatewayCredential<T extends CreatedCredential>(
  id: string,
  input?: TokenRotationInput,
  serviceAccount = false,
) {
  const resource = serviceAccount ? 'service-account-tokens' : 'personal-access-tokens'
  let binding: GovernedAITokenBinding | undefined
  try {
    const records = await api.get<ApiResponse<CredentialRecord[]>>(`/ai-gateway/${resource}`)
    const previous = records.data.find((item) => item.id === id)
    if (!previous) throw new Error('Key was not found; no rotation was attempted')
    binding = bindingFromRecord(previous)
  } catch (cause) {
    throw new CredentialRequestNotSentError(cause)
  }
  return postCredential<T>(
    `/ai-gateway/${resource}/${encodeURIComponent(id)}/rotate`,
    input,
    binding,
    serviceAccount,
  )
}
