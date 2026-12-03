import { Edges, Environment, Html, Lightformer, Line } from '@react-three/drei'
import { useFrame } from '@react-three/fiber'
import type { ThreeEvent } from '@react-three/fiber'
import { useEffect, useMemo, useRef } from 'react'
import {
  CatmullRomCurve3,
  DoubleSide,
  MathUtils,
  Matrix4,
  Object3D,
  Quaternion,
  TubeGeometry,
  Vector3,
} from 'three'
import type { Group, InstancedMesh, Mesh, MeshBasicMaterial } from 'three'
import type {
  OverviewR3FPalette,
  SpatialNodeStatus,
  SpatialTelemetryNode,
} from './overview-r3f-theme'
import { statusColorHex } from './overview-r3f-theme'

export interface OverviewSceneProps {
  palette: OverviewR3FPalette
  nodesMap: Map<string, SpatialTelemetryNode>
  activeId: string | null
  motion: boolean
  onHoverNode: (node: SpatialTelemetryNode | null, worldPos?: [number, number, number]) => void
  onSelectNode: (node: SpatialTelemetryNode, worldPos?: [number, number, number]) => void
}

export function resolveTelemetryNode(
  nodesMap: Map<string, SpatialTelemetryNode>,
  id: string,
  fallbackTitle: string,
  fallbackStatus: SpatialNodeStatus = 'primary',
): SpatialTelemetryNode {
  const found = nodesMap.get(id)
  if (found) {
    return {
      ...found,
      title: found.title ?? found.label ?? fallbackTitle,
      status: found.status ?? fallbackStatus,
    }
  }
  return { id, label: fallbackTitle, title: fallbackTitle, status: fallbackStatus }
}

/** Crisp offline studio lighting tuned for frosted architectural glass & hairline edges */
export function OverviewStudioRig({ palette }: { palette: OverviewR3FPalette }) {
  return (
    <>
      <ambientLight intensity={palette.ambientIntensity} />
      <directionalLight
        position={[-6, 9, 7]}
        intensity={palette.keyIntensity}
        color={palette.isLight ? '#ffffff' : '#f1f5f9'}
      />
      <directionalLight
        position={[7, 4, -5]}
        intensity={palette.fillIntensity}
        color={palette.secondary}
      />
      <directionalLight
        position={[0, 3, -8]}
        intensity={palette.rimIntensity}
        color={palette.primary}
      />
      <Environment resolution={128} frames={1} environmentIntensity={palette.envIntensity}>
        <Lightformer
          form="rect"
          intensity={palette.isLight ? 2.2 : 1.6}
          color="#ffffff"
          position={[0, 10, 0]}
          rotation={[Math.PI / 2, 0, 0]}
          scale={[16, 16, 1]}
        />
        <Lightformer
          form="ring"
          intensity={1.8}
          color={palette.primary}
          position={[-9, 4, -6]}
          rotation={[0, Math.PI / 4, 0]}
          scale={8}
        />
        <Lightformer
          form="rect"
          intensity={1.4}
          color={palette.secondary}
          position={[9, 3, 6]}
          rotation={[0, -Math.PI / 3, 0]}
          scale={[10, 3, 1]}
        />
      </Environment>
    </>
  )
}

/**
 * Architectural CAD / Precision Drafting Floor:
 * Concentric hairline circles, calibrated degree tick marks, subtle crosshair axes,
 * and rotating outer scanner sweep — zero bulky opaque floor discs.
 */
