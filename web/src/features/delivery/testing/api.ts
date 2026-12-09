import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from '@/services/api-client'
import type { ApiResponse } from '@/types'
import type {
  DeliveryChecklistItem,
  DeliveryChecklistResult,
  DeliveryGovernanceTestPlanStatus,
  DeliveryManualChecklistSubmission,
  DeliveryObservedTargetProof,
  DeliveryResolvedEndpoint,
  DeliveryTargetProofSnapshot,
  DeliveryTestEndpointPreview,
  DeliveryTestEndpointPreviewRequest,
  DeliveryTestFailureSample,
  DeliveryTestGovernanceEntry,
  DeliveryTestPassThreshold,
  DeliveryTestPlan,
  DeliveryTestPlanInput,
  DeliveryTestReportIngestionInput,
  DeliveryTestRun,
  DeliveryTestRunTriggerInput,
} from '@opensoha/contracts/gen/ts/sohaapi'

export type {
  DeliveryChecklistItem,
  DeliveryChecklistResult,
  DeliveryGovernanceTestPlanStatus,
  DeliveryManualChecklistSubmission,
  DeliveryObservedTargetProof,
  DeliveryResolvedEndpoint,
  DeliveryTargetProofSnapshot,
  DeliveryTestEndpointPreview,
  DeliveryTestEndpointPreviewRequest,
  DeliveryTestFailureSample,
  DeliveryTestGovernanceEntry,
  DeliveryTestPassThreshold,
  DeliveryTestPlan,
  DeliveryTestPlanInput,
  DeliveryTestReportIngestionInput,
  DeliveryTestRun,
  DeliveryTestRunTriggerInput,
}

export interface DeliveryTestPlanListParams {
  applicationId?: string
  serviceId?: string
  testKind?: string
  enabled?: boolean
  limit?: number
  offset?: number
}

export interface DeliveryTestRunListParams {
  applicationId?: string
  applicationEnvironmentId?: string
  serviceId?: string
  testPlanId?: string
  releaseBundleId?: string
  verdictScope?: string
  status?: string
  limit?: number
  offset?: number
}

export interface DeliveryTestGovernanceParams {
  applicationId?: string
  applicationEnvironmentId?: string
  releaseBundleId?: string
  limit?: number
}

export const TEST_KIND_LABELS: Record<string, string> = {
  unit: '单元测试',
  api: '接口测试',
  ui: 'UI 测试',
  e2e: '端到端',
  smoke: '冒烟测试',
  performance: '性能测试',
  security: '安全扫描',
  manual_checklist: '人工核验',
}

export const EXECUTION_MODE_LABELS: Record<string, string> = {
  ci_agent_runner: 'Agent Runner',
  k8s_job_runner: 'K8s Job Runner',
  manual: '人工核验',
}

export const REPORT_FORMAT_LABELS: Record<string, string> = {
  junit_xml: 'JUnit XML',
  soha_json: 'Soha JSON',
  allure_dir: 'Allure 归档',
  html_file: 'HTML 报告',
  none: '无报告文件',
}

export const INVALIDATION_REASON_LABELS: Record<string, string> = {
  observed_version_mismatch: '环境实测版本与候选版本包不一致，仅可用于排障，不可用于生产晋级',
  target_redeployed_during_run: '测试运行期间目标环境发生重新部署，结果已降级为仅排障',
  reference_switched_during_run: '测试运行期间跨环境引用发生切换，结果已降级为仅排障',
  canary_mixed_traffic: '测试运行期间检测到多版本灰度混跑，结果已降级为仅排障',
  standalone_without_target_proof: '缺少完整的实测目标版本证明（独立调试运行），不可直接放行生产晋级',
  report_parse_failed: '测试报告解析失败',
  threshold_not_met: '未达到测试计划通过阈值',
  no_executed_cases: '测试报告无有效执行用例（零用例或全部跳过），不可用于生产晋级',
  manual_report_import_only: '手工直接导入报告正文仅可用于排障，晋级须由受控 Runner 任务完成',
  manual_submitter_matches_approver: '人工核验提交人与发布审批人为同一主体，需独立审批',
}

export function formatInvalidationReason(reason?: string): string {
  if (!reason) return ''
  return INVALIDATION_REASON_LABELS[reason] ?? reason
}

export function sanitizeReturnTo(raw?: string | null): string | undefined {
  const value = (raw ?? '').trim()
  if (!value.startsWith('/applications/') || value.startsWith('//') || value.includes('\\')) {
    return undefined
  }
  return value
}

export function buildReturnToPath(params: {
  applicationId: string
  applicationEnvironmentId?: string
  serviceId?: string
  serviceTab?: string
  releaseBundleId?: string
}): string {
  const search = new URLSearchParams({ tab: 'services' })
  if (params.applicationEnvironmentId) {
    search.set('applicationEnvironmentId', params.applicationEnvironmentId)
  }
  if (params.serviceId) search.set('serviceId', params.serviceId)
  if (params.serviceTab) search.set('serviceTab', params.serviceTab)
  if (params.releaseBundleId) search.set('releaseBundleId', params.releaseBundleId)
  return `/applications/${encodeURIComponent(params.applicationId)}?${search.toString()}`
}

function buildQuery(params?: Record<string, string | number | boolean | undefined>): string {
  if (!params) return ''
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === '') continue
    search.set(key, String(value))
  }
  const encoded = search.toString()
  return encoded ? `?${encoded}` : ''
}

