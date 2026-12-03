import { Edges, Line } from '@react-three/drei'
import { useFrame } from '@react-three/fiber'
import { useMemo, useRef } from 'react'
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
/* 1. Kubernetes Platform Control Plane (platform)                            */
/*    Architectural Hex-Wafer Tower + Counter-Rotating Wireframe Halos        */
/* -------------------------------------------------------------------------- */
export function PlatformK8sR3FScene({
  palette,
  nodesMap,
  activeId,
  motion,
  onHoverNode,
  onSelectNode,
}: OverviewSceneProps) {
  const outerRingRef = useRef<Mesh>(null)
  const innerRingRef = useRef<Mesh>(null)
  const crystalRef = useRef<Mesh>(null)

  useFrame(({ clock }) => {
    if (!motion) return
    const t = clock.getElapsedTime()
    if (outerRingRef.current) outerRingRef.current.rotation.z = t * 0.24
    if (innerRingRef.current) innerRingRef.current.rotation.z = -t * 0.38
    if (crystalRef.current) {
      crystalRef.current.rotation.y = t * 0.55
      crystalRef.current.position.y = 0.56 + Math.sin(t * 1.8) * 0.06
    }
  })

  const apiCore = resolveTelemetryNode(nodesMap, 'api-core', 'API-SERVER', 'primary')
  const nodesPool = resolveTelemetryNode(nodesMap, 'nodes-pool', 'NODES', 'healthy')
  const deployments = resolveTelemetryNode(nodesMap, 'deployments', 'DEPLOYMENTS', 'primary')
  const riskPods = resolveTelemetryNode(nodesMap, 'risk-pods', 'PODS', 'healthy')
  const alerts = resolveTelemetryNode(nodesMap, 'cluster-alerts', 'ALERTS', 'healthy')

  const satellites: Array<{
    node: ReturnType<typeof resolveTelemetryNode>
    pos: [number, number, number]
    layers: number
  }> = [
    { node: nodesPool, pos: [-2.25, -0.35, 1.05], layers: 3 },
    { node: deployments, pos: [2.25, -0.25, 0.95], layers: 4 },
    { node: riskPods, pos: [-1.95, -0.4, -1.65], layers: 2 },
    { node: alerts, pos: [1.95, -0.35, -1.55], layers: 3 },
  ]

  const coreColor = statusColorHex(apiCore.status ?? 'primary', palette)
  const coreFocused = activeId === apiCore.id
  const coreDimmed = activeId !== null && !coreFocused

  return (
    <group>
      <ArchitecturalGridFloor radius={3.9} y={-1.45} palette={palette} motion={motion} />
      <KineticParticlesField palette={palette} motion={motion} count={32} />

      {/* Central Hexagonal Glass Control Tower */}
      <TelemetryAnchor
        node={apiCore}
        position={[0, -0.2, 0]}
        palette={palette}
        activeId={activeId}
        motion={motion}
        labelOffset={[0, 1.38, 0]}
        onHover={onHoverNode}
        onSelect={onSelectNode}
      >
        {/* 3 thin translucent hexagonal strata wafers */}
        {[-0.36, -0.1, 0.16].map((y, idx) => (
          <group key={idx} position={[0, y, 0]}>
            <ArchitecturalGlassMesh
              color={idx === 2 ? coreColor : palette.secondary}
              edgeColor={idx === 2 ? coreColor : palette.edge}
              palette={palette}
              focused={coreFocused}
              dimmed={coreDimmed}
              opacity={palette.isLight ? 0.2 : 0.24}
            >
              <cylinderGeometry args={[0.78 - idx * 0.12, 0.8 - idx * 0.12, 0.065, 6]} />
            </ArchitecturalGlassMesh>
          </group>
        ))}

        {/* Crisp floating central wireframe crystal */}
        <mesh ref={crystalRef} position={[0, 0.56, 0]}>
          <octahedronGeometry args={[0.34, 0]} />
          <meshPhysicalMaterial
            color={coreColor}
            emissive={coreColor}
            emissiveIntensity={palette.isLight ? 0.24 : 0.62}
            roughness={0.12}
            clearcoat={1}
            transparent
            opacity={coreDimmed ? 0.3 : 0.58}
          />
          <Edges threshold={10} scale={1.01} color={coreColor} />
        </mesh>

        {/* Dual razor-thin orbital rings */}
        <mesh ref={outerRingRef} position={[0, 0.22, 0]} rotation={[Math.PI / 2.2, 0.14, 0]}>
          <torusGeometry args={[1.18, 0.011, 8, 72]} />
          <meshBasicMaterial
            color={palette.primary}
            transparent
            opacity={coreDimmed ? 0.2 : 0.72}
          />
        </mesh>
        <mesh ref={innerRingRef} position={[0, 0.34, 0]} rotation={[Math.PI / 1.85, -0.22, 0]}>
          <torusGeometry args={[0.92, 0.008, 8, 64]} />
          <meshBasicMaterial
            color={palette.secondary}
            transparent
            opacity={coreDimmed ? 0.18 : 0.58}
          />
        </mesh>
      </TelemetryAnchor>

      {/* Wafer-Thin Satellite Node Stacks + Precision Optical Conduits */}
      {satellites.map(({ node, pos, layers }) => {
        const c = statusColorHex(node.status ?? 'primary', palette)
        const focused = activeId === node.id
        const dimmed = activeId !== null && !focused
        const conduitHot = focused || coreFocused
        return (
          <group key={node.id}>
            <LaserConduit
              from={[0, 0.05, 0]}
              to={[pos[0], pos[1] + 0.18, pos[2]]}
              arcHeight={0.55}
              color={c}
              pulseColor={palette.secondary}
              highlighted={conduitHot}
              dimmed={activeId !== null && !conduitHot}
              motion={motion}
              speed={0.44}
            />
            <TelemetryAnchor
              node={node}
              position={pos}
              palette={palette}
              activeId={activeId}
              motion={motion}
              labelOffset={[0, 0.26 + layers * 0.16 + 0.28, 0]}
              onHover={onHoverNode}
              onSelect={onSelectNode}
            >
              {Array.from({ length: layers }, (_, idx) => (
                <group key={idx} position={[0, idx * 0.15, 0]}>
                  <ArchitecturalGlassMesh
                    color={idx === layers - 1 ? c : palette.glass}
                    edgeColor={idx === layers - 1 ? c : palette.edge}
                    palette={palette}
                    focused={focused}
                    dimmed={dimmed}
                    opacity={idx === layers - 1 ? 0.34 : 0.18}
                  >
                    <boxGeometry args={[0.74 - idx * 0.04, 0.055, 0.74 - idx * 0.04]} />
                  </ArchitecturalGlassMesh>
                </group>
              ))}
              {/* Micro status beacon crystal */}
              <mesh position={[0, layers * 0.15 + 0.12, 0]}>
                <octahedronGeometry args={[0.075, 0]} />
                <meshBasicMaterial color={c} transparent opacity={dimmed ? 0.3 : 1} />
              </mesh>
            </TelemetryAnchor>
          </group>
        )
      })}
    </group>
  )
}

