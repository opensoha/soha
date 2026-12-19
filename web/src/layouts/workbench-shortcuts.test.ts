import { describe, expect, it } from 'vitest'
import {
  getAccessibleCommandShortcuts,
  GLOBAL_UTILITY_COMMAND_SHORTCUTS,
  PORTAL_WORKBENCH_SHORTCUTS,
} from './workbench-shortcuts'

describe('workbench shortcut navigation', () => {
  it('keeps Portal 2nd rail minimal and moves global utilities to command shortcuts', () => {
    expect(PORTAL_WORKBENCH_SHORTCUTS.map((item) => item.path)).toEqual([
      '/portal/colleague-works',
      '/portal/my-apps',
    ])
    expect(GLOBAL_UTILITY_COMMAND_SHORTCUTS.map((item) => item.path)).toEqual([
      '/portal/inbox',
      '/portal/profile',
      '/portal/profile?tab=devices',
      '/about',
    ])

    const portalOnly = getAccessibleCommandShortcuts({
      permissionKeys: ['workbench.home.view', 'identity.portal.view'],
      visibleMenuIds: [],
      visibleMenus: [],
    }).map((item) => item.path)

    expect(portalOnly).toContain('/portal/inbox')
    expect(portalOnly).toContain('/portal/colleague-works')
    expect(portalOnly).toContain('/portal/profile')
    expect(portalOnly).toContain('/portal/profile?tab=devices')
    expect(portalOnly).toContain('/about')
    expect(portalOnly).not.toContain('/portal/security')
    expect(portalOnly).not.toContain('/account/endpoint-devices')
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
