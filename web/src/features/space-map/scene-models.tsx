import { Html, Line, RoundedBox } from '@react-three/drei'
import { useFrame } from '@react-three/fiber'
import type { ThreeEvent } from '@react-three/fiber'
import { useEffect, useMemo, useRef } from 'react'
import { CanvasTexture, Color, DoubleSide, Object3D, QuadraticBezierCurve3, SRGBColorSpace, Shape, Vector3 } from 'three'
import type { InstancedMesh, Mesh } from 'three'
import type {
  DeviceTelemetryMetrics,
  MachineRoomOverlayMode,
  RackTelemetrySummary,
} from './rack-telemetry'
import { ratioColor, telemetryColor } from './rack-telemetry'
import type { SpaceProceduralTextures } from './r3f-textures'
import type { SpaceThemePalette } from './r3f-theme'

export type ScenePlacement = {
  id: string
  label: string
  kind: 'seat' | 'rack' | 'server' | 'switch' | 'network_device'
  x: number
  y: number
  userId?: string
  personName?: string
  rackId?: string
  rackUnits?: number
  startUnit?: number
  unitHeight?: number
  activity?: 'active' | 'inactive' | 'unknown'
}

export const RACK_WIDTH = 1.06
export const RACK_DEPTH = 1.16
export const RACK_BASE = 0.12
export const RACK_UNIT = 0.06

const RACK_HEADER_CACHE = new Map<string, CanvasTexture>()

function getRackTelemetryTexture(
  summary: RackTelemetrySummary,
  overlayMode: MachineRoomOverlayMode,
  isDark: boolean,
): CanvasTexture {
  const key = `${summary.rackId}|${summary.rackLabel}|${summary.avgCpuPct}|${summary.outletTempC}|${summary.powerKw}|${summary.rxGbps}|${summary.portsUp}|${overlayMode}|${isDark ? 'd' : 'l'}`
  const existing = RACK_HEADER_CACHE.get(key)
  if (existing) return existing

  const w = 384
  const h = 112
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  const ctx = canvas.getContext('2d')!

  const statusHex = telemetryColor(summary.health)
  ctx.clearRect(0, 0, w, h)
  ctx.beginPath()
  ctx.roundRect(4, 4, w - 8, h - 8, 16)
  ctx.fillStyle = isDark ? 'rgba(15, 23, 42, 0.94)' : 'rgba(255, 255, 255, 0.96)'
  ctx.fill()
  ctx.lineWidth = 2.5
  ctx.strokeStyle = statusHex
  ctx.stroke()

  // Status dot + Rack name
  ctx.beginPath()
  ctx.arc(28, 34, 8, 0, Math.PI * 2)
  ctx.fillStyle = statusHex
  ctx.fill()

  ctx.font = '700 24px system-ui, -apple-system, "PingFang SC", sans-serif'
  ctx.fillStyle = isDark ? '#f8fafc' : '#0f172a'
  ctx.textBaseline = 'middle'
  ctx.fillText(summary.rackLabel, 46, 35)

  // Right U-capacity chip
  const uText = `${summary.usedUnits}/${summary.totalUnits}U`
  ctx.font = '600 18px ui-monospace, SFMono-Regular, monospace'
  ctx.fillStyle = isDark ? '#94a3b8' : '#475569'
  ctx.textAlign = 'right'
  ctx.fillText(uText, w - 20, 35)
  ctx.textAlign = 'left'

  // Live Prometheus / SNMP telemetry readout line
  const line2 =
    overlayMode === 'network'
      ? `SNMP ${summary.portsUp}/${summary.portsTotal} UP · ${(summary.rxGbps + summary.txGbps).toFixed(1)} Gbps`
      : overlayMode === 'thermal'
        ? `TEMP ${summary.outletTempC}°C · PWR ${summary.powerKw}/${summary.powerCapKw}kW`
        : `CPU ${summary.avgCpuPct}% · ${summary.outletTempC}°C · ${summary.powerKw}kW`

  ctx.font = '600 19px ui-monospace, SFMono-Regular, Menlo, monospace'
  ctx.fillStyle = isDark ? '#cbd5e1' : '#334155'
  ctx.fillText(line2, 22, 76)

  // Mini fill bar at bottom
  const fillPct =
    overlayMode === 'network'
      ? Math.min(100, Math.round(((summary.rxGbps + summary.txGbps) / 30) * 100))
      : overlayMode === 'thermal'
        ? Math.min(100, Math.round(((summary.outletTempC - 18) / 26) * 100))
        : summary.avgCpuPct
  ctx.fillStyle = isDark ? 'rgba(148,163,184,0.22)' : 'rgba(15,23,42,0.1)'
  ctx.fillRect(22, 95, w - 44, 6)
  ctx.fillStyle = ratioColor(fillPct)
  ctx.fillRect(22, 95, Math.max(8, ((w - 44) * fillPct) / 100), 6)

  const tex = new CanvasTexture(canvas)
  tex.colorSpace = SRGBColorSpace
  tex.needsUpdate = true
  RACK_HEADER_CACHE.set(key, tex)
  return tex
}

/** Corner-bracket architectural selection pad replacing debug Box3Helper */
export function SelectionFootprint({
  width,
  depth,
  color,
  selected,
  hovered,
  motion,
}: {
  width: number
  depth: number
  color: string
  selected: boolean
  hovered: boolean
  motion: boolean
}) {
  const matRef = useRef<Mesh>(null)
  const w = width + 0.14
  const d = depth + 0.14
  const corner = Math.min(w, d) * 0.28
  const bar = 0.032

  useFrame(({ clock }) => {
    if (!matRef.current || !selected) return
    const pulse = motion ? 0.18 + 0.08 * Math.sin(clock.getElapsedTime() * 3.2) : 0.22
    const material = matRef.current.material
    if ('opacity' in material && typeof material.opacity === 'number') {
      material.opacity = pulse
    }
  })

  if (!selected && !hovered) return null

  const opacity = selected ? 0.92 : 0.55
  const corners: Array<[number, number, number, number]> = [
    [-w / 2 + corner / 2, -d / 2, corner, bar],
    [-w / 2, -d / 2 + corner / 2, bar, corner],
    [w / 2 - corner / 2, -d / 2, corner, bar],
    [w / 2, -d / 2 + corner / 2, bar, corner],
    [-w / 2 + corner / 2, d / 2, corner, bar],
    [-w / 2, d / 2 - corner / 2, bar, corner],
    [w / 2 - corner / 2, d / 2, corner, bar],
    [w / 2, d / 2 - corner / 2, bar, corner],
  ]

  return (
    <group position={[0, 0.012, 0]}>
      <mesh ref={matRef} rotation={[-Math.PI / 2, 0, 0]}>
        <planeGeometry args={[w, d]} />
        <meshBasicMaterial
          color={color}
          transparent
          opacity={selected ? 0.2 : 0.09}
          depthWrite={false}
        />
      </mesh>
      {corners.map(([cx, cz, cw, cd], idx) => (
        <mesh key={idx} position={[cx, 0.004, cz]} rotation={[-Math.PI / 2, 0, 0]}>
          <planeGeometry args={[cw, cd]} />
          <meshBasicMaterial color={color} transparent opacity={opacity} depthWrite={false} />
        </mesh>
      ))}
    </group>
  )
}

/** Subtle animated floor aura for recently active seats/racks */
function ActivePulseRing({
  color,
  radius,
  motion,
}: {
  color: string
  radius: number
  motion: boolean
}) {
  const ringRef = useRef<Mesh>(null)
  useFrame(({ clock }) => {
    if (!ringRef.current) return
    if (!motion) {
      ringRef.current.scale.setScalar(1)
      return
    }
    const t = (clock.getElapsedTime() * 0.45) % 1
    ringRef.current.scale.setScalar(0.92 + t * 0.32)
    const mat = ringRef.current.material
    if ('opacity' in mat && typeof mat.opacity === 'number') {
      mat.opacity = (1 - t) * 0.55
    }
  })

  return (
    <group position={[0, 0.016, 0]}>
      <mesh rotation={[-Math.PI / 2, 0, 0]}>
        <ringGeometry args={[radius * 0.86, radius, 32]} />
        <meshBasicMaterial color={color} transparent opacity={0.45} depthWrite={false} />
      </mesh>
      <mesh ref={ringRef} rotation={[-Math.PI / 2, 0, 0]}>
        <ringGeometry args={[radius * 0.9, radius * 1.04, 32]} />
        <meshBasicMaterial color={color} transparent opacity={0.4} depthWrite={false} />
      </mesh>
    </group>
  )
}

