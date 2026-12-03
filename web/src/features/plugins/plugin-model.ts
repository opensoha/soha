import type {
  InstalledPlugin,
  MarketplacePlugin,
  MarketplacePluginVersion,
  PluginActionInvokeRequest,
  PluginActionInvokeResult,
  PluginBundleMode,
  PluginConfigRequest,
  PluginExtensionPoints,
  PluginInstallRequest,
  PluginManifest,
  PluginPermissionRequest,
  PluginRepositorySourceType,
  PluginRepositoryInstallRequest,
  PluginRepositoryPreview,
  PluginRepositoryPreviewRequest,
  PluginRepositoryRefList,
  PluginRepositoryRefsRequest,
  PluginRepositoryRollbackRequest,
  PluginRepositoryUpgradeRequest,
  PluginSecretRequirement,
  PluginSlotKind,
  PluginSourceInfo,
  PluginUpdate,
} from '@opensoha/contracts/gen/ts/sohaapi'

export type {
  InstalledPlugin,
  MarketplacePlugin,
  MarketplacePluginVersion,
  PluginActionInvokeRequest,
  PluginActionInvokeResult,
  PluginBundleMode,
  PluginConfigRequest,
  PluginExtensionPoints,
  PluginInstallRequest,
  PluginManifest,
  PluginPermissionRequest,
  PluginRepositorySourceType,
  PluginRepositoryInstallRequest,
  PluginRepositoryPreview,
  PluginRepositoryPreviewRequest,
  PluginRepositoryRefList,
  PluginRepositoryRefsRequest,
  PluginRepositoryRollbackRequest,
  PluginRepositoryUpgradeRequest,
  PluginSecretRequirement,
  PluginSlotKind,
  PluginSourceInfo,
  PluginUpdate,
}

export interface PluginMarketplaceFilters {
  bundleMode?: PluginBundleMode | ''
  marketplaceUrl?: string
  publisher?: string
  query?: string
  slot?: PluginSlotKind | ''
  sourceId?: string
  type?: string
  version?: string
}

export interface PluginExtensionRecord {
  id: string
  pluginId: string
  pluginName: string
  pluginVersion: string
  point: string
  scope: string
  label?: string
  description?: string
  actionRef?: string
  resourceKinds?: string[]
  permissionKeys?: string[]
  runtimeMode?: string
  status: string
  configured: boolean
  metadata?: Record<string, unknown>
}

export const pluginTypeOptions = [
  { value: 'skill', label: 'Skill' },
  { value: 'skill-pack', label: 'Skill Pack' },
  { value: 'mcp-preset', label: 'MCP Preset' },
  { value: 'connector', label: 'Connector' },
  { value: 'ai-provider-adapter', label: 'AI Provider' },
  { value: 'agent-profile', label: 'Agent Profile' },
  { value: 'gateway-policy-pack', label: 'Policy Pack' },
  { value: 'diagnostic', label: 'Diagnostic' },
  { value: 'resource-extension', label: 'Resource Extension' },
  { value: 'metric-extension', label: 'Metric Extension' },
  { value: 'notification-channel', label: 'Notification Channel' },
  { value: 'identity-template', label: 'Identity Template' },
  { value: 'ui-extension', label: 'UI Extension' },
  { value: 'companion-pack', label: 'Companion Pack' },
] as const

export interface PluginSlotOption {
  label: string
  shortLabel: string
  value: PluginSlotKind
}

export const pluginSlotOptions: readonly PluginSlotOption[] = [
  {
    value: 'storage.driver',
    label: '对象存储驱动 / Storage Driver',
    shortLabel: '存储驱动',
  },
  {
    value: 'ai.auth-provider',
    label: 'AI 认证与号池 / AI Auth Provider',
    shortLabel: 'AI 认证',
  },
  {
    value: 'observe.signal-provider',
    label: '可观测信号源 / Observe Signal Provider',
    shortLabel: '可观测',
  },
  {
    value: 'identity.credential-broker',
    label: '身份凭据代理 / Credential Broker',
    shortLabel: '凭据代理',
  },
  {
    value: 'network.proxy-engine',
    label: '网络代理引擎 / Network Proxy Engine',
    shortLabel: '网络代理',
  },
]

