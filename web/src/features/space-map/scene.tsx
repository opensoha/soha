import { ContactShadows, Html, OrbitControls } from '@react-three/drei'
import { Canvas, useFrame, useThree } from '@react-three/fiber'
import type { ThreeEvent } from '@react-three/fiber'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { ComponentRef } from 'react'
import { ACESFilmicToneMapping, MOUSE, OrthographicCamera, Vector3 } from 'three'

type OrbitControlsImpl = ComponentRef<typeof OrbitControls>
import { localeText, useI18n } from '@/i18n'
import { OfficeBuildingOverview3D } from './building-overview-3d'
import { OfficeAvatarsLayer } from './office-avatars-layer'
import {
  extractBlueprintObstacles,
  resolveOfficeFloorBlueprint,
  type HQFloorDataset,
} from './office-building'
import { OfficeBuildingArchitecture3D } from './office-building-3d'
import {
  deriveDeviceTelemetry,
  deriveRackTelemetry,
  type MachineRoomOverlayMode,
} from './rack-telemetry'
import { SpaceStudioRig, WebGLCanvasBoundary, useSpaceMotionEnabled } from './r3f-studio'
import { useSpaceProceduralTextures } from './r3f-textures'
import { useSpaceTheme } from './r3f-theme'
import type { SpaceThemePalette } from './r3f-theme'
import {
  ArchitecturalFloor,
  EquipmentAssetModel,
  InstancedOfficeSeats,
  MachineRoomFiberLinks3D,
  OfficeSeatModel,
  RACK_BASE,
  RACK_UNIT,
  RackCabinetModel,
  type ScenePlacement,
} from './scene-models'
import './scene.css'

export type { ScenePlacement }

export type SceneDrawTool = 'select' | 'seat' | 'rack' | 'server' | 'switch' | 'network_device'
export type SceneCameraPreset = 'iso' | 'top' | 'front'

export type SceneProps = {
  floorId?: string
  width: number
  depth: number
  floorKind?: 'office' | 'machine_room'
  currentUserId?: string
  placements: ScenePlacement[]
  buildingFloors?: HQFloorDataset[]
  viewScope?: 'building' | 'floor'
  onViewScopeChange?: (scope: 'building' | 'floor') => void
  onSelectFloor?: (floorId: string) => void
  selectedId?: string
  focusRequest?: number
  onSelect: (id: string) => void
  onClearSelection?: () => void
  drawMode?: boolean
  activeTool?: SceneDrawTool
  snapStep?: number
  onPlaceAt?: (x: number, y: number) => void
  onMovePlacement?: (id: string, x: number, y: number) => void
}

const PRESET_DIRS: Record<SceneCameraPreset, Vector3> = {
  iso: new Vector3(0.72, 0.92, 1.28).normalize(),
  top: new Vector3(0.001, 1, 0.08).normalize(),
  front: new Vector3(0.02, 0.36, 1.0).normalize(),
}

function snapValue(val: number, step: number, max: number) {
  const snapped = step > 0 ? Math.round(val / step) * step : val
  return Math.round(Math.max(0.3, Math.min(max - 0.3, snapped)) * 100) / 100
}

