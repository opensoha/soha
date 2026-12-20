import { useEffect, useMemo, useState } from 'react'
import { AnimatedIcon } from '@/components/animated-icon'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  App,
  Button,
  Checkbox,
  Descriptions,
  Input,
  Select,
  Space,
  Tag,
  Typography,
  type TableColumnsType,
} from 'antd'
import { ContextFeedback } from '@/components/context-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { formatDateTime } from '@/utils/time'
import { DeliveryTable } from '../delivery-table'
import {
  deliveryTestApi,
  deliveryTestQueries,
  formatInvalidationReason,
  invalidateDeliveryTesting,
  REPORT_FORMAT_LABELS,
  type DeliveryChecklistResult,
  type DeliveryTestRun,
} from './api'

const { Text } = Typography

export function TestRunVerdictTag({ run }: { run: Pick<DeliveryTestRun, 'status' | 'verdictScope'> }) {
  if (run.status === 'passed' && run.verdictScope === 'promotion_eligible') {
    return (
      <Tag color="success" icon={<AnimatedIcon name="check-circle" />}>
        可晋级通过（已证实实测版本）
      </Tag>
    )
  }
  if (run.status === 'passed') {
    return (
      <Tag color="warning" icon={<AnimatedIcon name="alert-triangle" />}>
        调试通过（仅排障）
      </Tag>
    )
  }
  return <StatusTag value={run.status} />
}

