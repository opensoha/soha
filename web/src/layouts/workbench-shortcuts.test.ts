import { describe, expect, it } from 'vitest'
import {
  getAccessibleCommandShortcuts,
  PORTAL_WORKBENCH_SHORTCUTS,
} from './workbench-shortcuts'

describe('workbench shortcut navigation', () => {
  it('exposes My Devices in the Portal sidebar and filters shortcuts by route permission metadata', () => {
    expect(PORTAL_WORKBENCH_SHORTCUTS.some((item) => item.path === '/account/endpoint-devices')).toBe(
      true,
    )

    const portalOnly = getAccessibleCommandShortcuts({
      permissionKeys: ['workbench.home.view', 'identity.portal.view'],
      visibleMenuIds: [],
      visibleMenus: [],
    }).map((item) => item.path)

    expect(portalOnly).toContain('/portal/inbox')
    expect(portalOnly).toContain('/portal/colleague-works')
    expect(portalOnly).toContain('/account/endpoint-devices')
    expect(portalOnly).toContain('/space/office')
    expect(portalOnly).not.toContain('/portal/my-apps')
    expect(portalOnly).not.toContain('/space/machine-room')
    expect(portalOnly).not.toContain('/heya')

    const full = getAccessibleCommandShortcuts({
      permissionKeys: [
        'workbench.home.view',
        'identity.portal.view',
        'apphosting.apps.view',
        'space_map.machine_room.view',
        'observe.ai.chat',
      ],
      visibleMenuIds: [],
      visibleMenus: [],
    }).map((item) => item.path)

    expect(full).toContain('/portal/my-apps')
    expect(full).toContain('/space/machine-room')
    expect(full).toContain('/heya')
  })
})
