import {
  ArriveBehavior,
  EntityManager,
  FollowPathBehavior,
  Path,
  SeparationBehavior,
  Vector3,
  Vehicle,
} from 'yuka'
import type { AvatarPose } from './avatar-3d'
import type { ScenePlacement } from './scene-models'

export interface Point2D {
  x: number
  z: number
}

export interface ObstacleAABB {
  id: string
  minX: number
  maxX: number
  minZ: number
  maxZ: number
}

export interface SeatNavAnchors {
  seatId: string
  /** Seated hip/cushion center facing -Z monitor */
  seatX: number
  seatZ: number
  seatYaw: number
  /** Clear walkable aisle point used to stand up from / sit down into the chair */
  entryX: number
  entryZ: number
}

export interface OfficeNavMap {
  width: number
  depth: number
  cellSize: number
  cols: number
  rows: number
  blocked: Uint8Array
  obstacles: ObstacleAABB[]
  perimeter?: Array<[number, number]>
  seatAnchors: Map<string, SeatNavAnchors>
}

export const AVATAR_RADIUS = 0.25
export const WALL_MARGIN = 0.42
const GRID_CELL_SIZE = 0.25

function clamp(value: number, min: number, max: number) {
  return Math.max(min, Math.min(max, value))
}

function lerpAngle(current: number, target: number, alpha: number) {
  let diff = target - current
  while (diff > Math.PI) diff -= Math.PI * 2
  while (diff < -Math.PI) diff += Math.PI * 2
  return current + diff * alpha
}

/** Exact desk + ergonomic task chair collision footprint matching `OfficeSeatModel` */
export function buildSeatObstacle(seat: ScenePlacement): ObstacleAABB {
  return {
    id: seat.id,
    minX: seat.x - 0.61,
    maxX: seat.x + 0.61,
    minZ: seat.y - 0.51,
    maxZ: seat.y + 0.62,
  }
}

/** Exact circle-vs-AABB intersection check matching `resolveAvatarCollision` */
export function pointHitsObstacle(
  x: number,
  z: number,
  radius: number,
  obstacles: ObstacleAABB[],
  ignoreId?: string,
): boolean {
  const rSq = radius * radius
  for (let i = 0; i < obstacles.length; i += 1) {
    const o = obstacles[i]
    if (ignoreId && o.id === ignoreId) continue
    const closestX = clamp(x, o.minX, o.maxX)
    const closestZ = clamp(z, o.minZ, o.maxZ)
    const dx = x - closestX
    const dz = z - closestZ
    if (dx * dx + dz * dz < rSq) {
      return true
    }
  }
  return false
}

/** Hard circle-vs-AABB slide solver guaranteeing characters never clip into desks/chairs */
export function resolveAvatarCollision(
  x: number,
  z: number,
  radius: number,
  obstacles: ObstacleAABB[],
  floorWidth: number,
  floorDepth: number,
  ignoreId?: string,
): Point2D {
  let rx = clamp(x, WALL_MARGIN, floorWidth - WALL_MARGIN)
  let rz = clamp(z, WALL_MARGIN, floorDepth - WALL_MARGIN)

  for (let iter = 0; iter < 3; iter += 1) {
    let moved = false
    for (let i = 0; i < obstacles.length; i += 1) {
      const o = obstacles[i]
      if (ignoreId && o.id === ignoreId) continue

      const closestX = clamp(rx, o.minX, o.maxX)
      const closestZ = clamp(rz, o.minZ, o.maxZ)
      const dx = rx - closestX
      const dz = rz - closestZ
      const distSq = dx * dx + dz * dz

      if (distSq < radius * radius) {
        if (distSq > 1e-6) {
          const dist = Math.sqrt(distSq)
          const push = radius - dist + 0.004
          rx += (dx / dist) * push
          rz += (dz / dist) * push
        } else {
          // Point is strictly inside AABB: push out via minimum penetration face
          const penLeft = Math.abs(rx - (o.minX - radius))
          const penRight = Math.abs(o.maxX + radius - rx)
          const penTop = Math.abs(rz - (o.minZ - radius))
          const penBottom = Math.abs(o.maxZ + radius - rz)
          const minPen = Math.min(penLeft, penRight, penTop, penBottom)
          if (minPen === penBottom) rz = o.maxZ + radius + 0.004
          else if (minPen === penTop) rz = o.minZ - radius - 0.004
          else if (minPen === penLeft) rx = o.minX - radius - 0.004
          else rx = o.maxX + radius + 0.004
        }
        rx = clamp(rx, WALL_MARGIN, floorWidth - WALL_MARGIN)
        rz = clamp(rz, WALL_MARGIN, floorDepth - WALL_MARGIN)
        moved = true
      }
    }
    if (!moved) break
  }

  return { x: rx, z: rz }
}