export function OfficeSeatModel({
  item,
  theme,
  textures,
  selected,
  hovered,
  motion,
  showLabel,
  compactMode = false,
  ghost,
  onSelect,
  onHover,
  onPointerDown,
}: {
  item: ScenePlacement
  theme: SpaceThemePalette
  textures: SpaceProceduralTextures
  selected: boolean
  hovered: boolean
  motion: boolean
  showLabel: boolean
  compactMode?: boolean
  ghost?: boolean
  onSelect?: (id: string) => void
  onHover?: (id: string | undefined) => void
  onPointerDown?: (id: string, event: ThreeEvent<PointerEvent>) => void
}) {
  const occupied = Boolean(item.userId)
  const active = item.activity === 'active'
  const desktopColor = occupied ? theme.deskOccupiedTop : theme.deskTop
  const chairColor = occupied ? theme.chairOccupiedFabric : theme.chairFabric
  const emissiveTint = selected ? theme.selectionColor : hovered ? theme.hoverColor : '#000000'
  const emissiveIntensity = selected ? 0.14 : hovered ? 0.08 : 0

  const handleClick = (event: ThreeEvent<MouseEvent>) => {
    if (ghost) return
    event.stopPropagation()
    onSelect?.(item.id)
  }

  return (
    <group
      position={[item.x, 0, item.y]}
      onClick={handleClick}
      onPointerOver={(e) => {
        if (ghost) return
        e.stopPropagation()
        onHover?.(item.id)
      }}
      onPointerOut={(e) => {
        if (ghost) return
        e.stopPropagation()
        onHover?.(undefined)
      }}
      onPointerDown={(e) => {
        if (ghost || !onPointerDown) return
        onPointerDown(item.id, e)
      }}
    >
      {/* Architectural selection/hover pad */}
      {!ghost && (
        <SelectionFootprint
          width={1.16}
          depth={1.06}
          color={selected ? theme.selectionColor : theme.hoverColor}
          selected={selected}
          hovered={hovered}
          motion={motion}
        />
      )}

      {/* Active foreground breathing aura (suppressed on dense 60+ seat HQ floors for crispness & 60fps) */}
      {!ghost && active && !compactMode && (
        <ActivePulseRing color={theme.success} radius={0.62} motion={motion} />
      )}

      {/* Desk top with chamfered corners */}
      <RoundedBox
        args={[1.16, 0.055, 0.62]}
        radius={0.022}
        smoothness={3}
        position={[0, 0.73, -0.18]}
        castShadow={!ghost}
        receiveShadow={!ghost}
      >
        <meshStandardMaterial
          color={desktopColor}
          roughness={0.42}
          metalness={0.06}
          emissive={emissiveTint}
          emissiveIntensity={emissiveIntensity}
          transparent={ghost}
          opacity={ghost ? 0.52 : 1}
        />
      </RoundedBox>

      {/* Subtle accent trim strip along front desk edge */}
      {occupied && !ghost && (
        <mesh position={[0, 0.73, 0.132]}>
          <boxGeometry args={[1.08, 0.018, 0.008]} />
          <meshStandardMaterial
            color={active ? theme.success : theme.primary}
            emissive={active ? theme.success : theme.primary}
            emissiveIntensity={active ? 0.7 : 0.25}
            roughness={0.3}
          />
        </mesh>
      )}

      {/* Tapered metallic desk legs + side rails */}
      {([-0.5, 0.5] as const).map((lx) => (
        <group key={lx} position={[lx, 0, -0.18]}>
          <mesh position={[0, 0.355, -0.23]} castShadow={!ghost}>
            <boxGeometry args={[0.04, 0.71, 0.04]} />
            <meshStandardMaterial
              color={theme.deskLeg}
              roughness={0.35}
              metalness={0.62}
              transparent={ghost}
              opacity={ghost ? 0.5 : 1}
            />
          </mesh>
          <mesh position={[0, 0.355, 0.23]} castShadow={!ghost}>
            <boxGeometry args={[0.04, 0.71, 0.04]} />
            <meshStandardMaterial
              color={theme.deskLeg}
              roughness={0.35}
              metalness={0.62}
              transparent={ghost}
              opacity={ghost ? 0.5 : 1}
            />
          </mesh>
          <mesh position={[0, 0.04, 0]}>
            <boxGeometry args={[0.042, 0.025, 0.5]} />
            <meshStandardMaterial
              color={theme.deskLeg}
              roughness={0.35}
              metalness={0.62}
              transparent={ghost}
              opacity={ghost ? 0.5 : 1}
            />
          </mesh>
        </group>
      ))}

      {/* Desk mat & slim keyboard */}
      {!ghost && (
        <>
          <RoundedBox args={[0.56, 0.006, 0.24]} radius={0.003} position={[0, 0.761, -0.05]}>
            <meshStandardMaterial color={theme.deskMat} roughness={0.85} metalness={0.02} />
          </RoundedBox>
          <RoundedBox args={[0.3, 0.012, 0.1]} radius={0.004} position={[-0.04, 0.768, -0.04]}>
            <meshStandardMaterial color={theme.monitorBody} roughness={0.5} metalness={0.2} />
          </RoundedBox>
          <RoundedBox args={[0.055, 0.014, 0.085]} radius={0.006} position={[0.19, 0.768, -0.04]}>
            <meshStandardMaterial color={theme.monitorBody} roughness={0.45} metalness={0.2} />
          </RoundedBox>
        </>
      )}

      {/* Sleek widescreen monitor + stand */}
      <group position={[0, 0.76, -0.34]}>
        {/* Base plate & neck */}
        <RoundedBox args={[0.18, 0.012, 0.13]} radius={0.005} position={[0, 0.006, 0]}>
          <meshStandardMaterial
            color={theme.deskLeg}
            roughness={0.28}
            metalness={0.75}
            transparent={ghost}
            opacity={ghost ? 0.5 : 1}
          />
        </RoundedBox>
        <mesh position={[0, 0.11, -0.03]}>
          <boxGeometry args={[0.036, 0.2, 0.022]} />
          <meshStandardMaterial
            color={theme.deskLeg}
            roughness={0.28}
            metalness={0.75}
            transparent={ghost}
            opacity={ghost ? 0.5 : 1}
          />
        </mesh>
        {/* Display housing */}
        <RoundedBox
          args={[0.56, 0.31, 0.024]}
          radius={0.01}
          smoothness={2}
          position={[0, 0.25, 0]}
          castShadow={!ghost}
        >
          <meshStandardMaterial
            color={theme.monitorBody}
            roughness={0.35}
            metalness={0.45}
            transparent={ghost}
            opacity={ghost ? 0.5 : 1}
          />
        </RoundedBox>
        {/* Illuminated display panel */}
        {!ghost && (
          <mesh position={[0, 0.25, 0.014]}>
            <planeGeometry args={[0.535, 0.285]} />
            <meshStandardMaterial
              color="#ffffff"
              map={occupied ? textures.screenActive : textures.screenIdle}
              emissive="#ffffff"
              emissiveMap={occupied ? textures.screenActive : textures.screenIdle}
              emissiveIntensity={active ? 0.78 : occupied ? 0.5 : 0.18}
              roughness={0.16}
              metalness={0.08}
            />
          </mesh>
        )}
      </group>

      {/* Ergonomic task chair (positioned with comfortable knee & backrest clearance for seated avatars) */}
      <group position={[0, 0, 0.38]}>
        {/* Five-star caster hub */}
        <mesh position={[0, 0.06, 0]}>
          <cylinderGeometry args={[0.045, 0.045, 0.04, 16]} />
          <meshStandardMaterial color={theme.chairFrame} roughness={0.4} metalness={0.6} />
        </mesh>
        {[0, 1, 2, 3, 4].map((arm) => {
          const angle = (arm * Math.PI * 2) / 5
          return (
            <mesh
              key={arm}
              position={[Math.sin(angle) * 0.13, 0.045, Math.cos(angle) * 0.13]}
              rotation={[0, angle, 0]}
            >
              <boxGeometry args={[0.026, 0.022, 0.24]} />
              <meshStandardMaterial
                color={theme.chairFrame}
                roughness={0.4}
                metalness={0.6}
                transparent={ghost}
                opacity={ghost ? 0.45 : 1}
              />
            </mesh>
          )
        })}
        {/* Pneumatic column */}
        <mesh position={[0, 0.24, 0]}>
          <cylinderGeometry args={[0.026, 0.03, 0.34, 14]} />
          <meshStandardMaterial
            color={theme.chairFrame}
            roughness={0.35}
            metalness={0.7}
            transparent={ghost}
            opacity={ghost ? 0.45 : 1}
          />
        </mesh>
        {/* Rounded seat cushion */}
        <RoundedBox
          args={[0.44, 0.075, 0.42]}
          radius={0.032}
          smoothness={3}
          position={[0, 0.43, 0]}
          castShadow={!ghost}
        >
          <meshStandardMaterial
            color={chairColor}
            roughness={0.78}
            metalness={0.04}
            emissive={emissiveTint}
            emissiveIntensity={emissiveIntensity * 0.8}
            transparent={ghost}
            opacity={ghost ? 0.5 : 1}
          />
        </RoundedBox>
        {/* Contoured backrest */}
        <RoundedBox
          args={[0.4, occupied ? 0.42 : 0.34, 0.065]}
          radius={0.028}
          smoothness={3}
          position={[0, occupied ? 0.68 : 0.64, 0.18]}
          rotation={[-0.1, 0, 0]}
          castShadow={!ghost}
        >
          <meshStandardMaterial
            color={chairColor}
            roughness={0.76}
            metalness={0.05}
            emissive={emissiveTint}
            emissiveIntensity={emissiveIntensity * 0.8}
            transparent={ghost}
            opacity={ghost ? 0.5 : 1}
          />
        </RoundedBox>
      </group>

      {/* Crisp floating label pill */}
      {!ghost && showLabel && (
        <Html
          position={[0, 1.32, -0.1]}
          center
          distanceFactor={undefined}
          zIndexRange={[10, 0]}
          style={{ pointerEvents: 'none' }}
        >
          <div
            className={`space-map-r3f-pill${selected ? ' is-selected' : ''}${
              active ? ' is-active' : ''
            }`}
          >
            {occupied && (
              <span
                className="space-map-r3f-pill__dot"
                data-activity={item.activity ?? 'unknown'}
              />
            )}
            <span className="space-map-r3f-pill__title">{item.label}</span>
            {item.personName && (
              <span className="space-map-r3f-pill__sub">{item.personName}</span>
            )}
          </div>
        </Html>
      )}
    </group>
  )
}

