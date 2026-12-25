import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery } from '@tanstack/react-query'
import { Button, Card, Space, Tag, Typography } from 'antd'
import { Link } from 'react-router-dom'
import { StatusTag } from '@/components/status-tag'
import { deliveryQueries } from '../queries'
import { effectiveEnvironmentFloor } from '../environments/floor-policy'
import type {
  ApplicationEnvironment,
  ApplicationRuntimeWorkload,
  DeliveryEnvironment,
} from '../types'
import {
  buildReturnToPath,
  deliveryTestQueries,
  formatInvalidationReason,
} from '../testing/api'
import { TestRunVerdictTag } from '../testing/test-runs-tab'

const { Text } = Typography

export function ServiceReadinessBar({
  applicationId,
  applicationEnvironmentId,
  environmentName,
  environmentCatalog,
  binding,
  serviceId,
  serviceName,
  serviceTab = 'pods',
  selectedBundleId,
  slotLabel,
  workloads,
  canViewTesting,
  canRelease,
  onTriggerRelease,
  onOpenTestsTab,
}: {
  applicationId: string
  applicationEnvironmentId?: string
  environmentName?: string
  environmentCatalog?: Pick<DeliveryEnvironment, 'floorPolicy' | 'isProduction' | 'requiresApproval'>
  binding?: Pick<ApplicationEnvironment, 'releasePolicy'>
  serviceId?: string
  serviceName?: string
  serviceTab?: string
  selectedBundleId?: string
  slotLabel: string
  workloads: ApplicationRuntimeWorkload[]
  canViewTesting: boolean
  canRelease: boolean
  onTriggerRelease?: () => void
  onOpenTestsTab?: () => void
}) {
  const bundlesQuery = useQuery(
    deliveryQueries.releaseBundles.list({
      enabled: canViewTesting && Boolean(applicationId),
      applicationId,
      limit: 10,
    }),
  )
  const bundles = bundlesQuery.data ?? []
  const latestBundle =
    (selectedBundleId ? bundles.find((item) => item.id === selectedBundleId) : undefined) ??
    bundles.find(
      (item) =>
        Boolean(item.artifactDigest?.trim()) &&
        ['ready', 'completed', 'succeeded', 'passed'].includes((item.status ?? '').toLowerCase()),
    ) ??
    bundles[0]
  const governanceQuery = useQuery(
    deliveryTestQueries.governance(
      {
        applicationId,
        applicationEnvironmentId,
        releaseBundleId: latestBundle?.id,
        limit: 10,
      },
      canViewTesting && Boolean(applicationId && applicationEnvironmentId),
    ),
  )

  const governanceEntry = (governanceQuery.data ?? [])[0]
  const floor = effectiveEnvironmentFloor({
    floorPolicy: environmentCatalog?.floorPolicy,
    bindingPolicy: binding?.releasePolicy,
    isProduction: environmentCatalog?.isProduction,
    requiresApproval: environmentCatalog?.requiresApproval,
  })
  const hasMixedObserved = workloads.some((item) => item.observedVersionStatus === 'mixed')
  const observedDigests = [
    ...new Set(
      workloads
        .map((item) => item.observedDigest?.trim())
        .filter((value): value is string => Boolean(value)),
    ),
  ]
  const fallbackHints = [
    ...new Set(
      workloads
        .map((item) => {
          const metaImage = item.latestRelease?.metadata?.image
          return (
            (typeof metaImage === 'string' && metaImage.trim() ? metaImage.trim() : undefined) ||
            item.latestBundle?.artifactRef ||
            item.latestBundle?.version
          )
        })
        .filter((value): value is string => Boolean(value)),
    ),
  ]
  const activeVersionLabel = hasMixedObserved
    ? '多版本混跑（未收敛）'
    : observedDigests.length
      ? observedDigests.join(', ')
      : fallbackHints.length
        ? `${fallbackHints.join(', ')}（历史线索，未获实时摘要）`
        : '未观测到实测运行版本'
  const candidateLabel = latestBundle
    ? `${latestBundle.version || latestBundle.id}${latestBundle.artifactDigest ? ` (${latestBundle.artifactDigest.slice(0, 18)})` : ''}`
    : '暂无候选版本包'

  const returnTo = buildReturnToPath({
    applicationId,
    applicationEnvironmentId,
    serviceId,
    serviceTab,
    releaseBundleId: latestBundle?.id,
  })
  const testingTargetPath = governanceEntry?.requiredPlans.some(
    (plan) => !(plan.status === 'passed' && plan.verdictScope === 'promotion_eligible'),
  )
    ? '/delivery/quality-gates'
    : '/delivery/test-runs'
  const testingQuery = new URLSearchParams({
    applicationId,
    ...(applicationEnvironmentId ? { applicationEnvironmentId } : {}),
    ...(serviceId ? { serviceId } : {}),
    ...(latestBundle?.id ? { releaseBundleId: latestBundle.id } : {}),
    returnTo,
  })
  const firstFailedOrDiagnosticRunId = governanceEntry?.requiredPlans.find(
    (plan) => plan.latestRunId && !(plan.status === 'passed' && plan.verdictScope === 'promotion_eligible'),
  )?.latestRunId

  const missingPlans =
    governanceEntry?.requiredPlans.filter(
      (plan) => !(plan.status === 'passed' && plan.verdictScope === 'promotion_eligible'),
    ) ?? []

  return (
    <Card
      size="small"
      aria-label="单路径发布就绪摘要"
      style={{ marginBottom: 12 }}
      title={
        <Space wrap size={8}>
          <Text strong>发布就绪摘要</Text>
          {serviceName ? <Tag>{serviceName}</Tag> : null}
          {environmentName ? <Tag color="blue">{environmentName}</Tag> : null}
          <Tag>{slotLabel}</Tag>
          {floor.active ? (
            <Tag color="warning" icon={<AnimatedIcon name="lock" />}>
              安全下限：{floor.gates.join(' / ')}
            </Tag>
          ) : null}
        </Space>
      }
      extra={
        <Space wrap size={8}>
          {firstFailedOrDiagnosticRunId ? (
            <Link
              to={`/delivery/test-runs?${new URLSearchParams({
                applicationId,
                ...(applicationEnvironmentId ? { applicationEnvironmentId } : {}),
                ...(serviceId ? { serviceId } : {}),
                ...(latestBundle?.id ? { releaseBundleId: latestBundle.id } : {}),
                testRunId: firstFailedOrDiagnosticRunId,
                returnTo,
              }).toString()}`}
            >
              <Button size="small" icon={<AnimatedIcon name="alert-triangle" />}>
                查看异常测试
              </Button>
            </Link>
          ) : null}
          {onOpenTestsTab ? (
            <Button size="small" icon={<AnimatedIcon name="flask-conical" />} onClick={onOpenTestsTab}>
              服务测试
            </Button>
          ) : null}
          <Link to={`${testingTargetPath}?${testingQuery.toString()}`}>
            <Button size="small">{testingTargetPath === '/delivery/quality-gates' ? '质量门禁' : '测试记录'}</Button>
          </Link>
          {canRelease && onTriggerRelease ? (
            <Button
              size="small"
              type="primary"
              icon={<AnimatedIcon name="play-circle" />}
              onClick={onTriggerRelease}
            >
              发起发布
            </Button>
          ) : null}
        </Space>
      }
    >
      <Space wrap size={[24, 8]} style={{ width: '100%' }}>
        <div>
          <Text type="secondary">当前生效版本：</Text>
          <Text code>{activeVersionLabel}</Text>
        </div>
        <div>
          <Text type="secondary">候选版本：</Text>
          <Text strong>{candidateLabel}</Text>
        </div>
        <div>
          <Text type="secondary">门禁证据：</Text>
          {governanceEntry ? (
            <Space wrap size={4}>
              {governanceEntry.decision === 'allowed' &&
              !governanceEntry.requiresApproval &&
              !governanceEntry.requirePreflight &&
              governanceEntry.signatureStatus !== 'unavailable' ? (
                <Tag color="success" icon={<AnimatedIcon name="check-circle" />}>
                  满足晋级门禁
                </Tag>
              ) : governanceEntry.decision === 'allowed' ? (
                <Tag color="processing">
                  测试证据就绪（执行仍需
                  {[
                    governanceEntry.requirePreflight ? '预检' : '',
                    governanceEntry.requiresApproval ? '人工审批' : '',
                  ]
                    .filter(Boolean)
                    .join(' + ')}
                  ）
                </Tag>
              ) : (
                <StatusTag value="failed" label="门禁未通过" />
              )}
              {governanceEntry.signatureStatus === 'unavailable' ? (
                <Tag color="error">签名验签暂不可用（阻断）</Tag>
              ) : null}
              {missingPlans.map((plan) => (
                <Tag key={plan.testPlanId} color={plan.verdictScope === 'diagnostic_only' ? 'warning' : 'error'}>
                  {plan.testPlanName || plan.testPlanId}：
                  {plan.verdictScope === 'diagnostic_only'
                    ? formatInvalidationReason(plan.invalidationReason) || '仅排障'
                    : '未通过'}
                </Tag>
              ))}
              {!missingPlans.length && governanceEntry.decision !== 'allowed' && governanceEntry.reasons?.length ? (
                <Tag color="error">{governanceEntry.reasons[0]}</Tag>
              ) : null}
            </Space>
          ) : floor.active ? (
            <Text type="secondary">待核对候选版本门禁证据</Text>
          ) : (
            <Tag color="success">无强制审批/测试下限，可直接推进</Tag>
          )}
        </div>
      </Space>
    </Card>
  )
}

