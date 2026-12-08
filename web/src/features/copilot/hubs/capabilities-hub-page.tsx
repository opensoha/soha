import { lazy, useMemo } from 'react'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { readableQueryData } from '@/utils/query-feedback'
import { WorkbenchTabHub, type WorkbenchHubTab } from './workbench-tab-hub'

const AIMCPPage = lazy(() =>
  import('../observe/mcp/page').then((module) => ({ default: module.AIMCPPage })),
)
const AISkillsPage = lazy(() =>
  import('../observe/skills/page').then((module) => ({ default: module.AISkillsPage })),
)
const AIDataSourcesPage = lazy(() =>
  import('../observe/data-sources/page').then((module) => ({ default: module.AIDataSourcesPage })),
)

export function CapabilitiesHubPage() {
  const permissionQuery = usePermissionSnapshot()
  const snapshot = readableQueryData(permissionQuery)?.data
  const canViewMcp = hasPermission(snapshot, 'observe.ai.view')
  const canViewSkills =
    hasPermission(snapshot, 'ai.gateway.skills.view') || hasPermission(snapshot, 'settings.ai.view')
  const canViewDataSources =
    hasPermission(snapshot, 'ai.data-sources.view') || hasPermission(snapshot, 'settings.ai.view')

  const tabs = useMemo<WorkbenchHubTab[]>(
    () => [
      {
        key: 'mcp',
        label: 'MCP',
        visible: canViewMcp,
        render: () => <AIMCPPage />,
      },
      {
        key: 'skills',
        label: 'Skills',
        visible: canViewSkills,
        render: () => <AISkillsPage />,
      },
      {
        key: 'data-sources',
        label: '数据源',
        visible: canViewDataSources,
        render: () => <AIDataSourcesPage />,
      },
    ],
    [canViewDataSources, canViewMcp, canViewSkills],
  )

  return <WorkbenchTabHub ariaLabel="工具与能力视图" tabs={tabs} />
}
