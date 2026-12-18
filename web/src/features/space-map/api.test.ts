import { beforeEach, describe, expect, it, vi } from 'vitest'

const apiMocks = vi.hoisted(() => ({
  get: vi.fn(),
  getEnvelope: vi.fn(),
  post: vi.fn(),
  postVoid: vi.fn(),
  put: vi.fn(),
}))

vi.mock('@/services/api-client', () => ({ api: apiMocks }))

import { spaceMapApi } from './api'

describe('spaceMapApi', () => {
  beforeEach(() => {
    apiMocks.get.mockReset()
    apiMocks.getEnvelope.mockReset()
    apiMocks.post.mockReset()
    apiMocks.postVoid.mockReset()
    apiMocks.put.mockReset()
  })

  it('returns bare contract envelopes for floor, seat-map, avatar, showcase, and locate calls', async () => {
    const floorList = {
      floors: [{ id: 'floor-1', name: '12F', kind: 'office', version: 1 }],
      canManage: true,
      canViewMachineRoom: false,
    }
    const floorEnvelope = {
      item: {
        id: 'floor-1',
        name: '12F',
        kind: 'office',
        version: 1,
        width: 24,
        depth: 16,
        placements: [],
        people: [],
      },
    }
    const floorInput = {
      name: '12F',
      kind: 'office' as const,
      version: 1,
      width: 24,
      depth: 16,
      placements: [],
    }
    const importResult = {
      name: '12F Draft',
      width: 24,
      depth: 16,
      placements: [],
      warnings: [],
    }
    const avatarResult = {
      avatar: {
        style: 'pixel' as const,
        hairStyle: 'short' as const,
        hairColor: '#111111',
        skinColor: '#f5d0c5',
        outfitColor: '#2563eb',
        pantsColor: '#1e293b',
        accentColor: '#38bdf8',
        accessory: 'none' as const,
        expression: 'smile' as const,
      },
    }
    const showcaseResult = {
      skills: [],
      experienceCards: [],
      demos: [],
      unavailableSources: [],
    }
    const locationResult = {
      floorId: 'floor-mr',
      placementId: 'rack-1',
    }

    apiMocks.get
      .mockResolvedValueOnce(floorList)
      .mockResolvedValueOnce(floorEnvelope)
      .mockResolvedValueOnce(showcaseResult)
      .mockResolvedValueOnce(locationResult)
    apiMocks.put.mockResolvedValueOnce(floorEnvelope)
    apiMocks.post.mockResolvedValueOnce(importResult).mockResolvedValueOnce(avatarResult)
    apiMocks.postVoid.mockResolvedValueOnce(undefined)

    await expect(spaceMapApi.listFloors()).resolves.toEqual(floorList)
    await expect(spaceMapApi.floor('f/1')).resolves.toEqual(floorEnvelope)
    await expect(spaceMapApi.saveFloor('f/1', floorInput)).resolves.toEqual(floorEnvelope)
    await expect(
      spaceMapApi.importSeatMap({ imageDataUrl: 'data:image/png;base64,AA==' }),
    ).resolves.toEqual(importResult)
    await expect(spaceMapApi.generateAvatar({ prompt: 'engineer' })).resolves.toEqual(avatarResult)
    await expect(spaceMapApi.showcase('f/1', 's/1')).resolves.toEqual(showcaseResult)
    await expect(spaceMapApi.recordActivity()).resolves.toBeUndefined()
    await expect(spaceMapApi.locateResource('docker_host', 'h/1')).resolves.toEqual(locationResult)

    expect(apiMocks.get).toHaveBeenNthCalledWith(1, '/space-map/floors')
    expect(apiMocks.get).toHaveBeenNthCalledWith(2, '/space-map/floors/f%2F1')
    expect(apiMocks.put).toHaveBeenCalledWith('/space-map/floors/f%2F1', floorInput)
    expect(apiMocks.post).toHaveBeenNthCalledWith(1, '/space-map/floors/import-seat-map', {
      imageDataUrl: 'data:image/png;base64,AA==',
    })
    expect(apiMocks.post).toHaveBeenNthCalledWith(2, '/space-map/avatar/generate', {
      prompt: 'engineer',
    })
    expect(apiMocks.get).toHaveBeenNthCalledWith(3, '/space-map/floors/f%2F1/seats/s%2F1/showcase')
    expect(apiMocks.postVoid).toHaveBeenCalledWith('/space-map/activity')
    expect(apiMocks.get).toHaveBeenNthCalledWith(4, '/space-map/resources/docker_host/h%2F1')
  })

  it('uses getEnvelope for searchPeople to preserve items without normalizing to data', async () => {
    const people = {
      items: [{ userId: 'u-1', displayName: 'Alice', activity: 'active' }],
    }
    apiMocks.getEnvelope.mockResolvedValueOnce(people).mockResolvedValueOnce(people)

    await expect(spaceMapApi.searchPeople('   ')).resolves.toEqual(people)
    await expect(spaceMapApi.searchPeople(' a b ')).resolves.toEqual(people)

    expect(apiMocks.get).not.toHaveBeenCalled()
    expect(apiMocks.getEnvelope).toHaveBeenNthCalledWith(1, '/space-map/people')
    expect(apiMocks.getEnvelope).toHaveBeenNthCalledWith(2, '/space-map/people?query=a%20b')
  })

  it('unwraps the data envelope for assistantVisits and omits empty params', async () => {
    const controller = new AbortController()
    const visitPage = {
      viewerUserId: 'u-1',
      canViewOrganization: false,
      scope: 'self',
      from: '2026-12-09T00:00:00Z',
      until: '2026-12-16T00:00:00Z',
      people: [],
      directions: [],
      records: [],
    }
    apiMocks.get.mockResolvedValueOnce({ data: visitPage })

    await expect(
      spaceMapApi.assistantVisits(
        { scope: 'self', visitorUserId: undefined, visitorQuery: '' },
        controller.signal,
      ),
    ).resolves.toEqual(visitPage)

    expect(apiMocks.get).toHaveBeenCalledWith('/space-map/assistant-visits?scope=self', {
      signal: controller.signal,
    })
  })
})
