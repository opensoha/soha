import { lazy, useMemo } from 'react'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { areWorkbenchModuleFeaturesEnabled, useModuleStatuses } from '@/features/modules'
import { readableQueryData } from '@/utils/query-feedback'
import { WorkbenchTabHub, type WorkbenchHubTab } from './workbench-tab-hub'

const ContextInspectorPage = lazy(() =>
  import('../context/page').then((module) => ({ default: module.ContextInspectorPage })),
)
const MemoryPoliciesPage = lazy(() =>
  import('../memory/page').then((module) => ({ default: module.MemoryPoliciesPage })),
)

const MEMORY_FEATURES = ['memory.long_term']

export function SessionContextHubPage() {
  const permissionQuery = usePermissionSnapshot()
  const moduleStatusesQuery = useModuleStatuses()
  const snapshot = readableQueryData(permissionQuery)?.data
  const canViewAssembly = hasPermission(snapshot, 'observe.ai.view')
  const canViewContext = hasPermission(snapshot, 'ai.context.inspect')
  const canViewMemory = hasPermission(snapshot, 'ai.memory.view')
  const memoryEnabled = areWorkbenchModuleFeaturesEnabled(
    moduleStatusesQuery.data,
    'ai',
    MEMORY_FEATURES,
  )

  const tabs = useMemo<WorkbenchHubTab[]>(
    () => [
      {
        key: 'context',
        label: '上下文检查',
        visible: canViewContext || canViewAssembly,
        render: () => (
          <ContextInspectorPage
            showSessionSnapshot={canViewAssembly}
            showEnvelopeInspector={canViewContext}
          />
        ),
      },
      {
        key: 'memory',
        label: '记忆策略',
        visible: canViewMemory && memoryEnabled,
        allowDirectLink: canViewMemory,
        render: () => <MemoryPoliciesPage embedded tab="policies" />,
      },
      {
        key: 'memory-records',
        label: '记忆记录',
        visible: canViewMemory && memoryEnabled,
        allowDirectLink: canViewMemory,
        render: () => <MemoryPoliciesPage embedded tab="records" />,
      },
    ],
    [canViewAssembly, canViewContext, canViewMemory, memoryEnabled],
  )

  return (
    <WorkbenchTabHub
      ariaLabel="上下文与记忆视图"
      tabs={tabs}
      tabAliases={{
        assembly: 'context',
        'memory-policies': 'memory',
        policies: 'memory',
        records: 'memory-records',
      }}
    />
  )
}