export interface PluginBundleModeOption {
  label: string
  shortLabel: string
  value: PluginBundleMode
}

export const pluginBundleModeOptions: readonly PluginBundleModeOption[] = [
  {
    value: 'dynamic',
    label: '桌面热挂载 3A / Dynamic Hot-Mount',
    shortLabel: '热挂载 3A',
  },
  {
    value: 'packaged',
    label: '桌面签名合包 / Packaged Native',
    shortLabel: '签名合包',
  },
]

export const pluginRepositorySourceTypeOptions = [
  { value: 'github', label: 'GitHub' },
  { value: 'gitea', label: 'Gitea' },
  { value: 'gitlab', label: 'GitLab' },
  { value: 'https-descriptor', label: 'HTTPS Descriptor' },
] as const satisfies ReadonlyArray<{ label: string; value: PluginRepositorySourceType }>

export const pluginRiskLabels: Record<string, string> = {
  read: '只读',
  write: '写入',
  execute: '执行',
  high: '高风险',
  mutate: '变更',
}

export function normalizePluginMarketplaceFilters(
  filters: PluginMarketplaceFilters = {},
): PluginMarketplaceFilters {
  return Object.fromEntries(
    Object.entries(filters)
      .map(([key, value]) => [key, value?.trim()])
      .filter((entry): entry is [string, string] => Boolean(entry[1])),
  )
}

export function pluginTypeLabel(type?: string) {
  const value = String(type ?? '').trim()
  return pluginTypeOptions.find((item) => item.value === value)?.label ?? (value || '-')
}

export function isPluginSlotKind(value?: string | null): value is PluginSlotKind {
  return pluginSlotOptions.some((option) => option.value === value)
}

export function isPluginBundleMode(value?: string | null): value is PluginBundleMode {
  return pluginBundleModeOptions.some((option) => option.value === value)
}

export function pluginSlotLabel(slot?: string, short = false) {
  const value = String(slot ?? '').trim()
  const option = pluginSlotOptions.find((item) => item.value === value)
  if (!option) return value || '-'
  return short ? option.shortLabel : option.label
}

export function pluginBundleModeLabel(mode?: string, short = false) {
  const value = String(mode ?? '').trim()
  const option = pluginBundleModeOptions.find((item) => item.value === value)
  if (!option) return value || '-'
  return short ? option.shortLabel : option.label
}

export function pluginRepositorySourceTypeLabel(sourceType?: string) {
  const value = String(sourceType ?? '').trim()
  return pluginRepositorySourceTypeOptions.find((item) => item.value === value)?.label ?? (value || '-')
}

export function pluginManifestSlots(manifest?: PluginManifest | null): PluginSlotKind[] {
  return manifest?.capabilities?.slots ?? []
}

export function pluginManifestBundleMode(
  manifest?: PluginManifest | null,
): PluginBundleMode | undefined {
  return (
    manifest?.bundleMode ??
    manifest?.runtime?.bundleMode ??
    manifest?.components?.desktop?.bundleMode
  )
}

export function marketplacePluginSlots(plugin: MarketplacePlugin): PluginSlotKind[] {
  return plugin.slots?.length ? plugin.slots : pluginManifestSlots(plugin.manifest)
}

export function marketplacePluginBundleMode(plugin: MarketplacePlugin): PluginBundleMode | undefined {
  return plugin.bundleMode ?? pluginManifestBundleMode(plugin.manifest)
}

export function pluginPackageComponents(manifest: PluginManifest) {
  const components = [
    ...(manifest.components?.backend ? ['Go 对象存储驱动'] : []),
    ...(manifest.components?.web ? ['沙箱自定义页'] : []),
    ...(manifest.runtime?.mode === 'external-http' ? ['外部 HTTP 运行时'] : []),
    ...(manifest.runtime?.mode === 'managed-container' ? ['托管容器'] : []),
  ]
  return components.length ? components.join('、') : '纯清单'
}