/**
 * High-performance GPU Instanced renderer for dense 20–100+ seat HQ floors.
 * - Automatically detects side-by-side seat rows and joins adjacent desks into continuous
 *   connected workstation benches (连排工位) with frosted acoustic front privacy dividers (隔板)!
 * - Renders crisp, backlit desktop IDE/Dashboard screens (emissiveMap), keyboards, monitor stands,
 *   per-seat online status LEDs, and ergonomic chairs in minimal GPU draw calls.
 */
export function InstancedOfficeSeats({
  seats,
  theme,
  textures,
  selectedId,
  hoveredId,
  motion,
  onSelect,
  onHover,
}: {
  seats: ScenePlacement[]
  theme: SpaceThemePalette
  textures: SpaceProceduralTextures
  selectedId?: string
  hoveredId?: string
  motion: boolean
  onSelect: (id: string) => void
  onHover: (id: string | undefined) => void
}) {
  const deskTopRef = useRef<InstancedMesh>(null)
  const dividerRef = useRef<InstancedMesh>(null)
  const legsRef = useRef<InstancedMesh>(null)
  const matRef = useRef<InstancedMesh>(null)
  const keyboardRef = useRef<InstancedMesh>(null)
  const monitorStandRef = useRef<InstancedMesh>(null)
  const monitorRef = useRef<InstancedMesh>(null)
  const activeScreenRef = useRef<InstancedMesh>(null)
  const idleScreenRef = useRef<InstancedMesh>(null)
  const statusLedRef = useRef<InstancedMesh>(null)
  const chairPoleRef = useRef<InstancedMesh>(null)
  const cushionRef = useRef<InstancedMesh>(null)
  const backrestRef = useRef<InstancedMesh>(null)

  const count = seats.length
  const legCount = count * 2

  // Precompute bench connectivity (adjacent desks in same row join seamlessly into connected benches)
  const seatMeta = useMemo(() => {
    const activeIndices: number[] = []
    const idleIndices: number[] = []
    const benchSpans: Array<{ width: number; offsetX: number; hasDivider: boolean }> = []

    for (let i = 0; i < seats.length; i += 1) {
      const s = seats[i]
      if (s.userId && s.activity !== 'inactive') activeIndices.push(i)
      else idleIndices.push(i)

      let leftDist = Infinity
      let rightDist = Infinity
      for (let j = 0; j < seats.length; j += 1) {
        if (i === j) continue
        const o = seats[j]
        if (Math.abs(o.y - s.y) > 0.2) continue
        const dx = o.x - s.x
        if (dx < 0 && -dx < leftDist) leftDist = -dx
        if (dx > 0 && dx < rightDist) rightDist = dx
      }

      const joinLeft = leftDist <= 2.35
      const joinRight = rightDist <= 2.35
      const leftHalf = joinLeft ? leftDist * 0.5 : 0.62
      const rightHalf = joinRight ? rightDist * 0.5 : 0.62
      const totalWidth = Math.max(1.16, leftHalf + rightHalf)
      const offsetX = (rightHalf - leftHalf) * 0.5
      benchSpans.push({
        width: totalWidth,
        offsetX,
        hasDivider: joinLeft || joinRight,
      })
    }

    return { activeIndices, idleIndices, benchSpans }
  }, [seats])

  useEffect(() => {
    if (count === 0) return
    const dummy = new Object3D()
    const colDesktop = new Color(theme.deskTop)
    const colDesktopOcc = new Color(theme.deskOccupiedTop)
    const colChair = new Color(theme.chairFabric)
    const colChairOcc = new Color(theme.chairOccupiedFabric)
    const colActiveLed = new Color(theme.success)
    const colIdleLed = new Color(theme.primary)
    const colUnknownLed = new Color('#f59e0b')
    const colEmptyLed = new Color('#94a3b8')

    seats.forEach((seat, i) => {
      const occupied = Boolean(seat.userId)
      const x = seat.x
      const z = seat.y
      const span = seatMeta.benchSpans[i]

      if (deskTopRef.current) {
        dummy.position.set(x + span.offsetX, 0.73, z - 0.18)
        dummy.rotation.set(0, 0, 0)
        dummy.scale.set(span.width, 0.055, 0.64)
        dummy.updateMatrix()
        deskTopRef.current.setMatrixAt(i, dummy.matrix)
        deskTopRef.current.setColorAt(i, occupied ? colDesktopOcc : colDesktop)
      }

      // Acoustic frosted desk privacy screen along connected bench rows
      if (dividerRef.current) {
        if (span.hasDivider) {
          dummy.position.set(x + span.offsetX, 0.96, z - 0.49)
          dummy.rotation.set(0, 0, 0)
          dummy.scale.set(span.width - 0.02, 0.42, 0.032)
        } else {
          dummy.position.set(x, -10, z)
          dummy.scale.set(0.001, 0.001, 0.001)
        }
        dummy.updateMatrix()
        dividerRef.current.setMatrixAt(i, dummy.matrix)
      }

      if (legsRef.current) {
        const legHalf = Math.min(0.56, span.width * 0.44)
        dummy.position.set(x + span.offsetX - legHalf, 0.355, z - 0.18)
        dummy.scale.set(0.046, 0.71, 0.52)
        dummy.updateMatrix()
        legsRef.current.setMatrixAt(i * 2, dummy.matrix)

        dummy.position.set(x + span.offsetX + legHalf, 0.355, z - 0.18)
        dummy.updateMatrix()
        legsRef.current.setMatrixAt(i * 2 + 1, dummy.matrix)
      }

      if (matRef.current) {
        dummy.position.set(x, 0.764, z - 0.03)
        dummy.scale.set(0.58, 0.012, 0.24)
        dummy.updateMatrix()
        matRef.current.setMatrixAt(i, dummy.matrix)
      }

      if (keyboardRef.current) {
        dummy.position.set(x - 0.04, 0.775, z - 0.03)
        dummy.scale.set(0.32, 0.016, 0.11)
        dummy.updateMatrix()
        keyboardRef.current.setMatrixAt(i, dummy.matrix)
      }

      if (monitorStandRef.current) {
        dummy.position.set(x, 0.85, z - 0.37)
        dummy.scale.set(0.06, 0.2, 0.04)
        dummy.updateMatrix()
        monitorStandRef.current.setMatrixAt(i, dummy.matrix)
      }

      if (monitorRef.current) {
        dummy.position.set(x, 1.03, z - 0.34)
        dummy.scale.set(0.62, 0.36, 0.032)
        dummy.updateMatrix()
        monitorRef.current.setMatrixAt(i, dummy.matrix)
      }

      // Per-seat desk-corner live activity indicator beacon
      if (statusLedRef.current) {
        dummy.position.set(x + 0.38, 0.774, z - 0.28)
        dummy.scale.set(0.075, 0.022, 0.075)
        dummy.updateMatrix()
        statusLedRef.current.setMatrixAt(i, dummy.matrix)
        const ledColor = !occupied
          ? colEmptyLed
          : seat.activity === 'active'
            ? colActiveLed
            : seat.activity === 'inactive'
              ? colIdleLed
              : colUnknownLed
        statusLedRef.current.setColorAt(i, ledColor)
      }

      if (chairPoleRef.current) {
        dummy.position.set(x, 0.21, z + 0.38)
        dummy.scale.set(0.06, 0.42, 0.06)
        dummy.updateMatrix()
        chairPoleRef.current.setMatrixAt(i, dummy.matrix)
      }

      if (cushionRef.current) {
        dummy.position.set(x, 0.43, z + 0.38)
        dummy.scale.set(0.44, 0.075, 0.42)
        dummy.updateMatrix()
        cushionRef.current.setMatrixAt(i, dummy.matrix)
        cushionRef.current.setColorAt(i, occupied ? colChairOcc : colChair)
      }

      if (backrestRef.current) {
        dummy.position.set(x, 0.67, z + 0.57)
        dummy.rotation.set(-0.1, 0, 0)
        dummy.scale.set(0.4, 0.4, 0.06)
        dummy.updateMatrix()
        backrestRef.current.setMatrixAt(i, dummy.matrix)
        backrestRef.current.setColorAt(i, occupied ? colChairOcc : colChair)
        dummy.rotation.set(0, 0, 0)
      }
    })

    // Populate backlit crisp active & standby display panels (un-tinted so UI graphics stay razor-sharp!)
    if (activeScreenRef.current) {
      seatMeta.activeIndices.forEach((seatIdx, instIdx) => {
        const seat = seats[seatIdx]
        dummy.position.set(seat.x, 1.03, seat.y - 0.322)
        dummy.rotation.set(0, 0, 0)
        dummy.scale.set(0.58, 0.32, 1)
        dummy.updateMatrix()
        activeScreenRef.current!.setMatrixAt(instIdx, dummy.matrix)
      })
      activeScreenRef.current.instanceMatrix.needsUpdate = true
      activeScreenRef.current.computeBoundingSphere()
    }

    if (idleScreenRef.current) {
      seatMeta.idleIndices.forEach((seatIdx, instIdx) => {
        const seat = seats[seatIdx]
        dummy.position.set(seat.x, 1.03, seat.y - 0.322)
        dummy.rotation.set(0, 0, 0)
        dummy.scale.set(0.58, 0.32, 1)
        dummy.updateMatrix()
        idleScreenRef.current!.setMatrixAt(instIdx, dummy.matrix)
      })
      idleScreenRef.current.instanceMatrix.needsUpdate = true
      idleScreenRef.current.computeBoundingSphere()
    }

    const refs = [
      deskTopRef.current,
      dividerRef.current,
      legsRef.current,
      matRef.current,
      keyboardRef.current,
      monitorStandRef.current,
      monitorRef.current,
      statusLedRef.current,
      chairPoleRef.current,
      cushionRef.current,
      backrestRef.current,
    ]
    refs.forEach((mesh) => {
      if (!mesh) return
      mesh.instanceMatrix.needsUpdate = true
      if (mesh.instanceColor) mesh.instanceColor.needsUpdate = true
      mesh.computeBoundingSphere()
    })
  }, [seats, count, seatMeta, theme])

  const highlightedSeat = useMemo(
    () => seats.find((s) => s.id === selectedId) ?? seats.find((s) => s.id === hoveredId),
    [seats, selectedId, hoveredId],
  )

  const handleClick = (e: ThreeEvent<MouseEvent>) => {
    if (e.instanceId === undefined) return
    const seat = seats[e.instanceId]
    if (!seat) return
    e.stopPropagation()
    onSelect(seat.id)
  }

  const handleOver = (e: ThreeEvent<PointerEvent>) => {
    if (e.instanceId === undefined) return
    const seat = seats[e.instanceId]
    if (!seat) return
    e.stopPropagation()
    onHover(seat.id)
  }

  const handleOut = (e: ThreeEvent<PointerEvent>) => {
    e.stopPropagation()
    onHover(undefined)
  }

  if (count === 0) return null

  return (
    <group>
      <instancedMesh
        ref={deskTopRef}
        args={[undefined, undefined, count]}
        onClick={handleClick}
        onPointerOver={handleOver}
        onPointerOut={handleOut}
      >
        <boxGeometry args={[1, 1, 1]} />
        <meshStandardMaterial roughness={0.44} metalness={0.06} />
      </instancedMesh>

      {/* Acoustic privacy dividers along connected workstation benches */}
      <instancedMesh ref={dividerRef} args={[undefined, undefined, count]}>
        <boxGeometry args={[1, 1, 1]} />
        <meshStandardMaterial
          color={theme.isDark ? '#334155' : '#cbd5e1'}
          roughness={0.68}
          metalness={0.08}
          transparent
          opacity={0.86}
        />
      </instancedMesh>

      <instancedMesh ref={legsRef} args={[undefined, undefined, legCount]}>
        <boxGeometry args={[1, 1, 1]} />
        <meshStandardMaterial color={theme.deskLeg} roughness={0.38} metalness={0.58} />
      </instancedMesh>

      <instancedMesh ref={matRef} args={[undefined, undefined, count]}>
        <boxGeometry args={[1, 1, 1]} />
        <meshStandardMaterial color={theme.deskMat} roughness={0.85} />
      </instancedMesh>

      <instancedMesh ref={keyboardRef} args={[undefined, undefined, count]}>
        <boxGeometry args={[1, 1, 1]} />
        <meshStandardMaterial color={theme.monitorBody} roughness={0.48} metalness={0.22} />
      </instancedMesh>

      <instancedMesh ref={monitorStandRef} args={[undefined, undefined, count]}>
        <boxGeometry args={[1, 1, 1]} />
        <meshStandardMaterial color={theme.deskLeg} roughness={0.32} metalness={0.68} />
      </instancedMesh>

      <instancedMesh ref={monitorRef} args={[undefined, undefined, count]}>
        <boxGeometry args={[1, 1, 1]} />
        <meshStandardMaterial color={theme.monitorBody} roughness={0.42} metalness={0.28} />
      </instancedMesh>

      {/* Crisp backlit active workstation screens (IDE + live telemetry UI) */}
      {seatMeta.activeIndices.length > 0 && (
        <instancedMesh
          ref={activeScreenRef}
          args={[undefined, undefined, seatMeta.activeIndices.length]}
        >
          <planeGeometry args={[1, 1]} />
          <meshStandardMaterial
            color="#ffffff"
            map={textures.screenActive}
            emissive="#ffffff"
            emissiveMap={textures.screenActive}
            emissiveIntensity={0.72}
            roughness={0.18}
            metalness={0.06}
          />
        </instancedMesh>
      )}

      {/* Standby / idle workstation screens */}
      {seatMeta.idleIndices.length > 0 && (
        <instancedMesh
          ref={idleScreenRef}
          args={[undefined, undefined, seatMeta.idleIndices.length]}
        >
          <planeGeometry args={[1, 1]} />
          <meshStandardMaterial
            color="#ffffff"
            map={textures.screenIdle}
            emissive="#ffffff"
            emissiveMap={textures.screenIdle}
            emissiveIntensity={0.22}
            roughness={0.26}
            metalness={0.08}
          />
        </instancedMesh>
      )}

      {/* Per-seat live online status LED beacon */}
      <instancedMesh ref={statusLedRef} args={[undefined, undefined, count]}>
        <boxGeometry args={[1, 1, 1]} />
        <meshBasicMaterial />
      </instancedMesh>

      <instancedMesh ref={chairPoleRef} args={[undefined, undefined, count]}>
        <boxGeometry args={[1, 1, 1]} />
        <meshStandardMaterial color={theme.chairFrame} roughness={0.38} metalness={0.62} />
      </instancedMesh>

      <instancedMesh
        ref={cushionRef}
        args={[undefined, undefined, count]}
        onClick={handleClick}
        onPointerOver={handleOver}
        onPointerOut={handleOut}
      >
        <boxGeometry args={[1, 1, 1]} />
        <meshStandardMaterial roughness={0.78} metalness={0.04} />
      </instancedMesh>

      <instancedMesh ref={backrestRef} args={[undefined, undefined, count]}>
        <boxGeometry args={[1, 1, 1]} />
        <meshStandardMaterial roughness={0.76} metalness={0.04} />
      </instancedMesh>

      {highlightedSeat && (
        <group position={[highlightedSeat.x, 0, highlightedSeat.y]}>
          <SelectionFootprint
            width={1.24}
            depth={1.08}
            color={highlightedSeat.id === selectedId ? theme.selectionColor : theme.hoverColor}
            selected={highlightedSeat.id === selectedId}
            hovered={highlightedSeat.id === hoveredId}
            motion={motion}
          />
          <Html
            position={[0, 1.56, -0.18]}
            center
            zIndexRange={[14, 0]}
            style={{ pointerEvents: 'none' }}
          >
            <div
              className={`space-map-r3f-pill${
                highlightedSeat.id === selectedId ? ' is-selected' : ''
              }`}
            >
              {highlightedSeat.userId && (
                <span
                  className="space-map-r3f-pill__dot"
                  data-activity={highlightedSeat.activity ?? 'unknown'}
                />
              )}
              <span className="space-map-r3f-pill__title">{highlightedSeat.label}</span>
              {highlightedSeat.personName && (
                <span className="space-map-r3f-pill__sub">{highlightedSeat.personName}</span>
              )}
            </div>
          </Html>
        </group>
      )}
    </group>
  )
}

