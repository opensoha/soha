import { useMemo, useState } from 'react'
import { AnimatedIcon } from '@/components/animated-icon'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  App,
  Button,
  Descriptions,
  Form,
  Input,
  InputNumber,
  Select,
  Space,
  Switch,
  Tag,
  Typography,
  type TableColumnsType,
} from 'antd'
import { ContextFeedback } from '@/components/context-feedback'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { formatDateTime } from '@/utils/time'
import { tableColumnPresets } from '@/utils/table-columns'
import { DeliveryTable } from '../delivery-table'
import { DeliveryFormInspector } from '../shared/delivery-form-inspector'
import { deliveryQueries } from '../queries'
import {
  deliveryTestApi,
  deliveryTestQueries,
  EXECUTION_MODE_LABELS,
  invalidateDeliveryTesting,
  REPORT_FORMAT_LABELS,
  TEST_KIND_LABELS,
  type DeliveryChecklistItem,
  type DeliveryTestEndpointPreview,
  type DeliveryTestPlan,
  type DeliveryTestPlanInput,
} from './api'

const { Text } = Typography

interface PlanFormValues {
  applicationId: string
  serviceId?: string
  key: string
  name: string
  description?: string
  testKind: string
  executionMode: string
  runnerLabelsText?: string
  commandsText?: string
  timeoutSeconds?: number
  endpointSelector?: string
  reportFormat: string
  reportPathsText?: string
  minPassRate?: number
  maxFailedCases?: number
  checklistText?: string
  enabled: boolean
}

function parseKeyValueLines(raw?: string): Record<string, string> | undefined {
  const out: Record<string, string> = {}
  for (const line of (raw ?? '').split('\n')) {
    const trimmed = line.trim()
    if (!trimmed) continue
    const idx = trimmed.indexOf('=')
    if (idx <= 0) continue
    const key = trimmed.slice(0, idx).trim()
    const val = trimmed.slice(idx + 1).trim()
    if (key && val) out[key] = val
  }
  return Object.keys(out).length ? out : undefined
}

function formatKeyValueLines(labels?: Record<string, string>): string {
  if (!labels) return ''
  return Object.entries(labels)
    .map(([k, v]) => `${k}=${v}`)
    .join('\n')
}

function parseChecklistLines(raw?: string): DeliveryChecklistItem[] | undefined {
  const items: DeliveryChecklistItem[] = []
  for (const [index, line] of (raw ?? '').split('\n').entries()) {
    const trimmed = line.trim()
    if (!trimmed) continue
    items.push({ key: `item-${index + 1}`, title: trimmed, required: true })
  }
  return items.length ? items : undefined
}

