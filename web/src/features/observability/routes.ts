import { defineRoutes } from '@/routes/definitions'
import { observabilityAlertRoutes } from './alerts/routes'
import { observabilityDashboardRoutes } from './dashboards/routes'
import { observabilityEventRoutes } from './events/routes'
import { observabilityHealingRoutes } from './healing/routes'
import { observabilityIntegrationRoutes } from './integrations/routes'
import { observabilityLogRoutes } from './logs/routes'
import { observabilityNotificationRoutes } from './notifications/routes'
import { observabilityOncallRoutes } from './oncall/routes'
import { observabilityOverviewRoutes } from './overview/routes'
import { observabilityProviderRoutes } from './providers/routes'
import { observabilityRuleRoutes } from './rules/routes'
import { observabilitySignalRoutes } from './signals/routes'

export const observabilityParentRoutes = defineRoutes([
  {
    meta: {
      id: 'monitoring-workbench',
      path: '/monitoring-workbench',
      title: '可观测性工作台',
      description: 'Logs、Metrics、Traces、Profiles 与告警响应',
      icon: 'IconAlertTriangle',
      group: 'observe',
      workbenchId: 'monitoring',
      requiresAuth: true,
      tabbar: false,
      navVisible: true,
      menuId: 'monitoring-workbench',
      permissionKeysAny: [
        'observe.monitoring.view',
        'observe.alert-integrations.view',
        'observe.alert-rules.view',
        'observe.alerts.view',
        'observe.notifications.view',
        'observe.oncall.view',
        'observe.healing.view',
        'observe.events.view',
        'observe.log-data-sources.view',
      ],
      scopeMode: 'passive',
      workspace: 'resource',
    },
    shell: 'app',
    redirectTo: '/monitoring-workbench/overview',
  },
] as const)

export const observabilityRouteManifests = [
  observabilityParentRoutes,
  observabilityOverviewRoutes,
  observabilityDashboardRoutes,
  observabilitySignalRoutes,
  observabilityLogRoutes,
  observabilityProviderRoutes,
  observabilityIntegrationRoutes,
  observabilityRuleRoutes,
  observabilityAlertRoutes,
  observabilityNotificationRoutes,
  observabilityHealingRoutes,
  observabilityOncallRoutes,
  observabilityEventRoutes,
] as const
