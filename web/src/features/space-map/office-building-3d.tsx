import { useMemo } from 'react'
import { CanvasTexture, SRGBColorSpace } from 'three'
import type {
  OfficeFloorBlueprint,
  OfficeFurnitureItem,
  OfficeWallSegment,
  OfficeZoneKind,
} from './office-building'
import type { SpaceThemePalette } from './r3f-theme'

type CachedBadge = {
  texture: CanvasTexture
  aspect: number
}

const ZONE_BADGE_CACHE = new Map<string, CachedBadge>()

function getZoneBadgeVisual(kind: OfficeZoneKind, isDark: boolean) {
  if (kind === 'boss') {
    return isDark
      ? { bg: 'rgba(15, 23, 42, 0.88)', border: 'rgba(251, 191, 36, 0.65)', fg: '#fbbf24' }
      : { bg: 'rgba(255, 255, 255, 0.92)', border: 'rgba(217, 119, 6, 0.55)', fg: '#b45309' }
  }
  if (kind === 'wc_male') {
    return isDark
      ? { bg: 'rgba(15, 23, 42, 0.88)', border: 'rgba(96, 165, 250, 0.55)', fg: '#60a5fa' }
      : { bg: 'rgba(255, 255, 255, 0.92)', border: 'rgba(59, 130, 246, 0.5)', fg: '#1d4ed8' }
  }
  if (kind === 'wc_female') {
    return isDark
      ? { bg: 'rgba(15, 23, 42, 0.88)', border: 'rgba(244, 114, 182, 0.55)', fg: '#f472b6' }
      : { bg: 'rgba(255, 255, 255, 0.92)', border: 'rgba(236, 72, 153, 0.5)', fg: '#be185d' }
  }
  if (kind === 'elevator') {
    return isDark
      ? { bg: 'rgba(15, 23, 42, 0.9)', border: 'rgba(96, 165, 250, 0.65)', fg: '#93c5fd' }
      : { bg: 'rgba(255, 255, 255, 0.94)', border: 'rgba(37, 99, 235, 0.5)', fg: '#1d4ed8' }
  }
  return isDark
    ? { bg: 'rgba(15, 23, 42, 0.86)', border: 'rgba(148, 163, 184, 0.35)', fg: '#f8fafc' }
    : { bg: 'rgba(255, 255, 255, 0.9)', border: 'rgba(15, 23, 42, 0.16)', fg: '#0f172a' }
}

function getCachedZoneBadge(label: string, kind: OfficeZoneKind, isDark: boolean): CachedBadge {
  const key = `${label}|${kind}|${isDark ? 'd' : 'l'}`
  const existing = ZONE_BADGE_CACHE.get(key)
  if (existing) return existing

  const height = 52
  const font = '600 22px system-ui, -apple-system, "PingFang SC", "Segoe UI", sans-serif'
  const measureCanvas = document.createElement('canvas')
  const measureCtx = measureCanvas.getContext('2d')
  let textWidth = label.length * 20
  if (measureCtx) {
    measureCtx.font = font
    textWidth = Math.ceil(measureCtx.measureText(label).width)
  }
  const width = Math.max(96, Math.min(440, textWidth + 36))

  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')!
  const style = getZoneBadgeVisual(kind, isDark)
  const r = 22
  const pad = 3

  ctx.clearRect(0, 0, width, height)
  ctx.beginPath()
  ctx.roundRect(pad, pad, width - pad * 2, height - pad * 2, r)
  ctx.fillStyle = style.bg
  ctx.fill()
  ctx.lineWidth = 2.2
  ctx.strokeStyle = style.border
  ctx.stroke()

  ctx.font = font
  ctx.fillStyle = style.fg
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillText(label, width / 2, height / 2 + 1)

  const texture = new CanvasTexture(canvas)
  texture.colorSpace = SRGBColorSpace
  texture.needsUpdate = true

  const badge: CachedBadge = { texture, aspect: width / height }
  ZONE_BADGE_CACHE.set(key, badge)
  return badge
}

