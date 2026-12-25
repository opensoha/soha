import type {
  RuntimeConfigApplyMode,
  RuntimeConfigChange,
  RuntimeConfigItem,
  RuntimeConfigValue,
} from './types'

export interface RuntimeConfigEnumOption {
  value: string
  label: string
}

export const ENUM_OPTIONS_BY_KEY: Readonly<Record<string, readonly RuntimeConfigEnumOption[]>> = {
  'logger.level': [
    { value: 'debug', label: 'debug · 调试日志' },
    { value: 'info', label: 'info · 标准信息' },
    { value: 'warn', label: 'warn · 警告' },
    { value: 'error', label: 'error · 错误' },
  ],
  'kubernetes.read_cache_mode': [
    { value: 'informer', label: 'informer · 使用 Informer 本地缓存（推荐）' },
    { value: 'live', label: 'live · 直连 Kubernetes API Server' },
  ],
}

export const HIGH_RISK_CONFIG_KEYS: Readonly<Record<string, string>> = {
  'ai_gateway.relay.allow_private_upstream_hosts':
    '允许模型中继访问内网 / 保留 / Fake-IP 地址（如 198.18.0.0/15），请确认已隔离内网敏感目标以防 SSRF。',
  'ai_gateway.relay.allow_insecure_upstream_http':
    '允许配置非 HTTPS 的明文模型上游地址，仅限完全隔离的受信任内网环境使用。',
  'plugins.companion.allow_live2d':
    '启用 Live2D 运行时需确认已完成 Cubism SDK 与模型授权合规确认，且需重启生效。',
  'auth.login_verification.slider_enabled':
    '关闭登录滑块人机验证将降低账号口令接口的防暴力破解与自动化撞库防护能力。',
  'auth.login.auto_redirect_single_provider':
    '开启后，当仅启用一个第三方 IM/SSO 登录源时访问 /login 会自动跳转至该登录源；管理员可通过 /login?local=1 进入本地紧急登录。',
}

export const CATEGORY_ORDER = [
  '系统',
  '模块',
  '计算资源',
  'AI 特性',
  'AI Gateway',
  '登录与 CLI',
  '任务调度',
  '执行任务',
  '虚拟化',
  '插件与伴侣',
  '连接',
  '内网工作台 · 设备通信',
] as const

export const CATEGORY_META: Readonly<Record<string, { title: string; description: string }>> = {
  系统: {
    title: '系统基础设置',
    description: '外部访问地址、动态日志级别、Kubernetes 读取缓存与 API 文档路由等核心全局配置。',
  },
  模块: {
    title: '功能模块开关',
    description: '控制门户工作台、观测、计算资源、交付与网关等一级模块的启停与导航可见性。',
  },
  计算资源: {
    title: '计算资源工作台',
    description: '统一管理容器运行时（Docker）与虚拟化资源工作台开关及联动状态。',
  },
  'AI 特性': {
    title: 'AI 工作台细分特性',
    description:
      '控制对话助手、长期记忆、知识图谱、评测门禁与多智能体等子能力，受 AI 工作台主开关约束。',
  },
  'AI Gateway': {
    title: 'AI Gateway 模型中继',
    description: '热重配模型中继开关、私有上游/Fake-IP 策略、超时窗口、流式 Usage 与健康检查周期。',
  },
  '登录与 CLI': {
    title: '认证会话与 CLI 登录',
    description:
      '登录滑块验证、JWT Token 生命周期，以及 Soha CLI v2 浏览器 PKCE / 设备码授权、空闲回收与频率限流。',
  },
  任务调度: {
    title: '后台 Worker 与并发配额',
    description: '工作流并行度、集群同步并发、AI 巡检并发与告警批量写入大小。',
  },
  执行任务: {
    title: '执行任务容器与构建器',
    description:
      'Kubernetes 执行 Job 默认集群、命名空间、容器镜像、TTL 与 Buildpacks Runner 地址。',
  },
  虚拟化: {
    title: '虚拟化资产同步',
    description: '虚拟机/宿主机启动同步开关、后台轮询周期与并发同步数。',
  },
  插件与伴侣: {
    title: '插件市场与桌面伴侣',
    description: '插件市场源地址、仓库允许域名白名单，以及伴侣资产包大小、签名校验与 Live2D 策略。',
  },
  连接: {
    title: '外部文档与 MCP 连接',
    description: '外部文档站跳转地址与 MCP / Agent 工具默认请求超时。',
  },
  '内网工作台 · 设备通信': {
    title: '内网设备心跳与配置轮询',
    description: 'App 与网络网关向控制面上报心跳与拉取配置的基础周期。',
  },
}