export function ArchitecturalGridFloor({
  radius = 3.9,
  y = -1.45,
  palette,
  motion,
}: {
  radius?: number
  y?: number
  palette: OverviewR3FPalette
  motion: boolean
}) {
  const sweepRef = useRef<Mesh>(null)
  const ticksRef = useRef<InstancedMesh>(null)

  const tickCount = 48
  useEffect(() => {
    const inst = ticksRef.current
    if (!inst) return
    const dummy = new Object3D()
    for (let i = 0; i < tickCount; i += 1) {
      const angle = (i / tickCount) * Math.PI * 2
      const isMajor = i % 4 === 0
      const len = isMajor ? 0.16 : 0.075
      const r = radius - len * 0.5
      dummy.position.set(Math.cos(angle) * r, 0.002, Math.sin(angle) * r)
      dummy.rotation.set(0, -angle, 0)
      dummy.scale.set(len, 1, isMajor ? 1.5 : 0.85)
      dummy.updateMatrix()
      inst.setMatrixAt(i, dummy.matrix)
    }
    inst.instanceMatrix.needsUpdate = true
  }, [radius])

  useFrame(({ clock }) => {
    if (!motion || !sweepRef.current) return
    sweepRef.current.rotation.z = -clock.getElapsedTime() * 0.22
  })

  const axisPoints = useMemo(() => {
    const r = radius * 1.08
    return {
      x: [
        [-r, 0, 0],
        [r, 0, 0],
      ] as [number, number, number][],
      z: [
        [0, 0, -r],
        [0, 0, r],
      ] as [number, number, number][],
      diagA: [
        [-r * 0.72, 0, -r * 0.72],
        [r * 0.72, 0, r * 0.72],
      ] as [number, number, number][],
      diagB: [
        [-r * 0.72, 0, r * 0.72],
        [r * 0.72, 0, -r * 0.72],
      ] as [number, number, number][],
    }
  }, [radius])

  const lineOpacity = palette.isLight ? 0.24 : 0.28

  return (
    <group position={[0, y, 0]}>
      {/* Concentric hairline rings */}
      {[1, 0.72, 0.44].map((ratio, idx) => (
        <mesh key={ratio} rotation={[-Math.PI / 2, 0, 0]} position={[0, 0.001, 0]}>
          <ringGeometry args={[radius * ratio - 0.011, radius * ratio, 96]} />
          <meshBasicMaterial
            color={idx === 0 ? palette.primary : palette.hairline}
            transparent
            opacity={idx === 0 ? (palette.isLight ? 0.34 : 0.45) : lineOpacity}
            side={DoubleSide}
          />
        </mesh>
      ))}

      {/* Calibrated radial degree ticks */}
      <instancedMesh ref={ticksRef} args={[undefined, undefined, tickCount]}>
        <boxGeometry args={[1, 0.004, 0.012]} />
        <meshBasicMaterial
          color={palette.primary}
          transparent
          opacity={palette.isLight ? 0.36 : 0.52}
        />
      </instancedMesh>

      {/* Subtle rotating scanner hairline arc */}
      <mesh ref={sweepRef} rotation={[-Math.PI / 2, 0, 0]} position={[0, 0.003, 0]}>
        <ringGeometry args={[radius - 0.025, radius + 0.012, 64, 1, 0, Math.PI * 0.42]} />
        <meshBasicMaterial
          color={palette.secondary}
          transparent
          opacity={palette.isLight ? 0.42 : 0.65}
          side={DoubleSide}
        />
      </mesh>

      {/* Technical crosshair & 45° guide hairlines */}
      <Line points={axisPoints.x} color={palette.hairline} lineWidth={0.8} transparent opacity={lineOpacity} />
      <Line points={axisPoints.z} color={palette.hairline} lineWidth={0.8} transparent opacity={lineOpacity} />
      <Line
        points={axisPoints.diagA}
        color={palette.hairline}
        lineWidth={0.6}
        dashed
        dashSize={0.14}
        gapSize={0.14}
        transparent
        opacity={lineOpacity * 0.75}
      />
      <Line
        points={axisPoints.diagB}
        color={palette.hairline}
        lineWidth={0.6}
        dashed
        dashSize={0.14}
        gapSize={0.14}
        transparent
        opacity={lineOpacity * 0.75}
      />
    </group>
  )
}

