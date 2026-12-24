import { beforeEach, describe, expect, it, vi } from 'vitest'
import { settingsApi } from './api'

const apiMocks = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  upload: vi.fn(),
}))

vi.mock('@/services/api-client', () => ({ api: apiMocks }))

describe('settingsApi', () => {
  beforeEach(() => vi.clearAllMocks())

  it('unwraps identity and AI response envelopes', async () => {
    apiMocks.get
      .mockResolvedValueOnce({ data: { providers: [] } })
      .mockResolvedValueOnce({ data: { skillsRegistry: [] } })
      .mockResolvedValueOnce({ data: { skillsRegistry: [{ id: 'logs' }] } })

    await expect(settingsApi.identity.get()).resolves.toEqual({ providers: [] })
    await expect(settingsApi.ai.get()).resolves.toEqual({ skillsRegistry: [] })
    await expect(settingsApi.ai.skills()).resolves.toEqual({ skillsRegistry: [{ id: 'logs' }] })

    expect(apiMocks.get.mock.calls.map(([path]) => path)).toEqual([
      '/settings/identity',
      '/settings/ai',
      '/settings/ai/skills',
    ])
  })

  it('uses canonical save endpoint for identity settings', async () => {
    apiMocks.put.mockResolvedValue(undefined)

    await settingsApi.identity.save({ values: { providers: [] } })

    expect(apiMocks.put).toHaveBeenCalledWith('/settings/identity/providers', {
      providers: [],
    })
  })
})