export function RackCabinetModel({
  item,
  theme,
  textures,
  selected,
  hovered,
  motion,
  showLabel,
  ghost,
  telemetry,
  overlayMode = 'standard',
  onSelect,
  onDoubleClick,
  onHover,
  onPointerDown,
}: {
  item: ScenePlacement
  theme: SpaceThemePalette
  textures: SpaceProceduralTextures
  selected: boolean
  hovered: boolean
  motion: boolean
  showLabel: boolean
  ghost?: boolean
  telemetry?: RackTelemetrySummary
  overlayMode?: MachineRoomOverlayMode
  onSelect?: (id: string) => void
  onDoubleClick?: (id: string) => void
  onHover?: (id: string | undefined) => void
  onPointerDown?: (id: string, event: ThreeEvent<PointerEvent>) => void
}) {
  const units = item.rackUnits ?? 42
  const height = RACK_BASE + units * RACK_UNIT
  const halfW = RACK_WIDTH / 2 - 0.04
  const halfD = RACK_DEPTH / 2 - 0.04
  const emissiveTint = selected ? theme.selectionColor : hovered ? theme.hoverColor : '#000000'
  const emissiveIntensity = selected ? 0.22 : hovered ? 0.1 : 0

  const headerTexture = useMemo(
    () => (telemetry && !ghost ? getRackTelemetryTexture(telemetry, overlayMode, theme.isDark) : null),
    [ghost, overlayMode, telemetry, theme.isDark],
  )

  const metricRatio = useMemo(() => {
    if (!telemetry) return 0.35
    if (overlayMode === 'network') {
      return Math.min(1, Math.max(0.08, (telemetry.rxGbps + telemetry.txGbps) / 28))
    }
    if (overlayMode === 'thermal') {
      return Math.min(1, Math.max(0.08, (telemetry.outletTempC - 18) / 26))
    }
    return Math.min(1, Math.max(0.08, telemetry.avgCpuPct / 100))
  }, [overlayMode, telemetry])

  const barColor = telemetry
    ? overlayMode === 'standard'
      ? telemetryColor(telemetry.health)
      : ratioColor(Math.round(metricRatio * 100))
    : theme.accentSecondary
  const barHeight = Math.max(0.12, (height - RACK_BASE - 0.12) * metricRatio)

  return (
    <group
      position={[item.x, 0, item.y]}
      onClick={(e) => {
        if (ghost) return
        e.stopPropagation()
        onSelect?.(item.id)
      }}
      onDoubleClick={(e) => {
        if (ghost) return
        e.stopPropagation()
        onDoubleClick?.(item.id)
      }}
      onPointerOver={(e) => {
        if (ghost) return
        e.stopPropagation()
        onHover?.(item.id)
      }}
      onPointerOut={(e) => {
        if (ghost) return
        e.stopPropagation()
        onHover?.(undefined)
      }}
      onPointerDown={(e) => {
        if (ghost || !onPointerDown) return
        onPointerDown(item.id, e)
      }}
    >
      {!ghost && (
        <SelectionFootprint
          width={RACK_WIDTH}
          depth={RACK_DEPTH}
          color={selected ? theme.selectionColor : theme.hoverColor}
          selected={selected}
          hovered={hovered}
          motion={motion}
        />
      )}

      {/* Heavy steel plinth base */}
      <mesh position={[0, RACK_BASE / 2, 0]} castShadow={!ghost} receiveShadow={!ghost}>
        <boxGeometry args={[RACK_WIDTH, RACK_BASE, RACK_DEPTH]} />
        <meshStandardMaterial
          color={theme.rackOuter}
          roughness={0.42}
          metalness={0.68}
          emissive={emissiveTint}
          emissiveIntensity={emissiveIntensity}
          transparent={ghost}
          opacity={ghost ? 0.5 : 1}
        />
      </mesh>

      {/* Top crown with cable pass-through & illuminated status strip */}
      <mesh position={[0, height + 0.05, 0]} castShadow={!ghost}>
        <boxGeometry args={[RACK_WIDTH, 0.1, RACK_DEPTH]} />
        <meshStandardMaterial
          color={theme.rackHeader}
          roughness={0.36}
          metalness={0.7}
          emissive={emissiveTint}
          emissiveIntensity={emissiveIntensity}
          transparent={ghost}
          opacity={ghost ? 0.5 : 1}
        />
      </mesh>
      {!ghost && (
        <mesh position={[0, height + 0.052, RACK_DEPTH / 2 + 0.004]}>
          <boxGeometry args={[RACK_WIDTH * 0.84, 0.024, 0.012]} />
          <meshStandardMaterial
            color={selected ? theme.primaryHover : barColor}
            emissive={selected ? theme.primaryHover : barColor}
            emissiveIntensity={selected ? 1.35 : 0.95}
            roughness={0.2}
          />
        </mesh>
      )}

      {/* 4 vertical corner posts */}
      {([-halfW, halfW] as const).map((px) =>
        ([-halfD, halfD] as const).map((pz) => (
          <mesh key={`${px}:${pz}`} position={[px, height / 2, pz]} castShadow={!ghost}>
            <boxGeometry args={[0.068, height, 0.072]} />
            <meshStandardMaterial
              color={pz > 0 ? theme.rackRail : theme.rackOuter}
              roughness={0.38}
              metalness={0.72}
              transparent={ghost}
              opacity={ghost ? 0.45 : 1}
            />
          </mesh>
        )),
      )}

      {/* Front-left live Prometheus / SNMP vertical telemetry bar */}
      {!ghost && telemetry && (
        <group position={[-halfW, RACK_BASE + 0.06, RACK_DEPTH / 2 + 0.008]}>
          <mesh position={[0, (height - RACK_BASE - 0.12) / 2, 0]}>
            <boxGeometry args={[0.026, height - RACK_BASE - 0.12, 0.012]} />
            <meshStandardMaterial color="#0f172a" roughness={0.5} />
          </mesh>
          <mesh position={[0, barHeight / 2, 0.006]}>
            <boxGeometry args={[0.028, barHeight, 0.014]} />
            <meshStandardMaterial
              color={barColor}
              emissive={barColor}
              emissiveIntensity={overlayMode === 'standard' ? 0.85 : 1.35}
              roughness={0.2}
            />
          </mesh>
        </group>
      )}

      {/* Back solid steel enclosure + recessed side panels */}
      <mesh position={[0, (height + RACK_BASE) / 2, -halfD]} castShadow={!ghost}>
        <boxGeometry args={[RACK_WIDTH - 0.08, height - RACK_BASE, 0.04]} />
        <meshStandardMaterial
          color={theme.rackInner}
          roughness={0.55}
          metalness={0.55}
          transparent={ghost}
          opacity={ghost ? 0.4 : 1}
        />
      </mesh>
      {([-(RACK_WIDTH / 2 - 0.014), RACK_WIDTH / 2 - 0.014] as const).map((sx) => (
        <mesh key={sx} position={[sx, (height + RACK_BASE) / 2, -0.02]}>
          <boxGeometry args={[0.018, height - RACK_BASE - 0.04, RACK_DEPTH - 0.14]} />
          <meshStandardMaterial
            color={overlayMode === 'thermal' && telemetry ? barColor : theme.rackOuter}
            roughness={0.48}
            metalness={0.62}
            transparent
            opacity={ghost ? 0.25 : overlayMode === 'thermal' ? 0.36 : 0.4}
          />
        </mesh>
      ))}

      {/* Subtle perforated front cabinet door (lightweight standard material) */}
      {!ghost && (
        <mesh position={[0, (height + RACK_BASE) / 2, RACK_DEPTH / 2 - 0.012]}>
          <planeGeometry args={[RACK_WIDTH - 0.12, height - RACK_BASE - 0.04]} />
          <meshStandardMaterial
            color={theme.rackGlass}
            alphaMap={textures.rackDoorMesh}
            transparent
            opacity={theme.isDark ? 0.14 : 0.09}
            roughness={0.22}
            metalness={0.22}
            depthWrite={false}
          />
        </mesh>
      )}

      {/* 5U precision rail markers */}
      {!ghost &&
        Array.from({ length: Math.floor(units / 5) }, (_, idx) => {
          const u = (idx + 1) * 5
          const y = RACK_BASE + (u - 0.5) * RACK_UNIT
          return (
            <group key={u} position={[0, y, RACK_DEPTH / 2 + 0.004]}>
              <mesh position={[halfW, 0, 0]}>
                <boxGeometry args={[0.028, 0.014, 0.008]} />
                <meshBasicMaterial color={theme.accentSecondary} />
              </mesh>
            </group>
          )
        })}

      {/* GPU Sprite Top-of-Rack Telemetry Board (Prometheus CPU/Temp/Power + SNMP ports) */}
      {!ghost && headerTexture && (
        <sprite position={[0, height + 0.44, 0.05]} scale={[1.56, 0.455, 1]} renderOrder={14}>
          <spriteMaterial map={headerTexture} transparent depthTest={false} depthWrite={false} />
        </sprite>
      )}

      {!ghost && showLabel && !headerTexture && (
        <Html
          position={[0, height + 0.34, 0]}
          center
          zIndexRange={[10, 0]}
          style={{ pointerEvents: 'none' }}
        >
          <div className={`space-map-r3f-pill${selected ? ' is-selected' : ''}`}>
            <span className="space-map-r3f-pill__title">{item.label}</span>
            <span className="space-map-r3f-pill__sub">{units}U</span>
          </div>
        </Html>
      )}
    </group>
  )
}

