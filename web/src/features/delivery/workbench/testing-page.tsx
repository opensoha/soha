import { AnimatedIcon } from '@/components/animated-icon'
import { Button, Empty, Space, Spin, Tabs, Typography } from 'antd'
import { Link, useSearchParams } from 'react-router-dom'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { sanitizeReturnTo } from '../testing/api'
import { QualityGatesTab } from '../testing/quality-gates-tab'
import { TestPlansTab } from '../testing/test-plans-tab'
import { TestRunsTab } from '../testing/test-runs-tab'

const { Title, Text } = Typography

type TestingView = 'plans' | 'runs' | 'gates'

function normalizeTestingView(raw: string | null): TestingView {
  if (raw === 'runs' || raw === 'gates' || raw === 'plans') {
    return raw
  }
  return 'plans'
}

export function DeliveryTestingPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const permissionQuery = usePermissionSnapshot()
  const snapshot = permissionQuery.data?.data

  const canView =
    hasPermission(snapshot, 'delivery.release-bundles.view') ||
    hasPermission(snapshot, 'delivery.execution-tasks.view') ||
    hasPermission(snapshot, 'delivery.workflows.view') ||
    hasPermission(snapshot, 'delivery.applications.view')
  const canManage = hasPermission(snapshot, 'delivery.workflows.trigger')

  const activeView = normalizeTestingView(searchParams.get('view'))
  const applicationId = searchParams.get('applicationId')?.trim() || undefined
  const applicationEnvironmentId =
    searchParams.get('applicationEnvironmentId')?.trim() || undefined
  const serviceId = searchParams.get('serviceId')?.trim() || undefined
  const releaseBundleId = searchParams.get('releaseBundleId')?.trim() || undefined
  const testRunId = searchParams.get('testRunId')?.trim() || undefined
  const returnTo = sanitizeReturnTo(searchParams.get('returnTo'))

  const updateView = (nextView: TestingView, patch?: Record<string, string | undefined>) => {
    const next = new URLSearchParams(searchParams)
    if (nextView === 'plans') {
      next.delete('view')
    } else {
      next.set('view', nextView)
    }
    if (patch) {
      for (const [k, v] of Object.entries(patch)) {
        if (v) next.set(k, v)
        else next.delete(k)
      }
    }
    setSearchParams(next, { replace: true })
  }

  if (permissionQuery.isLoading) {
    return (
      <div style={{ padding: 48, textAlign: 'center' }}>
        <Spin />
      </div>
    )
  }

  if (!canView) {
    return (
      <Empty
        image={Empty.PRESENTED_IMAGE_SIMPLE}
        description="当前账号暂无测试中心查看权限。"
      />
    )
  }

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <Space wrap style={{ width: '100%', justifyContent: 'space-between' }}>
        <Space align="center">
          {returnTo ? (
            <Link to={returnTo}>
              <Button icon={<AnimatedIcon name="arrow-left" />}>返回原服务</Button>
            </Link>
          ) : null}
          <Title level={4} style={{ margin: 0 }}>
            <AnimatedIcon name="flask-conical" style={{ marginRight: 8 }} />
            测试中心
          </Title>
        </Space>
        <Text type="secondary">
          区分「可晋级通过（已证实实测版本）」与「调试通过（仅排障）」，为生产发布提供结构化质量门禁证据
        </Text>
      </Space>

      <Tabs
        activeKey={activeView}
        className="soha-resource-tabs"
        destroyOnHidden
        onChange={(key) => updateView(normalizeTestingView(key))}
        items={[
          {
            key: 'plans',
            label: '测试计划',
            children: (
              <TestPlansTab
                applicationId={applicationId}
                serviceId={serviceId}
                canManage={canManage}
                onRunTriggered={(runId) => updateView('runs', { testRunId: runId })}
              />
            ),
          },
          {
            key: 'runs',
            label: '执行记录',
            children: (
              <TestRunsTab
                applicationId={applicationId}
                applicationEnvironmentId={applicationEnvironmentId}
                serviceId={serviceId}
                releaseBundleId={releaseBundleId}
                initialTestRunId={testRunId}
                canManage={canManage}
                onSelectRun={(runId) => updateView('runs', { testRunId: runId })}
              />
            ),
          },
          {
            key: 'gates',
            label: '质量门禁',
            children: (
              <QualityGatesTab
                applicationId={applicationId}
                applicationEnvironmentId={applicationEnvironmentId}
                releaseBundleId={releaseBundleId}
                onInspectRun={(runId) => updateView('runs', { testRunId: runId })}
                onTriggerPlan={(planId) => updateView('plans', { testPlanId: planId })}
              />
            ),
          },
        ]}
      />
    </Space>
  )
}
