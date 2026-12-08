import { z } from 'zod'

import type {
  WorkbenchAdapter,
  WorkbenchDataSource,
  WorkbenchSessionScope,
  WorkbenchSessionToolset,
  WorkbenchSkill,
} from './types'

export interface WorkbenchRolePreset {
  id: 'auto' | 'k8s-readonly' | 'delivery' | 'knowledge' | 'governance'
  label: string
  description: string
  skillIds: string[]
  useRecommendedAdapters?: boolean
}

export const WORKBENCH_ROLE_PRESETS: readonly WorkbenchRolePreset[] = [
  {
    id: 'auto',
    label: '自动匹配（默认）',
    description: '按提问意图与权限自动匹配已启用技能和工具，无需手动配置。',
    skillIds: [],
  },
  {
    id: 'k8s-readonly',
    label: 'K8s 只读排障',
    description: '聚焦集群状态、Pod 日志与可观测指标排查。',
    skillIds: ['k8s-sre', 'observability', 'compute-sre'],
    useRecommendedAdapters: true,
  },
  {
    id: 'delivery',
    label: '应用发布与交付',
    description: '聚焦构建测试、应用托管发布与故障交接。',
    skillIds: ['delivery-developer', 'delivery-tester', 'app-hosting-publisher', 'incident-handoff'],
  },
  {
    id: 'knowledge',
    label: '知识库与文档',
    description: '聚焦知识库检索、文档整理与 RAG 质量验证。',
    skillIds: ['knowledge-researcher', 'knowledge-curator', 'rag-quality-engineer'],
  },
  {
    id: 'governance',
    label: '安全与治理审计',
    description: '聚焦网关策略、安全变更与网络访问审计。',
    skillIds: ['gateway-governance', 'security-change', 'network-access-operator'],
  },
]

export function resolveRolePresetToolset(
  presetId: WorkbenchRolePreset['id'],
  skills: WorkbenchSkill[],
  adapters: WorkbenchAdapter[],
  dataSources: WorkbenchDataSource[],
): { enabledSkillIds: string[]; enabledAdapterIds: string[] } {
  const preset = WORKBENCH_ROLE_PRESETS.find((item) => item.id === presetId)
  if (!preset || preset.id === 'auto') {
    return { enabledSkillIds: [], enabledAdapterIds: [] }
  }
  const enabledSkillIdSet = new Set(skills.filter((item) => item.enabled).map((item) => item.id))
  const matchedSkillIds = preset.skillIds.filter((id) => enabledSkillIdSet.has(id))
  const enabledAdapterIds = preset.useRecommendedAdapters
    ? recommendedAdapterIds(adapters, dataSources)
    : []
  return {
    enabledSkillIds: matchedSkillIds,
    enabledAdapterIds,
  }
}

export function detectActiveRolePresetId(
  selectedSkillIds: string[],
  selectedAdapterIds: string[],
  disabledToolNames: string[],
  budgetOverrides: Record<string, number>,
  scopeOverrides: Partial<WorkbenchSessionScope>,
  skills: WorkbenchSkill[],
): WorkbenchRolePreset['id'] | 'custom' {
  const hasAdvanced =
    disabledToolNames.length > 0 ||
    countObjectKeys(budgetOverrides) > 0 ||
    countObjectKeys(scopeOverrides as Record<string, unknown>) > 0
  if (selectedSkillIds.length === 0 && selectedAdapterIds.length === 0 && !hasAdvanced) {
    return 'auto'
  }
  if (hasAdvanced) return 'custom'
  const enabledSkillIdSet = new Set(skills.filter((item) => item.enabled).map((item) => item.id))
  const currentSet = new Set(selectedSkillIds)
  for (const preset of WORKBENCH_ROLE_PRESETS) {
    if (preset.id === 'auto') continue
    const expected = preset.skillIds.filter((id) => enabledSkillIdSet.has(id))
    if (
      expected.length > 0 &&
      expected.length === currentSet.size &&
      expected.every((id) => currentSet.has(id))
    ) {
      return preset.id
    }
  }
  return 'custom'
}

export const DEFAULT_RECOMMENDED_ADAPTER_IDS = [
  'platform-native.v1',
  'logs.v1',
  'metrics.v1',
  'traces.v1',
]

export const TOOLSET_BUDGET_FIELDS = [
  {
    key: 'timeoutSeconds',
    label: 'Timeout Seconds',
    suffix: 's',
    description: '单次分析工具运行超时。',
  },
  {
    key: 'maxEvidenceItems',
    label: 'Max Evidence Items',
    suffix: 'items',
    description: '进入分析工件的证据数量上限。',
  },
  {
    key: 'maxQueries',
    label: 'Max Queries',
    suffix: 'queries',
    description: '预留给后续多工具编排的查询次数预算。',
  },
  {
    key: 'maxLogBytes',
    label: 'Max Log Bytes',
    suffix: 'bytes',
    description: '预留给日志工具的读取字节预算。',
  },
] as const

const toolsetStringListSchema = z.array(z.string().trim().min(1))
const toolsetBudgetOverridesSchema = z
  .object({
    timeoutSeconds: z.number().positive().finite().optional(),
    maxEvidenceItems: z.number().positive().finite().optional(),
    maxQueries: z.number().positive().finite().optional(),
    maxLogBytes: z.number().positive().finite().optional(),
  })
  .strict()
