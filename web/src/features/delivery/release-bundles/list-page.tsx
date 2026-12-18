import { ContextFeedback } from '@/components/context-feedback'
import { useMemo, useState } from 'react'
import { Button, Input, Select, Space, Tag, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { OverviewMetricCard, type OverviewMetricItem } from '@/components/overview-visuals'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { DeliveryTable } from '@/features/delivery/delivery-table'
import {
  releaseBundleArtifactKindLabel,
  releaseBundleSignatureStatus,
  summarizeReleaseBundleArtifact,
  summarizeReleaseBundleStatus,
} from '@/features/delivery/delivery-status'
import { deliveryQueries } from '@/features/delivery/queries'
import type { ReleaseBundle } from '@/features/delivery/types'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { formatDateTime } from '@/utils/time'
import { tableColumnPresets } from '@/utils/table-columns'
import { ArtifactTraceDrawer } from './artifact-trace-drawer'
import { PromoteBundleModal } from './promote-bundle-modal'

const { Text } = Typography

const GOVERNANCE_DECISIONS: Record<string, { value: string; label: string }> = {
  allowed: { value: 'success', label: '允许晋级' },
  passed: { value: 'success', label: '允许晋级' },
  pending: { value: 'checking', label: '验证中' },
  blocked: { value: 'failed', label: '禁止晋级' },
  not_run: { value: 'unknown', label: '缺少证据' },
}

export function ReleaseBundlesPage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const focusedReleaseBundleId = searchParams.get('releaseBundleId')?.trim() ?? ''
  const [search, setSearch] = useState('')
  const [artifactKind, setArtifactKind] = useState<
    'all' | NonNullable<ReleaseBundle['artifactKind']>
  >('all')
  const [applicationId, setApplicationId] = useState('')
  const [promoting, setPromoting] = useState<ReleaseBundle>()
  const [traceTarget, setTraceTarget] = useState<{
    sha256: string
    applicationId: string
  }>()
  const permissionQuery = usePermissionSnapshot()
  const canPromote = hasPermission(permissionQuery.data?.data, 'delivery.releases.trigger')
  const bundlesQuery = useQuery(deliveryQueries.releaseBundles.list())
  const governanceQuery = useQuery(deliveryQueries.testing.governanceMatrix({ limit: 200 }))
  const bundles = bundlesQuery.data ?? []
  const filteredBundles = useMemo(() => {
    const normalized = search.trim().toLowerCase()
    return bundles.filter((bundle) => {
      if (applicationId && bundle.applicationId !== applicationId) return false
      if (artifactKind !== 'all' && (bundle.artifactKind || 'oci_image') !== artifactKind)
        return false
      if (!normalized) return true
      return [
        bundle.version,
        bundle.id,
        bundle.artifactRef,
        bundle.artifactDigest,
        bundle.manifestDigest,
      ].some((value) => value?.toLowerCase().includes(normalized))
    })
  }, [applicationId, artifactKind, bundles, search])
  const applicationIds = useMemo(
    () => [...new Set(bundles.map((bundle) => bundle.applicationId))].sort(),
    [bundles],
  )
  const governanceByBundle = useMemo(
    () =>
      new Map((governanceQuery.data ?? []).map((entry) => [entry.releaseBundleId, entry] as const)),
    [governanceQuery.data],
  )
  const governanceByBinding = useMemo(
    () =>
      new Map(
        (governanceQuery.data ?? []).map(
          (entry) => [`${entry.releaseBundleId}:${entry.applicationEnvironmentId}`, entry] as const,
        ),
      ),
    [governanceQuery.data],
  )
  const focusedBundle = focusedReleaseBundleId
    ? bundles.find((item) => item.id === focusedReleaseBundleId)
    : undefined
  const bundleSummary = useMemo(() => summarizeReleaseBundleStatus(bundles), [bundles])
  const summaryMetrics: OverviewMetricItem[] = [
    {
      key: 'candidates',
      label: '候选版本',
      value: bundleSummary.total,
      helper: `${bundleSummary.ready} 个可验证 / 可推广`,
    },
    {
      key: 'blocked',
      label: '阻塞版本',
      value: bundleSummary.blocked,
      helper: '构建或发布失败',
      tone: bundleSummary.blocked > 0 ? 'danger' : 'success',
    },
    {
      key: 'artifacts',
      label: '交付物',
      value: bundleSummary.artifacts,
      helper: '镜像 / 包 / digest',
      tone: 'success',
    },
    {
      key: 'missing',
      label: '缺少交付物',
      value: bundleSummary.missingArtifacts,
      helper: '需要回填 artifact',
      tone: bundleSummary.missingArtifacts > 0 ? 'warning' : 'success',
    },
  ]

  return (
    <div className="soha-page">
      {focusedReleaseBundleId ? (
        <ContextFeedback
          showIcon
          title={focusedBundle ? `已定位版本包 ${focusedBundle.id}` : '版本包定位'}
          description={`releaseBundleId=${focusedReleaseBundleId}`}
          type={focusedBundle || bundlesQuery.isLoading ? 'info' : 'warning'}
        />
      ) : null}
      <div className="soha-overview-metric-grid">
        {summaryMetrics.map(({ key, ...item }) => (
          <OverviewMetricCard key={key} {...item} loading={bundlesQuery.isLoading} />
        ))}
      </div>
      <Space wrap style={{ marginBottom: 12 }}>
        <Input
          allowClear
          prefix={<AnimatedIcon name="search" />}
          value={search}
          placeholder="按版本或摘要搜索"
          style={{ width: 260 }}
          onChange={(event) => setSearch(event.target.value)}
        />
        <Select
          aria-label="产物类型筛选"
          value={artifactKind}
          style={{ width: 160 }}
          options={[
            { value: 'all', label: '全部产物类型' },
            { value: 'oci_image', label: '容器镜像' },
            { value: 'file_artifact', label: '通用文件包' },
            { value: 'app_package', label: 'App 安装包' },
          ]}
          onChange={setArtifactKind}
        />
        <Select
          allowClear
          showSearch={{ optionFilterProp: 'label' }}
          aria-label="应用筛选"
          value={applicationId || undefined}
          placeholder="全部应用"
          style={{ width: 220 }}
          options={applicationIds.map((id) => ({ value: id, label: id }))}
          onChange={(value?: string) => setApplicationId(value ?? '')}
        />
        <Text type="secondary">
          当前 {filteredBundles.length} / {bundles.length} 个版本包
        </Text>
      </Space>
      <DeliveryTable
        rowKey="id"
        refreshing={bundlesQuery.isFetching}
        onRefresh={() => bundlesQuery.refetch()}
        isError={bundlesQuery.isError}
        error={bundlesQuery.error}
        hasReadData={bundlesQuery.data !== undefined}
        errorDescription="暂时无法读取版本包记录。"
        onRetry={() => bundlesQuery.refetch()}
        localSorting
        loading={bundlesQuery.isLoading}
        dataSource={filteredBundles}
        columns={[
          {
            title: '版本',
            dataIndex: 'version',
            render: (value: string, record: ReleaseBundle) => (
              <Space orientation="vertical" size={0}>
                <Space size={6} wrap>
                  <Button
                    type="link"
                    style={{ padding: 0, height: 'auto', fontWeight: 600 }}
                    onClick={() => navigate(`/delivery/release-bundles/${record.id}`)}
                  >
                    {value}
                  </Button>
                  {record.id === focusedReleaseBundleId ? (
                    <MetadataTag tone="blue" label="已定位" />
                  ) : null}
                </Space>
                <Text ellipsis={{ tooltip: true }} type="secondary">
                  {record.id}
                </Text>
              </Space>
            ),
          },
          { title: '应用', dataIndex: 'applicationId' },
          {
            title: '环境绑定',
            dataIndex: 'applicationEnvironmentId',
            render: (value: string) => value || '-',
          },
          { title: '来源', dataIndex: 'sourceType' },
          {
            title: '产物类型',
            dataIndex: 'artifactKind',
            width: 130,
            render: (_: unknown, record: ReleaseBundle) => (
              <MetadataTag
                label={releaseBundleArtifactKindLabel(record.artifactKind)}
                tone={
                  record.artifactKind === 'app_package'
                    ? 'purple'
                    : record.artifactKind
                      ? 'blue'
                      : 'cyan'
                }
              />
            ),
          },
          {
            title: '清单摘要 / 文件数',
            dataIndex: 'manifestDigest',
            width: 280,
            render: (_: unknown, record: ReleaseBundle) => (
              <Text code ellipsis={{ tooltip: true }}>
                {summarizeReleaseBundleArtifact(record)}
              </Text>
            ),
          },
          {
            title: 'Ed25519 签名',
            dataIndex: 'signatureStatus',
            width: 130,
            render: (_: unknown, record: ReleaseBundle) => {
              const signature = releaseBundleSignatureStatus(record)
              return (
                <Space orientation="vertical" size={2}>
                  <Tag color={signature.color}>{signature.label}</Tag>
                  {record.signatureKeyId ? (
                    <Text type="secondary" ellipsis={{ tooltip: true }}>
                      {record.signatureKeyId}
                    </Text>
                  ) : null}
                </Space>
              )
            },
          },
          {
            title: '状态',
            dataIndex: 'status',
            render: (value: string) => <StatusTag value={value} />,
          },
          {
            title: '治理门禁',
            dataIndex: 'id',
            render: (_: string, record: ReleaseBundle) => {
              const governance = record.applicationEnvironmentId
                ? (governanceByBinding.get(`${record.id}:${record.applicationEnvironmentId}`) ??
                  governanceByBundle.get(record.id))
                : governanceByBundle.get(record.id)
              const decision = governance
                ? (GOVERNANCE_DECISIONS[governance.decision] ?? {
                    value: governance.decision,
                    label: governance.decision,
                  })
                : undefined
              return (
                <Space size={4} wrap>
                  {decision ? (
                    <StatusTag value={decision.value} label={decision.label} />
                  ) : governanceQuery.isError ? (
                    <Tag color="error">裁决读取失败</Tag>
                  ) : (
                    <Tag>等待服务端裁决</Tag>
                  )}
                  {governance?.requiresApproval ? <MetadataTag label="需审批" tone="gold" /> : null}
                  {governance?.requireSignedBundle ? (
                    <MetadataTag
                      label={`签名:${governance.signatureStatus || 'unavailable'}`}
                      tone="blue"
                    />
                  ) : null}
                </Space>
              )
            },
          },
          {
            ...tableColumnPresets.datetime,
            title: '更新时间',
            dataIndex: 'updatedAt',
            render: (value: string) => formatDateTime(value),
          },
          {
            ...tableColumnPresets.action,
            title: '操作',
            dataIndex: 'id',
            render: (_: string, record: ReleaseBundle) => (
              <TableRowActionMenu
                targetLabel={record.version || record.id}
                items={[
                  {
                    key: 'detail',
                    label: '查看版本包详情',
                    icon: <AnimatedIcon name="arrow-right" />,
                    onClick: () => navigate(`/delivery/release-bundles/${record.id}`),
                  },
                  canPromote
                    ? {
                        key: 'promote',
                        label: '同清单晋级',
                        icon: <AnimatedIcon name="send" />,
                        onClick: () => setPromoting(record),
                      }
                    : null,
                  {
                    key: 'trace',
                    label: '反查溯源',
                    icon: <AnimatedIcon name="search" />,
                    disabled: !(record.manifestDigest || record.artifactDigest),
                    onClick: () =>
                      setTraceTarget({
                        sha256: record.manifestDigest || record.artifactDigest || '',
                        applicationId: record.applicationId,
                      }),
                  },
                ]}
              />
            ),
          },
        ]}
      />
      {promoting ? (
        <PromoteBundleModal bundle={promoting} onClose={() => setPromoting(undefined)} />
      ) : null}
      {traceTarget ? (
        <ArtifactTraceDrawer
          sha256={traceTarget.sha256}
          applicationId={traceTarget.applicationId}
          onClose={() => setTraceTarget(undefined)}
        />
      ) : null}
    </div>
  )
}
