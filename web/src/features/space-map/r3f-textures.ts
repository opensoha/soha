import { useEffect, useMemo } from 'react'
import { CanvasTexture, LinearSRGBColorSpace, RepeatWrapping, SRGBColorSpace } from 'three'
import type { SpaceThemePalette } from './r3f-theme'

export interface SpaceProceduralTextures {
  serverFront: CanvasTexture
  switchFront: CanvasTexture
  deviceFront: CanvasTexture
  screenActive: CanvasTexture
  screenIdle: CanvasTexture
  rackDoorMesh: CanvasTexture
  dispose: () => void
}

function makeCanvas(width: number, height: number): [HTMLCanvasElement, CanvasRenderingContext2D] {
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('2D canvas unavailable')
  return [canvas, ctx]
}

function buildServerFrontTexture(theme: SpaceThemePalette): CanvasTexture {
  const [canvas, ctx] = makeCanvas(512, 128)
  ctx.fillStyle = theme.isDark ? '#151b26' : '#232c3b'
  ctx.fillRect(0, 0, 512, 128)

  // Subtle brushed metal highlight strip
  const grad = ctx.createLinearGradient(0, 0, 0, 128)
  grad.addColorStop(0, 'rgba(255,255,255,0.08)')
  grad.addColorStop(0.5, 'rgba(255,255,255,0.0)')
  grad.addColorStop(1, 'rgba(0,0,0,0.22)')
  ctx.fillStyle = grad
  ctx.fillRect(0, 0, 512, 128)

  // Rack ears
  ctx.fillStyle = '#3b475c'
  ctx.fillRect(0, 0, 22, 128)
  ctx.fillRect(490, 0, 22, 128)

  // 8 hot-swap NVMe/SAS drive bays
  for (let i = 0; i < 8; i++) {
    const x = 34 + i * 50
    ctx.fillStyle = '#0e131c'
    ctx.fillRect(x, 18, 44, 92)
    ctx.strokeStyle = '#334155'
    ctx.lineWidth = 2
    ctx.strokeRect(x, 18, 44, 92)

    // Ventilation perforation slits
    ctx.fillStyle = '#1e293b'
    for (let row = 0; row < 5; row++) {
      ctx.fillRect(x + 6, 30 + row * 12, 26, 4)
    }
    // Latch handle
    ctx.fillStyle = theme.primary
    ctx.fillRect(x + 35, 30, 5, 56)
    // Tiny activity LED
    ctx.fillStyle = i % 3 === 0 ? theme.success : theme.accentSecondary
    ctx.fillRect(x + 6, 94, 6, 5)
  }

  // Right status & power block
  ctx.fillStyle = '#0b1018'
  ctx.fillRect(442, 18, 38, 92)
  ctx.fillStyle = theme.success
  ctx.beginPath()
  ctx.arc(461, 44, 6, 0, Math.PI * 2)
  ctx.fill()
  ctx.fillStyle = theme.primary
  ctx.fillRect(451, 66, 20, 6)
  ctx.fillStyle = '#475569'
  ctx.fillRect(451, 82, 20, 6)

  const tex = new CanvasTexture(canvas)
  tex.colorSpace = SRGBColorSpace
  tex.needsUpdate = true
  return tex
}

function buildSwitchFrontTexture(theme: SpaceThemePalette): CanvasTexture {
  const [canvas, ctx] = makeCanvas(512, 96)
  ctx.fillStyle = theme.isDark ? '#132028' : '#1f303a'
  ctx.fillRect(0, 0, 512, 96)

  ctx.fillStyle = '#334e5e'
  ctx.fillRect(0, 0, 20, 96)
  ctx.fillRect(492, 0, 20, 96)

  // Left brand & console block
  ctx.fillStyle = theme.accentSecondary
  ctx.fillRect(30, 22, 6, 52)
  ctx.fillStyle = '#0b1318'
  ctx.fillRect(44, 24, 34, 48)
  ctx.fillStyle = theme.success
  ctx.fillRect(50, 32, 8, 6)
  ctx.fillStyle = theme.primary
  ctx.fillRect(50, 46, 8, 6)

  // 3 groups of 8 RJ45 ports (2 rows x 4 cols per group)
  for (let g = 0; g < 3; g++) {
    const gx = 94 + g * 102
    ctx.fillStyle = '#0b1116'
    ctx.fillRect(gx - 4, 14, 94, 68)
    for (let col = 0; col < 4; col++) {
      for (let row = 0; row < 2; row++) {
        const px = gx + col * 22
        const py = 20 + row * 30
        ctx.fillStyle = '#1e293b'
        ctx.fillRect(px, py, 18, 22)
        ctx.strokeStyle = '#475569'
        ctx.lineWidth = 1.5
        ctx.strokeRect(px, py, 18, 22)
        // Port link LED
        ctx.fillStyle = (g + col + row) % 2 === 0 ? theme.success : theme.accentSecondary
        ctx.fillRect(px + 2, py + 2, 4, 3)
      }
    }
  }

  // 4 SFP+ fiber uplinks on right
  for (let s = 0; s < 4; s++) {
    const sx = 406 + s * 20
    ctx.fillStyle = '#090e14'
    ctx.fillRect(sx, 22, 16, 52)
    ctx.strokeStyle = theme.accentSecondary
    ctx.lineWidth = 1.2
    ctx.strokeRect(sx, 22, 16, 52)
  }

  const tex = new CanvasTexture(canvas)
  tex.colorSpace = SRGBColorSpace
  tex.needsUpdate = true
  return tex
}