function distPointToSegmentSq(px: number, pz: number, x1: number, z1: number, x2: number, z2: number): number {
  const dx = x2 - x1
  const dz = z2 - z1
  const lenSq = dx * dx + dz * dz
  if (lenSq < 1e-8) return (px - x1) * (px - x1) + (pz - z1) * (pz - z1)
  const t = clamp(((px - x1) * dx + (pz - z1) * dz) / lenSq, 0, 1)
  const cx = x1 + t * dx
  const cz = z1 + t * dz
  return (px - cx) * (px - cx) + (pz - cz) * (pz - cz)
}

export function pointInsidePerimeter(
  px: number,
  pz: number,
  perimeter: Array<[number, number]>,
  margin = 0.4,
): boolean {
  let inside = false
  const marginSq = margin * margin
  for (let i = 0, j = perimeter.length - 1; i < perimeter.length; j = i++) {
    const [xi, zi] = perimeter[i]
    const [xj, zj] = perimeter[j]
    if (margin > 0 && distPointToSegmentSq(px, pz, xj, zj, xi, zi) < marginSq) {
      return false
    }
    const intersect = zi > pz !== zj > pz && px < ((xj - xi) * (pz - zi)) / (zj - zi) + xi
    if (intersect) inside = !inside
  }
  return inside
}

function segmentClearOfObstacles(
  ax: number,
  az: number,
  bx: number,
  bz: number,
  radius: number,
  obstacles: ObstacleAABB[],
  perimeter?: Array<[number, number]>,
): boolean {
  const dist = Math.hypot(bx - ax, bz - az)
  const steps = Math.max(2, Math.ceil(dist / 0.14))
  for (let i = 1; i < steps; i += 1) {
    const t = i / steps
    const px = ax + (bx - ax) * t
    const pz = az + (bz - az) * t
    if (pointHitsObstacle(px, pz, radius, obstacles)) return false
    if (perimeter && perimeter.length >= 3 && !pointInsidePerimeter(px, pz, perimeter, radius + 0.12)) {
      return false
    }
  }
  return true
}

/** Build dynamic occupancy grid & seat anchors from live office placements + architectural obstacles */
export function buildOfficeNavMap(
  placements: ScenePlacement[],
  floorWidth: number,
  floorDepth: number,
  extraObstacles: ObstacleAABB[] = [],
  perimeter?: Array<[number, number]>,
): OfficeNavMap {
  const seats = placements.filter((p) => p.kind === 'seat')
  const obstacles = [...seats.map(buildSeatObstacle), ...extraObstacles]
  const cols = Math.max(4, Math.ceil(floorWidth / GRID_CELL_SIZE))
  const rows = Math.max(4, Math.ceil(floorDepth / GRID_CELL_SIZE))
  const blocked = new Uint8Array(cols * rows)
  const hasPerimeter = Boolean(perimeter && perimeter.length >= 3)

  for (let r = 0; r < rows; r += 1) {
    const wz = (r + 0.5) * GRID_CELL_SIZE
    for (let c = 0; c < cols; c += 1) {
      const wx = (c + 0.5) * GRID_CELL_SIZE
      if (
        wx < WALL_MARGIN ||
        wx > floorWidth - WALL_MARGIN ||
        wz < WALL_MARGIN ||
        wz > floorDepth - WALL_MARGIN ||
        pointHitsObstacle(wx, wz, AVATAR_RADIUS, obstacles) ||
        (hasPerimeter && !pointInsidePerimeter(wx, wz, perimeter!, AVATAR_RADIUS + 0.22))
      ) {
        blocked[r * cols + c] = 1
      }
    }
  }

  const seatAnchors = new Map<string, SeatNavAnchors>()
  for (const seat of seats) {
    // Seated cushion center: chair group is at z = seat.y + 0.38; sitting 0.04m forward keeps hair clear of backrest
    const seatX = seat.x
    const seatZ = seat.y + 0.34

    // Candidate clear aisle entry spots around this seat (prefer directly behind the chair)
    const candidates: Point2D[] = [
      { x: seat.x, z: seat.y + 0.96 },
      { x: seat.x - 0.96, z: seat.y + 0.38 },
      { x: seat.x + 0.96, z: seat.y + 0.38 },
      { x: seat.x - 0.88, z: seat.y + 0.92 },
      { x: seat.x + 0.88, z: seat.y + 0.92 },
      { x: seat.x, z: seat.y - 0.86 },
    ]
    let entry: Point2D | null = null
    for (const cand of candidates) {
      if (
        cand.x >= WALL_MARGIN &&
        cand.x <= floorWidth - WALL_MARGIN &&
        cand.z >= WALL_MARGIN &&
        cand.z <= floorDepth - WALL_MARGIN &&
        !pointHitsObstacle(cand.x, cand.z, AVATAR_RADIUS, obstacles)
      ) {
        entry = cand
        break
      }
    }
    if (!entry) {
      entry = resolveAvatarCollision(
        seat.x,
        seat.y + 0.96,
        AVATAR_RADIUS,
        obstacles,
        floorWidth,
        floorDepth,
      )
    }

    seatAnchors.set(seat.id, {
      seatId: seat.id,
      seatX,
      seatZ,
      seatYaw: Math.PI, // Local +Z faces -Z monitor/keyboard
      entryX: entry.x,
      entryZ: entry.z,
    })
  }

  return {
    width: floorWidth,
    depth: floorDepth,
    cellSize: GRID_CELL_SIZE,
    cols,
    rows,
    blocked,
    obstacles,
    perimeter: hasPerimeter ? perimeter : undefined,
    seatAnchors,
  }
}

