import { useMemo, useState } from 'react'
import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery } from '@tanstack/react-query'
import { Button, Space, Tag, Typography, type TableColumnsType } from 'antd'
import { ReadFeedback } from '@/components/request-feedback'
import { StatusTag } from '@/components/status-tag'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { DeliveryTable } from '../delivery-table'
import {
  deliveryTestQueries,
  formatInvalidationReason,
  type DeliveryTestGovernanceEntry,
} from './api'

const { Text } = Typography

const DECISION_TAGS: Record<string, { value: string; label: string }> = {
  allowed: { value: 'success', label: '允许晋级' },
  passed: { value: 'success', label: '允许晋级' },
  pending: { value: 'checking', label: '验证中' },
  blocked: { value: 'failed', label: '禁止晋级' },
  not_run: { value: 'unknown', label: '缺少证据' },
}

export function QualityGatesTab({
  applicationId,
  applicationEnvironmentId,
  releaseBundleId,
  onInspectRun,
  onTriggerPlan,
}: {
  applicationId?: string
  applicationEnvironmentId?: string
  releaseBundleId?: string
  onInspectRun?: (runId: string) => void
  onTriggerPlan?: (planId: string) => void
}) {
  const [search, setSearch] = useState('')
  const governanceQuery = useQuery(
    deliveryTestQueries.governance({
      applicationId: applicationId || undefined,
      applicationEnvironmentId: applicationEnvironmentId || undefined,
      releaseBundleId: releaseBundleId || undefined,
      limit: 50,
    }),
  )
  const filteredEntries = useMemo(() => {
    const rows = governanceQuery.data ?? []
    const normalized = search.trim().toLowerCase()
    if (!normalized) return rows
    return rows.filter((entry) =>
      [
        entry.bundleVersion,
        entry.releaseBundleId,
        entry.artifactDigest,
        entry.environmentKey,
        entry.applicationEnvironmentId,
        entry.decision,
        ...(entry.reasons ?? []),
        ...entry.requiredPlans.map((p) => p.testPlanName || p.testPlanId),
      ].some((value) => value?.toLowerCase().includes(normalized)),
    )
  }, [governanceQuery.data, search])

  const columns: TableColumnsType<DeliveryTestGovernanceEntry> = [
    {
      title: '候选版本包',
      dataIndex: 'releaseBundleId',
      render: (_: string, record) => (
        <Space orientation="vertical" size={2}>
          <Text strong ellipsis={{ tooltip: true }}>
            {record.bundleVersion || record.releaseBundleId}
          </Text>
          <Text type="secondary" code ellipsis={{ tooltip: true }}>
            {record.artifactDigest || record.releaseBundleId}
          </Text>
        </Space>
      ),
    },
    {
      title: '目标环境',
      dataIndex: 'environmentKey',
      width: 140,
      render: (value: string, record) => value || record.applicationEnvironmentId,
    },
    {
      title: '服务端门禁裁决',
      dataIndex: 'decision',
      width: 170,
      render: (decision: string, record) => {
        const meta = DECISION_TAGS[decision] ?? { value: 'unknown', label: decision }
        return (
          <Space orientation="vertical" size={2}>
            <StatusTag value={meta.value} label={meta.label} />
            {record.requiresApproval || record.requirePreflight || record.requireSignedBundle ? (
              <Space wrap size={4}>
                {record.requirePreflight ? <Tag>需预检</Tag> : null}
                {record.requiresApproval ? <Tag>需审批</Tag> : null}
                {record.requireSignedBundle ? (
                  <Tag color={record.signatureStatus === 'unavailable' ? 'error' : 'default'}>
                    {record.signatureStatus === 'unavailable' ? '签名不可用' : '需签名'}
                  </Tag>
                ) : null}
              </Space>
            ) : null}
          </Space>
        )
      },
    },
    {
      title: '必过测试计划证据',
      key: 'requiredPlans',
      sorter: (a, b) => a.requiredPlans.length - b.requiredPlans.length,
      render: (_: unknown, record) =>
        record.requiredPlans.length ? (
          <Space orientation="vertical" size={4}>
            {record.requiredPlans.map((plan) => (
              <Space key={plan.testPlanId} wrap size={4}>
                <Tag
                  color={
                    plan.status === 'passed' && plan.verdictScope === 'promotion_eligible'
                      ? 'success'
                      : plan.verdictScope === 'diagnostic_only'
                        ? 'warning'
                        : 'error'
                  }
                >
                  {plan.testPlanName || plan.testPlanId} ·{' '}
                  {plan.status === 'passed' && plan.verdictScope === 'promotion_eligible'
                    ? '可晋级通过'
                    : plan.verdictScope === 'diagnostic_only'
                      ? '仅排障（不可晋级）'
                      : plan.status === 'missing'
                        ? '缺失证据'
                        : plan.status}
                </Tag>
                {plan.invalidationReason ? (
                  <Text type="secondary" ellipsis={{ tooltip: true }}>
                    {formatInvalidationReason(plan.invalidationReason)}
                  </Text>
                ) : null}
                {plan.latestRunId && onInspectRun ? (
                  <Button
                    type="link"
                    size="small"
                    style={{ padding: 0 }}
                    onClick={() => onInspectRun(plan.latestRunId!)}
                  >
                    查看记录
                  </Button>
                ) : null}
                {!(plan.status === 'passed' && plan.verdictScope === 'promotion_eligible') &&
                onTriggerPlan ? (
                  <Button
                    type="link"
                    size="small"
                    icon={<AnimatedIcon name="play-circle" />}
                    style={{ padding: 0 }}
                    onClick={() => onTriggerPlan(plan.testPlanId)}
                  >
                    去补跑
                  </Button>
                ) : null}
              </Space>
            ))}
          </Space>
        ) : (
          <Text type="secondary">该环境未配置强制测试计划下限</Text>
        ),
    },
    {
      title: '阻断原因',
      dataIndex: 'reasons',
      render: (reasons?: string[]) =>
        reasons?.length ? reasons.join('；') : <Text type="secondary">无</Text>,
    },
  ]

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <ReadFeedback query={governanceQuery} label="质量门禁矩阵" />
      <DeliveryTable
        rowKey={(record) => `${record.applicationEnvironmentId}:${record.releaseBundleId}`}
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: '搜索版本包、环境、裁决或计划',
            }}
          />
        }
        toolbarSummary={`共 ${filteredEntries.length} 条`}
        refreshing={governanceQuery.isFetching}
        onRefresh={() => void governanceQuery.refetch()}
        loading={governanceQuery.isLoading}
        columns={columns}
        dataSource={filteredEntries}
      />
    </Space>
  )
}
