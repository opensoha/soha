import { Html } from '@react-three/drei'
import { useFrame } from '@react-three/fiber'
import type { ThreeEvent } from '@react-three/fiber'
import { useMemo, useRef } from 'react'
import { BoxGeometry, CanvasTexture, NearestFilter, PlaneGeometry, SRGBColorSpace } from 'three'
import type { Group } from 'three'
import type { AvatarExpression, AvatarStyle, SpaceAvatarSpec } from './avatar-spec'

// Shared singleton geometries across all avatars -> ZERO geometry allocation on floor switch!
const SHARED_AVATAR_GEOS = {
  thigh: new BoxGeometry(0.092, 0.136, 0.098),
  shin: new BoxGeometry(0.086, 0.11, 0.09),
  shoe: new BoxGeometry(0.094, 0.044, 0.132),
  torso: new BoxGeometry(0.285, 0.305, 0.175),
  collar: new BoxGeometry(0.14, 0.055, 0.185),
  chestStripe: new BoxGeometry(0.155, 0.068, 0.01),
  arm: new BoxGeometry(0.082, 0.21, 0.088),
  hand: new BoxGeometry(0.072, 0.052, 0.076),
  head: new BoxGeometry(0.34, 0.34, 0.34),
  face: new PlaneGeometry(0.32, 0.32),
}

// Module-level cached face textures -> eliminates 72x synchronous canvas draws & GPU uploads on floor switch!
const FACE_TEXTURE_CACHE = new Map<string, CanvasTexture>()

function buildPixelFaceTexture(
  skinColor: string,
  hairColor: string,
  accentColor: string,
  expression: AvatarExpression,
): CanvasTexture {
  const canvas = document.createElement('canvas')
  canvas.width = 16
  canvas.height = 16
  const ctx = canvas.getContext('2d')!

  // Skin base
  ctx.fillStyle = skinColor
  ctx.fillRect(0, 0, 16, 16)

  // Pixel hair fringe across forehead
  ctx.fillStyle = hairColor
  ctx.fillRect(0, 0, 16, 4)
  ctx.fillRect(0, 4, 2, 3)
  ctx.fillRect(14, 4, 2, 3)
  ctx.fillRect(4, 4, 3, 1)
  ctx.fillRect(10, 4, 2, 1)

  // Cute pixel blush cheeks
  ctx.fillStyle = '#f48fb1'
  ctx.globalAlpha = 0.55
  ctx.fillRect(2, 10, 2, 1)
  ctx.fillRect(12, 10, 2, 1)
  ctx.globalAlpha = 1

  // Eyes
  if (expression === 'cool') {
    // Sleek dark pixel shades
    ctx.fillStyle = '#0f172a'
    ctx.fillRect(2, 6, 5, 3)
    ctx.fillRect(9, 6, 5, 3)
    ctx.fillRect(7, 7, 2, 1)
    ctx.fillStyle = accentColor
    ctx.fillRect(3, 7, 2, 1)
    ctx.fillRect(10, 7, 2, 1)
  } else if (expression === 'sleepy') {
    ctx.fillStyle = '#1e293b'
    ctx.fillRect(3, 8, 3, 1)
    ctx.fillRect(10, 8, 3, 1)
  } else {
    // Left eye
    ctx.fillStyle = '#18181b'
    ctx.fillRect(3, 6, 3, 3)
    ctx.fillStyle = accentColor
    ctx.fillRect(3, 8, 2, 1)
    ctx.fillStyle = '#ffffff'
    ctx.fillRect(3, 6, 1, 1)

    // Right eye (wink or open)
    if (expression === 'wink') {
      ctx.fillStyle = '#18181b'
      ctx.fillRect(10, 7, 3, 1)
      ctx.fillRect(12, 6, 1, 1)
    } else {
      ctx.fillStyle = '#18181b'
      ctx.fillRect(10, 6, 3, 3)
      ctx.fillStyle = accentColor
      ctx.fillRect(11, 8, 2, 1)
      ctx.fillStyle = '#ffffff'
      ctx.fillRect(10, 6, 1, 1)
    }
  }

  // Mouth
  ctx.fillStyle = expression === 'happy' || expression === 'wink' ? '#be5a6b' : '#52525b'
  if (expression === 'happy') {
    ctx.fillRect(6, 11, 4, 2)
    ctx.fillStyle = '#fda4af'
    ctx.fillRect(7, 12, 2, 1)
  } else if (expression === 'wink') {
    ctx.fillRect(6, 11, 4, 1)
    ctx.fillRect(9, 10, 1, 1)
  } else if (expression === 'sleepy') {
    ctx.fillRect(7, 11, 2, 2)
  } else {
    ctx.fillRect(6, 11, 4, 1)
  }

  const tex = new CanvasTexture(canvas)
  tex.colorSpace = SRGBColorSpace
  tex.magFilter = NearestFilter
  tex.minFilter = NearestFilter
  tex.generateMipmaps = false
  tex.needsUpdate = true
  return tex
}