export function TestPlansTab({
  applicationId,
  serviceId,
  canManage,
  onRunTriggered,
}: {
  applicationId?: string
  serviceId?: string
  canManage: boolean
  onRunTriggered?: (runId: string) => void
}) {
  const { message } = App.useApp()
  const queryClient = useQueryClient()
  const [search, setSearch] = useState('')
  const [editorOpen, setEditorOpen] = useState(false)
  const [editingPlan, setEditingPlan] = useState<DeliveryTestPlan>()
  const [runPlan, setRunPlan] = useState<DeliveryTestPlan>()
  const [selectedEnvId, setSelectedEnvId] = useState<string>()
  const [selectedBundleId, setSelectedBundleId] = useState<string>()
  const [endpointSelector, setEndpointSelector] = useState<string>('')
  const [preview, setPreview] = useState<DeliveryTestEndpointPreview>()
  const [form] = Form.useForm<PlanFormValues>()

  const plansQuery = useQuery(
    deliveryTestQueries.plans({
      applicationId: applicationId || undefined,
      serviceId: serviceId || undefined,
      limit: 100,
    }),
  )
  const filteredPlans = useMemo(() => {
    const rows = plansQuery.data ?? []
    const normalized = search.trim().toLowerCase()
    if (!normalized) return rows
    return rows.filter((plan) =>
      [
        plan.name,
        plan.key,
        plan.testKind,
        TEST_KIND_LABELS[plan.testKind],
        plan.executionMode,
        EXECUTION_MODE_LABELS[plan.executionMode],
        plan.reportFormat,
        REPORT_FORMAT_LABELS[plan.reportFormat],
        ...Object.entries(plan.runnerLabels ?? {}).map(([k, v]) => `${k}=${v}`),
      ].some((value) => value?.toLowerCase().includes(normalized)),
    )
  }, [plansQuery.data, search])
  const appsQuery = useQuery(deliveryQueries.applications.list())
  const envsQuery = useQuery(deliveryQueries.environments.list(Boolean(runPlan)))
  const bundlesQuery = useQuery(
    deliveryQueries.releaseBundles.list({
      enabled: Boolean(runPlan),
      applicationId: runPlan?.applicationId,
      limit: 50,
    }),
  )

  const saveMutation = useMutation({
    mutationFn: async (values: PlanFormValues) => {
      const payload: DeliveryTestPlanInput = {
        applicationId: values.applicationId.trim(),
        serviceId: values.serviceId?.trim() || undefined,
        key: values.key.trim(),
        name: values.name.trim(),
        description: values.description?.trim() || undefined,
        testKind: values.testKind,
        executionMode: values.executionMode,
        runnerLabels: parseKeyValueLines(values.runnerLabelsText),
        commands: (values.commandsText ?? '')
          .split('\n')
          .map((item) => item.trim())
          .filter(Boolean),
        timeoutSeconds: values.timeoutSeconds ?? 600,
        endpointSelector: values.endpointSelector?.trim() || undefined,
        reportFormat: values.reportFormat,
        reportPaths: (values.reportPathsText ?? '')
          .split('\n')
          .map((item) => item.trim())
          .filter(Boolean),
        passThreshold: {
          minPassRate: values.minPassRate,
          maxFailedCases: values.maxFailedCases,
        },
        checklistSchema:
          values.testKind === 'manual_checklist'
            ? parseChecklistLines(values.checklistText)
            : undefined,
        enabled: values.enabled,
        expectedVersion: editingPlan?.version,
      }
      if (editingPlan) {
        return deliveryTestApi.updatePlan(editingPlan.id, payload)
      }
      return deliveryTestApi.createPlan(payload)
    },
    onSuccess: async () => {
      message.success(editingPlan ? '测试计划已更新' : '测试计划已创建')
      setEditorOpen(false)
      setEditingPlan(undefined)
      await invalidateDeliveryTesting(queryClient)
    },
    onError: (err: Error) => message.error(err.message),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deliveryTestApi.deletePlan(id),
    onSuccess: async () => {
      message.success('测试计划已删除')
      await invalidateDeliveryTesting(queryClient)
    },
    onError: (err: Error) => message.error(err.message),
  })

  const previewMutation = useMutation({
    mutationFn: ({ planId, envId, selector }: { planId: string; envId: string; selector?: string }) =>
      deliveryTestApi.previewEndpoints(planId, {
        applicationEnvironmentId: envId,
        endpointSelector: selector?.trim() || undefined,
      }),
    onSuccess: (data) => setPreview(data),
    onError: (err: Error) => message.error(err.message),
  })

  const triggerMutation = useMutation({
    mutationFn: () => {
      if (!runPlan || !selectedEnvId) throw new Error('请选择目标环境')
      return deliveryTestApi.triggerRun(runPlan.id, {
        applicationEnvironmentId: selectedEnvId,
        releaseBundleId: selectedBundleId || undefined,
        endpointSelector: endpointSelector.trim() || undefined,
        triggerSource: 'manual',
      })
    },
    onSuccess: async (run) => {
      message.success(`测试运行已触发：${run.id}`)
      setRunPlan(undefined)
      setPreview(undefined)
      await invalidateDeliveryTesting(queryClient)
      onRunTriggered?.(run.id)
    },
    onError: (err: Error) => message.error(err.message),
  })

  const planEnvs = useMemo(
    () =>
      (envsQuery.data ?? []).filter(
        (env) => !runPlan || env.applicationId === runPlan.applicationId,
      ),
    [envsQuery.data, runPlan],
  )

  const openCreate = () => {
    setEditingPlan(undefined)
    form.setFieldsValue({
      applicationId: applicationId ?? appsQuery.data?.[0]?.id ?? '',
      serviceId: serviceId ?? '',
      key: '',
      name: '',
      testKind: 'api',
      executionMode: 'ci_agent_runner',
      reportFormat: 'junit_xml',
      timeoutSeconds: 600,
      enabled: true,
    })
    setEditorOpen(true)
  }

  const openEdit = (plan: DeliveryTestPlan) => {
    setEditingPlan(plan)
    form.setFieldsValue({
      applicationId: plan.applicationId,
      serviceId: plan.serviceId,
      key: plan.key,
      name: plan.name,
      description: plan.description,
      testKind: plan.testKind,
      executionMode: plan.executionMode,
      runnerLabelsText: formatKeyValueLines(plan.runnerLabels),
      commandsText: (plan.commands ?? []).join('\n'),
      timeoutSeconds: plan.timeoutSeconds,
      endpointSelector: plan.endpointSelector,
      reportFormat: plan.reportFormat,
      reportPathsText: (plan.reportPaths ?? []).join('\n'),
      minPassRate: plan.passThreshold?.minPassRate,
      maxFailedCases: plan.passThreshold?.maxFailedCases,
      checklistText: (plan.checklistSchema ?? []).map((item) => item.title).join('\n'),
      enabled: plan.enabled,
    })
    setEditorOpen(true)
  }

  const openTrigger = (plan: DeliveryTestPlan) => {
    setRunPlan(plan)
    setSelectedEnvId(undefined)
    setSelectedBundleId(undefined)
    setEndpointSelector(plan.endpointSelector ?? '')
    setPreview(undefined)
  }

  const columns: TableColumnsType<DeliveryTestPlan> = [
    {
      title: '测试计划',
      dataIndex: 'name',
      render: (_: string, record) => (
        <Space orientation="vertical" size={2}>
          <Text strong ellipsis={{ tooltip: true }}>
            {record.name}
          </Text>
          <Text type="secondary" code ellipsis={{ tooltip: true }}>
            {record.key} · v{record.version}
          </Text>
        </Space>
      ),
    },
    {
      title: '类型',
      dataIndex: 'testKind',
      width: 110,
      render: (value: string) => <Tag>{TEST_KIND_LABELS[value] ?? value}</Tag>,
    },
    {
      title: '执行模式',
      dataIndex: 'executionMode',
      width: 140,
      render: (value: string) => EXECUTION_MODE_LABELS[value] ?? value,
    },
    {
      title: 'Runner 标签',
      dataIndex: 'runnerLabels',
      sorter: (a, b) =>
        Object.keys(a.runnerLabels ?? {}).length - Object.keys(b.runnerLabels ?? {}).length,
      render: (labels?: Record<string, string>) =>
        labels && Object.keys(labels).length ? (
          <Space wrap size={[4, 4]}>
            {Object.entries(labels).map(([k, v]) => (
              <Tag key={k}>
                {k}={v}
              </Tag>
            ))}
          </Space>
        ) : (
          <Text type="secondary">默认池</Text>
        ),
    },
    {
      title: '报告格式',
      dataIndex: 'reportFormat',
      width: 120,
      render: (value: string) => REPORT_FORMAT_LABELS[value] ?? value,
    },
    {
      title: '状态',
      dataIndex: 'enabled',
      width: 90,
      render: (enabled: boolean) => <StatusTag value={enabled ? 'enabled' : 'disabled'} />,
    },
    {
      title: '更新时间',
      dataIndex: 'updatedAt',
      width: 170,
      render: (value: string) => formatDateTime(value),
    },
    {
      ...tableColumnPresets.action,
      title: '操作',
      dataIndex: 'id',
      render: (_: unknown, record) =>
        canManage ? (
          <TableRowActionMenu
            targetLabel={record.name}
            items={[
              {
                key: 'run',
                label: '运行',
                icon: <AnimatedIcon name="play-circle" />,
                disabled: !record.enabled,
                onClick: () => openTrigger(record),
              },
              {
                key: 'edit',
                label: '编辑',
                icon: <AnimatedIcon name="pencil" />,
                onClick: () => openEdit(record),
              },
              {
                key: 'delete',
                label: '删除',
                icon: <AnimatedIcon name="trash-2" />,
                danger: true,
                onClick: () => deleteMutation.mutate(record.id),
              },
            ]}
          />
        ) : null,
    },
  ]

  return (
    <Space orientation="vertical" size={16} style={{ width: '100%' }}>
      <ReadFeedback query={plansQuery} label="测试计划列表" />
      <DeliveryTable
        rowKey="id"
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: '搜索计划名称、Key、类型或标签',
            }}
          />
        }
        toolbarSummary={`共 ${filteredPlans.length} 条`}
        primaryActions={
          canManage ? (
            <Button type="primary" icon={<AnimatedIcon name="plus" />} onClick={openCreate}>
              新建测试计划
            </Button>
          ) : null
        }
        refreshing={plansQuery.isFetching}
        onRefresh={() => void plansQuery.refetch()}
        loading={plansQuery.isLoading}
        columns={columns}
        dataSource={filteredPlans}
      />

      <DeliveryFormInspector
        open={editorOpen}
        title={editingPlan ? `编辑测试计划（v${editingPlan.version}）` : '新建测试计划'}
        width={560}
        submitting={saveMutation.isPending}
        onClose={() => {
          setEditorOpen(false)
          setEditingPlan(undefined)
        }}
        onSubmit={() => void form.validateFields().then((values) => saveMutation.mutate(values))}
      >
        <Form form={form} layout="vertical">
          <Form.Item name="applicationId" label="所属应用" rules={[{ required: true }]}>
            <Select
              showSearch
              options={(appsQuery.data ?? []).map((app) => ({
                value: app.id,
                label: `${app.name} (${app.key})`,
              }))}
            />
          </Form.Item>
          <Form.Item name="serviceId" label="所属服务（留空表示应用级集成测试）">
            <Input placeholder="可选服务 ID" />
          </Form.Item>
          <Form.Item name="key" label="计划标识 Key" rules={[{ required: true }]}>
            <Input placeholder="例如 order-api-smoke" />
          </Form.Item>
          <Form.Item name="name" label="计划名称" rules={[{ required: true }]}>
            <Input placeholder="例如 订单接口冒烟测试" />
          </Form.Item>
          <Form.Item name="testKind" label="测试类型" rules={[{ required: true }]}>
            <Select
              options={Object.entries(TEST_KIND_LABELS).map(([value, label]) => ({ value, label }))}
            />
          </Form.Item>
          <Form.Item name="executionMode" label="执行模式" rules={[{ required: true }]}>
            <Select
              options={Object.entries(EXECUTION_MODE_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="runnerLabelsText" label="Runner 能力标签（每行 key=value）">
            <Input.TextArea rows={2} placeholder={'os=linux\ntools=playwright'} />
          </Form.Item>
          <Form.Item name="endpointSelector" label="默认端点选择器（多端点服务指定名称或用途）">
            <Input placeholder="例如 public 或 internal" />
          </Form.Item>
          <Form.Item name="commandsText" label="执行命令（每行一条）">
            <Input.TextArea rows={3} placeholder="pytest --junitxml=reports/junit.xml" />
          </Form.Item>
          <Form.Item name="reportFormat" label="报告格式" rules={[{ required: true }]}>
            <Select
              options={Object.entries(REPORT_FORMAT_LABELS).map(([value, label]) => ({
                value,
                label,
              }))}
            />
          </Form.Item>
          <Form.Item name="reportPathsText" label="报告路径白名单（每行一个相对路径）">
            <Input.TextArea rows={2} placeholder="reports/junit.xml" />
          </Form.Item>
          <Space size={16} wrap>
            <Form.Item name="timeoutSeconds" label="超时秒数">
              <InputNumber min={1} max={7200} />
            </Form.Item>
            <Form.Item name="minPassRate" label="最低通过率 (%)">
              <InputNumber min={0} max={100} />
            </Form.Item>
            <Form.Item name="maxFailedCases" label="允许最大失败数">
              <InputNumber min={0} />
            </Form.Item>
            <Form.Item name="enabled" label="启用" valuePropName="checked">
              <Switch />
            </Form.Item>
          </Space>
          <Form.Item name="checklistText" label="人工核验清单项（manual_checklist，每行一项）">
            <Input.TextArea rows={3} placeholder={'确认核心下单接口 200\n确认无异常告警'} />
          </Form.Item>
        </Form>
      </DeliveryFormInspector>

      <SplitInspector
        width={440}
        destroyOnHidden
        open={Boolean(runPlan)}
        title={runPlan ? `按环境与版本包运行 · ${runPlan.name}` : '运行测试计划'}
        dataTestId="delivery-test-plan-run-inspector"
        onClose={() => {
          setRunPlan(undefined)
          setPreview(undefined)
        }}
        extra={
          <Button
            type="primary"
            icon={<AnimatedIcon name="play-circle" />}
            disabled={!selectedEnvId || preview?.requiresSelection}
            loading={triggerMutation.isPending}
            onClick={() => triggerMutation.mutate()}
          >
            立即运行
          </Button>
        }
      >
        <Space orientation="vertical" size={16} style={{ width: '100%' }}>
          <ContextFeedback
            type="info"
            showIcon
            title="实测版本求证说明"
            description="若选中了候选版本包，控制面将在测试前后核验目标环境真实运行版本；若环境实际运行其他版本或中途发生重发/引用切换/灰度混跑，即使全部用例通过也仅记录为“调试通过（仅排障）”，不会放行生产晋级。"
          />
          <div>
            <Text strong>目标应用环境</Text>
            <Select
              aria-label="选择目标应用环境"
              style={{ width: '100%', marginTop: 6 }}
              placeholder="选择目标环境"
              value={selectedEnvId}
              onChange={(envId) => {
                setSelectedEnvId(envId)
                if (runPlan) {
                  previewMutation.mutate({ planId: runPlan.id, envId, selector: endpointSelector })
                }
              }}
              options={planEnvs.map((env) => ({
                value: env.id,
                label: `${env.environmentKey || env.environmentId} (${env.id})`,
              }))}
            />
          </div>
          <div>
            <Text strong>绑定候选版本包（可选，用于晋级门禁证据）</Text>
            <Select
              aria-label="选择候选版本包"
              allowClear
              style={{ width: '100%', marginTop: 6 }}
              placeholder="独立调试可留空；晋级验收请选候选版本包"
              value={selectedBundleId}
              onChange={setSelectedBundleId}
              options={(bundlesQuery.data ?? []).map((bundle) => ({
                value: bundle.id,
                label: `${bundle.version || bundle.id} · ${bundle.artifactDigest || bundle.status}`,
              }))}
            />
          </div>
          <div>
            <Text strong>端点选择器（多端点服务必填）</Text>
            <Space.Compact style={{ width: '100%', marginTop: 6 }}>
              <Input
                value={endpointSelector}
                placeholder="输入端点名称或用途（如 external / internal）"
                onChange={(e) => setEndpointSelector(e.target.value)}
              />
              <Button
                disabled={!runPlan || !selectedEnvId}
                loading={previewMutation.isPending}
                onClick={() => {
                  if (runPlan && selectedEnvId) {
                    previewMutation.mutate({
                      planId: runPlan.id,
                      envId: selectedEnvId,
                      selector: endpointSelector,
                    })
                  }
                }}
              >
                预览注入端点
              </Button>
            </Space.Compact>
          </div>
          {preview ? (
            <Space orientation="vertical" size={8} style={{ width: '100%' }}>
              {preview.requiresSelection ? (
                <ContextFeedback
                  type="warning"
                  showIcon
                  title="检测到多个访问端点，请显式指定端点名称或用途"
                  description={preview.warnings?.join('；')}
                />
              ) : !preview.hasExposedEndpoints ? (
                <ContextFeedback
                  type="info"
                  showIcon
                  title="目标服务当前无暴露访问端点"
                  description="控制面不会生成占位地址，Runner 将仅接收环境与版本包只读变量。"
                />
              ) : null}
              <Descriptions
                size="small"
                column={1}
                bordered
                title="只读端点变量预览（与 envRef 同源解析）"
                items={Object.entries(preview.injectedEnv).map(([k, v]) => ({
                  key: k,
                  label: k,
                  children: <Text code>{v}</Text>,
                }))}
              />
            </Space>
          ) : null}
        </Space>
      </SplitInspector>
    </Space>
  )
}
