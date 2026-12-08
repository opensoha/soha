import { lazy, useMemo } from 'react'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { areWorkbenchModuleFeaturesEnabled, useModuleStatuses } from '@/features/modules'
import { readableQueryData } from '@/utils/query-feedback'
import { WorkbenchTabHub, type WorkbenchHubTab } from './workbench-tab-hub'

const EvaluationStudioPage = lazy(() =>
  import('../evaluation/page').then((module) => ({ default: module.EvaluationStudioPage })),
)
const EvaluationLifecyclePage = lazy(() =>
  import('../evaluation-lifecycle/page').then((module) => ({
    default: module.EvaluationLifecyclePage,
  })),
)

const LIFECYCLE_FEATURES = [
  'evaluation.candidate_executor',
  'evaluation.isolated_replay',
  'evaluation.release_gate',
  'evaluation.feedback_sampling',
]

export function EvaluationHubPage() {
  const permissionQuery = usePermissionSnapshot()
  const moduleStatusesQuery = useModuleStatuses()
  const snapshot = readableQueryData(permissionQuery)?.data
  const canView = hasPermission(snapshot, 'ai.evaluations.view')
  const lifecycleEnabled = areWorkbenchModuleFeaturesEnabled(
    moduleStatusesQuery.data,
    'ai',
    LIFECYCLE_FEATURES,
  )

  const tabs = useMemo<WorkbenchHubTab[]>(
    () => [
      {
        key: 'runs',
        label: '评测运行',
        visible: canView,
        render: () => <EvaluationStudioPage embedded view="runs" />,
      },
      {
        key: 'datasets',
        label: '数据集',
        visible: canView,
        render: () => <EvaluationStudioPage embedded view="datasets" />,
      },
      {
        key: 'replays',
        label: '隔离回放',
        visible: canView && lifecycleEnabled,
        allowDirectLink: canView,
        render: () => <EvaluationLifecyclePage embedded tab="replays" />,
      },
      {
        key: 'feedback',
        label: '反馈样本',
        visible: canView && lifecycleEnabled,
        allowDirectLink: canView,
        render: () => <EvaluationLifecyclePage embedded tab="feedback" />,
      },
      {
        key: 'gates',
        label: '发布门禁',
        visible: canView && lifecycleEnabled,
        allowDirectLink: canView,
        render: () => <EvaluationLifecyclePage embedded tab="gates" />,
      },
    ],
    [canView, lifecycleEnabled],
  )

  return (
    <WorkbenchTabHub
      ariaLabel="评测中心视图"
      tabs={tabs}
      tabAliases={{ studio: 'runs', lifecycle: 'replays' }}
    />
  )
}
