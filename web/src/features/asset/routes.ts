import { defineRoutes } from '@/routes/definitions'

export const assetRoutes = defineRoutes([
  {
    meta: {
      id: 'asset-workbench',
      path: '/assets',
      title: 'Asset Management',
      description: '企业资产与 ITAM 工作台',
      icon: 'boxes',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      menuId: 'asset-workbench',
      permissionKey: 'workbench.asset.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    redirectTo: '/assets/overview',
  },
  {
    meta: {
      id: 'asset-overview',
      path: '/assets/overview',
      title: '资产总览',
      description: '资产统计、异常核对与待办总览',
      icon: 'gauge',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-overview',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./overview-page')
      return { default: m.AssetOverviewPage }
    },
  },
  {
    meta: {
      id: 'asset-items',
      path: '/assets/items',
      title: '资产台账',
      description: '固定资产、IT 终端、租借资产、耗材库存与自动发现池',
      icon: 'boxes',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-items',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./items-page')
      return { default: m.AssetItemsPage }
    },
  },
  {
    meta: {
      id: 'asset-requests',
      path: '/assets/requests',
      title: '领用与流转',
      description: '领用、以旧换新、借还、报修与离职回收',
      icon: 'clipboard-list',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-requests',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./requests-page')
      return { default: m.AssetRequestsPage }
    },
  },
  {
    meta: {
      id: 'asset-audits',
      path: '/assets/audits',
      title: '资产盘点',
      description: '四轨分流盘点与差异核销',
      icon: 'inspect',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-audits',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./audits-page')
      return { default: m.AssetAuditsPage }
    },
  },
  {
    meta: {
      id: 'asset-contracts',
      path: '/assets/contracts',
      title: '合同与租赁',
      description: '四合一合同台账与租赁浪费分析',
      icon: 'file-clock',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-contracts',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./contracts-page')
      return { default: m.AssetContractsPage }
    },
  },
  {
    meta: {
      id: 'asset-settings',
      path: '/assets/settings',
      title: '资产设置',
      description: '分类、位置、标签库、协同绑定与飞书模板校验',
      icon: 'settings',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-settings',
      permissionKeysAny: ['asset.assets.manage', 'asset.collaboration.manage'],
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./settings-page')
      return { default: m.AssetSettingsPage }
    },
  },
] as const)