function CameraController({
  width,
  depth,
  buildingMode,
  buildingHeight,
  placements,
  selectedId,
  focusRequest,
  pointFocus,
  preset,
  fitNonce,
  zoomCommand,
  navMode,
  dragging,
  motion,
}: {
  width: number
  depth: number
  buildingMode: boolean
  buildingHeight: number
  placements: ScenePlacement[]
  selectedId?: string
  focusRequest?: number
  pointFocus?: { nonce: number; x: number; y: number; z: number; span: number; preset?: SceneCameraPreset }
  preset: SceneCameraPreset
  fitNonce: number
  zoomCommand: { nonce: number; factor: number }
  navMode: 'orbit' | 'pan'
  dragging: boolean
  motion: boolean
}) {
  const { camera, size } = useThree()
  const controlsRef = useRef<OrbitControlsImpl>(null)
  const animRef = useRef<{
    active: boolean
    targetPos: Vector3
    targetLook: Vector3
    targetZoom: number
  }>({
    active: false,
    targetPos: new Vector3(),
    targetLook: new Vector3(),
    targetZoom: 36,
  })

  const computeFrame = useCallback(
    (center: Vector3, spanW: number, spanD: number, spanH: number, viewPreset: SceneCameraPreset) => {
      const dir = PRESET_DIRS[viewPreset]
      const dist = Math.max(Math.hypot(width, depth) * 2.1, 14)
      const nextPos = center.clone().addScaledVector(dir, dist)
      const viewW = Math.max(1, size.width)
      const viewH = Math.max(1, size.height)
      const worldExtentW =
        viewPreset === 'top'
          ? spanW * 1.08
          : viewPreset === 'front'
            ? spanW * 1.12
            : (spanW + spanD) * 0.66
      const worldExtentH =
        viewPreset === 'top'
          ? spanD * 1.08
          : viewPreset === 'front'
            ? Math.max(spanH * 1.35, spanD * 0.58)
            : (spanW + spanD) * 0.46 + spanH * 0.82
      const zoom = Math.min(viewW / Math.max(worldExtentW, 2.2), viewH / Math.max(worldExtentH, 2.2))
      return {
        pos: nextPos,
        look: center.clone(),
        zoom: Math.max(8, Math.min(260, zoom)),
      }
    },
    [depth, size.height, size.width, width],
  )

  const applyCameraTarget = useCallback(
    (next: { pos: Vector3; look: Vector3; zoom: number }, immediate: boolean) => {
      if (immediate || !motion) {
        camera.position.copy(next.pos)
        if (camera instanceof OrthographicCamera) {
          camera.zoom = next.zoom
          camera.updateProjectionMatrix()
        }
        if (controlsRef.current) {
          controlsRef.current.target.copy(next.look)
          controlsRef.current.update()
        } else {
          camera.lookAt(next.look)
        }
        animRef.current.active = false
        return
      }
      animRef.current = {
        active: true,
        targetPos: next.pos,
        targetLook: next.look,
        targetZoom: next.zoom,
      }
    },
    [camera, motion],
  )

  // Initial / floor-size / building-mode / preset / fit framing
  const initializedRef = useRef(false)
  useEffect(() => {
    const center = buildingMode
      ? new Vector3(width / 2, buildingHeight * 0.44, depth / 2)
      : new Vector3(width / 2, 0.5, depth / 2)
    const spanW = buildingMode ? width * 1.18 : width * 1.06
    const spanD = buildingMode ? depth * 1.18 : depth * 1.06
    const spanH = buildingMode ? buildingHeight * 1.24 : 2.6
    const next = computeFrame(center, spanW, spanD, spanH, preset)
    applyCameraTarget(next, !initializedRef.current)
    initializedRef.current = true
  }, [width, depth, buildingMode, buildingHeight, preset, fitNonce, computeFrame, applyCameraTarget])

  // Focus selected placement on explicit request
  const lastFocusRef = useRef<number | undefined>(undefined)
  useEffect(() => {
    if (!focusRequest || lastFocusRef.current === focusRequest) return
    lastFocusRef.current = focusRequest
    const target = selectedId ? placements.find((p) => p.id === selectedId) : undefined
    if (!target) {
      const center = new Vector3(width / 2, 0.45, depth / 2)
      applyCameraTarget(computeFrame(center, width, depth, 2.2, preset), false)
      return
    }
    const rack = target.rackId ? placements.find((p) => p.id === target.rackId) : undefined
    const px = rack?.x ?? target.x
    const pz = rack?.y ?? target.y
    const py =
      rack && target.startUnit
        ? RACK_BASE + (target.startUnit - 1 + (target.unitHeight ?? 1) / 2) * RACK_UNIT
        : target.kind === 'rack'
          ? 1.0
          : 0.55
    const next = computeFrame(
      new Vector3(px, py, pz),
      target.kind === 'rack' || Boolean(target.rackId) ? 2.4 : 3.6,
      target.kind === 'rack' || Boolean(target.rackId) ? 2.4 : 3.6,
      target.kind === 'rack' || Boolean(target.rackId) ? 3.0 : 2.6,
      preset,
    )
    applyCameraTarget(next, false)
  }, [focusRequest, selectedId, placements, width, depth, preset, computeFrame, applyCameraTarget])

  // Double-click any floor point or rack to smoothly focus & zoom straight into that region
  const lastPointFocusRef = useRef<number>(0)
  useEffect(() => {
    if (!pointFocus || !pointFocus.nonce || lastPointFocusRef.current === pointFocus.nonce) return
    lastPointFocusRef.current = pointFocus.nonce
    const next = computeFrame(
      new Vector3(pointFocus.x, pointFocus.y, pointFocus.z),
      pointFocus.span,
      pointFocus.span,
      2.8,
      pointFocus.preset ?? preset,
    )
    applyCameraTarget(next, false)
  }, [pointFocus, preset, computeFrame, applyCameraTarget])

  // Explicit HUD zoom buttons
  const lastZoomNonceRef = useRef(0)
  useEffect(() => {
    if (!zoomCommand.nonce || lastZoomNonceRef.current === zoomCommand.nonce) return
    lastZoomNonceRef.current = zoomCommand.nonce
    if (!(camera instanceof OrthographicCamera)) return
    const currentTarget = controlsRef.current?.target.clone() ?? new Vector3(width / 2, 0.45, depth / 2)
    const nextZoom = Math.max(5, Math.min(440, camera.zoom * zoomCommand.factor))
    applyCameraTarget({ pos: camera.position.clone(), look: currentTarget, zoom: nextZoom }, false)
  }, [zoomCommand, camera, width, depth, applyCameraTarget])

  const mouseButtons = useMemo(
    () =>
      navMode === 'pan'
        ? { LEFT: MOUSE.PAN, MIDDLE: MOUSE.DOLLY, RIGHT: MOUSE.ROTATE }
        : { LEFT: MOUSE.ROTATE, MIDDLE: MOUSE.DOLLY, RIGHT: MOUSE.PAN },
    [navMode],
  )

  useFrame((_, delta) => {
    const anim = animRef.current
    if (!anim.active || !controlsRef.current) return
    const alpha = Math.min(1, delta * 7.5)
    camera.position.lerp(anim.targetPos, alpha)
    controlsRef.current.target.lerp(anim.targetLook, alpha)
    if (camera instanceof OrthographicCamera) {
      camera.zoom += (anim.targetZoom - camera.zoom) * alpha
      camera.updateProjectionMatrix()
    }
    controlsRef.current.update()
    if (
      camera.position.distanceToSquared(anim.targetPos) < 0.002 &&
      controlsRef.current.target.distanceToSquared(anim.targetLook) < 0.002 &&
      (!(camera instanceof OrthographicCamera) || Math.abs(camera.zoom - anim.targetZoom) < 0.08)
    ) {
      camera.position.copy(anim.targetPos)
      controlsRef.current.target.copy(anim.targetLook)
      if (camera instanceof OrthographicCamera) {
        camera.zoom = anim.targetZoom
        camera.updateProjectionMatrix()
      }
      controlsRef.current.update()
      anim.active = false
    }
  })

  return (
    <OrbitControls
      ref={controlsRef}
      makeDefault
      enabled={!dragging}
      enableDamping
      dampingFactor={0.08}
      screenSpacePanning
      zoomToCursor
      panSpeed={1.25}
      mouseButtons={mouseButtons}
      minPolarAngle={0.04}
      maxPolarAngle={Math.PI / 2 - 0.05}
      minZoom={5}
      maxZoom={440}
      onStart={() => {
        animRef.current.active = false
      }}
    />
  )
}

