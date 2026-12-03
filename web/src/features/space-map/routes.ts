import type { SpaceMapFloorKind } from '@opensoha/contracts/gen/ts/sohaapi'
import { defineRoutes } from '@/routes/definitions'

export const spaceMapRoutes = defineRoutes([
  {
    meta: {
      id: 'space-office',
      path: '/space/office',
      title: '办公区',
      description: '办公区楼层和工位地图',
      group: 'identity',
      workbenchId: 'space',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      permissionKey: 'identity.portal.view',
      scopeMode: 'passive',
      workspace: 'system',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./page')
      return { default: module.SpaceOfficePage }
    },
  },
  {
    meta: {
      id: 'space-machine-room',
      path: '/space/machine-room',
      title: '机房',
      description: '机房楼层和设备地图',
      group: 'identity',
      workbenchId: 'space',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      permissionKey: 'identity.portal.view',
      permissionKeysAll: ['space_map.machine_room.view'],
      scopeMode: 'passive',
      workspace: 'system',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./page')
      return { default: module.SpaceMachineRoomPage }
    },
  },
  {
    meta: {
      id: 'space-assistants',
      path: '/space/assistants',
      title: '个人助手',
      description: '个人助手访问记录与关系',
      group: 'identity',
      workbenchId: 'space',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      permissionKeysAll: ['identity.portal.view'],
      permissionKeysAny: ['observe.ai.chat', 'space_map.assistant_visits.view_all'],
      scopeMode: 'passive',
      workspace: 'system',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./assistant-preview/page')
      return { default: module.SpaceAssistantPreviewPage }
    },
  },
  {
    meta: {
      id: 'provider-portal-space-map',
      path: '/portal/space-map',
      title: '空间地图',
      description: '组织办公区与机房的空间地图',
      icon: 'IconDesktop',
      group: 'identity',
      workbenchId: 'home',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      parentId: 'provider-portal',
      menuId: 'home-workbench',
      permissionKey: 'identity.portal.view',
      scopeMode: 'passive',
      workspace: 'system',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./page')
      return { default: module.PortalSpaceMapPage }
    },
  },
] as const)

export const spaceNetworkPreviewRoutes = defineRoutes([
  {
    meta: {
      id: 'space-network',
      path: '/space/network',
      title: '公司网络',
      description: '公司网络拓扑预览',
      group: 'identity',
      workbenchId: 'space',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      permissionKey: 'identity.portal.view',
      scopeMode: 'passive',
      workspace: 'system',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./network-preview/page')
      return { default: module.SpaceNetworkPreviewPage }
    },
  },
] as const)

export const SPACE_OFFICE_PATH = spaceMapRoutes[0].meta.path
export const SPACE_MACHINE_ROOM_PATH = spaceMapRoutes[1].meta.path
export const SPACE_NETWORK_PATH = '/space/network'
export const SPACE_ASSISTANTS_PATH = spaceMapRoutes[2].meta.path

export function spaceFloorPath(kind: SpaceMapFloorKind) {
  return kind === 'machine_room' ? SPACE_MACHINE_ROOM_PATH : SPACE_OFFICE_PATH
}