export function ServiceTestsPanel({
  applicationId,
  applicationEnvironmentId,
  serviceId,
}: {
  applicationId: string
  applicationEnvironmentId?: string
  serviceId?: string
}) {
  const plansQuery = useQuery(
    deliveryTestQueries.plans({ applicationId, serviceId, limit: 20 }, Boolean(applicationId)),
  )
  const runsQuery = useQuery(
    deliveryTestQueries.runs(
      { applicationId, applicationEnvironmentId, serviceId, limit: 20 },
      Boolean(applicationId),
    ),
  )
  const returnTo = buildReturnToPath({
    applicationId,
    applicationEnvironmentId,
    serviceId,
    serviceTab: 'tests',
  })

  return (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <Space wrap style={{ width: '100%', justifyContent: 'space-between' }}>
        <Text strong>服务测试计划与最近执行</Text>
        <Link
          to={`/delivery/test-plans?${new URLSearchParams({
            applicationId,
            ...(applicationEnvironmentId ? { applicationEnvironmentId } : {}),
            ...(serviceId ? { serviceId } : {}),
            returnTo,
          }).toString()}`}
        >
          <Button size="small" type="primary" icon={<AnimatedIcon name="flask-conical" />}>
            前往测试中心管理与执行
          </Button>
        </Link>
      </Space>
      <Space wrap size={[8, 8]}>
        {(plansQuery.data ?? []).length ? (
          (plansQuery.data ?? []).map((plan) => (
            <Tag key={plan.id} color="processing">
              {plan.name} ({plan.key} · v{plan.version})
            </Tag>
          ))
        ) : (
          <Text type="secondary">当前服务暂无专属测试计划，可在测试中心创建或复用应用级测试计划。</Text>
        )}
      </Space>
      {(runsQuery.data ?? []).map((run) => (
        <Card key={run.id} size="small">
          <Space wrap style={{ width: '100%', justifyContent: 'space-between' }}>
            <Space wrap>
              <TestRunVerdictTag run={run} />
              <Text code>{run.id}</Text>
              <Text type="secondary">
                {run.passedCases}/{run.totalCases} 通过
              </Text>
              {run.invalidationReason ? (
                <Text type="warning">{formatInvalidationReason(run.invalidationReason)}</Text>
              ) : null}
            </Space>
            <Link
              to={`/delivery/test-runs?${new URLSearchParams({
                applicationId,
                ...(applicationEnvironmentId ? { applicationEnvironmentId } : {}),
                ...(serviceId ? { serviceId } : {}),
                ...(run.releaseBundleId ? { releaseBundleId: run.releaseBundleId } : {}),
                testRunId: run.id,
                returnTo,
              }).toString()}`}
            >
              <Button size="small" type="link">
                查看详情
              </Button>
            </Link>
          </Space>
        </Card>
      ))}
    </Space>
  )
}
