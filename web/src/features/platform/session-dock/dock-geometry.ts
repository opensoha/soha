import {
  DOCK_BOTTOM_DEFAULT_HEIGHT,
  DOCK_BOTTOM_MAX_VH,
  DOCK_BOTTOM_MIN_HEIGHT,
  DOCK_GAP,
  DOCK_RIGHT_MIN_WIDTH,
  DOCK_RIGHT_WIDTH,
  CREATION_RIGHT_WIDTH,
  type ResolvedSessionDockPlacement as Side,
} from './placement'

export type DockCard = 'creation' | 'sessions'
export type DockPositions = Record<DockCard, Side>
export interface DockOrder {
  positions: DockPositions
  first: DockCard
}
export interface DockRect {
  left: number
  top: number
  width: number
  height: number
}
export interface DockBounds {
  width: number
  height: number
  maxWidth: number
  mobile: boolean
  visible: Record<DockCard, boolean>
}
export interface DockSizes {
  width?: number
  height?: number
  rightRatio?: number
  bottomRatio?: number
}
export function otherCard(card: DockCard): DockCard {
  return card === 'creation' ? 'sessions' : 'creation'
}

function clamp(value: number, min: number, max: number) {
  return Math.min(max, Math.max(min, Math.round(value)))
}

export function dockGeometry(bounds: DockBounds, order: DockOrder, sizes: DockSizes) {
  const { width, height, maxWidth, visible } = bounds
  const { positions, first } = order
  const both = visible.creation && visible.sessions
  const shared = both && positions.creation === positions.sessions
  const right =
    (visible.creation && positions.creation === 'right') ||
    (visible.sessions && positions.sessions === 'right')
  const bottom =
    (visible.creation && positions.creation === 'bottom') ||
    (visible.sessions && positions.sessions === 'bottom')
  const stacked = shared && (right || width < 720)
  const maxHeight = Math.floor((height + 2 * DOCK_GAP) * DOCK_BOTTOM_MAX_VH)
  const minHeight = Math.min(
    maxHeight,
    stacked && bottom ? 2 * DOCK_BOTTOM_MIN_HEIGHT + DOCK_GAP : DOCK_BOTTOM_MIN_HEIGHT,
  )
  const defaultWidth =
    visible.creation && positions.creation === 'right' ? CREATION_RIGHT_WIDTH : DOCK_RIGHT_WIDTH
  const defaultHeight =
    visible.creation && positions.creation === 'bottom'
      ? (height + 2 * DOCK_GAP) * 0.48
      : bounds.mobile
        ? maxHeight
        : DOCK_BOTTOM_DEFAULT_HEIGHT
  const railWidth = right ? clamp(sizes.width ?? defaultWidth, DOCK_RIGHT_MIN_WIDTH, maxWidth) : 0
  const railHeight = bottom ? clamp(sizes.height ?? defaultHeight, minHeight, maxHeight) : 0
  const rightOffset = right ? railWidth + DOCK_GAP : 0
  const bottomOffset = bottom ? railHeight + DOCK_GAP : 0
  const length = (stacked ? (right ? height : railHeight) : width) - DOCK_GAP
  const ratioKey = right ? 'rightRatio' : 'bottomRatio'
  const splitMin = Math.min(
    stacked ? DOCK_BOTTOM_MIN_HEIGHT : DOCK_RIGHT_MIN_WIDTH,
    Math.floor(length / 2),
  )
  const splitSize = clamp(length * (sizes[ratioKey] ?? 0.5), splitMin, length - splitMin)

  function rect(card: DockCard): DockRect {
    const base =
      positions[card] === 'right'
        ? { left: width - railWidth, top: 0, width: railWidth, height }
        : { left: 0, top: height - railHeight, width: width - rightOffset, height: railHeight }
    if (!shared) return base
    const start = card === first ? 0 : splitSize + DOCK_GAP
    const size = card === first ? splitSize : length - splitSize
    return stacked
      ? { ...base, top: base.top + start, height: size }
      : { ...base, left: start, width: size }
  }
  return {
    rect,
    shared,
    stacked,
    rightOffset,
    bottomOffset,
    railWidth,
    railHeight,
    minHeight,
    maxHeight,
    split: { min: splitMin, max: length - splitMin, value: splitSize, length, ratioKey } as const,
  }
}

export function dockDrop(
  card: DockCard,
  x: number,
  y: number,
  bounds: DockBounds,
  order: DockOrder,
  peer: DockRect,
): DockOrder | null {
  const { width, height, visible, maxWidth } = bounds
  if (x < -DOCK_GAP || y < -DOCK_GAP || x > width + DOCK_GAP || y > height + DOCK_GAP) return null
  const other = otherCard(card)
  const peerSide = order.positions[other]
  const overPeer =
    visible[other] &&
    x >= peer.left &&
    x <= peer.left + peer.width &&
    y >= peer.top &&
    y <= peer.top + peer.height
  const canRight = maxWidth >= DOCK_RIGHT_MIN_WIDTH
  const toRight = canRight && x > width * 0.75 && (width - x < height - y || y < height * 0.7)
  // The outer edge remains a docking target even when the other card fills that corner.
  const edge = 32
  const atRight = canRight && width - x <= edge && width - x < height - y
  const side = atRight
    ? 'right'
    : height - y <= edge
      ? 'bottom'
      : overPeer
        ? peerSide
        : toRight
          ? 'right'
          : y >= height * 0.65
            ? 'bottom'
            : null
  if (!side) return null
  if (side !== order.positions[card]) return switchDockSide(card, order)
  if (!overPeer || side !== peerSide) return null
  return { positions: order.positions, first: otherCard(order.first) }
}

export function switchDockSide(card: DockCard, order: DockOrder): DockOrder {
  const side = order.positions[card] === 'right' ? 'bottom' : 'right'
  const other = otherCard(card)
  return {
    positions: { ...order.positions, [card]: side },
    first: order.positions[other] === side ? other : order.first,
  }
}
