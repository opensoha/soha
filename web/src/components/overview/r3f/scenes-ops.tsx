import { Edges } from '@react-three/drei'
import { useFrame } from '@react-three/fiber'
import { useRef } from 'react'
import { DoubleSide } from 'three'
import type { Group, Mesh } from 'three'
import {
  ArchitecturalGlassMesh,
  ArchitecturalGridFloor,
  KineticParticlesField,
  LaserConduit,
  TelemetryAnchor,
  resolveTelemetryNode,
  type OverviewSceneProps,
} from './overview-r3f-primitives'
import { statusColorHex } from './overview-r3f-theme'

/* -------------------------------------------------------------------------- */
/* 5. Monitoring & Observability Telemetry Stage (monitoring)                 */
/*    Precision 3D Harmonic Signal Needles + Calibrated Radar Sweep           */
/* -------------------------------------------------------------------------- */
export function MonitoringTelemetryR3FScene({
  palette,
  nodesMap,
  activeId,
  motion,
  onHoverNode,
  onSelectNode,
}: OverviewSceneProps) {
  const waveGroupRef = useRef<Group>(null)
  const radarBeamRef = useRef<Mesh>(null)

  useFrame(({ clock }) => {
    if (!motion) return
    const t = clock.getElapsedTime()
    if (radarBeamRef.current) radarBeamRef.current.rotation.z = -t * 0.72
    if (waveGroupRef.current) {
      waveGroupRef.current.children.forEach((child, idx) => {
        const col = idx % 8
        const row = Math.floor(idx / 8)
        const h =
          0.32 +
          0.68 *
            (0.5 +
              0.32 * Math.sin(t * 2.2 + col * 0.58 + row * 0.7) +
              0.18 * Math.cos(t * 1.4 - col * 0.4 + row * 0.9))
        child.scale.y = h
        child.position.y = -1.35 + h * 0.45
      })
    }
  })

  const signalHub = resolveTelemetryNode(nodesMap, 'signal-hub', 'SIGNALS', 'healthy')
  const criticalSignal = resolveTelemetryNode(nodesMap, 'critical-signal', 'CRITICAL', 'healthy')
  const promMetrics = resolveTelemetryNode(nodesMap, 'prom-metrics', 'METRICS', 'primary')
  const eventBus = resolveTelemetryNode(nodesMap, 'event-bus', 'EVENTS', 'primary')

  const beacons: Array<{
    node: ReturnType<typeof resolveTelemetryNode>
    pos: [number, number, number]
    tall?: boolean
  }> = [
    { node: signalHub, pos: [0, 0.25, 0], tall: true },
    { node: promMetrics, pos: [-2.3, -0.1, 0.85] },
    { node: criticalSignal, pos: [2.3, -0.05, 0.8] },
    { node: eventBus, pos: [0, 0.05, -2.05] },
  ]

  return (
    <group>
      <ArchitecturalGridFloor radius={4.0} y={-1.45} palette={palette} motion={motion} />
      <KineticParticlesField palette={palette} motion={motion} count={30} />

      {/* Sweeping radar sector wedge */}
      <mesh ref={radarBeamRef} position={[0, -1.43, 0]} rotation={[-Math.PI / 2, 0, 0]}>
        <ringGeometry args={[0.15, 2.75, 48, 1, 0, Math.PI * 0.34]} />
        <meshBasicMaterial
          color={palette.primary}
          transparent
          opacity={palette.isLight ? 0.09 : 0.14}
          side={DoubleSide}
        />
      </mesh>

      {/* Ultra-slim architectural 8x4 harmonic signal needle matrix */}
      <group ref={waveGroupRef}>
        {Array.from({ length: 32 }, (_, idx) => {
          const col = idx % 8
          const row = Math.floor(idx / 8)
          const x = (col - 3.5) * 0.42
          const z = (row - 1.5) * 0.46
          const c = (col + row) % 2 === 0 ? palette.primary : palette.secondary
          return (
            <mesh key={idx} position={[x, -0.95, z]}>
              <boxGeometry args={[0.075, 0.9, 0.075]} />
              <meshPhysicalMaterial
                color={c}
                emissive={c}
                emissiveIntensity={palette.isLight ? 0.16 : 0.45}
                roughness={0.18}
                transparent
                opacity={activeId ? 0.22 : palette.isLight ? 0.38 : 0.48}
              />
              <Edges threshold={15} color={c} />
            </mesh>
          )
        })}
      </group>

      {/* Telemetry Beacons + Laser Links */}
      {beacons.map(({ node, pos, tall }, idx) => {
        const c = statusColorHex(node.status ?? 'primary', palette)
        const focused = activeId === node.id
        const dimmed = activeId !== null && !focused
        const hot = focused || activeId === signalHub.id
        return (
          <group key={node.id}>
            {idx > 0 && (
              <LaserConduit
                from={[0, 0.25, 0]}
                to={pos}
                arcHeight={0.42}
                color={c}
                pulseColor={palette.secondary}
                highlighted={hot}
                dimmed={activeId !== null && !hot}
                motion={motion}
                speed={0.55}
              />
            )}
            <TelemetryAnchor
              node={node}
              position={pos}
              palette={palette}
              activeId={activeId}
              motion={motion}
              labelOffset={[0, tall ? 1.05 : 0.78, 0]}
              onHover={onHoverNode}
              onSelect={onSelectNode}
            >
              <ArchitecturalGlassMesh
                color={c}
                edgeColor={c}
                palette={palette}
                focused={focused}
                dimmed={dimmed}
                opacity={0.26}
              >
                {tall ? (
                  <octahedronGeometry args={[0.42, 0]} />
                ) : (
                  <cylinderGeometry args={[0.26, 0.26, 0.56, 6]} />
                )}
              </ArchitecturalGlassMesh>
              {tall && (
                <mesh rotation={[Math.PI / 2, 0, 0]}>
                  <ringGeometry args={[0.66, 0.685, 48]} />
                  <meshBasicMaterial
                    color={c}
                    transparent
                    opacity={focused ? 0.92 : 0.52}
                    side={DoubleSide}
                  />
                </mesh>
              )}
            </TelemetryAnchor>
          </group>
        )
      })}
    </group>
  )
}

