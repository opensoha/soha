export const SHELL_EDGE_GAP = 8
export const SHELL_UNPINNED_EDGE_LEFT = 10
export const SHELL_SIDER_PAD_RIGHT = 4
export const SHELL_WORKSPACE_PAD_LEFT = 4
export const SHELL_WORKSPACE_PAD_RIGHT = 8
export const SHELL_PANE_GAP = 8
export const SHELL_RAIL_WIDTH = 54
export const SHELL_K8S_NAV_MIN_WIDTH = 168
export const SHELL_K8S_NAV_DEFAULT_WIDTH = 192
export const SHELL_K8S_NAV_MAX_WIDTH = 340
export const SHELL_K8S_NAV_WIDTH = SHELL_K8S_NAV_DEFAULT_WIDTH

export function clampK8sNavWidth(width?: number): number {
  if (width === undefined || !Number.isFinite(width)) {
    return SHELL_K8S_NAV_DEFAULT_WIDTH
  }
  return Math.max(SHELL_K8S_NAV_MIN_WIDTH, Math.min(SHELL_K8S_NAV_MAX_WIDTH, Math.round(width)))
}
export const SHELL_MIN_MAIN_WIDTH = 440
export const SHELL_MIN_MAIN_WIDTH_SINGLE_RAIL = 400
export const SHELL_WORKSPACE_HORIZONTAL_PAD = SHELL_WORKSPACE_PAD_LEFT + SHELL_WORKSPACE_PAD_RIGHT

export const SHELL_DUAL_RAIL_MIN_VIEWPORT =
  SHELL_EDGE_GAP +
  SHELL_RAIL_WIDTH +
  SHELL_PANE_GAP +
  SHELL_RAIL_WIDTH +
  SHELL_SIDER_PAD_RIGHT +
  SHELL_WORKSPACE_HORIZONTAL_PAD +
  SHELL_MIN_MAIN_WIDTH

export const SHELL_SINGLE_RAIL_MIN_VIEWPORT =
  SHELL_UNPINNED_EDGE_LEFT +
  SHELL_RAIL_WIDTH +
  SHELL_SIDER_PAD_RIGHT +
  SHELL_WORKSPACE_HORIZONTAL_PAD +
  SHELL_MIN_MAIN_WIDTH_SINGLE_RAIL

export interface ShellLayoutInput {
  viewportWidth: number
  isK8sWorkbench: boolean
  userRailPinned: boolean
  hasSubnav?: boolean
  showK8sNav?: boolean
  k8sNavWidth?: number
}

export interface ShellLayoutResult {
  k8sNavDocked: boolean
  canPinRail: boolean
  railPinned: boolean
  subnavHidden: boolean
  siderWidth: number
  k8sNavOverlayLeft: number
  k8sNavWidth: number
}

export function resolveShellLayout({
  viewportWidth,
  isK8sWorkbench,
  userRailPinned,
  hasSubnav = true,
  showK8sNav,
  k8sNavWidth,
}: ShellLayoutInput): ShellLayoutResult {
  const resolvedK8sNavWidth = clampK8sNavWidth(k8sNavWidth)
  if (!hasSubnav) {
    const canPinRail = viewportWidth >= SHELL_SINGLE_RAIL_MIN_VIEWPORT
    const railPinned = userRailPinned && canPinRail
    const leftChrome = railPinned ? SHELL_EDGE_GAP + SHELL_RAIL_WIDTH : 0
    return {
      k8sNavDocked: false,
      canPinRail,
      railPinned,
      subnavHidden: false,
      siderWidth: railPinned ? leftChrome + SHELL_SIDER_PAD_RIGHT : 0,
      k8sNavOverlayLeft: SHELL_EDGE_GAP,
      k8sNavWidth: resolvedK8sNavWidth,
    }
  }

  const hasK8sNav = showK8sNav ?? isK8sWorkbench
  const subnavHidden = viewportWidth < SHELL_SINGLE_RAIL_MIN_VIEWPORT
  const canPinRail = viewportWidth >= SHELL_DUAL_RAIL_MIN_VIEWPORT
  const railPinned = userRailPinned && canPinRail

  const leftChrome =
    (railPinned ? SHELL_EDGE_GAP + SHELL_RAIL_WIDTH + SHELL_PANE_GAP : SHELL_UNPINNED_EDGE_LEFT) +
    SHELL_RAIL_WIDTH
  const k8sChrome =
    leftChrome +
    SHELL_PANE_GAP +
    resolvedK8sNavWidth +
    SHELL_SIDER_PAD_RIGHT +
    SHELL_WORKSPACE_HORIZONTAL_PAD
  const k8sNavDocked =
    hasK8sNav && !subnavHidden && viewportWidth >= k8sChrome + SHELL_MIN_MAIN_WIDTH

  const siderWidth = subnavHidden
    ? 0
    : leftChrome + (k8sNavDocked ? SHELL_PANE_GAP + resolvedK8sNavWidth : 0) + SHELL_SIDER_PAD_RIGHT

  const k8sNavOverlayLeft = subnavHidden
    ? SHELL_EDGE_GAP
    : railPinned
      ? SHELL_EDGE_GAP + SHELL_RAIL_WIDTH + SHELL_PANE_GAP + SHELL_RAIL_WIDTH + SHELL_PANE_GAP
      : SHELL_UNPINNED_EDGE_LEFT + SHELL_RAIL_WIDTH + SHELL_PANE_GAP

  return {
    k8sNavDocked,
    canPinRail,
    railPinned,
    subnavHidden,
    siderWidth,
    k8sNavOverlayLeft,
    k8sNavWidth: resolvedK8sNavWidth,
  }
}

export function canDockSplitInspectorInline(
  workspaceWidth: number | null,
  inspectorWidth: number,
): boolean {
  return (
    workspaceWidth === null ||
    workspaceWidth - inspectorWidth - SHELL_PANE_GAP >= SHELL_MIN_MAIN_WIDTH
  )
}
