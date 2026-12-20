import { defineRoutes } from '@/routes/definitions'

export const deliveryRoutes = defineRoutes([
  {
    meta: {
      id: 'delivery-overview',
      path: '/delivery/overview',
      title: '总览',
      description: '应用、环境、发布与执行态势',
      icon: 'IconGauge',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-overview',
      permissionKeysAny: [
        'delivery.applications.view',
        'delivery.application-environments.view',
        'delivery.release-board.view',
        'delivery.release-bundles.view',
        'delivery.execution-tasks.view',
      ],
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./workbench/overview-page')
      return { default: module.DeliveryOverviewPage }
    },
  },
  {
    meta: {
      id: 'applications',
      path: '/applications',
      title: '应用中心',
      description: '应用入口视角',
      icon: 'IconAppCenter',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-applications',
      permissionKey: 'delivery.applications.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./applications/list-page')
      return { default: module.ApplicationsPage }
    },
  },
  {
    meta: {
      id: 'application-detail',
      path: '/applications/:applicationId',
      title: '应用详情',
      description: '应用运行详情',
      icon: 'IconAppCenter',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      parentId: 'applications',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    permissionExemptReason:
      'Application detail authorization is enforced by the parent resource and backend.',
    load: async () => {
      const module = await import('./applications/workspace-page')
      return { default: module.ApplicationWorkspacePage }
    },
  },
  {
    meta: {
      id: 'application-workload-detail',
      path: '/applications/:applicationId/application-environments/:applicationEnvironmentId/workloads/:workloadName',
      title: '服务详情',
      description: '应用服务运行详情',
      icon: 'IconAppCenter',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      parentId: 'application-detail',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    permissionExemptReason:
      'Workload detail authorization is enforced by the parent application resource and backend.',
    load: async () => {
      const module = await import('./runtime/workload-detail-page')
      return { default: module.ApplicationWorkloadDetailPage }
    },
  },
  {
    meta: {
      id: 'application-workflow-designer',
      path: '/applications/:applicationId/workflows/design',
      title: '工作流设计',
      description: '应用工作流 DAG 设计',
      icon: 'IconFlow',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      parentId: 'application-detail',
      permissionKey: 'delivery.application-environments.update',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./applications/workflow-designer-page')
      return { default: module.ApplicationWorkflowDesignerPage }
    },
  },
  {
    meta: {
      id: 'delivery-workflows',
      path: '/delivery/workflows',
      title: '工作流',
      description: '管理工作流、配置构建发布步骤与运行趋势',
      icon: 'IconSend',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-workflows',
      permissionKey: 'delivery.workflows.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./release-board/workflow-catalog')
      return { default: module.WorkflowCatalog }
    },
  },
  {
    meta: {
      id: 'delivery-batches',
      path: '/delivery/batches',
      title: '交付批次',
      description: '工作流执行与交付批次记录',
      icon: 'IconHistory',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-batches',
      permissionKey: 'delivery.workflows.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./release-board/page')
      return { default: module.ExecutionHistoryPage }
    },
  },
  {
    meta: {
      id: 'delivery-batch-detail',
      path: '/delivery/batches/:batchId',
      title: '交付详情',
      description: '目标阶段、计划、日志与产物',
      icon: 'IconHistory',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      parentId: 'delivery-batches',
      permissionKey: 'delivery.workflows.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => ({
      default: (await import('./batches/detail-page')).DeliveryBatchDetailPage,
    }),
  },
  {
    meta: {
      id: 'delivery-execution-tasks',
      path: '/delivery/execution-tasks',
      title: '执行队列',
      description: '底层执行任务、日志与重试',
      icon: 'IconFlow',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-execution-tasks',
      permissionKey: 'delivery.execution-tasks.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./execution-tasks/list-page')
      return { default: module.ExecutionTasksPage }
    },
  },
  {
    meta: {
      id: 'execution-tasks-detail',
      path: '/delivery/execution-tasks/:executionTaskId',
      title: '执行任务详情',
      description: '执行任务运行态详情',
      icon: 'IconFlow',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      parentId: 'delivery-execution-tasks',
      permissionKey: 'delivery.execution-tasks.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./execution-tasks/detail-page')
      return { default: module.ExecutionTaskDetailPage }
    },
  },
  {
    meta: {
      id: 'delivery-analysis',
      path: '/delivery/analysis',
      title: '问题分析',
      description: '失败任务、日志证据、影响范围和修复建议',
      icon: 'IconFlow',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-analysis',
      permissionKeysAny: [
        'delivery.execution-tasks.view',
        'delivery.release-board.view',
        'delivery.release-bundles.view',
      ],
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./workbench/analysis-page')
      return { default: module.DeliveryAnalysisPage }
    },
  },
  {
    meta: {
      id: 'delivery-test-plans',
      path: '/delivery/test-plans',
      title: '测试计划',
      description: '测试套件与触发计划管理',
      icon: 'IconShield',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-test-plans',
      permissionKeysAny: [
        'delivery.release-bundles.view',
        'delivery.execution-tasks.view',
        'delivery.workflows.view',
        'delivery.applications.view',
      ],
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./testing/plans-page')
      return { default: module.DeliveryTestPlansPage }
    },
  },
  {
    meta: {
      id: 'delivery-test-runs',
      path: '/delivery/test-runs',
      title: '测试记录',
      description: '测试执行记录与证据明细',
      icon: 'IconShield',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-test-runs',
      permissionKeysAny: [
        'delivery.release-bundles.view',
        'delivery.execution-tasks.view',
        'delivery.workflows.view',
        'delivery.applications.view',
      ],
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./testing/runs-page')
      return { default: module.DeliveryTestRunsPage }
    },
  },
  {
    meta: {
      id: 'delivery-quality-gates',
      path: '/delivery/quality-gates',
      title: '质量门禁',
      description: '晋级判断与门禁证据评估',
      icon: 'IconShield',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-quality-gates',
      permissionKeysAny: [
        'delivery.release-bundles.view',
        'delivery.execution-tasks.view',
        'delivery.workflows.view',
        'delivery.applications.view',
      ],
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./testing/gates-page')
      return { default: module.DeliveryQualityGatesPage }
    },
  },
  {
    meta: {
      id: 'delivery-release-bundles',
      path: '/delivery/release-bundles',
      title: '版本包',
      description: '不可变版本包与签名元数据',
      icon: 'IconInbox',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-release-bundles',
      permissionKey: 'delivery.release-bundles.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./release-bundles/list-page')
      return { default: module.ReleaseBundlesPage }
    },
  },
  {
    meta: {
      id: 'release-bundles-detail',
      path: '/delivery/release-bundles/:releaseBundleId',
      title: '版本包详情',
      description: '版本包运行态详情',
      icon: 'IconInbox',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: false,
      navVisible: false,
      parentId: 'delivery-release-bundles',
      permissionKey: 'delivery.release-bundles.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./release-bundles/detail-page')
      return { default: module.ReleaseBundleDetailPage }
    },
  },
  {
    meta: {
      id: 'delivery-artifacts',
      path: '/delivery/artifacts',
      title: '制品清单',
      description: '制品反查、SHA-256 校验与受权下载',
      icon: 'IconInbox',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-artifacts',
      permissionKey: 'delivery.release-bundles.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./release-bundles/artifacts-page')
      return { default: module.DeliveryArtifactsPage }
    },
  },
  {
    meta: {
      id: 'delivery-channels',
      path: '/delivery/channels',
      title: '渠道分发',
      description: '多渠道发布与生效状态追踪',
      icon: 'IconSend',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-channels',
      permissionKey: 'delivery.release-bundles.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./release-bundles/channels-page')
      return { default: module.DeliveryChannelsPage }
    },
  },
  {
    meta: {
      id: 'delivery-blueprints',
      path: '/delivery/blueprints',
      title: '应用蓝图',
      description: '应用接入模板、规范渲染与平台编排入口',
      icon: 'IconCode',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-blueprints',
      permissionKey: 'delivery.applications.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./blueprints/page')
      return { default: module.DeliveryBlueprintsPage }
    },
  },
  {
    meta: {
      id: 'delivery-deployment-templates',
      path: '/delivery/deployment-templates',
      title: '部署模板',
      description: '平台部署模板',
      icon: 'IconCode',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-deployment-templates',
      permissionKey: 'delivery.deployment-templates.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./deployment-templates/page')
      return { default: module.DeploymentTemplatesPage }
    },
  },
  {
    meta: {
      id: 'delivery-build-templates',
      path: '/delivery/build-templates',
      title: '构建模板',
      description: '平台构建模板',
      icon: 'IconCode',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-build-templates',
      permissionKey: 'delivery.build-templates.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./build-templates/page')
      return { default: module.BuildTemplatesPage }
    },
  },
  {
    meta: {
      id: 'delivery-workflow-templates',
      path: '/delivery/workflow-templates',
      title: '流程模板',
      description: '交付发布流程模板',
      icon: 'IconFlow',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-workflow-templates',
      permissionKey: 'delivery.workflow-templates.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./workflow-templates/page')
      return { default: module.WorkflowTemplatesPage }
    },
  },
  {
    meta: {
      id: 'delivery-environments',
      path: '/delivery/environments',
      title: '环境目录',
      description: '可复用交付环境与应用使用关系',
      icon: 'IconCluster',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-environments',
      permissionKey: 'delivery.application-environments.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./environments/catalog-page')
      return { default: module.EnvironmentCatalogPage }
    },
  },
  {
    meta: {
      id: 'delivery-registries',
      path: '/delivery/registries',
      title: '镜像仓库',
      description: '镜像仓库连接',
      icon: 'IconInbox',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-registries',
      permissionKey: 'delivery.registries.view',
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./registries/page')
      return { default: module.RegistriesPage }
    },
  },
  {
    meta: {
      id: 'delivery-runners',
      path: '/delivery/runners',
      title: '运行器池',
      description: '可信运行器身份与 SecretLease 授权',
      icon: 'IconCluster',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-runners',
      permissionKeysAny: ['delivery.execution-tasks.view', 'settings.system-integrations.view'],
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./runners/page')
      return { default: module.DeliveryRunnersPage }
    },
  },
  {
    meta: {
      id: 'delivery-signing-keys',
      path: '/delivery/signing-keys',
      title: '验签密钥',
      description: 'Ed25519 验签公钥管理',
      icon: 'IconShield',
      group: 'delivery',
      workbenchId: 'delivery',
      requiresAuth: true,
      tabbar: true,
      navVisible: true,
      menuId: 'delivery-signing-keys',
      permissionKeysAny: [
        'delivery.release-bundles.view',
        'delivery.execution-tasks.view',
        'settings.system-integrations.view',
      ],
      scopeMode: 'passive',
      workspace: 'application',
    },
    shell: 'app',
    load: async () => {
      const module = await import('./signing-keys/page')
      return { default: module.DeliverySigningKeysPage }
    },
  },
] as const)
