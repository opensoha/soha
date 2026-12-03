import { useFrame } from '@react-three/fiber'
import type { ThreeEvent } from '@react-three/fiber'
import { useEffect, useMemo, useRef, useState } from 'react'
import type { Group, Mesh } from 'three'
import { SpaceCharacter3D, type AvatarPose } from './avatar-3d'
import { resolveUserAvatar, useSpaceAvatarStore } from './avatar-spec'
import type { SpaceAvatarSpec } from './avatar-spec'
import {
  OfficeYukaSimulation,
  buildOfficeNavMap,
  findNearestWalkablePoint,
  type ObstacleAABB,
} from './office-navigation'
import type { ScenePlacement } from './scene-models'

interface CharacterAgent {
  seatId: string
  userId: string
  displayName: string
  isSelf: boolean
  active: boolean
  seatX: number
  seatZ: number
  spec: SpaceAvatarSpec
}

function MoveTargetRipple({
  position,
  color,
}: {
  position: [number, number]
  color: string
}) {
  const ringRef = useRef<Mesh>(null)
  useFrame(({ clock }) => {
    if (!ringRef.current) return
    const t = (clock.getElapsedTime() * 1.6) % 1
    ringRef.current.scale.setScalar(0.5 + t * 1.1)
    const mat = ringRef.current.material
    if ('opacity' in mat && typeof mat.opacity === 'number') {
      mat.opacity = (1 - t) * 0.85
    }
  })

  return (
    <mesh ref={ringRef} position={[position[0], 0.02, position[1]]} rotation={[-Math.PI / 2, 0, 0]}>
      <ringGeometry args={[0.14, 0.2, 28]} />
      <meshBasicMaterial color={color} transparent opacity={0.7} depthWrite={false} />
    </mesh>
  )
}

function CharacterView({
  agent,
  pose,
  motion,
  lightweight,
  selected,
  showAllBubbles,
  registerGroup,
  onSelect,
  onStartDrag,
}: {
  agent: CharacterAgent
  pose: AvatarPose
  motion: boolean
  lightweight: boolean
  selected: boolean
  showAllBubbles: boolean
  registerGroup: (seatId: string, node: Group | null) => void
  onSelect: (seatId: string) => void
  onStartDrag: (seatId: string, event: ThreeEvent<PointerEvent>) => void
}) {
  const [hovered, setHovered] = useState(false)

  return (
    <group
      ref={(node) => registerGroup(agent.seatId, node)}
      position={[agent.seatX, 0, agent.seatZ]}
      rotation={[0, Math.PI, 0]}
    >
      <SpaceCharacter3D
        spec={agent.spec}
        scale={0.96}
        pose={pose}
        moving={pose === 'walking'}
        motion={motion}
        lightweight={lightweight}
        isSelf={agent.isSelf}
        selected={selected}
        active={agent.active}
        label={agent.displayName}
        showBubble={agent.isSelf || selected || hovered || showAllBubbles}
        onClick={(e) => {
          e.stopPropagation()
          onSelect(agent.seatId)
        }}
        onPointerOver={(e) => {
          e.stopPropagation()
          setHovered(true)
        }}
        onPointerOut={(e) => {
          e.stopPropagation()
          setHovered(false)
        }}
        onPointerDown={(e) => onStartDrag(agent.seatId, e)}
      />
    </group>
  )
}

