import { Button, Empty, Space, Spin } from 'antd'
import { Link, useSearchParams } from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { sanitizeReturnTo } from './api'
import { TestRunsTab } from './test-runs-tab'

export function DeliveryTestRunsPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data

  const canView =
    hasPermission(snapshot, 'delivery.release-bundles.view') ||
    hasPermission(snapshot, 'delivery.execution-tasks.view') ||
    hasPermission(snapshot, 'delivery.workflows.view') ||
    hasPermission(snapshot, 'delivery.applications.view')
  const canManage = hasPermission(snapshot, 'delivery.workflows.trigger')

  const applicationId = searchParams.get('applicationId')?.trim() || undefined
  const applicationEnvironmentId =
    searchParams.get('applicationEnvironmentId')?.trim() || undefined
  const serviceId = searchParams.get('serviceId')?.trim() || undefined
  const releaseBundleId = searchParams.get('releaseBundleId')?.trim() || undefined
  const testRunId = searchParams.get('testRunId')?.trim() || undefined
  const returnTo = sanitizeReturnTo(searchParams.get('returnTo'))

  const updateSelectedRun = (runId?: string) => {
    const next = new URLSearchParams(searchParams)
    if (runId) next.set('testRunId', runId)
    else next.delete('testRunId')
    setSearchParams(next, { replace: true })
  }

  if (permissionQuery.isLoading) {
    return (
      <div className="soha-page" style={{ padding: 48, textAlign: 'center' }}>
        <Spin />
      </div>
    )
  }

  if (!canView) {
    return (
      <div className="soha-page">
        <Empty
          image={Empty.PRESENTED_IMAGE_SIMPLE}
          description="当前账号暂无测试记录查看权限。"
        />
      </div>
    )
  }

  return (
    <div className="soha-page">
      <Space orientation="vertical" size={12} style={{ width: '100%' }}>
        {returnTo ? (
          <div>
            <Link to={returnTo}>
              <Button icon={<AnimatedIcon name="arrow-left" />}>返回原服务</Button>
            </Link>
          </div>
        ) : null}
        <TestRunsTab
          applicationId={applicationId}
          applicationEnvironmentId={applicationEnvironmentId}
          serviceId={serviceId}
          releaseBundleId={releaseBundleId}
          initialTestRunId={testRunId}
          canManage={canManage}
          onSelectRun={updateSelectedRun}
        />
      </Space>
    </div>
  )
}
