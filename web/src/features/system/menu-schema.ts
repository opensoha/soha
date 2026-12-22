export const MENU_SECTION_ORDER = [
  'account',
  'software',
  'provider',
  'integrations',
  'endpoint',
  'network',
  'vpn',
  'proxy',
  'users',
  'operations',
  'extensions',
  'platform',
  'ops',
  'observe-signals',
  'observe-data',
  'dashboards',
  'alerting',
  'ai-interaction',
  'ai-engineering',
  'ai-model-access',
  'ai-governance',
  'delivery',
  'delivery-quality-artifacts',
  'delivery-templates',
  'delivery-platform',
  'virtualization',
  'runtime',
  'asset-ledger',
  'asset-operations',
  'asset-contracts',
  'asset-settings',
  'catalog',
  'admin',
] as const

export type MenuSectionKey = (typeof MENU_SECTION_ORDER)[number]

const MENU_SECTION_LABELS: Record<MenuSectionKey, { zh: string; en: string }> = {
  account: { zh: '基础', en: 'Basics' },
  software: { zh: '软件', en: 'Software' },
  provider: { zh: '应用接入', en: 'Application Access' },
  integrations: { zh: '系统集成', en: 'System Integrations' },
  endpoint: { zh: '终端', en: 'Endpoints' },
  network: { zh: '网络准入', en: 'Network Admission' },
  vpn: { zh: '零信任网络与 VPN', en: 'Zero Trust Network & VPN' },
  proxy: { zh: '代理', en: 'Proxy' },
  users: { zh: '用户管理', en: 'User Management' },
  operations: { zh: '系统运维', en: 'System Operations' },
  extensions: { zh: '扩展', en: 'Extensions' },
  platform: { zh: 'Dashboard', en: 'Dashboard' },
  ops: { zh: 'Observe', en: 'Observe' },
  'observe-signals': { zh: '探索', en: 'Explore' },
  'observe-data': { zh: '数据与集成', en: 'Data & Integrations' },
  dashboards: { zh: '仪表盘', en: 'Dashboards' },
  alerting: { zh: '告警与响应', en: 'Alerting & Response' },
  'ai-interaction': { zh: '对话与任务', en: 'Interaction & Tasks' },
  'ai-engineering': { zh: '能力与运行时', en: 'Capabilities & Runtime' },
  'ai-model-access': { zh: '模型与网关', en: 'Models & Gateway' },
  'ai-governance': { zh: '治理与运维', en: 'Governance & Ops' },
  delivery: { zh: '应用交付', en: 'App Delivery' },
  'delivery-quality-artifacts': { zh: '质量制品', en: 'Quality & Artifacts' },
  'delivery-templates': { zh: '模板体系', en: 'Templates' },
  'delivery-platform': { zh: '平台底座', en: 'Platform Base' },
  virtualization: { zh: '虚拟化', en: 'Virtualization' },
  runtime: { zh: '容器运行时', en: 'Container Runtime' },
  'asset-ledger': { zh: '资产台账', en: 'Asset Ledger' },
  'asset-operations': { zh: '业务流转', en: 'Operations' },
  'asset-contracts': { zh: '合同与成本', en: 'Contracts & Cost' },
  'asset-settings': { zh: '基础与协同', en: 'Foundation & Sync' },
  catalog: { zh: 'Catalog', en: 'Catalog' },
  admin: { zh: '管理', en: 'Admin' },
}

const MENU_SECTION_ALIASES: Record<string, MenuSectionKey> = {
  account: 'account',
  basic: 'account',
  basics: 'account',
  software: 'software',
  provider: 'provider',
  providers: 'provider',
  integration: 'integrations',
  integrations: 'integrations',
  'system-integration': 'integrations',
  'system-integrations': 'integrations',
  endpoint: 'endpoint',
  endpoints: 'endpoint',
  terminal: 'endpoint',
  terminals: 'endpoint',
  network: 'network',
  vpn: 'vpn',
  proxy: 'proxy',
  users: 'users',
  user: 'users',
  access: 'users',
  operations: 'operations',
  operation: 'operations',
  system: 'operations',
  extension: 'extensions',
  extensions: 'extensions',
  platform: 'platform',
  dashboard: 'platform',
  ops: 'ops',
  observe: 'ops',
  logging: 'observe-signals',
  logs: 'observe-signals',
  signals: 'observe-signals',
  explore: 'observe-signals',
  'observe-signals': 'observe-signals',
  'observe-data': 'observe-data',
  'observability-data': 'observe-data',
  dashboards: 'dashboards',
  'observability-dashboards': 'dashboards',
  alerting: 'alerting',
  alerts: 'alerting',
  interaction: 'ai-interaction',
  'ai-interaction': 'ai-interaction',
  'ai-engineering': 'ai-engineering',
  'model-access': 'ai-model-access',
  'ai-model-access': 'ai-model-access',
  governance: 'ai-governance',
  'ai-governance': 'ai-governance',
  'ai-operations': 'ai-governance',
  'production-operations': 'ai-governance',
  deliver: 'delivery',
  delivery: 'delivery',
  'delivery-quality-artifacts': 'delivery-quality-artifacts',
  'quality-artifacts': 'delivery-quality-artifacts',
  'delivery-templates': 'delivery-templates',
  templates: 'delivery-templates',
  'delivery-platform': 'delivery-platform',
  'platform-config': 'delivery-platform',
  virtualization: 'virtualization',
  vm: 'virtualization',
  runtime: 'runtime',
  docker: 'runtime',
  'asset-ledger': 'asset-ledger',
  'asset-operations': 'asset-operations',
  'asset-contracts': 'asset-contracts',
  'asset-settings': 'asset-settings',
  catalog: 'catalog',
  admin: 'admin',
}

export function normalizeMenuSection(section: string) {
  const trimmed = String(section || '').trim()
  if (!trimmed) return ''
  return MENU_SECTION_ALIASES[trimmed.toLowerCase()] ?? trimmed
}

export function getMenuSectionOrder(section: string) {
  const normalized = normalizeMenuSection(section) as MenuSectionKey
  const index = MENU_SECTION_ORDER.indexOf(normalized)
  return index >= 0 ? index : Number.MAX_SAFE_INTEGER
}

export function resolveMenuSectionLabel(section: string, localeCode: 'zh_CN' | 'en_US' = 'zh_CN') {
  const normalized = normalizeMenuSection(section) as MenuSectionKey
  const labels = MENU_SECTION_LABELS[normalized]
  if (!labels) return section || 'unknown'
  return localeCode === 'en_US' ? labels.en : labels.zh
}

export function buildMenuSectionOptions(
  sections: string[],
  localeCode: 'zh_CN' | 'en_US' = 'zh_CN',
) {
  return Array.from(new Set(sections.map((item) => normalizeMenuSection(item)).filter(Boolean)))
    .sort((left, right) => {
      const sectionOrder = getMenuSectionOrder(left) - getMenuSectionOrder(right)
      if (sectionOrder !== 0) return sectionOrder
      return resolveMenuSectionLabel(left, localeCode).localeCompare(
        resolveMenuSectionLabel(right, localeCode),
      )
    })
    .map((value) => ({
      value,
      label: resolveMenuSectionLabel(value, localeCode),
    }))
}
