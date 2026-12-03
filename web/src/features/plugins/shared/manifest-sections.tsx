import { MetadataTag } from '@/components/status-tag'
import { Card, Collapse, Descriptions, Space, Typography } from 'antd'
import type {
  PluginBundleMode,
  PluginManifest,
  PluginPermissionRequest,
  PluginSlotKind,
} from '../plugin-model'
import {
  pluginBundleModeLabel,
  pluginManifestBundleMode,
  pluginManifestSlots,
  pluginPackageComponents,
  pluginSlotLabel,
  requiredSecretValues,
} from '../plugin-model'
import { compactPluginTags, pluginJsonBlock } from './formatters'
import { ExtensionPointList } from './extension-list'

const { Text } = Typography
const groupLabels: Record<string, string> = {
  skills: 'Skills',
  mcpPresets: 'MCP Presets',
  connectors: '连接器',
  aiProviderAdapters: 'AI Provider 适配器',
  agentProfiles: 'Agent Profiles',
  gatewayPolicyPacks: 'Gateway 策略包',
  tools: '工具',
  resources: '资源',
  prompts: '提示词',
}

const runtimeModeLabels: Record<string, string> = {
  'manifest-only': '纯清单（manifest-only）· 不执行代码',
  'executable-package-v1': '可执行包 v1 · 隔离子进程（subprocess） / sandbox',
  'external-http': '外部 HTTP 运行时',
  'managed-container': '托管容器',
}

const platformTargetLabels: Record<string, string> = {
  macos: 'macOS',
  windows: 'Windows',
  linux: 'Linux',
}

export function pluginRuntimeModeLabel(mode?: string) {
  const value = String(mode ?? '').trim()
  return runtimeModeLabels[value] ?? (value || '纯清单（manifest-only）')
}

export function pluginWebSandboxLabel(manifest?: PluginManifest | null) {
  return manifest?.components?.web
    ? '不透明 null-origin iframe · sandbox="allow-scripts"'
    : '无 Web 沙箱资源'
}

export function pluginSignatureStatusLabel(status?: string, fingerprint?: string) {
  switch (status) {
    case 'verified':
      return fingerprint ? '发布者签名已验证' : '未提供发布者验签凭据'
    case 'untrusted':
      return '发布者公钥尚未受信'
    case 'invalid':
      return '发布者签名无效'
    case 'not_provided':
      return '未提供签名'
    case 'unverified':
      return '发布者签名未验证'
    default:
      return status || '未声明'
  }
}

function uniqueValues(...groups: Array<readonly string[] | undefined>) {
  return Array.from(new Set(groups.flatMap((items) => items ?? []).filter(Boolean)))
}

function pluginTargetPlatforms(manifest: PluginManifest) {
  const backend = Object.keys(manifest.components?.backend?.platforms ?? {})
  const desktopTargets = (manifest.components?.desktop?.targets ?? []).map(
    (target) => platformTargetLabels[target] ?? target,
  )
  const desktopPlatforms = Object.keys(manifest.components?.desktop?.platforms ?? {})
  return uniqueValues(backend, desktopTargets, desktopPlatforms)
}

function pluginDshBridges(manifest: PluginManifest) {
  return {
    mcpPresets: uniqueValues(
      manifest.capabilities?.mcpPresets,
      manifest.assets?.mcpPresets,
    ),
    skills: uniqueValues(manifest.capabilities?.skills, manifest.assets?.skills),
    dshHooks: uniqueValues(manifest.capabilities?.dshHooks, manifest.assets?.dshHooks),
  }
}

function pluginDeliveryTrackLabel(bundleMode?: PluginBundleMode) {
  if (bundleMode === 'dynamic') {
    return 'Web Console · 桌面热挂载 3A（Dynamic Hot-Mount）'
  }
  if (bundleMode === 'packaged') {
    return 'Web Console · 桌面签名合包（Packaged Native Custom Build）'
  }
  return 'Web Console · 未声明桌面交付轨道'
}

function fullSpan() {
  return { span: { xs: 1, sm: 2 } }
}