export function ZoneBadgeSprite({
  label,
  kind,
  isDark,
  position,
  scaleHeight = 0.72,
}: {
  label: string
  kind: OfficeZoneKind
  isDark: boolean
  position: [number, number, number]
  scaleHeight?: number
}) {
  const badge = useMemo(() => getCachedZoneBadge(label, kind, isDark), [label, kind, isDark])
  return (
    <sprite
      position={position}
      scale={[scaleHeight * badge.aspect, scaleHeight, 1]}
      renderOrder={12}
    >
      <spriteMaterial
        map={badge.texture}
        transparent
        depthTest={false}
        depthWrite={false}
      />
    </sprite>
  )
}

function WallMesh({
  seg,
  theme,
}: {
  seg: OfficeWallSegment
  theme: SpaceThemePalette
}) {
  const dx = seg.x2 - seg.x1
  const dz = seg.z2 - seg.z1
  const len = Math.hypot(dx, dz)
  if (len < 0.05) return null
  const cx = (seg.x1 + seg.x2) / 2
  const cz = (seg.z1 + seg.z2) / 2
  const rotY = -Math.atan2(dz, dx)
  const thickness = seg.thickness ?? (seg.glass ? 0.08 : 0.16)

  if (seg.glass) {
    return (
      <group position={[cx, 0, cz]} rotation={[0, rotY, 0]}>
        {/* Lower aluminum kickboard */}
        <mesh position={[0, 0.12, 0]}>
          <boxGeometry args={[len, 0.24, thickness + 0.02]} />
          <meshStandardMaterial color={theme.officeWallCurb} roughness={0.4} metalness={0.55} />
        </mesh>
        {/* Translucent architectural glass pane */}
        <mesh position={[0, seg.height / 2 + 0.06, 0]}>
          <boxGeometry args={[len, seg.height - 0.34, thickness * 0.55]} />
          <meshStandardMaterial
            color={theme.isDark ? '#38bdf8' : '#7dd3fc'}
            roughness={0.14}
            metalness={0.22}
            transparent
            opacity={theme.isDark ? 0.24 : 0.28}
          />
        </mesh>
        {/* Top aluminum mullion rail */}
        <mesh position={[0, seg.height - 0.04, 0]}>
          <boxGeometry args={[len, 0.08, thickness + 0.03]} />
          <meshStandardMaterial color={theme.officeWallCurb} roughness={0.35} metalness={0.62} />
        </mesh>
      </group>
    )
  }

  return (
    <group position={[cx, 0, cz]} rotation={[0, rotY, 0]}>
      <mesh position={[0, seg.height / 2, 0]}>
        <boxGeometry args={[len, seg.height, thickness]} />
        <meshStandardMaterial
          color={theme.isDark ? '#273449' : '#e2e8f0'}
          roughness={0.78}
          metalness={0.06}
        />
      </mesh>
      <mesh position={[0, seg.height + 0.02, 0]}>
        <boxGeometry args={[len, 0.04, thickness + 0.02]} />
        <meshStandardMaterial color={theme.officeWallCurb} roughness={0.5} metalness={0.25} />
      </mesh>
    </group>
  )
}