export function TestRunsTab({
  applicationId,
  applicationEnvironmentId,
  serviceId,
  releaseBundleId,
  initialTestRunId,
  canManage,
  onSelectRun,
}: {
  applicationId?: string
  applicationEnvironmentId?: string
  serviceId?: string
  releaseBundleId?: string
  initialTestRunId?: string
  canManage: boolean
  onSelectRun?: (runId?: string) => void
}) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [search, setSearch] = useState('')
  const [activeRunId, setActiveRunId] = useState<string | undefined>(initialTestRunId)
  const [reportFormat, setReportFormat] = useState<string>('junit_xml')
  const [reportContent, setReportContent] = useState<string>('')
  const [manualPassed, setManualPassed] = useState<boolean>(true)
  const [manualSummary, setManualSummary] = useState<string>('')
  const [checklistDraft, setChecklistDraft] = useState<DeliveryChecklistResult[]>([])

  useEffect(() => {
    if (initialTestRunId) setActiveRunId(initialTestRunId)
  }, [initialTestRunId])

  const runsQuery = useQuery(
    deliveryTestQueries.runs({
      applicationId: applicationId || undefined,
      applicationEnvironmentId: applicationEnvironmentId || undefined,
      serviceId: serviceId || undefined,
      releaseBundleId: releaseBundleId || undefined,
      limit: 50,
    }),
  )
  const filteredRuns = useMemo(() => {
    const rows = runsQuery.data ?? []
    const normalized = search.trim().toLowerCase()
    if (!normalized) return rows
    return rows.filter((run) =>
      [
        run.id,
        run.status,
        run.verdictScope,
        run.bundleArtifactDigest,
        run.releaseBundleId,
        run.observedTargetProof?.observedDigest,
        run.triggerSource,
      ].some((value) => value?.toLowerCase().includes(normalized)),
    )
  }, [runsQuery.data, search])
  const detailQuery = useQuery(deliveryTestQueries.run(activeRunId ?? '', Boolean(activeRunId)))
  const activeRun =
    detailQuery.data ?? (runsQuery.data ?? []).find((item) => item.id === activeRunId)

  const openRun = (run: DeliveryTestRun) => {
    setActiveRunId(run.id)
    setChecklistDraft(
      run.checklistResults?.length
        ? run.checklistResults
        : [{ key: 'verify-1', passed: true, note: '' }],
    )
    onSelectRun?.(run.id)
  }

  const closeRun = () => {
    setActiveRunId(undefined)
    onSelectRun?.(undefined)
  }

  const ingestMutation = useMutation({
    mutationFn: () => {
      if (!activeRun) throw new Error('未选中测试运行')
      return deliveryTestApi.ingestReport(activeRun.id, {
        format: reportFormat,
        content: reportContent,
      })
    },
    onSuccess: async () => {
      message.success('测试报告已解析并更新判定')
      setReportContent('')
      await invalidateDeliveryTesting(queryClient)
    },
    onError: (err: Error) => message.error(err.message),
  })

  const manualMutation = useMutation({
    mutationFn: () => {
      if (!activeRun) throw new Error('未选中测试运行')
      return deliveryTestApi.submitManualResult(activeRun.id, {
        passed: manualPassed,
        summary: manualSummary.trim() || undefined,
        checklistResults: checklistDraft,
      })
    },
    onSuccess: async () => {
      message.success('人工核验结论已提交')
      setManualSummary('')
      await invalidateDeliveryTesting(queryClient)
    },
    onError: (err: Error) => message.error(err.message),
  })

  const columns: TableColumnsType<DeliveryTestRun> = [
    {
      title: '运行记录',
      dataIndex: 'id',
      render: (_: string, record) => (
        <Button type="link" style={{ padding: 0 }} onClick={() => openRun(record)}>
          {record.id}
        </Button>
      ),
    },
    {
      title: '测试判定',
      key: 'verdict',
      width: 220,
      sorter: (a, b) =>
        `${a.status}:${a.verdictScope ?? ''}`.localeCompare(`${b.status}:${b.verdictScope ?? ''}`),
      render: (_: unknown, record) => <TestRunVerdictTag run={record} />,
    },
    {
      title: '候选摘要 / 实测版本',
      key: 'proof',
      sorter: (a, b) =>
        (a.bundleArtifactDigest || a.releaseBundleId || '').localeCompare(
          b.bundleArtifactDigest || b.releaseBundleId || '',
        ),
      render: (_: unknown, record) => (
        <Space orientation="vertical" size={2}>
          <Text type="secondary" ellipsis={{ tooltip: true }}>
            候选：{record.bundleArtifactDigest || record.releaseBundleId || '独立调试'}
          </Text>
          <Text ellipsis={{ tooltip: true }}>
            实测：{record.observedTargetProof?.observedDigest || '未采集实测摘要'}
          </Text>
        </Space>
      ),
    },
    {
      title: '用例统计',
      key: 'cases',
      width: 170,
      sorter: (a, b) => a.passedCases - b.passedCases,
      render: (_: unknown, record) => (
        <Text>
          {record.passedCases}/{record.totalCases} 通过
          {record.failedCases > 0 ? ` · ${record.failedCases} 失败` : ''}
        </Text>
      ),
    },
    {
      title: '触发来源',
      dataIndex: 'triggerSource',
      width: 100,
    },
    {
      title: '创建时间',
      dataIndex: 'createdAt',
      width: 170,
      render: (value: string) => formatDateTime(value),
    },
  ]

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <ReadFeedback query={runsQuery} label="测试执行记录" />
      <DeliveryTable
        rowKey="id"
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: '搜索运行 ID、判定、摘要或来源',
            }}
          />
        }
        toolbarSummary={`共 ${filteredRuns.length} 条`}
        refreshing={runsQuery.isFetching}
        onRefresh={() => void runsQuery.refetch()}
        loading={runsQuery.isLoading}
        columns={columns}
        dataSource={filteredRuns}
      />

      <SplitInspector
        width={440}
        destroyOnHidden
        open={Boolean(activeRunId)}
        title={activeRun ? `测试执行详情 · ${activeRun.id}` : '测试执行详情'}
        onClose={closeRun}
        dataTestId="delivery-test-run-inspector"
      >
        {activeRun ? (
          <Space orientation="vertical" size={16} style={{ width: '100%' }}>
            <Space wrap>
              <TestRunVerdictTag run={activeRun} />
              {activeRun.reportArtifactId ? (
                <Button
                  size="small"
                  icon={<AnimatedIcon name="external-link" />}
                  href={deliveryTestApi.reportPreviewUrl(activeRun.id)}
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  沙箱预览报告
                </Button>
              ) : null}
            </Space>

            {activeRun.invalidationReason ? (
              <ContextFeedback
                type="warning"
                showIcon
                title="不可用于生产晋级（已降级为仅排障）"
                description={formatInvalidationReason(activeRun.invalidationReason)}
              />
            ) : null}

            <Descriptions
              bordered
              size="small"
              column={1}
              title="实测版本证明与漂移核验"
              items={[
                { key: 'plan', label: '测试计划', children: `${activeRun.testPlanId} (v${activeRun.testPlanVersion})` },
                { key: 'env', label: '目标环境', children: activeRun.applicationEnvironmentId },
                {
                  key: 'bundle',
                  label: '选定候选版本包摘要',
                  children: <Text code>{activeRun.bundleArtifactDigest || activeRun.releaseBundleId || '-'}</Text>,
                },
                {
                  key: 'observed',
                  label: '实测观察目标摘要',
                  children: <Text code>{activeRun.observedTargetProof?.observedDigest || '未证实'}</Text>,
                },
                {
                  key: 'drift',
                  label: '运行期漂移检测',
                  children:
                    activeRun.observedTargetProof?.redeployDetected ||
                    activeRun.observedTargetProof?.referenceSwitched ||
                    activeRun.observedTargetProof?.canaryMixedTraffic
                      ? [
                          activeRun.observedTargetProof?.redeployDetected ? '检测到环境重发' : '',
                          activeRun.observedTargetProof?.referenceSwitched ? '检测到跨环境引用切换' : '',
                          activeRun.observedTargetProof?.canaryMixedTraffic ? '检测到灰度多版本混跑' : '',
                        ]
                          .filter(Boolean)
                          .join('；')
                      : '无重发、无引用切换、无多版本混跑',
                },
                {
                  key: 'cases',
                  label: '用例统计',
                  children: `总计 ${activeRun.totalCases} · 通过 ${activeRun.passedCases} · 失败 ${activeRun.failedCases} · 跳过 ${activeRun.skippedCases}`,
                },
              ]}
            />

            {activeRun.failureSamples?.length ? (
              <Space orientation="vertical" size={8} style={{ width: '100%' }}>
                <Text strong>失败用例样本（最多 50 条）</Text>
                {activeRun.failureSamples.map((sample, idx) => (
                  <ContextFeedback
                    key={`${sample.name}-${idx}`}
                    type="error"
                    title={`${sample.suite ? `${sample.suite} / ` : ''}${sample.name}`}
                    description={sample.message || sample.stackTrace || '断言失败'}
                  />
                ))}
              </Space>
            ) : null}

            {canManage && ['queued', 'running'].includes(activeRun.status) ? (
              <Space orientation="vertical" size={12} style={{ width: '100%' }}>
                <Text strong>提交报告解析（JUnit XML / Soha JSON）</Text>
                <Select
                  value={reportFormat}
                  style={{ width: 180 }}
                  onChange={setReportFormat}
                  options={Object.entries(REPORT_FORMAT_LABELS)
                    .filter(([k]) => k !== 'none')
                    .map(([value, label]) => ({ value, label }))}
                />
                <Input.TextArea
                  rows={4}
                  value={reportContent}
                  placeholder="粘贴 JUnit XML 或 Soha JSON 报告内容"
                  onChange={(e) => setReportContent(e.target.value)}
                />
                <Button
                  type="primary"
                  disabled={!reportContent.trim()}
                  loading={ingestMutation.isPending}
                  onClick={() => ingestMutation.mutate()}
                >
                  解析并回填结果
                </Button>

                <Text strong>人工核验结论提交</Text>
                {checklistDraft.map((item, idx) => (
                  <Space key={item.key} wrap>
                    <Checkbox
                      checked={item.passed}
                      onChange={(e) => {
                        const next = [...checklistDraft]
                        next[idx] = { ...item, passed: e.target.checked }
                        setChecklistDraft(next)
                      }}
                    >
                      核验项 {item.key}
                    </Checkbox>
                    <Input
                      size="small"
                      placeholder="核验备注"
                      value={item.note}
                      onChange={(e) => {
                        const next = [...checklistDraft]
                        next[idx] = { ...item, note: e.target.value }
                        setChecklistDraft(next)
                      }}
                    />
                  </Space>
                ))}
                <Space>
                  <Checkbox checked={manualPassed} onChange={(e) => setManualPassed(e.target.checked)}>
                    整体验收通过
                  </Checkbox>
                  <Input
                    size="small"
                    placeholder="总体说明"
                    value={manualSummary}
                    onChange={(e) => setManualSummary(e.target.value)}
                  />
                  <Button loading={manualMutation.isPending} onClick={() => manualMutation.mutate()}>
                    提交人工核验
                  </Button>
                </Space>
              </Space>
            ) : null}
          </Space>
        ) : null}
      </SplitInspector>
    </Space>
  )
}
