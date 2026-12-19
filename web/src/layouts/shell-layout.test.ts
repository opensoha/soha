import { describe, expect, it } from 'vitest'
import {
  canDockSplitInspectorInline,
  clampK8sNavWidth,
  resolveShellLayout,
  SHELL_DUAL_RAIL_MIN_VIEWPORT,
  SHELL_K8S_NAV_DEFAULT_WIDTH,
  SHELL_K8S_NAV_MAX_WIDTH,
  SHELL_K8S_NAV_MIN_WIDTH,
  SHELL_SINGLE_RAIL_MIN_VIEWPORT,
} from './shell-layout'

describe('resolveShellLayout', () => {
  it('exports exact viewport thresholds from width budget constants', () => {
    expect(SHELL_DUAL_RAIL_MIN_VIEWPORT).toBe(580)
    expect(SHELL_SINGLE_RAIL_MIN_VIEWPORT).toBe(480)
    expect(SHELL_K8S_NAV_MIN_WIDTH).toBe(168)
    expect(SHELL_K8S_NAV_DEFAULT_WIDTH).toBe(192)
    expect(SHELL_K8S_NAV_MAX_WIDTH).toBe(340)
  })

  it('clamps K8s Col 3 width to valid bounds with 192 default', () => {
    expect(clampK8sNavWidth(undefined)).toBe(192)
    expect(clampK8sNavWidth(Number.NaN)).toBe(192)
    expect(clampK8sNavWidth(120)).toBe(168)
    expect(clampK8sNavWidth(244.6)).toBe(245)
    expect(clampK8sNavWidth(500)).toBe(340)
  })

  it('degrades K8s workbench strictly right-to-left when Rail 1 is pinned', () => {
    expect(
      resolveShellLayout({ viewportWidth: 780, isK8sWorkbench: true, userRailPinned: true }),
    ).toEqual({
      k8sNavDocked: true,
      canPinRail: true,
      railPinned: true,
      subnavHidden: false,
      siderWidth: 328,
      k8sNavOverlayLeft: 132,
      k8sNavWidth: 192,
    })

    expect(
      resolveShellLayout({ viewportWidth: 779, isK8sWorkbench: true, userRailPinned: true }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: true,
      railPinned: true,
      subnavHidden: false,
      siderWidth: 128,
      k8sNavOverlayLeft: 132,
      k8sNavWidth: 192,
    })

    expect(
      resolveShellLayout({ viewportWidth: 580, isK8sWorkbench: true, userRailPinned: true }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: true,
      railPinned: true,
      subnavHidden: false,
      siderWidth: 128,
      k8sNavOverlayLeft: 132,
      k8sNavWidth: 192,
    })

    expect(
      resolveShellLayout({ viewportWidth: 579, isK8sWorkbench: true, userRailPinned: true }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: false,
      railPinned: false,
      subnavHidden: false,
      siderWidth: 68,
      k8sNavOverlayLeft: 72,
      k8sNavWidth: 192,
    })

    expect(
      resolveShellLayout({ viewportWidth: 480, isK8sWorkbench: true, userRailPinned: true }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: false,
      railPinned: false,
      subnavHidden: false,
      siderWidth: 68,
      k8sNavOverlayLeft: 72,
      k8sNavWidth: 192,
    })

    expect(
      resolveShellLayout({ viewportWidth: 479, isK8sWorkbench: true, userRailPinned: true }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: false,
      railPinned: false,
      subnavHidden: true,
      siderWidth: 0,
      k8sNavOverlayLeft: 8,
      k8sNavWidth: 192,
    })
  })

  it('keeps K8s resource explorer docked down to 720px when Rail 1 is unpinned', () => {
    expect(
      resolveShellLayout({ viewportWidth: 720, isK8sWorkbench: true, userRailPinned: false }),
    ).toEqual({
      k8sNavDocked: true,
      canPinRail: true,
      railPinned: false,
      subnavHidden: false,
      siderWidth: 268,
      k8sNavOverlayLeft: 72,
      k8sNavWidth: 192,
    })

    expect(
      resolveShellLayout({ viewportWidth: 719, isK8sWorkbench: true, userRailPinned: false }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: true,
      railPinned: false,
      subnavHidden: false,
      siderWidth: 68,
      k8sNavOverlayLeft: 72,
      k8sNavWidth: 192,
    })
  })

  it('hides K8s Col 3 on hub-only routes while keeping Hub rail visible and adapts to custom widths', () => {
    expect(
      resolveShellLayout({
        viewportWidth: 1280,
        isK8sWorkbench: true,
        showK8sNav: false,
        userRailPinned: true,
        k8sNavWidth: 260,
      }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: true,
      railPinned: true,
      subnavHidden: false,
      siderWidth: 128,
      k8sNavOverlayLeft: 132,
      k8sNavWidth: 260,
    })

    expect(
      resolveShellLayout({
        viewportWidth: 850,
        isK8sWorkbench: true,
        userRailPinned: true,
        k8sNavWidth: 260,
      }),
    ).toEqual({
      k8sNavDocked: true,
      canPinRail: true,
      railPinned: true,
      subnavHidden: false,
      siderWidth: 396,
      k8sNavOverlayLeft: 132,
      k8sNavWidth: 260,
    })
  })

  it('handles non-K8s workbenches across all width bands', () => {
    expect(
      resolveShellLayout({ viewportWidth: 700, isK8sWorkbench: false, userRailPinned: true }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: true,
      railPinned: true,
      subnavHidden: false,
      siderWidth: 128,
      k8sNavOverlayLeft: 132,
      k8sNavWidth: 192,
    })

    expect(
      resolveShellLayout({ viewportWidth: 540, isK8sWorkbench: false, userRailPinned: true }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: false,
      railPinned: false,
      subnavHidden: false,
      siderWidth: 68,
      k8sNavOverlayLeft: 72,
      k8sNavWidth: 192,
    })

    expect(
      resolveShellLayout({ viewportWidth: 390, isK8sWorkbench: false, userRailPinned: true }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: false,
      railPinned: false,
      subnavHidden: true,
      siderWidth: 0,
      k8sNavOverlayLeft: 8,
      k8sNavWidth: 192,
    })
  })

  it('supports single-rail utility mode without subnav and collapses below 480px', () => {
    expect(
      resolveShellLayout({
        viewportWidth: 1280,
        isK8sWorkbench: false,
        hasSubnav: false,
        userRailPinned: true,
      }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: true,
      railPinned: true,
      subnavHidden: false,
      siderWidth: 66,
      k8sNavOverlayLeft: 8,
      k8sNavWidth: 192,
    })

    expect(
      resolveShellLayout({
        viewportWidth: 479,
        isK8sWorkbench: false,
        hasSubnav: false,
        userRailPinned: true,
      }),
    ).toEqual({
      k8sNavDocked: false,
      canPinRail: false,
      railPinned: false,
      subnavHidden: false,
      siderWidth: 0,
      k8sNavOverlayLeft: 8,
      k8sNavWidth: 192,
    })
  })
})

describe('canDockSplitInspectorInline', () => {
  it('allows inline docking when workspace width is unmeasured or has >= 440px remaining', () => {
    expect(canDockSplitInspectorInline(null, 400)).toBe(true)
    expect(canDockSplitInspectorInline(848, 400)).toBe(true)
    expect(canDockSplitInspectorInline(847, 400)).toBe(false)
  })
})