function buildAnimeFaceTexture(
  skinColor: string,
  hairColor: string,
  accentColor: string,
  expression: AvatarExpression,
): CanvasTexture {
  const canvas = document.createElement('canvas')
  canvas.width = 128
  canvas.height = 128
  const ctx = canvas.getContext('2d')!
  ctx.scale(0.5, 0.5)

  // Soft anime skin base with gentle shading
  ctx.fillStyle = skinColor
  ctx.fillRect(0, 0, 256, 256)
  const shade = ctx.createLinearGradient(0, 0, 0, 256)
  shade.addColorStop(0, 'rgba(120,70,50,0.08)')
  shade.addColorStop(0.28, 'rgba(255,255,255,0)')
  shade.addColorStop(1, 'rgba(180,100,90,0.08)')
  ctx.fillStyle = shade
  ctx.fillRect(0, 0, 256, 256)

  // Soft blush ovals
  ctx.fillStyle = 'rgba(244, 114, 152, 0.34)'
  ctx.beginPath()
  ctx.ellipse(58, 168, 22, 11, 0, 0, Math.PI * 2)
  ctx.ellipse(198, 168, 22, 11, 0, 0, Math.PI * 2)
  ctx.fill()

  const drawAnimeEye = (cx: number, cy: number) => {
    // Upper lash
    ctx.strokeStyle = '#18181b'
    ctx.lineWidth = 8
    ctx.lineCap = 'round'
    ctx.beginPath()
    ctx.arc(cx, cy + 8, 26, Math.PI * 1.15, Math.PI * 1.85)
    ctx.stroke()

    // Sclera
    ctx.fillStyle = '#ffffff'
    ctx.beginPath()
    ctx.ellipse(cx, cy + 4, 24, 27, 0, 0, Math.PI * 2)
    ctx.fill()

    // Gradient anime iris
    const irisGrad = ctx.createLinearGradient(cx, cy - 18, cx, cy + 28)
    irisGrad.addColorStop(0, '#18181b')
    irisGrad.addColorStop(0.55, accentColor)
    irisGrad.addColorStop(1, '#ffffff')
    ctx.fillStyle = irisGrad
    ctx.beginPath()
    ctx.ellipse(cx, cy + 6, 17, 22, 0, 0, Math.PI * 2)
    ctx.fill()

    // Dark pupil
    ctx.fillStyle = '#0f172a'
    ctx.beginPath()
    ctx.ellipse(cx, cy + 5, 9, 11, 0, 0, Math.PI * 2)
    ctx.fill()

    // Dual sparkling anime eye highlights
    ctx.fillStyle = '#ffffff'
    ctx.beginPath()
    ctx.arc(cx - 7, cy - 6, 6.5, 0, Math.PI * 2)
    ctx.arc(cx + 7, cy + 12, 3.2, 0, Math.PI * 2)
    ctx.fill()
  }

  if (expression === 'cool') {
    ctx.fillStyle = '#0f172a'
    ctx.beginPath()
    ctx.roundRect(36, 98, 78, 44, 14)
    ctx.roundRect(142, 98, 78, 44, 14)
    ctx.fill()
    ctx.fillRect(112, 114, 32, 10)
    ctx.strokeStyle = accentColor
    ctx.lineWidth = 4
    ctx.strokeRect(42, 104, 66, 32)
    ctx.strokeRect(148, 104, 66, 32)
  } else if (expression === 'sleepy') {
    ctx.strokeStyle = '#1e293b'
    ctx.lineWidth = 8
    ctx.lineCap = 'round'
    ctx.beginPath()
    ctx.moveTo(54, 128)
    ctx.quadraticCurveTo(78, 138, 102, 128)
    ctx.moveTo(154, 128)
    ctx.quadraticCurveTo(178, 138, 202, 128)
    ctx.stroke()
  } else {
    drawAnimeEye(78, 122)
    if (expression === 'wink') {
      ctx.strokeStyle = '#18181b'
      ctx.lineWidth = 8
      ctx.lineCap = 'round'
      ctx.beginPath()
      ctx.moveTo(156, 126)
      ctx.quadraticCurveTo(178, 106, 202, 126)
      ctx.stroke()
    } else {
      drawAnimeEye(178, 122)
    }
  }

  // Eyebrows
  ctx.strokeStyle = hairColor
  ctx.lineWidth = 5
  ctx.lineCap = 'round'
  ctx.beginPath()
  if (expression === 'focused') {
    ctx.moveTo(56, 84)
    ctx.lineTo(100, 92)
    ctx.moveTo(200, 84)
    ctx.lineTo(156, 92)
  } else {
    ctx.moveTo(56, 84)
    ctx.quadraticCurveTo(78, 76, 100, 84)
    ctx.moveTo(156, 84)
    ctx.quadraticCurveTo(178, 76, 200, 84)
  }
  ctx.stroke()

  // Cute anime mouth
  ctx.strokeStyle = '#9f3f53'
  ctx.lineWidth = 6
  ctx.lineCap = 'round'
  ctx.beginPath()
  if (expression === 'happy') {
    ctx.fillStyle = '#f47292'
    ctx.arc(128, 180, 17, 0.08 * Math.PI, 0.92 * Math.PI)
    ctx.fill()
    ctx.stroke()
  } else if (expression === 'wink') {
    ctx.moveTo(108, 182)
    ctx.quadraticCurveTo(128, 202, 148, 178)
    ctx.stroke()
  } else if (expression === 'sleepy') {
    ctx.fillStyle = '#e88b9c'
    ctx.beginPath()
    ctx.ellipse(128, 186, 8, 10, 0, 0, Math.PI * 2)
    ctx.fill()
  } else {
    ctx.moveTo(112, 186)
    ctx.quadraticCurveTo(128, 194, 144, 186)
    ctx.stroke()
  }

  const tex = new CanvasTexture(canvas)
  tex.colorSpace = SRGBColorSpace
  tex.needsUpdate = true
  return tex
}