export const deliveryTestApi = {
  listPlans: (params?: DeliveryTestPlanListParams, signal?: AbortSignal) =>
    api
      .get<ApiResponse<DeliveryTestPlan[]>>(
        `/delivery/test-plans${buildQuery(params as Record<string, string | number | boolean | undefined>)}`,
        { signal },
      )
      .then((res) => res.data ?? []),
  getPlan: (id: string, signal?: AbortSignal) =>
    api
      .get<ApiResponse<DeliveryTestPlan>>(`/delivery/test-plans/${encodeURIComponent(id)}`, {
        signal,
      })
      .then((res) => res.data),
  createPlan: (input: DeliveryTestPlanInput) =>
    api.post<ApiResponse<DeliveryTestPlan>>('/delivery/test-plans', input).then((res) => res.data),
  updatePlan: (id: string, input: DeliveryTestPlanInput) =>
    api
      .put<ApiResponse<DeliveryTestPlan>>(`/delivery/test-plans/${encodeURIComponent(id)}`, input)
      .then((res) => res.data),
  deletePlan: (id: string) =>
    api.delete<void>(`/delivery/test-plans/${encodeURIComponent(id)}`),
  previewEndpoints: (planId: string, input: DeliveryTestEndpointPreviewRequest) =>
    api
      .post<ApiResponse<DeliveryTestEndpointPreview>>(
        `/delivery/test-plans/${encodeURIComponent(planId)}/endpoint-preview`,
        input,
      )
      .then((res) => res.data),
  triggerRun: (planId: string, input: DeliveryTestRunTriggerInput) =>
    api
      .post<ApiResponse<DeliveryTestRun>>(
        `/delivery/test-plans/${encodeURIComponent(planId)}/runs`,
        input,
      )
      .then((res) => res.data),
  listRuns: (params?: DeliveryTestRunListParams, signal?: AbortSignal) =>
    api
      .get<ApiResponse<DeliveryTestRun[]>>(
        `/delivery/test-runs${buildQuery(params as Record<string, string | number | boolean | undefined>)}`,
        { signal },
      )
      .then((res) => res.data ?? []),
  getRun: (id: string, signal?: AbortSignal) =>
    api
      .get<ApiResponse<DeliveryTestRun>>(`/delivery/test-runs/${encodeURIComponent(id)}`, {
        signal,
      })
      .then((res) => res.data),
  submitManualResult: (runId: string, input: DeliveryManualChecklistSubmission) =>
    api
      .post<ApiResponse<DeliveryTestRun>>(
        `/delivery/test-runs/${encodeURIComponent(runId)}/manual-result`,
        input,
      )
      .then((res) => res.data),
  ingestReport: (runId: string, input: DeliveryTestReportIngestionInput) =>
    api
      .post<ApiResponse<DeliveryTestRun>>(
        `/delivery/test-runs/${encodeURIComponent(runId)}/report`,
        input,
      )
      .then((res) => res.data),
  reportPreviewUrl: (runId: string) =>
    `/api/v1/delivery/test-runs/${encodeURIComponent(runId)}/report/preview`,
  listGovernance: (params?: DeliveryTestGovernanceParams, signal?: AbortSignal) =>
    api
      .get<ApiResponse<DeliveryTestGovernanceEntry[]>>(
        `/delivery/test-governance${buildQuery(params as Record<string, string | number | boolean | undefined>)}`,
        { signal },
      )
      .then((res) => res.data ?? []),
}

export const deliveryTestKeys = {
  all: ['delivery', 'testing'] as const,
  plans: (params?: DeliveryTestPlanListParams) => ['delivery', 'testing', 'plans', params ?? {}] as const,
  runs: (params?: DeliveryTestRunListParams) => ['delivery', 'testing', 'runs', params ?? {}] as const,
  run: (id: string) => ['delivery', 'testing', 'run', id] as const,
  governance: (params?: DeliveryTestGovernanceParams) =>
    ['delivery', 'testing', 'governance', params ?? {}] as const,
}

export const deliveryTestQueries = {
  plans: (params?: DeliveryTestPlanListParams, enabled = true) =>
    queryOptions({
      queryKey: deliveryTestKeys.plans(params),
      queryFn: ({ signal }) => deliveryTestApi.listPlans(params, signal),
      enabled,
    }),
  runs: (params?: DeliveryTestRunListParams, enabled = true) =>
    queryOptions({
      queryKey: deliveryTestKeys.runs(params),
      queryFn: ({ signal }) => deliveryTestApi.listRuns(params, signal),
      enabled,
    }),
  run: (id: string, enabled = true) =>
    queryOptions({
      queryKey: deliveryTestKeys.run(id),
      queryFn: ({ signal }) => deliveryTestApi.getRun(id, signal),
      enabled: enabled && Boolean(id),
    }),
  governance: (params?: DeliveryTestGovernanceParams, enabled = true) =>
    queryOptions({
      queryKey: deliveryTestKeys.governance(params),
      queryFn: ({ signal }) => deliveryTestApi.listGovernance(params, signal),
      enabled,
    }),
}

export function invalidateDeliveryTesting(queryClient: QueryClient) {
  return queryClient.invalidateQueries({ queryKey: deliveryTestKeys.all })
}