export function EquipmentAssetModel({
  item,
  rack,
  theme,
  textures,
  selected,
  hovered,
  motion,
  showLabel,
  ghost,
  telemetry,
  overlayMode = 'standard',
  onSelect,
  onDoubleClick,
  onHover,
  onPointerDown,
}: {
  item: ScenePlacement
  rack?: ScenePlacement
  theme: SpaceThemePalette
  textures: SpaceProceduralTextures
  selected: boolean
  hovered: boolean
  motion: boolean
  showLabel: boolean
  ghost?: boolean
  telemetry?: DeviceTelemetryMetrics
  overlayMode?: MachineRoomOverlayMode
  onSelect?: (id: string) => void
  onDoubleClick?: (id: string) => void
  onHover?: (id: string | undefined) => void
  onPointerDown?: (id: string, event: ThreeEvent<PointerEvent>) => void
}) {
  const mounted = Boolean(rack && item.startUnit)
  const height = mounted ? Math.max((item.unitHeight ?? 1) * RACK_UNIT - 0.008, 0.044) : 0.32
  const breadth = mounted ? RACK_WIDTH - 0.16 : item.kind === 'network_device' ? 0.68 : 0.86
  const depth = mounted ? RACK_DEPTH - 0.16 : item.kind === 'server' ? 0.86 : 0.62
  const baseY = mounted && item.startUnit ? RACK_BASE + (item.startUnit - 1) * RACK_UNIT : 0.03
  const px = rack?.x ?? item.x
  const pz = rack?.y ?? item.y

  const statusHex = telemetry
    ? overlayMode === 'load'
      ? ratioColor(telemetry.cpuPct)
      : overlayMode === 'thermal'
        ? ratioColor(Math.round(((telemetry.tempC - 18) / 26) * 100))
        : overlayMode === 'network'
          ? ratioColor(Math.min(100, Math.round(((telemetry.rxMbps + telemetry.txMbps) / 16000) * 100)))
          : telemetryColor(telemetry.health)
    : '#10b981'

  const bodyColor =
    item.kind === 'switch'
      ? theme.switchChassis
      : item.kind === 'network_device'
        ? theme.deviceChassis
        : theme.serverChassis

  const frontMap =
    item.kind === 'switch'
      ? textures.switchFront
      : item.kind === 'network_device'
        ? textures.deviceFront
        : textures.serverFront

  const emissiveTint = selected
    ? theme.selectionColor
    : hovered
      ? theme.hoverColor
      : overlayMode !== 'standard' && telemetry
        ? statusHex
        : '#000000'
  const emissiveIntensity = selected
    ? 0.36
    : hovered
      ? 0.18
      : overlayMode !== 'standard' && telemetry
        ? 0.28
        : 0

  return (
    <group
      position={[px, baseY, pz]}
      onClick={(e) => {
        if (ghost) return
        e.stopPropagation()
        onSelect?.(item.id)
      }}
      onDoubleClick={(e) => {
        if (ghost) return
        e.stopPropagation()
        onDoubleClick?.(item.id)
      }}
      onPointerOver={(e) => {
        if (ghost) return
        e.stopPropagation()
        onHover?.(item.id)
      }}
      onPointerOut={(e) => {
        if (ghost) return
        e.stopPropagation()
        onHover?.(undefined)
      }}
      onPointerDown={(e) => {
        if (ghost || mounted || !onPointerDown) return
        onPointerDown(item.id, e)
      }}
    >
      {/* Standalone floor footprint & rubber feet */}
      {!mounted && !ghost && (
        <SelectionFootprint
          width={breadth}
          depth={depth}
          color={selected ? theme.selectionColor : theme.hoverColor}
          selected={selected}
          hovered={hovered}
          motion={motion}
        />
      )}

      {/* Metallic chassis body */}
      <mesh
        position={[0, height / 2, mounted ? 0.04 : 0]}
        castShadow={!ghost && !mounted}
        receiveShadow={!ghost}
      >
        <boxGeometry args={[breadth, height, depth]} />
        <meshStandardMaterial
          color={bodyColor}
          roughness={0.34}
          metalness={0.68}
          emissive={emissiveTint}
          emissiveIntensity={emissiveIntensity}
          transparent={ghost}
          opacity={ghost ? 0.52 : 1}
        />
      </mesh>

      {/* High-detail procedural front bezel */}
      {!ghost && (
        <mesh position={[0, height / 2, (mounted ? 0.04 : 0) + depth / 2 + 0.004]}>
          <planeGeometry args={[breadth - 0.016, height - 0.008]} />
          <meshStandardMaterial
            map={frontMap}
            roughness={0.4}
            metalness={0.35}
            emissive={selected ? theme.primary : '#000000'}
            emissiveIntensity={selected ? 0.25 : 0}
          />
        </mesh>
      )}

      {/* Live front telemetry LED strip per mounted/standalone asset */}
      {!ghost && telemetry && (
        <mesh position={[breadth / 2 - 0.045, height / 2, (mounted ? 0.04 : 0) + depth / 2 + 0.009]}>
          <boxGeometry args={[0.04, Math.max(0.022, height * 0.58), 0.01]} />
          <meshStandardMaterial
            color={statusHex}
            emissive={statusHex}
            emissiveIntensity={1.35}
            roughness={0.2}
          />
        </mesh>
      )}

      {/* Highlight frame when rack-mounted item is selected */}
      {mounted && (selected || hovered) && !ghost && (
        <mesh position={[0, height / 2, RACK_DEPTH / 2 + 0.012]}>
          <boxGeometry args={[breadth + 0.05, height + 0.022, 0.016]} />
          <meshBasicMaterial
            color={selected ? theme.selectionColor : theme.hoverColor}
            transparent
            opacity={selected ? 0.52 : 0.28}
            depthWrite={false}
          />
        </mesh>
      )}

      {!ghost && showLabel && (
        <Html
          position={[0, height + (mounted ? 0.1 : 0.3), mounted ? RACK_DEPTH / 2 + 0.04 : 0]}
          center
          zIndexRange={[12, 0]}
          style={{ pointerEvents: 'none' }}
        >
          <div className={`space-map-r3f-pill${selected ? ' is-selected' : ''}`}>
            <span className="space-map-r3f-pill__title">{item.label}</span>
            {mounted && item.startUnit !== undefined && (
              <span className="space-map-r3f-pill__sub">
                U{item.startUnit}
                {item.unitHeight && item.unitHeight > 1
                  ? `–${item.startUnit + item.unitHeight - 1}`
                  : ''}
                {telemetry ? ` · ${telemetry.cpuPct}%` : ''}
              </span>
            )}
          </div>
        </Html>
      )}
    </group>
  )
}