/* -------------------------------------------------------------------------- */
/* 2. Compute & GPU Fabric Workbench (compute)                                */
/*    Ultra-Slim Blade Array with Live Harmonic LED Wave & Fiber Bus          */
/* -------------------------------------------------------------------------- */
export function ComputeRackR3FScene({
  palette,
  nodesMap,
  activeId,
  motion,
  onHoverNode,
  onSelectNode,
}: OverviewSceneProps) {
  const bladesRef = useRef<Group>(null)

  useFrame(({ clock }) => {
    if (!motion || !bladesRef.current) return
    const t = clock.getElapsedTime()
    bladesRef.current.children.forEach((child, idx) => {
      const wave = Math.sin(t * 2.2 - idx * 0.55)
      child.position.z = wave * 0.075
    })
  })

  const vmFleet = resolveTelemetryNode(nodesMap, 'vm-fleet', 'VMS', 'primary')
  const vmAlert = resolveTelemetryNode(nodesMap, 'vm-alert', 'GPU-BLADES', 'healthy')
  const virtConn = resolveTelemetryNode(nodesMap, 'virt-conn', 'HYPERVISOR', 'healthy')
  const runtimeSvc = resolveTelemetryNode(nodesMap, 'runtime-svc', 'CONTAINERS', 'primary')
  const runtimeHosts = resolveTelemetryNode(nodesMap, 'runtime-hosts', 'HOSTS', 'healthy')
  const tasksNode = resolveTelemetryNode(nodesMap, 'tasks-node', 'TASKS', 'primary')

  const satellites: Array<{
    node: ReturnType<typeof resolveTelemetryNode>
    pos: [number, number, number]
    width: number
  }> = [
    { node: virtConn, pos: [-2.35, -0.35, 0.85], width: 0.72 },
    { node: runtimeSvc, pos: [2.35, -0.25, 0.85], width: 0.72 },
    { node: runtimeHosts, pos: [-2.05, -0.4, -1.55], width: 0.64 },
    { node: tasksNode, pos: [2.05, -0.35, -1.5], width: 0.64 },
  ]

  const fleetColor = statusColorHex(vmFleet.status ?? 'primary', palette)
  const alertColor = statusColorHex(vmAlert.status ?? 'healthy', palette)
  const coreFocused = activeId === vmFleet.id || activeId === vmAlert.id

  return (
    <group>
      <ArchitecturalGridFloor radius={4.0} y={-1.45} palette={palette} motion={motion} />
      <KineticParticlesField palette={palette} motion={motion} count={28} />

      {/* Central Precision Blade Tower (Left Spine: VM Fleet) */}
      <TelemetryAnchor
        node={vmFleet}
        position={[-0.68, -0.15, 0]}
        palette={palette}
        activeId={activeId}
        motion={motion}
        labelOffset={[0, 1.32, 0]}
        onHover={onHoverNode}
        onSelect={onSelectNode}
      >
        {/* Outer minimalist wireframe chassis frame */}
        <ArchitecturalGlassMesh
          color={palette.glass}
          edgeColor={activeId === vmFleet.id ? fleetColor : palette.edge}
          palette={palette}
          focused={activeId === vmFleet.id}
          dimmed={activeId !== null && activeId !== vmFleet.id}
          opacity={0.14}
        >
          <boxGeometry args={[1.02, 1.95, 0.86]} />
        </ArchitecturalGlassMesh>

        {/* Animated wafer-thin compute blades inside chassis */}
        <group ref={bladesRef}>
          {[-0.68, -0.41, -0.14, 0.13, 0.4, 0.67].map((y, idx) => (
            <group key={idx} position={[0, y, 0]}>
              <ArchitecturalGlassMesh
                color={idx % 2 === 0 ? fleetColor : palette.secondary}
                edgeColor={idx % 2 === 0 ? fleetColor : palette.secondary}
                palette={palette}
                focused={activeId === vmFleet.id}
                dimmed={activeId !== null && activeId !== vmFleet.id}
                opacity={0.28}
              >
                <boxGeometry args={[0.88, 0.05, 0.74]} />
              </ArchitecturalGlassMesh>
              {/* Glowing front telemetry hairline */}
              <mesh position={[0, 0, 0.375]}>
                <boxGeometry args={[0.66, 0.016, 0.01]} />
                <meshBasicMaterial color={idx === 5 ? palette.healthy : fleetColor} />
              </mesh>
            </group>
          ))}
        </group>
      </TelemetryAnchor>

      {/* Right Twin Spine: Accelerator / GPU Array */}
      <TelemetryAnchor
        node={vmAlert}
        position={[0.72, -0.15, -0.15]}
        palette={palette}
        activeId={activeId}
        motion={motion}
        labelOffset={[0, 1.28, 0]}
        onHover={onHoverNode}
        onSelect={onSelectNode}
      >
        <ArchitecturalGlassMesh
          color={palette.glass}
          edgeColor={activeId === vmAlert.id ? alertColor : palette.edge}
          palette={palette}
          focused={activeId === vmAlert.id}
          dimmed={activeId !== null && activeId !== vmAlert.id}
          opacity={0.14}
        >
          <boxGeometry args={[0.96, 1.82, 0.82]} />
        </ArchitecturalGlassMesh>
        {[-0.56, -0.2, 0.16, 0.52].map((y, idx) => (
          <group key={idx} position={[0, y, 0]}>
            <ArchitecturalGlassMesh
              color={alertColor}
              edgeColor={alertColor}
              palette={palette}
              focused={activeId === vmAlert.id}
              dimmed={activeId !== null && activeId !== vmAlert.id}
              opacity={0.26}
            >
              <boxGeometry args={[0.82, 0.09, 0.68]} />
            </ArchitecturalGlassMesh>
          </group>
        ))}
      </TelemetryAnchor>

      {/* Cross-spine high-speed fabric bridge */}
      <LaserConduit
        from={[-0.18, 0.35, 0]}
        to={[0.24, 0.35, -0.15]}
        arcHeight={0.18}
        color={palette.primary}
        pulseColor={palette.secondary}
        highlighted={coreFocused}
        dimmed={activeId !== null && !coreFocused}
        motion={motion}
        speed={0.85}
        packetCount={2}
      />

      {/* Satellite Compute Nodes */}
      {satellites.map(({ node, pos, width }) => {
        const c = statusColorHex(node.status ?? 'primary', palette)
        const focused = activeId === node.id
        const dimmed = activeId !== null && !focused
        const hot = focused || coreFocused
        return (
          <group key={node.id}>
            <LaserConduit
              from={[pos[0] < 0 ? -0.68 : 0.72, -0.1, 0]}
              to={[pos[0], pos[1] + 0.12, pos[2]]}
              arcHeight={0.44}
              color={c}
              highlighted={hot}
              dimmed={activeId !== null && !hot}
              motion={motion}
              speed={0.48}
            />
            <TelemetryAnchor
              node={node}
              position={pos}
              palette={palette}
              activeId={activeId}
              motion={motion}
              labelOffset={[0, 0.72, 0]}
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
                <boxGeometry args={[width, 0.14, width]} />
              </ArchitecturalGlassMesh>
              <group position={[0, 0.24, 0]}>
                <ArchitecturalGlassMesh
                  color={palette.glass}
                  edgeColor={c}
                  palette={palette}
                  focused={focused}
                  dimmed={dimmed}
                  opacity={0.16}
                >
                  <boxGeometry args={[width * 0.72, 0.08, width * 0.72]} />
                </ArchitecturalGlassMesh>
              </group>
            </TelemetryAnchor>
          </group>
        )
      })}
    </group>
  )
}

