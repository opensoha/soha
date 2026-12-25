import { describe, expect, it } from 'vitest'
import { dockDrop, dockGeometry, type DockBounds, type DockOrder } from './dock-geometry'

const bounds: DockBounds = {
  width: 1350,
  height: 944,
  mobile: false,
  maxWidth: 840,
  visible: { creation: true, sessions: true },
}
const mixed: DockOrder = { first: 'creation', positions: { creation: 'right', sessions: 'bottom' } }
describe('independent dock cards', () => {
  it('reserves both dimensions without overlapping the bottom-right corner', () => {
    const layout = dockGeometry(bounds, mixed, { width: 600, height: 360 })
    expect(layout.rightOffset).toBe(608)
    expect(layout.bottomOffset).toBe(368)
    expect(layout.rect('creation')).toEqual({ left: 750, width: 600, top: 0, height: 944 })
    expect(layout.rect('sessions')).toEqual({ left: 0, width: 742, top: 584, height: 360 })
  })
  it.each(['right', 'bottom'] as const)(
    'swaps cards over a peer and respects split limits on the %s',
    (side) => {
      const order: DockOrder = { first: 'creation', positions: { creation: side, sessions: side } }
      const layout = dockGeometry(bounds, order, { rightRatio: 0.98, bottomRatio: 0.98 })
      const peer = layout.rect('sessions')
      expect(layout.split.value).toBe(layout.split.max)
      expect(side === 'right' ? peer.height : peer.width).toBe(side === 'right' ? 180 : 300)
      expect(dockDrop('creation', peer.left + 10, peer.top + 10, bounds, order, peer)).toEqual({
        ...order,
        first: 'sessions',
      })
      expect(dockDrop('creation', 600, 300, bounds, order, peer)).toBeNull()
    },
  )
  it('distinguishes the outer edge from a swap over the adjacent card', () => {
    const right: DockOrder = {
      first: 'creation',
      positions: { creation: 'right', sessions: 'right' },
    }
    const bottom: DockOrder = {
      first: 'creation',
      positions: { creation: 'bottom', sessions: 'bottom' },
    }
    expect(
      dockDrop(
        'creation',
        1100,
        940,
        bounds,
        right,
        dockGeometry(bounds, right, {}).rect('sessions'),
      )?.positions.creation,
    ).toBe('bottom')
    expect(
      dockDrop(
        'creation',
        1340,
        800,
        bounds,
        bottom,
        dockGeometry(bounds, bottom, {}).rect('sessions'),
      )?.positions.creation,
    ).toBe('right')
  })
  it('moves one card between sides and keeps the earlier arrival first when joining', () => {
    const peer = dockGeometry(bounds, mixed, {}).rect('creation')
    const joined = dockDrop('sessions', 1300, 50, bounds, mixed, peer)!
    expect(joined.first).toBe('creation')
    expect(joined.positions).toEqual({ creation: 'right', sessions: 'right' })
    const below = dockDrop(
      'sessions',
      500,
      920,
      bounds,
      joined,
      dockGeometry(bounds, joined, {}).rect('creation'),
    )
    expect(below?.positions).toEqual(mixed.positions)
  })
  it('stacks on small screens and releases offsets when hidden', () => {
    const small = { ...bounds, width: 360, mobile: true, maxWidth: 0 }
    const order: DockOrder = {
      first: 'sessions',
      positions: { creation: 'bottom', sessions: 'bottom' },
    }
    const layout = dockGeometry(small, order, { height: 200 })
    expect(layout.rect('sessions').height).toBe(180)
    expect(layout.rect('creation').top).toBe(layout.rect('sessions').top + 188)
    expect(dockDrop('sessions', 359, 30, small, order, layout.rect('creation'))).toBeNull()
    const hidden = dockGeometry(
      { ...bounds, visible: { creation: false, sessions: false } },
      mixed,
      {},
    )
    expect([hidden.rightOffset, hidden.bottomOffset]).toEqual([0, 0])
  })
})