function worldToCell(nav: OfficeNavMap, x: number, z: number): [number, number] {
  const c = clamp(Math.floor(x / nav.cellSize), 0, nav.cols - 1)
  const r = clamp(Math.floor(z / nav.cellSize), 0, nav.rows - 1)
  return [c, r]
}

function cellToWorld(nav: OfficeNavMap, c: number, r: number): Point2D {
  return {
    x: (c + 0.5) * nav.cellSize,
    z: (r + 0.5) * nav.cellSize,
  }
}

function findNearestFreeCell(nav: OfficeNavMap, startC: number, startR: number): [number, number] {
  if (nav.blocked[startR * nav.cols + startC] === 0) return [startC, startR]
  const maxRing = Math.max(nav.cols, nav.rows)
  for (let rad = 1; rad <= maxRing; rad += 1) {
    let bestC = -1
    let bestR = -1
    let bestDist = Infinity
    for (let dr = -rad; dr <= rad; dr += 1) {
      for (let dc = -rad; dc <= rad; dc += 1) {
        if (Math.abs(dr) !== rad && Math.abs(dc) !== rad) continue
        const r = startR + dr
        const c = startC + dc
        if (r < 0 || r >= nav.rows || c < 0 || c >= nav.cols) continue
        if (nav.blocked[r * nav.cols + c] === 0) {
          const d = dr * dr + dc * dc
          if (d < bestDist) {
            bestDist = d
            bestC = c
            bestR = r
          }
        }
      }
    }
    if (bestC >= 0) return [bestC, bestR]
  }
  return [startC, startR]
}

export function findNearestWalkablePoint(nav: OfficeNavMap, x: number, z: number): Point2D {
  const clampedX = clamp(x, WALL_MARGIN, nav.width - WALL_MARGIN)
  const clampedZ = clamp(z, WALL_MARGIN, nav.depth - WALL_MARGIN)
  const insidePerim = !nav.perimeter || pointInsidePerimeter(clampedX, clampedZ, nav.perimeter, AVATAR_RADIUS + 0.2)
  if (insidePerim && !pointHitsObstacle(clampedX, clampedZ, AVATAR_RADIUS, nav.obstacles)) {
    return { x: clampedX, z: clampedZ }
  }
  const [c, r] = worldToCell(nav, clampedX, clampedZ)
  const [fc, fr] = findNearestFreeCell(nav, c, r)
  return cellToWorld(nav, fc, fr)
}

const DIRS_8: ReadonlyArray<[number, number, number]> = [
  [1, 0, 1],
  [-1, 0, 1],
  [0, 1, 1],
  [0, -1, 1],
  [1, 1, Math.SQRT2],
  [1, -1, Math.SQRT2],
  [-1, 1, Math.SQRT2],
  [-1, -1, Math.SQRT2],
]

