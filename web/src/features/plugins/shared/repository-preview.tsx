import { ContextFeedback } from '@/components/context-feedback'
import { ApiError } from '@/services/api-error'
import { Button, Checkbox, Descriptions, Space, Tag, Typography } from 'antd'
import type {
  PluginManifest,
  PluginPermissionRequest,
  PluginRepositoryPreview,
  PluginSecretRequirement,
} from '../plugin-model'
import {
  addedPluginPermissions,
  pluginPackageComponents,
  pluginRequiresSignedRelease,
  pluginSourceKindLabel,
  pluginTypeLabel,
} from '../plugin-model'
import { compactPluginTags } from './formatters'
import {
  PermissionReview,
  pluginRuntimeModeLabel,
  pluginSignatureStatusLabel,
  pluginWebSandboxLabel,
} from './manifest-sections'

const { Text } = Typography

function fullSpan() {
  return { span: { xs: 1, sm: 2 } }
}

export function previewExpired(preview: PluginRepositoryPreview) {
  const expiresAt = Date.parse(preview.expiresAt)
  return Number.isFinite(expiresAt) && expiresAt <= Date.now()
}

export function previewCanConfirm(preview: PluginRepositoryPreview) {
  if (!preview.previewToken || preview.previewToken === 'preview-only') return false
  if (pluginRequiresSignedRelease(preview.manifest)) {
    return (
      preview.installEligibility === 'confirmable' &&
      preview.signatureStatus === 'verified' &&
      Boolean(preview.releaseAttestation && preview.publisherKeyFingerprint)
    )
  }
  return preview.installEligibility === undefined || preview.installEligibility === 'confirmable'
}

export function previewPublisherToTrust(preview: PluginRepositoryPreview | null) {
  return preview?.installEligibility === 'publisher-trust-required' && !preview.sourceInfo.official
    ? preview.publisherKeyFingerprint
    : undefined
}

export function verifyTrustedPreview(
  reviewed: PluginRepositoryPreview,
  fresh: PluginRepositoryPreview,
) {
  if (
    fresh.manifest.id !== reviewed.manifest.id ||
    fresh.sourceInfo.canonicalSource !== reviewed.sourceInfo.canonicalSource ||
    fresh.sourceInfo.commitSha !== reviewed.sourceInfo.commitSha ||
    fresh.sourceInfo.rawManifestChecksum !== reviewed.sourceInfo.rawManifestChecksum ||
    fresh.publisherKeyFingerprint !== reviewed.publisherKeyFingerprint
  ) {
    throw new Error('发布者指纹或提交内容已变化，请重新预览并核对。')
  }
}

export function RepositoryPublisherTrust({
  acknowledged,
  onAcknowledgedChange,
  onTrust,
}: {
  acknowledged: boolean
  onAcknowledgedChange: (checked: boolean) => void
  onTrust: () => void
}) {
  return (
    <Space orientation="vertical" size={8}>
      <Checkbox
        checked={acknowledged}
        onChange={(event) => onAcknowledgedChange(event.target.checked)}
      >
        我已核对并信任此发布者的 Ed25519 公钥指纹
      </Checkbox>
      <Button disabled={!acknowledged} onClick={onTrust}>
        信任发布者并重新预览
      </Button>
    </Space>
  )
}

export const pluginPublisherSignatureLabel = pluginSignatureStatusLabel

type PermissionDiffState = 'added' | 'retained' | 'removed'

export interface PluginValueDiff {
  added: string[]
  retained: string[]
  removed: string[]
}

const diffStateLabels: Record<PermissionDiffState, string> = {
  added: '新增',
  retained: '保留',
  removed: '移除',
}

function diffPluginValues(
  current?: readonly string[] | null,
  next?: readonly string[] | null,
): PluginValueDiff {
  const currentValues = new Set(current ?? [])
  const nextValues = new Set(next ?? [])
  return {
    added: Array.from(nextValues).filter((value) => !currentValues.has(value)),
    retained: Array.from(nextValues).filter((value) => currentValues.has(value)),
    removed: Array.from(currentValues).filter((value) => !nextValues.has(value)),
  }
}

function secretNames(secrets?: readonly PluginSecretRequirement[] | null) {
  return (secrets ?? []).map((item) => item.name).filter(Boolean)
}

function diffStateTone(state: PermissionDiffState) {
  if (state === 'added') return 'gold'
  if (state === 'removed') return 'error'
  return 'processing'
}

