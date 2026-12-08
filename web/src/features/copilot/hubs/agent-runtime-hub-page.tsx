import { lazy, useMemo } from 'react'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { areWorkbenchModuleFeaturesEnabled, useModuleStatuses } from '@/features/modules'
import { AISettingsPage } from '@/features/settings'
import { readableQueryData } from '@/utils/query-feedback'
import { WorkbenchTabHub, type WorkbenchHubTab } from './workbench-tab-hub'

const AgentProvidersPage = lazy(() =>
  import('../agent-providers/page').then((module) => ({ default: module.AgentProvidersPage })),
)
const ProviderFleetPage = lazy(() =>
  import('../provider-fleet/page').then((module) => ({ default: module.ProviderFleetPage })),
)
const EnvironmentsPage = lazy(() =>
  import('../environments/page').then((module) => ({ default: module.EnvironmentsPage })),
)

const FLEET_FEATURES = ['agent.fleet_rollout', 'agent.conformance_suite']
const ENVIRONMENT_FEATURES = ['agent.environment_management']

export function AgentRuntimeHubPage() {
  const permissionQuery = usePermissionSnapshot()
  const moduleStatusesQuery = useModuleStatuses()
  const snapshot = readableQueryData(permissionQuery)?.data
  const canViewProviders = hasPermission(snapshot, 'ai.agent-providers.view')
  const canViewFleet = hasPermission(snapshot, 'ai.agent-fleet.view')
  const canViewEnvironments = hasPermission(snapshot, 'ai.environments.view')
  const canViewAISettings = hasPermission(snapshot, 'settings.ai.view')
  const canManageAISettings = hasPermission(snapshot, 'settings.ai.update')
  const fleetEnabled = areWorkbenchModuleFeaturesEnabled(
    moduleStatusesQuery.data,
    'ai',
    FLEET_FEATURES,
  )
  const environmentsEnabled = areWorkbenchModuleFeaturesEnabled(
    moduleStatusesQuery.data,
    'ai',
    ENVIRONMENT_FEATURES,
  )

  const tabs = useMemo<WorkbenchHubTab[]>(
    () => [
      {
        key: 'providers',
        label: 'Providers',
        visible: canViewProviders,
        render: () => <AgentProvidersPage />,
      },
      {
        key: 'fleet',
        label: '灰度发布',
        visible: canViewFleet && fleetEnabled,
        allowDirectLink: canViewFleet,
        render: () => <ProviderFleetPage embedded switcherStyle="scope" />,
      },
      {
        key: 'environments',
        label: '执行环境',
        visible: canViewEnvironments && environmentsEnabled,
        allowDirectLink: canViewEnvironments,
        render: () => <EnvironmentsPage embedded switcherStyle="scope" />,
      },
      {
        key: 'runtime-profiles',
        label: '运行配置',
        visible: canViewAISettings,
        render: () => <AISettingsPage section="runtime-profiles" embedded />,
      },
      {
        key: 'runtime-assets',
        label: '运行资产',
        visible: canViewAISettings,
        render: () => <AISettingsPage section="runtime-assets" embedded />,
      },
      {
        key: 'assistant-mesh',
        label: '助手互联',
        visible: canManageAISettings,
        render: () => <AISettingsPage section="assistant-mesh" embedded />,
      },
    ],
    [
      canManageAISettings,
      canViewAISettings,
      canViewEnvironments,
      canViewFleet,
      canViewProviders,
      environmentsEnabled,
      fleetEnabled,
    ],
  )

  return <WorkbenchTabHub ariaLabel="Agent 运行时视图" tabs={tabs} />
}