/** 8-directional A* pathfinder with no-corner-cutting + line-of-sight string-pulling */
export function findOfficePath(nav: OfficeNavMap, start: Point2D, goal: Point2D): Point2D[] {
  const safeStart = findNearestWalkablePoint(nav, start.x, start.z)
  const safeGoal = findNearestWalkablePoint(nav, goal.x, goal.z)

  if (
    Math.hypot(safeGoal.x - safeStart.x, safeGoal.z - safeStart.z) < 0.2 ||
    segmentClearOfObstacles(
      safeStart.x,
      safeStart.z,
      safeGoal.x,
      safeGoal.z,
      AVATAR_RADIUS,
      nav.obstacles,
      nav.perimeter,
    )
  ) {
    return [safeGoal]
  }

  const [sc, sr] = findNearestFreeCell(nav, ...worldToCell(nav, safeStart.x, safeStart.z))
  const [gc, gr] = findNearestFreeCell(nav, ...worldToCell(nav, safeGoal.x, safeGoal.z))
  const total = nav.cols * nav.rows
  const startIdx = sr * nav.cols + sc
  const goalIdx = gr * nav.cols + gc

  if (startIdx === goalIdx) return [safeGoal]

  const gScore = new Float32Array(total).fill(Infinity)
  const fScore = new Float32Array(total).fill(Infinity)
  const cameFrom = new Int32Array(total).fill(-1)
  const closed = new Uint8Array(total)
  const inOpen = new Uint8Array(total)
  const openList: number[] = [startIdx]

  gScore[startIdx] = 0
  fScore[startIdx] = Math.hypot(gc - sc, gr - sr)
  inOpen[startIdx] = 1

  let found = false
  let expanded = 0
  const maxExpand = Math.min(total, 6500)

  while (openList.length > 0 && expanded < maxExpand) {
    let bestPos = 0
    let bestF = fScore[openList[0]]
    for (let i = 1; i < openList.length; i += 1) {
      const f = fScore[openList[i]]
      if (f < bestF) {
        bestF = f
        bestPos = i
      }
    }
    const curr = openList[bestPos]
    openList[bestPos] = openList[openList.length - 1]
    openList.pop()
    inOpen[curr] = 0

    if (curr === goalIdx) {
      found = true
      break
    }

    closed[curr] = 1
    expanded += 1
    const cr = Math.floor(curr / nav.cols)
    const cc = curr - cr * nav.cols

    for (let d = 0; d < DIRS_8.length; d += 1) {
      const [dc, dr, cost] = DIRS_8[d]
      const nc = cc + dc
      const nr = cr + dr
      if (nc < 0 || nc >= nav.cols || nr < 0 || nr >= nav.rows) continue
      const nIdx = nr * nav.cols + nc
      if (closed[nIdx] || nav.blocked[nIdx]) continue

      // Prevent diagonal corner-cutting across desk corners
      if (dc !== 0 && dr !== 0) {
        if (nav.blocked[cr * nav.cols + nc] || nav.blocked[nr * nav.cols + cc]) continue
      }

      const tentativeG = gScore[curr] + cost
      if (tentativeG < gScore[nIdx]) {
        cameFrom[nIdx] = curr
        gScore[nIdx] = tentativeG
        fScore[nIdx] = tentativeG + Math.hypot(gc - nc, gr - nr)
        if (!inOpen[nIdx]) {
          openList.push(nIdx)
          inOpen[nIdx] = 1
        }
      }
    }
  }

  if (!found) {
    return [safeGoal]
  }

  const rawPoints: Point2D[] = []
  let trace = goalIdx
  while (trace !== -1 && trace !== startIdx) {
    const r = Math.floor(trace / nav.cols)
    const c = trace - r * nav.cols
    rawPoints.push(cellToWorld(nav, c, r))
    trace = cameFrom[trace]
  }
  rawPoints.reverse()
  if (rawPoints.length > 0) {
    rawPoints[rawPoints.length - 1] = safeGoal
  } else {
    rawPoints.push(safeGoal)
  }

  // Line-of-sight string-pulling to smooth out stair-stepped grid points
  const smoothed: Point2D[] = []
  let anchor = safeStart
  let idx = 0
  while (idx < rawPoints.length) {
    let farthest = idx
    for (let look = rawPoints.length - 1; look > idx; look -= 1) {
      if (
        segmentClearOfObstacles(
          anchor.x,
          anchor.z,
          rawPoints[look].x,
          rawPoints[look].z,
          AVATAR_RADIUS + 0.02,
          nav.obstacles,
          nav.perimeter,
        )
      ) {
        farthest = look
        break
      }
    }
    smoothed.push(rawPoints[farthest])
    anchor = rawPoints[farthest]
    idx = farthest + 1
  }

  return smoothed
}