function useAvatarFaceTexture(spec: SpaceAvatarSpec) {
  return useMemo(() => {
    const key = `${spec.style}|${spec.skinColor}|${spec.hairColor}|${spec.accentColor}|${spec.expression}`
    const cached = FACE_TEXTURE_CACHE.get(key)
    if (cached) return cached
    const tex =
      spec.style === 'pixel'
        ? buildPixelFaceTexture(spec.skinColor, spec.hairColor, spec.accentColor, spec.expression)
        : buildAnimeFaceTexture(spec.skinColor, spec.hairColor, spec.accentColor, spec.expression)
    FACE_TEXTURE_CACHE.set(key, tex)
    return tex
  }, [spec.style, spec.skinColor, spec.hairColor, spec.accentColor, spec.expression])
}

function HairGeometry({
  style,
  hairStyle,
  hairColor,
  accentColor,
}: {
  style: AvatarStyle
  hairStyle: SpaceAvatarSpec['hairStyle']
  hairColor: string
  accentColor: string
}) {
  const isPixel = style === 'pixel'
  const roughness = isPixel ? 0.65 : 0.42

  return (
    <group>
      {/* Top crown cap */}
      <mesh position={[0, 0.14, -0.01]}>
        <boxGeometry args={[0.375, 0.14, 0.375]} />
        <meshStandardMaterial color={hairColor} roughness={roughness} />
      </mesh>
      {/* Back hair block */}
      <mesh position={[0, hairStyle === 'long' ? -0.08 : 0.01, -0.155]}>
        <boxGeometry args={[0.37, hairStyle === 'long' ? 0.48 : 0.34, 0.12]} />
        <meshStandardMaterial color={hairColor} roughness={roughness} />
      </mesh>
      {/* Side bangs */}
      {([-0.175, 0.175] as const).map((sx) => (
        <mesh key={sx} position={[sx, hairStyle === 'long' ? -0.04 : 0.03, -0.03]}>
          <boxGeometry args={[0.06, hairStyle === 'long' ? 0.38 : 0.24, 0.26]} />
          <meshStandardMaterial color={hairColor} roughness={roughness} />
        </mesh>
      ))}
      {/* Sculpted front bangs for anime */}
      {!isPixel && (
        <>
          <mesh position={[0, 0.135, 0.165]}>
            <boxGeometry args={[0.34, 0.085, 0.06]} />
            <meshStandardMaterial color={hairColor} roughness={0.38} />
          </mesh>
          <mesh position={[-0.08, 0.1, 0.172]} rotation={[0, 0, 0.18]}>
            <boxGeometry args={[0.1, 0.09, 0.05]} />
            <meshStandardMaterial color={hairColor} roughness={0.38} />
          </mesh>
          <mesh position={[0.07, 0.105, 0.172]} rotation={[0, 0, -0.16]}>
            <boxGeometry args={[0.1, 0.085, 0.05]} />
            <meshStandardMaterial color={hairColor} roughness={0.38} />
          </mesh>
        </>
      )}

      {/* Style-specific silhouettes */}
      {hairStyle === 'ponytail' && (
        <group position={[0, 0.08, -0.23]}>
          <mesh position={[0, 0.02, 0]}>
            <torusGeometry args={[0.055, 0.018, 8, 16]} />
            <meshStandardMaterial color={accentColor} roughness={0.35} />
          </mesh>
          <mesh position={[0, -0.14, -0.05]} rotation={[0.25, 0, 0]}>
            <boxGeometry args={[0.13, 0.34, 0.12]} />
            <meshStandardMaterial color={hairColor} roughness={roughness} />
          </mesh>
        </group>
      )}

      {hairStyle === 'twintails' &&
        ([-0.24, 0.24] as const).map((tx) => (
          <group key={tx} position={[tx, 0.06, -0.06]}>
            <mesh position={[0, 0.03, 0]}>
              <sphereGeometry args={[0.042, 8, 8]} />
              <meshStandardMaterial color={accentColor} roughness={0.3} />
            </mesh>
            <mesh
              position={[tx > 0 ? 0.03 : -0.03, -0.15, -0.02]}
              rotation={[0, 0, tx > 0 ? -0.18 : 0.18]}
            >
              <boxGeometry args={[0.1, 0.36, 0.1]} />
              <meshStandardMaterial color={hairColor} roughness={roughness} />
            </mesh>
          </group>
        ))}

      {hairStyle === 'curly' && (
        <group>
          {[
            [-0.14, 0.21, 0.04],
            [0.0, 0.23, 0.02],
            [0.14, 0.21, 0.04],
            [-0.19, 0.14, -0.06],
            [0.19, 0.14, -0.06],
          ].map(([cx, cy, cz], idx) => (
            <mesh key={idx} position={[cx, cy, cz]}>
              {isPixel ? (
                <boxGeometry args={[0.11, 0.11, 0.11]} />
              ) : (
                <sphereGeometry args={[0.075, 10, 10]} />
              )}
              <meshStandardMaterial color={hairColor} roughness={0.62} />
            </mesh>
          ))}
        </group>
      )}

      {hairStyle === 'cyber' && (
        <group>
          <mesh position={[0, 0.19, -0.01]}>
            <boxGeometry args={[0.38, 0.04, 0.38]} />
            <meshStandardMaterial
              color={accentColor}
              emissive={accentColor}
              emissiveIntensity={0.65}
              roughness={0.25}
            />
          </mesh>
          <mesh position={[0, 0.24, 0.08]} rotation={[-0.35, 0, 0]}>
            <boxGeometry args={[0.08, 0.14, 0.08]} />
            <meshStandardMaterial color={hairColor} roughness={0.35} />
          </mesh>
        </group>
      )}
    </group>
  )
}