function SpaceFloorContent({
  floorId,
  width,
  depth,
  floorKind,
  buildingMode,
  buildingFloors,
  exploded,
  showZoneLabels,
  currentUserId,
  placements,
  selectedId,
  focusRequest,
  preset,
  fitNonce,
  zoomCommand,
  navMode,
  machineOverlay,
  showAllLabels,
  roamEnabled,
  theme,
  motion,
  drawMode,
  activeTool,
  snapStep,
  onSelect,
  onInspectFront,
  onSelectBuildingFloor,
  onClearSelection,
  onPlaceAt,
  onMovePlacement,
}: {
  floorId?: string
  width: number
  depth: number
  floorKind: 'office' | 'machine_room'
  buildingMode: boolean
  buildingFloors?: HQFloorDataset[]
  exploded: boolean
  showZoneLabels: boolean
  currentUserId?: string
  placements: ScenePlacement[]
  selectedId?: string
  focusRequest?: number
  preset: SceneCameraPreset
  fitNonce: number
  zoomCommand: { nonce: number; factor: number }
  navMode: 'orbit' | 'pan'
  machineOverlay: MachineRoomOverlayMode
  showAllLabels: boolean
  roamEnabled: boolean
  theme: SpaceThemePalette
  motion: boolean
  drawMode: boolean
  activeTool: SceneDrawTool
  snapStep: number
  onSelect: (id: string) => void
  onInspectFront?: () => void
  onSelectBuildingFloor?: (floorId: string) => void
  onClearSelection?: () => void
  onPlaceAt?: (x: number, y: number) => void
  onMovePlacement?: (id: string, x: number, y: number) => void
}) {
  const textures = useSpaceProceduralTextures(theme)
  const [hoveredId, setHoveredId] = useState<string>()
  const [ghostPos, setGhostPos] = useState<{ x: number; y: number }>()
  const [dragState, setDragState] = useState<{ id: string; x: number; y: number }>()
  const [avatarDrag, setAvatarDrag] = useState<{ seatId: string; x: number; y: number }>()
  const [selfTarget, setSelfTarget] = useState<[number, number]>()
  const [pointFocus, setPointFocus] = useState<{
    nonce: number
    x: number
    y: number
    z: number
    span: number
    preset?: SceneCameraPreset
  }>()

  const officeBlueprint = useMemo(
    () => (floorKind === 'office' ? resolveOfficeFloorBlueprint(floorId, width, depth) : null),
    [floorKind, floorId, width, depth],
  )
  const blueprintObstacles = useMemo(
    () => extractBlueprintObstacles(officeBlueprint),
    [officeBlueprint],
  )
  const buildingHeight = useMemo(() => {
    const stackedCount = buildingFloors?.filter((f) => f.floorNumber <= 3).length ?? 3
    return (exploded ? 7.2 : 4.2) * Math.max(1, stackedCount - 1) + 3.4
  }, [buildingFloors, exploded])

  const racksById = useMemo(
    () => new Map(placements.filter((p) => p.kind === 'rack').map((p) => [p.id, p])),
    [placements],
  )

  // Live positions overriding dragged placement so user sees smooth real-time movement
  const renderedPlacements = useMemo(() => {
    if (!dragState) return placements
    return placements.map((p) => {
      if (p.id === dragState.id) return { ...p, x: dragState.x, y: dragState.y }
      if (p.rackId === dragState.id) return { ...p, x: dragState.x, y: dragState.y }
      return p
    })
  }, [placements, dragState])

  const renderedRacks = useMemo(
    () => new Map(renderedPlacements.filter((p) => p.kind === 'rack').map((p) => [p.id, p])),
    [renderedPlacements],
  )

  const { officeSeats, nonSeatPlacements } = useMemo(() => {
    const seats: ScenePlacement[] = []
    const others: ScenePlacement[] = []
    for (const item of renderedPlacements) {
      if (item.kind === 'seat') seats.push(item)
      else others.push(item)
    }
    return { officeSeats: seats, nonSeatPlacements: others }
  }, [renderedPlacements])

  const useInstancedSeats = floorKind === 'office' && !drawMode && officeSeats.length > 16

  const rackTelemetryById = useMemo(() => {
    if (floorKind !== 'machine_room') return new Map()
    const map = new Map<string, ReturnType<typeof deriveRackTelemetry>>()
    for (const item of renderedPlacements) {
      if (item.kind === 'rack') {
        map.set(item.id, deriveRackTelemetry(item, renderedPlacements))
      }
    }
    return map
  }, [floorKind, renderedPlacements])

  const deviceTelemetryById = useMemo(() => {
    if (floorKind !== 'machine_room') return new Map()
    const map = new Map<string, ReturnType<typeof deriveDeviceTelemetry>>()
    for (const item of renderedPlacements) {
      if (item.kind === 'server' || item.kind === 'switch' || item.kind === 'network_device') {
        map.set(item.id, deriveDeviceTelemetry(item))
      }
    }
    return map
  }, [floorKind, renderedPlacements])

  const handleFloorDoubleClick = useCallback(
    (x: number, y: number) => {
      if (drawMode) return
      setPointFocus((prev) => ({
        nonce: (prev?.nonce ?? 0) + 1,
        x,
        y: floorKind === 'machine_room' ? 1.15 : 0.6,
        z: y,
        span: floorKind === 'machine_room' ? 3.2 : 6.2,
      }))
    },
    [drawMode, floorKind],
  )

  const handleRackOrDeviceDoubleClick = useCallback(
    (id: string) => {
      if (drawMode) return
      const target = renderedPlacements.find((p) => p.id === id)
      if (!target) return
      const rack = target.rackId ? renderedRacks.get(target.rackId) : undefined
      const px = rack?.x ?? target.x
      const pz = rack?.y ?? target.y
      const py =
        rack && target.startUnit
          ? RACK_BASE + (target.startUnit - 1 + (target.unitHeight ?? 1) / 2) * RACK_UNIT
          : 1.25
      onSelect(id)
      onInspectFront?.()
      setPointFocus((prev) => ({
        nonce: (prev?.nonce ?? 0) + 1,
        x: px,
        y: py,
        z: pz,
        span: 2.35,
        preset: 'front',
      }))
    },
    [drawMode, onInspectFront, onSelect, renderedPlacements, renderedRacks],
  )

  const handleItemPointerDown = useCallback(
    (id: string, event: ThreeEvent<PointerEvent>) => {
      if (!drawMode || activeTool !== 'select' || !onMovePlacement) return
      const target = placements.find((p) => p.id === id)
      if (!target || target.rackId) return
      event.stopPropagation()
      onSelect(id)
      setDragState({ id, x: target.x, y: target.y })
    },
    [activeTool, drawMode, onMovePlacement, onSelect, placements],
  )

  const handleStartAvatarDrag = useCallback(
    (seatId: string, event: ThreeEvent<PointerEvent>) => {
      if (drawMode || floorKind !== 'office') return
      event.stopPropagation()
      setSelfTarget(undefined)
      setAvatarDrag({ seatId, x: event.point.x, y: event.point.z })
    },
    [drawMode, floorKind],
  )

  // Global pointer-up commits any in-flight drag smoothly
  useEffect(() => {
    if (!dragState && !avatarDrag) return
    const commit = () => {
      if (dragState) {
        onMovePlacement?.(dragState.id, dragState.x, dragState.y)
        setDragState(undefined)
      }
      if (avatarDrag) {
        setAvatarDrag(undefined)
      }
    }
    window.addEventListener('pointerup', commit)
    window.addEventListener('pointercancel', commit)
    return () => {
      window.removeEventListener('pointerup', commit)
      window.removeEventListener('pointercancel', commit)
    }
  }, [dragState, avatarDrag, onMovePlacement])

  const handleFloorMove = useCallback(
    (x: number, y: number) => {
      if (avatarDrag) {
        setAvatarDrag((prev) => (prev ? { ...prev, x, y } : undefined))
        return
      }
      const sx = snapValue(x, snapStep, width)
      const sy = snapValue(y, snapStep, depth)
      if (dragState) {
        setDragState((prev) => (prev ? { ...prev, x: sx, y: sy } : undefined))
        return
      }
      if (drawMode && activeTool !== 'select') {
        setGhostPos({ x: sx, y: sy })
      } else if (ghostPos) {
        setGhostPos(undefined)
      }
    },
    [activeTool, avatarDrag, depth, dragState, drawMode, ghostPos, snapStep, width],
  )

  const handleFloorClick = useCallback(
    (x: number, y: number) => {
      if (dragState || avatarDrag) return
      if (drawMode && activeTool !== 'select' && onPlaceAt) {
        onPlaceAt(snapValue(x, snapStep, width), snapValue(y, snapStep, depth))
        return
      }
      if (!drawMode && floorKind === 'office' && currentUserId) {
        setSelfTarget([x, y])
        return
      }
      onClearSelection?.()
    },
    [
      activeTool,
      avatarDrag,
      currentUserId,
      depth,
      dragState,
      drawMode,
      floorKind,
      onClearSelection,
      onPlaceAt,
      snapStep,
      width,
    ],
  )

  const ghostPlacement: ScenePlacement | undefined =
    drawMode && activeTool !== 'select' && ghostPos
      ? {
          id: '__ghost__',
          label: '',
          kind: activeTool,
          x: ghostPos.x,
          y: ghostPos.y,
          rackUnits: activeTool === 'rack' ? 42 : undefined,
        }
      : undefined

  const center: [number, number, number] = [width / 2, 0, depth / 2]
  const radius = Math.max(width, depth) * 0.75
  const autoShowLabels = showAllLabels

  return (
    <>
      <SpaceStudioRig
        theme={theme}
        center={center}
        radius={radius}
        enableShadows={!buildingMode && placements.length <= 24}
      />
      <CameraController
        width={width}
        depth={depth}
        buildingMode={buildingMode}
        buildingHeight={buildingHeight}
        placements={placements}
        selectedId={selectedId}
        focusRequest={focusRequest}
        pointFocus={pointFocus}
        preset={preset}
        fitNonce={fitNonce}
        zoomCommand={zoomCommand}
        navMode={navMode}
        dragging={Boolean(dragState || avatarDrag)}
        motion={motion}
      />

      {buildingMode && buildingFloors && buildingFloors.length > 0 ? (
        <OfficeBuildingOverview3D
          floors={buildingFloors}
          exploded={exploded}
          roamEnabled={roamEnabled}
          screenTexture={textures.screenActive}
          theme={theme}
          motion={motion}
          onSelectFloor={(nextId) => onSelectBuildingFloor?.(nextId)}
        />
      ) : (
        <>
          {/* Grounded contact ambient occlusion clipped cleanly inside the floor bounds */}
          <ContactShadows
            position={[width / 2, 0.003, depth / 2]}
            opacity={theme.shadowOpacity}
            width={Math.max(1, width - 0.15)}
            height={Math.max(1, depth - 0.15)}
            blur={2.2}
            far={3.8}
            resolution={256}
            frames={1}
            color={theme.isDark ? '#030712' : '#1e293b'}
          />

          <ArchitecturalFloor
            width={width}
            depth={depth}
            floorKind={floorKind}
            theme={theme}
            perimeter={officeBlueprint?.perimeter}
            drawMode={drawMode}
            onFloorClick={handleFloorClick}
            onFloorDoubleClick={handleFloorDoubleClick}
            onFloorMove={handleFloorMove}
            onFloorLeave={() => setGhostPos(undefined)}
          />

          {/* Machine Room Overhead SNMP Uplink Fiber Links */}
          {floorKind === 'machine_room' && !drawMode && (
            <MachineRoomFiberLinks3D
              placements={renderedPlacements}
              overlayMode={machineOverlay}
              theme={theme}
            />
          )}

          {/* Enterprise HQ Architectural Interior (Walls, Glass Partitions, Pillars, Elevator Core, Rooms, WC, Boss Suite) */}
          {officeBlueprint && (
            <OfficeBuildingArchitecture3D
              blueprint={officeBlueprint}
              theme={theme}
              showZoneLabels={showZoneLabels}
            />
          )}

          {useInstancedSeats && (
            <InstancedOfficeSeats
              seats={officeSeats}
              theme={theme}
              textures={textures}
              selectedId={selectedId}
              hoveredId={hoveredId}
              motion={motion}
              onSelect={onSelect}
              onHover={setHoveredId}
            />
          )}

          {(useInstancedSeats ? nonSeatPlacements : renderedPlacements).map((item) => {
            const selected = item.id === selectedId
            const hovered = item.id === hoveredId
            const showLabel =
              selected ||
              hovered ||
              (autoShowLabels && (!item.rackId || selected || hovered))

            if (item.kind === 'seat') {
              return (
                <OfficeSeatModel
                  key={item.id}
                  item={item}
                  theme={theme}
                  textures={textures}
                  selected={selected}
                  hovered={hovered}
                  motion={motion}
                  showLabel={showLabel && !item.userId}
                  compactMode={renderedPlacements.length > 24}
                  onSelect={onSelect}
                  onHover={setHoveredId}
                  onPointerDown={handleItemPointerDown}
                />
              )
            }
            if (item.kind === 'rack') {
              return (
                <RackCabinetModel
                  key={item.id}
                  item={item}
                  theme={theme}
                  textures={textures}
                  selected={selected}
                  hovered={hovered}
                  motion={motion}
                  showLabel={showLabel}
                  telemetry={rackTelemetryById.get(item.id)}
                  overlayMode={machineOverlay}
                  onSelect={onSelect}
                  onDoubleClick={handleRackOrDeviceDoubleClick}
                  onHover={setHoveredId}
                  onPointerDown={handleItemPointerDown}
                />
              )
            }
            const parentRack = item.rackId
              ? (renderedRacks.get(item.rackId) ?? racksById.get(item.rackId))
              : undefined
            return (
              <EquipmentAssetModel
                key={item.id}
                item={item}
                rack={parentRack}
                theme={theme}
                textures={textures}
                selected={selected}
                hovered={hovered}
                motion={motion}
                showLabel={showLabel}
                telemetry={deviceTelemetryById.get(item.id)}
                overlayMode={machineOverlay}
                onSelect={onSelect}
                onDoubleClick={handleRackOrDeviceDoubleClick}
                onHover={setHoveredId}
                onPointerDown={handleItemPointerDown}
              />
            )
          })}

          {/* Pixel / Chibi Anime roaming & free-sliding employee avatars with Yuka + A* wall/pillar/desk avoidance */}
          {floorKind === 'office' && !drawMode && (
            <OfficeAvatarsLayer
              placements={renderedPlacements}
              extraObstacles={blueprintObstacles}
              perimeter={officeBlueprint?.perimeter}
              currentUserId={currentUserId}
              floorWidth={width}
              floorDepth={depth}
              roamEnabled={roamEnabled}
              motion={motion}
              selectedId={selectedId}
              showAllBubbles={showAllLabels}
              selfTarget={selfTarget}
              draggedAvatar={avatarDrag}
              accentColor={theme.primary}
              onSelectSeat={onSelect}
              onStartAvatarDrag={handleStartAvatarDrag}
              onClearSelfTarget={() => setSelfTarget(undefined)}
            />
          )}

          {/* Translucent 3D drafting ghost preview */}
          {ghostPlacement && (
            <group>
              {ghostPlacement.kind === 'seat' ? (
                <OfficeSeatModel
                  item={ghostPlacement}
                  theme={theme}
                  textures={textures}
                  selected={false}
                  hovered={false}
                  motion={false}
                  showLabel={false}
                  ghost
                />
              ) : ghostPlacement.kind === 'rack' ? (
                <RackCabinetModel
                  item={ghostPlacement}
                  theme={theme}
                  textures={textures}
                  selected={false}
                  hovered={false}
                  motion={false}
                  showLabel={false}
                  ghost
                />
              ) : (
                <EquipmentAssetModel
                  item={ghostPlacement}
                  theme={theme}
                  textures={textures}
                  selected={false}
                  hovered={false}
                  motion={false}
                  showLabel={false}
                  ghost
                />
              )}
              <Html
                position={[ghostPlacement.x, 1.35, ghostPlacement.y]}
                center
                style={{ pointerEvents: 'none' }}
              >
                <div className="space-map-r3f-coord-badge">
                  {ghostPlacement.x.toFixed(1)}m × {ghostPlacement.y.toFixed(1)}m
                </div>
              </Html>
            </group>
          )}

          {/* Live drag coordinate indicator */}
          {dragState && (
            <Html position={[dragState.x, 1.5, dragState.y]} center style={{ pointerEvents: 'none' }}>
              <div className="space-map-r3f-coord-badge is-dragging">
                {dragState.x.toFixed(1)}m × {dragState.y.toFixed(1)}m
              </div>
            </Html>
          )}
        </>
      )}
    </>
  )
}