export function PluginCompatibilityMatrix({
  manifest,
  slots,
  bundleMode,
  compatibility,
}: {
  manifest: PluginManifest
  slots?: PluginSlotKind[]
  bundleMode?: PluginBundleMode
  compatibility?: PluginManifest['compatibility']
}) {
  const resolvedSlots = slots?.length ? slots : pluginManifestSlots(manifest)
  const resolvedBundleMode = bundleMode ?? pluginManifestBundleMode(manifest)
  const bridges = pluginDshBridges(manifest)
  const platforms = pluginTargetPlatforms(manifest)

  return (
    <Card
      className="soha-plugin-compatibility-card"
      size="small"
      title={<h2 className="soha-plugin-section-title">宿主兼容矩阵 / Host Compatibility Matrix</h2>}
    >
      <Descriptions
        bordered
        column={{ xs: 1, sm: 2 }}
        size="small"
        items={[
          {
            key: 'soha',
            label: '最低 Soha Core',
            children: (compatibility ?? manifest.compatibility)?.soha || '未声明',
          },
          {
            key: 'contracts',
            label: 'Contracts SDK',
            children: (compatibility ?? manifest.compatibility)?.contracts || '未声明',
          },
          {
            key: 'runtime',
            label: '执行模式',
            children: pluginRuntimeModeLabel(manifest.runtime?.mode),
          },
          {
            key: 'bundleMode',
            label: '桌面交付',
            children: (
              <Space orientation="vertical" size={4}>
                <span>{pluginDeliveryTrackLabel(resolvedBundleMode)}</span>
                {resolvedBundleMode ? (
                  <MetadataTag
                    label={pluginBundleModeLabel(resolvedBundleMode)}
                    tone={resolvedBundleMode === 'dynamic' ? 'blue' : 'purple'}
                  />
                ) : null}
              </Space>
            ),
          },
          {
            key: 'platforms',
            label: '目标 OS / Arch',
            children: platforms.length ? platforms.join('、') : '未声明平台制品',
            ...fullSpan(),
          },
          {
            key: 'slots',
            label: '基础设施插槽',
            children: resolvedSlots.length ? (
              <Space size={[4, 4]} wrap>
                {resolvedSlots.map((slot) => (
                  <MetadataTag
                    key={slot}
                    label={pluginSlotLabel(slot)}
                    title={pluginSlotLabel(slot)}
                    tone="blue"
                  />
                ))}
              </Space>
            ) : (
              <Text type="secondary">未声明标准插槽</Text>
            ),
            ...fullSpan(),
          },
          {
            key: 'dsh',
            label: 'DSH 桥接',
            children: (
              <Space orientation="vertical" size={4}>
                <span>
                  MCP Presets：
                  {bridges.mcpPresets.length ? bridges.mcpPresets.join('、') : '无'}
                </span>
                <span>Skills：{bridges.skills.length ? bridges.skills.join('、') : '无'}</span>
                <span>DSH Hooks：{bridges.dshHooks.length ? bridges.dshHooks.join('、') : '无'}</span>
              </Space>
            ),
            ...fullSpan(),
          },
          {
            key: 'sandbox',
            label: '沙箱边界',
            children: pluginWebSandboxLabel(manifest),
            ...fullSpan(),
          },
        ]}
      />
    </Card>
  )
}

export function PermissionReview({
  permissions,
}: {
  permissions?: PluginPermissionRequest | null
}) {
  const required = permissions?.required ?? []
  const domain = permissions?.domain ?? []
  if (!required.length && !domain.length) {
    return <Text type="secondary">未声明权限需求</Text>
  }
  return (
    <Space orientation="vertical" size={8} className="soha-plugin-values">
      {required.length ? (
        <div>
          <Text type="secondary">Gateway</Text>
          <div>{compactPluginTags(required, required.length)}</div>
        </div>
      ) : null}
      {domain.length ? (
        <div>
          <Text type="secondary">Domain</Text>
          <div>{compactPluginTags(domain, domain.length)}</div>
        </div>
      ) : null}
    </Space>
  )
}

