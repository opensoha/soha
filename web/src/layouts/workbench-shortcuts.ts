import { canAccessRoute, getRouteMeta } from '@/routes/meta'
import type { PermissionSnapshot } from '@/types'

export interface WorkbenchShortcutSpec {
  id: string
  path: string
  labelZh: string
  labelEn: string
  commandLabelZh: string
  commandLabelEn: string
  iconKey: string
  sidebarIcon:
    | 'environment'
    | 'hdd'
    | 'cluster'
    | 'robot'
    | 'team'
    | 'code'
    | 'inbox'
    | 'safety'
    | 'laptop'
    | 'user'
    | 'sparkles'
  requireInboxAvailable?: boolean
}

export const SPACE_WORKBENCH_SHORTCUTS: readonly WorkbenchShortcutSpec[] = [
  {
    id: 'space-office',
    path: '/space/office',
    labelZh: '办公区',
    labelEn: 'Office',
    commandLabelZh: '空间工作台 / 办公区',
    commandLabelEn: 'Space / Office',
    iconKey: 'map',
    sidebarIcon: 'environment',
  },
  {
    id: 'space-machine-room',
    path: '/space/machine-room',
    labelZh: '机房',
    labelEn: 'Machine Room',
    commandLabelZh: '空间工作台 / 机房',
    commandLabelEn: 'Space / Machine Room',
    iconKey: 'server',
    sidebarIcon: 'hdd',
  },
  {
    id: 'space-network',
    path: '/space/network',
    labelZh: '公司网络',
    labelEn: 'Company Network',
    commandLabelZh: '空间工作台 / 公司网络',
    commandLabelEn: 'Space / Corporate Network',
    iconKey: 'network',
    sidebarIcon: 'cluster',
  },
  {
    id: 'space-assistants',
    path: '/space/assistants',
    labelZh: '个人助手',
    labelEn: 'Personal Assistants',
    commandLabelZh: '空间工作台 / 个人助手',
    commandLabelEn: 'Space / Assistants',
    iconKey: 'bot',
    sidebarIcon: 'robot',
  },
] as const

export const PORTAL_WORKBENCH_SHORTCUTS: readonly WorkbenchShortcutSpec[] = [
  {
    id: 'portal-colleague-works',
    path: '/portal/colleague-works',
    labelZh: '同事作品',
    labelEn: 'Colleague Works',
    commandLabelZh: '门户 / 同事作品',
    commandLabelEn: 'Portal / Colleague Works',
    iconKey: 'blocks',
    sidebarIcon: 'team',
  },
  {
    id: 'portal-my-apps',
    path: '/portal/my-apps',
    labelZh: '我的作品',
    labelEn: 'My Apps',
    commandLabelZh: '门户 / 我的作品',
    commandLabelEn: 'Portal / My Apps',
    iconKey: 'globe',
    sidebarIcon: 'code',
  },
] as const

export const GLOBAL_UTILITY_COMMAND_SHORTCUTS: readonly WorkbenchShortcutSpec[] = [
  {
    id: 'portal-inbox',
    path: '/portal/inbox',
    labelZh: '待办收件箱',
    labelEn: 'Inbox',
    commandLabelZh: '全局 / 待办收件箱',
    commandLabelEn: 'Global / Inbox',
    iconKey: 'mail',
    sidebarIcon: 'inbox',
    requireInboxAvailable: true,
  },
  {
    id: 'portal-profile',
    path: '/portal/profile',
    labelZh: '个人设置',
    labelEn: 'Personal Settings',
    commandLabelZh: '个人 / 个人设置',
    commandLabelEn: 'Personal / Settings',
    iconKey: 'user',
    sidebarIcon: 'user',
  },
  {
    id: 'portal-devices',
    path: '/portal/profile?tab=devices',
    labelZh: '我的设备',
    labelEn: 'My Devices',
    commandLabelZh: '个人 / 我的设备',
    commandLabelEn: 'Personal / My Devices',
    iconKey: 'desktop',
    sidebarIcon: 'laptop',
  },
  {
    id: 'about',
    path: '/about',
    labelZh: '关于',
    labelEn: 'About',
    commandLabelZh: '个人 / 关于',
    commandLabelEn: 'Personal / About',
    iconKey: 'info',
    sidebarIcon: 'sparkles',
  },
] as const

export const HEYA_WORKBENCH_SHORTCUT: WorkbenchShortcutSpec = {
  id: 'heya-home',
  path: '/heya',
  labelZh: 'Heya',
  labelEn: 'Heya',
  commandLabelZh: 'Heya 个人助手',
  commandLabelEn: 'Heya Assistant',
  iconKey: 'sparkles',
  sidebarIcon: 'sparkles',
}

export function canAccessShortcut(
  shortcut: WorkbenchShortcutSpec,
  snapshot?: PermissionSnapshot | null,
): boolean {
  const cleanPath = shortcut.path.split('?')[0]
  const route = getRouteMeta(cleanPath)
  return route.path === cleanPath && canAccessRoute(route, snapshot)
}

export function getAccessibleCommandShortcuts(snapshot?: PermissionSnapshot | null) {
  const all: WorkbenchShortcutSpec[] = [
    ...PORTAL_WORKBENCH_SHORTCUTS,
    ...GLOBAL_UTILITY_COMMAND_SHORTCUTS,
    ...SPACE_WORKBENCH_SHORTCUTS,
    HEYA_WORKBENCH_SHORTCUT,
  ]
  return all.filter((shortcut) => canAccessShortcut(shortcut, snapshot))
}
