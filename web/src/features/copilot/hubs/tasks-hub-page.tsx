import { Suspense, lazy, useMemo } from 'react'
import { Spin } from 'antd'
import { useSearchParams } from 'react-router-dom'
import { ManagementQueryScope } from '@/components/management-list'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { readableQueryData } from '@/utils/query-feedback'
import '../copilot-pages.css'

const CapabilityTasksPage = lazy(() =>
  import('../capability-tasks/page').then((module) => ({ default: module.CapabilityTasksPage })),
)
const AgentRunsPage = lazy(() =>
  import('../agent-runs/page').then((module) => ({ default: module.AgentRunsPage })),
)

type TasksViewKey = 'tasks' | 'runs'

export function TasksHubPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const permissionQuery = usePermissionSnapshot()
  const snapshot = readableQueryData(permissionQuery)?.data
  const canViewTasks = hasPermission(snapshot, 'ai.gateway.invoke')
  const canViewRuns = hasPermission(snapshot, 'observe.ai.view')
  const requestedTab = searchParams.get('tab')?.trim()

  const activeView: TasksViewKey = useMemo(() => {
    if (requestedTab === 'runs' && canViewRuns) return 'runs'
    if (requestedTab === 'tasks' && canViewTasks) return 'tasks'
    if (canViewTasks) return 'tasks'
    return 'runs'
  }, [canViewRuns, canViewTasks, requestedTab])

  const handleViewChange = (nextView: TasksViewKey) => {
    const next = new URLSearchParams(searchParams)
    if (nextView === 'tasks') {
      next.delete('tab')
    } else {
      next.set('tab', nextView)
    }
    setSearchParams(next, { replace: true })
  }

  const scopeControl =
    canViewTasks && canViewRuns ? (
      <ManagementQueryScope
        label="视图"
        value={activeView}
        onChange={(value) => handleViewChange(String(value) as TasksViewKey)}
        options={[
          { value: 'tasks', label: '目标任务' },
          { value: 'runs', label: 'Agent 运行记录' },
        ]}
      />
    ) : undefined

  const fallbackNode = (
    <div className="soha-section-center">
      <Spin />
    </div>
  )

  return (
    <div className="soha-workbench-hub">
      <div className="soha-workbench-hub__body">
        <Suspense fallback={fallbackNode}>
          {activeView === 'runs' ? (
            <AgentRunsPage scopeControl={scopeControl} />
          ) : (
            <CapabilityTasksPage scopeControl={scopeControl} />
          )}
        </Suspense>
      </div>
    </div>
  )
}