function FurnitureItem3D({
  item,
  theme,
}: {
  item: OfficeFurnitureItem
  theme: SpaceThemePalette
}) {
  const wood = theme.isDark ? '#5c4033' : '#a97b50'
  const darkWood = theme.isDark ? '#3d2a20' : '#6b4c35'
  const metal = theme.isDark ? '#475569' : '#94a3b8'
  const fabric = theme.isDark ? '#334155' : '#64748b'

  switch (item.kind) {
    case 'elevator_core':
      return (
        <group position={[item.x, 0, item.z]}>
          {/* Solid central elevator core housing */}
          <mesh position={[0, 1.375, 0]}>
            <boxGeometry args={[item.w, 2.75, item.d]} />
            <meshStandardMaterial
              color={theme.isDark ? '#1e293b' : '#cbd5e1'}
              roughness={0.42}
              metalness={0.52}
            />
          </mesh>
          {/* 4 Stainless Steel Elevator Doors (2 facing South, 2 facing North) */}
          {([-1.05, 1.05] as const).map((dx) =>
            ([-1, 1] as const).map((dir) => (
              <group key={`${dx}-${dir}`} position={[dx, 1.05, dir * (item.d / 2 + 0.02)]}>
                <mesh>
                  <boxGeometry args={[1.3, 2.05, 0.04]} />
                  <meshStandardMaterial
                    color={theme.isDark ? '#334155' : '#e2e8f0'}
                    roughness={0.25}
                    metalness={0.78}
                  />
                </mesh>
                {/* Center door seam */}
                <mesh position={[0, 0, dir * 0.024]}>
                  <boxGeometry args={[0.025, 2.0, 0.01]} />
                  <meshBasicMaterial color="#0f172a" />
                </mesh>
                {/* Illuminated floor indicator strip */}
                <mesh position={[0, 1.16, dir * 0.026]}>
                  <boxGeometry args={[0.42, 0.11, 0.015]} />
                  <meshStandardMaterial
                    color={theme.primary}
                    emissive={theme.primary}
                    emissiveIntensity={1.1}
                  />
                </mesh>
              </group>
            )),
          )}
        </group>
      )

    case 'reception_desk':
      return (
        <group position={[item.x, 0, item.z]}>
          <mesh position={[0, 0.525, 0]}>
            <boxGeometry args={[item.w, 1.05, item.d]} />
            <meshStandardMaterial
              color={theme.isDark ? '#1e293b' : '#f8fafc'}
              roughness={0.28}
              metalness={0.18}
            />
          </mesh>
          <mesh position={[0, 0.96, item.d / 2 + 0.01]}>
            <boxGeometry args={[item.w * 0.88, 0.05, 0.02]} />
            <meshStandardMaterial
              color={theme.primary}
              emissive={theme.primary}
              emissiveIntensity={0.85}
            />
          </mesh>
          {/* Branded backdrop wall behind reception */}
          <mesh position={[0, 1.1, -1.35]}>
            <boxGeometry args={[item.w * 1.15, 2.2, 0.16]} />
            <meshStandardMaterial
              color={theme.isDark ? '#0f172a' : '#1e293b'}
              roughness={0.45}
              metalness={0.3}
            />
          </mesh>
          <mesh position={[0, 1.45, -1.25]}>
            <boxGeometry args={[1.8, 0.28, 0.04]} />
            <meshStandardMaterial
              color={theme.primary}
              emissive={theme.primary}
              emissiveIntensity={1.0}
            />
          </mesh>
        </group>
      )

    case 'conference_table':
      return (
        <group position={[item.x, 0, item.z]} rotation={[0, item.rotY ?? 0, 0]}>
          <mesh position={[0, 0.74, 0]}>
            <boxGeometry args={[item.w, 0.08, item.d]} />
            <meshStandardMaterial color={wood} roughness={0.45} metalness={0.08} />
          </mesh>
          <mesh position={[-item.w * 0.32, 0.36, 0]}>
            <boxGeometry args={[0.14, 0.72, item.d * 0.65]} />
            <meshStandardMaterial color={metal} roughness={0.4} metalness={0.6} />
          </mesh>
          <mesh position={[item.w * 0.32, 0.36, 0]}>
            <boxGeometry args={[0.14, 0.72, item.d * 0.65]} />
            <meshStandardMaterial color={metal} roughness={0.4} metalness={0.6} />
          </mesh>
          {/* Conference chairs along north & south sides */}
          {(() => {
            const count = Math.max(2, Math.floor(item.w / 0.95))
            return Array.from({ length: count }, (_, i) => {
              const cx = ((i + 0.5) / count - 0.5) * (item.w - 0.4)
              return (
                <group key={i}>
                  <mesh position={[cx, 0.44, -item.d / 2 - 0.24]}>
                    <boxGeometry args={[0.38, 0.08, 0.38]} />
                    <meshStandardMaterial color={fabric} roughness={0.75} />
                  </mesh>
                  <mesh position={[cx, 0.44, item.d / 2 + 0.24]}>
                    <boxGeometry args={[0.38, 0.08, 0.38]} />
                    <meshStandardMaterial color={fabric} roughness={0.75} />
                  </mesh>
                </group>
              )
            })
          })()}
        </group>
      )

    case 'boss_desk':
      return (
        <group position={[item.x, 0, item.z]} rotation={[0, item.rotY ?? 0, 0]}>
          {/* Luxury walnut executive credenza & display bookcase */}
          <mesh position={[0, 0.825, 0]}>
            <boxGeometry args={[item.w, 1.65, item.d]} />
            <meshStandardMaterial color={darkWood} roughness={0.42} metalness={0.14} />
          </mesh>
          <mesh position={[-item.w / 2 - 0.01, 1.25, 0]}>
            <boxGeometry args={[0.02, 0.06, item.d * 0.85]} />
            <meshStandardMaterial color="#f59e0b" emissive="#f59e0b" emissiveIntensity={0.75} />
          </mesh>
        </group>
      )

    case 'sofa_set':
      return (
        <group position={[item.x, 0, item.z]} rotation={[0, item.rotY ?? 0, 0]}>
          {/* Main 3-seat sofa */}
          <mesh position={[0, 0.22, -item.d * 0.24]}>
            <boxGeometry args={[item.w * 0.88, 0.42, 0.72]} />
            <meshStandardMaterial color={theme.isDark ? '#475569' : '#64748b'} roughness={0.82} />
          </mesh>
          <mesh position={[0, 0.54, -item.d * 0.24 - 0.3]}>
            <boxGeometry args={[item.w * 0.88, 0.46, 0.16]} />
            <meshStandardMaterial color={theme.isDark ? '#334155' : '#475569'} roughness={0.82} />
          </mesh>
          {/* Low coffee table */}
          <mesh position={[0, 0.36, item.d * 0.24]}>
            <boxGeometry args={[item.w * 0.56, 0.06, 0.62]} />
            <meshStandardMaterial color={wood} roughness={0.4} metalness={0.12} />
          </mesh>
        </group>
      )

    case 'server_rack':
      return (
        <group position={[item.x, 0, item.z]}>
          <mesh position={[0, 1.025, 0]}>
            <boxGeometry args={[item.w, 2.05, item.d]} />
            <meshStandardMaterial color="#0f172a" roughness={0.45} metalness={0.62} />
          </mesh>
          {[0.45, 0.85, 1.25, 1.65].map((y) => (
            <mesh key={y} position={[0, y, item.d / 2 + 0.01]}>
              <boxGeometry args={[item.w * 0.72, 0.045, 0.015]} />
              <meshStandardMaterial
                color="#22d3ee"
                emissive="#22d3ee"
                emissiveIntensity={1.15}
              />
            </mesh>
          ))}
        </group>
      )

    case 'warehouse_shelf':
      return (
        <group position={[item.x, 0, item.z]}>
          {/* Steel shelf tiers */}
          {[0.35, 1.0, 1.65].map((y) => (
            <group key={y} position={[0, y, 0]}>
              <mesh>
                <boxGeometry args={[item.w, 0.05, item.d]} />
                <meshStandardMaterial color={metal} roughness={0.48} metalness={0.55} />
              </mesh>
              {/* Cardboard cargo boxes on shelf */}
              <mesh position={[-item.w * 0.26, 0.24, 0]}>
                <boxGeometry args={[item.w * 0.34, 0.42, item.d * 0.76]} />
                <meshStandardMaterial color="#d4a373" roughness={0.85} />
              </mesh>
              <mesh position={[item.w * 0.22, 0.2, 0]}>
                <boxGeometry args={[item.w * 0.3, 0.34, item.d * 0.72]} />
                <meshStandardMaterial color="#c49060" roughness={0.85} />
              </mesh>
            </group>
          ))}
        </group>
      )

    case 'cafe_bar':
      return (
        <group position={[item.x, 0, item.z]}>
          <mesh position={[0, 0.48, 0]}>
            <boxGeometry args={[item.w, 0.96, item.d]} />
            <meshStandardMaterial color={wood} roughness={0.52} />
          </mesh>
          <mesh position={[0, 0.98, 0]}>
            <boxGeometry args={[item.w + 0.08, 0.06, item.d + 0.1]} />
            <meshStandardMaterial color="#f8fafc" roughness={0.3} />
          </mesh>
          {/* Espresso machine silhouette */}
          <mesh position={[-item.w * 0.25, 1.2, 0]}>
            <boxGeometry args={[0.55, 0.38, 0.42]} />
            <meshStandardMaterial color="#334155" roughness={0.3} metalness={0.7} />
          </mesh>
        </group>
      )

    case 'bistro_table':
      return (
        <group position={[item.x, 0, item.z]}>
          <mesh position={[0, 0.72, 0]}>
            <cylinderGeometry args={[item.w * 0.42, item.w * 0.42, 0.06, 16]} />
            <meshStandardMaterial color={wood} roughness={0.48} />
          </mesh>
          <mesh position={[0, 0.36, 0]}>
            <cylinderGeometry args={[0.05, 0.08, 0.72, 10]} />
            <meshStandardMaterial color={metal} roughness={0.4} metalness={0.65} />
          </mesh>
        </group>
      )

    case 'wc_block_male':
    case 'wc_block_female': {
      const accent = item.kind === 'wc_block_male' ? '#3b82f6' : '#ec4899'
      return (
        <group position={[item.x, 0, item.z]}>
          {/* 3 privacy cubicles along north wall */}
          {([-0.82, 0, 0.82] as const).map((cx) => (
            <group key={cx} position={[cx, 0, -0.45]}>
              <mesh position={[0, 0.95, 0]}>
                <boxGeometry args={[0.76, 1.85, 1.05]} />
                <meshStandardMaterial
                  color={theme.isDark ? '#1e293b' : '#f1f5f9'}
                  roughness={0.65}
                />
              </mesh>
              <mesh position={[0, 0.95, 0.54]}>
                <boxGeometry args={[0.66, 1.65, 0.03]} />
                <meshStandardMaterial color={accent} roughness={0.45} transparent opacity={0.85} />
              </mesh>
            </group>
          ))}
          {/* Ceramic vanity sink counter */}
          <mesh position={[0, 0.39, 0.82]}>
            <boxGeometry args={[item.w * 0.86, 0.78, 0.48]} />
            <meshStandardMaterial color="#f8fafc" roughness={0.28} />
          </mesh>
        </group>
      )
    }

    case 'plant':
      return (
        <group position={[item.x, 0, item.z]}>
          <mesh position={[0, 0.22, 0]}>
            <cylinderGeometry args={[0.2, 0.16, 0.44, 10]} />
            <meshStandardMaterial color="#e2e8f0" roughness={0.65} />
          </mesh>
          <mesh position={[0, 0.78, 0]}>
            <dodecahedronGeometry args={[0.36, 0]} />
            <meshStandardMaterial color="#15803d" roughness={0.78} />
          </mesh>
        </group>
      )
  }
}

