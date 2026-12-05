import { beforeEach, describe, expect, it, vi } from 'vitest'
import { directorySyncApi } from './api'

const apiMock = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
}))

vi.mock('@/services/api-client', () => ({ api: apiMock }))

describe('directory sync api', () => {
  beforeEach(() => vi.clearAllMocks())

  it('loads runtime status and recent events from contract endpoints', async () => {
    const status = { connectionId: 'dir/1', callbackUrl: '/events', queuedEvents: 0 }
    const events = [{ id: 'event-1' }]
    apiMock.get.mockResolvedValueOnce({ data: status }).mockResolvedValueOnce({ data: events })

    await expect(directorySyncApi.getRuntimeStatus('dir/1')).resolves.toBe(status)
    await expect(directorySyncApi.listEvents('dir/1')).resolves.toBe(events)
    expect(apiMock.get).toHaveBeenNthCalledWith(
      1,
      '/access/directory-connections/dir%2F1/runtime-status',
    )
    expect(apiMock.get).toHaveBeenNthCalledWith(
      2,
      '/access/directory-connections/dir%2F1/events?limit=50',
    )
  })

  it('retries one failed event through encoded resource paths', async () => {
    const event = { id: 'event/1', status: 'queued' }
    apiMock.post.mockResolvedValueOnce({ data: event })

    await expect(directorySyncApi.retryEvent('dir/1', 'event/1')).resolves.toBe(event)
    expect(apiMock.post).toHaveBeenCalledWith(
      '/access/directory-connections/dir%2F1/events/event%2F1/retry',
    )
  })

  it('starts sync through /sync-requests and cancels an active run by run id', async () => {
    const run = {
      id: 'run/1',
      connectionId: 'dir/1',
      trigger: 'manual',
      status: 'queued',
    }
    const idempotencyKey = '11111111-2222-4333-8444-555555555555'
    const uuidSpy = vi.spyOn(crypto, 'randomUUID').mockReturnValue(idempotencyKey)
    apiMock.post
      .mockResolvedValueOnce({
        data: {
          protocol: 'directory-sync-request-v1',
          idempotencyKey,
          run,
        },
      })
      .mockResolvedValueOnce(undefined)

    try {
      await expect(directorySyncApi.startSync('dir/1')).resolves.toBe(run)
      await expect(directorySyncApi.cancelSync('dir/1', 'run/1')).resolves.toBeUndefined()
      expect(apiMock.post).toHaveBeenNthCalledWith(
        1,
        '/access/directory-connections/dir%2F1/sync-requests',
        { idempotencyKey },
      )
      expect(apiMock.post).toHaveBeenNthCalledWith(
        2,
        '/access/directory-connections/dir%2F1/runs/run%2F1/cancel',
      )
    } finally {
      uuidSpy.mockRestore()
    }
  })
})
