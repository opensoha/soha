import { Button, Empty, Space, Spin } from 'antd'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { sanitizeReturnTo } from './api'
import { TestPlansTab } from './test-plans-tab'

export function DeliveryTestPlansPage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data

  const canView =
    hasPermission(snapshot, 'delivery.release-bundles.view') ||
    hasPermission(snapshot, 'delivery.execution-tasks.view') ||
    hasPermission(snapshot, 'delivery.workflows.view') ||
    hasPermission(snapshot, 'delivery.applications.view')
  const canManage = hasPermission(snapshot, 'delivery.workflows.trigger')

  const applicationId = searchParams.get('applicationId')?.trim() || undefined
  const serviceId = searchParams.get('serviceId')?.trim() || undefined
  const returnTo = sanitizeReturnTo(searchParams.get('returnTo'))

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
          description="当前账号暂无测试计划查看权限。"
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
        <TestPlansTab
          applicationId={applicationId}
          serviceId={serviceId}
          canManage={canManage}
          onRunTriggered={(runId) => {
            const next = new URLSearchParams(searchParams)
            next.delete('view')
            next.set('testRunId', runId)
            navigate(`/delivery/test-runs?${next.toString()}`)
          }}
        />
      </Space>
    </div>
  )
}