function DiffValues({ diff, label }: { diff: PluginValueDiff; label: string }) {
  return (
    <div className="soha-plugin-permission-diff-group">
      <Text strong>{label}</Text>
      <dl className="soha-plugin-permission-diff-values">
        {(['added', 'retained', 'removed'] as const).map((state) => (
          <div key={state} className={`soha-plugin-permission-diff-${state}`}>
            <dt>{diffStateLabels[state]}</dt>
            <dd>
              {diff[state].length ? (
                <Space size={[4, 4]} wrap>
                  {diff[state].map((value) => (
                    <Tag key={value} color={diffStateTone(state)}>
                      {value}
                    </Tag>
                  ))}
                </Space>
              ) : (
                <Text type="secondary">无</Text>
              )}
            </dd>
          </div>
        ))}
      </dl>
    </div>
  )
}

function boundaryValue(current: string | undefined, next: string) {
  return current === undefined ? `新增：${next}` : `${current} → ${next}`
}

export function PluginSandboxPermissionDiff({
  currentManifest,
  currentPermissions,
  currentSignatureStatus,
  nextManifest,
  nextSignatureStatus,
}: {
  currentManifest?: PluginManifest | null
  currentPermissions?: PluginPermissionRequest | null
  currentSignatureStatus?: string
  nextManifest: PluginManifest
  nextSignatureStatus?: string
}) {
  const previousPermissions = currentPermissions ?? currentManifest?.permissions
  const currentRuntime = currentManifest
    ? pluginRuntimeModeLabel(currentManifest.runtime?.mode)
    : undefined
  const nextRuntime = pluginRuntimeModeLabel(nextManifest.runtime?.mode)
  const currentWebSandbox = currentManifest ? pluginWebSandboxLabel(currentManifest) : undefined
  const nextWebSandbox = pluginWebSandboxLabel(nextManifest)
  const currentSignature = currentManifest
    ? pluginSignatureStatusLabel(currentSignatureStatus)
    : undefined
  const nextSignature = pluginSignatureStatusLabel(nextSignatureStatus)

  return (
    <section className="soha-plugin-permission-diff" aria-label="沙箱隔离与权限对比">
      <Text strong>沙箱隔离与权限对比 / Sandbox &amp; Permission Diff</Text>
      <Descriptions
        bordered
        column={1}
        size="small"
        items={[
          {
            key: 'runtime',
            label: '执行隔离',
            children: boundaryValue(currentRuntime, nextRuntime),
          },
          {
            key: 'webSandbox',
            label: 'Web 沙箱',
            children: boundaryValue(currentWebSandbox, nextWebSandbox),
          },
          {
            key: 'signature',
            label: 'Ed25519 签名',
            children: boundaryValue(currentSignature, nextSignature),
          },
          {
            key: 'slots',
            label: '基础设施插槽',
            children: boundaryValue(
              currentManifest
                ? (currentManifest.capabilities?.slots ?? []).join('、') || '无'
                : undefined,
              (nextManifest.capabilities?.slots ?? []).join('、') || '无',
            ),
          },
        ]}
      />
      <DiffValues
        label="权限 required（Gateway）"
        diff={diffPluginValues(previousPermissions?.required, nextManifest.permissions?.required)}
      />
      <DiffValues
        label="Domain 作用域"
        diff={diffPluginValues(previousPermissions?.domain, nextManifest.permissions?.domain)}
      />
      <DiffValues
        label="密钥 secrets.required"
        diff={diffPluginValues(
          secretNames(currentManifest?.secrets?.required),
          secretNames(nextManifest.secrets?.required),
        )}
      />
    </section>
  )
}

export function previewNeedsRefresh(error: Error) {
  return (
    error instanceof ApiError && (error.code === 'plugin_preview_invalid' || error.status === 410)
  )
}

export function previewRequiresBranch(error: unknown) {
  return error instanceof ApiError && error.code === 'plugin_repository_branch_required'
}

export function repositoryUnsupported(error: Error) {
  return (
    error instanceof ApiError &&
    ((error.status === 404 && !error.code) ||
      [405, 501].includes(error.status) ||
      error.code === 'unsupported_operation')
  )
}

export function repositoryFailureText(error?: Error | null) {
  if (!error) return ''
  if (!repositoryUnsupported(error)) return error.message
  return `${error.message} 当前服务端不支持仓库操作，已停止；未回退到旧安装或升级入口。`
}

export function AddedPermissionNotice({
  current,
  next,
}: {
  current?: PluginPermissionRequest | null
  next?: PluginPermissionRequest | null
}) {
  const added = addedPluginPermissions(current, next)
  if (!added.required.length && !added.domain.length) {
    return <Text type="secondary">未新增权限要求</Text>
  }
  return (
    <ContextFeedback
      showIcon
      type="warning"
      title="升级将新增权限要求"
      description={
        <Space orientation="vertical" size={6}>
          {added.required.length ? (
            <div>
              <Text type="secondary">新增 Gateway</Text>
              <div>{compactPluginTags(added.required, added.required.length)}</div>
            </div>
          ) : null}
          {added.domain.length ? (
            <div>
              <Text type="secondary">新增 Domain</Text>
              <div>{compactPluginTags(added.domain, added.domain.length)}</div>
            </div>
          ) : null}
        </Space>
      }
    />
  )
}

