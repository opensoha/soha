import { defineRoutes } from '@/routes/definitions'

export const mobileAssetRoutes = defineRoutes([
  {
    meta: {
      id: 'mobile-asset-signoff',
      path: '/m/assets/signoff/:requestId',
      title: '电子签收',
      description: '移动端 SSO 资产交接手写签收',
      icon: 'clipboard-list',
      group: 'asset',
      workbenchId: 'home',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      permissionKey: 'identity.portal.view',
      scopeMode: 'hidden',
      workspace: 'system',
    },
    shell: 'focus',
    load: async () => {
      const m = await import('./signoff-page')
      return { default: m.MobileAssetSignoffPage }
    },
  },
  {
    meta: {
      id: 'mobile-asset-audit',
      path: '/m/assets/audit/:auditId',
      title: '自助盘点',
      description: '移动端员工自助盘点与核验',
      icon: 'inspect',
      group: 'asset',
      workbenchId: 'home',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      permissionKey: 'identity.portal.view',
      scopeMode: 'hidden',
      workspace: 'system',
    },
    shell: 'focus',
    load: async () => {
      const m = await import('./audit-page')
      return { default: m.MobileAssetAuditPage }
    },
  },
  {
    meta: {
      id: 'mobile-asset-scan',
      path: '/m/assets/scan/:code',
      title: '扫码查资产',
      description: '二维码/NFC 扫码查看资产卡片或报修',
      icon: 'boxes',
      group: 'asset',
      workbenchId: 'home',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      permissionKey: 'identity.portal.view',
      scopeMode: 'hidden',
      workspace: 'system',
    },
    shell: 'focus',
    load: async () => {
      const m = await import('./scan-page')
      return { default: m.MobileAssetScanPage }
    },
  },
] as const)