/* -------------------------------------------------------------------------- */
/* 6. Identity & Zero-Trust Security Perimeter (identity / security)          */
/*    3-Layer Concentric Hexagonal Glass Shield + Cryptographic Rings         */
/* -------------------------------------------------------------------------- */
export function IdentityZeroTrustR3FScene({
  palette,
  nodesMap,
  activeId,
  motion,
  onHoverNode,
  onSelectNode,
}: OverviewSceneProps) {
  const lockRingARef = useRef<Mesh>(null)
  const lockRingBRef = useRef<Mesh>(null)
  const layersRef = useRef<Group>(null)

  useFrame(({ clock }) => {
    if (!motion) return
    const t = clock.getElapsedTime()
    if (lockRingARef.current) lockRingARef.current.rotation.z = t * 0.34
    if (lockRingBRef.current) lockRingBRef.current.rotation.z = -t * 0.26
    if (layersRef.current) {
      layersRef.current.children.forEach((child, idx) => {
        child.position.z = (idx - 1) * (0.2 + Math.sin(t * 1.4) * 0.04)
      })
    }
  })

  const trustCore = resolveTelemetryNode(nodesMap, 'trust-core', 'ZERO-TRUST', 'primary')
  const oidcIdp = resolveTelemetryNode(nodesMap, 'oidc-idp', 'IDP / SSO', 'healthy')
  const outpost = resolveTelemetryNode(nodesMap, 'ztna-outpost', 'OUTPOST', 'primary')
  const sessions = resolveTelemetryNode(nodesMap, 'sessions-live', 'SESSIONS', 'healthy')

  const satellites: Array<{
    node: ReturnType<typeof resolveTelemetryNode>
    pos: [number, number, number]
  }> = [
    { node: oidcIdp, pos: [-2.3, -0.05, 0.8] },
    { node: outpost, pos: [2.3, -0.05, 0.8] },
    { node: sessions, pos: [0, 0.1, -2.05] },
  ]

  const coreColor = statusColorHex(trustCore.status ?? 'primary', palette)
  const coreFocused = activeId === trustCore.id
  const coreDimmed = activeId !== null && !coreFocused

  return (
    <group>
      <ArchitecturalGridFloor radius={3.9} y={-1.45} palette={palette} motion={motion} />
      <KineticParticlesField palette={palette} motion={motion} count={30} />

      {/* Central Concentric Layered Hexagonal Glass Vault Shield */}
      <TelemetryAnchor
        node={trustCore}
        position={[0, 0.2, 0]}
        palette={palette}
        activeId={activeId}
        motion={motion}
        labelOffset={[0, 1.38, 0]}
        onHover={onHoverNode}
        onSelect={onSelectNode}
      >
        <group ref={layersRef}>
          {[0.76, 0.56, 0.36].map((r, idx) => (
            <group key={r} position={[0, 0, (idx - 1) * 0.2]}>
              <group rotation={[Math.PI / 2, 0, 0]}>
                <ArchitecturalGlassMesh
                  color={idx === 2 ? coreColor : palette.secondary}
                  edgeColor={idx === 2 ? coreColor : palette.primary}
                  palette={palette}
                  focused={coreFocused}
                  dimmed={coreDimmed}
                  opacity={0.18 + idx * 0.08}
                >
                  <cylinderGeometry args={[r, r, 0.045, 6]} />
                </ArchitecturalGlassMesh>
              </group>
            </group>
          ))}
        </group>

        {/* Dual calibrated cryptographic lock rings */}
        <mesh ref={lockRingARef}>
          <ringGeometry args={[1.05, 1.075, 48, 1, 0, Math.PI * 1.45]} />
          <meshBasicMaterial
            color={coreColor}
            transparent
            opacity={coreDimmed ? 0.18 : 0.78}
            side={DoubleSide}
          />
        </mesh>
        <mesh ref={lockRingBRef}>
          <ringGeometry args={[1.24, 1.26, 64, 1, Math.PI * 0.3, Math.PI * 1.3]} />
          <meshBasicMaterial
            color={palette.secondary}
            transparent
            opacity={coreDimmed ? 0.14 : 0.55}
            side={DoubleSide}
          />
        </mesh>
      </TelemetryAnchor>

      {/* Slim Key-Monolith Satellites + Verification Laser Conduits */}
      {satellites.map(({ node, pos }) => {
        const c = statusColorHex(node.status ?? 'primary', palette)
        const focused = activeId === node.id
        const dimmed = activeId !== null && !focused
        const hot = focused || coreFocused
        return (
          <group key={node.id}>
            <LaserConduit
              from={[0, 0.2, 0]}
              to={pos}
              arcHeight={0.44}
              color={c}
              pulseColor={palette.secondary}
              highlighted={hot}
              dimmed={activeId !== null && !hot}
              motion={motion}
              speed={0.5}
            />
            <TelemetryAnchor
              node={node}
              position={pos}
              palette={palette}
              activeId={activeId}
              motion={motion}
              labelOffset={[0, 0.88, 0]}
              onHover={onHoverNode}
              onSelect={onSelectNode}
            >
              <ArchitecturalGlassMesh
                color={c}
                edgeColor={c}
                palette={palette}
                focused={focused}
                dimmed={dimmed}
                opacity={0.22}
              >
                <boxGeometry args={[0.38, 0.96, 0.38]} />
              </ArchitecturalGlassMesh>
              <mesh position={[0, 0.58, 0]}>
                <octahedronGeometry args={[0.085, 0]} />
                <meshBasicMaterial color={c} transparent opacity={dimmed ? 0.25 : 0.95} />
              </mesh>
            </TelemetryAnchor>
          </group>
        )
      })}
    </group>
  )
}