/**
 * Overhead Fiber Ladder & Animated SNMP Uplink Arcs between racks and core network gear.
 */
export function MachineRoomFiberLinks3D({
  placements,
  overlayMode,
  theme,
}: {
  placements: ScenePlacement[]
  overlayMode: MachineRoomOverlayMode
  theme: SpaceThemePalette
}) {
  const racks = useMemo(() => placements.filter((p) => p.kind === 'rack'), [placements])
  const standaloneNet = useMemo(
    () => placements.filter((p) => !p.rackId && (p.kind === 'network_device' || p.kind === 'switch')),
    [placements],
  )

  const links = useMemo(() => {
    if (racks.length < 2) return []
    const anchor = racks[0]
    const anchorY = RACK_BASE + (anchor.rackUnits ?? 42) * RACK_UNIT + 0.14
    const result: Array<{ id: string; points: [number, number, number][]; color: string }> = []

    for (let i = 1; i < racks.length; i += 1) {
      const target = racks[i]
      const targetY = RACK_BASE + (target.rackUnits ?? 42) * RACK_UNIT + 0.14
      const midY = Math.max(anchorY, targetY) + 0.55 + i * 0.12
      const curve = new QuadraticBezierCurve3(
        new Vector3(anchor.x, anchorY, anchor.y),
        new Vector3((anchor.x + target.x) / 2, midY, (anchor.y + target.y) / 2),
        new Vector3(target.x, targetY, target.y),
      )
      result.push({
        id: `${anchor.id}->${target.id}`,
        points: curve.getPoints(20).map((v) => [v.x, v.y, v.z]),
        color: overlayMode === 'network' ? '#22d3ee' : theme.primary,
      })
    }

    for (const dev of standaloneNet) {
      const curve = new QuadraticBezierCurve3(
        new Vector3(anchor.x, anchorY, anchor.y),
        new Vector3((anchor.x + dev.x) / 2, anchorY + 0.4, (anchor.y + dev.y) / 2),
        new Vector3(dev.x, 0.34, dev.y),
      )
      result.push({
        id: `${anchor.id}->${dev.id}`,
        points: curve.getPoints(20).map((v) => [v.x, v.y, v.z]),
        color: overlayMode === 'network' ? '#10b981' : theme.accentSecondary,
      })
    }

    return result
  }, [overlayMode, racks, standaloneNet, theme.accentSecondary, theme.primary])

  if (links.length === 0) return null

  return (
    <group>
      {links.map((link) => (
        <Line
          key={link.id}
          points={link.points}
          color={link.color}
          lineWidth={overlayMode === 'network' ? 2.6 : 1.3}
          transparent
          opacity={overlayMode === 'network' ? 0.92 : 0.42}
        />
      ))}
    </group>
  )
}

