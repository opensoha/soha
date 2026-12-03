import { describe, expect, it } from 'vitest'
import {
  extractBlueprintObstacles,
  getAllHQBlueprints,
  getEnterpriseHQFloors,
  getFloor12CADBlueprint,
  getFloor12CADDataset,
  resolveOfficeFloorBlueprint,
} from './office-building'
import {
  AVATAR_RADIUS,
  OfficeYukaSimulation,
  buildOfficeNavMap,
  findOfficePath,
  pointHitsObstacle,
  resolveAvatarCollision,
} from './office-navigation'
import type { ScenePlacement } from './scene-models'

const MOCK_SEATS: ScenePlacement[] = [
  { id: 'seat-a1', label: 'A-01', kind: 'seat', x: 3.0, y: 3.0, userId: 'u-1', activity: 'active' },
  { id: 'seat-a2', label: 'A-02', kind: 'seat', x: 4.6, y: 3.0, userId: 'u-2', activity: 'active' },
  { id: 'seat-a3', label: 'A-03', kind: 'seat', x: 6.2, y: 3.0, userId: 'u-3', activity: 'inactive' },
]

describe('office-navigation (Yuka.js + 2D Grid A* + Seated Lifecycle)', () => {
  it('routes cleanly around a continuous row of desks without intersecting any obstacle AABB', () => {
    const nav = buildOfficeNavMap(MOCK_SEATS, 12, 9)
    // Start in north aisle above the desk row, walk to south aisle directly behind the middle desk
    const start = { x: 4.6, z: 1.5 }
    const goal = { x: 4.6, z: 5.0 }
    const path = findOfficePath(nav, start, goal)

    expect(path.length).toBeGreaterThan(1)
    // Verify every single waypoint and intermediate sample stays outside every desk AABB
    let prev = start
    for (const wp of path) {
      expect(pointHitsObstacle(wp.x, wp.z, AVATAR_RADIUS - 0.03, nav.obstacles)).toBe(false)
      const dist = Math.hypot(wp.x - prev.x, wp.z - prev.z)
      const steps = Math.max(2, Math.ceil(dist / 0.15))
      for (let i = 1; i < steps; i += 1) {
        const t = i / steps
        const sx = prev.x + (wp.x - prev.x) * t
        const sz = prev.z + (wp.z - prev.z) * t
        expect(pointHitsObstacle(sx, sz, AVATAR_RADIUS - 0.04, nav.obstacles)).toBe(false)
      }
      prev = wp
    }
  })

  it('pushes any penetrating avatar point cleanly outside desk collision bounds', () => {
    const nav = buildOfficeNavMap(MOCK_SEATS, 12, 9)
    const pushed = resolveAvatarCollision(4.6, 3.0, AVATAR_RADIUS, nav.obstacles, 12, 9)
    expect(pointHitsObstacle(pushed.x, pushed.z, AVATAR_RADIUS - 0.01, nav.obstacles)).toBe(false)
  })

  it('transitions smoothly seated -> standing_up -> walking -> sitting_down -> seated with zero desk clipping', () => {
    const nav = buildOfficeNavMap(MOCK_SEATS, 12, 9)
    const sim = new OfficeYukaSimulation(nav)
    sim.syncAgents([
      { seatId: 'seat-a1', userId: 'u-1', isSelf: true, active: true },
      { seatId: 'seat-a2', userId: 'u-2', isSelf: false, active: true },
    ])

    // Initially seated cleanly at chair anchor facing monitor (-Z -> yaw = Math.PI)
    const initial = sim.getSnapshot('seat-a1')!
    expect(initial.state).toBe('seated')
    expect(initial.pose).toBe('seated')
    expect(initial.yaw).toBeCloseTo(Math.PI, 3)

    // Command self to walk across to north aisle (must stand up first, then route around desk row via Yuka)
    sim.commandWalkTo('seat-a1', { x: 4.6, z: 1.4 }, false, true)
    expect(sim.getSnapshot('seat-a1')?.state).toBe('standing_up')

    let arrived = false
    const emptyManual = new Set<string>()
    for (let i = 0; i < 450; i += 1) {
      sim.step(0.033, false, emptyManual, (id) => {
        if (id === 'seat-a1') arrived = true
      })
      const snap = sim.getSnapshot('seat-a1')!
      if (snap.state === 'walking') {
        expect(pointHitsObstacle(snap.x, snap.z, AVATAR_RADIUS - 0.02, nav.obstacles)).toBe(false)
      }
      if (arrived) break
    }
    expect(arrived).toBe(true)
    expect(sim.getSnapshot('seat-a1')?.state).toBe('standing')

    // Command self back to own chair -> routes back and sits down cleanly
    let satBackDown = false
    sim.commandWalkTo('seat-a1', { x: 3.0, z: 3.34 }, true, true)
    for (let i = 0; i < 450; i += 1) {
      sim.step(0.033, false, emptyManual, (id) => {
        if (id === 'seat-a1') satBackDown = true
      })
      if (satBackDown) break
    }
    expect(satBackDown).toBe(true)
    const finalSnap = sim.getSnapshot('seat-a1')!
    expect(finalSnap.state).toBe('seated')
    expect(finalSnap.pose).toBe('seated')
    expect(finalSnap.x).toBeCloseTo(3.0, 2)
    expect(finalSnap.z).toBeCloseTo(3.34, 2)
  })

  it('generates exactly 200 employees across 3 HQ floors and routes around central elevator core & walls', () => {
    const hqFloors = getEnterpriseHQFloors()
    expect(hqFloors).toHaveLength(3)
    const totalEmployees = hqFloors.reduce((sum, f) => sum + f.people.length, 0)
    expect(totalEmployees).toBe(200)

    const blueprints = getAllHQBlueprints()
    expect(blueprints.map((b) => b.zones.some((z) => z.kind === 'elevator'))).toEqual([true, true, true])
    expect(blueprints.map((b) => b.zones.some((z) => z.kind === 'wc_male'))).toEqual([true, true, true])
    expect(blueprints.map((b) => b.zones.some((z) => z.kind === 'wc_female'))).toEqual([true, true, true])
    expect(blueprints[2].zones.some((z) => z.kind === 'boss')).toBe(true)

    const f1 = hqFloors[0]
    const extraObstacles = extractBlueprintObstacles(blueprints[0])
    const nav = buildOfficeNavMap(f1.placements, f1.width, f1.depth, extraObstacles)
    // Walk from north elevator corridor (x=18, z=6.6) to south reception corridor (x=18, z=16.5), routing around central elevator core!
    const path = findOfficePath(nav, { x: 18.0, z: 6.6 }, { x: 18.0, z: 16.5 })
    expect(path.length).toBeGreaterThan(1)
    for (const wp of path) {
      expect(pointHitsObstacle(wp.x, wp.z, AVATAR_RADIUS - 0.03, nav.obstacles)).toBe(false)
    }
  })

  it('models 12F CAD floorplate with sculpted perimeter, 13 circular columns, all seats inside perimeter, and collision-free routing', () => {
    const bp = resolveOfficeFloorBlueprint('hq-12f', 56, 42)
    expect(bp?.floorKey).toBe('12f')
    expect(bp?.floorNumber).toBe(12)
    expect(bp?.perimeter?.length).toBeGreaterThanOrEqual(18)
    expect(bp?.pillars.filter((p) => p.circular)).toHaveLength(13)

    const f12 = getFloor12CADDataset()
    expect(f12.id).toBe('hq-12f')
    expect(f12.placements.length).toBeGreaterThan(150)

    // Ray-casting point-in-polygon check: every single 12F seat lies strictly inside the sculpted CAD perimeter
    const poly = getFloor12CADBlueprint().perimeter!
    const pointInPoly = (px: number, pz: number) => {
      let inside = false
      for (let i = 0, j = poly.length - 1; i < poly.length; j = i++) {
        const [xi, zi] = poly[i]
        const [xj, zj] = poly[j]
        const intersect = zi > pz !== zj > pz && px < ((xj - xi) * (pz - zi)) / (zj - zi) + xi
        if (intersect) inside = !inside
      }
      return inside
    }
    for (const seat of f12.placements) {
      expect(pointInPoly(seat.x, seat.y), `Seat ${seat.label} (${seat.x}, ${seat.y}) outside 12F CAD perimeter`).toBe(true)
    }

    // Verify A* routes cleanly through the open central elevator lobby AND stays strictly inside the sculpted perimeter
    const obstacles = extractBlueprintObstacles(bp)
    const nav = buildOfficeNavMap(f12.placements, f12.width, f12.depth, obstacles, bp?.perimeter)
    const directLobbyPath = findOfficePath(nav, { x: 31.2, z: 10.6 }, { x: 31.2, z: 30.2 })
    expect(directLobbyPath.length).toBeGreaterThanOrEqual(1)

    const aroundCorePath = findOfficePath(nav, { x: 17.2, z: 22.0 }, { x: 38.6, z: 17.6 })
    expect(aroundCorePath.length).toBeGreaterThan(1)
    for (const wp of aroundCorePath) {
      expect(pointHitsObstacle(wp.x, wp.z, AVATAR_RADIUS - 0.03, nav.obstacles)).toBe(false)
      expect(pointInPoly(wp.x, wp.z)).toBe(true)
    }

    // Requesting a point outside the south curtain wall snaps strictly back inside the sculpted perimeter
    const outsideSnap = findOfficePath(nav, { x: 25.0, z: 35.0 }, { x: 30.0, z: 41.2 })
    expect(pointInPoly(outsideSnap[outsideSnap.length - 1].x, outsideSnap[outsideSnap.length - 1].z)).toBe(true)
  })
})
