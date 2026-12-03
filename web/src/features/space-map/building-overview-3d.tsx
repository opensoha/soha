import { Edges, Html } from '@react-three/drei'
import { useFrame } from '@react-three/fiber'
import { useEffect, useMemo, useRef, useState } from 'react'
import { Color, MathUtils, Object3D } from 'three'
import type { CanvasTexture, Group, InstancedMesh } from 'three'
import {
  HQ_DEPTH,
  HQ_WIDTH,
  getAllHQBlueprints,
  type HQFloorDataset,
  type OfficeFloorBlueprint,
} from './office-building'
import { ZoneBadgeSprite } from './office-building-3d'
import type { SpaceThemePalette } from './r3f-theme'

const OVERVIEW_OUTFIT_PALETTE = [
  '#3b82f6',
  '#10b981',
  '#8b5cf6',
  '#f59e0b',
  '#ec4899',
  '#06b6d4',
  '#6366f1',
  '#f97316',
]
const OVERVIEW_SKIN_PALETTE = ['#fde2c8', '#f7cfa8', '#ffead4', '#ecc49c']
const OVERVIEW_HAIR_PALETTE = ['#1e293b', '#3b2416', '#4a2c2a', '#2d3748', '#5c3d2e', '#312e81']

// Open obstacle-free corridor loops circling the central elevator core on every 36×24 HQ floor
const CORRIDOR_LOOPS: ReadonlyArray<ReadonlyArray<[number, number]>> = [
  [
    [14.8, 7.2],
    [21.2, 7.2],
    [21.2, 16.5],
    [14.8, 16.5],
  ],
  [
    [8.3, 7.2],
    [15.0, 7.2],
    [15.0, 16.5],
    [8.3, 16.5],
  ],
  [
    [21.2, 7.2],
    [33.5, 7.2],
    [33.5, 16.8],
    [21.2, 16.8],
  ],
  [
    [8.4, 16.6],
    [21.4, 16.6],
    [21.4, 17.8],
    [8.4, 17.8],
  ],
]

interface OverviewWalkerSpec {
  idx: number
  homeX: number
  homeZ: number
  loop: ReadonlyArray<[number, number]>
  speed: number
  phase: number
}

function sampleLoop(loop: ReadonlyArray<[number, number]>, progress: number) {
  const n = loop.length
  const scaled = ((progress % 1) + 1) % 1 * n
  const i0 = Math.floor(scaled) % n
  const i1 = (i0 + 1) % n
  const f = scaled - Math.floor(scaled)
  const [x0, z0] = loop[i0]
  const [x1, z1] = loop[i1]
  return {
    x: x0 + (x1 - x0) * f,
    z: z0 + (z1 - z0) * f,
    heading: Math.atan2(x1 - x0, z1 - z0),
  }
}