export function pickWalkableRoamTarget(
  nav: OfficeNavMap,
  nearPoint?: Point2D,
  maxRadius?: number,
): Point2D {
  const candidates: Point2D[] = []
  for (let attempt = 0; attempt < 28; attempt += 1) {
    const rx = nearPoint && maxRadius
      ? clamp(nearPoint.x + (Math.random() - 0.5) * maxRadius * 2, WALL_MARGIN + 0.2, nav.width - WALL_MARGIN - 0.2)
      : WALL_MARGIN + 0.35 + Math.random() * Math.max(0.5, nav.width - WALL_MARGIN * 2 - 0.7)
    const rz = nearPoint && maxRadius
      ? clamp(nearPoint.z + (Math.random() - 0.5) * maxRadius * 2, WALL_MARGIN + 0.2, nav.depth - WALL_MARGIN - 0.2)
      : WALL_MARGIN + 0.35 + Math.random() * Math.max(0.5, nav.depth - WALL_MARGIN * 2 - 0.7)
    if (!pointHitsObstacle(rx, rz, AVATAR_RADIUS + 0.08, nav.obstacles)) {
      return { x: rx, z: rz }
    }
    candidates.push({ x: rx, z: rz })
  }
  const fallback = candidates[0] ?? { x: nav.width * 0.5, z: nav.depth * 0.5 }
  return findNearestWalkablePoint(nav, fallback.x, fallback.z)
}

export type AgentLifecycleState =
  | 'seated'
  | 'standing_up'
  | 'walking'
  | 'sitting_down'
  | 'standing'

export interface OfficeSimAgentInit {
  seatId: string
  userId: string
  isSelf: boolean
  active: boolean
}

export interface OfficeSimAgentSnapshot {
  seatId: string
  x: number
  z: number
  yaw: number
  pose: AvatarPose
  state: AgentLifecycleState
}

interface InternalSimAgent {
  seatId: string
  userId: string
  isSelf: boolean
  active: boolean
  vehicle: Vehicle
  followPath: FollowPathBehavior
  arrive: ArriveBehavior
  separation: SeparationBehavior
  state: AgentLifecycleState
  x: number
  z: number
  yaw: number
  transitionT: number
  fromX: number
  fromZ: number
  pendingGoal: Point2D | null
  pendingSitAtHome: boolean
  hasExternalTarget: boolean
  nextRoamAt: number
}

/**
 * Yuka.js Steering + Dynamic 2D Grid A* Office Simulation:
 * - Drives all employees with Yuka `Vehicle` + `FollowPathBehavior` + `ArriveBehavior` + `SeparationBehavior`
 * - Routes cleanly around every desk/chair obstacle via 8-way A* + string-pulling
 * - Orchestrates smooth `seated ↔ standing_up ↔ walking ↔ sitting_down` posture lifecycles
 */
export class OfficeYukaSimulation {
  private readonly entityManager = new EntityManager()
  private readonly agents = new Map<string, InternalSimAgent>()
  private nav: OfficeNavMap
  private elapsedSec = 0

  constructor(nav: OfficeNavMap) {
    this.nav = nav
  }

  setNavMap(nav: OfficeNavMap) {
    this.nav = nav
    // Keep seated agents aligned if seat moved in editor, and ensure walkers stay collision-free
    for (const agent of this.agents.values()) {
      const anchor = nav.seatAnchors.get(agent.seatId)
      if (!anchor) continue
      if (agent.state === 'seated') {
        agent.x = anchor.seatX
        agent.z = anchor.seatZ
        agent.yaw = anchor.seatYaw
        agent.vehicle.position.set(anchor.seatX, 0, anchor.seatZ)
      } else if (agent.state === 'walking' || agent.state === 'standing') {
        const safe = resolveAvatarCollision(
          agent.x,
          agent.z,
          AVATAR_RADIUS,
          nav.obstacles,
          nav.width,
          nav.depth,
        )
        agent.x = safe.x
        agent.z = safe.z
        agent.vehicle.position.set(safe.x, 0, safe.z)
      }
    }
  }