/** Subtle ambient spatial telemetry motes for effortless 3D depth on parallax/orbit */
export function KineticParticlesField({
  palette,
  motion,
  count = 36,
  radius = 4.4,
}: {
  palette: OverviewR3FPalette
  motion: boolean
  count?: number
  radius?: number
}) {
  const instRef = useRef<InstancedMesh>(null)
  const seeds = useMemo(() => {
    return Array.from({ length: count }, (_, i) => {
      const a = (i / count) * Math.PI * 2 + (i % 5) * 0.37
      const r = 1.6 + ((i * 73) % 100) / 100 * (radius - 1.6)
      const y = -1.1 + ((i * 41) % 100) / 100 * 2.8
      const speed = 0.08 + ((i * 19) % 10) * 0.015
      const scale = 0.018 + ((i * 13) % 5) * 0.005
      return { a, r, y, speed, scale }
    })
  }, [count, radius])

  const dummy = useMemo(() => new Object3D(), [])

  useFrame(({ clock }) => {
    const inst = instRef.current
    if (!inst) return
    const t = motion ? clock.getElapsedTime() : 1.2
    for (let i = 0; i < seeds.length; i += 1) {
      const s = seeds[i]
      const angle = s.a + t * s.speed
      dummy.position.set(
        Math.cos(angle) * s.r,
        s.y + Math.sin(t * 0.9 + i) * 0.14,
        Math.sin(angle) * s.r,
      )
      dummy.rotation.set(t * 0.5 + i, t * 0.4, 0)
      dummy.scale.setScalar(s.scale)
      dummy.updateMatrix()
      inst.setMatrixAt(i, dummy.matrix)
    }
    inst.instanceMatrix.needsUpdate = true
  })

  return (
    <instancedMesh ref={instRef} args={[undefined, undefined, count]}>
      <octahedronGeometry args={[1, 0]} />
      <meshBasicMaterial
        color={palette.primary}
        transparent
        opacity={palette.isLight ? 0.32 : 0.52}
      />
    </instancedMesh>
  )
}

/**
 * Razor-thin architectural optical conduit with directional glowing light-streak packets.
 * Brightens and accelerates smoothly when connected to the focused/hovered node!
 */
export function LaserConduit({
  from,
  to,
  arcHeight = 0.48,
  color,
  pulseColor,
  highlighted = false,
  dimmed = false,
  motion,
  speed = 0.42,
  packetCount = 2,
}: {
  from: [number, number, number]
  to: [number, number, number]
  arcHeight?: number
  color: string
  pulseColor?: string
  highlighted?: boolean
  dimmed?: boolean
  motion: boolean
  speed?: number
  packetCount?: number
}) {
  const [fx, fy, fz] = from
  const [tx, ty, tz] = to

  const { curve, tubeGeo } = useMemo(() => {
    const start = new Vector3(fx, fy, fz)
    const end = new Vector3(tx, ty, tz)
    const mid = start.clone().lerp(end, 0.5)
    mid.y += arcHeight
    const c = new CatmullRomCurve3([start, mid, end])
    const g = new TubeGeometry(c, 32, 0.0085, 6, false)
    return { curve: c, tubeGeo: g }
  }, [fx, fy, fz, tx, ty, tz, arcHeight])

  useEffect(() => () => tubeGeo.dispose(), [tubeGeo])

  const packetsRef = useRef<InstancedMesh>(null)
  const dummy = useMemo(() => new Object3D(), [])
  const up = useMemo(() => new Vector3(0, 1, 0), [])
  const tangent = useMemo(() => new Vector3(), [])
  const quat = useMemo(() => new Quaternion(), [])
  const mat = useMemo(() => new Matrix4(), [])
  const phaseBase = useMemo(() => Math.abs((fx * 13.7 + tz * 7.3) % 1), [fx, tz])

  useFrame(({ clock }) => {
    const inst = packetsRef.current
    if (!inst) return
    const tBase = motion ? clock.getElapsedTime() * speed * (highlighted ? 1.85 : 1) : 0.35
    for (let i = 0; i < packetCount; i += 1) {
      const u = (tBase + phaseBase + i / packetCount) % 1
      const pos = curve.getPointAt(u)
      curve.getTangentAt(u, tangent).normalize()
      quat.setFromUnitVectors(up, tangent)
      const s = highlighted ? 1.35 : dimmed ? 0.65 : 1
      dummy.position.copy(pos)
      dummy.quaternion.copy(quat)
      dummy.scale.set(0.016 * s, 0.13 * s, 0.016 * s)
      dummy.updateMatrix()
      mat.copy(dummy.matrix)
      inst.setMatrixAt(i, mat)
    }
    inst.instanceMatrix.needsUpdate = true
  })

  const lineOpacity = highlighted ? 0.92 : dimmed ? 0.16 : 0.44

  return (
    <group>
      <mesh geometry={tubeGeo}>
        <meshBasicMaterial color={color} transparent opacity={lineOpacity} />
      </mesh>
      <instancedMesh ref={packetsRef} args={[undefined, undefined, packetCount]}>
        <capsuleGeometry args={[1, 1.4, 4, 8]} />
        <meshBasicMaterial
          color={pulseColor ?? color}
          transparent
          opacity={highlighted ? 1 : dimmed ? 0.25 : 0.88}
        />
      </instancedMesh>
    </group>
  )
}

