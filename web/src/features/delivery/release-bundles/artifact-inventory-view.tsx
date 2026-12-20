import { App, Button, Input, Space, Tag, Typography } from 'antd'
import { AnimatedIcon } from '@/components/animated-icon'
import { useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { TableRowActionMenu } from '@/components/table-row-action-menu'
import { MetadataTag } from '@/components/status-tag'
import { WorkbenchListToolbar } from '@/components/workbench-list-toolbar'
import { DeliveryTable } from '../delivery-table'
import { deliveryApi } from '../api'
import { releaseBundleArtifactKindLabel, releaseBundleSignatureStatus } from '../delivery-status'
import { deliveryQueries } from '../queries'
import type { DeliveryBundlePackageFile, ExecutionArtifact, ReleaseBundle } from '../types'
import { hasPermission, usePermissionSnapshot } from '@/features/auth'
import { downloadBlob } from '@/utils/download'
import { tableColumnPresets } from '@/utils/table-columns'
import { ArtifactTraceDrawer } from './artifact-trace-drawer'

const { Text } = Typography

type InventoryRow = {
  key: string
  name: string
  kind: string
  artifactKind?: ReleaseBundle['artifactKind']
  applicationId: string
  bundleId?: string
  bundleVersion?: string
  platform?: string
  arch?: string
  appVersion?: string
  sha256?: string
  sizeBytes?: number
  signatureStatus?: ReleaseBundle['signatureStatus']
  artifactId?: string
}

function metadataText(metadata?: ExecutionArtifact['metadata'], key?: string) {
  if (!metadata || !key) return undefined
  const value = metadata[key]
  return typeof value === 'string' || typeof value === 'number' ? String(value) : undefined
}

function artifactKindLabel(kind?: string, artifactKind?: ReleaseBundle['artifactKind']) {
  if (artifactKind) return releaseBundleArtifactKindLabel(artifactKind)
  if (!kind) return '交付制品'
  const labels: Record<string, string> = {
    oci_image: '容器镜像',
    file_artifact: '通用文件包',
    app_package: 'App 安装包',
    test_report: '测试报告',
    manifest: '清单文件',
    binary: '二进制文件',
  }
  return labels[kind] ?? kind
}

function formatBytes(value?: number) {
  if (value === undefined || !Number.isFinite(value) || value < 0) return '-'
  if (value < 1024) return `${value} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let size = value / 1024
  let unit = units[0]
  for (let index = 1; index < units.length && size >= 1024; index += 1) {
    size /= 1024
    unit = units[index]
  }
  return `${size >= 10 ? size.toFixed(1) : size.toFixed(2)} ${unit}`
}

function signatureTag(status?: ReleaseBundle['signatureStatus']) {
  const signature = releaseBundleSignatureStatus({ signatureStatus: status })
  return <Tag color={signature.color}>{signature.label}</Tag>
}

function packageRow(
  bundle: ReleaseBundle,
  file: DeliveryBundlePackageFile,
  index: number,
): InventoryRow {
  return {
    key: `package:${bundle.id}:${file.path}:${index}`,
    name: file.path,
    kind: artifactKindLabel(undefined, bundle.artifactKind),
    artifactKind: bundle.artifactKind,
    applicationId: bundle.applicationId,
    bundleId: bundle.id,
    bundleVersion: bundle.version,
    platform: file.platform,
    arch: file.arch,
    appVersion: file.appVersion,
    sha256: file.sha256,
    sizeBytes: file.sizeBytes,
    signatureStatus: bundle.signatureStatus,
    artifactId: file.artifactId,
  }
}

function executionArtifactRow(artifact: ExecutionArtifact, bundle?: ReleaseBundle): InventoryRow {
  return {
    key: `artifact:${artifact.id || artifact.path || artifact.name}:${artifact.digest || ''}`,
    name: artifact.path || artifact.name || artifact.ref || artifact.id || '未命名制品',
    kind: artifactKindLabel(artifact.kind, bundle?.artifactKind),
    artifactKind: bundle?.artifactKind,
    applicationId: artifact.applicationId || bundle?.applicationId || '-',
    bundleId: artifact.releaseBundleId || bundle?.id,
    bundleVersion: bundle?.version,
    platform: metadataText(artifact.metadata, 'platform'),
    arch: metadataText(artifact.metadata, 'arch'),
    appVersion: metadataText(artifact.metadata, 'appVersion'),
    sha256: artifact.digest,
    sizeBytes: artifact.sizeBytes,
    signatureStatus:
      bundle?.signatureStatus ||
      (metadataText(artifact.metadata, 'signatureStatus') as ReleaseBundle['signatureStatus']),
    artifactId: artifact.id,
  }
}

function buildInventoryRows(bundles: ReleaseBundle[], artifacts: ExecutionArtifact[]) {
  const rows: InventoryRow[] = []
  const packageArtifactIds = new Set<string>()
  const packageDigests = new Set<string>()
  for (const bundle of bundles) {
    for (const [index, file] of (bundle.packageFiles ?? []).entries()) {
      rows.push(packageRow(bundle, file, index))
      if (file.artifactId) packageArtifactIds.add(file.artifactId)
      packageDigests.add(`${bundle.id}:${file.sha256}`)
    }
  }
  const bundleMap = new Map(bundles.map((bundle) => [bundle.id, bundle]))
  for (const artifact of artifacts) {
    if (artifact.id && packageArtifactIds.has(artifact.id)) continue
    if (
      artifact.releaseBundleId &&
      artifact.digest &&
      packageDigests.has(`${artifact.releaseBundleId}:${artifact.digest}`)
    )
      continue
    rows.push(executionArtifactRow(artifact, bundleMap.get(artifact.releaseBundleId || '')))
  }
  return rows
}

function InventoryIdentity({ row }: { row: InventoryRow }) {
  return (
    <Space orientation="vertical" size={2}>
      <Text strong ellipsis={{ tooltip: true }}>
        {row.name}
      </Text>
      <Text type="secondary" ellipsis={{ tooltip: true }}>
        {row.applicationId}
      </Text>
      <Text type="secondary" ellipsis={{ tooltip: true }}>
        {row.bundleVersion ? `版本包 ${row.bundleVersion}` : row.bundleId || '未关联版本包'}
      </Text>
    </Space>
  )
}

export function ArtifactInventoryView() {
  const { message } = App.useApp()
  const [search, setSearch] = useState('')
  const [traceInput, setTraceInput] = useState('')
  const [traceTarget, setTraceTarget] = useState<{ sha256: string; applicationId: string }>()
  const [downloadingKey, setDownloadingKey] = useState<string>()
  const bundlesQuery = useQuery(deliveryQueries.releaseBundles.list({ limit: 200 }))
  const permissionQuery = usePermissionSnapshot()
  const canViewExecutionArtifacts = hasPermission(
    permissionQuery.data?.data,
    'delivery.execution-tasks.view',
  )
  const artifactsQuery = useQuery(
    deliveryQueries.artifacts.list({ limit: 200 }, canViewExecutionArtifacts),
  )
  const rows = useMemo(
    () => buildInventoryRows(bundlesQuery.data ?? [], artifactsQuery.data ?? []),
    [artifactsQuery.data, bundlesQuery.data],
  )
  const filteredRows = useMemo(() => {
    const normalized = search.trim().toLowerCase()
    if (!normalized) return rows
    return rows.filter((row) =>
      [
        row.name,
        row.kind,
        row.applicationId,
        row.bundleVersion,
        row.bundleId,
        row.platform,
        row.arch,
        row.appVersion,
        row.sha256,
      ].some((value) => value?.toLowerCase().includes(normalized)),
    )
  }, [rows, search])
  const traceError = artifactsQuery.error ?? bundlesQuery.error
  const traceErrorDescription = '暂时无法读取制品清单。'

  const openTrace = (digest: string) => {
    const normalized = digest.trim()
    if (!normalized) {
      message.warning('请输入 SHA-256 摘要')
      return
    }
    setTraceTarget({ sha256: normalized, applicationId: '' })
  }

  const downloadArtifact = async (row: InventoryRow) => {
    if (!row.artifactId) {
      message.warning('当前记录未返回可下载的制品 ID')
      return
    }
    setDownloadingKey(row.key)
    try {
      const blob = await deliveryApi.artifacts.download(row.artifactId)
      const filename = row.name.split('/').filter(Boolean).pop() || row.artifactId
      downloadBlob(filename, blob)
      message.success('已开始受权下载')
    } catch (error) {
      message.error(error instanceof Error ? error.message : '受权下载失败')
    } finally {
      setDownloadingKey(undefined)
    }
  }

  return (
    <>
      <DeliveryTable
        rowKey="key"
        toolbar={
          <WorkbenchListToolbar
            inline
            search={{
              value: search,
              onChange: setSearch,
              placeholder: '搜索文件、制品、应用或 SHA-256',
            }}
          />
        }
        toolbarSummary={`共 ${filteredRows.length} 条`}
        refreshing={bundlesQuery.isFetching || artifactsQuery.isFetching}
        onRefresh={() => Promise.all([bundlesQuery.refetch(), artifactsQuery.refetch()])}
        isError={Boolean(traceError)}
        error={traceError}
        hasReadData={bundlesQuery.data !== undefined || artifactsQuery.data !== undefined}
        errorDescription={traceErrorDescription}
        onRetry={() => Promise.all([bundlesQuery.refetch(), artifactsQuery.refetch()])}
        loading={bundlesQuery.isLoading || artifactsQuery.isLoading}
        dataSource={filteredRows}
        localSorting
        primaryActions={
          <Space>
            <Input
              allowClear
              aria-label="按 SHA-256 反查溯源"
              value={traceInput}
              placeholder="输入 SHA-256 摘要"
              style={{ width: 220 }}
              onChange={(event) => setTraceInput(event.target.value)}
              onPressEnter={() => openTrace(traceInput)}
            />
            <Button icon={<AnimatedIcon name="search" />} onClick={() => openTrace(traceInput)}>
              反查溯源
            </Button>
          </Space>
        }
        columns={[
          {
            title: '文件路径 / 制品名',
            key: 'identity',
            dataIndex: 'name',
            width: 320,
            sorter: (a: InventoryRow, b: InventoryRow) => a.name.localeCompare(b.name),
            render: (_: unknown, row: InventoryRow) => <InventoryIdentity row={row} />,
          },
          {
            title: '类型',
            dataIndex: 'kind',
            width: 130,
            render: (value: string, row: InventoryRow) => (
              <MetadataTag
                label={value}
                tone={
                  row.artifactKind === 'app_package' ? 'purple' : row.artifactKind ? 'blue' : 'cyan'
                }
              />
            ),
          },
          {
            title: '平台 / 架构 / 版本',
            key: 'platform',
            width: 190,
            sorter: (a: InventoryRow, b: InventoryRow) =>
              [a.platform, a.arch, a.appVersion]
                .filter(Boolean)
                .join('/')
                .localeCompare([b.platform, b.arch, b.appVersion].filter(Boolean).join('/')),
            render: (_: unknown, row: InventoryRow) =>
              [row.platform, row.arch, row.appVersion].filter(Boolean).join(' / ') || '-',
          },
          {
            title: 'SHA-256',
            dataIndex: 'sha256',
            width: 230,
            render: (value?: string) =>
              value ? (
                <Text code copyable={{ text: value }} ellipsis={{ tooltip: true }}>
                  {value}
                </Text>
              ) : (
                '-'
              ),
          },
          {
            title: '大小',
            dataIndex: 'sizeBytes',
            width: 100,
            render: (value?: number) => formatBytes(value),
          },
          {
            title: '签名状态',
            dataIndex: 'signatureStatus',
            width: 120,
            render: (value?: ReleaseBundle['signatureStatus']) => signatureTag(value),
          },
          {
            ...tableColumnPresets.action,
            title: '操作',
            dataIndex: 'key',
            render: (key: string, row: InventoryRow) => (
              <TableRowActionMenu
                targetLabel={row.name}
                loading={downloadingKey === key}
                items={[
                  {
                    key: 'trace',
                    label: '反查溯源',
                    icon: <AnimatedIcon name="search" />,
                    disabled: !row.sha256,
                    onClick: () => {
                      if (!row.sha256) return
                      setTraceTarget({ sha256: row.sha256, applicationId: row.applicationId })
                    },
                  },
                  {
                    key: 'download',
                    label: '受权下载',
                    icon: <AnimatedIcon name="download" />,
                    disabled: !row.artifactId || downloadingKey === key,
                    onClick: () => void downloadArtifact(row),
                  },
                ]}
              />
            ),
          },
        ]}
      />
      {traceTarget ? (
        <ArtifactTraceDrawer
          sha256={traceTarget.sha256}
          applicationId={traceTarget.applicationId || undefined}
          onClose={() => setTraceTarget(undefined)}
        />
      ) : null}
    </>
  )
}
