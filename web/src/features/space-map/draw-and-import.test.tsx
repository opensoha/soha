/** @vitest-environment jsdom */

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { defaultAvatarForUser, resolveUserAvatar, useSpaceAvatarStore } from './avatar-spec'
import { RackElevationPanel } from './rack-elevation-panel'
import { createDraftFromAIImport } from './use-floor-draft'

const text = (zh: string) => zh

describe('Space Map AI import & Machine Room drawing', () => {
  beforeAll(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  })

  afterEach(() => {
    document.body.innerHTML = ''
  })

  it('builds a previewable 3D draft from AI Workbench seat-map conversion', () => {
    const draft = createDraftFromAIImport({
      name: '3F 研发办公区',
      width: 24,
      depth: 16,
      placements: [
        { id: 'seat-ai-001', label: 'A-01', kind: 'seat', x: 2.5, y: 3.0 },
        { id: 'seat-ai-002', label: 'A-02', kind: 'seat', x: 4.0, y: 3.0 },
      ],
      warnings: [],
      model: 'gpt-4o',
      requestId: 'req-1',
    })

    expect(draft.kind).toBe('office')
    expect(draft.version).toBe(0)
    expect(draft.id.startsWith('office-')).toBe(true)
    expect(draft.width).toBe(24)
    expect(draft.depth).toBe(16)
    expect(draft.placements).toHaveLength(2)

    const reused = createDraftFromAIImport(
      {
        name: '3F 更新版',
        width: 22,
        depth: 15,
        placements: [{ id: 'seat-ai-001', label: 'A-01', kind: 'seat', x: 2, y: 2 }],
        warnings: [],
      },
      {
        id: 'office-existing',
        name: '3F 旧版',
        kind: 'office',
        version: 4,
        width: 20,
        depth: 14,
        placements: [],
        people: [],
      },
    )
    expect(reused.id).toBe('office-existing')
    expect(reused.version).toBe(4)
  })

  it('mounts a server into an empty U slot via RackElevationPanel and prevents overlap', async () => {
    const container = document.createElement('div')
    document.body.append(container)
    const root = createRoot(container)
    const onMountAsset = vi.fn()
    const onSelect = vi.fn()
    const onRemovePlacement = vi.fn()

    const rack = { id: 'rack-1', label: '机柜 A01', kind: 'rack' as const, x: 3, y: 3, rackUnits: 6 }
    const existingServer = {
      id: 'srv-1',
      label: 'Core Node 1',
      kind: 'server' as const,
      x: 3,
      y: 3,
      rackId: 'rack-1',
      startUnit: 3,
      unitHeight: 2,
    }

    await act(async () => {
      root.render(
        <RackElevationPanel
          rack={rack}
          allPlacements={[rack, existingServer]}
          selectedId="rack-1"
          text={text}
          onSelect={onSelect}
          onMountAsset={onMountAsset}
          onRemovePlacement={onRemovePlacement}
        />,
      )
    })

    expect(container.textContent).toContain('Core Node 1')
    expect(container.textContent).toContain('U3–4')

    // U1 can fit a default 2U server (occupying U1..U2); U2 cannot because U3 is occupied
    const buttons = Array.from(container.querySelectorAll<HTMLButtonElement>('button.soha-rack-slot'))
    const u1Button = buttons.find((btn) => btn.textContent?.includes('U1'))
    const u2Button = buttons.find((btn) => btn.textContent?.includes('U2'))
    expect(u1Button?.disabled).toBe(false)
    expect(u2Button?.disabled).toBe(true)

    await act(async () => {
      u1Button?.click()
    })

    expect(onMountAsset).toHaveBeenCalledTimes(1)
    expect(onMountAsset.mock.calls[0]?.[0]).toMatchObject({
      kind: 'server',
      rackId: 'rack-1',
      startUnit: 1,
      unitHeight: 2,
      x: 3,
      y: 3,
    })

    await act(async () => root.unmount())
  })

  it('persists per-employee custom pixel/anime avatars and falls back deterministically', () => {
    const defA = defaultAvatarForUser('u-lin')
    const defA2 = defaultAvatarForUser('u-lin')
    expect(defA).toEqual(defA2)

    useSpaceAvatarStore.getState().setAvatar('u-lin', {
      style: 'pixel',
      hairStyle: 'twintails',
      hairColor: '#e2e8f0',
      skinColor: '#ffe4cf',
      outfitColor: '#7c3aed',
      pantsColor: '#1e293b',
      accentColor: '#f472b6',
      accessory: 'cat_ears',
      expression: 'wink',
      statusText: '灵感爆发',
    })
    const resolved = resolveUserAvatar('u-lin', useSpaceAvatarStore.getState().avatars)
    expect(resolved.style).toBe('pixel')
    expect(resolved.accessory).toBe('cat_ears')
    expect(resolved.statusText).toBe('灵感爆发')
    useSpaceAvatarStore.getState().resetAvatar('u-lin')
  })
})
