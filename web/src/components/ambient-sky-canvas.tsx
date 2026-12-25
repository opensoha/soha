import { useEffect, useRef, useState } from 'react'
import { useDocumentHidden } from '@/utils/use-document-hidden'
import './ambient-sky-canvas.css'

export interface AmbientSkyCanvasProps {
  variant: 'workspace' | 'login'
  className?: string
}

const DEFAULT_STOPS: [string, string, string] = ['#1677ff', '#4096ff', '#38bdf8']
const FRAME_INTERVAL_MS = 28
type RgbTuple = [number, number, number]

function hexToRgb(hex: string): RgbTuple {
  const cleaned = hex.trim().replace('#', '')
  if (cleaned.length === 3) {
    const r = Number.parseInt(cleaned[0] + cleaned[0], 16)
    const g = Number.parseInt(cleaned[1] + cleaned[1], 16)
    const b = Number.parseInt(cleaned[2] + cleaned[2], 16)
    if (!Number.isNaN(r) && !Number.isNaN(g) && !Number.isNaN(b)) {
      return [r, g, b]
    }
  }
  if (cleaned.length === 6) {
    const value = Number.parseInt(cleaned, 16)
    if (!Number.isNaN(value)) {
      return [(value >> 16) & 255, (value >> 8) & 255, value & 255]
    }
  }
  return [22, 119, 255]
}

function readStops(): [string, string, string] {
  if (typeof window === 'undefined' || typeof document === 'undefined') {
    return DEFAULT_STOPS
  }
  const style = window.getComputedStyle(document.documentElement)
  const c1 = style.getPropertyValue('--soha-sky-c1').trim() || DEFAULT_STOPS[0]
  const c2 = style.getPropertyValue('--soha-sky-c2').trim() || DEFAULT_STOPS[1]
  const c3 = style.getPropertyValue('--soha-sky-c3').trim() || DEFAULT_STOPS[2]
  return [c1, c2, c3]
}

function readReducedMotion(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    return false
  }
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

export function AmbientSkyCanvas({ variant, className }: AmbientSkyCanvasProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const documentHidden = useDocumentHidden()
  const [reducedMotion, setReducedMotion] = useState(readReducedMotion)
  const [themeVersion, setThemeVersion] = useState(0)

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
      return undefined
    }
    const media = window.matchMedia('(prefers-reduced-motion: reduce)')
    const syncMotion = () => setReducedMotion(media.matches)
    if (typeof media.addEventListener === 'function') {
      media.addEventListener('change', syncMotion)
      return () => media.removeEventListener('change', syncMotion)
    }
    media.addListener(syncMotion)
    return () => media.removeListener(syncMotion)
  }, [])

  useEffect(() => {
    if (typeof MutationObserver === 'undefined' || typeof document === 'undefined') {
      return undefined
    }
    const observer = new MutationObserver(() => {
      setThemeVersion((version) => version + 1)
    })
    observer.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme-mode', 'style', 'class'],
    })
    return () => observer.disconnect()
  }, [])

  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas) return undefined
    // jsdom logs an unimplemented-canvas error even inside try/catch.
    if (typeof navigator !== 'undefined' && /jsdom/i.test(navigator.userAgent)) return undefined
    let ctx: CanvasRenderingContext2D | null = null
    try {
      ctx = canvas.getContext('2d')
    } catch {
      return undefined
    }
    if (!ctx) return undefined

    const stops = readStops().map(hexToRgb)
    let pixels: ImageData | null = null
    let timeSec = 0

    const syncSize = () => {
      const parent = canvas.parentElement
      const targetWidth = parent?.clientWidth || window.innerWidth || 1280
      const targetHeight = parent?.clientHeight || window.innerHeight || 720
      const maxDim = variant === 'login' ? 200 : 156
      const scale = maxDim / Math.max(1, targetWidth, targetHeight)
      const nextWidth = Math.max(1, Math.round(targetWidth * scale))
      const nextHeight = Math.max(1, Math.round(targetHeight * scale))
      if (canvas.width !== nextWidth || canvas.height !== nextHeight || !pixels) {
        canvas.width = nextWidth
        canvas.height = nextHeight
        pixels = ctx.createImageData(nextWidth, nextHeight)
      }
    }

    const drawFrame = (phaseSec: number) => {
      if (!pixels) return
      const width = pixels.width
      const height = pixels.height
      const data = pixels.data
      const unit = 5.6 / Math.max(height, width * 0.57)
      const t = phaseSec * 0.48
      const [c1, c2, c3] = stops

      for (let j = 0, k = 0; j < height; j += 1) {
        const y = (j - height * 0.38) * unit + t * 0.18
        for (let i = 0; i < width; i += 1, k += 4) {
          const x = (i - width * 0.5) * unit - t * 0.36
          let u = x + 0.087 * y
          let v = y - 0.087 * x
          for (let n = 1; n <= 5; n += 1) {
            const freq = 1 + 0.48 * n
            u += (0.53 / n) * Math.sin(freq * v + t + 2 * n)
            v += (0.51 / n) * Math.cos(freq * u - 0.78 * t + n)
          }
          const wave = Math.sin(1.45 * u + 0.55 * t) * Math.cos(1.38 * v - 0.42 * t)
          const alpha = Math.max(
            0,
            Math.min(1, 0.24 + 1.05 * wave + 0.14 * Math.sin(2.2 * t + x * 1.3)),
          )
          const mix = 0.5 + 0.5 * Math.sin(u * 0.9 - v * 0.7 + t * 0.65)
          let r: number
          let g: number
          let b: number
          if (mix < 0.5) {
            const s = mix * 2
            r = c1[0] + (c2[0] - c1[0]) * s
            g = c1[1] + (c2[1] - c1[1]) * s
            b = c1[2] + (c2[2] - c1[2]) * s
          } else {
            const s = (mix - 0.5) * 2
            r = c2[0] + (c3[0] - c2[0]) * s
            g = c2[1] + (c3[1] - c2[1]) * s
            b = c2[2] + (c3[2] - c2[2]) * s
          }
          data[k] = r
          data[k + 1] = g
          data[k + 2] = b
          data[k + 3] = 255 * Math.pow(alpha, 1.3)
        }
      }
      ctx.putImageData(pixels, 0, 0)
    }

    syncSize()
    drawFrame(timeSec)

    if (reducedMotion || documentHidden) {
      return undefined
    }

    let rafId = 0
    let lastDraw = 0

    const tick = (now: number) => {
      if (lastDraw === 0) {
        lastDraw = now
      } else if (now - lastDraw >= FRAME_INTERVAL_MS) {
        timeSec += Math.min(now - lastDraw, 100) / 1000
        lastDraw = now
        drawFrame(timeSec)
      }
      rafId = window.requestAnimationFrame(tick)
    }

    rafId = window.requestAnimationFrame(tick)

    const onResize = () => {
      syncSize()
      drawFrame(timeSec)
    }
    window.addEventListener('resize', onResize, { passive: true })

    return () => {
      window.cancelAnimationFrame(rafId)
      window.removeEventListener('resize', onResize)
    }
  }, [documentHidden, reducedMotion, themeVersion, variant])

  return (
    <canvas
      ref={canvasRef}
      aria-hidden="true"
      className={`soha-ambient-sky is-${variant}${className ? ` ${className}` : ''}`}
      data-reduced-motion={reducedMotion ? 'true' : 'false'}
      data-testid={`ambient-sky-${variant}`}
    />
  )
}