export function OfficeBuildingArchitecture3D({
  blueprint,
  theme,
  showZoneLabels = true,
}: {
  blueprint: OfficeFloorBlueprint
  theme: SpaceThemePalette
  showZoneLabels?: boolean
}) {
  const pillarGeoArgs = useMemo<[number, number, number]>(() => [0.54, 2.65, 0.54], [])
  const perimeterSegments = useMemo<OfficeWallSegment[]>(() => {
    const pts = blueprint.perimeter
    if (!pts || pts.length < 3) return []
    return pts.map(([x1, z1], idx) => {
      const [x2, z2] = pts[(idx + 1) % pts.length]
      return {
        x1,
        z1,
        x2,
        z2,
        height: 2.68,
        glass: true,
        thickness: 0.14,
      }
    })
  }, [blueprint.perimeter])

  return (
    <group>
      {/* Color-coded architectural department & room floor zones */}
      {blueprint.zones.map((zone) => (
        <group key={zone.id} position={[zone.x + zone.w / 2, 0.008, zone.z + zone.d / 2]}>
          <mesh rotation={[-Math.PI / 2, 0, 0]}>
            <planeGeometry args={[zone.w, zone.d]} />
            <meshStandardMaterial
              color={theme.isDark ? zone.darkColor : zone.color}
              roughness={0.88}
              metalness={0.02}
              transparent
              opacity={theme.isDark ? 0.65 : 0.72}
            />
          </mesh>
          {showZoneLabels && (
            <ZoneBadgeSprite
              label={zone.label}
              kind={zone.kind}
              isDark={theme.isDark}
              position={[0, 2.55, 0]}
              scaleHeight={blueprint.width >= 50 ? 0.92 : 0.86}
            />
          )}
        </group>
      ))}

      {/* Sculpted Exterior Architectural Glass Curtain Wall (when polygonal CAD perimeter is provided) */}
      {perimeterSegments.map((seg, idx) => (
        <WallMesh key={`perim-${idx}`} seg={seg} theme={theme} />
      ))}

      {/* Solid & Glass Interior Partition Walls (with doorways!) */}
      {blueprint.walls.map((seg, idx) => (
        <WallMesh key={idx} seg={seg} theme={theme} />
      ))}

      {/* Structural Concrete Columns (立柱: rectangular or CAD cylindrical) */}
      {blueprint.pillars.map((pillar, idx) => (
        <group key={idx} position={[pillar.x, 0, pillar.z]}>
          {pillar.circular ? (
            <>
              <mesh position={[0, 1.34, 0]}>
                <cylinderGeometry args={[0.46, 0.46, 2.68, 20]} />
                <meshStandardMaterial
                  color={theme.isDark ? '#475569' : '#94a3b8'}
                  roughness={0.58}
                  metalness={0.18}
                />
              </mesh>
              <mesh position={[0, 0.07, 0]}>
                <cylinderGeometry args={[0.56, 0.58, 0.14, 20]} />
                <meshStandardMaterial color={theme.officeWallCurb} roughness={0.48} metalness={0.35} />
              </mesh>
              <mesh position={[0, 2.69, 0]}>
                <cylinderGeometry args={[0.5, 0.5, 0.06, 20]} />
                <meshStandardMaterial color={theme.officeWallCurb} roughness={0.45} metalness={0.4} />
              </mesh>
            </>
          ) : (
            <>
              <mesh position={[0, 1.325, 0]}>
                <boxGeometry args={pillarGeoArgs} />
                <meshStandardMaterial
                  color={theme.isDark ? '#334155' : '#cbd5e1'}
                  roughness={0.62}
                  metalness={0.18}
                />
              </mesh>
              <mesh position={[0, 0.06, 0]}>
                <boxGeometry args={[0.64, 0.12, 0.64]} />
                <meshStandardMaterial color={theme.officeWallCurb} roughness={0.5} metalness={0.35} />
              </mesh>
            </>
          )}
        </group>
      ))}

      {/* Architectural Room Fixtures & Core Furniture */}
      {blueprint.furniture.map((item) => (
        <FurnitureItem3D key={item.id} item={item} theme={theme} />
      ))}
    </group>
  )
}