export function pluginRequiresSignedRelease(manifest: PluginManifest) {
  return Boolean(manifest.components) || manifest.runtime?.mode === 'executable-package-v1'
}

export function requestedPermissionValues(permissions?: PluginPermissionRequest | null) {
  return [...(permissions?.required ?? []), ...(permissions?.domain ?? [])].filter(Boolean)
}

const pluginSourceLabels: Record<string, string> = {
  marketplace: '市场目录',
  'github-repo': 'GitHub 仓库',
  'gitea-repo': 'Gitea 仓库',
  'gitlab-repo': 'GitLab 仓库',
  'https-descriptor': 'HTTPS 分发描述符',
  'direct-manifest': '本地清单',
}

export const directRepositorySourceKinds = [
  'github-repo',
  'gitea-repo',
  'gitlab-repo',
  'https-descriptor',
] as const

export function isDirectRepositorySourceKind(kind?: string | null) {
  return directRepositorySourceKinds.includes(kind as (typeof directRepositorySourceKinds)[number])
}

export function pluginRepositorySourceTypeForKind(
  kind?: string | null,
): PluginRepositorySourceType | undefined {
  switch (kind) {
    case 'github-repo':
      return 'github'
    case 'gitea-repo':
      return 'gitea'
    case 'gitlab-repo':
      return 'gitlab'
    case 'https-descriptor':
      return 'https-descriptor'
    default:
      return undefined
  }
}

export function pluginSourceKindLabel(kind?: string) {
  const value = String(kind ?? '').trim()
  return pluginSourceLabels[value] ?? (value || '-')
}

export function pluginSourceLabel(
  sourceInfo?: Pick<PluginSourceInfo, 'kind' | 'official'> | null,
  fallback?: string,
) {
  if (!sourceInfo) return fallback || '-'
  return `${pluginSourceKindLabel(sourceInfo.kind)}${sourceInfo.official ? ' · 官方收录' : ''}`
}

export function addedPluginPermissions(
  current?: PluginPermissionRequest | null,
  next?: PluginPermissionRequest | null,
) {
  const currentRequired = new Set(current?.required ?? [])
  const currentDomain = new Set(current?.domain ?? [])
  return {
    required: (next?.required ?? []).filter((value) => !currentRequired.has(value)),
    domain: (next?.domain ?? []).filter((value) => !currentDomain.has(value)),
  }
}

export function requiredSecretValues(secrets?: { required?: PluginSecretRequirement[] } | null) {
  return (secrets?.required ?? []).filter((item) => item?.name)
}

export function manifestAssetCount(manifest?: PluginManifest | null) {
  const assets = manifest?.assets
  return [
    assets?.skills,
    assets?.mcpPresets,
    assets?.connectors,
    assets?.agentProfiles,
    assets?.gatewayPolicyPacks,
  ].reduce((total, values) => total + (values?.length ?? 0), 0)
}

export function manifestCapabilityCount(manifest?: PluginManifest | null) {
  const capabilities = manifest?.capabilities
  return [
    capabilities?.tools,
    capabilities?.resources,
    capabilities?.prompts,
    capabilities?.skills,
  ].reduce((total, values) => total + (values?.length ?? 0), 0)
}

export function manifestExtensionCount(manifest?: PluginManifest | null) {
  const points = manifest?.extensionPoints
  if (!points) return 0
  return Object.values(points).reduce<number>((total, group) => {
    if (!group || typeof group !== 'object') return total
    return (
      total +
      Object.values(group as Record<string, unknown>).reduce<number>(
        (groupTotal, contributions) =>
          groupTotal + (Array.isArray(contributions) ? contributions.length : 0),
        0,
      )
    )
  }, 0)
}

export function latestMarketplaceVersion(
  plugin: MarketplacePlugin,
): MarketplacePluginVersion | undefined {
  const target = plugin.latestVersion || plugin.version
  return plugin.versions?.find((item) => item.version === target) ?? plugin.versions?.[0]
}
