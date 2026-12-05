import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/services/api-client'
import type {
  CreatedPersonalAccessToken,
  CreatedServiceAccountToken,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { createGatewayCredential, rotateGatewayCredential } from './governed-credentials-api'

vi.mock('@/services/api-client', () => ({ api: { get: vi.fn(), post: vi.fn() } }))
const binding = { mode: 'gateway_only' as const, aiClientId: 'codex', skillId: 'k8s-sre' }

describe('unified governed credential compatibility boundary', () => {
  beforeEach(() => vi.resetAllMocks())
  for (const serviceAccount of [false, true]) {
    for (const rotate of [false, true]) {
      const resource = serviceAccount ? 'service-account-tokens' : 'personal-access-tokens'
      const createPath = serviceAccount
        ? '/ai-gateway/service-accounts/ci/tokens'
        : `/ai-gateway/${resource}`
      const expectedPath = rotate ? `/ai-gateway/${resource}/previous/rotate` : createPath
      for (const scenario of [
        'supported',
        'missing-capability',
        'capability-error',
        'downgraded-mode',
        'wrong-prefix',
        'changed-binding',
        'ordinary',
      ]) {
        it(`${resource} ${rotate ? 'rotation' : 'creation'}: ${scenario}`, async () => {
          const accessMode = scenario === 'ordinary' ? 'standard' : 'gateway_only'
          const governedAI = scenario === 'ordinary' ? undefined : binding
          vi.mocked(api.get).mockImplementation(async (path) => {
            if (path === '/auth/cli/options') {
              if (scenario === 'capability-error') throw new Error('unavailable')
              return { data: scenario === 'missing-capability' ? {} : { supportsGovernedAI: true } }
            }
            return { data: [{ id: 'previous', accessMode, governedAI }] }
          })
          vi.mocked(api.post).mockImplementation(async (path) => {
            if (path.endsWith('/revoke')) return { status: 'ok' }
            const prefix =
              scenario === 'wrong-prefix'
                ? 'soha_gpat_legacy'
                : serviceAccount
                  ? 'soha_sat_test'
                  : 'soha_pat_test'
            return {
              data: {
                token: {
                  id: 'new',
                  tokenPrefix: prefix,
                  accessMode: scenario === 'downgraded-mode' ? 'standard' : accessMode,
                  governedAI:
                    scenario === 'downgraded-mode'
                      ? undefined
                      : scenario === 'changed-binding'
                        ? { ...binding, aiClientId: 'other' }
                        : governedAI,
                },
                value: prefix + '-synthetic-secret',
              },
            }
          })
          const payload =
            scenario === 'ordinary'
              ? { name: 'test' }
              : { name: 'test', accessMode: 'gateway_only' as const, governedAI: binding }
          const action = () =>
            rotate
              ? rotateGatewayCredential<CreatedPersonalAccessToken | CreatedServiceAccountToken>(
                  'previous',
                  undefined,
                  serviceAccount,
                )
              : createGatewayCredential<CreatedPersonalAccessToken | CreatedServiceAccountToken>(
                  createPath,
                  payload,
                  serviceAccount,
                )
          if (scenario === 'supported' || scenario === 'ordinary')
            await expect(action()).resolves.toBeDefined()
          else await expect(action()).rejects.not.toThrow('synthetic-secret')
          if (scenario === 'missing-capability' || scenario === 'capability-error') {
            expect(api.post).not.toHaveBeenCalled()
          } else {
            expect(api.post).toHaveBeenNthCalledWith(1, expectedPath, rotate ? undefined : payload)
          }
          expect(api.post).not.toHaveBeenCalledWith(
            expect.stringContaining('/governed-credentials/'),
            expect.anything(),
          )
          if (
            scenario === 'downgraded-mode' ||
            scenario === 'wrong-prefix' ||
            scenario === 'changed-binding'
          ) {
            expect(api.post).toHaveBeenLastCalledWith(`/ai-gateway/${resource}/new/revoke`)
          }
          if (scenario === 'ordinary') expect(api.get).not.toHaveBeenCalledWith('/auth/cli/options')
        })
      }
    }
  }

  it('rejects deprecated metadata.governedAI before sending a request', async () => {
    await expect(
      createGatewayCredential('/ai-gateway/personal-access-tokens', {
        name: 'legacy',
        metadata: { governedAI: binding },
      }),
    ).rejects.toThrow('metadata.governedAI')
    expect(api.post).not.toHaveBeenCalled()
  })
})
