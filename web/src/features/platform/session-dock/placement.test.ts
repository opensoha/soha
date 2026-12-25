import { describe, expect, it } from 'vitest'
import {
  DOCK_AUTO_RESERVE_DEFAULT,
  DOCK_AUTO_RESERVE_DELIVERY,
  DOCK_BOTTOM_DEFAULT_HEIGHT,
  DOCK_BOTTOM_MAX_VH,
  DOCK_BOTTOM_MIN_HEIGHT,
  DOCK_GAP,
  DOCK_MANUAL_RIGHT_MIN_MAIN,
  DOCK_RIGHT_MIN_WIDTH,
  DOCK_RIGHT_WIDTH,
  RESERVED_RIGHT_RAIL_WIDTH,
  resolveSessionDockPlacement,
} from './placement'

describe('resolveSessionDockPlacement', () => {
  it('locks DESIGN.md dimension and threshold constants', () => {
    expect(DOCK_RIGHT_WIDTH).toBe(388)
    expect(DOCK_RIGHT_MIN_WIDTH).toBe(300)
    expect(DOCK_BOTTOM_DEFAULT_HEIGHT).toBe(300)
    expect(DOCK_BOTTOM_MIN_HEIGHT).toBe(180)
    expect(DOCK_BOTTOM_MAX_VH).toBe(0.56)
    expect(DOCK_AUTO_RESERVE_DELIVERY).toBe(660)
    expect(DOCK_AUTO_RESERVE_DEFAULT).toBe(600)
    expect(DOCK_MANUAL_RIGHT_MIN_MAIN).toBe(440)
    expect(RESERVED_RIGHT_RAIL_WIDTH).toBe(0)
  })

  it('uses 660px delivery vs 600px default auto-dock thresholds', () => {
    const sharedWorkspace = 600 + DOCK_GAP + DOCK_RIGHT_WIDTH
    expect(
      resolveSessionDockPlacement({
        viewportWidth: 1280,
        workspaceWidth: sharedWorkspace,
        inspectorWidth: 0,
        workbench: 'platform',
        preference: 'auto',
      }),
    ).toEqual({
      placement: 'right',
      canDockRight: true,
      dockWidth: DOCK_RIGHT_WIDTH,
      maxDockWidth: 548,
    })

    expect(
      resolveSessionDockPlacement({
        viewportWidth: 1280,
        workspaceWidth: sharedWorkspace,
        inspectorWidth: 0,
        workbench: 'delivery',
        preference: 'auto',
      }),
    ).toEqual({
      placement: 'bottom',
      canDockRight: true,
      dockWidth: DOCK_RIGHT_WIDTH,
      maxDockWidth: 548,
    })

    expect(
      resolveSessionDockPlacement({
        viewportWidth: 1280,
        workspaceWidth: 660 + DOCK_GAP + DOCK_RIGHT_WIDTH,
        inspectorWidth: 0,
        workbench: 'delivery',
        preference: 'auto',
      }),
    ).toEqual({
      placement: 'right',
      canDockRight: true,
      dockWidth: DOCK_RIGHT_WIDTH,
      maxDockWidth: 608,
    })
  })

  it('enforces 440px manual right min main width and 300px min dock width from net workspace budget', () => {
    expect(
      resolveSessionDockPlacement({
        viewportWidth: 1100,
        workspaceWidth: 748,
        inspectorWidth: 0,
        workbench: 'platform',
        preference: 'right',
      }),
    ).toEqual({ placement: 'right', canDockRight: true, dockWidth: 300, maxDockWidth: 300 })

    expect(
      resolveSessionDockPlacement({
        viewportWidth: 1100,
        workspaceWidth: 747,
        inspectorWidth: 0,
        workbench: 'platform',
        preference: 'right',
      }),
    ).toEqual({
      placement: 'bottom',
      canDockRight: false,
      dockWidth: DOCK_RIGHT_WIDTH,
      maxDockWidth: 299,
    })

    expect(
      resolveSessionDockPlacement({
        viewportWidth: 965,
        workspaceWidth: 825,
        inspectorWidth: 0,
        workbench: 'platform',
        preference: 'right',
      }),
    ).toEqual({ placement: 'right', canDockRight: true, dockWidth: 377, maxDockWidth: 377 })
  })

  it('allocates space for creation and moves to the bottom before crowding the list', () => {
    const input = {
      workbench: 'platform',
      preference: 'auto',
      creating: true,
      inspectorWidth: 0,
    } as const
    expect(resolveSessionDockPlacement({ ...input, workspaceWidth: 1168 })).toEqual({
      placement: 'right',
      canDockRight: true,
      dockWidth: 560,
      maxDockWidth: 720,
    })
    expect(resolveSessionDockPlacement({ ...input, workspaceWidth: 1167 }).placement).toBe('bottom')
  })

  it('deducts active Pane 4 inspector and future Pane 6 rail width + gap', () => {
    const withoutPane6 = resolveSessionDockPlacement({
      viewportWidth: 1440,
      workspaceWidth: 600 + DOCK_GAP + DOCK_RIGHT_WIDTH + 400 + DOCK_GAP,
      inspectorWidth: 400,
      rightRailWidth: 0,
      workbench: 'platform',
      preference: 'auto',
    })
    expect(withoutPane6.placement).toBe('right')

    const withPane6 = resolveSessionDockPlacement({
      viewportWidth: 1440,
      workspaceWidth: 600 + DOCK_GAP + DOCK_RIGHT_WIDTH + 400 + DOCK_GAP,
      inspectorWidth: 400,
      rightRailWidth: 54,
      workbench: 'platform',
      preference: 'auto',
    })
    expect(withPane6.placement).toBe('bottom')
    expect(withPane6.canDockRight).toBe(true)
  })
})
