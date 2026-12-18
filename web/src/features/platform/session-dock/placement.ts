import { SHELL_MIN_MAIN_WIDTH, SHELL_PANE_GAP } from '@/layouts/shell-layout'
import type { RealtimeSessionWorkbench } from './types'

export const DOCK_RIGHT_WIDTH = 388
export const CREATION_RIGHT_WIDTH = 560
export const DOCK_RIGHT_MIN_WIDTH = 300
export const DOCK_BOTTOM_DEFAULT_HEIGHT = 300
export const DOCK_BOTTOM_MIN_HEIGHT = 180
export const DOCK_BOTTOM_MAX_VH = 0.56
export const DOCK_AUTO_RESERVE_DELIVERY = 660
export const DOCK_AUTO_RESERVE_DEFAULT = 600
export const DOCK_MANUAL_RIGHT_MIN_MAIN = SHELL_MIN_MAIN_WIDTH
export const DOCK_GAP = SHELL_PANE_GAP
export const RESERVED_RIGHT_RAIL_WIDTH = 0

export type SessionDockPlacementPreference = 'auto' | 'right' | 'bottom'
export type ResolvedSessionDockPlacement = 'right' | 'bottom'

export interface SessionDockPlacementInput {
  viewportWidth?: number
  workspaceWidth: number
  inspectorWidth: number
  rightRailWidth?: number
  workbench: RealtimeSessionWorkbench
  creating?: boolean
  preference: SessionDockPlacementPreference
}

export interface SessionDockPlacementResult {
  placement: ResolvedSessionDockPlacement
  canDockRight: boolean
  dockWidth: number
  maxDockWidth: number
}

export function resolveSessionDockPlacement({
  workspaceWidth,
  inspectorWidth,
  rightRailWidth = RESERVED_RIGHT_RAIL_WIDTH,
  workbench,
  preference,
  creating,
}: SessionDockPlacementInput): SessionDockPlacementResult {
  const railDeduction = rightRailWidth > 0 ? rightRailWidth + DOCK_GAP : 0
  const inspectorDeduction = inspectorWidth > 0 ? inspectorWidth + DOCK_GAP : 0
  const netWorkspaceWidth = Math.max(0, workspaceWidth - railDeduction - inspectorDeduction)
  const maxDockWidth = Math.max(0, netWorkspaceWidth - DOCK_GAP - DOCK_MANUAL_RIGHT_MIN_MAIN)
  const canDockRight = maxDockWidth >= DOCK_RIGHT_MIN_WIDTH
  const desiredWidth = creating ? CREATION_RIGHT_WIDTH : DOCK_RIGHT_WIDTH
  const dockWidth = canDockRight ? Math.min(desiredWidth, maxDockWidth) : desiredWidth
  const autoReserve =
    workbench === 'delivery' ? DOCK_AUTO_RESERVE_DELIVERY : DOCK_AUTO_RESERVE_DEFAULT
  const right =
    preference === 'auto'
      ? netWorkspaceWidth - DOCK_GAP - desiredWidth >= autoReserve
      : preference === 'right' && canDockRight
  return { placement: right ? 'right' : 'bottom', canDockRight, dockWidth, maxDockWidth }
}