  syncAgents(inits: OfficeSimAgentInit[]) {
    const keepIds = new Set(inits.map((a) => a.seatId))
    for (const [id, existing] of this.agents.entries()) {
      if (!keepIds.has(id)) {
        this.entityManager.remove(existing.vehicle)
        this.agents.delete(id)
      }
    }

    inits.forEach((init, idx) => {
      const existing = this.agents.get(init.seatId)
      if (existing) {
        existing.isSelf = init.isSelf
        existing.active = init.active
        existing.userId = init.userId
        return
      }

      const anchor = this.nav.seatAnchors.get(init.seatId)
      const startX = anchor?.seatX ?? this.nav.width * 0.5
      const startZ = anchor?.seatZ ?? this.nav.depth * 0.5
      const startYaw = anchor?.seatYaw ?? Math.PI

      const vehicle = new Vehicle()
      vehicle.name = init.seatId
      vehicle.position.set(startX, 0, startZ)
      vehicle.boundingRadius = AVATAR_RADIUS
      vehicle.neighborhoodRadius = 1.05
      vehicle.updateNeighborhood = true
      vehicle.maxSpeed = init.isSelf ? 2.6 : 1.35
      vehicle.maxForce = 7.5
      vehicle.updateOrientation = false // We smooth yaw manually on XZ plane

      const path = new Path()
      const followPath = new FollowPathBehavior(path, 0.34)
      followPath.weight = 1.6
      followPath.active = false

      const arrive = new ArriveBehavior(new Vector3(startX, 0, startZ), 1.8, 0.08)
      arrive.weight = 1.45
      arrive.active = false

      const separation = new SeparationBehavior()
      separation.weight = 1.4
      separation.active = false

      vehicle.steering.add(followPath)
      vehicle.steering.add(arrive)
      vehicle.steering.add(separation)
      this.entityManager.add(vehicle)

      const agent: InternalSimAgent = {
        seatId: init.seatId,
        userId: init.userId,
        isSelf: init.isSelf,
        active: init.active,
        vehicle,
        followPath,
        arrive,
        separation,
        state: anchor ? 'seated' : 'standing',
        x: startX,
        z: startZ,
        yaw: startYaw,
        transitionT: 0,
        fromX: startX,
        fromZ: startZ,
        pendingGoal: null,
        pendingSitAtHome: false,
        hasExternalTarget: false,
        // Stagger roaming so employees naturally stay seated working, then take turns strolling
        nextRoamAt: this.elapsedSec + 3.5 + ((idx * 2.3) % 8.5),
      }
      this.agents.set(init.seatId, agent)
    })
  }

  /** Command an agent to walk cleanly around desks to a world point (or sit back at home seat) */
  commandWalkTo(seatId: string, goal: Point2D, sitAtHome = false, isExternal = false) {
    const agent = this.agents.get(seatId)
    if (!agent) return
    const anchor = this.nav.seatAnchors.get(seatId)
    const targetPoint =
      sitAtHome && anchor
        ? { x: anchor.entryX, z: anchor.entryZ }
        : findNearestWalkablePoint(this.nav, goal.x, goal.z)

    agent.hasExternalTarget = isExternal
    agent.pendingSitAtHome = sitAtHome

    if (agent.state === 'seated' || agent.state === 'sitting_down') {
      // Already seated at home and asked to sit at home: no-op
      if (sitAtHome && agent.state === 'seated') {
        agent.pendingGoal = null
        agent.hasExternalTarget = false
        return
      }
      agent.state = 'standing_up'
      agent.transitionT = 0
      agent.fromX = agent.x
      agent.fromZ = agent.z
      agent.pendingGoal = targetPoint
      this.disableSteering(agent)
      return
    }

    if (agent.state === 'standing_up') {
      agent.pendingGoal = targetPoint
      return
    }

    this.beginYukaWalk(agent, targetPoint)
  }

  /** Command all roaming agents back to their seats when roaming is paused */
  returnNonExternalToSeats() {
    for (const agent of this.agents.values()) {
      if (agent.hasExternalTarget) continue
      const anchor = this.nav.seatAnchors.get(agent.seatId)
      if (!anchor) continue
      if (agent.state !== 'seated' && agent.state !== 'sitting_down') {
        this.commandWalkTo(agent.seatId, { x: anchor.entryX, z: anchor.entryZ }, true, false)
      }
    }
  }

