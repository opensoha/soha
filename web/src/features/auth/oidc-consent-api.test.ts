/** @vitest-environment jsdom */
import { afterEach, describe, expect, it, vi } from 'vitest'
import { providerPortalApi } from '@/features/provider-portal/api'
import { listAuthorizedApps } from './oidc-consent-api'

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('auth & portal list envelope integration', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('preserves items from { items: [...] } responses for authorized apps and MFA credentials', async () => {
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(
        jsonResponse({
          items: [
            {
              id: 'g-1',
              clientId: 'client-1',
              providerId: 'prov-1',
              applicationName: 'Pi OIDC Demo',
              grantedScopes: ['openid', 'profile'],
              activeSessionCount: 1,
              createdAt: '2026-12-20T00:00:00Z',
              updatedAt: '2026-12-20T00:00:00Z',
            },
          ],
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse({
          items: [
            {
              id: 'cred-1',
              type: 'totp',
              displayName: 'Authenticator',
              createdAt: '2026-12-20T00:00:00Z',
            },
          ],
        }),
      )

    const apps = await listAuthorizedApps()
    const creds = await providerPortalApi.mfaCredentials()

    expect(apps).toHaveLength(1)
    expect(apps[0].clientId).toBe('client-1')
    expect(creds).toHaveLength(1)
    expect(creds[0].id).toBe('cred-1')
  })
})