export function OfficeAvatarsLayer({
  placements,
  extraObstacles,
  perimeter,
  currentUserId,
  floorWidth,
  floorDepth,
  roamEnabled,
  motion,
  selectedId,
  showAllBubbles,
  selfTarget,
  draggedAvatar,
  accentColor,
  onSelectSeat,
  onStartAvatarDrag,
  onClearSelfTarget,
}: {
  placements: ScenePlacement[]
  extraObstacles?: ObstacleAABB[]
  perimeter?: Array<[number, number]>
  currentUserId?: string
  floorWidth: number
  floorDepth: number
  roamEnabled: boolean
  motion: boolean
  selectedId?: string
  showAllBubbles: boolean
  selfTarget?: [number, number]
  draggedAvatar?: { seatId: string; x: number; y: number }
  accentColor: string
  onSelectSeat: (seatId: string) => void
  onStartAvatarDrag: (seatId: string, event: ThreeEvent<PointerEvent>) => void
  onClearSelfTarget: () => void
}) {
  const customAvatars = useSpaceAvatarStore((s) => s.avatars)
  const keysRef = useRef<Set<string>>(new Set())
  const groupRefs = useRef<Map<string, Group>>(new Map())
  const prevDragRef = useRef<{ seatId: string; x: number; y: number } | undefined>(undefined)

  const navMap = useMemo(
    () => buildOfficeNavMap(placements, floorWidth, floorDepth, extraObstacles ?? [], perimeter),
    [placements, floorWidth, floorDepth, extraObstacles, perimeter],
  )

  const simRef = useRef<OfficeYukaSimulation | null>(null)
  if (!simRef.current) {
    simRef.current = new OfficeYukaSimulation(navMap)
  }

  const agents = useMemo<CharacterAgent[]>(() => {
    return placements
      .filter((p) => p.kind === 'seat' && Boolean(p.userId))
      .map((seat) => {
        const uid = seat.userId ?? seat.id
        const anchor = navMap.seatAnchors.get(seat.id)
        return {
          seatId: seat.id,
          userId: uid,
          displayName: seat.personName ?? seat.label,
          isSelf: Boolean(currentUserId && uid === currentUserId),
          active: seat.activity === 'active',
          seatX: anchor?.seatX ?? seat.x,
          seatZ: anchor?.seatZ ?? seat.y + 0.34,
          spec: resolveUserAvatar(uid, customAvatars),
        }
      })
  }, [placements, currentUserId, customAvatars, navMap])

  const selfAgent = useMemo(() => agents.find((a) => a.isSelf), [agents])

  const [poses, setPoses] = useState<Record<string, AvatarPose>>({})
  const posesRef = useRef<Record<string, AvatarPose>>({})

  // Sync navigation map & Yuka agents when placements or floor dimensions update
  useEffect(() => {
    const sim = simRef.current
    if (!sim) return
    sim.setNavMap(navMap)
    sim.syncAgents(
      agents.map((a) => ({
        seatId: a.seatId,
        userId: a.userId,
        isSelf: a.isSelf,
        active: a.active,
      })),
    )
  }, [navMap, agents])

  // Keyboard WASD / Arrow free sliding when not typing into an input field
  useEffect(() => {
    const isTyping = (target: EventTarget | null) => {
      if (!(target instanceof HTMLElement)) return false
      const tag = target.tagName
      return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable
    }
    const down = (e: KeyboardEvent) => {
      if (isTyping(e.target)) return
      const key = e.key.toLowerCase()
      if (['w', 'a', 's', 'd', 'arrowup', 'arrowdown', 'arrowleft', 'arrowright'].includes(key)) {
        keysRef.current.add(key)
      }
    }
    const up = (e: KeyboardEvent) => {
      keysRef.current.delete(e.key.toLowerCase())
    }
    const blur = () => keysRef.current.clear()
    window.addEventListener('keydown', down)
    window.addEventListener('keyup', up)
    window.addEventListener('blur', blur)
    return () => {
      window.removeEventListener('keydown', down)
      window.removeEventListener('keyup', up)
      window.removeEventListener('blur', blur)
    }
  }, [])

  // Handle click-to-walk target for current user via A* + Yuka Steering
  useEffect(() => {
    const sim = simRef.current
    if (!sim || !selfAgent || !selfTarget) return
    const [tx, tz] = selfTarget
    const nearOwnSeat = Math.hypot(tx - selfAgent.seatX, tz - selfAgent.seatZ) < 0.85
    sim.commandWalkTo(selfAgent.seatId, { x: tx, z: tz }, nearOwnSeat, true)
  }, [selfTarget, selfAgent])

  // Return colleagues cleanly back to their chairs when roaming is disabled
  useEffect(() => {
    const sim = simRef.current
    if (!sim || roamEnabled) return
    sim.returnNonExternalToSeats()
  }, [roamEnabled])

  // Snap dragged avatar into their own chair if released nearby
  useEffect(() => {
    const prev = prevDragRef.current
    prevDragRef.current = draggedAvatar
    const sim = simRef.current
    if (prev && !draggedAvatar && sim) {
      sim.applyManualMove(prev.seatId, prev.x, prev.y, 0.016, true)
    }
  }, [draggedAvatar])

  const registerGroup = (seatId: string, node: Group | null) => {
    if (node) groupRefs.current.set(seatId, node)
    else groupRefs.current.delete(seatId)
  }

  const snappedRipple = useMemo<[number, number] | undefined>(() => {
    if (!selfTarget) return undefined
    const safe = findNearestWalkablePoint(navMap, selfTarget[0], selfTarget[1])
    return [safe.x, safe.z]
  }, [selfTarget, navMap])

  useFrame((_, rawDelta) => {
    const sim = simRef.current
    if (!sim) return
    const delta = Math.min(rawDelta, 0.06)
    const manualSet = new Set<string>()

    // 1. Pointer drag override with circle-AABB collision sliding
    if (draggedAvatar) {
      manualSet.add(draggedAvatar.seatId)
      sim.applyManualMove(draggedAvatar.seatId, draggedAvatar.x, draggedAvatar.y, delta, false)
    }

    // 2. WASD / Arrow keyboard sliding for self with collision avoidance
    if (selfAgent && !draggedAvatar && keysRef.current.size > 0) {
      let keyX = 0
      let keyZ = 0
      if (keysRef.current.has('w') || keysRef.current.has('arrowup')) keyZ -= 1
      if (keysRef.current.has('s') || keysRef.current.has('arrowdown')) keyZ += 1
      if (keysRef.current.has('a') || keysRef.current.has('arrowleft')) keyX -= 1
      if (keysRef.current.has('d') || keysRef.current.has('arrowright')) keyX += 1
      if (keyX !== 0 || keyZ !== 0) {
        const snap = sim.getSnapshot(selfAgent.seatId)
        if (snap) {
          const len = Math.hypot(keyX, keyZ)
          const speed = 3.1
          manualSet.add(selfAgent.seatId)
          sim.applyManualMove(
            selfAgent.seatId,
            snap.x + (keyX / len) * speed * delta,
            snap.z + (keyZ / len) * speed * delta,
            delta,
            false,
          )
          if (selfTarget) onClearSelfTarget()
        }
      }
    }

    // 3. Step Yuka.js steering simulation + sit/stand/walk state machines
    sim.step(delta, roamEnabled && motion, manualSet, (arrivedSeatId) => {
      if (selfAgent && arrivedSeatId === selfAgent.seatId) {
        onClearSelfTarget()
      }
    })

    // 4. Write transforms directly to Three.js groups & sync discrete poses only on state change
    let poseChanged = false
    const nextPoses: Record<string, AvatarPose> = { ...posesRef.current }

    for (const agent of agents) {
      const snap = sim.getSnapshot(agent.seatId)
      if (!snap) continue
      const group = groupRefs.current.get(agent.seatId)
      if (group) {
        group.position.set(snap.x, 0, snap.z)
        group.rotation.y = snap.yaw
      }
      if (nextPoses[agent.seatId] !== snap.pose) {
        nextPoses[agent.seatId] = snap.pose
        poseChanged = true
      }
    }

    if (poseChanged) {
      posesRef.current = nextPoses
      setPoses(nextPoses)
    }
  })

  return (
    <group>
      {snappedRipple && <MoveTargetRipple position={snappedRipple} color={accentColor} />}
      {agents.map((agent) => (
        <CharacterView
          key={agent.seatId}
          agent={agent}
          pose={poses[agent.seatId] ?? 'seated'}
          motion={motion}
          lightweight={agents.length > 20}
          selected={selectedId === agent.seatId}
          showAllBubbles={showAllBubbles}
          registerGroup={registerGroup}
          onSelect={onSelectSeat}
          onStartDrag={onStartAvatarDrag}
        />
      ))}
    </group>
  )
}