  /** Direct collision-safe manual movement for WASD or pointer drag */
  applyManualMove(
    seatId: string,
    targetX: number,
    targetZ: number,
    delta: number,
    snapToSeatIfNear = false,
  ): boolean {
    const agent = this.agents.get(seatId)
    if (!agent) return false
    const anchor = this.nav.seatAnchors.get(seatId)

    // Check if dragged/released directly onto own seat -> snap smoothly into chair
    if (
      snapToSeatIfNear &&
      anchor &&
      Math.hypot(targetX - anchor.seatX, targetZ - anchor.seatZ) < 0.72
    ) {
      agent.state = 'sitting_down'
      agent.transitionT = 0
      agent.fromX = agent.x
      agent.fromZ = agent.z
      agent.pendingGoal = null
      agent.pendingSitAtHome = false
      agent.hasExternalTarget = false
      this.disableSteering(agent)
      return false
    }

    // If seated and user presses WASD / starts dragging, smoothly pop to entry aisle first
    if (agent.state === 'seated' && anchor) {
      agent.x = anchor.entryX
      agent.z = anchor.entryZ
    }

    const safe = resolveAvatarCollision(
      targetX,
      targetZ,
      AVATAR_RADIUS,
      this.nav.obstacles,
      this.nav.width,
      this.nav.depth,
    )
    const dx = safe.x - agent.x
    const dz = safe.z - agent.z
    const dist = Math.hypot(dx, dz)

    if (dist > 0.01) {
      agent.yaw = lerpAngle(agent.yaw, Math.atan2(dx, dz), Math.min(1, delta * 14))
    }

    agent.x = safe.x
    agent.z = safe.z
    agent.vehicle.position.set(safe.x, 0, safe.z)
    agent.vehicle.velocity.set(0, 0, 0)
    agent.state = dist > 0.01 ? 'walking' : 'standing'
    agent.pendingGoal = null
    agent.pendingSitAtHome = false
    agent.hasExternalTarget = false
    this.disableSteering(agent)
    return dist > 0.01
  }

  /** Step Yuka EntityManager + seat/stand/walk state machines for one frame */
  step(
    deltaRaw: number,
    roamEnabled: boolean,
    manualControlledIds: ReadonlySet<string>,
    onExternalArrived?: (seatId: string) => void,
  ) {
    const delta = Math.min(deltaRaw, 0.06)
    this.elapsedSec += delta

    // 1. Pre-step: schedule transitions & roaming decisions
    for (const agent of this.agents.values()) {
      if (manualControlledIds.has(agent.seatId)) {
        agent.vehicle.active = false
        continue
      }

      const anchor = this.nav.seatAnchors.get(agent.seatId)

      if (agent.state === 'standing_up') {
        agent.vehicle.active = false
        agent.transitionT = Math.min(1, agent.transitionT + delta / 0.28)
        const targetX = anchor?.entryX ?? agent.fromX
        const targetZ = anchor?.entryZ ?? agent.fromZ
        const ease = 1 - Math.pow(1 - agent.transitionT, 2)
        agent.x = agent.fromX + (targetX - agent.fromX) * ease
        agent.z = agent.fromZ + (targetZ - agent.fromZ) * ease
        agent.vehicle.position.set(agent.x, 0, agent.z)
        if (Math.hypot(targetX - agent.fromX, targetZ - agent.fromZ) > 0.02) {
          agent.yaw = lerpAngle(
            agent.yaw,
            Math.atan2(targetX - agent.fromX, targetZ - agent.fromZ),
            Math.min(1, delta * 12),
          )
        }
        if (agent.transitionT >= 1) {
          const nextGoal = agent.pendingGoal
          agent.pendingGoal = null
          if (nextGoal) {
            this.beginYukaWalk(agent, nextGoal)
          } else {
            agent.state = 'standing'
          }
        }
        continue
      }

      if (agent.state === 'sitting_down') {
        agent.vehicle.active = false
        agent.transitionT = Math.min(1, agent.transitionT + delta / 0.34)
        const seatX = anchor?.seatX ?? agent.x
        const seatZ = anchor?.seatZ ?? agent.z
        const seatYaw = anchor?.seatYaw ?? Math.PI
        const ease = 1 - Math.pow(1 - agent.transitionT, 3)
        agent.x = agent.fromX + (seatX - agent.fromX) * ease
        agent.z = agent.fromZ + (seatZ - agent.fromZ) * ease
        agent.yaw = lerpAngle(agent.yaw, seatYaw, Math.min(1, delta * 11))
        agent.vehicle.position.set(agent.x, 0, agent.z)
        if (agent.transitionT >= 1) {
          agent.state = 'seated'
          agent.x = seatX
          agent.z = seatZ
          agent.yaw = seatYaw
          agent.nextRoamAt = this.elapsedSec + 7 + Math.random() * 7
          if (agent.hasExternalTarget) {
            agent.hasExternalTarget = false
            onExternalArrived?.(agent.seatId)
          }
        }
        continue
      }

      if (agent.state === 'walking') {
        agent.vehicle.active = true
        agent.vehicle.maxSpeed = agent.hasExternalTarget ? 2.75 : agent.active ? 1.45 : 1.15
        continue
      }

      // Seated or Standing idle
      agent.vehicle.active = false
      if (roamEnabled && !agent.hasExternalTarget && this.elapsedSec >= agent.nextRoamAt) {
        if (agent.state === 'standing' && anchor && Math.random() < 0.65) {
          // Walk back to own chair and sit down!
          this.commandWalkTo(agent.seatId, { x: anchor.entryX, z: anchor.entryZ }, true, false)
        } else {
          // Cap simultaneous autonomous walkers for 60fps smoothness on 60-72 person HQ floors
          let activeWalkers = 0
          for (const other of this.agents.values()) {
            if (other.state === 'walking' || other.state === 'standing_up') activeWalkers += 1
          }
          if (activeWalkers < 12) {
            const roamTarget = pickWalkableRoamTarget(
              this.nav,
              anchor ? { x: anchor.entryX, z: anchor.entryZ } : undefined,
              agent.active ? 7.5 : 4.2,
            )
            this.commandWalkTo(agent.seatId, roamTarget, false, false)
          } else {
            agent.nextRoamAt = this.elapsedSec + 2.5 + Math.random() * 3.5
          }
        }
      }
    }

    // 2. Step Yuka steering simulation for all active walking vehicles!
    this.entityManager.update(delta)

    // 3. Post-step: enforce hard AABB collision boundary, update facing yaw, and detect arrivals
    for (const agent of this.agents.values()) {
      if (agent.state !== 'walking' || manualControlledIds.has(agent.seatId)) continue

      const safe = resolveAvatarCollision(
        agent.vehicle.position.x,
        agent.vehicle.position.z,
        AVATAR_RADIUS,
        this.nav.obstacles,
        this.nav.width,
        this.nav.depth,
      )
      agent.x = safe.x
      agent.z = safe.z
      agent.vehicle.position.set(safe.x, 0, safe.z)

      const vx = agent.vehicle.velocity.x
      const vz = agent.vehicle.velocity.z
      if (Math.hypot(vx, vz) > 0.08) {
        agent.yaw = lerpAngle(agent.yaw, Math.atan2(vx, vz), Math.min(1, delta * 10))
      }

      const goal = agent.arrive.target
      const distToGoal = Math.hypot(goal.x - agent.x, goal.z - agent.z)
      if (distToGoal < 0.24) {
        this.disableSteering(agent)
        if (agent.pendingSitAtHome && this.nav.seatAnchors.has(agent.seatId)) {
          agent.pendingSitAtHome = false
          agent.state = 'sitting_down'
          agent.transitionT = 0
          agent.fromX = agent.x
          agent.fromZ = agent.z
        } else {
          agent.state = 'standing'
          agent.nextRoamAt = this.elapsedSec + 3.5 + Math.random() * 4.5
          if (agent.hasExternalTarget) {
            agent.hasExternalTarget = false
            onExternalArrived?.(agent.seatId)
          }
        }
      }
    }
  }