/* -------------------------------------------------------------------------- */
/* 3. AI & Agent Orchestration Hub (ai)                                       */
/*    Nested Geodesic Wireframe Core + Synaptic Light-Streak Filaments        */
/* -------------------------------------------------------------------------- */
export function AINeuralR3FScene({
  palette,
  nodesMap,
  activeId,
  motion,
  onHoverNode,
  onSelectNode,
}: OverviewSceneProps) {
  const outerGeoRef = useRef<Mesh>(null)
  const innerGeoRef = useRef<Mesh>(null)
  const orbitARef = useRef<Mesh>(null)
  const orbitBRef = useRef<Mesh>(null)

  useFrame(({ clock }) => {
    if (!motion) return
    const t = clock.getElapsedTime()
    if (outerGeoRef.current) {
      outerGeoRef.current.rotation.y = t * 0.24
      outerGeoRef.current.rotation.x = Math.sin(t * 0.4) * 0.15
    }
    if (innerGeoRef.current) {
      innerGeoRef.current.rotation.y = -t * 0.52
      innerGeoRef.current.rotation.z = t * 0.3
    }
    if (orbitARef.current) orbitARef.current.rotation.z = t * 0.42
    if (orbitBRef.current) orbitBRef.current.rotation.z = -t * 0.32
  })

  const heyaCore = resolveTelemetryNode(nodesMap, 'heya-core', 'HEYA CORE', 'primary')
  const ragKb = resolveTelemetryNode(nodesMap, 'rag-kb', 'RAG-KB', 'healthy')
  const approvals = resolveTelemetryNode(nodesMap, 'ai-approvals', 'APPROVALS', 'warning')
  const agentRuns = resolveTelemetryNode(nodesMap, 'agent-runs', 'AGENTS', 'primary')
  const gateway = resolveTelemetryNode(nodesMap, 'ai-gateway', 'GATEWAY', 'primary')

  const satellites: Array<{
    node: ReturnType<typeof resolveTelemetryNode>
    pos: [number, number, number]
    kind: 'octa' | 'hex'
  }> = [
    { node: ragKb, pos: [-2.35, 0.1, 0.85], kind: 'hex' },
    { node: approvals, pos: [2.35, 0.15, 0.85], kind: 'octa' },
    { node: agentRuns, pos: [-1.85, 0.38, -1.65], kind: 'octa' },
    { node: gateway, pos: [1.85, 0.25, -1.65], kind: 'hex' },
  ]

  const coreColor = statusColorHex(heyaCore.status ?? 'primary', palette)
  const coreFocused = activeId === heyaCore.id
  const coreDimmed = activeId !== null && !coreFocused

  return (
    <group>
      <ArchitecturalGridFloor radius={3.9} y={-1.45} palette={palette} motion={motion} />
      <KineticParticlesField palette={palette} motion={motion} count={40} />

      {/* Central Nested Geodesic Crystal Wireframe Core */}
      <TelemetryAnchor
        node={heyaCore}
        position={[0, 0.2, 0]}
        palette={palette}
        activeId={activeId}
        motion={motion}
        labelOffset={[0, 1.48, 0]}
        onHover={onHoverNode}
        onSelect={onSelectNode}
      >
        {/* Outer translucent geodesic faceted glass shell with crisp wireframe edges */}
        <mesh ref={outerGeoRef}>
          <icosahedronGeometry args={[0.84, 1]} />
          <meshPhysicalMaterial
            color={coreColor}
            emissive={coreColor}
            emissiveIntensity={palette.isLight ? 0.14 : 0.36}
            roughness={0.1}
            clearcoat={1}
            transparent
            opacity={coreDimmed ? 0.08 : palette.isLight ? 0.14 : 0.18}
          />
          <Edges threshold={1} scale={1.003} color={coreColor} />
        </mesh>

        {/* Inner counter-rotating sharp wireframe crystal */}
        <mesh ref={innerGeoRef}>
          <octahedronGeometry args={[0.42, 0]} />
          <meshPhysicalMaterial
            color={palette.secondary}
            emissive={palette.secondary}
            emissiveIntensity={palette.isLight ? 0.26 : 0.65}
            roughness={0.12}
            transparent
            opacity={coreDimmed ? 0.22 : 0.55}
          />
          <Edges threshold={1} scale={1.01} color={palette.secondary} />
        </mesh>

        {/* Dual razor-thin orbital precision arcs */}
        <mesh ref={orbitARef} rotation={[Math.PI / 2.6, 0.38, 0]}>
          <torusGeometry args={[1.22, 0.01, 8, 80]} />
          <meshBasicMaterial color={palette.secondary} transparent opacity={coreDimmed ? 0.18 : 0.72} />
        </mesh>
        <mesh ref={orbitBRef} rotation={[Math.PI / 1.75, -0.45, 0.3]}>
          <torusGeometry args={[1.42, 0.008, 8, 80]} />
          <meshBasicMaterial color={palette.tertiary} transparent opacity={coreDimmed ? 0.14 : 0.52} />
        </mesh>
      </TelemetryAnchor>

      {/* Synaptic Conduit Arcs + Precision Prism Satellites */}
      {satellites.map(({ node, pos, kind }) => {
        const c = statusColorHex(node.status ?? 'primary', palette)
        const focused = activeId === node.id
        const dimmed = activeId !== null && !focused
        const hot = focused || coreFocused
        return (
          <group key={node.id}>
            <LaserConduit
              from={[0, 0.2, 0]}
              to={pos}
              arcHeight={0.45}
              color={c}
              pulseColor={palette.secondary}
              highlighted={hot}
              dimmed={activeId !== null && !hot}
              motion={motion}
              speed={0.58}
              packetCount={2}
            />
            <TelemetryAnchor
              node={node}
              position={pos}
              palette={palette}
              activeId={activeId}
              motion={motion}
              labelOffset={[0, 0.72, 0]}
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
                {kind === 'octa' ? (
                  <octahedronGeometry args={[0.38, 0]} />
                ) : (
                  <cylinderGeometry args={[0.38, 0.38, 0.12, 6]} />
                )}
              </ArchitecturalGlassMesh>
              <mesh rotation={[Math.PI / 2, 0, 0]}>
                <ringGeometry args={[0.48, 0.5, 32]} />
                <meshBasicMaterial
                  color={c}
                  transparent
                  opacity={focused ? 0.85 : dimmed ? 0.12 : 0.35}
                  side={DoubleSide}
                />
              </mesh>
            </TelemetryAnchor>
          </group>
        )
      })}
    </group>
  )
}