function buildDeviceFrontTexture(theme: SpaceThemePalette): CanvasTexture {
  const [canvas, ctx] = makeCanvas(512, 128)
  ctx.fillStyle = theme.isDark ? '#1a1c2b' : '#282c3f'
  ctx.fillRect(0, 0, 512, 128)

  // Matte front louver grille on left
  for (let i = 0; i < 14; i++) {
    ctx.fillStyle = '#0e111a'
    ctx.fillRect(28 + i * 18, 22, 10, 84)
  }

  // Center OLED status strip
  ctx.fillStyle = '#070a12'
  ctx.fillRect(296, 28, 132, 72)
  ctx.strokeStyle = theme.accentTertiary
  ctx.lineWidth = 2
  ctx.strokeRect(296, 28, 132, 72)
  ctx.fillStyle = theme.accentSecondary
  ctx.fillRect(310, 44, 68, 8)
  ctx.fillStyle = theme.primary
  ctx.fillRect(310, 62, 98, 6)
  ctx.fillStyle = theme.success
  ctx.fillRect(310, 76, 48, 6)

  // Status indicator
  ctx.fillStyle = theme.success
  ctx.beginPath()
  ctx.arc(462, 64, 9, 0, Math.PI * 2)
  ctx.fill()

  const tex = new CanvasTexture(canvas)
  tex.colorSpace = SRGBColorSpace
  tex.needsUpdate = true
  return tex
}