export interface CategoryOverviewSummary {
  total: number
  overridden: number
  changed: number
  pendingRestart: number
}

export interface RuntimeConfigOverviewSummary {
  total: number
  overridden: number
  changed: number
  pendingRestart: number
  locked: number
  byCategory: Record<string, CategoryOverviewSummary>
}

export function isHighRiskChange(key: string, targetValue: RuntimeConfigValue | undefined) {
  if (!(key in HIGH_RISK_CONFIG_KEYS)) return false
  if (key === 'auth.login_verification.slider_enabled') {
    return targetValue === false
  }
  return Boolean(targetValue)
}

export function orderCategories(categories: Iterable<string>): string[] {
  const rank = new Map<string, number>(CATEGORY_ORDER.map((cat, index) => [cat, index]))
  return Array.from(new Set(categories)).sort((left, right) => {
    const leftRank = rank.get(left)
    const rightRank = rank.get(right)
    if (leftRank !== undefined && rightRank !== undefined) return leftRank - rightRank
    if (leftRank !== undefined) return -1
    if (rightRank !== undefined) return 1
    return left.localeCompare(right, 'zh-CN')
  })
}

function valuesEqual(left: RuntimeConfigValue | undefined, right: RuntimeConfigValue | undefined) {
  return JSON.stringify(left) === JSON.stringify(right)
}

export function buildRuntimeConfigChanges(
  draft: Record<string, RuntimeConfigValue>,
  resetKeys: ReadonlySet<string>,
  items: RuntimeConfigItem[],
): RuntimeConfigChange[] {
  const itemByKey = new Map(items.map((item) => [item.key, item]))
  const valueChanges = Object.entries(draft)
    .filter(
      ([key, value]) =>
        !resetKeys.has(key) && !valuesEqual(value, itemByKey.get(key)?.effectiveValue),
    )
    .map(([key, value]) => ({ key, value }))
  return [...Array.from(resetKeys, (key) => ({ key, reset: true })), ...valueChanges]
}

export function summarizeRuntimeConfigChanges(
  changes: RuntimeConfigChange[],
  items: RuntimeConfigItem[],
) {
  const itemByKey = new Map(items.map((item) => [item.key, item]))
  const summary: Record<RuntimeConfigApplyMode, number> = {
    hot: 0,
    reconfigure: 0,
    lifecycle: 0,
    restart: 0,
  }
  changes.forEach((change) => {
    const applyMode = itemByKey.get(change.key)?.applyMode
    if (applyMode) summary[applyMode] += 1
  })
  return summary
}

export function summarizeRuntimeConfigOverview(
  items: RuntimeConfigItem[],
  changes: RuntimeConfigChange[],
  pendingRestartKeys: ReadonlySet<string>,
): RuntimeConfigOverviewSummary {
  const changedKeys = new Set(changes.map((change) => change.key))
  const byCategory: Record<string, CategoryOverviewSummary> = {}
  let overridden = 0
  let changed = 0
  let pendingRestart = 0
  let locked = 0

  for (const item of items) {
    const category = item.category || '未分类'
    const bucket = (byCategory[category] ??= {
      total: 0,
      overridden: 0,
      changed: 0,
      pendingRestart: 0,
    })
    bucket.total += 1
    if (item.source === 'runtime_override') {
      overridden += 1
      bucket.overridden += 1
    }
    if (changedKeys.has(item.key)) {
      changed += 1
      bucket.changed += 1
    }
    if (pendingRestartKeys.has(item.key)) {
      pendingRestart += 1
      bucket.pendingRestart += 1
    }
    if (!item.editable || item.source === 'environment') {
      locked += 1
    }
  }

  return {
    total: items.length,
    overridden,
    changed,
    pendingRestart,
    locked,
    byCategory,
  }
}