/* -------------------------------------------------------------------------- */
/* 7. Settings & Governance Chronometer Stage (governance)                    */
/*    Precision 3-Axis Architectural Astrolabe + Floating Glass Ledgers       */
/* -------------------------------------------------------------------------- */
export function GovernanceChronometerR3FScene({
  palette,
  nodesMap,
  activeId,
  motion,
  onHoverNode,
  onSelectNode,
}: OverviewSceneProps) {
  const ring1Ref = useRef<Mesh>(null)
  const ring2Ref = useRef<Mesh>(null)
  const ring3Ref = useRef<Mesh>(null)
  const coreRef = useRef<Mesh>(null)

  useFrame(({ clock }) => {
    if (!motion) return
    const t = clock.getElapsedTime()
    if (ring1Ref.current) ring1Ref.current.rotation.z = t * 0.24
    if (ring2Ref.current) ring2Ref.current.rotation.x = t * 0.3
    if (ring3Ref.current) ring3Ref.current.rotation.y = -t * 0.22
    if (coreRef.current) coreRef.current.rotation.y = t * 0.35
  })

  const trustCore = resolveTelemetryNode(nodesMap, 'trust-core', 'DIRECTORY', 'primary')
  const rbacGuard = resolveTelemetryNode(nodesMap, 'rbac-guard', 'RBAC', 'healthy')
  const orgTeams = resolveTelemetryNode(nodesMap, 'org-teams', 'TEAMS', 'primary')
  const auditLedger = resolveTelemetryNode(nodesMap, 'audit-ledger', 'AUDIT LEDGER', 'primary')

  const coreColor = statusColorHex(trustCore.status ?? 'primary', palette)
  const coreFocused = activeId === trustCore.id
  const coreDimmed = activeId !== null && !coreFocused

  const rbacColor = statusColorHex(rbacGuard.status ?? 'healthy', palette)
  const auditColor = statusColorHex(auditLedger.status ?? 'primary', palette)
  const teamsColor = statusColorHex(orgTeams.status ?? 'primary', palette)

  return (
    <group>
      <ArchitecturalGridFloor radius={3.95} y={-1.45} palette={palette} motion={motion} />
      <KineticParticlesField palette={palette} motion={motion} count={32} />

      {/* Central Precision 3-Axis Meridian Astrolabe */}
      <TelemetryAnchor
        node={trustCore}
        position={[0, 0.22, 0]}
        palette={palette}
        activeId={activeId}
        motion={motion}
        labelOffset={[0, 1.48, 0]}
        onHover={onHoverNode}
        onSelect={onSelectNode}
      >
        <mesh ref={coreRef}>
          <dodecahedronGeometry args={[0.42, 0]} />
          <meshPhysicalMaterial
            color={coreColor}
            emissive={coreColor}
            emissiveIntensity={palette.isLight ? 0.18 : 0.45}
            roughness={0.12}
            clearcoat={1}
            transparent
            opacity={coreDimmed ? 0.18 : 0.36}
          />
          <Edges threshold={1} scale={1.005} color={coreColor} />
        </mesh>

        {/* Ultra-thin precision meridian gimbal rings */}
        <mesh ref={ring1Ref} rotation={[Math.PI / 2, 0, 0]}>
          <torusGeometry args={[0.92, 0.012, 8, 72]} />
          <meshBasicMaterial color={palette.edge} transparent opacity={coreDimmed ? 0.2 : 0.68} />
        </mesh>
        <mesh ref={ring2Ref} rotation={[Math.PI / 3, 0.5, 0]}>
          <torusGeometry args={[1.14, 0.01, 8, 72]} />
          <meshBasicMaterial color={coreColor} transparent opacity={coreDimmed ? 0.18 : 0.8} />
        </mesh>
        <mesh ref={ring3Ref} rotation={[-Math.PI / 4, 0, 0.4]}>
          <torusGeometry args={[1.34, 0.008, 8, 72]} />
          <meshBasicMaterial color={palette.secondary} transparent opacity={coreDimmed ? 0.15 : 0.56} />
        </mesh>
      </TelemetryAnchor>

      {/* RBAC Guard Slim Glass Monolith */}
      <LaserConduit
        from={[0, 0.22, 0]}
        to={[-2.3, -0.05, 0.8]}
        arcHeight={0.44}
        color={rbacColor}
        highlighted={coreFocused || activeId === rbacGuard.id}
        dimmed={activeId !== null && !coreFocused && activeId !== rbacGuard.id}
        motion={motion}
      />
      <TelemetryAnchor
        node={rbacGuard}
        position={[-2.3, -0.1, 0.8]}
        palette={palette}
        activeId={activeId}
        motion={motion}
        labelOffset={[0, 0.9, 0]}
        onHover={onHoverNode}
        onSelect={onSelectNode}
      >
        <ArchitecturalGlassMesh
          color={rbacColor}
          edgeColor={rbacColor}
          palette={palette}
          focused={activeId === rbacGuard.id}
          dimmed={activeId !== null && activeId !== rbacGuard.id}
          opacity={0.22}
        >
          <boxGeometry args={[0.66, 0.86, 0.14]} />
        </ArchitecturalGlassMesh>
        <group position={[0, 0, 0.16]}>
          <ArchitecturalGlassMesh
            color={palette.glass}
            edgeColor={rbacColor}
            palette={palette}
            focused={activeId === rbacGuard.id}
            dimmed={activeId !== null && activeId !== rbacGuard.id}
            opacity={0.14}
          >
            <boxGeometry args={[0.46, 0.62, 0.06]} />
          </ArchitecturalGlassMesh>
        </group>
      </TelemetryAnchor>

      {/* Immutable Stacked Wafer Glass Audit Ledger */}
      <LaserConduit
        from={[0, 0.22, 0]}
        to={[2.3, -0.05, 0.78]}
        arcHeight={0.44}
        color={auditColor}
        highlighted={coreFocused || activeId === auditLedger.id}
        dimmed={activeId !== null && !coreFocused && activeId !== auditLedger.id}
        motion={motion}
      />
      <TelemetryAnchor
        node={auditLedger}
        position={[2.3, -0.35, 0.78]}
        palette={palette}
        activeId={activeId}
        motion={motion}
        labelOffset={[0, 1.02, 0]}
        onHover={onHoverNode}
        onSelect={onSelectNode}
      >
        {[0, 0.17, 0.34, 0.51].map((y, idx) => (
          <group key={y} position={[0, y, 0]}>
            <ArchitecturalGlassMesh
              color={idx === 3 ? auditColor : palette.glass}
              edgeColor={idx === 3 ? auditColor : palette.edge}
              palette={palette}
              focused={activeId === auditLedger.id}
              dimmed={activeId !== null && activeId !== auditLedger.id}
              opacity={idx === 3 ? 0.3 : 0.16}
            >
              <boxGeometry args={[0.78, 0.055, 0.66]} />
            </ArchitecturalGlassMesh>
          </group>
        ))}
      </TelemetryAnchor>

      {/* Organization & Teams Triangular Node Cluster */}
      <LaserConduit
        from={[0, 0.22, 0]}
        to={[0, 0.05, -2.05]}
        arcHeight={0.42}
        color={teamsColor}
        highlighted={coreFocused || activeId === orgTeams.id}
        dimmed={activeId !== null && !coreFocused && activeId !== orgTeams.id}
        motion={motion}
      />
      <TelemetryAnchor
        node={orgTeams}
        position={[0, 0.0, -2.05]}
        palette={palette}
        activeId={activeId}
        motion={motion}
        labelOffset={[0, 0.76, 0]}
        onHover={onHoverNode}
        onSelect={onSelectNode}
      >
        {[-0.3, 0, 0.3].map((x, idx) => (
          <group key={x} position={[x, idx === 1 ? 0.14 : 0, idx === 1 ? -0.18 : 0.14]}>
            <ArchitecturalGlassMesh
              color={teamsColor}
              edgeColor={teamsColor}
              palette={palette}
              focused={activeId === orgTeams.id}
              dimmed={activeId !== null && activeId !== orgTeams.id}
              opacity={0.26}
            >
              <octahedronGeometry args={[0.18, 0]} />
            </ArchitecturalGlassMesh>
          </group>
        ))}
      </TelemetryAnchor>
    </group>
  )
}