function hashSeatIdx(id: string) {
  let h = 2166136261
  for (let i = 0; i < id.length; i += 1) {
    h ^= id.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return Math.abs(h)
}

function FloorSlice({
  floor,
  blueprint,
  targetY,
  theme,
  motion,
  roamEnabled,
  screenTexture,
  hovered,
  onHover,
  onSelectFloor,
}: {
  floor: HQFloorDataset
  blueprint: OfficeFloorBlueprint
  targetY: number
  theme: SpaceThemePalette
  motion: boolean
  roamEnabled: boolean
  screenTexture?: CanvasTexture
  hovered: boolean
  onHover: (id: string | null) => void
  onSelectFloor: (floorId: string) => void
}) {
  const groupRef = useRef<Group>(null)
  const desksRef = useRef<InstancedMesh>(null)
  const monitorsRef = useRef<InstancedMesh>(null)
  const torsosRef = useRef<InstancedMesh>(null)
  const headsRef = useRef<InstancedMesh>(null)
  const hairsRef = useRef<InstancedMesh>(null)
  const halosRef = useRef<InstancedMesh>(null)
  const dummyRef = useRef(new Object3D())

  const seats = useMemo(
    () => floor.placements.filter((p) => p.kind === 'seat'),
    [floor.placements],
  )
  const occupiedSeats = useMemo(() => seats.filter((s) => Boolean(s.userId)), [seats])

  // Select ~14 active colleagues per floor to walk live along real corridors in Building Overview
  const walkers = useMemo<OverviewWalkerSpec[]>(() => {
    const result: OverviewWalkerSpec[] = []
    occupiedSeats.forEach((seat, idx) => {
      if (seat.activity !== 'active') return
      const seed = hashSeatIdx(seat.userId ?? seat.id)
      if (seed % 5 !== 0 && result.length >= 14) return
      if (result.length < 14 && (seed % 4 === 0 || idx % 5 === 0)) {
        result.push({
          idx,
          homeX: seat.x,
          homeZ: seat.y + 0.34,
          loop: CORRIDOR_LOOPS[result.length % CORRIDOR_LOOPS.length],
          speed: 0.036 + (seed % 18) * 0.0016,
          phase: (seed % 100) / 100,
        })
      }
    })
    return result
  }, [occupiedSeats])

  useEffect(() => {
    const dummy = dummyRef.current
    if (desksRef.current) {
      seats.forEach((seat, idx) => {
        // Auto-join side-by-side desks into continuous bench rows
        let leftDist = Infinity
        let rightDist = Infinity
        for (let j = 0; j < seats.length; j += 1) {
          if (idx === j) continue
          const o = seats[j]
          if (Math.abs(o.y - seat.y) > 0.2) continue
          const dx = o.x - seat.x
          if (dx < 0 && -dx < leftDist) leftDist = -dx
          if (dx > 0 && dx < rightDist) rightDist = dx
        }
        const leftHalf = leftDist <= 2.35 ? leftDist * 0.5 : 0.58
        const rightHalf = rightDist <= 2.35 ? rightDist * 0.5 : 0.58
        const benchW = Math.max(1.12, leftHalf + rightHalf)
        const offsetX = (rightHalf - leftHalf) * 0.5

        dummy.position.set(seat.x + offsetX, 0.48, seat.y - 0.1)
        dummy.rotation.set(0, 0, 0)
        dummy.scale.set(benchW, 0.08, 0.62)
        dummy.updateMatrix()
        desksRef.current!.setMatrixAt(idx, dummy.matrix)
      })
      desksRef.current.instanceMatrix.needsUpdate = true
    }

    if (monitorsRef.current) {
      seats.forEach((seat, idx) => {
        dummy.position.set(seat.x, 0.72, seat.y - 0.28)
        dummy.rotation.set(0, 0, 0)
        dummy.scale.set(0.56, 0.32, 0.04)
        dummy.updateMatrix()
        monitorsRef.current!.setMatrixAt(idx, dummy.matrix)
      })
      monitorsRef.current.instanceMatrix.needsUpdate = true
    }

    if (torsosRef.current && headsRef.current && hairsRef.current && halosRef.current) {
      const activeCol = new Color(theme.success)
      const idleCol = new Color(theme.primary)
      const mutedCol = new Color('#94a3b8')
      const tmpColor = new Color()

      occupiedSeats.forEach((seat, idx) => {
        const seed = hashSeatIdx(seat.userId ?? seat.id)
        const ax = seat.x
        const az = seat.y + 0.34

        // Seated chibi outfit torso
        dummy.position.set(ax, 0.56, az)
        dummy.rotation.set(-0.08, 0, 0)
        dummy.scale.set(1, 1, 1)
        dummy.updateMatrix()
        torsosRef.current!.setMatrixAt(idx, dummy.matrix)
        tmpColor.set(OVERVIEW_OUTFIT_PALETTE[seed % OVERVIEW_OUTFIT_PALETTE.length])
        torsosRef.current!.setColorAt(idx, tmpColor)

        // Warm skin-tone head
        dummy.position.set(ax, 0.94, az - 0.02)
        dummy.rotation.set(0, 0, 0)
        dummy.scale.set(1, 1, 1)
        dummy.updateMatrix()
        headsRef.current!.setMatrixAt(idx, dummy.matrix)
        tmpColor.set(OVERVIEW_SKIN_PALETTE[seed % OVERVIEW_SKIN_PALETTE.length])
        headsRef.current!.setColorAt(idx, tmpColor)

        // Stylized hair crown
        dummy.position.set(ax, 0.98, az + 0.01)
        dummy.rotation.set(0.18, 0, 0)
        dummy.scale.set(1, 1, 1)
        dummy.updateMatrix()
        hairsRef.current!.setMatrixAt(idx, dummy.matrix)
        tmpColor.set(OVERVIEW_HAIR_PALETTE[seed % OVERVIEW_HAIR_PALETTE.length])
        hairsRef.current!.setColorAt(idx, tmpColor)

        // Activity status ring at seat base
        dummy.position.set(ax, 0.04, az)
        dummy.rotation.set(-Math.PI / 2, 0, 0)
        dummy.scale.set(1, 1, 1)
        dummy.updateMatrix()
        halosRef.current!.setMatrixAt(idx, dummy.matrix)
        const haloCol =
          seat.activity === 'active'
            ? activeCol
            : seat.activity === 'inactive'
              ? idleCol
              : mutedCol
        halosRef.current!.setColorAt(idx, haloCol)
      })

      for (const mesh of [torsosRef.current, headsRef.current, hairsRef.current, halosRef.current]) {
        mesh.instanceMatrix.needsUpdate = true
        if (mesh.instanceColor) mesh.instanceColor.needsUpdate = true
      }
    }
  }, [seats, occupiedSeats, theme.primary, theme.success])

  useFrame(({ clock }, rawDelta) => {
    if (!groupRef.current) return
    const dt = Math.min(rawDelta, 0.06)
    const yGoal = targetY + (hovered ? 0.28 : 0)
    groupRef.current.position.y = motion
      ? MathUtils.lerp(groupRef.current.position.y, yGoal, Math.min(1, dt * 8))
      : yGoal

    if (!motion || walkers.length === 0) return
    const torsos = torsosRef.current
    const heads = headsRef.current
    const hairs = hairsRef.current
    const halos = halosRef.current
    if (!torsos || !heads || !hairs || !halos) return

    const t = clock.getElapsedTime()
    const dummy = dummyRef.current

    for (const w of walkers) {
      if (!roamEnabled) {
        dummy.position.set(w.homeX, 0.56, w.homeZ)
        dummy.rotation.set(-0.08, 0, 0)
        dummy.scale.set(1, 1, 1)
        dummy.updateMatrix()
        torsos.setMatrixAt(w.idx, dummy.matrix)

        dummy.position.set(w.homeX, 0.94, w.homeZ - 0.02)
        dummy.rotation.set(0, 0, 0)
        dummy.updateMatrix()
        heads.setMatrixAt(w.idx, dummy.matrix)

        dummy.position.set(w.homeX, 0.98, w.homeZ + 0.01)
        dummy.rotation.set(0.18, 0, 0)
        dummy.updateMatrix()
        hairs.setMatrixAt(w.idx, dummy.matrix)

        dummy.position.set(w.homeX, 0.04, w.homeZ)
        dummy.rotation.set(-Math.PI / 2, 0, 0)
        dummy.updateMatrix()
        halos.setMatrixAt(w.idx, dummy.matrix)
        continue
      }

      const pos = sampleLoop(w.loop, w.phase + t * w.speed)
      const strideBob = Math.abs(Math.sin(t * 8.5 + w.phase * 12)) * 0.085
      const tilt = Math.sin(t * 8.5 + w.phase * 12) * 0.09

      // Standing & walking chibi torso
      dummy.position.set(pos.x, 0.64 + strideBob, pos.z)
      dummy.rotation.set(0.06, pos.heading, tilt)
      dummy.scale.set(1, 1.08, 1)
      dummy.updateMatrix()
      torsos.setMatrixAt(w.idx, dummy.matrix)

      // Head with joyful stride bob
      dummy.position.set(pos.x, 1.05 + strideBob, pos.z)
      dummy.rotation.set(0, pos.heading, 0)
      dummy.scale.set(1, 1, 1)
      dummy.updateMatrix()
      heads.setMatrixAt(w.idx, dummy.matrix)

      // Hair crown tracking head
      dummy.position.set(pos.x, 1.09 + strideBob, pos.z)
      dummy.rotation.set(0.16, pos.heading, 0)
      dummy.updateMatrix()
      hairs.setMatrixAt(w.idx, dummy.matrix)

      // Live walking halo trailing on the corridor floor
      const pulse = 1.05 + 0.16 * Math.sin(t * 4.5 + w.phase * 10)
      dummy.position.set(pos.x, 0.04, pos.z)
      dummy.rotation.set(-Math.PI / 2, 0, 0)
      dummy.scale.set(pulse, pulse, 1)
      dummy.updateMatrix()
      halos.setMatrixAt(w.idx, dummy.matrix)
    }

    torsos.instanceMatrix.needsUpdate = true
    heads.instanceMatrix.needsUpdate = true
    hairs.instanceMatrix.needsUpdate = true
    halos.instanceMatrix.needsUpdate = true
  })

  const activeCount = floor.people.filter((p) => p.activity === 'active').length

  return (
    <group
      ref={groupRef}
      position={[0, targetY, 0]}
      onClick={(e) => {
        e.stopPropagation()
        onSelectFloor(floor.id)
      }}
      onPointerOver={(e) => {
        e.stopPropagation()
        onHover(floor.id)
      }}
      onPointerOut={(e) => {
        e.stopPropagation()
        onHover(null)
      }}
    >
      {/* Architectural structural floor slab */}
      <mesh position={[HQ_WIDTH / 2, -0.14, HQ_DEPTH / 2]} receiveShadow>
        <boxGeometry args={[HQ_WIDTH + 0.5, 0.28, HQ_DEPTH + 0.5]} />
        <meshStandardMaterial
          color={hovered ? theme.officeFloorEdge : theme.officeFloorTop}
          roughness={0.62}
          metalness={0.08}
        />
        <Edges
          threshold={15}
          color={hovered ? theme.primary : theme.officeWallCurb}
          scale={1.001}
        />
      </mesh>

      {/* Subtle glass perimeter facade trim */}
      <mesh position={[HQ_WIDTH / 2, 0.75, HQ_DEPTH + 0.2]}>
        <boxGeometry args={[HQ_WIDTH + 0.4, 1.5, 0.06]} />
        <meshStandardMaterial
          color={hovered ? theme.primary : theme.isDark ? '#38bdf8' : '#93c5fd'}
          transparent
          opacity={hovered ? 0.26 : 0.14}
          roughness={0.18}
          metalness={0.18}
        />
      </mesh>

      {/* Zone carpets */}
      {blueprint.zones.map((zone) => (
        <mesh
          key={zone.id}
          position={[zone.x + zone.w / 2, 0.015, zone.z + zone.d / 2]}
          rotation={[-Math.PI / 2, 0, 0]}
        >
          <planeGeometry args={[zone.w, zone.d]} />
          <meshStandardMaterial
            color={theme.isDark ? zone.darkColor : zone.color}
            roughness={0.88}
            transparent
            opacity={0.78}
          />
        </mesh>
      ))}

      {/* Low-profile interior partition walls for clean cross-section clarity */}
      {blueprint.walls.map((w, idx) => {
        const dx = w.x2 - w.x1
        const dz = w.z2 - w.z1
        const len = Math.hypot(dx, dz)
        if (len < 0.05) return null
        return (
          <mesh
            key={idx}
            position={[(w.x1 + w.x2) / 2, 0.58, (w.z1 + w.z2) / 2]}
            rotation={[0, -Math.atan2(dz, dx), 0]}
          >
            <boxGeometry args={[len, 1.16, w.glass ? 0.07 : 0.14]} />
            <meshStandardMaterial
              color={w.glass ? (theme.isDark ? '#38bdf8' : '#7dd3fc') : theme.officeWallCurb}
              transparent={Boolean(w.glass)}
              opacity={w.glass ? 0.35 : 0.92}
              roughness={0.65}
            />
          </mesh>
        )
      })}

      {/* Instanced desks & glowing monitors (2 draw calls for all seats on this floor!) */}
      {seats.length > 0 && (
        <>
          <instancedMesh ref={desksRef} args={[undefined, undefined, seats.length]}>
            <boxGeometry args={[1, 1, 1]} />
            <meshStandardMaterial color={theme.deskOccupiedTop} roughness={0.52} />
          </instancedMesh>
          <instancedMesh ref={monitorsRef} args={[undefined, undefined, seats.length]}>
            <boxGeometry args={[1, 1, 1]} />
            <meshStandardMaterial
              color="#ffffff"
              map={screenTexture}
              emissive="#ffffff"
              emissiveMap={screenTexture}
              emissiveIntensity={0.62}
              roughness={0.22}
              metalness={0.12}
            />
          </instancedMesh>
        </>
      )}

      {/* Stylized 4-part GPU-instanced miniature chibi employees (torso + head + hair + activity halo) */}
      {occupiedSeats.length > 0 && (
        <>
          <instancedMesh ref={torsosRef} args={[undefined, undefined, occupiedSeats.length]}>
            <cylinderGeometry args={[0.14, 0.21, 0.42, 10]} />
            <meshStandardMaterial roughness={0.58} metalness={0.04} />
          </instancedMesh>
          <instancedMesh ref={headsRef} args={[undefined, undefined, occupiedSeats.length]}>
            <sphereGeometry args={[0.19, 10, 10]} />
            <meshStandardMaterial roughness={0.62} metalness={0.02} />
          </instancedMesh>
          <instancedMesh ref={hairsRef} args={[undefined, undefined, occupiedSeats.length]}>
            <sphereGeometry args={[0.205, 10, 8, 0, Math.PI * 2, 0, Math.PI * 0.62]} />
            <meshStandardMaterial roughness={0.7} metalness={0.06} />
          </instancedMesh>
          <instancedMesh ref={halosRef} args={[undefined, undefined, occupiedSeats.length]}>
            <ringGeometry args={[0.18, 0.27, 14]} />
            <meshBasicMaterial transparent opacity={0.78} />
          </instancedMesh>
        </>
      )}

      {/* Interactive front-left floor callout badge positioned cleanly inside the slab framing */}
      <Html
        position={[4.2, 1.3, HQ_DEPTH - 2.2]}
        center
        zIndexRange={[12, 0]}
        style={{ pointerEvents: 'auto' }}
      >
        <button
          type="button"
          className={`space-building-floor-pill${hovered ? ' is-hovered' : ''}`}
          onClick={(e) => {
            e.stopPropagation()
            onSelectFloor(floor.id)
          }}
        >
          <span className="space-building-floor-pill__badge">{floor.floorNumber}F</span>
          <span className="space-building-floor-pill__meta">
            <strong>{floor.people.length} 人</strong>
            <small>{activeCount} 活跃 · 点击进入</small>
          </span>
        </button>
      </Html>
    </group>
  )
}

/**
 * Interactive 3-Floor HQ Building Overview:
 * - Renders 1F / 2F / 3F vertically with stack & exploded modes
 * - Continuous central translucent glass elevator shaft with animated elevator cabs
 * - Instanced rendering for all 200 employees across all 3 floors at 60fps
 * - Hover any floor to highlight; click to enter that independent floor
 */
export function OfficeBuildingOverview3D({
  floors,
  exploded,
  roamEnabled = true,
  screenTexture,
  theme,
  motion,
  onSelectFloor,
}: {
  floors: HQFloorDataset[]
  exploded: boolean
  roamEnabled?: boolean
  screenTexture?: CanvasTexture
  theme: SpaceThemePalette
  motion: boolean
  onSelectFloor: (floorId: string) => void
}) {
  const [hoveredId, setHoveredId] = useState<string | null>(null)
  const cab1Ref = useRef<Group>(null)
  const cab2Ref = useRef<Group>(null)
  const blueprints = useMemo(() => getAllHQBlueprints(), [])
  const stackedFloors = useMemo(() => floors.filter((f) => f.floorNumber <= 3), [floors])
  const floorGap = exploded ? 7.2 : 4.2
  const totalHeight = floorGap * Math.max(1, stackedFloors.length - 1) + 3.4

  useFrame(({ clock }) => {
    if (!motion) return
    const t = clock.getElapsedTime()
    const travel = floorGap * Math.max(1, stackedFloors.length - 1)
    if (cab1Ref.current) {
      cab1Ref.current.position.y = 1.0 + (0.5 + 0.5 * Math.sin(t * 0.65)) * travel
    }
    if (cab2Ref.current) {
      cab2Ref.current.position.y = 1.0 + (0.5 + 0.5 * Math.cos(t * 0.48 + 1.2)) * travel
    }
  })

  return (
    <group>
      {/* Continuous Central Elevator Glass Shaft piercing 1F -> 2F -> 3F */}
      <group position={[18.0, 0, 12.0]}>
        <mesh position={[0, totalHeight / 2 - 0.15, 0]}>
          <boxGeometry args={[4.5, totalHeight, 4.3]} />
          <meshStandardMaterial
            color={theme.primary}
            roughness={0.18}
            metalness={0.18}
            transparent
            opacity={theme.isDark ? 0.18 : 0.14}
          />
          <Edges threshold={15} color={theme.primary} />
        </mesh>

        {/* Animated elevator cabs riding up and down between floors */}
        <group ref={cab1Ref} position={[-1.05, 1.0, 0.9]}>
          <mesh>
            <boxGeometry args={[1.3, 1.5, 1.3]} />
            <meshStandardMaterial
              color={theme.primary}
              emissive={theme.primary}
              emissiveIntensity={0.65}
              roughness={0.25}
              metalness={0.45}
            />
          </mesh>
        </group>
        <group ref={cab2Ref} position={[1.05, 5.2, -0.9]}>
          <mesh>
            <boxGeometry args={[1.3, 1.5, 1.3]} />
            <meshStandardMaterial
              color={theme.success}
              emissive={theme.success}
              emissiveIntensity={0.6}
              roughness={0.25}
              metalness={0.45}
            />
          </mesh>
        </group>

        {/* Rooftop Core Beacon Label (GPU sprite) */}
        <ZoneBadgeSprite
          label="中央电梯核心筒 · 3层贯通"
          kind="elevator"
          isDark={theme.isDark}
          position={[0, totalHeight + 0.75, 0]}
          scaleHeight={1.05}
        />
      </group>

      {/* Vertical corner architectural curtain-wall guide mullions */}
      {[
        [0, 0],
        [HQ_WIDTH, 0],
        [0, HQ_DEPTH],
        [HQ_WIDTH, HQ_DEPTH],
      ].map(([cx, cz], idx) => (
        <mesh key={idx} position={[cx, totalHeight / 2 - 0.2, cz]}>
          <boxGeometry args={[0.16, totalHeight, 0.16]} />
          <meshStandardMaterial
            color={theme.officeWallCurb}
            roughness={0.4}
            metalness={0.55}
            transparent
            opacity={0.55}
          />
        </mesh>
      ))}

      {/* 3 Stacked / Exploded Floor Slices */}
      {stackedFloors.map((floor, idx) => {
        const bp = blueprints[idx] ?? blueprints[0]
        return (
          <FloorSlice
            key={floor.id}
            floor={floor}
            blueprint={bp}
            targetY={idx * floorGap}
            theme={theme}
            motion={motion}
            roamEnabled={roamEnabled}
            screenTexture={screenTexture}
            hovered={hoveredId === floor.id}
            onHover={setHoveredId}
            onSelectFloor={onSelectFloor}
          />
        )
      })}
    </group>
  )
}