function AccessoryGeometry({
  style,
  accessory,
  accentColor,
}: {
  style: AvatarStyle
  accessory: SpaceAvatarSpec['accessory']
  accentColor: string
}) {
  const isPixel = style === 'pixel'
  if (accessory === 'none') return null

  if (accessory === 'glasses') {
    return (
      <group position={[0, -0.01, 0.185]}>
        {([-0.085, 0.085] as const).map((gx) => (
          <mesh key={gx} position={[gx, 0, 0]}>
            <boxGeometry args={[0.11, 0.08, 0.016]} />
            <meshStandardMaterial color="#1e293b" roughness={0.25} metalness={0.7} wireframe={false} transparent opacity={0.3} />
          </mesh>
        ))}
        {([-0.085, 0.085] as const).map((gx) => (
          <group key={`frame-${gx}`} position={[gx, 0, 0.004]}>
            <mesh position={[0, 0.042, 0]}><boxGeometry args={[0.115, 0.012, 0.016]} /><meshStandardMaterial color="#18181b" metalness={0.7} roughness={0.3} /></mesh>
            <mesh position={[0, -0.042, 0]}><boxGeometry args={[0.115, 0.012, 0.016]} /><meshStandardMaterial color="#18181b" metalness={0.7} roughness={0.3} /></mesh>
            <mesh position={[-0.055, 0, 0]}><boxGeometry args={[0.012, 0.088, 0.016]} /><meshStandardMaterial color="#18181b" metalness={0.7} roughness={0.3} /></mesh>
            <mesh position={[0.055, 0, 0]}><boxGeometry args={[0.012, 0.088, 0.016]} /><meshStandardMaterial color="#18181b" metalness={0.7} roughness={0.3} /></mesh>
          </group>
        ))}
        <mesh position={[0, 0.01, 0.004]}>
          <boxGeometry args={[0.055, 0.012, 0.014]} />
          <meshStandardMaterial color="#18181b" metalness={0.7} roughness={0.3} />
        </mesh>
      </group>
    )
  }

  if (accessory === 'headphones') {
    return (
      <group>
        <mesh position={[0, 0.16, 0]} rotation={[0, 0, 0]}>
          <torusGeometry args={[0.205, 0.022, 10, 24, Math.PI]} />
          <meshStandardMaterial color="#1e293b" roughness={0.32} metalness={0.55} />
        </mesh>
        {([-0.205, 0.205] as const).map((hx) => (
          <group key={hx} position={[hx, 0.01, 0]}>
            <mesh rotation={[0, 0, Math.PI / 2]}>
              <cylinderGeometry args={[0.075, 0.075, 0.052, isPixel ? 6 : 18]} />
              <meshStandardMaterial color="#1e293b" roughness={0.35} metalness={0.45} />
            </mesh>
            <mesh position={[hx > 0 ? 0.028 : -0.028, 0, 0]} rotation={[0, 0, Math.PI / 2]}>
              <cylinderGeometry args={[0.044, 0.044, 0.012, isPixel ? 6 : 18]} />
              <meshStandardMaterial color={accentColor} emissive={accentColor} emissiveIntensity={0.8} roughness={0.2} />
            </mesh>
          </group>
        ))}
      </group>
    )
  }

  if (accessory === 'cap') {
    return (
      <group position={[0, 0.17, 0.01]}>
        <mesh position={[0, 0.02, -0.01]}>
          <boxGeometry args={[0.385, 0.11, 0.385]} />
          <meshStandardMaterial color={accentColor} roughness={0.55} />
        </mesh>
        <mesh position={[0, -0.025, 0.22]}>
          <boxGeometry args={[0.36, 0.028, 0.18]} />
          <meshStandardMaterial color={accentColor} roughness={0.5} />
        </mesh>
      </group>
    )
  }

  if (accessory === 'cat_ears') {
    return (
      <group position={[0, 0.22, 0.01]}>
        {([-0.12, 0.12] as const).map((ex) => (
          <group key={ex} position={[ex, 0.04, 0]} rotation={[0, 0, ex > 0 ? -0.22 : 0.22]}>
            <mesh castShadow>
              <coneGeometry args={[0.068, 0.14, isPixel ? 4 : 12]} />
              <meshStandardMaterial color="#1e293b" roughness={0.5} />
            </mesh>
            <mesh position={[0, -0.01, 0.026]}>
              <coneGeometry args={[0.036, 0.085, isPixel ? 4 : 12]} />
              <meshStandardMaterial color="#f472b6" emissive="#f472b6" emissiveIntensity={0.25} roughness={0.5} />
            </mesh>
          </group>
        ))}
      </group>
    )
  }

  // halo
  return (
    <mesh position={[0, 0.34, 0]} rotation={[Math.PI / 2, 0, 0]}>
      <torusGeometry args={[0.17, 0.018, 12, 32]} />
      <meshStandardMaterial
        color={accentColor}
        emissive={accentColor}
        emissiveIntensity={1.25}
        roughness={0.18}
      />
    </mesh>
  )
}

