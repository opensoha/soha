import { Environment, Lightformer } from '@react-three/drei'
import { Component, useEffect, useState } from 'react'
import type { ErrorInfo, ReactNode } from 'react'
import { useDocumentHidden } from '@/utils/use-document-hidden'
import type { SpaceThemePalette } from './r3f-theme'

export function useSpaceMotionEnabled() {
  const hidden = useDocumentHidden()
  const [reduced, setReduced] = useState(() =>
    typeof window !== 'undefined' && typeof window.matchMedia === 'function'
      ? window.matchMedia('(prefers-reduced-motion: reduce)').matches
      : false,
  )

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
    const query = window.matchMedia('(prefers-reduced-motion: reduce)')
    const update = () => setReduced(query.matches)
    update()
    query.addEventListener('change', update)
    return () => query.removeEventListener('change', update)
  }, [])

  return !hidden && !reduced
}

/**
 * Offline-safe PBR studio lighting rig using procedural Lightformers (zero CDN fetches).
 * Adapts intensities and accent rim lights dynamically to Soha's active theme palette.
 */
export function SpaceStudioRig({
  theme,
  center,
  radius,
  enableShadows = true,
}: {
  theme: SpaceThemePalette
  center: [number, number, number]
  radius: number
  enableShadows?: boolean
}) {
  const [cx, , cz] = center
  const span = Math.max(radius, 8)
  const shadowExtent = Math.min(Math.max(span * 1.15, 10), 48)

  return (
    <>
      <ambientLight intensity={theme.ambientIntensity} />
      <hemisphereLight
        args={[theme.hemiSky, theme.hemiGround, theme.isDark ? 0.55 : 0.72]}
      />
      <directionalLight
        castShadow={enableShadows}
        position={[cx - span * 0.75, span * 1.45, cz + span * 0.85]}
        intensity={theme.keyLightIntensity}
        color={theme.isDark ? '#eef4ff' : '#fffdf8'}
        shadow-mapSize={[1024, 1024]}
        shadow-bias={-0.0004}
        shadow-camera-near={1}
        shadow-camera-far={span * 6}
        shadow-camera-left={-shadowExtent}
        shadow-camera-right={shadowExtent}
        shadow-camera-top={shadowExtent}
        shadow-camera-bottom={-shadowExtent}
      />
      <directionalLight
        position={[cx + span * 0.9, span * 0.8, cz - span * 0.7]}
        intensity={theme.fillLightIntensity}
        color={theme.accentSecondary}
      />
      <directionalLight
        position={[cx, span * 0.6, cz - span * 1.1]}
        intensity={theme.rimLightIntensity}
        color={theme.primary}
      />
      <Environment resolution={128} frames={1} environmentIntensity={theme.envIntensity}>
        <Lightformer
          form="rect"
          intensity={theme.isDark ? 1.4 : 2.1}
          color="#ffffff"
          position={[0, 12, 0]}
          rotation={[Math.PI / 2, 0, 0]}
          scale={[18, 18, 1]}
        />
        <Lightformer
          form="ring"
          intensity={theme.isDark ? 1.6 : 0.9}
          color={theme.primary}
          position={[-10, 6, -8]}
          rotation={[0, Math.PI / 4, 0]}
          scale={8}
        />
        <Lightformer
          form="rect"
          intensity={theme.isDark ? 1.2 : 1.0}
          color={theme.accentSecondary}
          position={[12, 4, 8]}
          rotation={[0, -Math.PI / 3, 0]}
          scale={[10, 4, 1]}
        />
      </Environment>
    </>
  )
}

interface BoundaryProps {
  fallback: ReactNode
  onError?: () => void
  children: ReactNode
}

interface BoundaryState {
  failed: boolean
}

export class WebGLCanvasBoundary extends Component<BoundaryProps, BoundaryState> {
  state: BoundaryState = { failed: false }

  static getDerivedStateFromError(): BoundaryState {
    return { failed: true }
  }

  componentDidCatch(_error: Error, _info: ErrorInfo) {
    this.props.onError?.()
  }

  render() {
    if (this.state.failed) return this.props.fallback
    return this.props.children
  }
}