  getSnapshot(seatId: string): OfficeSimAgentSnapshot | undefined {
    const a = this.agents.get(seatId)
    if (!a) return undefined
    let pose: AvatarPose = 'standing'
    if (a.state === 'seated' || (a.state === 'sitting_down' && a.transitionT > 0.45)) {
      pose = 'seated'
    } else if (a.state === 'walking' || a.state === 'standing_up' || a.state === 'sitting_down') {
      pose = 'walking'
    }
    return {
      seatId: a.seatId,
      x: a.x,
      z: a.z,
      yaw: a.yaw,
      pose,
      state: a.state,
    }
  }

  private beginYukaWalk(agent: InternalSimAgent, goal: Point2D) {
    const waypoints = findOfficePath(this.nav, { x: agent.x, z: agent.z }, goal)
    const path = new Path()
    for (const wp of waypoints) {
      path.add(new Vector3(wp.x, 0, wp.z))
    }
    const last = waypoints[waypoints.length - 1] ?? goal
    agent.followPath.path = path
    agent.followPath.active = waypoints.length > 1
    agent.arrive.target.set(last.x, 0, last.z)
    agent.arrive.active = true
    agent.separation.active = true
    agent.vehicle.position.set(agent.x, 0, agent.z)
    agent.vehicle.active = true
    agent.state = 'walking'
  }

  private disableSteering(agent: InternalSimAgent) {
    agent.followPath.active = false
    agent.arrive.active = false
    agent.separation.active = false
    agent.vehicle.velocity.set(0, 0, 0)
    agent.vehicle.active = false
  }
}