/** Architectural floor slab with subtle glass/steel perimeter curb and crisp grid */
export function ArchitecturalFloor({
  width,
  depth,
  floorKind,
  theme,
  perimeter,
  drawMode,
  onFloorClick,
  onFloorDoubleClick,
  onFloorMove,
  onFloorLeave,
}: {
  width: number
  depth: number
  floorKind: 'office' | 'machine_room'
  theme: SpaceThemePalette
  perimeter?: Array<[number, number]>
  drawMode?: boolean
  onFloorClick?: (x: number, y: number) => void
  onFloorDoubleClick?: (x: number, y: number) => void
  onFloorMove?: (x: number, y: number) => void
  onFloorLeave?: () => void
}) {
  const isMachine = floorKind === 'machine_room'
  const topColor = isMachine ? theme.machineFloorTop : theme.officeFloorTop
  const edgeColor = isMachine ? theme.machineFloorEdge : theme.officeFloorEdge
  const curbColor = isMachine ? theme.machineWallCurb : theme.officeWallCurb
  const majorColor = isMachine ? theme.machineGridMajor : theme.officeGridMajor
  const minorColor = isMachine ? theme.machineGridMinor : theme.officeGridMinor

  const hasCustomPerimeter = Boolean(perimeter && perimeter.length >= 3)

  const polygonShape = useMemo(() => {
    if (!perimeter || perimeter.length < 3) return null
    const s = new Shape()
    s.moveTo(perimeter[0][0], -perimeter[0][1])
    for (let i = 1; i < perimeter.length; i += 1) {
      s.lineTo(perimeter[i][0], -perimeter[i][1])
    }
    s.closePath()
    return s
  }, [perimeter])

  const perimeterOutline = useMemo(() => {
    if (!perimeter || perimeter.length < 3) return null
    const pts: Array<[number, number, number]> = perimeter.map(([x, z]) => [x, 0.015, z])
    pts.push([perimeter[0][0], 0.015, perimeter[0][1]])
    return pts
  }, [perimeter])

  const step = Math.max(1, 10 ** Math.max(0, Math.ceil(Math.log10(Math.max(width, depth) / 40))))
  const majorEvery = isMachine ? 2 : 5

  // Build crisp dual-weight architectural floor grid
  const { majorPositions, minorPositions } = useMemo(() => {
    if (hasCustomPerimeter) {
      return { majorPositions: new Float32Array(0), minorPositions: new Float32Array(0) }
    }
    const major: number[] = []
    const minor: number[] = []
    const pushSeg = (arr: number[], x1: number, z1: number, x2: number, z2: number) => {
      arr.push(x1, 0.004, z1, x2, 0.004, z2)
    }
    const subStep = drawMode ? Math.min(step, 0.5) : step
    const countX = Math.floor(width / subStep)
    for (let i = 1; i < countX; i++) {
      const x = i * subStep
      if (x >= width) break
      const isMajor = Math.abs(x % (step * majorEvery)) < 0.001
      pushSeg(isMajor ? major : minor, x, 0, x, depth)
    }
    const countZ = Math.floor(depth / subStep)
    for (let i = 1; i < countZ; i++) {
      const z = i * subStep
      if (z >= depth) break
      const isMajor = Math.abs(z % (step * majorEvery)) < 0.001
      pushSeg(isMajor ? major : minor, 0, z, width, z)
    }
    return {
      majorPositions: new Float32Array(major),
      minorPositions: new Float32Array(minor),
    }
  }, [width, depth, step, majorEvery, drawMode, hasCustomPerimeter])

  const curbHeight = isMachine ? 0.12 : 0.08
  const curbThick = 0.07

  const clampPt = (e: ThreeEvent<MouseEvent | PointerEvent>): [number, number] => [
    Math.max(0.25, Math.min(width - 0.25, e.point.x)),
    Math.max(0.25, Math.min(depth - 0.25, e.point.z)),
  ]

  if (hasCustomPerimeter && polygonShape) {
    return (
      <group>
        {/* Sculpted polygonal extruded architectural plinth slab matching CAD silhouette */}
        <mesh position={[0, -0.26, 0]} rotation={[-Math.PI / 2, 0, 0]} receiveShadow>
          <extrudeGeometry
            args={[
              polygonShape,
              {
                depth: 0.25,
                bevelEnabled: true,
                bevelThickness: 0.025,
                bevelSize: 0.04,
                bevelSegments: 2,
              },
            ]}
          />
          <meshStandardMaterial color={edgeColor} roughness={0.55} metalness={0.18} />
        </mesh>

        {/* Main walkable sculpted floor deck */}
        <mesh
          position={[0, 0.001, 0]}
          rotation={[-Math.PI / 2, 0, 0]}
          receiveShadow
          onClick={(e) => {
            if (!onFloorClick) return
            e.stopPropagation()
            const [x, y] = clampPt(e)
            onFloorClick(x, y)
          }}
          onDoubleClick={(e) => {
            if (!onFloorDoubleClick) return
            e.stopPropagation()
            const [x, y] = clampPt(e)
            onFloorDoubleClick(x, y)
          }}
          onPointerMove={(e) => {
            if (!onFloorMove) return
            const [x, y] = clampPt(e)
            onFloorMove(x, y)
          }}
          onPointerOut={() => onFloorLeave?.()}
        >
          <shapeGeometry args={[polygonShape]} />
          <meshStandardMaterial color={topColor} roughness={0.72} metalness={0.04} />
        </mesh>

        {/* Crisp perimeter architectural hairline outline */}
        {perimeterOutline && (
          <Line
            points={perimeterOutline}
            color={theme.primary}
            lineWidth={1.6}
            transparent
            opacity={0.55}
          />
        )}
      </group>
    )
  }

  return (
    <group>
      {/* Plinth architectural base slab */}
      <RoundedBox
        args={[width + 0.24, 0.22, depth + 0.24]}
        radius={0.04}
        smoothness={2}
        position={[width / 2, -0.12, depth / 2]}
        receiveShadow
      >
        <meshStandardMaterial color={edgeColor} roughness={0.55} metalness={isMachine ? 0.4 : 0.15} />
      </RoundedBox>

      {/* Main walkable floor surface */}
      <mesh
        position={[width / 2, -0.006, depth / 2]}
        receiveShadow
        onClick={(e) => {
          if (!onFloorClick) return
          e.stopPropagation()
          const [x, y] = clampPt(e)
          onFloorClick(x, y)
        }}
        onDoubleClick={(e) => {
          if (!onFloorDoubleClick) return
          e.stopPropagation()
          const [x, y] = clampPt(e)
          onFloorDoubleClick(x, y)
        }}
        onPointerMove={(e) => {
          if (!onFloorMove) return
          const [x, y] = clampPt(e)
          onFloorMove(x, y)
        }}
        onPointerOut={() => onFloorLeave?.()}
      >
        <boxGeometry args={[width, 0.012, depth]} />
        <meshStandardMaterial
          color={topColor}
          roughness={isMachine ? 0.58 : 0.72}
          metalness={isMachine ? 0.22 : 0.05}
        />
      </mesh>

      {/* Perimeter architectural curb frame */}
      <mesh position={[width / 2, curbHeight / 2, -curbThick / 2]} receiveShadow>
        <boxGeometry args={[width + curbThick * 2, curbHeight, curbThick]} />
        <meshStandardMaterial color={curbColor} roughness={0.4} metalness={isMachine ? 0.5 : 0.18} />
      </mesh>
      <mesh position={[width / 2, curbHeight / 2, depth + curbThick / 2]} receiveShadow>
        <boxGeometry args={[width + curbThick * 2, curbHeight, curbThick]} />
        <meshStandardMaterial color={curbColor} roughness={0.4} metalness={isMachine ? 0.5 : 0.18} />
      </mesh>
      <mesh position={[-curbThick / 2, curbHeight / 2, depth / 2]} receiveShadow>
        <boxGeometry args={[curbThick, curbHeight, depth]} />
        <meshStandardMaterial color={curbColor} roughness={0.4} metalness={isMachine ? 0.5 : 0.18} />
      </mesh>
      <mesh position={[width + curbThick / 2, curbHeight / 2, depth / 2]} receiveShadow>
        <boxGeometry args={[curbThick, curbHeight, depth]} />
        <meshStandardMaterial color={curbColor} roughness={0.4} metalness={isMachine ? 0.5 : 0.18} />
      </mesh>

      {/* Subtle translucent architectural glass back-wall accent (gives unmistakable room depth!) */}
      <mesh position={[width / 2, curbHeight + 0.28, -curbThick / 2]}>
        <boxGeometry args={[width, 0.52, 0.025]} />
        <meshPhysicalMaterial
          color={isMachine ? theme.accentSecondary : theme.primary}
          transparent
          opacity={theme.isDark ? 0.11 : 0.07}
          roughness={0.12}
          metalness={0.1}
          side={DoubleSide}
          depthWrite={false}
        />
      </mesh>

      {/* Subtle accent rail along top of glass back-wall */}
      <mesh position={[width / 2, curbHeight + 0.545, -curbThick / 2]}>
        <boxGeometry args={[width, 0.016, 0.032]} />
        <meshStandardMaterial
          color={isMachine ? theme.accentSecondary : theme.primary}
          emissive={isMachine ? theme.accentSecondary : theme.primary}
          emissiveIntensity={theme.isDark ? 0.45 : 0.18}
          roughness={0.3}
          metalness={0.6}
        />
      </mesh>

      {/* Dual-weight floor grid lines */}
      {minorPositions.length > 0 && (
        <lineSegments>
          <bufferGeometry>
            <bufferAttribute attach="attributes-position" args={[minorPositions, 3]} />
          </bufferGeometry>
          <lineBasicMaterial color={minorColor} transparent opacity={drawMode ? 0.65 : 0.45} />
        </lineSegments>
      )}
      {majorPositions.length > 0 && (
        <lineSegments>
          <bufferGeometry>
            <bufferAttribute attach="attributes-position" args={[majorPositions, 3]} />
          </bufferGeometry>
          <lineBasicMaterial color={majorColor} transparent opacity={drawMode ? 0.9 : 0.72} />
        </lineSegments>
      )}
    </group>
  )
}
