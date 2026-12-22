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
      id: 'asset-fixed',
      path: '/assets/fixed',
      title: '固定资产',
      description: '企业固定资产实物台账',
      icon: 'boxes',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-fixed',
      section: 'asset-ledger',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./fixed-assets-page')
      return { default: m.FixedAssetsPage }
    },
  },
  {
    meta: {
      id: 'asset-it',
      path: '/assets/it',
      title: 'IT 终端',
      description: '序列号追踪的 IT 终端与设备台账',
      icon: 'desktop',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-it',
      section: 'asset-ledger',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./it-assets-page')
      return { default: m.ItAssetsPage }
    },
  },
  {
    meta: {
      id: 'asset-leased',
      path: '/assets/leased',
      title: '租赁资产',
      description: '租入设备台账与在用状态',
      icon: 'file-clock',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-leased',
      section: 'asset-ledger',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./leased-assets-page')
      return { default: m.LeasedAssetsPage }
    },
  },
  {
    meta: {
      id: 'asset-consumables',
      path: '/assets/consumables',
      title: '耗材库存',
      description: '耗材与配件数量库存与出入库流水',
      icon: 'blocks',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-consumables',
      section: 'asset-ledger',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./consumables-page')
      return { default: m.AssetConsumablesPage }
    },
  },
  {
    meta: {
      id: 'asset-discovery',
      path: '/assets/discovery',
      title: '终端发现池',
      description: 'Soha Connect 在网终端自动发现与对账异常',
      icon: 'radio-tower',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-discovery',
      section: 'asset-ledger',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./discovery-page')
      return { default: m.AssetDiscoveryPage }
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
      section: 'asset-operations',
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
      section: 'asset-operations',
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
      title: '合同台账',
      description: '采购、租赁、维保与软件订阅四合一合同台账',
      icon: 'file-clock',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-contracts',
      section: 'asset-contracts',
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
      id: 'asset-lease-waste',
      path: '/assets/lease-waste',
      title: '闲置租赁分析',
      description: '长期离线租入设备与月度/年化租金浪费分析',
      icon: 'activity',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-lease-waste',
      section: 'asset-contracts',
      permissionKey: 'asset.assets.view',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./lease-waste-page')
      return { default: m.AssetLeaseWastePage }
    },
  },
  {
    meta: {
      id: 'asset-master-data',
      path: '/assets/master-data',
      title: '分类与位置',
      description: '资产分类与空间位置、房间码管理',
      icon: 'panels-top-left',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-master-data',
      section: 'asset-settings',
      permissionKey: 'asset.assets.manage',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./master-data-page')
      return { default: m.AssetMasterDataPage }
    },
  },
  {
    meta: {
      id: 'asset-labels',
      path: '/assets/labels',
      title: '标签与预编码库',
      description: '二维码、条形码与预编码 UHF RFID 标签库管理',
      icon: 'key',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-labels',
      section: 'asset-settings',
      permissionKey: 'asset.assets.manage',
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const m = await import('./labels-page')
      return { default: m.AssetLabelsPage }
    },
  },
  {
    meta: {
      id: 'asset-settings',
      path: '/assets/settings',
      title: '协同与审批',
      description: '飞书协同绑定、标准审批模板与路由规则',
      icon: 'settings',
      group: 'asset',
      workbenchId: 'asset',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      parentId: 'asset-workbench',
      menuId: 'asset-settings',
      section: 'asset-settings',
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
