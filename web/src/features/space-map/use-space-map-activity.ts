import { useEffect } from 'react'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { claimApiErrorPresentation, isApiError } from '@/services/api-error'
import { useAuthStore } from '@/stores/auth-store'
import { readableQueryData } from '@/utils/query-feedback'
import { spaceMapApi } from './api'

const ACTIVITY_THROTTLE_MS = 60_000

export function useSpaceMapActivityBeacon() {
  const userId = useAuthStore((state) => state.user?.userId)
  const permissionQuery = usePermissionSnapshot()
  const permission = readableQueryData(permissionQuery)?.data
  const enabled = Boolean(userId) && hasPermission(permission, 'identity.portal.view')

  useEffect(() => {
    if (!enabled) return undefined
    let lastSentAt = 0
    let inFlight = false
    let disposed = false
    const record = () => {
      if (disposed || inFlight) return
      if (document.visibilityState !== 'visible' || !document.hasFocus()) return
      const now = Date.now()
      if (now - lastSentAt < ACTIVITY_THROTTLE_MS) return
      lastSentAt = now
      inFlight = true
      void spaceMapApi
        .recordActivity()
        .catch((error: unknown) => {
          if (isApiError(error)) claimApiErrorPresentation(error)?.()
        })
        .finally(() => {
          inFlight = false
        })
    }
    window.addEventListener('pointerdown', record, { capture: true, passive: true })
    window.addEventListener('keydown', record, { capture: true })
    return () => {
      disposed = true
      window.removeEventListener('pointerdown', record, true)
      window.removeEventListener('keydown', record, true)
    }
  }, [enabled, userId])
}
