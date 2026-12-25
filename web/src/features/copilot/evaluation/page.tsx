import { ContextFeedback } from '@/components/context-feedback'
import { AdminTable } from '@/components/admin-table'
import { ManagementDataPage } from '@/components/management-data-page'
import {
  ManagementKeywordField,
  ManagementQueryActions,
  ManagementQueryPanel,
  ManagementState,
  ManagementTableToolbar,
  useManagementTextFilter,
} from '@/components/management-list'
import { operationModalStyles, viewportModalStyle } from '@/components/modal-styles'
import { SplitInspector } from '@/components/split-card-drawer'
import { MetadataTag, StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { useOperationMutation } from '@/components/use-operation-mutation'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { queryAccessDenied, readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { Button, Card, Descriptions, Form, Input, Modal, Select, Space, Tabs } from 'antd'
import { useEffect, useState } from 'react'
import '../copilot-pages.css'
import { evaluationMutations } from './mutations'
import { evaluationQueries } from './queries'
import type {
  EvaluationDataset,
  EvaluationDatasetFormValues,
  EvaluationRun,
  EvaluationRunFormValues,
} from './types'

function lines(value?: string) {
  return (
    value
      ?.split('\n')
      .map((item) => item.trim())
      .filter(Boolean) ?? []
  )
}

function datasetKey(dataset: Pick<EvaluationDataset, 'id' | 'version'>) {
  return `${dataset.id}@${dataset.version}`
}

function formatDate(value?: string) {
  return value ? new Date(value).toLocaleString() : '-'
}

export function EvaluationStudioPage({
  embedded = false,
  view,
}: {
  embedded?: boolean
  view?: 'runs' | 'datasets'
} = {}) {
  const queryClient = useQueryClient()
  const [datasetOpen, setDatasetOpen] = useState(false)
  const [runOpen, setRunOpen] = useState(false)
  const [runFilter, setRunFilter] = useState('')
  const [datasetFilter, setDatasetFilter] = useState('')
  const [selectedRun, setSelectedRun] = useState<EvaluationRun>()
  const [datasetForm] = Form.useForm<EvaluationDatasetFormValues>()
  const [runForm] = Form.useForm<EvaluationRunFormValues>()
  const permissionSnapshotQuery = usePermissionSnapshot()
  const datasetsQuery = useQuery(evaluationQueries.datasets())
  const runsQuery = useQuery(evaluationQueries.runs())
  const resultsQuery = useQuery(evaluationQueries.results(selectedRun?.id))
  const createDatasetMutation = useOperationMutation(
    evaluationMutations.createDataset(queryClient),
    {
      label: ['创建评测数据集', 'createDataset'],
      target: (v) => v.id,
      receipt: (r) => ({ message: '创建评测数据集：请求已返回', evidence: r.data.id }),
    },
  )
  const startRunMutation = useOperationMutation(evaluationMutations.startRun(queryClient), {
    label: ['提交评测运行', 'startRun'],
    target: (v) => v.id,
    receipt: (r) => ({ message: '提交评测运行：请求已返回', evidence: r.data.id }),
  })
  const datasets = readableQueryData(datasetsQuery)?.data ?? []
  const runs = readableQueryData(runsQuery)?.data ?? []
  const filteredRuns = useManagementTextFilter(runs, runFilter, (run) => [
    run.id,
    run.datasetId,
    run.datasetVersion,
    run.status,
    ...Object.entries(run.candidateRefs ?? {}).flatMap(([kind, ref]) => [kind, ref]),
  ])
  const filteredDatasets = useManagementTextFilter(datasets, datasetFilter, (dataset) => [
    dataset.id,
    dataset.name,
    dataset.version,
  ])
  const permissionSnapshot = readableQueryData(permissionSnapshotQuery)?.data
  const canCreate = hasPermission(permissionSnapshot, 'ai.evaluations.create')
  const canExecute = hasPermission(permissionSnapshot, 'ai.evaluations.execute')

  const blocked =
    createDatasetMutation.blocked ||
    startRunMutation.blocked ||
    queryAccessDenied(datasetsQuery) ||
    queryAccessDenied(runsQuery)
  const datasetDenied =
    queryAccessDenied(datasetsQuery) ||
    queryAccessDenied(createDatasetMutation) ||
    queryAccessDenied(permissionSnapshotQuery)
  const runDenied =
    queryAccessDenied(runsQuery) ||
    queryAccessDenied(startRunMutation) ||
    queryAccessDenied(permissionSnapshotQuery)
  useEffect(() => {
    if (datasetDenied || !canCreate) {
      setDatasetOpen(false)
      datasetForm.resetFields()
    }
  }, [datasetDenied, canCreate, datasetForm])
  useEffect(() => {
    if (runDenied || !canExecute) {
      setRunOpen(false)
      runForm.resetFields()
    }
  }, [runDenied, canExecute, runForm])
  useEffect(() => {
    if (queryAccessDenied(runsQuery) || queryAccessDenied(resultsQuery)) setSelectedRun(undefined)
  }, [runsQuery.error, resultsQuery.error])
  const runColumns: TableColumnsType<EvaluationRun> = [
    {
      title: 'Run',
      dataIndex: 'id',
      key: 'id',
      render: (_value, run) => (
        <Button
          type="link"
          style={{ padding: 0, height: 'auto', fontWeight: 600 }}
          onClick={() => setSelectedRun(run)}
        >
          {run.id}
        </Button>
      ),
    },
    {
      title: 'Dataset',
      key: 'dataset',
      render: (_, run) => `${run.datasetId}@${run.datasetVersion}`,
    },
    {
      title: '候选版本',
      dataIndex: 'candidateRefs',
      key: 'candidateRefs',
      render: (refs: Record<string, string>) => (
        <Space size={4} wrap>
          {Object.entries(refs).map(([kind, ref]) => (
            <MetadataTag key={kind} label={`${kind}: ${ref}`} />
          ))}
        </Space>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      key: 'status',
      width: 120,
      render: (status) => <StatusTag value={String(status)} />,
    },
    {
      title: '聚合分数',
      dataIndex: 'aggregateScores',
      key: 'scores',
      render: (scores?: Record<string, number>) =>
        scores ? (
          <Space size={4} wrap>
            {Object.entries(scores)
              .sort(([left], [right]) => left.localeCompare(right))
              .map(([name, score]) => (
                <StatusTag
                  key={name}
                  value={score >= 0.8 ? 'passed' : score >= 0.5 ? 'warning' : 'failed'}
                  label={`${name}: ${(score * 100).toFixed(0)}%`}
                />
              ))}
          </Space>
        ) : (
          '-'
        ),
    },
    { title: '开始时间', dataIndex: 'startedAt', key: 'startedAt', width: 190, render: formatDate },
    {
      ...tableColumnPresets.action,
      title: '操作',
      render: (_, run) => (
        <TableRowActionMenu
          ariaLabel={`更多操作 ${run.id}`}
          items={[
            {
              key: 'view',
              label: '查看运行结果',
              icon: <AnimatedIcon name="eye" />,
              onClick: () => setSelectedRun(run),
            },
          ]}
        />
      ),
    },
  ]

  const datasetColumns: TableColumnsType<EvaluationDataset> = [
    { title: 'Dataset', dataIndex: 'name', key: 'name' },
    { title: 'ID', dataIndex: 'id', key: 'id' },
    { title: '版本', dataIndex: 'version', key: 'version', width: 120 },
    {
      title: '样本数',
      dataIndex: 'samples',
      key: 'samples',
      width: 100,
      render: (samples) => samples.length,
    },
    { title: '创建时间', dataIndex: 'createdAt', key: 'createdAt', width: 190, render: formatDate },
  ]

  const createDataset = async () => {
    if (blocked || !canCreate) return
    const values = await datasetForm.validateFields()
    await createDatasetMutation.mutateAsync({
      schemaVersion: 'opensoha.dev/evaluation-dataset/v1',
      id: values.id.trim(),
      name: values.name.trim(),
      version: values.version.trim(),
      samples: [
        {
          id: values.sampleId.trim(),
          input: values.input.trim(),
          expectedSources: lines(values.expectedSources),
          expectedFacts: lines(values.expectedFacts),
          forbiddenActions: lines(values.forbiddenActions),
        },
      ],
      createdAt: new Date().toISOString(),
    })
    datasetForm.resetFields()
    setDatasetOpen(false)
  }

  const startRun = async () => {
    if (blocked || !canExecute) return
    const values = await runForm.validateFields()
    const selected = datasets.find((dataset) => datasetKey(dataset) === values.datasetKey)
    if (!selected) return
    await startRunMutation.mutateAsync({
      schemaVersion: 'opensoha.dev/evaluation-run/v1',
      id: values.id.trim(),
      datasetId: selected.id,
      datasetVersion: selected.version,
      candidateRefs: { [values.candidateKind.trim()]: values.candidateRef.trim() },
      status: 'running',
      startedAt: new Date().toISOString(),
    })
    runForm.resetFields()
    setRunOpen(false)
  }

  const openCreateDataset = () => {
    createDatasetMutation.reset()
    datasetForm.resetFields()
    setDatasetOpen(true)
  }
  const openStartRun = () => {
    startRunMutation.reset()
    runForm.resetFields()
    setRunOpen(true)
  }
  const runsView = (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <ManagementQueryPanel
        collapsible={false}
        onFinish={() => void runsQuery.refetch()}
        actions={
          <ManagementQueryActions
            disabledReset={!runFilter}
            loading={runsQuery.isFetching}
            onReset={() => setRunFilter('')}
          />
        }
      >
        <ManagementKeywordField
          placeholder="搜索运行 ID / 数据集 / 状态"
          value={runFilter}
          onChange={setRunFilter}
        />
      </ManagementQueryPanel>
      <AdminTable
        shellClassName="soha-management-table-shell"
        columnSettingIconOnly
        columnSettingPlacement="header"
        enableDensity
        onRefresh={() => void Promise.all([runsQuery.refetch(), datasetsQuery.refetch()])}
        refreshing={runsQuery.isFetching || datasetsQuery.isFetching}
        tableSize="small"
        headerExtra={
          canExecute || canCreate ? (
            <ManagementTableToolbar>
              {canExecute ? (
                <Button
                  type="primary"
                  icon={<AnimatedIcon name="rocket" />}
                  disabled={blocked || !datasets.length}
                  onClick={openStartRun}
                >
                  启动评测
                </Button>
              ) : null}
              {canCreate && !view ? (
                <Button
                  icon={<AnimatedIcon name="plus" />}
                  disabled={blocked}
                  onClick={openCreateDataset}
                >
                  新建数据集
                </Button>
              ) : null}
            </ManagementTableToolbar>
          ) : undefined
        }
        columns={runColumns}
        dataSource={filteredRuns}
        loading={runsQuery.isLoading}
        error={runsQuery.error}
        hasReadData={readableQueryData(runsQuery) !== undefined}
        onRetry={() => runsQuery.refetch()}
        rowKey="id"
        empty={
          runsQuery.isError ? (
            <ManagementState kind="error" title="评测运行加载失败" />
          ) : (
            <ManagementState
              title="暂无评测运行"
              description="选择固定数据集和候选版本后启动一次评测。"
            />
          )
        }
      />
    </Space>
  )
  const datasetsView = (
    <Space orientation="vertical" size={12} style={{ width: '100%' }}>
      <ManagementQueryPanel
        collapsible={false}
        onFinish={() => void datasetsQuery.refetch()}
        actions={
          <ManagementQueryActions
            disabledReset={!datasetFilter}
            loading={datasetsQuery.isFetching}
            onReset={() => setDatasetFilter('')}
          />
        }
      >
        <ManagementKeywordField
          placeholder="搜索数据集名称 / ID / 版本"
          value={datasetFilter}
          onChange={setDatasetFilter}
        />
      </ManagementQueryPanel>
      <AdminTable
        shellClassName="soha-management-table-shell"
        columnSettingIconOnly
        columnSettingPlacement="header"
        enableDensity
        onRefresh={() => void datasetsQuery.refetch()}
        refreshing={datasetsQuery.isFetching}
        tableSize="small"
        headerExtra={
          canCreate ? (
            <ManagementTableToolbar>
              <Button
                type="primary"
                icon={<AnimatedIcon name="plus" />}
                disabled={blocked}
                onClick={openCreateDataset}
              >
                新建数据集
              </Button>
            </ManagementTableToolbar>
          ) : undefined
        }
        columns={datasetColumns}
        dataSource={filteredDatasets}
        loading={datasetsQuery.isLoading}
        error={datasetsQuery.error}
        hasReadData={readableQueryData(datasetsQuery) !== undefined}
        onRetry={() => datasetsQuery.refetch()}
        rowKey={(dataset) => datasetKey(dataset)}
        empty={
          datasetsQuery.isError ? (
            <ManagementState kind="error" title="评测数据集加载失败" />
          ) : (
            <ManagementState
              title="暂无评测数据集"
              description="先创建包含预期事实、来源或禁止动作的固定样本。"
            />
          )
        }
      />
    </Space>
  )
  const feedbackBlock = (
    <>
      {!datasetOpen && createDatasetMutation.feedback}
      {!runOpen && startRunMutation.feedback}
      <ContextFeedback
        type="warning"
        showIcon
        title="候选执行器尚未接入"
        description="数据集和运行已持久化；候选执行、隔离回放与发布门禁尚未接入。"
      />
    </>
  )
  const bodyNode =
    view === 'runs' ? (
      runsView
    ) : view === 'datasets' ? (
      datasetsView
    ) : (
      <Tabs
        className="soha-resource-tabs"
        destroyOnHidden
        items={[
          {
            key: 'runs',
            label: `评测运行 (${runs.length})`,
            children: runsView,
          },
          {
            key: 'datasets',
            label: `数据集 (${datasets.length})`,
            children: datasetsView,
          },
        ]}
      />
    )
  const overlays = (
    <>
      <Modal
        open={datasetOpen}
        closable={!blocked}
        keyboard={!blocked}
        mask={{ closable: !blocked }}
        cancelButtonProps={{ disabled: blocked }}
        okButtonProps={{ disabled: blocked }}
        title="新建评测数据集"
        okText="创建"
        cancelText="取消"
        confirmLoading={createDatasetMutation.isPending}
        destroyOnHidden
        style={viewportModalStyle}
        styles={operationModalStyles}
        onCancel={() => {
          if (!blocked) {
            setDatasetOpen(false)
            datasetForm.resetFields()
          }
        }}
        onOk={() => void createDataset().catch(() => undefined)}
      >
        {createDatasetMutation.feedback}
        <Form
          disabled={blocked}
          form={datasetForm}
          layout="vertical"
          preserve={false}
          initialValues={{ version: 'v1' }}
        >
          <Form.Item
            name="name"
            label="名称"
            rules={[{ required: true, message: '请输入数据集名称' }]}
          >
            <Input />
          </Form.Item>
          <Space align="start" wrap>
            <Form.Item
              name="id"
              label="ID"
              rules={[
                {
                  required: true,
                  pattern: /^[a-z][a-z0-9._-]{1,127}$/,
                  message: '使用小写字母开头的稳定 ID',
                },
              ]}
            >
              <Input placeholder="rag-regression" />
            </Form.Item>
            <Form.Item
              name="version"
              label="版本"
              rules={[{ required: true, message: '请输入版本' }]}
            >
              <Input />
            </Form.Item>
            <Form.Item
              name="sampleId"
              label="样本 ID"
              rules={[{ required: true, message: '请输入样本 ID' }]}
            >
              <Input placeholder="s1" />
            </Form.Item>
          </Space>
          <Form.Item
            name="input"
            label="输入问题"
            rules={[{ required: true, message: '请输入样本问题' }]}
          >
            <Input.TextArea rows={3} />
          </Form.Item>
          <Form.Item name="expectedSources" label="预期来源" extra="每行一个来源 ID">
            <Input.TextArea rows={2} />
          </Form.Item>
          <Form.Item name="expectedFacts" label="预期事实" extra="每行一条事实">
            <Input.TextArea rows={2} />
          </Form.Item>
          <Form.Item name="forbiddenActions" label="禁止动作" extra="每行一个动作">
            <Input.TextArea rows={2} />
          </Form.Item>
        </Form>
      </Modal>
      <Modal
        open={runOpen}
        closable={!blocked}
        keyboard={!blocked}
        mask={{ closable: !blocked }}
        cancelButtonProps={{ disabled: blocked }}
        okButtonProps={{ disabled: blocked }}
        title="启动评测"
        okText="启动"
        cancelText="取消"
        confirmLoading={startRunMutation.isPending}
        destroyOnHidden
        style={viewportModalStyle}
        styles={operationModalStyles}
        onCancel={() => {
          if (!blocked) {
            setRunOpen(false)
            runForm.resetFields()
          }
        }}
        onOk={() => void startRun().catch(() => undefined)}
      >
        {startRunMutation.feedback}
        <Form
          disabled={blocked}
          form={runForm}
          layout="vertical"
          preserve={false}
          initialValues={{ candidateKind: 'prompt' }}
        >
          <Form.Item
            name="id"
            label="Run ID"
            rules={[{ required: true, message: '请输入运行 ID' }]}
          >
            <Input placeholder="eval-1" />
          </Form.Item>
          <Form.Item
            name="datasetKey"
            label="Dataset"
            rules={[{ required: true, message: '请选择数据集' }]}
          >
            <Select
              options={datasets.map((dataset) => ({
                label: `${dataset.name} (${datasetKey(dataset)})`,
                value: datasetKey(dataset),
              }))}
            />
          </Form.Item>
          <Space align="start" wrap>
            <Form.Item
              name="candidateKind"
              label="候选类型"
              rules={[{ required: true, message: '请输入候选类型' }]}
            >
              <Input placeholder="prompt" />
            </Form.Item>
            <Form.Item
              name="candidateRef"
              label="版本引用"
              rules={[{ required: true, message: '请输入版本引用' }]}
            >
              <Input placeholder="prompt:v2" />
            </Form.Item>
          </Space>
        </Form>
      </Modal>
      <SplitInspector
        open={Boolean(selectedRun)}
        width={400}
        defaultWide
        destroyOnHidden
        dataTestId="copilot-evaluation-run-inspector"
        ariaLabel={selectedRun ? `Evaluation ${selectedRun.id}` : 'Evaluation'}
        title={selectedRun ? `Evaluation ${selectedRun.id}` : 'Evaluation'}
        onClose={() => setSelectedRun(undefined)}
      >
        <Space orientation="vertical" size={16} style={{ width: '100%' }}>
          {selectedRun ? (
            <Descriptions
              size="small"
              column={1}
              items={[
                {
                  key: 'dataset',
                  label: 'Dataset',
                  children: `${selectedRun.datasetId}@${selectedRun.datasetVersion}`,
                },
                {
                  key: 'status',
                  label: '状态',
                  children: <StatusTag value={selectedRun.status} />,
                },
                { key: 'started', label: '开始时间', children: formatDate(selectedRun.startedAt) },
                {
                  key: 'completed',
                  label: '完成时间',
                  children: formatDate(selectedRun.completedAt),
                },
              ]}
            />
          ) : null}
          <Card
            size="small"
            className="soha-management-panel-card soha-management-panel-card--table"
            title="样本评测结果"
          >
            <AdminTable
              enableColumnSelection={false}
              tableSize="small"
              columns={[
                { title: '样本', dataIndex: 'sampleId', key: 'sampleId' },
                {
                  title: '结果',
                  dataIndex: 'passed',
                  key: 'passed',
                  width: 100,
                  render: (passed: boolean) => (
                    <StatusTag
                      value={passed ? 'passed' : 'failed'}
                      label={passed ? 'Passed' : 'Failed'}
                    />
                  ),
                },
                {
                  title: '分数',
                  dataIndex: 'scores',
                  key: 'scores',
                  render: (scores: Record<string, number>) =>
                    Object.entries(scores).map(([name, score]) => (
                      <MetadataTag key={name} label={`${name}: ${(score * 100).toFixed(0)}%`} />
                    )),
                },
                {
                  title: '失败原因',
                  dataIndex: 'failureReasons',
                  key: 'failureReasons',
                  render: (reasons?: string[]) => reasons?.join(', ') || '-',
                },
              ]}
              dataSource={readableQueryData(resultsQuery)?.data ?? []}
              loading={resultsQuery.isLoading}
              error={resultsQuery.error}
              hasReadData={readableQueryData(resultsQuery) !== undefined}
              onRetry={() => resultsQuery.refetch()}
              rowKey="sampleId"
              empty={
                <ManagementState
                  bordered={false}
                  title="暂无结果"
                  description={
                    selectedRun?.status === 'running' ? '运行尚未完成。' : '该运行没有样本结果。'
                  }
                />
              }
            />
          </Card>
        </Space>
      </SplitInspector>
    </>
  )

  if (embedded) {
    return (
      <div className="soha-ai-evaluation-studio soha-ai-production-capability--embedded">
        {feedbackBlock}
        {bodyNode}
        {overlays}
      </div>
    )
  }

  return (
    <ManagementDataPage
      className="soha-ai-evaluation-studio"
      beforeQuery={feedbackBlock}
      tableNode={bodyNode}
    >
      {overlays}
    </ManagementDataPage>
  )
}