export type AvatarPose = 'standing' | 'walking' | 'seated'

export function SpaceCharacter3D({
  spec,
  scale = 1,
  moving = false,
  pose,
  motion = true,
  lightweight = false,
  isSelf = false,
  selected = false,
  active = false,
  label,
  showBubble = false,
  onClick,
  onPointerOver,
  onPointerOut,
  onPointerDown,
}: {
  spec: SpaceAvatarSpec
  scale?: number
  moving?: boolean
  pose?: AvatarPose
  motion?: boolean
  lightweight?: boolean
  isSelf?: boolean
  selected?: boolean
  active?: boolean
  label?: string
  showBubble?: boolean
  onClick?: (e: ThreeEvent<MouseEvent>) => void
  onPointerOver?: (e: ThreeEvent<PointerEvent>) => void
  onPointerOut?: (e: ThreeEvent<PointerEvent>) => void
  onPointerDown?: (e: ThreeEvent<PointerEvent>) => void
}) {
  const faceTexture = useAvatarFaceTexture(spec)
  const bodyRef = useRef<Group>(null)
  const headRef = useRef<Group>(null)
  const leftArmRef = useRef<Group>(null)
  const rightArmRef = useRef<Group>(null)
  const leftHipRef = useRef<Group>(null)
  const rightHipRef = useRef<Group>(null)
  const leftKneeRef = useRef<Group>(null)
  const rightKneeRef = useRef<Group>(null)
  const phaseRef = useRef(Math.random() * Math.PI * 2)
  const seatedBlendRef = useRef(pose === 'seated' ? 1 : 0)
  const settledSeatedRef = useRef(false)

  const resolvedPose: AvatarPose = pose ?? (moving ? 'walking' : 'standing')

  useFrame(({ clock }, rawDelta) => {
    const dt = Math.min(rawDelta, 0.06)
    const targetSeated = resolvedPose === 'seated' ? 1 : 0

    // Fast path on 60+ person HQ floors: skip per-frame breathing on settled seated non-self colleagues!
    if (
      lightweight &&
      resolvedPose === 'seated' &&
      !isSelf &&
      !selected &&
      settledSeatedRef.current
    ) {
      return
    }

    const t = clock.getElapsedTime() + phaseRef.current
    seatedBlendRef.current +=
      (targetSeated - seatedBlendRef.current) * (motion ? Math.min(1, dt * 10) : 1)
    const sb = seatedBlendRef.current
    const seatedLiftY = 0.215

    if (resolvedPose !== 'seated') {
      settledSeatedRef.current = false
    }

    if (!motion || (lightweight && resolvedPose === 'seated' && !isSelf && !selected && sb > 0.985)) {
      const snapSb = targetSeated
      seatedBlendRef.current = snapSb
      if (bodyRef.current) bodyRef.current.position.y = seatedLiftY * snapSb
      if (leftHipRef.current) leftHipRef.current.rotation.x = -1.52 * snapSb
      if (rightHipRef.current) rightHipRef.current.rotation.x = -1.52 * snapSb
      if (leftKneeRef.current) leftKneeRef.current.rotation.x = 1.42 * snapSb
      if (rightKneeRef.current) rightKneeRef.current.rotation.x = 1.42 * snapSb
      if (leftArmRef.current) leftArmRef.current.rotation.x = -1.08 * snapSb
      if (rightArmRef.current) rightArmRef.current.rotation.x = -1.08 * snapSb
      if (headRef.current) {
        headRef.current.rotation.set(0.06 * snapSb, 0, 0)
      }
      if (resolvedPose === 'seated') settledSeatedRef.current = true
      return
    }

    if (resolvedPose === 'walking' && sb < 0.35) {
      const stride = t * 10.5
      if (bodyRef.current) {
        bodyRef.current.position.y = seatedLiftY * sb + Math.abs(Math.sin(stride)) * 0.065 * (1 - sb)
      }
      if (headRef.current) {
        headRef.current.rotation.z = Math.sin(stride) * 0.055
        headRef.current.rotation.y *= 0.9
      }
      if (leftArmRef.current) leftArmRef.current.rotation.x = Math.sin(stride) * 0.62
      if (rightArmRef.current) rightArmRef.current.rotation.x = -Math.sin(stride) * 0.62
      if (leftHipRef.current) leftHipRef.current.rotation.x = -Math.sin(stride) * 0.68
      if (rightHipRef.current) rightHipRef.current.rotation.x = Math.sin(stride) * 0.68
      if (leftKneeRef.current) {
        leftKneeRef.current.rotation.x = Math.max(0, Math.sin(stride) * 0.48)
      }
      if (rightKneeRef.current) {
        rightKneeRef.current.rotation.x = Math.max(0, -Math.sin(stride) * 0.48)
      }
    } else {
      const breath = t * (active ? 2.6 : 1.55)
      const typing = active ? Math.sin(t * 14) * 0.075 : Math.sin(breath) * 0.03
      const idleBob = Math.sin(breath) * (active ? 0.018 : 0.01)

      if (bodyRef.current) {
        bodyRef.current.position.y = seatedLiftY * sb + idleBob
      }
      if (headRef.current) {
        headRef.current.rotation.z = Math.sin(breath * 0.5) * 0.03 * sb
        headRef.current.rotation.x = sb * (active ? 0.08 : 0.03)
        headRef.current.rotation.y = Math.sin(breath * 0.65) * (sb > 0.5 ? 0.08 : 0.14)
      }

      if (leftHipRef.current) leftHipRef.current.rotation.x = -1.52 * sb
      if (rightHipRef.current) rightHipRef.current.rotation.x = -1.52 * sb
      if (leftKneeRef.current) {
        leftKneeRef.current.rotation.x = (1.42 + Math.sin(breath * 0.8) * 0.04) * sb
      }
      if (rightKneeRef.current) {
        rightKneeRef.current.rotation.x = (1.42 - Math.sin(breath * 0.8) * 0.04) * sb
      }

      const standArmL = Math.sin(breath) * 0.07
      const standArmR = -Math.sin(breath) * 0.07
      const seatArmL = -1.1 + typing
      const seatArmR = -1.1 - typing
      if (leftArmRef.current) {
        leftArmRef.current.rotation.x = standArmL * (1 - sb) + seatArmL * sb
      }
      if (rightArmRef.current) {
        rightArmRef.current.rotation.x = standArmR * (1 - sb) + seatArmR * sb
      }
    }
  })

  return (
    <group
      scale={scale}
      onClick={onClick}
      onPointerOver={onPointerOver}
      onPointerOut={onPointerOut}
      onPointerDown={onPointerDown}
    >
      {(isSelf || selected) && resolvedPose !== 'seated' && (
        <mesh position={[0, 0.016, 0]} rotation={[-Math.PI / 2, 0, 0]}>
          <ringGeometry args={[0.25, 0.32, 24]} />
          <meshBasicMaterial
            color={isSelf ? spec.accentColor : '#38bdf8'}
            transparent
            opacity={0.85}
            depthWrite={false}
          />
        </mesh>
      )}

      <group ref={bodyRef}>
        {/* Articulated Hip + Knee Legs using shared singleton geometries */}
        <group ref={leftHipRef} position={[-0.076, 0.26, 0]}>
          <mesh geometry={SHARED_AVATAR_GEOS.thigh} position={[0, -0.068, 0]}>
            <meshStandardMaterial color={spec.pantsColor} roughness={0.6} />
          </mesh>
          <group ref={leftKneeRef} position={[0, -0.132, 0]}>
            <mesh geometry={SHARED_AVATAR_GEOS.shin} position={[0, -0.055, 0]}>
              <meshStandardMaterial color={spec.pantsColor} roughness={0.62} />
            </mesh>
            <mesh geometry={SHARED_AVATAR_GEOS.shoe} position={[0, -0.106, 0.018]}>
              <meshStandardMaterial color="#1e293b" roughness={0.5} />
            </mesh>
          </group>
        </group>

        <group ref={rightHipRef} position={[0.076, 0.26, 0]}>
          <mesh geometry={SHARED_AVATAR_GEOS.thigh} position={[0, -0.068, 0]}>
            <meshStandardMaterial color={spec.pantsColor} roughness={0.6} />
          </mesh>
          <group ref={rightKneeRef} position={[0, -0.132, 0]}>
            <mesh geometry={SHARED_AVATAR_GEOS.shin} position={[0, -0.055, 0]}>
              <meshStandardMaterial color={spec.pantsColor} roughness={0.62} />
            </mesh>
            <mesh geometry={SHARED_AVATAR_GEOS.shoe} position={[0, -0.106, 0.018]}>
              <meshStandardMaterial color="#1e293b" roughness={0.5} />
            </mesh>
          </group>
        </group>

        {/* Torso hoodie / outfit */}
        <mesh geometry={SHARED_AVATAR_GEOS.torso} position={[0, 0.415, 0]}>
          <meshStandardMaterial color={spec.outfitColor} roughness={0.5} />
        </mesh>
        <mesh geometry={SHARED_AVATAR_GEOS.collar} position={[0, 0.54, 0.005]}>
          <meshStandardMaterial color={spec.accentColor} roughness={0.4} />
        </mesh>
        <mesh geometry={SHARED_AVATAR_GEOS.chestStripe} position={[0, 0.375, 0.091]}>
          <meshStandardMaterial color={spec.accentColor} transparent opacity={0.85} roughness={0.4} />
        </mesh>

        {/* Shoulder-pivoted articulated arms with hands */}
        <group ref={leftArmRef} position={[-0.19, 0.51, 0]}>
          <mesh geometry={SHARED_AVATAR_GEOS.arm} position={[0, -0.105, 0]}>
            <meshStandardMaterial color={spec.outfitColor} roughness={0.5} />
          </mesh>
          <mesh geometry={SHARED_AVATAR_GEOS.hand} position={[0, -0.222, 0]}>
            <meshStandardMaterial color={spec.skinColor} roughness={0.55} />
          </mesh>
        </group>
        <group ref={rightArmRef} position={[0.19, 0.51, 0]}>
          <mesh geometry={SHARED_AVATAR_GEOS.arm} position={[0, -0.105, 0]}>
            <meshStandardMaterial color={spec.outfitColor} roughness={0.5} />
          </mesh>
          <mesh geometry={SHARED_AVATAR_GEOS.hand} position={[0, -0.222, 0]}>
            <meshStandardMaterial color={spec.skinColor} roughness={0.55} />
          </mesh>
        </group>

        {/* Chibi Head + Face + Hair + Accessories */}
        <group ref={headRef} position={[0, 0.755, 0]}>
          <mesh geometry={SHARED_AVATAR_GEOS.head}>
            <meshStandardMaterial color={spec.skinColor} roughness={0.55} />
          </mesh>
          <mesh geometry={SHARED_AVATAR_GEOS.face} position={[0, 0, 0.172]}>
            <meshStandardMaterial map={faceTexture} roughness={0.48} transparent />
          </mesh>
          <HairGeometry
            style={spec.style}
            hairStyle={spec.hairStyle}
            hairColor={spec.hairColor}
            accentColor={spec.accentColor}
          />
          <AccessoryGeometry
            style={spec.style}
            accessory={spec.accessory}
            accentColor={spec.accentColor}
          />
        </group>
      </group>

      {/* Optional cute floating emote/name speech bubble */}
      {showBubble && (label || spec.statusText) && (
        <Html
          position={[0, resolvedPose === 'seated' ? 1.44 : 1.24, 0]}
          center
          zIndexRange={[14, 0]}
          style={{ pointerEvents: 'none' }}
        >
          <div className={`space-avatar-bubble${isSelf ? ' is-self' : ''}${selected ? ' is-selected' : ''}`}>
            {isSelf && <span className="space-avatar-bubble__me">ME</span>}
            {label && <span className="space-avatar-bubble__name">{label}</span>}
            {spec.statusText && <span className="space-avatar-bubble__status">{spec.statusText}</span>}
          </div>
        </Html>
      )}
    </group>
  )
}