/**
 * Interactive Architectural Telemetry Anchor:
 * - Spring lift + scale on hover/focus
 * - Focus isolation dimming when another node is active
 * - Crisp vertical laser drop-line anchoring to the drafting floor (`floorY`)
 * - Animated expanding shockwave ripple + calibration reticle when hovered/focused
 * - Clean minimal floating label pill (never obscures geometry)
 */
export function TelemetryAnchor({
  node,
  position,
  palette,
  activeId,
  motion,
  floorY = -1.45,
  labelOffset = [0, 0.95, 0],
  onHover,
  onSelect,
  children,
}: {
  node: SpatialTelemetryNode
  position: [number, number, number]
  palette: OverviewR3FPalette
  activeId: string | null
  motion: boolean
  floorY?: number
  labelOffset?: [number, number, number]
  onHover: (node: SpatialTelemetryNode | null, worldPos?: [number, number, number]) => void
  onSelect: (node: SpatialTelemetryNode, worldPos?: [number, number, number]) => void
  children: React.ReactNode
}) {
  const liftRef = useRef<Group>(null)
  const reticleRef = useRef<Mesh>(null)
  const rippleRef = useRef<Mesh>(null)
  const rippleMatRef = useRef<MeshBasicMaterial>(null)

  const focused = activeId === node.id
  const dimmed = activeId !== null && !focused
  const color = statusColorHex(node.status ?? 'primary', palette)
  const dropHeight = Math.max(0.05, position[1] - floorY)

  useFrame(({ clock }, delta) => {
    const dt = Math.min(0.05, delta)
    if (liftRef.current) {
      const floatY = motion ? Math.sin(clock.getElapsedTime() * 1.4 + position[0] * 1.2) * 0.045 : 0
      const targetY = (focused ? 0.22 : 0) + floatY
      const targetS = focused ? 1.1 : dimmed ? 0.96 : 1
      if (motion) {
        const k = Math.min(1, dt * 8.5)
        liftRef.current.position.y = MathUtils.lerp(liftRef.current.position.y, targetY, k)
        const s = MathUtils.lerp(liftRef.current.scale.x, targetS, k)
        liftRef.current.scale.setScalar(s)
      } else {
        liftRef.current.position.y = focused ? 0.16 : 0
        liftRef.current.scale.setScalar(targetS)
      }
    }

    if (reticleRef.current && motion) {
      reticleRef.current.rotation.z = clock.getElapsedTime() * (focused ? 1.2 : 0.35)
    }

    if (rippleRef.current && rippleMatRef.current) {
      if (focused && motion) {
        const wave = (clock.getElapsedTime() * 1.15) % 1
        rippleRef.current.scale.setScalar(0.55 + wave * 1.35)
        rippleMatRef.current.opacity = (1 - wave) * 0.65
      } else {
        rippleRef.current.scale.setScalar(0.55)
        rippleMatRef.current.opacity = 0
      }
    }
  })

  const dropPoints = useMemo(
    () =>
      [
        [0, -0.15, 0],
        [0, -dropHeight, 0],
      ] as [number, number, number][],
    [dropHeight],
  )

  const handleClick = (e: ThreeEvent<MouseEvent>) => {
    e.stopPropagation()
    onSelect(node, position)
  }

  return (
    <group position={position}>
      {/* Crisp vertical technical drop-line down to the floor reticle */}
      <Line
        points={dropPoints}
        color={focused ? color : palette.hairline}
        lineWidth={focused ? 1.25 : 0.75}
        dashed
        dashSize={0.08}
        gapSize={0.07}
        transparent
        opacity={focused ? 0.85 : dimmed ? 0.15 : 0.38}
      />

      {/* Floor anchor reticle + hover shockwave ripple */}
      <group position={[0, -dropHeight + 0.004, 0]}>
        <mesh ref={reticleRef} rotation={[-Math.PI / 2, 0, 0]}>
          <ringGeometry args={[0.22, 0.25, 24, 1, 0, Math.PI * 1.55]} />
          <meshBasicMaterial
            color={focused ? color : palette.hairline}
            transparent
            opacity={focused ? 0.9 : dimmed ? 0.15 : 0.4}
            side={DoubleSide}
          />
        </mesh>
        <mesh rotation={[-Math.PI / 2, 0, 0]}>
          <circleGeometry args={[0.045, 16]} />
          <meshBasicMaterial color={color} transparent opacity={focused ? 0.95 : 0.5} />
        </mesh>
        <mesh ref={rippleRef} rotation={[-Math.PI / 2, 0, 0]}>
          <ringGeometry args={[0.38, 0.42, 48]} />
          <meshBasicMaterial
            ref={rippleMatRef}
            color={color}
            transparent
            opacity={0}
            side={DoubleSide}
          />
        </mesh>
      </group>

      {/* Interactive animated 3D architectural module */}
      <group
        ref={liftRef}
        onClick={handleClick}
        onPointerOver={(e) => {
          e.stopPropagation()
          onHover(node, position)
        }}
        onPointerOut={(e) => {
          e.stopPropagation()
          onHover(null)
        }}
      >
        {children}

        {(node.label || focused) && (
          <Html
            position={labelOffset}
            center
            zIndexRange={[8, 0]}
            style={{ pointerEvents: 'none' }}
          >
            <div
              className={[
                'soha-overview-r3f-pill',
                focused ? 'is-hovered' : '',
                dimmed ? 'is-dimmed' : '',
              ]
                .filter(Boolean)
                .join(' ')}
            >
              <span className="soha-overview-r3f-pill__dot" style={{ background: color }} />
              <span className="soha-overview-r3f-pill__label">{node.label ?? node.title}</span>
            </div>
          </Html>
        )}
      </group>
    </group>
  )
}

/** Helper to render a crisp frosted glass volume with razor-sharp <Edges> outline */
export function ArchitecturalGlassMesh({
  color,
  edgeColor,
  palette,
  focused = false,
  dimmed = false,
  opacity,
  children,
}: {
  color: string
  edgeColor?: string
  palette: OverviewR3FPalette
  focused?: boolean
  dimmed?: boolean
  opacity?: number
  children: React.ReactNode
}) {
  const baseOpacity = opacity ?? (palette.isLight ? 0.24 : 0.28)
  const finalOpacity = focused ? Math.min(0.62, baseOpacity + 0.2) : dimmed ? baseOpacity * 0.45 : baseOpacity
  return (
    <mesh>
      {children}
      <meshPhysicalMaterial
        color={color}
        emissive={color}
        emissiveIntensity={focused ? (palette.isLight ? 0.22 : 0.55) : palette.isLight ? 0.06 : 0.18}
        roughness={0.14}
        metalness={0.18}
        clearcoat={1}
        clearcoatRoughness={0.1}
        transparent
        opacity={finalOpacity}
      />
      <Edges
        threshold={15}
        scale={1.003}
        color={edgeColor ?? color}
        renderOrder={2}
      />
    </mesh>
  )
}
