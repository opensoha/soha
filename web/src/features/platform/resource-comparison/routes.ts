import { defineRoutes } from '@/routes/definitions'
import { comparisonViewPermissions } from './kinds'

export const resourceComparisonRoutes = defineRoutes([
  {
    meta: {
      id: 'resource-comparison',
      path: '/resource-comparison',
      title: '差异对比',
      description: '跨集群、跨命名空间语义对比 Kubernetes 资源配置',
      icon: 'IconCode',
      group: 'platform',
      workbenchId: 'platform',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'resource-comparison',
      permissionKeysAny: comparisonViewPermissions,
      scopeMode: 'hidden',
      workspace: 'resource',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./page')
      return { default: module.ResourceComparisonPage }
    },
  },
] as const)