function buildMonitorScreenTexture(theme: SpaceThemePalette, active: boolean): CanvasTexture {
  const [canvas, ctx] = makeCanvas(384, 240)
  const bg = ctx.createLinearGradient(0, 0, 384, 240)
  if (active) {
    bg.addColorStop(0, '#0f172a')
    bg.addColorStop(1, '#1e293b')
  } else {
    bg.addColorStop(0, '#111827')
    bg.addColorStop(1, '#1f2937')
  }
  ctx.fillStyle = bg
  ctx.fillRect(0, 0, 384, 240)

  // Top OS / IDE window bar
  ctx.fillStyle = active ? '#1e293b' : '#18212f'
  ctx.fillRect(0, 0, 384, 26)
  // macOS traffic light dots
  const dots = ['#ef4444', '#f59e0b', '#22c55e']
  dots.forEach((c, idx) => {
    ctx.fillStyle = active ? c : '#475569'
    ctx.beginPath()
    ctx.arc(16 + idx * 14, 13, 4.2, 0, Math.PI * 2)
    ctx.fill()
  })
  // Window title bar tab pill
  ctx.fillStyle = active ? 'rgba(56, 189, 248, 0.25)' : 'rgba(148, 163, 184, 0.14)'
  ctx.fillRect(68, 6, 108, 14)

  if (active) {
    // Left IDE / Explorer sidebar
    ctx.fillStyle = '#0b1220'
    ctx.fillRect(0, 26, 76, 214)
    for (let i = 0; i < 7; i += 1) {
      ctx.fillStyle = i === 2 ? '#38bdf8' : 'rgba(148, 163, 184, 0.38)'
      ctx.fillRect(12, 40 + i * 24, 48 - (i % 3) * 10, 7)
    }

    // Center code editor panel with vibrant syntax-highlighted lines
    ctx.fillStyle = '#111c32'
    ctx.fillRect(84, 34, 174, 196)
    const codePalette = ['#38bdf8', '#34d399', '#fbbf24', '#c084fc', '#e2e8f0']
    for (let row = 0; row < 11; row += 1) {
      const y = 48 + row * 16
      const indent = (row % 4 === 1 || row % 4 === 2) ? 16 : 0
      ctx.fillStyle = codePalette[row % codePalette.length]
      ctx.fillRect(96 + indent, y, 36 + ((row * 17) % 34), 6)
      ctx.fillStyle = 'rgba(226, 232, 240, 0.72)'
      ctx.fillRect(142 + indent, y, 42 + ((row * 23) % 52), 6)
    }

    // Right live metrics / terminal dashboard card
    ctx.fillStyle = '#0d1a2e'
    ctx.fillRect(266, 34, 108, 96)
    // Bright telemetry sparkline curve
    ctx.strokeStyle = '#34d399'
    ctx.lineWidth = 3.2
    ctx.beginPath()
    const pts = [110, 96, 102, 78, 84, 62, 68, 52]
    pts.forEach((py, idx) => {
      const px = 276 + idx * 12.5
      if (idx === 0) ctx.moveTo(px, py)
      else ctx.lineTo(px, py)
    })
    ctx.stroke()

    // Status pills & KPI bar below chart
    ctx.fillStyle = '#162540'
    ctx.fillRect(266, 138, 108, 92)
    ctx.fillStyle = '#38bdf8'
    ctx.fillRect(276, 152, 86, 10)
    ctx.fillStyle = '#22c55e'
    ctx.fillRect(276, 172, 64, 10)
    ctx.fillStyle = theme.primary
    ctx.fillRect(276, 192, 76, 10)
    ctx.fillStyle = '#f59e0b'
    ctx.fillRect(276, 212, 42, 8)
  } else {
    // Clean dark standby lock-screen clock silhouette
    ctx.fillStyle = 'rgba(148, 163, 184, 0.28)'
    ctx.fillRect(136, 92, 112, 24)
    ctx.fillStyle = 'rgba(148, 163, 184, 0.16)'
    ctx.fillRect(156, 128, 72, 10)
    ctx.strokeStyle = 'rgba(99, 102, 241, 0.35)'
    ctx.lineWidth = 2
    ctx.strokeRect(116, 74, 152, 84)
  }

  const tex = new CanvasTexture(canvas)
  tex.colorSpace = SRGBColorSpace
  tex.needsUpdate = true
  return tex
}

function buildRackDoorMeshTexture(): CanvasTexture {
  const [canvas, ctx] = makeCanvas(64, 64)
  ctx.fillStyle = 'rgba(0,0,0,0)'
  ctx.clearRect(0, 0, 64, 64)
  ctx.fillStyle = 'rgba(255,255,255,0.32)'
  ctx.fillRect(0, 0, 64, 64)
  ctx.fillStyle = 'rgba(0,0,0,0.85)'
  for (let y = 4; y < 64; y += 8) {
    for (let x = 4; x < 64; x += 8) {
      ctx.beginPath()
      ctx.arc(x, y, 2.2, 0, Math.PI * 2)
      ctx.fill()
    }
  }
  const tex = new CanvasTexture(canvas)
  tex.colorSpace = LinearSRGBColorSpace
  tex.wrapS = RepeatWrapping
  tex.wrapT = RepeatWrapping
  tex.repeat.set(8, 22)
  tex.needsUpdate = true
  return tex
}

export function useSpaceProceduralTextures(theme: SpaceThemePalette): SpaceProceduralTextures {
  const textures = useMemo(() => {
    const serverFront = buildServerFrontTexture(theme)
    const switchFront = buildSwitchFrontTexture(theme)
    const deviceFront = buildDeviceFrontTexture(theme)
    const screenActive = buildMonitorScreenTexture(theme, true)
    const screenIdle = buildMonitorScreenTexture(theme, false)
    const rackDoorMesh = buildRackDoorMeshTexture()

    return {
      serverFront,
      switchFront,
      deviceFront,
      screenActive,
      screenIdle,
      rackDoorMesh,
      dispose() {
        serverFront.dispose()
        switchFront.dispose()
        deviceFront.dispose()
        screenActive.dispose()
        screenIdle.dispose()
        rackDoorMesh.dispose()
      },
    }
  }, [theme])

  useEffect(() => () => textures.dispose(), [textures])
  return textures
}
