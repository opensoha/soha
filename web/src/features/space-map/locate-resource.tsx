import { AnimatedIcon } from '@/components/animated-icon'
import type { SpaceMapResourceKind } from '@opensoha/contracts/gen/ts/sohaapi'
import { App, Button } from 'antd'
import { useCallback, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { localeText, useI18n } from '@/i18n'
import { ApiError } from '@/services/api-client'
import { claimApiReadPresentation } from '@/services/api-error'
import { readableQueryData } from '@/utils/query-feedback'
import { spaceMapApi } from './api'

export function useSpaceMapLocateAction() {
  const navigate = useNavigate()
  const { message } = App.useApp()
  const { localeCode } = useI18n()
  return useCallback(
    async (resourceKind: SpaceMapResourceKind, resourceId: string) => {
      try {
        const location = await spaceMapApi.locateResource(resourceKind, resourceId)
        navigate(
          `/portal/space-map?floorId=${encodeURIComponent(
            location.floorId,
          )}&placementId=${encodeURIComponent(location.placementId)}`,
        )
        return true
      } catch (error) {
        if (error instanceof ApiError) {
          const release = claimApiReadPresentation(error)
          if (release) window.setTimeout(release, 10_000)
        }
        message.info(
          localeText(
            localeCode,
            '该资源未绑定到当前可见的空间地图，或你没有查看对应楼层的权限。',
            'This resource is not bound on a visible floor, or you cannot view that floor.',
          ),
        )
        return false
      }
    },
    [localeCode, message, navigate],
  )
}

export function SpaceMapLocateButton({
  resourceKind,
  resourceId,
}: {
  resourceKind: SpaceMapResourceKind
  resourceId?: string
}) {
  const { localeCode } = useI18n()
  const permissionQuery = usePermissionSnapshot()
  const permission = readableQueryData(permissionQuery)?.data
  const locate = useSpaceMapLocateAction()
  const [pending, setPending] = useState(false)
  if (!resourceId || !hasPermission(permission, 'identity.portal.view')) return null
  const label = localeText(localeCode, '在地图中定位', 'Locate on map')
  return (
    <Button
      icon={<AnimatedIcon name="map-pin" />}
      loading={pending}
      onClick={() => {
        setPending(true)
        void locate(resourceKind, resourceId).finally(() => setPending(false))
      }}
    >
      {label}
    </Button>
  )
}