const toolsetScopeOverridesSchema = z
  .object({
    clusterId: z.string().trim().min(1).optional(),
    namespace: z.string().trim().min(1).optional(),
    workload: z.string().trim().min(1).optional(),
    service: z.string().trim().min(1).optional(),
    alertId: z.string().trim().min(1).optional(),
    timeRangeMinutes: z.number().positive().finite().optional(),
  })
  .strict()
const workbenchToolsetPayloadSchema = z
  .object({
    enabledAdapterIds: toolsetStringListSchema,
    enabledSkillIds: toolsetStringListSchema,
    disabledToolNames: toolsetStringListSchema,
    budgetOverrides: toolsetBudgetOverridesSchema,
    scopeOverrides: toolsetScopeOverridesSchema,
  })
  .strict()

export function validateWorkbenchToolsetPayload(
  toolset: WorkbenchSessionToolset,
): WorkbenchSessionToolset {
  return workbenchToolsetPayloadSchema.parse(toolset)
}

export function numberRecord(value?: Record<string, unknown>) {
  const out: Record<string, number> = {}
  Object.entries(value ?? {}).forEach(([key, raw]) => {
    const numberValue = Number(raw)
    if (Number.isFinite(numberValue) && numberValue > 0) {
      out[key] = numberValue
    }
  })
  return out
}

export function scopeOverrideState(value?: Record<string, unknown>) {
  const out: Partial<WorkbenchSessionScope> = {}
  const clusterId = String(value?.clusterId ?? '').trim()
  const namespace = String(value?.namespace ?? '').trim()
  const workload = String(value?.workload ?? '').trim()
  const service = String(value?.service ?? '').trim()
  const alertId = String(value?.alertId ?? '').trim()
  const timeRangeMinutes = Number(value?.timeRangeMinutes)
  if (clusterId) out.clusterId = clusterId
  if (namespace) out.namespace = namespace
  if (workload) out.workload = workload
  if (service) out.service = service
  if (alertId) out.alertId = alertId
  if (Number.isFinite(timeRangeMinutes) && timeRangeMinutes > 0)
    out.timeRangeMinutes = timeRangeMinutes
  return out
}

export function pruneEmptyStringList(items: string[]) {
  return [...new Set(items.map((item) => item.trim()).filter(Boolean))]
}

export function qualifiedToolName(adapterId: string, toolName: string) {
  return `${adapterId}.${toolName}`
}

function isQualifiedToolName(value: string, adapters: WorkbenchAdapter[]) {
  return adapters.some((adapter) => value.startsWith(`${adapter.id}.`))
}

export function canonicalDisabledToolNames(values: string[], adapters: WorkbenchAdapter[]) {
  return pruneEmptyStringList(values).map((value) => {
    if (isQualifiedToolName(value, adapters)) return value
    const matches = adapters.filter((adapter) =>
      (adapter.tools ?? []).some((tool) => tool.name === value),
    )
    return matches.length === 1 ? qualifiedToolName(matches[0].id, value) : value
  })
}

export function buildDisabledToolOptions(adapters: WorkbenchAdapter[]) {
  return adapters.flatMap((adapter) =>
    (adapter.tools ?? []).map((tool) => ({
      value: qualifiedToolName(adapter.id, tool.name),
      label: `${adapter.name} / ${tool.name}`,
    })),
  )
}

export function recommendedAdapterIds(
  adapters: WorkbenchAdapter[],
  dataSources: WorkbenchDataSource[],
) {
  const registered = new Set(adapters.map((item) => item.id))
  const enabledAdapterSet = new Set(
    dataSources.filter((item) => item.enabled && item.mcpAdapter).map((item) => item.mcpAdapter),
  )
  const fromDataSources = [...enabledAdapterSet]
  const platformNative = registered.has('platform-native.v1') ? ['platform-native.v1'] : []
  return pruneEmptyStringList([
    ...platformNative,
    ...fromDataSources,
    ...DEFAULT_RECOMMENDED_ADAPTER_IDS.filter(
      (item) =>
        item !== 'platform-native.v1' && registered.has(item) && enabledAdapterSet.has(item),
    ),
  ])
}

export function cleanToolsetPayload(toolset: WorkbenchSessionToolset): WorkbenchSessionToolset {
  const budgetOverrides = numberRecord(toolset.budgetOverrides)
  const scopeOverrides = scopeOverrideState(toolset.scopeOverrides)
  return validateWorkbenchToolsetPayload({
    enabledAdapterIds: pruneEmptyStringList(toolset.enabledAdapterIds ?? []),
    enabledSkillIds: pruneEmptyStringList(toolset.enabledSkillIds ?? []),
    disabledToolNames: pruneEmptyStringList(toolset.disabledToolNames ?? []),
    budgetOverrides,
    scopeOverrides,
  })
}

export function countObjectKeys(value?: Record<string, unknown>) {
  return Object.keys(value ?? {}).filter((key) => {
    const raw = value?.[key]
    return raw !== undefined && raw !== null && String(raw).trim() !== ''
  }).length
}
