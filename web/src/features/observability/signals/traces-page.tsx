import { AdminTable } from '@/components/admin-table'
import { AnimatedIcon } from '@/components/animated-icon'
import { ManagementQueryField, ManagementState } from '@/components/management-list'
import { ReadFeedback } from '@/components/request-feedback'
import { SplitInspector } from '@/components/split-card-drawer'
import { StatusTag } from '@/components/status-tag'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { useAIPageContext } from '@/features/copilot'
import { ApiError } from '@/services/api-error'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import { readableQueryData } from '@/utils/query-feedback'
import { tableColumnPresets } from '@/utils/table-columns'
import { formatDateTime } from '@/utils/time'
import type {
  ObservabilityTraceQueryInput,
  ObservabilityTraceSpan,
} from '@opensoha/contracts/gen/ts/sohaapi'
import { useQuery } from '@tanstack/react-query'
import type { TableColumnsType } from 'antd'
import { Button, Card, Descriptions, Form, Input, InputNumber, Space, Typography } from 'antd'
import { memo, useCallback, useEffect, useRef, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { signalSearchParams, traceWaterfallRows } from './model'
import { observabilitySignalQueries } from './queries'
import { SignalQueryForm, SignalState, traceInput, type SignalFilters } from './shared'

const { Text } = Typography

const TraceWaterfall = memo(function TraceWaterfall({
  spans,
  traceId,
}: {
  spans: ObservabilityTraceSpan[]
  traceId: string
}) {
  const rows = traceWaterfallRows(spans, traceId)
  return (
    <div aria-label={`Trace ${traceId} Span 瀑布`} className="soha-trace-waterfall" role="list">
      {rows.map(({ leftPercent, span, widthPercent }) => (
        <div
          aria-label={`${span.service} ${span.operation} ${span.durationMs.toFixed(1)} ms${span.error ? ' 错误' : ' 正常'}`}
          className="soha-trace-waterfall-row"
          key={span.spanId}
          role="listitem"
          tabIndex={0}
        >
          <div className="soha-trace-waterfall-label" title={`${span.service} / ${span.operation}`}>
            <Text strong>{span.service}</Text>
            <Text type="secondary">{span.operation}</Text>
          </div>
          <div className="soha-trace-waterfall-track">
            <div
              className={`soha-trace-waterfall-bar${span.error ? ' is-error' : ''}`}
              style={{ left: `${leftPercent}%`, width: `${widthPercent}%` }}
              title={`${span.durationMs.toFixed(1)} ms`}
            />
          </div>
          <Text className="soha-trace-waterfall-duration" type="secondary">
            {span.durationMs.toFixed(1)} ms
          </Text>
        </div>
      ))}
    </div>
  )
})

export function ObservabilityTracesPage({ embedded = false }: { embedded?: boolean } = {}) {
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const { clusterId, namespace } = usePlatformScopeStore()
  const requestedClusterId = searchParams.get('cluster') || clusterId
  const requestedNamespace = searchParams.get('namespace') || namespace
  const [form] = Form.useForm<SignalFilters>()
  const [request, setRequest] = useState<ObservabilityTraceQueryInput>()
  const [inspectedSpan, setInspectedSpan] = useState<ObservabilityTraceSpan | null>(null)
  const traces = useQuery(observabilitySignalQueries.traces(request))
  const result = readableQueryData(traces)
  const runTraces = useCallback(
    (input: ObservabilityTraceQueryInput) => {
      setInspectedSpan(null)
      if (request && JSON.stringify(input) === JSON.stringify(request)) void traces.refetch()
      else setRequest(input)
    },
    [request, traces.refetch],
  )
  const openCorrelatedLogs = useCallback(
    (span: ObservabilityTraceSpan) => {
      const next = signalSearchParams(searchParams, {
        signal: undefined,
        compare: undefined,
        dataSourceId: undefined,
        metricKey: undefined,
        minDurationMs: undefined,
        limit: undefined,
        traceId: span.traceId,
        spanId: span.spanId,
      })
      navigate(`/monitoring-workbench/logs?${next.toString()}`)
    },
    [navigate, searchParams],
  )
  const appliedSearch = useRef<string | null>(null)
  const columns: TableColumnsType<ObservabilityTraceSpan> = [
    {
      title: '开始时间',
      dataIndex: 'startTime',
      key: 'startTime',
      width: 170,
      render: (value: string) => formatDateTime(value),
    },
    { title: '服务', dataIndex: 'service', key: 'service', width: 180 },
    { title: '操作', dataIndex: 'operation', key: 'operation' },
    {
      title: '耗时',
      dataIndex: 'durationMs',
      key: 'durationMs',
      width: 110,
      render: (value: number) => `${value.toFixed(1)} ms`,
    },
    {
      title: '状态',
      dataIndex: 'error',
      key: 'error',
      width: 90,
      render: (value: boolean) => (
        <StatusTag label={value ? '错误' : '正常'} value={value ? 'error' : 'normal'} />
      ),
    },
    {
      ...tableColumnPresets.action,
      title: '操作',
      render: (_, span) => (
        <TableRowActionMenu
          targetLabel={`${span.service} ${span.operation}`}
          items={[
            {
              key: 'inspect',
              label: '在分栏查看 Span',
              icon: <AnimatedIcon name="eye" />,
              onClick: () => setInspectedSpan(span),
            },
            {
              key: 'logs',
              label: '查看关联日志',
              icon: <AnimatedIcon name="file-search" />,
              onClick: () => openCorrelatedLogs(span),
            },
          ]}
        />
      ),
    },
  ]
  useAIPageContext(
    {
      sourceWorkbench: 'monitoring',
      sourceTitle: '链路调查',
      entityKind: 'monitoring.signal.traces',
      entityName: searchParams.get('traceId') || searchParams.get('service') || '链路',
      clusterId: requestedClusterId || undefined,
      namespace: requestedNamespace || undefined,
      service: searchParams.get('service') || undefined,
      workload: searchParams.get('workload') || undefined,
      visibleFilters: {
        dataSourceId: searchParams.get('dataSourceId') || undefined,
        traceId: searchParams.get('traceId') || undefined,
        minDurationMs: searchParams.get('minDurationMs') || undefined,
        limit: searchParams.get('limit') || undefined,
        timeFrom: searchParams.get('from') || undefined,
        timeTo: searchParams.get('to') || undefined,
      },
      pinnedData: result
        ? { serviceCount: result.services.length, spanCount: result.spans.length }
        : undefined,
      promptHint: '分析当前 Trace 的慢 Span、错误路径和关联日志，并给出可打开的证据。',
    },
    !embedded,
  )

  useEffect(() => {
    const signature = searchParams.toString()
    if (appliedSearch.current === signature) return
    appliedSearch.current = signature
    const from = Date.parse(searchParams.get('from') ?? '')
    const to = Date.parse(searchParams.get('to') ?? '')
    if (
      !searchParams.get('traceId') ||
      !Number.isFinite(from) ||
      !Number.isFinite(to) ||
      from >= to
    ) {
      setInspectedSpan(null)
      setRequest(undefined)
      return
    }
    const values: SignalFilters = {
      ...form.getFieldsValue(true),
      traceId: searchParams.get('traceId') ?? undefined,
      minDurationMs: Number(searchParams.get('minDurationMs') || 0),
      limit: Number(searchParams.get('limit') || 100),
      dataSourceId: searchParams.get('dataSourceId') ?? undefined,
      service: searchParams.get('service') ?? undefined,
      workload: searchParams.get('workload') ?? undefined,
      timeFrom: searchParams.get('from') ?? undefined,
      timeTo: searchParams.get('to') ?? undefined,
    }
    form.setFieldsValue(values)
    setRequest(traceInput(values, requestedClusterId, requestedNamespace))
  }, [form, requestedClusterId, requestedNamespace, searchParams])

  return (
    <div className={`${embedded ? '' : 'soha-page '}soha-signal-page`}>
      <SignalQueryForm
        form={form}
        initialValues={{
          dataSourceId: searchParams.get('dataSourceId') ?? undefined,
          service: searchParams.get('service') ?? undefined,
          traceId: searchParams.get('traceId') ?? undefined,
          workload: searchParams.get('workload') ?? undefined,
          timeFrom: searchParams.get('from') ?? undefined,
          timeTo: searchParams.get('to') ?? undefined,
        }}
        loading={traces.isFetching}
        submitLabel="查询链路"
        onFinish={(values) => {
          const input = traceInput(values, requestedClusterId, requestedNamespace)
          const next = signalSearchParams(searchParams, {
            dataSourceId: input.dataSourceId,
            cluster: requestedClusterId,
            namespace: requestedNamespace,
            service: values.service,
            workload: values.workload,
            traceId: values.traceId,
            from: input.timeFrom,
            to: input.timeTo,
          })
          appliedSearch.current = next.toString()
          setSearchParams(next, { replace: true })
          runTraces(input)
        }}
      >
        <ManagementQueryField width={240} label="Trace ID" name="traceId">
          <Input allowClear placeholder="精确 Trace ID" />
        </ManagementQueryField>
        <ManagementQueryField width={240} label="最小耗时 (ms)" name="minDurationMs">
          <InputNumber min={0} max={3_600_000} step={100} style={{ width: '100%' }} />
        </ManagementQueryField>
        <ManagementQueryField width={240} label="最大 Span" name="limit">
          <InputNumber min={1} max={500} style={{ width: '100%' }} />
        </ManagementQueryField>
      </SignalQueryForm>
      <ReadFeedback label="链路查询" query={traces} />
      {traces.error instanceof ApiError && traces.error.status === 404 ? (
        <Text type="secondary">请确认链路查询 Provider 和链接指定的数据源仍可用。</Text>
      ) : null}
      {request ? (
        <Text type="secondary">
          查询范围：
          {[
            request.dataSourceId,
            request.scope?.clusterId,
            request.scope?.namespace,
            request.scope?.service,
          ]
            .filter(Boolean)
            .join(' / ') || '默认来源'}{' '}
          · {formatDateTime(request.timeFrom)} — {formatDateTime(request.timeTo)}
        </Text>
      ) : null}
      {request ? (
        <SignalState error={null} idle={false} loading={traces.isFetching && !result} />
      ) : (
        <ManagementState
          bordered={false}
          compact
          description="设置范围后开始查询。OpenTelemetry 负责采集与导出，链路查询需要可用的查询 Provider。"
        />
      )}
      {result ? (
        <AdminTable
          enableDensity
          refreshing={traces.isFetching}
          onRefresh={() => {
            if (request) void traces.refetch()
          }}
          columnSettingIconOnly
          columnSettingPlacement="header"
          columns={columns}
          dataSource={result.spans}
          empty={<ManagementState bordered={false} compact description="当前范围暂无链路" />}
          expandedRowRender={(span: ObservabilityTraceSpan) => (
            <div className="soha-trace-expanded">
              <Text code>Trace {span.traceId}</Text>
              <TraceWaterfall spans={result.spans} traceId={span.traceId} />
            </div>
          )}
          pagination={false}
          rowKey={(span) => `${span.traceId}:${span.spanId}`}
          shellClassName="soha-management-table-shell"
          scroll={{ x: 'max-content' }}
        />
      ) : null}
      <SplitInspector
        dataTestId="observability-trace-inspector"
        defaultWide
        destroyOnHidden
        extra={
          inspectedSpan ? (
            <Button
              size="small"
              icon={<AnimatedIcon name="file-search" />}
              onClick={() => openCorrelatedLogs(inspectedSpan)}
            >
              关联日志
            </Button>
          ) : undefined
        }
        onClose={() => setInspectedSpan(null)}
        open={Boolean(inspectedSpan)}
        title={inspectedSpan ? `${inspectedSpan.service} · ${inspectedSpan.operation}` : 'Span 详情'}
        width={400}
      >
        {inspectedSpan ? (
          <Space orientation="vertical" size={12} style={{ width: '100%' }}>
            <Descriptions
              bordered
              column={1}
              size="small"
              items={[
                {
                  key: 'traceId',
                  label: 'Trace ID',
                  children: (
                    <Text code copyable>
                      {inspectedSpan.traceId}
                    </Text>
                  ),
                },
                {
                  key: 'spanId',
                  label: 'Span ID',
                  children: (
                    <Text code copyable>
                      {inspectedSpan.spanId}
                    </Text>
                  ),
                },
                {
                  key: 'parentSpanId',
                  label: 'Parent Span ID',
                  children: inspectedSpan.parentSpanId ? (
                    <Text code>{inspectedSpan.parentSpanId}</Text>
                  ) : (
                    '-'
                  ),
                },
                { key: 'service', label: '服务', children: inspectedSpan.service || '-' },
                { key: 'operation', label: '操作', children: inspectedSpan.operation || '-' },
                {
                  key: 'startTime',
                  label: '开始时间',
                  children: formatDateTime(inspectedSpan.startTime),
                },
                {
                  key: 'durationMs',
                  label: '耗时',
                  children: `${inspectedSpan.durationMs.toFixed(1)} ms`,
                },
                {
                  key: 'error',
                  label: '状态',
                  children: (
                    <StatusTag
                      label={inspectedSpan.error ? '错误' : '正常'}
                      value={inspectedSpan.error ? 'error' : 'normal'}
                    />
                  ),
                },
                ...(request
                  ? [
                      {
                        key: 'window',
                        label: '查询窗口',
                        children: `${formatDateTime(request.timeFrom)} — ${formatDateTime(request.timeTo)}`,
                      },
                    ]
                  : []),
              ]}
            />
            <Card size="small" title="Span 标签">
              {Object.entries(inspectedSpan.tags ?? {}).length > 0 ? (
                <Descriptions
                  bordered
                  column={1}
                  size="small"
                  items={Object.entries(inspectedSpan.tags ?? {}).map(([key, value]) => ({
                    key,
                    label: key,
                    children: String(value),
                  }))}
                />
              ) : (
                <Text type="secondary">暂无标签</Text>
              )}
            </Card>
            <Card size="small" title="同 Trace 瀑布">
              <div className="soha-trace-inspector-waterfall">
                <TraceWaterfall
                  spans={result?.spans ?? [inspectedSpan]}
                  traceId={inspectedSpan.traceId}
                />
              </div>
            </Card>
          </Space>
        ) : null}
      </SplitInspector>
    </div>
  )
}
