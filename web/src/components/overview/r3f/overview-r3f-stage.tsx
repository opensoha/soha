import { OrbitControls } from '@react-three/drei'
import { Canvas, useFrame } from '@react-three/fiber'
import { useEffect, useMemo, useRef } from 'react'
import type { ComponentRef } from 'react'
import { ACESFilmicToneMapping, MathUtils, Vector3 } from 'three'
import type { Group } from 'three'

type OrbitControlsImpl = ComponentRef<typeof OrbitControls>
import { OverviewStudioRig, type OverviewSceneProps } from './overview-r3f-primitives'
import {
  useOverviewR3FTheme,
  type OverviewArtworkVariant,
  type SpatialTelemetryNode,
} from './overview-r3f-theme'
import {
  AINeuralR3FScene,
  ComputeRackR3FScene,
  DeliveryPipelineR3FScene,
  PlatformK8sR3FScene,
} from './scenes-core'
import {
  GovernanceChronometerR3FScene,
  IdentityZeroTrustR3FScene,
  MonitoringTelemetryR3FScene,
} from './scenes-ops'

export interface OverviewR3FStageProps {
  variant: OverviewArtworkVariant
  telemetryNodes?: SpatialTelemetryNode[]
  motion: boolean
  active: boolean
  activeId: string | null
  activeClickable: boolean
  focusWorldPos: [number, number, number] | null
  resetSeq: number
  onHoverNode: (node: SpatialTelemetryNode | null, worldPos?: [number, number, number]) => void
  onSelectNode: (node: SpatialTelemetryNode, worldPos?: [number, number, number]) => void
  onClearFocus: () => void
  onUnavailable: () => void
}

function getCameraConfig(variant: OverviewArtworkVariant): {
  position: [number, number, number]
  fov: number
  autoRotateSpeed: number
} {
  switch (variant) {
    case 'platform':
      return { position: [0.4, 3.15, 8.6], fov: 33, autoRotateSpeed: 0.48 }
    case 'compute':
      return { position: [1.1, 2.95, 8.85], fov: 33, autoRotateSpeed: 0.3 }
    case 'delivery':
      return { position: [0, 2.8, 8.95], fov: 33, autoRotateSpeed: 0.22 }
    case 'monitoring':
      return { position: [0.45, 3.35, 8.75], fov: 33, autoRotateSpeed: 0.34 }
    case 'ai':
      return { position: [0.2, 2.7, 8.55], fov: 33, autoRotateSpeed: 0.42 }
    case 'governance':
      return { position: [0.55, 3.1, 8.75], fov: 33, autoRotateSpeed: 0.44 }
    case 'identity':
    case 'security':
    default:
      return { position: [0.4, 2.9, 8.65], fov: 33, autoRotateSpeed: 0.36 }
  }
}

function CameraChoreographer({
  controlsRef,
  defaultCamPos,
  focusWorldPos,
  resetSeq,
  motion,
}: {
  controlsRef: React.RefObject<OrbitControlsImpl>
  defaultCamPos: [number, number, number]
  focusWorldPos: [number, number, number] | null
  resetSeq: number
  motion: boolean
}) {
  const desiredTarget = useMemo(() => new Vector3(0.22, -0.08, 0), [])
  const resetCamTarget = useMemo(() => new Vector3(...defaultCamPos), [defaultCamPos])
  const resettingRef = useRef(false)
  const prevResetRef = useRef(resetSeq)

  useEffect(() => {
    if (resetSeq !== prevResetRef.current) {
      prevResetRef.current = resetSeq
      resettingRef.current = true
    }
  }, [resetSeq])

  useEffect(() => {
    if (focusWorldPos) {
      desiredTarget.set(
        focusWorldPos[0] * 0.42,
        Math.max(-0.5, Math.min(0.6, focusWorldPos[1] * 0.45)),
        focusWorldPos[2] * 0.42,
      )
      resettingRef.current = false
    } else {
      desiredTarget.set(0.22, -0.08, 0)
    }
  }, [focusWorldPos, desiredTarget])

  useFrame(({ camera }, delta) => {
    const controls = controlsRef.current
    if (!controls) return
    const k = motion ? Math.min(1, delta * 5.2) : 1
    controls.target.lerp(desiredTarget, k)

    if (resettingRef.current) {
      camera.position.lerp(resetCamTarget, k)
      if (camera.position.distanceTo(resetCamTarget) < 0.04) {
        camera.position.copy(resetCamTarget)
        resettingRef.current = false
      }
    }
    controls.update()
  })

  return null
}