export default function SpaceMapScene({
  floorId,
  width,
  depth,
  floorKind = 'office',
  currentUserId,
  placements,
  buildingFloors,
  viewScope: controlledViewScope,
  onViewScopeChange,
  onSelectFloor,
  selectedId,
  focusRequest,
  onSelect,
  onClearSelection,
  drawMode = false,
  activeTool = 'select',
  snapStep = 0.5,
  onPlaceAt,
  onMovePlacement,
}: SceneProps) {
  const { localeCode } = useI18n()
  const text = useCallback((zh: string, en: string) => localeText(localeCode, zh, en), [localeCode])
  const theme = useSpaceTheme()
  const motion = useSpaceMotionEnabled()

  const hasMultiFloorBuilding =
    floorKind === 'office' && !drawMode && Boolean(buildingFloors && buildingFloors.length >= 2)

  const [unavailable, setUnavailable] = useState(false)
  const [preset, setPreset] = useState<SceneCameraPreset>('iso')
  const [navMode, setNavMode] = useState<'orbit' | 'pan'>('orbit')
  const [spacePanHeld, setSpacePanHeld] = useState(false)
  const [machineOverlay, setMachineOverlay] = useState<MachineRoomOverlayMode>('standard')
  const [fitNonce, setFitNonce] = useState(0)
  const [zoomCommand, setZoomCommand] = useState({ nonce: 0, factor: 1 })
  const [showAllLabels, setShowAllLabels] = useState(false)
  const [showZoneLabels, setShowZoneLabels] = useState(true)
  const [roamEnabled, setRoamEnabled] = useState(true)
  const [localViewScope, setLocalViewScope] = useState<'building' | 'floor'>(() =>
    hasMultiFloorBuilding ? 'building' : 'floor',
  )
  const [exploded, setExploded] = useState(true)

  const effectiveNavMode: 'orbit' | 'pan' = spacePanHeld ? 'pan' : navMode

  // Hold Spacebar to temporarily pan across zoomed-in 3D floor (Figma/Blender feel)
  useEffect(() => {
    const isInput = (target: EventTarget | null) =>
      target instanceof HTMLElement &&
      (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.code === 'Space' && !event.repeat && !isInput(event.target)) {
        setSpacePanHeld(true)
      }
    }
    const onKeyUp = (event: KeyboardEvent) => {
      if (event.code === 'Space') setSpacePanHeld(false)
    }
    const onBlur = () => setSpacePanHeld(false)
    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('keyup', onKeyUp)
    window.addEventListener('blur', onBlur)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('keyup', onKeyUp)
      window.removeEventListener('blur', onBlur)
    }
  }, [])

  const viewScope = controlledViewScope ?? localViewScope
  const setViewScope = useCallback(
    (next: 'building' | 'floor') => {
      setLocalViewScope(next)
      onViewScopeChange?.(next)
    },
    [onViewScopeChange],
  )

  const buildingMode = hasMultiFloorBuilding && viewScope === 'building'
  const stackedBuildingFloors = useMemo(
    () => buildingFloors?.filter((f) => f.floorNumber <= 3) ?? [],
    [buildingFloors],
  )
  const totalBuildingPeople = useMemo(
    () => stackedBuildingFloors.reduce((acc, f) => acc + f.people.length, 0),
    [stackedBuildingFloors],
  )

  // If user switches floor via external top selector or enters draw mode, enter single-floor view
  const prevFloorIdRef = useRef(floorId)
  useEffect(() => {
    if (floorId && prevFloorIdRef.current && floorId !== prevFloorIdRef.current) {
      setViewScope('floor')
    }
    prevFloorIdRef.current = floorId
  }, [floorId, setViewScope])

  // When entering draw mode, gently suggest top-down view for effortless alignment
  const prevDrawRef = useRef(drawMode)
  useEffect(() => {
    if (drawMode && !prevDrawRef.current) {
      setViewScope('floor')
      setPreset('top')
    }
    prevDrawRef.current = drawMode
  }, [drawMode, setViewScope])

  const handleEnterFloor = useCallback(
    (nextFloorId: string) => {
      setViewScope('floor')
      if (nextFloorId !== floorId) {
        onSelectFloor?.(nextFloorId)
      }
      setFitNonce((n) => n + 1)
    },
    [floorId, onSelectFloor, setViewScope],
  )

  const fallbackView = (
    <div className="space-map-scene__fallback" role="status">
      {text('无法显示 3D 地图，仍可使用清单查看位置。', 'The 3D map is unavailable. Use the list to find locations.')}
    </div>
  )

  return (
    <div
      className={`space-map-scene${drawMode ? ' is-draw-mode' : ''}`}
      data-tool={activeTool}
      data-floor-kind={floorKind}
      data-view-scope={buildingMode ? 'building' : 'floor'}
      data-nav-mode={effectiveNavMode}
    >
      {unavailable ? (
        fallbackView
      ) : (
        <WebGLCanvasBoundary fallback={fallbackView} onError={() => setUnavailable(true)}>
          <div className="space-map-scene__viewport">
            <Canvas
              orthographic
              shadows
              dpr={[1, 1.5]}
              camera={{ position: [18, 22, 28], zoom: 24, near: 0.1, far: 500 }}
              gl={{
                antialias: true,
                alpha: true,
                powerPreference: 'high-performance',
                toneMapping: ACESFilmicToneMapping,
                toneMappingExposure: theme.isDark ? 1.12 : 1.08,
              }}
              onCreated={({ gl }) => {
                const canvas = gl.domElement
                canvas.setAttribute('aria-hidden', 'true')
                canvas.addEventListener('webglcontextlost', (event) => {
                  event.preventDefault()
                  setUnavailable(true)
                })
                canvas.addEventListener('webglcontextrestored', () => {
                  setUnavailable(false)
                })
              }}
            >
              <SpaceFloorContent
                floorId={floorId}
                width={width}
                depth={depth}
                floorKind={floorKind}
                buildingMode={buildingMode}
                buildingFloors={buildingFloors}
                exploded={exploded}
                showZoneLabels={showZoneLabels}
                currentUserId={currentUserId}
                placements={placements}
                selectedId={selectedId}
                focusRequest={focusRequest}
                preset={preset}
                fitNonce={fitNonce}
                zoomCommand={zoomCommand}
                navMode={effectiveNavMode}
                machineOverlay={machineOverlay}
                showAllLabels={showAllLabels}
                roamEnabled={roamEnabled}
                theme={theme}
                motion={motion}
                drawMode={drawMode}
                activeTool={activeTool}
                snapStep={snapStep}
                onSelect={onSelect}
                onInspectFront={() => setPreset('front')}
                onSelectBuildingFloor={handleEnterFloor}
                onClearSelection={onClearSelection}
                onPlaceAt={onPlaceAt}
                onMovePlacement={onMovePlacement}
              />
            </Canvas>
          </div>
        </WebGLCanvasBoundary>
      )}

      {!unavailable && (
        <>
          <div className="space-map-scene__top-overlay">
            {/* Floating glassmorphic HUD bar */}
            <div className="space-map-scene__hud" role="toolbar" aria-label={text('三维视图控制', '3D view controls')}>
              <div className="space-map-scene__hud-group">
                <button
                  type="button"
                  className={`space-map-scene__hud-btn${preset === 'iso' ? ' is-active' : ''}`}
                  onClick={() => setPreset('iso')}
                >
                  {text('3D 等轴', '3D Iso')}
                </button>
                {!buildingMode && (
                  <button
                    type="button"
                    className={`space-map-scene__hud-btn${preset === 'top' ? ' is-active' : ''}`}
                    onClick={() => setPreset('top')}
                  >
                    {text('俯视平面', 'Top')}
                  </button>
                )}
                {buildingMode && (
                  <button
                    type="button"
                    className={`space-map-scene__hud-btn${exploded ? ' is-active' : ''}`}
                    onClick={() => setExploded((v) => !v)}
                  >
                    {exploded ? text('分层展开', 'Exploded') : text('标准叠层', 'Stacked')}
                  </button>
                )}
                {floorKind === 'machine_room' && (
                  <button
                    type="button"
                    className={`space-map-scene__hud-btn${preset === 'front' ? ' is-active' : ''}`}
                    onClick={() => setPreset('front')}
                  >
                    {text('机柜正视', 'Front')}
                  </button>
                )}
              </div>

              {/* Drag Mode: Orbit vs Free Pan */}
              <div className="space-map-scene__hud-group">
                <button
                  type="button"
                  className={`space-map-scene__hud-btn${effectiveNavMode === 'orbit' ? ' is-active' : ''}`}
                  aria-pressed={effectiveNavMode === 'orbit'}
                  onClick={() => setNavMode('orbit')}
                >
                  {text('旋转', 'Orbit')}
                </button>
                <button
                  type="button"
                  className={`space-map-scene__hud-btn${effectiveNavMode === 'pan' ? ' is-active' : ''}`}
                  aria-pressed={effectiveNavMode === 'pan'}
                  onClick={() => setNavMode('pan')}
                >
                  {text('平移', 'Pan')}
                </button>
              </div>

              <div className="space-map-scene__hud-group">
                {floorKind === 'office' && !drawMode && (
                  <button
                    type="button"
                    className={`space-map-scene__hud-btn${roamEnabled ? ' is-active' : ''}`}
                    aria-pressed={roamEnabled}
                    onClick={() => setRoamEnabled((v) => !v)}
                  >
                    {roamEnabled ? text('自由漫游', 'Roam ON') : text('全员归位', 'Seated')}
                  </button>
                )}
                {floorKind === 'office' && !drawMode && !buildingMode && (
                  <button
                    type="button"
                    className={`space-map-scene__hud-btn${showZoneLabels ? ' is-active' : ''}`}
                    aria-pressed={showZoneLabels}
                    onClick={() => setShowZoneLabels((v) => !v)}
                  >
                    {text('分区', 'Zones')}
                  </button>
                )}
                {!buildingMode && (
                  <button
                    type="button"
                    className={`space-map-scene__hud-btn${showAllLabels ? ' is-active' : ''}`}
                    aria-pressed={showAllLabels}
                    onClick={() => setShowAllLabels((v) => !v)}
                  >
                    {text('标牌', 'Labels')}
                  </button>
                )}
                <button
                  type="button"
                  className="space-map-scene__hud-btn"
                  aria-label={text('放大', 'Zoom in')}
                  onClick={() => setZoomCommand((z) => ({ nonce: z.nonce + 1, factor: 1.24 }))}
                >
                  +
                </button>
                <button
                  type="button"
                  className="space-map-scene__hud-btn"
                  aria-label={text('缩小', 'Zoom out')}
                  onClick={() => setZoomCommand((z) => ({ nonce: z.nonce + 1, factor: 0.8 }))}
                >
                  −
                </button>
                <button
                  type="button"
                  className="space-map-scene__hud-btn space-map-scene__fit"
                  onClick={() => setFitNonce((n) => n + 1)}
                >
                  {text('适应视图', 'Fit view')}
                </button>
              </div>
            </div>

            {/* Machine Room SNMP & Prometheus Telemetry Overlay Bar */}
            {floorKind === 'machine_room' && !drawMode && (
              <div
                className="space-map-scene__building-bar"
                role="tablist"
                aria-label={text('机房监控遥测视图', 'Machine room telemetry overlay')}
              >
                {(
                  [
                    ['standard', text('标准机柜', 'Standard')],
                    ['load', text('Prometheus 负载', 'Prometheus Load')],
                    ['thermal', text('温度 / 功耗', 'Thermal / Power')],
                    ['network', text('SNMP 网络链路', 'SNMP Links')],
                  ] as const
                ).map(([mode, label]) => (
                  <button
                    key={mode}
                    type="button"
                    role="tab"
                    aria-selected={machineOverlay === mode}
                    className={`space-map-scene__hud-btn${machineOverlay === mode ? ' is-active' : ''}`}
                    onClick={() => setMachineOverlay(mode)}
                  >
                    {label}
                  </button>
                ))}
              </div>
            )}

            {/* Multi-Floor HQ Building / Independent Floor Switcher Bar */}
            {hasMultiFloorBuilding && buildingFloors && (
              <div className="space-map-scene__building-bar" role="tablist" aria-label={text('楼栋与楼层切换', 'Building and floor switcher')}>
                <button
                  type="button"
                  role="tab"
                  aria-selected={buildingMode}
                  className={`space-map-scene__hud-btn${buildingMode ? ' is-active' : ''}`}
                  onClick={() => {
                    setViewScope('building')
                    setPreset('iso')
                    setFitNonce((n) => n + 1)
                  }}
                >
                  {text(
                    `整栋总览 (${stackedBuildingFloors.length}F · ${totalBuildingPeople}人)`,
                    `All Floors (${stackedBuildingFloors.length}F · ${totalBuildingPeople})`,
                  )}
                </button>
                {buildingFloors.map((f) => {
                  const isActiveFloor = !buildingMode && f.id === floorId
                  return (
                    <button
                      key={f.id}
                      type="button"
                      role="tab"
                      aria-selected={isActiveFloor}
                      className={`space-map-scene__hud-btn${isActiveFloor ? ' is-active' : ''}`}
                      onClick={() => handleEnterFloor(f.id)}
                    >
                      {f.floorNumber}F ({f.people.length})
                    </button>
                  )
                })}
              </div>
            )}
          </div>

          <div className="space-map-scene__hint" aria-hidden="true">
            {buildingMode
              ? text(
                  '点击任意楼层进入 · 切换「平移」或右键自由拖动 · 滚轮跟随鼠标缩放',
                  'Click any floor to enter · Use Pan or right-drag to move · Scroll zooms to cursor',
                )
              : drawMode
                ? activeTool === 'select'
                  ? text('拖拽对象移动 · 右键平移 · 滚轮缩放', 'Drag items to move · Right-drag to pan · Scroll to zoom')
                  : text('点击地板放置对象 · 自动吸附网格', 'Click floor to place · Snap to grid enabled')
                : effectiveNavMode === 'pan'
                  ? text(
                      '平移模式：左键自由拖动画布 · 右键旋转 · 滚轮跟随鼠标放大任意区域 · 双击局部聚焦',
                      'Pan mode: Left-drag to pan · Right-drag to orbit · Scroll zooms to cursor · Double-click to focus',
                    )
                  : floorKind === 'machine_room'
                    ? text(
                        '双击机柜正视放大 · 左键旋转 / 右键或「平移」拖动 · 切换上方 Prometheus/SNMP 遥测层',
                        'Double-click rack for front close-up · Drag to orbit / Pan to move · Switch Prometheus/SNMP layers above',
                      )
                    : text(
                        '左键旋转 · 右键/空格/「平移」自由拖动 · 滚轮跟随鼠标放大 · 双击地板局部聚焦',
                        'Drag to orbit · Right-drag/Space/Pan to move · Scroll zooms to cursor · Double-click to zoom in',
                      )}
          </div>
        </>
      )}
    </div>
  )
}