/* -------------------------------------------------------------------------- */
/* 4. Delivery CI/CD Pipeline Stage (delivery)                                */
/*    Linear Kinetic Light-Rail + 4 Chamfered Glass Aperture Gates            */
/* -------------------------------------------------------------------------- */
export function DeliveryPipelineR3FScene({
  palette,
  nodesMap,
  activeId,
  motion,
  onHoverNode,
  onSelectNode,
}: OverviewSceneProps) {
  const apertureRefs = useRef<Array<Mesh | null>>([])

  useFrame(({ clock }) => {
    if (!motion) return
    const t = clock.getElapsedTime()
    apertureRefs.current.forEach((mesh, idx) => {
      if (!mesh) return
      mesh.rotation.z = (idx % 2 === 0 ? 1 : -1) * t * (0.45 + idx * 0.12)
    })
  })

  const gitSource = resolveTelemetryNode(nodesMap, 'git-source', 'SOURCE', 'primary')
  const ciBuild = resolveTelemetryNode(nodesMap, 'ci-build', 'BUILD', 'primary')
  const canaryGate = resolveTelemetryNode(nodesMap, 'canary-gate', 'CANARY', 'healthy')
  const prodLive = resolveTelemetryNode(nodesMap, 'prod-live', 'RELEASE', 'healthy')

  const stages: Array<{
    node: ReturnType<typeof resolveTelemetryNode>
    x: number
    z: number
  }> = [
    { node: gitSource, x: -2.4, z: 0.42 },
    { node: ciBuild, x: -0.8, z: -0.14 },
    { node: canaryGate, x: 0.8, z: 0.18 },
    { node: prodLive, x: 2.4, z: -0.32 },
  ]

  const railPointsA = useMemo(
    () => [
      [-2.4, -0.58, 0.6],
      [-0.8, -0.58, 0.04],
      [0.8, -0.58, 0.36],
      [2.4, -0.58, -0.14],
    ] as [number, number, number][],
    [],
  )
  const railPointsB = useMemo(
    () => [
      [-2.4, -0.58, 0.24],
      [-0.8, -0.58, -0.32],
      [0.8, -0.58, 0.0],
      [2.4, -0.58, -0.5],
    ] as [number, number, number][],
    [],
  )

  return (
    <group>
      <ArchitecturalGridFloor radius={4.1} y={-1.45} palette={palette} motion={motion} />
      <KineticParticlesField palette={palette} motion={motion} count={28} />

      {/* Dual precision guide rail hairlines */}
      <Line points={railPointsA} color={palette.hairline} lineWidth={1} transparent opacity={0.42} />
      <Line points={railPointsB} color={palette.hairline} lineWidth={1} transparent opacity={0.42} />

      {/* 4 Architectural Glass Aperture Gates + Sequential Laser Conduits */}
      {stages.map((stage, idx) => {
        const c = statusColorHex(stage.node.status ?? 'primary', palette)
        const focused = activeId === stage.node.id
        const dimmed = activeId !== null && !focused
        const nextStage = stages[idx + 1]
        const conduitHot =
          focused || (nextStage ? activeId === nextStage.node.id : false)

        return (
          <group key={stage.node.id}>
            {nextStage && (
              <LaserConduit
                from={[stage.x + 0.16, 0.08, stage.z]}
                to={[nextStage.x - 0.16, 0.08, nextStage.z]}
                arcHeight={0.22}
                color={c}
                pulseColor={palette.secondary}
                highlighted={conduitHot}
                dimmed={activeId !== null && !conduitHot}
                motion={motion}
                speed={0.72}
                packetCount={2}
              />
            )}

            <TelemetryAnchor
              node={stage.node}
              position={[stage.x, -0.02, stage.z]}
              palette={palette}
              activeId={activeId}
              motion={motion}
              labelOffset={[0, 1.05, 0]}
              onHover={onHoverNode}
              onSelect={onSelectNode}
            >
              {/* Slim translucent architectural glass gate slab */}
              <ArchitecturalGlassMesh
                color={c}
                edgeColor={c}
                palette={palette}
                focused={focused}
                dimmed={dimmed}
                opacity={0.18}
              >
                <boxGeometry args={[0.14, 1.24, 1.08]} />
              </ArchitecturalGlassMesh>

              {/* Rotating crisp hexagonal aperture ring centered in the gate */}
              <mesh
                ref={(el) => {
                  apertureRefs.current[idx] = el
                }}
                position={[0, 0.08, 0]}
                rotation={[0, Math.PI / 2, 0]}
              >
                <ringGeometry args={[0.32, 0.355, 6]} />
                <meshBasicMaterial
                  color={c}
                  transparent
                  opacity={focused ? 0.96 : dimmed ? 0.2 : 0.76}
                  side={DoubleSide}
                />
              </mesh>

              {/* Crisp center laser node pip */}
              <mesh position={[0, 0.08, 0]}>
                <octahedronGeometry args={[0.09, 0]} />
                <meshBasicMaterial color={c} transparent opacity={dimmed ? 0.28 : 0.95} />
              </mesh>
            </TelemetryAnchor>
          </group>
        )
      })}
    </group>
  )
}