function VariantScene({
  variant,
  sceneProps,
}: {
  variant: OverviewArtworkVariant
  sceneProps: OverviewSceneProps
}) {
  const rootRef = useRef<Group>(null)

  useFrame(({ pointer }, delta) => {
    if (!rootRef.current) return
    const k = sceneProps.motion ? Math.min(1, delta * 4.5) : 1
    // Crisp, tactile pointer parallax tilt when moving across the dedicated R3F canvas
    const targetRotY = sceneProps.motion ? pointer.x * 0.14 : 0
    const targetRotX = sceneProps.motion ? -pointer.y * 0.07 : 0
    rootRef.current.rotation.y = MathUtils.lerp(rootRef.current.rotation.y, targetRotY, k)
    rootRef.current.rotation.x = MathUtils.lerp(rootRef.current.rotation.x, targetRotX, k)
  })

  const renderDomainScene = () => {
    switch (variant) {
      case 'platform':
        return <PlatformK8sR3FScene {...sceneProps} />
      case 'compute':
        return <ComputeRackR3FScene {...sceneProps} />
      case 'delivery':
        return <DeliveryPipelineR3FScene {...sceneProps} />
      case 'monitoring':
        return <MonitoringTelemetryR3FScene {...sceneProps} />
      case 'ai':
        return <AINeuralR3FScene {...sceneProps} />
      case 'governance':
        return <GovernanceChronometerR3FScene {...sceneProps} />
      case 'identity':
      case 'security':
      default:
        return <IdentityZeroTrustR3FScene {...sceneProps} />
    }
  }

  return (
    <group ref={rootRef} position={[0.22, 0.14, 0]} scale={0.96}>
      {renderDomainScene()}
    </group>
  )
}

export default function OverviewR3FStage({
  variant,
  telemetryNodes,
  motion,
  active,
  activeId,
  activeClickable,
  focusWorldPos,
  resetSeq,
  onHoverNode,
  onSelectNode,
  onClearFocus,
  onUnavailable,
}: OverviewR3FStageProps) {
  const palette = useOverviewR3FTheme(variant)
  const cam = useMemo(() => getCameraConfig(variant), [variant])
  const controlsRef = useRef<OrbitControlsImpl>(null)
  const canvasElRef = useRef<HTMLCanvasElement | null>(null)
  const onUnavailableRef = useRef(onUnavailable)
  onUnavailableRef.current = onUnavailable

  const nodesMap = useMemo(() => {
    const map = new Map<string, SpatialTelemetryNode>()
    telemetryNodes?.forEach((node) => map.set(node.id, node))
    return map
  }, [telemetryNodes])

  useEffect(() => {
    const el = canvasElRef.current
    if (!el) return
    el.style.cursor = activeId ? (activeClickable ? 'pointer' : 'default') : 'grab'
  }, [activeId, activeClickable])

  useEffect(() => {
    return () => {
      const el = canvasElRef.current
      if (el) {
        el.style.cursor = ''
      }
    }
  }, [])

  const sceneProps: OverviewSceneProps = {
    palette,
    nodesMap,
    activeId,
    motion: motion && active,
    onHoverNode,
    onSelectNode,
  }

  return (
    <div className="soha-overview-hero-canvas">
      <Canvas
        dpr={[1, 2]}
        frameloop={active && motion ? 'always' : 'demand'}
        camera={{ position: cam.position, fov: cam.fov, near: 0.1, far: 60 }}
        gl={{
          antialias: true,
          alpha: true,
          powerPreference: 'high-performance',
          toneMapping: ACESFilmicToneMapping,
          toneMappingExposure: palette.isLight ? 1.04 : 1.14,
        }}
        onCreated={({ gl }) => {
          const dom = gl.domElement
          canvasElRef.current = dom
          dom.style.cursor = 'grab'
          const handleContextLost = (event: Event) => {
            event.preventDefault()
            onUnavailableRef.current()
          }
          dom.addEventListener('webglcontextlost', handleContextLost, { once: true })
        }}
        onPointerMissed={() => onClearFocus()}
      >
        <OverviewStudioRig palette={palette} />
        <VariantScene variant={variant} sceneProps={sceneProps} />
        <CameraChoreographer
          controlsRef={controlsRef}
          defaultCamPos={cam.position}
          focusWorldPos={focusWorldPos}
          resetSeq={resetSeq}
          motion={active && motion}
        />
        <OrbitControls
          ref={controlsRef}
          makeDefault
          target={[0.22, -0.08, 0]}
          enableZoom
          minDistance={5.8}
          maxDistance={13.5}
          enablePan={false}
          enableDamping
          dampingFactor={0.06}
          minPolarAngle={0.42}
          maxPolarAngle={1.38}
          autoRotate={active && motion && activeId === null}
          autoRotateSpeed={cam.autoRotateSpeed}
        />
      </Canvas>
    </div>
  )
}