export function PluginManifestSections({
  manifest,
  slots,
  bundleMode,
  compatibility,
  signatureStatus,
  signatureFingerprint,
}: {
  manifest?: PluginManifest | null
  slots?: PluginSlotKind[]
  bundleMode?: PluginBundleMode
  compatibility?: PluginManifest['compatibility']
  signatureStatus?: string
  signatureFingerprint?: string
}) {
  if (!manifest) return null
  const secrets = requiredSecretValues(manifest.secrets)
  const content = [
    { title: '资产文件', values: manifest.assets },
    { title: '声明能力', values: manifest.capabilities },
  ]
  return (
    <>
      <PluginCompatibilityMatrix
        manifest={manifest}
        slots={slots}
        bundleMode={bundleMode}
        compatibility={compatibility}
      />
      <div className="soha-plugin-detail-grid">
        <Card title={<h2 className="soha-plugin-section-title">扩展与资产</h2>} size="small">
          <section className="soha-plugin-section">
            <h3>扩展点</h3>
            <ExtensionPointList points={manifest.extensionPoints} />
          </section>
          {content.map(({ title, values }) => (
            <section className="soha-plugin-section" key={title}>
              <h3>{title}</h3>
              {Object.values(values ?? {}).some((items) => items.length) ? (
                <dl className="soha-plugin-value-groups">
                  {Object.entries(values ?? {})
                    .filter(([, items]) => items.length)
                    .map(([key, items]) => (
                      <div key={key}>
                        <dt>{groupLabels[key] ?? key}</dt>
                        <dd>
                          <ul>
                            {items.map((item: string) => (
                              <li key={item}>{item}</li>
                            ))}
                          </ul>
                        </dd>
                      </div>
                    ))}
                </dl>
              ) : (
                <Text type="secondary">未声明{title}</Text>
              )}
            </section>
          ))}
        </Card>
        <Card title={<h2 className="soha-plugin-section-title">安装要求</h2>} size="small">
          <section className="soha-plugin-section">
            <h3>运行与兼容性</h3>
            <Descriptions
              column={1}
              size="small"
              items={[
                {
                  key: 'runtime',
                  label: '运行方式',
                  children: pluginRuntimeModeLabel(manifest.runtime?.mode),
                },
                { key: 'webSandbox', label: 'Web 沙箱', children: pluginWebSandboxLabel(manifest) },
                { key: 'components', label: '组件', children: pluginPackageComponents(manifest) },
                { key: 'soha', label: 'Soha', children: manifest.compatibility?.soha || '未声明' },
                {
                  key: 'contracts',
                  label: 'Contracts',
                  children: manifest.compatibility?.contracts || '未声明',
                },
                { key: 'homepage', label: '主页', children: manifest.homepage || '未声明' },
                ...(signatureStatus
                  ? [
                      {
                        key: 'signature',
                        label: 'Ed25519 发布签名',
                        children: pluginSignatureStatusLabel(
                          signatureStatus,
                          signatureFingerprint,
                        ),
                      },
                    ]
                  : []),
              ]}
            />
          </section>
          <section className="soha-plugin-section">
            <h3>申请权限</h3>
            <PermissionReview permissions={manifest.permissions} />
            <p className="soha-plugin-permission-note">安装不会自动授予访问权限。</p>
          </section>
          <section className="soha-plugin-section">
            <h3>密钥需求</h3>
            {secrets.length ? (
              <ul className="soha-plugin-secret-list">
                {secrets.map((item) => (
                  <li key={item.name}>
                    <Space wrap size={6}>
                      <Text strong>{item.name}</Text>
                      <MetadataTag
                        label={item.required === false ? '可选' : '必需'}
                        tone={item.required === false ? 'default' : 'gold'}
                      />
                    </Space>
                    {item.description ? (
                      <div>
                        <Text type="secondary">{item.description}</Text>
                      </div>
                    ) : null}
                  </li>
                ))}
              </ul>
            ) : (
              <Text type="secondary">无需提供密钥</Text>
            )}
          </section>
        </Card>
      </div>
      <Collapse
        size="small"
        items={[
          { key: 'manifest', label: '原始 Manifest', children: pluginJsonBlock(manifest) },
          {
            key: 'schema',
            label: '配置 Schema',
            children: manifest.configSchema ? (
              pluginJsonBlock(manifest.configSchema)
            ) : (
              <Text type="secondary">未声明配置 Schema</Text>
            ),
          },
        ]}
      />
    </>
  )
}