export function RepositoryPreviewReview({
  currentManifest,
  currentPermissions,
  currentSignatureStatus,
  preview,
  canTrustPublisher = false,
}: {
  currentManifest?: PluginManifest | null
  currentPermissions?: PluginPermissionRequest | null
  currentSignatureStatus?: string
  preview: PluginRepositoryPreview
  canTrustPublisher?: boolean
}) {
  const { manifest, sourceInfo } = preview
  const confirmable = previewCanConfirm(preview)
  let description = '请核对目标版本和权限变化。'
  if (!confirmable) {
    switch (preview.installEligibility) {
      case 'signed-release-required':
        description = '请先为此提交发布签名 Release，再重新预览。'
        break
      case 'publisher-trust-required':
        if (sourceInfo.official) {
          description = '请先在官方目录登记此发布者的 Ed25519 公钥，再重新预览。'
        } else {
          description = canTrustPublisher
            ? '请与发布者核对 Ed25519 公钥指纹，再确认信任并重新预览。信任关系随安装确认保存。'
            : '请由具备插件管理和安装权限的管理员核对并信任发布者公钥。'
        }
        break
      default:
        description = '当前预览未取得操作确认资格，请重新预览。'
    }
  } else if (!currentPermissions) {
    description = pluginRequiresSignedRelease(manifest)
      ? '签名制品将保存到本机。安装完成后请前往已安装插件单独启用。'
      : '安装将保存清单快照和权限申请。启用需要单独操作。'
  }
  return (
    <Space orientation="vertical" size={12} className="soha-plugin-repository-review">
      <ContextFeedback
        showIcon
        type={confirmable ? 'info' : 'warning'}
        title={confirmable ? '预览已固定到不可变提交' : '只读预览'}
        description={description}
      />
      <Descriptions
        bordered
        column={{ xs: 1, sm: 2 }}
        size="small"
        items={[
          {
            key: 'plugin',
            label: '插件',
            children: `${manifest.name} / ${manifest.id}`,
            ...fullSpan(),
          },
          { key: 'version', label: '目标版本', children: manifest.version },
          { key: 'type', label: '类型', children: pluginTypeLabel(manifest.type) },
          { key: 'components', label: '组件', children: pluginPackageComponents(manifest) },
          {
            key: 'compatibility',
            label: '兼容 Soha',
            children: manifest.compatibility?.soha || '未声明',
          },
          {
            key: 'runtime',
            label: '运行方式',
            children: manifest.runtime?.mode || 'manifest-only',
          },
          {
            key: 'sourceKind',
            label: '来源类型',
            children: pluginSourceKindLabel(sourceInfo.kind),
          },
          {
            key: 'official',
            label: '官方收录',
            children: sourceInfo.official ? '是' : '否',
          },
          {
            key: 'repository',
            label: '仓库',
            children: <span className="soha-plugin-digest">{sourceInfo.canonicalSource}</span>,
            ...fullSpan(),
          },
          {
            key: 'pinnedRef',
            label: '请求修订',
            children: sourceInfo.pinnedRef || '-',
          },
          {
            key: 'commit',
            label: '固定提交',
            children: <span className="soha-plugin-digest">{sourceInfo.commitSha}</span>,
            ...fullSpan(),
          },
          {
            key: 'digest',
            label: '原始摘要',
            children: <span className="soha-plugin-digest">{sourceInfo.rawManifestChecksum}</span>,
            ...fullSpan(),
          },
          { key: 'checksum', label: '完整性', children: preview.checksumStatus || '-' },
          {
            key: 'signature',
            label: '签名状态',
            children: pluginPublisherSignatureLabel(
              preview.signatureStatus,
              preview.publisherKeyFingerprint,
            ),
          },
          ...(preview.publisherKeyFingerprint
            ? [
                {
                  key: 'publisherFingerprint',
                  label: 'Ed25519 公钥指纹',
                  children: (
                    <span className="soha-plugin-digest">{preview.publisherKeyFingerprint}</span>
                  ),
                  ...fullSpan(),
                },
              ]
            : []),
        ]}
      />
      <div>
        <Text strong>申请权限</Text>
        <PermissionReview permissions={manifest.permissions} />
        <PluginSandboxPermissionDiff
          currentManifest={currentManifest}
          currentPermissions={currentPermissions}
          currentSignatureStatus={currentSignatureStatus}
          nextManifest={manifest}
          nextSignatureStatus={preview.signatureStatus}
        />
        {confirmable && currentPermissions ? (
          <div className="soha-plugin-permission-diff">
            <AddedPermissionNotice current={currentPermissions} next={manifest.permissions} />
          </div>
        ) : null}
      </div>
    </Space>
  )
}
