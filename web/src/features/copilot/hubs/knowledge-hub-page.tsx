import { lazy, useMemo } from 'react'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { areWorkbenchModuleFeaturesEnabled, useModuleStatuses } from '@/features/modules'
import { readableQueryData } from '@/utils/query-feedback'
import { WorkbenchTabHub, type WorkbenchHubTab } from './workbench-tab-hub'

const KnowledgeCenterPage = lazy(() =>
  import('../knowledge/page').then((module) => ({ default: module.KnowledgeCenterPage })),
)
const KnowledgeProductionPage = lazy(() =>
  import('../knowledge-production/page').then((module) => ({
    default: module.KnowledgeProductionPage,
  })),
)

const PIPELINE_FEATURES = ['knowledge.external_connectors', 'knowledge.async_ingestion']

export function KnowledgeHubPage() {
  const permissionQuery = usePermissionSnapshot()
  const moduleStatusesQuery = useModuleStatuses()
  const snapshot = readableQueryData(permissionQuery)?.data
  const canViewBases = hasPermission(snapshot, 'ai.knowledge.view')
  const canViewPipelines =
    hasPermission(snapshot, 'ai.knowledge.connectors.view') ||
    hasPermission(snapshot, 'ai.knowledge.ingestion.operate')
  const pipelinesEnabled = areWorkbenchModuleFeaturesEnabled(
    moduleStatusesQuery.data,
    'ai',
    PIPELINE_FEATURES,
  )

  const tabs = useMemo<WorkbenchHubTab[]>(
    () => [
      {
        key: 'bases',
        label: '知识库',
        visible: canViewBases,
        allowDirectLink: canViewBases,
        render: () => <KnowledgeCenterPage />,
      },
      {
        key: 'connectors',
        label: '连接器',
        visible: canViewPipelines && pipelinesEnabled,
        allowDirectLink: canViewPipelines,
        render: () => <KnowledgeProductionPage embedded tab="connectors" />,
      },
      {
        key: 'pipeline',
        label: '同步流水线',
        visible: canViewPipelines && pipelinesEnabled,
        allowDirectLink: canViewPipelines,
        render: () => <KnowledgeProductionPage embedded tab="pipeline" />,
      },
    ],
    [canViewBases, canViewPipelines, pipelinesEnabled],
  )

  return (
    <WorkbenchTabHub ariaLabel="知识库视图" tabs={tabs} tabAliases={{ pipelines: 'connectors' }} />
  )
}
